package webpeer

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"Knit/internal/auth"
	"Knit/internal/qr"
	"Knit/internal/storage"
)

const sessionCookieName = "knit_peer"

// Callbacks notifies the host UI (CLI or desktop bridge) of mobile browser events.
type Callbacks struct {
	OnPaired       func(peerName string)
	OnUnpaired     func(reason string)
	OnText         func(msgID, peerName, body string)
	OnFileReceived func(transferID, fileName, kind string, totalSize uint64, finalPath string)
}

// Config configures a LAN Web-Peer server for phone browser sharing.
type Config struct {
	ListenAddr    string // e.g. "0.0.0.0:0" or "127.0.0.1:0" (tests)
	AdvertiseHost string // LAN/hotspot IP shown in QR URL
	Code          string // Exact 7-character pairing code
	HostName      string
	DestDir       string
	TTL           time.Duration
	MaxAuthFails  int
	Callbacks     Callbacks
}

type textRecord struct {
	ID        string `json:"id"`
	Direction string `json:"direction"` // "in" = from laptop to phone, "out" = from phone to laptop
	Body      string `json:"body"`
	Timestamp string `json:"timestamp"`
}

type fileRecord struct {
	TransferID  string `json:"transfer_id"`
	Direction   string `json:"direction"` // "in" = from laptop to phone, "out" = from phone to laptop
	FileName    string `json:"file_name"`
	Kind        string `json:"kind"`
	TotalSize   uint64 `json:"total_size"`
	DownloadURL string `json:"download_url,omitempty"`
	Timestamp   string `json:"timestamp"`
	localPath   string
}

type sseEvent struct {
	name string
	data []byte
}

// Server exposes a mobile-friendly LAN HTTP+SSE endpoint protected by a 7-char code,
// strict 1-phone limit, and 5-attempt lockout so phones can pair via QR code with no app install.
type Server struct {
	cfg     Config
	limiter *auth.AttemptLimiter
	ln      net.Listener
	httpSrv *http.Server
	url     string
	short   string
	qrSVG   string

	mu       sync.Mutex
	paired   bool
	token    string
	peerName string
	closed   bool
	messages []textRecord
	files    []fileRecord
	fileMap  map[string]fileRecord
	subs     map[chan sseEvent]struct{}
	ttlTimer *time.Timer
}

// Start launches the LAN Web-Peer server and returns it ready to accept one phone browser.
func Start(cfg Config) (*Server, error) {
	if cfg.ListenAddr == "" {
		cfg.ListenAddr = "0.0.0.0:0"
	}
	if !auth.IsValidShortCode(cfg.Code) {
		return nil, fmt.Errorf("webpeer: invalid %d-character pairing code", auth.ShortCodeLen)
	}
	if cfg.DestDir == "" {
		dir, err := storage.DefaultDestDir()
		if err != nil {
			return nil, err
		}
		cfg.DestDir = dir
	}
	if cfg.HostName == "" {
		cfg.HostName = "Laptop"
	}
	if cfg.TTL <= 0 {
		cfg.TTL = 10 * time.Minute
	}
	if cfg.MaxAuthFails <= 0 {
		cfg.MaxAuthFails = auth.DefaultMaxAuthAttempts
	}

	ln, err := net.Listen("tcp", cfg.ListenAddr)
	if err != nil {
		return nil, fmt.Errorf("webpeer: listen %s: %w", cfg.ListenAddr, err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	advHost := strings.TrimSpace(cfg.AdvertiseHost)
	if advHost == "" {
		advHost = "127.0.0.1"
	}
	shortURL := "http://" + net.JoinHostPort(advHost, strconv.Itoa(port))
	joinURL := shortURL + "/join#" + cfg.Code
	svg, _ := qr.RenderSVG(joinURL)

	s := &Server{
		cfg:      cfg,
		limiter:  auth.NewAttemptLimiter(cfg.MaxAuthFails),
		ln:       ln,
		url:      joinURL,
		short:    shortURL,
		qrSVG:    svg,
		messages: []textRecord{},
		files:    []fileRecord{},
		fileMap:  make(map[string]fileRecord),
		subs:     make(map[chan sseEvent]struct{}),
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /", s.handlePage)
	mux.HandleFunc("GET /join", s.handlePage)
	mux.HandleFunc("POST /m/pair", s.handlePair)
	mux.HandleFunc("GET /m/events", s.handleEvents)
	mux.HandleFunc("POST /m/text", s.handleText)
	mux.HandleFunc("POST /m/upload", s.handleUpload)
	mux.HandleFunc("GET /m/file/{id}", s.handleDownload)
	mux.HandleFunc("POST /m/disconnect", s.handleDisconnect)

	s.httpSrv = &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
	}

	s.ttlTimer = time.AfterFunc(cfg.TTL, func() {
		s.mu.Lock()
		idle := !s.paired && !s.closed
		s.mu.Unlock()
		if idle {
			_ = s.Close()
		}
	})

	go func() {
		_ = s.httpSrv.Serve(ln)
	}()
	return s, nil
}

// URL returns the full QR-ready join URL including the #code fragment.
func (s *Server) URL() string { return s.url }

// ShortURL returns the base http://<ip>:<port> URL without the pairing code.
func (s *Server) ShortURL() string { return s.short }

// Port returns the bound TCP port.
func (s *Server) Port() int { return s.ln.Addr().(*net.TCPAddr).Port }

// QRSVG returns the SVG QR code encoding URL(), or empty if unavailable.
func (s *Server) QRSVG() string { return s.qrSVG }

// IsPaired reports whether a phone browser is currently connected.
func (s *Server) IsPaired() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.paired
}

// PeerName returns the connected phone's display name.
func (s *Server) PeerName() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.peerName
}

// Close shuts down the server and disconnects any active phone session.
func (s *Server) Close() error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	if s.ttlTimer != nil {
		s.ttlTimer.Stop()
	}
	s.emitLocked("unpaired", map[string]string{"reason": "closed"})
	for ch := range s.subs {
		close(ch)
		delete(s.subs, ch)
	}
	s.paired = false
	s.token = ""
	s.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	return s.httpSrv.Shutdown(ctx)
}

// PushText delivers a text message from the laptop to the connected phone browser.
func (s *Server) PushText(msgID, body string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.paired || s.closed {
		return errors.New("webpeer: no phone connected")
	}
	rec := textRecord{
		ID:        msgID,
		Direction: "in",
		Body:      body,
		Timestamp: time.Now().Format(time.RFC3339),
	}
	s.messages = append(s.messages, rec)
	if len(s.messages) > 100 {
		s.messages = s.messages[len(s.messages)-100:]
	}
	s.emitLocked("text", rec)
	return nil
}

// PushFile makes a file from the laptop available for immediate download/preview on the phone.
func (s *Server) PushFile(transferID, fileName, kind, localPath string) (uint64, error) {
	info, err := os.Stat(localPath)
	if err != nil {
		return 0, err
	}
	safeName, err := storage.SanitizeFilename(fileName)
	if err != nil {
		return 0, err
	}
	if kind == "" {
		kind = detectKind(safeName)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.paired || s.closed {
		return 0, errors.New("webpeer: no phone connected")
	}
	rec := fileRecord{
		TransferID:  transferID,
		Direction:   "in",
		FileName:    safeName,
		Kind:        kind,
		TotalSize:   uint64(info.Size()),
		DownloadURL: "/m/file/" + transferID,
		Timestamp:   time.Now().Format(time.RFC3339),
		localPath:   localPath,
	}
	s.files = append([]fileRecord{rec}, s.files...)
	if len(s.files) > 50 {
		s.files = s.files[:50]
	}
	s.fileMap[transferID] = rec
	s.emitLocked("file", rec)
	return uint64(info.Size()), nil
}

func (s *Server) emitLocked(name string, payload any) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return
	}
	ev := sseEvent{name: name, data: raw}
	for ch := range s.subs {
		select {
		case ch <- ev:
		default:
		}
	}
}

func (s *Server) handlePage(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(mobileHTML))
}

func (s *Server) handlePair(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Code string `json:"code"`
		Name string `json:"name"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON")
		return
	}

	s.mu.Lock()
	if s.closed || s.limiter.IsLocked() {
		s.mu.Unlock()
		writeErr(w, http.StatusLocked, "pairing locked due to failed attempts")
		return
	}
	if s.paired {
		s.mu.Unlock()
		writeErr(w, http.StatusConflict, "session already has 2 connected devices")
		return
	}
	codeMatch := len(req.Code) == len(s.cfg.Code) && subtle.ConstantTimeCompare([]byte(req.Code), []byte(s.cfg.Code)) == 1
	if !codeMatch {
		rem, locked := s.limiter.RecordFailure()
		s.mu.Unlock()
		if locked {
			go func() { _ = s.Close() }()
			writeErr(w, http.StatusLocked, "too many failed attempts; pairing locked")
			return
		}
		writeErr(w, http.StatusUnauthorized, fmt.Sprintf("invalid code (%d attempts remaining)", rem))
		return
	}
	if err := s.limiter.RecordSuccess(); err != nil {
		s.mu.Unlock()
		writeErr(w, http.StatusLocked, "pairing locked")
		return
	}

	tok, err := randomHex(32)
	if err != nil {
		s.mu.Unlock()
		writeErr(w, http.StatusInternalServerError, "could not create session token")
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = "Phone"
	}
	if len(name) > 40 {
		name = name[:40]
	}

	s.paired = true
	s.token = tok
	s.peerName = name
	if s.ttlTimer != nil {
		s.ttlTimer.Stop()
	}
	cb := s.cfg.Callbacks.OnPaired
	hostName := s.cfg.HostName
	s.mu.Unlock()

	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    tok,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
	})
	if cb != nil {
		cb(name)
	}
	writeJSON(w, http.StatusOK, map[string]string{
		"token":     tok,
		"host_name": hostName,
		"peer_name": name,
	})
}

func (s *Server) authenticate(r *http.Request) bool {
	cand := r.Header.Get("X-Knit-Token")
	if cand == "" {
		cand = r.URL.Query().Get("token")
	}
	if cand == "" {
		if c, err := r.Cookie(sessionCookieName); err == nil {
			cand = c.Value
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.paired || s.closed || cand == "" || len(cand) != len(s.token) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(cand), []byte(s.token)) == 1
}

func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	if !s.authenticate(r) {
		writeErr(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeErr(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	ch := make(chan sseEvent, 32)
	s.mu.Lock()
	snap, _ := json.Marshal(map[string]any{
		"messages": s.messages,
		"files":    s.files,
	})
	s.subs[ch] = struct{}{}
	s.mu.Unlock()

	defer func() {
		s.mu.Lock()
		delete(s.subs, ch)
		s.mu.Unlock()
	}()

	_, _ = fmt.Fprintf(w, "event: snapshot\ndata: %s\n\n", snap)
	flusher.Flush()

	heartbeat := time.NewTicker(15 * time.Second)
	defer heartbeat.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-heartbeat.C:
			_, _ = fmt.Fprint(w, ": ping\n\n")
			flusher.Flush()
		case ev, open := <-ch:
			if !open {
				return
			}
			_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev.name, ev.data)
			flusher.Flush()
		}
	}
}

func (s *Server) handleText(w http.ResponseWriter, r *http.Request) {
	if !s.authenticate(r) {
		writeErr(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	var req struct {
		Body string `json:"body"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	body := strings.TrimSpace(req.Body)
	if body == "" {
		writeErr(w, http.StatusBadRequest, "message cannot be empty")
		return
	}

	msgID, err := auth.GenerateID()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	rec := textRecord{
		ID:        msgID,
		Direction: "out",
		Body:      body,
		Timestamp: time.Now().Format(time.RFC3339),
	}

	s.mu.Lock()
	s.messages = append(s.messages, rec)
	if len(s.messages) > 100 {
		s.messages = s.messages[len(s.messages)-100:]
	}
	peerName := s.peerName
	cb := s.cfg.Callbacks.OnText
	s.mu.Unlock()

	if cb != nil {
		cb(msgID, peerName, body)
	}
	writeJSON(w, http.StatusOK, map[string]string{"msg_id": msgID})
}

func (s *Server) handleUpload(w http.ResponseWriter, r *http.Request) {
	if !s.authenticate(r) {
		writeErr(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	mr, err := r.MultipartReader()
	if err != nil {
		writeErr(w, http.StatusBadRequest, "expected multipart/form-data")
		return
	}

	stagingDir := filepath.Join(s.cfg.DestDir, storage.StagingDirName)
	if err := os.MkdirAll(stagingDir, 0o755); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}

	var savedName, finalPath string
	var totalSize uint64
	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		if part.FormName() != "file" {
			_ = part.Close()
			continue
		}

		safeName, err := storage.SanitizeFilename(part.FileName())
		if err != nil {
			_ = part.Close()
			writeErr(w, http.StatusBadRequest, "invalid filename")
			return
		}

		tmpFile, err := os.CreateTemp(stagingDir, "phone-*.knitpart")
		if err != nil {
			_ = part.Close()
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		tmpPath := tmpFile.Name()
		n, copyErr := io.Copy(tmpFile, part)
		_ = part.Close()
		closeErr := tmpFile.Close()
		if copyErr != nil || closeErr != nil {
			_ = os.Remove(tmpPath)
			writeErr(w, http.StatusInternalServerError, "failed to save uploaded file")
			return
		}

		dst, err := storage.ResolveCollisionPath(s.cfg.DestDir, safeName)
		if err != nil {
			_ = os.Remove(tmpPath)
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		if err := os.Rename(tmpPath, dst); err != nil {
			_ = os.Remove(tmpPath)
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		savedName = filepath.Base(dst)
		finalPath = dst
		totalSize = uint64(n)
		break
	}

	if finalPath == "" {
		writeErr(w, http.StatusBadRequest, "missing 'file' field")
		return
	}

	tid, _ := auth.GenerateID()
	kind := detectKind(savedName)
	rec := fileRecord{
		TransferID: tid,
		Direction:  "out",
		FileName:   savedName,
		Kind:       kind,
		TotalSize:  totalSize,
		Timestamp:  time.Now().Format(time.RFC3339),
	}

	s.mu.Lock()
	s.files = append([]fileRecord{rec}, s.files...)
	if len(s.files) > 50 {
		s.files = s.files[:50]
	}
	cb := s.cfg.Callbacks.OnFileReceived
	s.mu.Unlock()

	if cb != nil {
		cb(tid, savedName, kind, totalSize, finalPath)
	}
	writeJSON(w, http.StatusOK, rec)
}

func (s *Server) handleDownload(w http.ResponseWriter, r *http.Request) {
	if !s.authenticate(r) {
		writeErr(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	id := r.PathValue("id")
	s.mu.Lock()
	rec, ok := s.fileMap[id]
	s.mu.Unlock()
	if !ok || rec.localPath == "" {
		http.NotFound(w, r)
		return
	}

	f, err := os.Open(rec.localPath)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if ct := mime.TypeByExtension(filepath.Ext(rec.FileName)); ct != "" {
		w.Header().Set("Content-Type", ct)
	}
	if r.URL.Query().Get("inline") != "1" {
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, strings.ReplaceAll(rec.FileName, `"`, "")))
	}
	http.ServeContent(w, r, rec.FileName, info.ModTime(), f)
}

func (s *Server) handleDisconnect(w http.ResponseWriter, r *http.Request) {
	if !s.authenticate(r) {
		writeErr(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	s.mu.Lock()
	s.paired = false
	s.token = ""
	s.peerName = ""
	cb := s.cfg.Callbacks.OnUnpaired
	s.mu.Unlock()

	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
	})
	if cb != nil {
		cb("phone disconnected")
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "disconnected"})
}

func detectKind(name string) string {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".bmp", ".svg", ".heic":
		return "image"
	default:
		return "file"
	}
}

func randomHex(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}
