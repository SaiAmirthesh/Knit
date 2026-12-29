package signal

import (
	"bufio"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	wsGUID = "258EAFA5-E914-47DA-95AB-C9520D471D4F"

	wsOpCont   byte = 0x0
	wsOpText   byte = 0x1
	wsOpBinary byte = 0x2
	wsOpClose  byte = 0x8
	wsOpPing   byte = 0x9
	wsOpPong   byte = 0xA

	// MaxControlMessageBytes caps JSON signaling payloads.
	MaxControlMessageBytes = 256 * 1024
	// MaxBinaryMessageBytes caps relayed encrypted binary chunks.
	MaxBinaryMessageBytes = 2 * 1024 * 1024
)

var ErrWSClosed = errors.New("signal: websocket closed")

// WSConn is a minimal pure-Go RFC 6455 server-side WebSocket connection.
type WSConn struct {
	conn net.Conn
	br   *bufio.Reader

	writeMu   sync.Mutex
	closeOnce sync.Once
	closed    bool
}

// AcceptWS performs an RFC 6455 WebSocket handshake on w/r.
func AcceptWS(w http.ResponseWriter, r *http.Request) (*WSConn, error) {
	if !headerContainsToken(r.Header, "Connection", "upgrade") ||
		!strings.EqualFold(strings.TrimSpace(r.Header.Get("Upgrade")), "websocket") {
		http.Error(w, "expected WebSocket upgrade", http.StatusBadRequest)
		return nil, errors.New("signal: missing websocket upgrade headers")
	}
	if r.Header.Get("Sec-WebSocket-Version") != "13" {
		http.Error(w, "unsupported WebSocket version", http.StatusBadRequest)
		return nil, errors.New("signal: unsupported websocket version")
	}
	key := strings.TrimSpace(r.Header.Get("Sec-WebSocket-Key"))
	if key == "" {
		http.Error(w, "missing Sec-WebSocket-Key", http.StatusBadRequest)
		return nil, errors.New("signal: missing Sec-WebSocket-Key")
	}

	hj, ok := w.(http.Hijacker)
	if !ok {
		http.Error(w, "hijacking not supported", http.StatusInternalServerError)
		return nil, errors.New("signal: http.Hijacker not supported")
	}
	conn, brw, err := hj.Hijack()
	if err != nil {
		return nil, err
	}

	h := sha1.New()
	_, _ = h.Write([]byte(key + wsGUID))
	accept := base64.StdEncoding.EncodeToString(h.Sum(nil))

	resp := "HTTP/1.1 101 Switching Protocols\r\n" +
		"Upgrade: websocket\r\n" +
		"Connection: Upgrade\r\n" +
		"Sec-WebSocket-Accept: " + accept + "\r\n\r\n"
	if _, err := brw.WriteString(resp); err != nil {
		_ = conn.Close()
		return nil, err
	}
	if err := brw.Flush(); err != nil {
		_ = conn.Close()
		return nil, err
	}

	return &WSConn{conn: conn, br: brw.Reader}, nil
}

// ReadMessage reads the next complete text or binary WebSocket message,
// handling fragmentation and responding to pings automatically.
func (c *WSConn) ReadMessage() (opcode byte, payload []byte, err error) {
	var msgOp byte
	var assembled []byte

	for {
		fin, op, frameData, err := c.readFrame()
		if err != nil {
			return 0, nil, err
		}

		switch op {
		case wsOpClose:
			_ = c.writeFrame(wsOpClose, nil)
			_ = c.Close()
			return 0, nil, ErrWSClosed
		case wsOpPing:
			_ = c.writeFrame(wsOpPong, frameData)
			continue
		case wsOpPong:
			continue
		case wsOpText, wsOpBinary:
			if msgOp != 0 {
				return 0, nil, errors.New("signal: unexpected data frame mid-fragment")
			}
			msgOp = op
			assembled = append(assembled, frameData...)
		case wsOpCont:
			if msgOp == 0 {
				return 0, nil, errors.New("signal: unexpected continuation frame")
			}
			assembled = append(assembled, frameData...)
		default:
			return 0, nil, fmt.Errorf("signal: unsupported opcode 0x%x", op)
		}

		limit := MaxControlMessageBytes
		if msgOp == wsOpBinary {
			limit = MaxBinaryMessageBytes
		}
		if len(assembled) > limit {
			return 0, nil, errors.New("signal: websocket message too large")
		}
		if fin {
			return msgOp, assembled, nil
		}
	}
}

func (c *WSConn) readFrame() (fin bool, op byte, payload []byte, err error) {
	var hdr [2]byte
	if _, err := io.ReadFull(c.br, hdr[:]); err != nil {
		return false, 0, nil, err
	}
	fin = (hdr[0] & 0x80) != 0
	op = hdr[0] & 0x0F
	masked := (hdr[1] & 0x80) != 0
	length := uint64(hdr[1] & 0x7F)

	switch length {
	case 126:
		var ext [2]byte
		if _, err := io.ReadFull(c.br, ext[:]); err != nil {
			return false, 0, nil, err
		}
		length = uint64(binary.BigEndian.Uint16(ext[:]))
	case 127:
		var ext [8]byte
		if _, err := io.ReadFull(c.br, ext[:]); err != nil {
			return false, 0, nil, err
		}
		length = binary.BigEndian.Uint64(ext[:])
	}

	if length > MaxBinaryMessageBytes {
		return false, 0, nil, errors.New("signal: websocket frame exceeds limit")
	}

	var maskKey [4]byte
	if masked {
		if _, err := io.ReadFull(c.br, maskKey[:]); err != nil {
			return false, 0, nil, err
		}
	}

	payload = make([]byte, length)
	if length > 0 {
		if _, err := io.ReadFull(c.br, payload); err != nil {
			return false, 0, nil, err
		}
	}
	if masked {
		for i := range payload {
			payload[i] ^= maskKey[i%4]
		}
	}
	return fin, op, payload, nil
}

// WriteText writes a UTF-8 text frame safely under writeMu.
func (c *WSConn) WriteText(data []byte) error {
	return c.writeFrame(wsOpText, data)
}

// WriteBinary writes a binary frame safely under writeMu.
func (c *WSConn) WriteBinary(data []byte) error {
	return c.writeFrame(wsOpBinary, data)
}

// WritePing writes a WebSocket ping control frame.
func (c *WSConn) WritePing() error {
	return c.writeFrame(wsOpPing, nil)
}

func (c *WSConn) writeFrame(op byte, payload []byte) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	if c.closed {
		return ErrWSClosed
	}

	_ = c.conn.SetWriteDeadline(time.Now().Add(15 * time.Second))
	var hdr [10]byte
	hdr[0] = 0x80 | op
	n := len(payload)
	hdrLen := 2
	switch {
	case n <= 125:
		hdr[1] = byte(n)
	case n <= 65535:
		hdr[1] = 126
		binary.BigEndian.PutUint16(hdr[2:4], uint16(n))
		hdrLen = 4
	default:
		hdr[1] = 127
		binary.BigEndian.PutUint64(hdr[2:10], uint64(n))
		hdrLen = 10
	}

	if _, err := c.conn.Write(hdr[:hdrLen]); err != nil {
		return err
	}
	if n > 0 {
		_, err := c.conn.Write(payload)
		return err
	}
	return nil
}

// Close closes the underlying TCP connection once.
func (c *WSConn) Close() error {
	var err error
	c.closeOnce.Do(func() {
		c.writeMu.Lock()
		c.closed = true
		c.writeMu.Unlock()
		err = c.conn.Close()
	})
	return err
}

func headerContainsToken(h http.Header, key, token string) bool {
	for _, val := range h.Values(key) {
		for _, part := range strings.Split(val, ",") {
			if strings.EqualFold(strings.TrimSpace(part), token) {
				return true
			}
		}
	}
	return false
}
