package transport

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"sync"
	"time"

	"github.com/quic-go/quic-go"
)

const (
	// QUICProto is the ALPN protocol identifier negotiated during the QUIC TLS 1.3 handshake.
	QUICProto = "knit-quic/1"

	// DefaultQUICKeepAliveInterval keeps NAT mappings warm on UDP.
	DefaultQUICKeepAliveInterval = 15 * time.Second

	// DefaultQUICMaxIdleTimeout closes silent dropped QUIC sessions promptly.
	DefaultQUICMaxIdleTimeout = 45 * time.Second
)

// QUICHostListener wraps a QUIC (UDP + TLS 1.3) listener for a Knit Host.
type QUICHostListener struct {
	listener    *quic.Listener
	fingerprint [sha256.Size]byte
}

// ListenQUIC binds a UDP QUIC listener configured with mandatory TLS 1.3 using the given ephemeral cert.
func ListenQUIC(bindAddr string, cert EphemeralCert) (*QUICHostListener, error) {
	tlsCfg := &tls.Config{
		MinVersion:   tls.VersionTLS13,
		NextProtos:   []string{QUICProto},
		Certificates: []tls.Certificate{cert.Certificate},
	}
	quicCfg := &quic.Config{
		KeepAlivePeriod: DefaultQUICKeepAliveInterval,
		MaxIdleTimeout:  DefaultQUICMaxIdleTimeout,
	}
	ln, err := quic.ListenAddr(bindAddr, tlsCfg, quicCfg)
	if err != nil {
		return nil, fmt.Errorf("transport: QUIC listen %s: %w", bindAddr, err)
	}
	return &QUICHostListener{
		listener:    ln,
		fingerprint: cert.Fingerprint,
	}, nil
}

// Addr returns the listener's bound UDP address.
func (h *QUICHostListener) Addr() net.Addr {
	return h.listener.Addr()
}

// Fingerprint returns the Host certificate's SHA-256 fingerprint.
func (h *QUICHostListener) Fingerprint() [sha256.Size]byte {
	return h.fingerprint
}

// Accept accepts the next inbound QUIC connection. The client's bidirectional stream
// is accepted lazily on first Read/Write inside handleInbound so one stalled peer
// never blocks the Host accept loop.
func (h *QUICHostListener) Accept() (Conn, error) {
	qConn, err := h.listener.Accept(context.Background())
	if err != nil {
		return nil, err
	}
	return &quicConn{
		qConn:      qConn,
		acceptLazy: true,
	}, nil
}

// Close closes the underlying QUIC listener.
func (h *QUICHostListener) Close() error {
	return h.listener.Close()
}

// DialQUICPinned connects to addr over QUIC (UDP + TLS 1.3) and strictly verifies that the
// Host's leaf certificate SHA-256 digest matches expectedFingerprint in constant time.
func DialQUICPinned(ctx context.Context, addr string, expectedFingerprint [sha256.Size]byte) (Conn, error) {
	conn, _, err := DialQUICWithCert(ctx, addr, expectedFingerprint, true)
	return conn, err
}

// DialQUICWithCert connects to addr over QUIC (UDP + TLS 1.3) and returns the leaf certificate's
// SHA-256 fingerprint so callers can bind application-layer authentication to the TLS session.
// When requirePin is true, the fingerprint must also match expectedFingerprint in constant time.
func DialQUICWithCert(ctx context.Context, addr string, expectedFingerprint [sha256.Size]byte, requirePin bool) (Conn, [sha256.Size]byte, error) {
	var peerFP [sha256.Size]byte
	tlsCfg := &tls.Config{
		MinVersion:         tls.VersionTLS13,
		NextProtos:         []string{QUICProto},
		InsecureSkipVerify: true, // Pinning / channel binding enforced via VerifyPeerCertificate below.
		VerifyPeerCertificate: func(rawCerts [][]byte, _ [][]*x509.Certificate) error {
			if len(rawCerts) == 0 {
				return ErrMissingPeerCert
			}
			got := sha256.Sum256(rawCerts[0])
			if requirePin && subtle.ConstantTimeCompare(got[:], expectedFingerprint[:]) != 1 {
				return ErrFingerprintMismatch
			}
			peerFP = got
			return nil
		},
	}
	quicCfg := &quic.Config{
		HandshakeIdleTimeout: DefaultHandshakeTimeout,
		KeepAlivePeriod:      DefaultQUICKeepAliveInterval,
		MaxIdleTimeout:       DefaultQUICMaxIdleTimeout,
	}

	dialCtx := ctx
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		var cancel context.CancelFunc
		dialCtx, cancel = context.WithTimeout(ctx, DefaultHandshakeTimeout)
		defer cancel()
	}

	qConn, err := quic.DialAddr(dialCtx, addr, tlsCfg, quicCfg)
	if err != nil {
		return nil, peerFP, err
	}
	stream, err := qConn.OpenStreamSync(dialCtx)
	if err != nil {
		_ = qConn.CloseWithError(0, "stream open failed")
		return nil, peerFP, fmt.Errorf("transport: open QUIC stream: %w", err)
	}
	return &quicConn{
		qConn:  qConn,
		stream: stream,
	}, peerFP, nil
}

// quicConn adapts a quic.Connection + single bidirectional quic.Stream to transport.Conn.
type quicConn struct {
	qConn      quic.Connection
	stream     quic.Stream
	acceptLazy bool

	streamOnce sync.Once
	streamErr  error

	mu            sync.Mutex
	readDeadline  time.Time
	writeDeadline time.Time
	closeOnce     sync.Once
}

func (c *quicConn) ensureStream() (quic.Stream, error) {
	if !c.acceptLazy {
		return c.stream, nil
	}
	c.streamOnce.Do(func() {
		ctx, cancel := context.WithTimeout(c.qConn.Context(), DefaultHandshakeTimeout)
		defer cancel()
		s, err := c.qConn.AcceptStream(ctx)
		if err != nil {
			c.streamErr = err
			return
		}
		c.mu.Lock()
		c.stream = s
		rd := c.readDeadline
		wd := c.writeDeadline
		c.mu.Unlock()
		if !rd.IsZero() {
			_ = s.SetReadDeadline(rd)
		}
		if !wd.IsZero() {
			_ = s.SetWriteDeadline(wd)
		}
	})
	if c.streamErr != nil {
		return nil, c.streamErr
	}
	return c.stream, nil
}

func (c *quicConn) Read(p []byte) (int, error) {
	s, err := c.ensureStream()
	if err != nil {
		return 0, err
	}
	return s.Read(p)
}

func (c *quicConn) Write(p []byte) (int, error) {
	s, err := c.ensureStream()
	if err != nil {
		return 0, err
	}
	return s.Write(p)
}

func (c *quicConn) Close() error {
	var err error
	c.closeOnce.Do(func() {
		c.mu.Lock()
		s := c.stream
		c.mu.Unlock()

		// For server-side early rejections (e.g. BUSY/LOCKED), ensure any buffered frame
		// gets a chance to flush on the stream FIN before sending CONNECTION_CLOSE.
		if s != nil {
			s.CancelRead(0)
			err = s.Close()
		}
		go func() {
			timer := time.NewTimer(150 * time.Millisecond)
			defer timer.Stop()
			select {
			case <-c.qConn.Context().Done():
			case <-timer.C:
			}
			_ = c.qConn.CloseWithError(0, "closed")
		}()
	})
	return err
}

func (c *quicConn) LocalAddr() net.Addr {
	return c.qConn.LocalAddr()
}

func (c *quicConn) RemoteAddr() net.Addr {
	return c.qConn.RemoteAddr()
}

func (c *quicConn) SetReadDeadline(t time.Time) error {
	c.mu.Lock()
	c.readDeadline = t
	s := c.stream
	c.mu.Unlock()
	if s != nil {
		return s.SetReadDeadline(t)
	}
	return nil
}

func (c *quicConn) SetWriteDeadline(t time.Time) error {
	c.mu.Lock()
	c.writeDeadline = t
	s := c.stream
	c.mu.Unlock()
	if s != nil {
		return s.SetWriteDeadline(t)
	}
	return nil
}

func (c *quicConn) SetDeadline(t time.Time) error {
	err1 := c.SetReadDeadline(t)
	err2 := c.SetWriteDeadline(t)
	return errors.Join(err1, err2)
}
