package bridge

import (
	"bytes"
	"encoding/json"
	"net/http"
	"testing"
)

func TestEnsureLoopback(t *testing.T) {
	for _, ok := range []string{"127.0.0.1:8787", "localhost:8787", "[::1]:8787"} {
		if err := ensureLoopback(ok); err != nil {
			t.Fatalf("expected loopback %q allowed, got %v", ok, err)
		}
	}
	for _, bad := range []string{"0.0.0.0:8787", "192.168.1.5:8787", ":8787"} {
		if err := ensureLoopback(bad); err == nil {
			t.Fatalf("expected non-loopback %q rejected", bad)
		}
	}
}

func TestBridgeHostJoinAndTextEndToEnd(t *testing.T) {
	s1, err := NewServer(Config{DestDir: t.TempDir()})
	if err != nil {
		t.Fatalf("NewServer 1: %v", err)
	}
	u1, err := s1.Start("127.0.0.1:0")
	if err != nil {
		t.Fatalf("Start 1: %v", err)
	}
	defer s1.Close()

	s2, err := NewServer(Config{DestDir: t.TempDir()})
	if err != nil {
		t.Fatalf("NewServer 2: %v", err)
	}
	u2, err := s2.Start("127.0.0.1:0")
	if err != nil {
		t.Fatalf("Start 2: %v", err)
	}
	defer s2.Close()

	// Host on bridge 1
	hostBody := []byte(`{"bind":"127.0.0.1","port":0,"advertise_host":"127.0.0.1","name":"web-host"}`)
	resp, err := http.Post(u1+"/api/host", "application/json", bytes.NewReader(hostBody))
	if err != nil {
		t.Fatalf("POST /api/host: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 from /api/host, got %d", resp.StatusCode)
	}
	var hostSnap Snapshot
	if err := json.NewDecoder(resp.Body).Decode(&hostSnap); err != nil {
		t.Fatalf("decode host snap: %v", err)
	}
	if hostSnap.Status != "listening" || hostSnap.InviteCode == "" {
		t.Fatalf("unexpected host snap: %+v", hostSnap)
	}
	if hash := bytes.IndexByte([]byte(hostSnap.InviteCode), '#'); hash < 0 || len(hostSnap.InviteCode[hash+1:]) != 7 {
		t.Fatalf("expected 7-char code after '#', got %q", hostSnap.InviteCode)
	}
	if hostSnap.Messages == nil || hostSnap.CompletedFiles == nil || hostSnap.Logs == nil {
		t.Fatalf("expected non-nil slices in JSON snapshot, got messages=%v completed=%v logs=%v",
			hostSnap.Messages, hostSnap.CompletedFiles, hostSnap.Logs)
	}

	// Join from bridge 2
	joinPayload, _ := json.Marshal(map[string]string{"code": hostSnap.InviteCode, "name": "web-client"})
	jResp, err := http.Post(u2+"/api/join", "application/json", bytes.NewReader(joinPayload))
	if err != nil {
		t.Fatalf("POST /api/join: %v", err)
	}
	defer jResp.Body.Close()
	if jResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 from /api/join, got %d", jResp.StatusCode)
	}

	// Send text from host
	tResp, err := http.Post(u1+"/api/text", "application/json", bytes.NewReader([]byte(`{"body":"hello from nextjs bridge"}`)))
	if err != nil {
		t.Fatalf("POST /api/text: %v", err)
	}
	defer tResp.Body.Close()
	if tResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 from /api/text, got %d", tResp.StatusCode)
	}
}
