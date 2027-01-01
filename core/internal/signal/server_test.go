package signal

import (
	"bufio"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Minimal test-only RFC 6455 client.
type testWS struct {
	conn net.Conn
	br   *bufio.Reader
}

func dialTestWS(t *testing.T, baseURL string) *testWS {
	t.Helper()
	addr := strings.TrimPrefix(baseURL, "http://")
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatalf("dial ws: %v", err)
	}
	keyBytes := make([]byte, 16)
	_, _ = rand.Read(keyBytes)
	key := base64.StdEncoding.EncodeToString(keyBytes)
	req := "GET /ws HTTP/1.1\r\n" +
		"Host: " + addr + "\r\n" +
		"Upgrade: websocket\r\n" +
		"Connection: Upgrade\r\n" +
		"Sec-WebSocket-Key: " + key + "\r\n" +
		"Sec-WebSocket-Version: 13\r\n\r\n"
	if _, err := conn.Write([]byte(req)); err != nil {
		conn.Close()
		t.Fatalf("write handshake: %v", err)
	}
	br := bufio.NewReader(conn)
	resp, err := http.ReadResponse(br, nil)
	if err != nil || resp.StatusCode != http.StatusSwitchingProtocols {
		conn.Close()
		t.Fatalf("ws handshake failed: resp=%v err=%v", resp, err)
	}
	h := sha1.New()
	_, _ = h.Write([]byte(key + wsGUID))
	wantAccept := base64.StdEncoding.EncodeToString(h.Sum(nil))
	if gotAccept := resp.Header.Get("Sec-WebSocket-Accept"); gotAccept != wantAccept {
		conn.Close()
		t.Fatalf("Sec-WebSocket-Accept mismatch: got %q want %q", gotAccept, wantAccept)
	}
	return &testWS{conn: conn, br: br}
}

func (c *testWS) write(op byte, payload []byte) {
	var mask [4]byte
	_, _ = rand.Read(mask[:])
	hdr := []byte{0x80 | op}
	n := len(payload)
	switch {
	case n <= 125:
		hdr = append(hdr, 0x80|byte(n))
	default:
		var ext [2]byte
		binary.BigEndian.PutUint16(ext[:], uint16(n))
		hdr = append(hdr, 0x80|126, ext[0], ext[1])
	}
	hdr = append(hdr, mask[:]...)
	masked := make([]byte, n)
	for i := range payload {
		masked[i] = payload[i] ^ mask[i%4]
	}
	_, _ = c.conn.Write(hdr)
	_, _ = c.conn.Write(masked)
}

func (c *testWS) sendJSON(t *testing.T, v any) {
	t.Helper()
	b, _ := json.Marshal(v)
	c.write(wsOpText, b)
}

func (c *testWS) read(t *testing.T) (byte, []byte) {
	t.Helper()
	for {
		var hdr [2]byte
		if _, err := io.ReadFull(c.br, hdr[:]); err != nil {
			t.Fatalf("read ws hdr: %v", err)
		}
		op := hdr[0] & 0x0F
		n := uint64(hdr[1] & 0x7F)
		if n == 126 {
			var ext [2]byte
			_, _ = io.ReadFull(c.br, ext[:])
			n = uint64(binary.BigEndian.Uint16(ext[:]))
		}
		buf := make([]byte, n)
		if n > 0 {
			_, _ = io.ReadFull(c.br, buf)
		}
		if op == wsOpPing {
			c.write(wsOpPong, buf)
			continue
		}
		return op, buf
	}
}

func (c *testWS) readJSON(t *testing.T) map[string]any {
	t.Helper()
	op, data := c.read(t)
	if op != wsOpText {
		t.Fatalf("expected text frame, got op=0x%x", op)
	}
	var out map[string]any
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatalf("decode json: %v (%s)", err, string(data))
	}
	return out
}

func TestSignalingPairRelayAndLimits(t *testing.T) {
	srv := NewServer(Config{EnableRelay: true, MaxFailAttempts: 5})
	defer srv.Close()
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	// HTTP endpoints: /health, /ice, /qr
	resp, err := http.Get(ts.URL + "/health")
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /health failed: %v %v", resp, err)
	}
	resp.Body.Close()

	resp, err = http.Get(ts.URL + "/ice")
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /ice failed: %v %v", resp, err)
	}
	resp.Body.Close()

	resp, err = http.Get(ts.URL + "/qr?text=https://example.com/connect%23aB3!x9Q")
	if err != nil || resp.StatusCode != http.StatusOK || !strings.Contains(resp.Header.Get("Content-Type"), "svg") {
		t.Fatalf("GET /qr failed: %v %v", resp, err)
	}
	resp.Body.Close()

	// Host creates room.
	host := dialTestWS(t, ts.URL)
	defer host.conn.Close()
	host.sendJSON(t, map[string]any{"type": "create", "name": "Laptop"})
	created := host.readJSON(t)
	code, _ := created["code"].(string)
	if created["type"] != "created" || len(code) != 7 {
		t.Fatalf("unexpected created msg: %+v", created)
	}

	// Guest joins room.
	guest := dialTestWS(t, ts.URL)
	defer guest.conn.Close()
	guest.sendJSON(t, map[string]any{"type": "join", "code": code, "name": "Phone"})

	hJoined := host.readJSON(t)
	gJoined := guest.readJSON(t)
	if hJoined["type"] != "peer_joined" || hJoined["initiator"] != true || hJoined["peer_name"] != "Phone" {
		t.Fatalf("unexpected host peer_joined: %+v", hJoined)
	}
	if gJoined["type"] != "peer_joined" || gJoined["initiator"] != false || gJoined["peer_name"] != "Laptop" {
		t.Fatalf("unexpected guest peer_joined: %+v", gJoined)
	}
	if _, ok := hJoined["ice_servers"].([]any); !ok {
		t.Fatalf("expected ice_servers in host peer_joined, got %+v", hJoined)
	}
	if _, ok := gJoined["ice_servers"].([]any); !ok {
		t.Fatalf("expected ice_servers in guest peer_joined, got %+v", gJoined)
	}

	// 3rd device rejected with ROOM_FULL.
	third := dialTestWS(t, ts.URL)
	defer third.conn.Close()
	third.sendJSON(t, map[string]any{"type": "join", "code": code, "name": "Intruder"})
	fullMsg := third.readJSON(t)
	if fullMsg["type"] != "error" || fullMsg["code"] != "ROOM_FULL" {
		t.Fatalf("expected ROOM_FULL, got %+v", fullMsg)
	}

	// Signaling JSON relayed host -> guest.
	host.sendJSON(t, map[string]any{"type": "signal", "payload": map[string]any{"kind": "offer", "sdp": "v=0"}})
	sigMsg := guest.readJSON(t)
	if sigMsg["type"] != "signal" {
		t.Fatalf("expected signal msg, got %+v", sigMsg)
	}

	// Binary relay chunk forwarded guest -> host.
	wantBin := []byte{1, 2, 3, 4, 5, 6}
	guest.write(wsOpBinary, wantBin)
	op, gotBin := host.read(t)
	if op != wsOpBinary || string(gotBin) != string(wantBin) {
		t.Fatalf("binary relay mismatch: op=%d data=%v", op, gotBin)
	}

	// Guest disconnects -> host notified.
	_ = guest.conn.Close()
	leftMsg := host.readJSON(t)
	if leftMsg["type"] != "peer_left" {
		t.Fatalf("expected peer_left, got %+v", leftMsg)
	}
}

func TestSignalingLockoutOnWrongCodes(t *testing.T) {
	// Official RFC 6455 Section 1.3 handshake vector.
	h := sha1.New()
	_, _ = h.Write([]byte("dGhlIHNhbXBsZSBub25jZQ==" + wsGUID))
	if got := base64.StdEncoding.EncodeToString(h.Sum(nil)); got != "s3pPLMBiTxaQ9kYGzzhZRbK+xOo=" {
		t.Fatalf("RFC 6455 accept vector mismatch: got %q", got)
	}
	srv := NewServer(Config{MaxFailAttempts: 5})
	defer srv.Close()
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	c := dialTestWS(t, ts.URL)
	defer c.conn.Close()

	for i := 1; i <= 4; i++ {
		c.sendJSON(t, map[string]any{"type": "join", "code": "badcode"})
		msg := c.readJSON(t)
		if msg["code"] != "INVALID_CODE" {
			t.Fatalf("attempt %d: expected INVALID_CODE, got %+v", i, msg)
		}
	}
	c.sendJSON(t, map[string]any{"type": "join", "code": "badcode"})
	msg := c.readJSON(t)
	if msg["code"] != "LOCKED" {
		t.Fatalf("attempt 5: expected LOCKED, got %+v", msg)
	}
}
