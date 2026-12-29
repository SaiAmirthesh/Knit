package bridge

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func TestStaticUIHandlerRoutesAndRange(t *testing.T) {
	mem := fstest.MapFS{
		"index.html":                  {Data: []byte("<html>home</html>")},
		"connect.html":                {Data: []byte("<html>connect</html>")},
		"_next/static/app.js":         {Data: []byte("console.log('ok')")},
		"404.html":                    {Data: []byte("<html>missing</html>")},
		"0_Earth_Global_1280x720.mp4": {Data: []byte("0123456789abcdef")},
	}
	h := newStaticUIHandler(mem)

	// Root serves index.html.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "home") {
		t.Fatalf("GET /: code=%d body=%q", rec.Code, rec.Body.String())
	}

	// Extensionless /connect resolves to connect.html.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/connect", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "connect") {
		t.Fatalf("GET /connect: code=%d body=%q", rec.Code, rec.Body.String())
	}

	// Static chunks get immutable cache header.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/_next/static/app.js", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Header().Get("Cache-Control"), "immutable") {
		t.Fatalf("GET /_next/static/app.js: code=%d cc=%q", rec.Code, rec.Header().Get("Cache-Control"))
	}

	// Range request works for video streaming.
	req := httptest.NewRequest(http.MethodGet, "/0_Earth_Global_1280x720.mp4", nil)
	req.Header.Set("Range", "bytes=0-3")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	body, _ := io.ReadAll(rec.Body)
	if rec.Code != http.StatusPartialContent || string(body) != "0123" {
		t.Fatalf("Range request: code=%d body=%q", rec.Code, string(body))
	}

	// Unknown /api/* stays 404 plain text, not HTML UI.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/unknown", nil))
	if rec.Code != http.StatusNotFound || strings.Contains(rec.Body.String(), "<html>") {
		t.Fatalf("GET /api/unknown: code=%d body=%q", rec.Code, rec.Body.String())
	}
}
