package bridge

import (
	"bytes"
	"embed"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"path/filepath"
	"strings"
)

//go:embed all:dist
var embeddedUI embed.FS

// HasEmbeddedUI reports whether a built static Next.js export is embedded in this binary.
func HasEmbeddedUI() bool {
	f, err := embeddedUI.Open("dist/index.html")
	if err != nil {
		return false
	}
	_ = f.Close()
	return true
}

func newUIHandler() http.Handler {
	sub, err := fs.Sub(embeddedUI, "dist")
	if err != nil {
		return http.HandlerFunc(serveMissingUI)
	}
	return newStaticUIHandler(sub)
}

func newStaticUIHandler(root fs.FS) http.Handler {
	hasIndex := false
	if f, err := root.Open("index.html"); err == nil {
		hasIndex = true
		_ = f.Close()
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			http.NotFound(w, r)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if !hasIndex {
			serveMissingUI(w, r)
			return
		}

		clean := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		var candidates []string
		if clean == "" {
			candidates = []string{"index.html"}
		} else {
			candidates = []string{
				clean,
				path.Join(clean, "index.html"),
				clean + ".html",
			}
		}

		for _, name := range candidates {
			if serveEmbeddedFile(w, r, root, name) {
				return
			}
		}

		// Fall back to Next.js exported 404 page when available.
		w.WriteHeader(http.StatusNotFound)
		if data, err := fs.ReadFile(root, "404.html"); err == nil {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write(data)
			return
		}
		_, _ = w.Write([]byte("404 page not found\n"))
	})
}

func serveEmbeddedFile(w http.ResponseWriter, r *http.Request, root fs.FS, name string) bool {
	info, err := fs.Stat(root, name)
	if err != nil || info.IsDir() {
		return false
	}
	f, err := root.Open(name)
	if err != nil {
		return false
	}
	defer f.Close()

	if strings.HasPrefix(name, "_next/static/") {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	}

	if ct := mime.TypeByExtension(filepath.Ext(name)); ct != "" {
		w.Header().Set("Content-Type", ct)
	}

	if rs, ok := f.(io.ReadSeeker); ok {
		http.ServeContent(w, r, name, info.ModTime(), rs)
		return true
	}
	data, err := io.ReadAll(f)
	if err != nil {
		return false
	}
	http.ServeContent(w, r, name, info.ModTime(), bytes.NewReader(data))
	return true
}

func serveMissingUI(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(`<!doctype html>
<html lang="en">
<head><meta charset="utf-8"><title>Knit</title></head>
<body style="font-family:sans-serif;background:#070807;color:#f5f7f5;padding:3rem">
  <h1>Knit bridge is running</h1>
  <p>This binary was built without the embedded web UI.</p>
  <p>Run <code>make build-single</code> to bundle the UI, or start the dev server with <code>cd webui &amp;&amp; bun run dev</code>.</p>
</body>
</html>
`))
}
