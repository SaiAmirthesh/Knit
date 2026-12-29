package webpeer

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestWebPeerPairUploadDownloadAndSecurity(t *testing.T) {
	destDir := t.TempDir()
	gotText := make(chan string, 1)
	gotFile := make(chan string, 1)

	srv, err := Start(Config{
		ListenAddr:    "127.0.0.1:0",
		AdvertiseHost: "127.0.0.1",
		Code:          "aB3!x9Q",
		HostName:      "test-laptop",
		DestDir:       destDir,
		TTL:           time.Minute,
		Callbacks: Callbacks{
			OnText: func(_, _, body string) {
				gotText <- body
			},
			OnFileReceived: func(_, fileName, _ string, _ uint64, finalPath string) {
				gotFile <- fileName + "|" + finalPath
			},
		},
	})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer srv.Close()

	if !strings.HasSuffix(srv.URL(), "/join#aB3!x9Q") || !strings.Contains(srv.QRSVG(), "<svg") {
		t.Fatalf("unexpected URL/QR: %s", srv.URL())
	}

	// Unauthenticated requests are rejected.
	resp, err := http.Post(srv.ShortURL()+"/m/text", "application/json", strings.NewReader(`{"body":"nope"}`))
	if err != nil || resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 before pair, got %v %v", resp, err)
	}
	resp.Body.Close()

	// Wrong code rejected.
	resp, err = http.Post(srv.ShortURL()+"/m/pair", "application/json", strings.NewReader(`{"code":"wrong12","name":"bad"}`))
	if err != nil || resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 on wrong code, got %v %v", resp, err)
	}
	resp.Body.Close()

	// Valid code pairs cleanly.
	resp, err = http.Post(srv.ShortURL()+"/m/pair", "application/json", strings.NewReader(`{"code":"aB3!x9Q","name":"My iPhone"}`))
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on pair, got %v %v", resp, err)
	}
	var pairRes struct {
		Token string `json:"token"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&pairRes); err != nil {
		t.Fatalf("decode pair: %v", err)
	}
	resp.Body.Close()
	if pairRes.Token == "" || !srv.IsPaired() || srv.PeerName() != "My iPhone" {
		t.Fatalf("unexpected paired state: %+v paired=%v name=%q", pairRes, srv.IsPaired(), srv.PeerName())
	}

	// 2nd phone rejected with 409 Conflict.
	resp, err = http.Post(srv.ShortURL()+"/m/pair", "application/json", strings.NewReader(`{"code":"aB3!x9Q","name":"Other Phone"}`))
	if err != nil || resp.StatusCode != http.StatusConflict {
		t.Fatalf("expected 409 for 2nd phone, got %v %v", resp, err)
	}
	resp.Body.Close()

	// Phone sends text -> laptop callback fires.
	req, _ := http.NewRequest(http.MethodPost, srv.ShortURL()+"/m/text", strings.NewReader(`{"body":"hello from phone"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Knit-Token", pairRes.Token)
	resp, err = http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("POST /m/text: %v %v", resp, err)
	}
	resp.Body.Close()
	if got := <-gotText; got != "hello from phone" {
		t.Fatalf("got text %q", got)
	}

	// Phone uploads file (including traversal attempt) -> sanitized and saved in destDir.
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, _ := mw.CreateFormFile("file", "../../photo.txt")
	_, _ = fw.Write([]byte("phone payload"))
	_ = mw.Close()

	uReq, _ := http.NewRequest(http.MethodPost, srv.ShortURL()+"/m/upload", &buf)
	uReq.Header.Set("Content-Type", mw.FormDataContentType())
	uReq.Header.Set("X-Knit-Token", pairRes.Token)
	resp, err = http.DefaultClient.Do(uReq)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("POST /m/upload: %v %v", resp, err)
	}
	resp.Body.Close()
	savedInfo := <-gotFile
	if !strings.HasPrefix(savedInfo, "photo.txt|") {
		t.Fatalf("unexpected saved file info: %s", savedInfo)
	}
	savedData, err := os.ReadFile(filepath.Join(destDir, "photo.txt"))
	if err != nil || string(savedData) != "phone payload" {
		t.Fatalf("saved file mismatch: err=%v data=%q", err, string(savedData))
	}

	// Laptop pushes a file -> phone downloads it.
	laptopFile := filepath.Join(t.TempDir(), "from-laptop.txt")
	_ = os.WriteFile(laptopFile, []byte("laptop payload"), 0o644)
	if _, err := srv.PushFile("tid-1", "from-laptop.txt", "file", laptopFile); err != nil {
		t.Fatalf("PushFile: %v", err)
	}
	dReq, _ := http.NewRequest(http.MethodGet, srv.ShortURL()+"/m/file/tid-1", nil)
	dReq.Header.Set("X-Knit-Token", pairRes.Token)
	resp, err = http.DefaultClient.Do(dReq)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /m/file/tid-1: %v %v", resp, err)
	}
	dlBody, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(dlBody) != "laptop payload" {
		t.Fatalf("download mismatch: %q", string(dlBody))
	}

	// Disconnect clears paired state.
	discReq, _ := http.NewRequest(http.MethodPost, srv.ShortURL()+"/m/disconnect", nil)
	discReq.Header.Set("X-Knit-Token", pairRes.Token)
	resp, err = http.DefaultClient.Do(discReq)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("POST /m/disconnect: %v %v", resp, err)
	}
	resp.Body.Close()
	if srv.IsPaired() {
		t.Fatal("expected unpaired after disconnect")
	}
}

func TestWebPeerFiveAttemptLockout(t *testing.T) {
	srv, err := Start(Config{
		ListenAddr: "127.0.0.1:0",
		Code:       "1234567",
		DestDir:    t.TempDir(),
	})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer srv.Close()

	for i := 1; i <= 4; i++ {
		resp, err := http.Post(srv.ShortURL()+"/m/pair", "application/json", strings.NewReader(`{"code":"badcode"}`))
		if err != nil || resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("attempt %d: expected 401, got %v %v", i, resp, err)
		}
		resp.Body.Close()
	}
	resp, err := http.Post(srv.ShortURL()+"/m/pair", "application/json", strings.NewReader(`{"code":"badcode"}`))
	if err != nil || resp.StatusCode != http.StatusLocked {
		t.Fatalf("attempt 5: expected 423 Locked, got %v %v", resp, err)
	}
	resp.Body.Close()
}
