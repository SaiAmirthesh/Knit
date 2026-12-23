package transport

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"fmt"
	"math/big"
	"net"
	"time"
)

const (
	// DefaultHandshakeTimeout bounds how long a peer has to finish TLS handshake.
	DefaultHandshakeTimeout = 10 * time.Second
)

var (
	ErrMissingPeerCert     = errors.New("transport: peer did not present a TLS certificate")
	ErrFingerprintMismatch = errors.New("transport: TLS certificate fingerprint mismatch")
)

// Conn is the minimal pluggable connection interface used by Knit's session engine.
// MVP uses pinned TLS 1.3 over TCP; future transports (UPnP, WebRTC, etc.) implement this same interface.
type Conn interface {
	Read(p []byte) (int, error)
	Write(p []byte) (int, error)
	Close() error
	LocalAddr() net.Addr
	RemoteAddr() net.Addr
	SetReadDeadline(t time.Time) error
	SetWriteDeadline(t time.Time) error
	SetDeadline(t time.Time) error
}

// EphemeralCert holds a self-signed TLS 1.3 certificate and its SHA-256 fingerprint.
type EphemeralCert struct {
	Certificate tls.Certificate
	Fingerprint [sha256.Size]byte
}

// GenerateEphemeralCert creates a fresh in-memory ECDSA P-256 self-signed certificate
// suitable for pinned TLS 1.3 sessions.
func GenerateEphemeralCert(validFor time.Duration) (EphemeralCert, error) {
	if validFor <= 0 {
		validFor = 24 * time.Hour
	}

	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return EphemeralCert{}, fmt.Errorf("transport: generate key: %w", err)
	}

	serialLimit := new(big.Int).Lsh(big.NewInt(1), 128)
	serial, err := rand.Int(rand.Reader, serialLimit)
	if err != nil {
		return EphemeralCert{}, fmt.Errorf("transport: generate serial: %w", err)
	}

	now := time.Now().UTC()
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject: pkix.Name{
			CommonName: "knit-ephemeral-host",
		},
		NotBefore:             now.Add(-1 * time.Minute),
		NotAfter:              now.Add(validFor),
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
	}

	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &priv.PublicKey, priv)
	if err != nil {
		return EphemeralCert{}, fmt.Errorf("transport: create cert: %w", err)
	}

	fp := sha256.Sum256(der)
	tlsCert := tls.Certificate{
		Certificate: [][]byte{der},
		PrivateKey:  priv,
	}

	return EphemeralCert{
		Certificate: tlsCert,
		Fingerprint: fp,
	}, nil
}

// HostListener wraps a TLS 1.3 TCP listener for a Knit Host.
type HostListener struct {
	listener    net.Listener
	fingerprint [sha256.Size]byte
}

// ListenTLS binds a TCP listener configured with mandatory TLS 1.3 using the given ephemeral cert.
func ListenTLS(bindAddr string, cert EphemeralCert) (*HostListener, error) {
	tlsCfg := &tls.Config{
		MinVersion:   tls.VersionTLS13,
		Certificates: []tls.Certificate{cert.Certificate},
	}
	ln, err := tls.Listen("tcp", bindAddr, tlsCfg)
	if err != nil {
		return nil, fmt.Errorf("transport: listen %s: %w", bindAddr, err)
	}
	return &HostListener{
		listener:    ln,
		fingerprint: cert.Fingerprint,
	}, nil
}

// Addr returns the listener's bound address.
func (h *HostListener) Addr() net.Addr {
	return h.listener.Addr()
}

// Fingerprint returns the Host certificate's SHA-256 fingerprint.
func (h *HostListener) Fingerprint() [sha256.Size]byte {
	return h.fingerprint
}

// Accept accepts the next inbound connection and performs the TLS 1.3 handshake with a bounded timeout.
func (h *HostListener) Accept() (Conn, error) {
	conn, err := h.listener.Accept()
	if err != nil {
		return nil, err
	}
	if tlsConn, ok := conn.(*tls.Conn); ok {
		_ = tlsConn.SetDeadline(time.Now().Add(DefaultHandshakeTimeout))
		if err := tlsConn.Handshake(); err != nil {
			_ = tlsConn.Close()
			return nil, fmt.Errorf("transport: server TLS handshake: %w", err)
		}
		_ = tlsConn.SetDeadline(time.Time{})
	}
	return conn, nil
}

// Close closes the underlying listener.
func (h *HostListener) Close() error {
	return h.listener.Close()
}

// DialTLSPinned connects to addr over TLS 1.3 and strictly verifies that the Host's leaf certificate
// SHA-256 digest matches expectedFingerprint using constant-time comparison.
func DialTLSPinned(ctx context.Context, addr string, expectedFingerprint [sha256.Size]byte) (Conn, error) {
	dialer := &net.Dialer{Timeout: DefaultHandshakeTimeout}
	rawConn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("transport: dial %s: %w", addr, err)
	}

	tlsCfg := &tls.Config{
		MinVersion:         tls.VersionTLS13,
		InsecureSkipVerify: true, // Pinning enforced strictly by VerifyPeerCertificate below.
		VerifyPeerCertificate: func(rawCerts [][]byte, _ [][]*x509.Certificate) error {
			if len(rawCerts) == 0 {
				return ErrMissingPeerCert
			}
			got := sha256.Sum256(rawCerts[0])
			if subtle.ConstantTimeCompare(got[:], expectedFingerprint[:]) != 1 {
				return ErrFingerprintMismatch
			}
			return nil
		},
	}

	tlsConn := tls.Client(rawConn, tlsCfg)
	if deadline, ok := ctx.Deadline(); ok {
		_ = tlsConn.SetDeadline(deadline)
	} else {
		_ = tlsConn.SetDeadline(time.Now().Add(DefaultHandshakeTimeout))
	}

	if err := tlsConn.HandshakeContext(ctx); err != nil {
		_ = tlsConn.Close()
		return nil, err
	}
	_ = tlsConn.SetDeadline(time.Time{})
	return tlsConn, nil
}

// DetectAdvertiseHost returns the best non-loopback IPv4 address for display in an invite code,
// falling back to 127.0.0.1 when no external interface is available.
func DetectAdvertiseHost() string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return "127.0.0.1"
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			ipNet, ok := a.(*net.IPNet)
			if !ok || ipNet.IP == nil || ipNet.IP.IsLoopback() {
				continue
			}
			if ip4 := ipNet.IP.To4(); ip4 != nil {
				return ip4.String()
			}
		}
	}
	return "127.0.0.1"
}
