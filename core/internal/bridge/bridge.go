package bridge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"Knit/internal/auth"
	"Knit/internal/history"
	"Knit/internal/nat"
	"Knit/internal/role"
	"Knit/internal/session"
	"Knit/internal/storage"
	"Knit/internal/transport"
	"Knit/internal/webpeer"
)

const (
	// DefaultListenAddr binds the local UI bridge strictly to loopback.
	DefaultListenAddr = "127.0.0.1:8787"

	maxMessages  = 100
	maxCompleted = 50
	maxLogs      = 50
)

// MessageItem represents a sent or received text message in the UI feed.
type MessageItem struct {
	ID        string `json:"id"`
	Direction string `json:"direction"` // "out" or "in"
	PeerName  string `json:"peer_name"`
	Body      string `json:"body"`
	Acked     bool   `json:"acked"`
	Timestamp string `json:"timestamp"`
}

// TransferOfferView describes an incoming or outgoing pending transfer.
type TransferOfferView struct {
	TransferID  string `json:"transfer_id"`
	Direction   string `json:"direction"` // "out" or "in"
	FileName    string `json:"file_name"`
	Kind        string `json:"kind"`
	TotalSize   uint64 `json:"total_size"`
	TotalChunks uint64 `json:"total_chunks"`
	ChunksDone  uint64 `json:"chunks_done"`
	Resume      bool   `json:"resume"`
}

// ActiveTransferView tracks live chunk progress for an accepted transfer.
type ActiveTransferView struct {
	TransferID  string  `json:"transfer_id"`
	Direction   string  `json:"direction"` // "out" or "in"
	FileName    string  `json:"file_name"`
	Kind        string  `json:"kind"`
	TotalSize   uint64  `json:"total_size"`
	TotalChunks uint64  `json:"total_chunks"`
	ChunksDone  uint64  `json:"chunks_done"`
	BytesPerSec float64 `json:"bytes_per_sec"`
}

// CompletedFileView records a finished transfer.
type CompletedFileView struct {
	TransferID string `json:"transfer_id"`
	Direction  string `json:"direction"` // "out" or "in"
	FileName   string `json:"file_name"`
	Kind       string `json:"kind"`
	TotalSize  uint64 `json:"total_size"`
	FinalPath  string `json:"final_path,omitempty"`
	PreviewURL string `json:"preview_url,omitempty"`
	Timestamp  string `json:"timestamp"`
}

// LogEntry records notable session/error events for the UI activity drawer.
type LogEntry struct {
	Level     string `json:"level"` // "info", "warn", "error"
	Message   string `json:"message"`
	Timestamp string `json:"timestamp"`
}

// RoleRequestView describes an incoming ROLE_REQUEST awaiting Sender action.
type RoleRequestView struct {
	PeerName string `json:"peer_name"`
	Reason   string `json:"reason,omitempty"`
}

// AltInvite describes an additional reachable invite URI (e.g. public IPv6, UPnP/NAT-PMP, STUN).
type AltInvite struct {
	Label string `json:"label"`
	Code  string `json:"code"`
}

// Snapshot is the full state broadcast to connected Web UI clients via GET /api/state and SSE.
type Snapshot struct {
	Status             string              `json:"status"` // "disconnected", "listening", "connected"
	Mode               string              `json:"mode"`   // "", "host", "join"
	InviteCode         string              `json:"invite_code,omitempty"`
	AltInvites         []AltInvite         `json:"alt_invites"`
	NATStatus          string              `json:"nat_status,omitempty"`
	AutoAccept         bool                `json:"auto_accept"`
	PhoneURL           string              `json:"phone_url,omitempty"`
	PhoneShortURL      string              `json:"phone_short_url,omitempty"`
	PhoneQRSVG         string              `json:"phone_qr_svg,omitempty"`
	PhoneConnected     bool                `json:"phone_connected"`
	HostAddr           string              `json:"host_addr,omitempty"`
	LocalName          string              `json:"local_name,omitempty"`
	PeerName           string              `json:"peer_name,omitempty"`
	ConnID             string              `json:"conn_id,omitempty"`
	Role               string              `json:"role,omitempty"`
	RoleState          string              `json:"role_state,omitempty"`
	PendingRoleRequest *RoleRequestView    `json:"pending_role_request,omitempty"`
	DestDir            string              `json:"dest_dir"`
	PendingOffer       *TransferOfferView  `json:"pending_offer,omitempty"`
	ActiveTransfer     *ActiveTransferView `json:"active_transfer,omitempty"`
	Messages           []MessageItem       `json:"messages"`
	CompletedFiles     []CompletedFileView `json:"completed_files"`
	Logs               []LogEntry          `json:"logs"`
}

// Server exposes Knit's core session engine over a localhost-only HTTP + SSE API.
type Server struct {
	destDir string

	mu             sync.Mutex
	host           *session.Host
	client         *session.PeerSession
	webPeer        *webpeer.Server
	phoneConnected bool
	natMapping     *nat.Mapping
	stopEvents     context.CancelFunc
	state          Snapshot
	uploadDirs     map[string]string // transfer_id -> temp upload directory to remove after finish/abort
	subs           map[chan []byte]struct{}
	closed         bool

	httpServer *http.Server
	ln         net.Listener
}

// Config configures the local bridge. DestDir is only overridden in tests; production uses Downloads/Knit.
type Config struct {
	DestDir string
}

// NewServer creates a new bridge Server.
func NewServer(cfg Config) (*Server, error) {
	destDir := cfg.DestDir
	if destDir == "" {
		var err error
		destDir, err = storage.DefaultDestDir()
		if err != nil {
			return nil, err
		}
	}

	s := &Server{
		destDir:    destDir,
		uploadDirs: make(map[string]string),
		subs:       make(map[chan []byte]struct{}),
		state: Snapshot{
			Status:         "disconnected",
			DestDir:        destDir,
			AltInvites:     []AltInvite{},
			Messages:       []MessageItem{},
			CompletedFiles: []CompletedFileView{},
			Logs:           []LogEntry{},
		},
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", s.handleHealth)
	mux.HandleFunc("GET /api/state", s.handleState)
	mux.HandleFunc("GET /api/events", s.handleSSE)
	mux.HandleFunc("GET /api/preview", s.handlePreview)

	mux.HandleFunc("POST /api/host", s.handleHost)
	mux.HandleFunc("POST /api/join", s.handleJoin)
	mux.HandleFunc("POST /api/disconnect", s.handleDisconnect)

	mux.HandleFunc("POST /api/text", s.handleText)
	mux.HandleFunc("POST /api/file", s.handleFileUpload)

	mux.HandleFunc("POST /api/transfer/accept", s.handleTransferAccept)
	mux.HandleFunc("POST /api/transfer/reject", s.handleTransferReject)
	mux.HandleFunc("POST /api/transfer/pause", s.handleTransferPause)
	mux.HandleFunc("POST /api/transfer/abort", s.handleTransferAbort)

	mux.HandleFunc("POST /api/role/handoff", s.handleRoleHandoff)
	mux.HandleFunc("POST /api/role/request", s.handleRoleRequest)
	mux.HandleFunc("POST /api/role/accept", s.handleRoleAccept)
	mux.HandleFunc("POST /api/role/deny", s.handleRoleDeny)

	mux.Handle("/", newUIHandler())

	s.httpServer = &http.Server{
		Handler:           withLocalCORS(mux),
		ReadHeaderTimeout: 10 * time.Second,
	}
	return s, nil
}

// ListenAndServe binds strictly to a loopback address and serves HTTP requests until Close or error.
func (s *Server) ListenAndServe(addr string) error {
	if err := ensureLoopback(addr); err != nil {
		return err
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	s.mu.Lock()
	s.ln = ln
	s.mu.Unlock()
	err = s.httpServer.Serve(ln)
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

// Start starts serving in the background on a loopback address and returns the bound URL.
func (s *Server) Start(addr string) (string, error) {
	if err := ensureLoopback(addr); err != nil {
		return "", err
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	s.ln = ln
	s.mu.Unlock()
	go func() {
		_ = s.httpServer.Serve(ln)
	}()
	return "http://" + ln.Addr().String(), nil
}

// Close shuts down the HTTP bridge, any active Knit session, and temp upload files.
func (s *Server) Close() error {
	s.disconnectActive()

	s.mu.Lock()
	s.closed = true
	for ch := range s.subs {
		close(ch)
		delete(s.subs, ch)
	}
	s.cleanupAllUploadsLocked()
	s.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	return s.httpServer.Shutdown(ctx)
}

func ensureLoopback(addr string) error {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("bridge: invalid listen addr %q: %w", addr, err)
	}
	if strings.EqualFold(host, "localhost") {
		return nil
	}
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		return fmt.Errorf("bridge: refusing to bind non-loopback address %q (use 127.0.0.1)", addr)
	}
	return nil
}

func withLocalCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if isAllowedOrigin(origin) {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Vary", "Origin")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func isAllowedOrigin(origin string) bool {
	if origin == "" {
		return false
	}
	u, err := url.Parse(origin)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return false
	}
	h := u.Hostname()
	if strings.EqualFold(h, "localhost") {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func (s *Server) snapshotLocked() Snapshot {
	snap := s.state
	if s.state.PendingRoleRequest != nil {
		cp := *s.state.PendingRoleRequest
		snap.PendingRoleRequest = &cp
	}
	if s.state.PendingOffer != nil {
		cp := *s.state.PendingOffer
		snap.PendingOffer = &cp
	}
	if s.state.ActiveTransfer != nil {
		cp := *s.state.ActiveTransfer
		snap.ActiveTransfer = &cp
	}
	snap.AltInvites = make([]AltInvite, len(s.state.AltInvites))
	copy(snap.AltInvites, s.state.AltInvites)
	snap.Messages = make([]MessageItem, len(s.state.Messages))
	copy(snap.Messages, s.state.Messages)
	snap.CompletedFiles = make([]CompletedFileView, len(s.state.CompletedFiles))
	copy(snap.CompletedFiles, s.state.CompletedFiles)
	snap.Logs = make([]LogEntry, len(s.state.Logs))
	copy(snap.Logs, s.state.Logs)
	return snap
}

func (s *Server) broadcastLocked() {
	snap := s.snapshotLocked()
	raw, err := json.Marshal(snap)
	if err != nil {
		return
	}
	for ch := range s.subs {
		select {
		case ch <- raw:
		default:
			// Drop stale snapshot for slow consumer rather than blocking core events.
		}
	}
}

func (s *Server) appendLogLocked(level, msg string) {
	s.state.Logs = append(s.state.Logs, LogEntry{
		Level:     level,
		Message:   msg,
		Timestamp: time.Now().Format(time.RFC3339),
	})
	if len(s.state.Logs) > maxLogs {
		s.state.Logs = s.state.Logs[len(s.state.Logs)-maxLogs:]
	}
}

func (s *Server) activePeer() *session.PeerSession {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.client != nil {
		return s.client
	}
	if s.host != nil {
		return s.host.ActivePeer()
	}
	return nil
}

func (s *Server) disconnectActive() {
	s.mu.Lock()
	stop := s.stopEvents
	h := s.host
	c := s.client
	wp := s.webPeer
	nm := s.natMapping
	s.stopEvents = nil
	s.host = nil
	s.client = nil
	s.webPeer = nil
	s.phoneConnected = false
	s.natMapping = nil
	s.cleanupAllUploadsLocked()
	s.state.Status = "disconnected"
	s.state.Mode = ""
	s.state.InviteCode = ""
	s.state.AltInvites = []AltInvite{}
	s.state.NATStatus = ""
	s.state.AutoAccept = false
	s.state.PhoneURL = ""
	s.state.PhoneShortURL = ""
	s.state.PhoneQRSVG = ""
	s.state.PhoneConnected = false
	s.state.HostAddr = ""
	s.state.PeerName = ""
	s.state.ConnID = ""
	s.state.Role = ""
	s.state.RoleState = ""
	s.state.PendingRoleRequest = nil
	s.state.PendingOffer = nil
	s.state.ActiveTransfer = nil
	s.broadcastLocked()
	s.mu.Unlock()

	if stop != nil {
		stop()
	}
	if c != nil {
		_ = c.Close()
	}
	if h != nil {
		_ = h.Close()
	}
	if wp != nil {
		_ = wp.Close()
	}
	if nm != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		_ = nm.Close(ctx)
		cancel()
	}
}

func (s *Server) cleanupUploadLocked(transferID string) {
	if dir, ok := s.uploadDirs[transferID]; ok {
		delete(s.uploadDirs, transferID)
		go func() { _ = os.RemoveAll(dir) }()
	}
}

func (s *Server) cleanupAllUploadsLocked() {
	for id, dir := range s.uploadDirs {
		delete(s.uploadDirs, id)
		go func(d string) { _ = os.RemoveAll(d) }(dir)
	}
}

func (s *Server) watchEvents(ctx context.Context, ch <-chan session.Event, isHost bool) {
	for {
		select {
		case <-ctx.Done():
			return
		case ev := <-ch:
			s.applyEvent(ev, isHost)
		}
	}
}

func (s *Server) applyEvent(ev session.Event, isHost bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	switch ev.Type {
	case session.EventConnected:
		s.state.Status = "connected"
		s.state.PeerName = ev.PeerName
		s.state.Role = string(ev.Role)
		s.state.RoleState = string(role.StateIdle)
		if p := s.peerLocked(); p != nil {
			s.state.ConnID = p.ConnID()
		}
		s.appendLogLocked("info", fmt.Sprintf("Connected to %q (%s)", ev.PeerName, ev.Role))

	case session.EventDisconnected:
		if isHost && s.host != nil {
			s.state.Status = "listening"
		} else {
			s.state.Status = "disconnected"
			s.state.Mode = ""
		}
		s.state.PeerName = ""
		s.state.ConnID = ""
		s.state.Role = ""
		s.state.RoleState = ""
		s.state.PendingRoleRequest = nil
		s.state.PendingOffer = nil
		s.state.ActiveTransfer = nil
		s.cleanupAllUploadsLocked()
		s.appendLogLocked("warn", "Peer disconnected")

	case session.EventTextReceived:
		s.state.Messages = append(s.state.Messages, MessageItem{
			ID:        ev.MsgID,
			Direction: "in",
			PeerName:  ev.PeerName,
			Body:      ev.Body,
			Acked:     true,
			Timestamp: time.Now().Format(time.RFC3339),
		})
		if len(s.state.Messages) > maxMessages {
			s.state.Messages = s.state.Messages[len(s.state.Messages)-maxMessages:]
		}

	case session.EventTextAck:
		for i := len(s.state.Messages) - 1; i >= 0; i-- {
			if s.state.Messages[i].ID == ev.MsgID {
				s.state.Messages[i].Acked = true
				break
			}
		}

	case session.EventRoleChanged:
		s.state.Role = string(ev.Role)
		s.state.RoleState = string(role.StateIdle)
		s.state.PendingRoleRequest = nil
		s.appendLogLocked("info", fmt.Sprintf("Role changed to %s (%s)", ev.Role, ev.Reason))

	case session.EventRoleRequested:
		s.state.PendingRoleRequest = &RoleRequestView{
			PeerName: ev.PeerName,
			Reason:   ev.Reason,
		}
		s.state.RoleState = string(role.StateRequestPending)
		s.appendLogLocked("info", fmt.Sprintf("%q requested SENDER role", ev.PeerName))

	case session.EventRoleDenied:
		s.state.RoleState = string(role.StateIdle)
		msg := fmt.Sprintf("%q denied your role request", ev.PeerName)
		if ev.Reason != "" {
			msg += ": " + ev.Reason
		}
		s.appendLogLocked("warn", msg)

	case session.EventTransferOffer:
		s.state.PendingOffer = &TransferOfferView{
			TransferID:  ev.TransferID,
			Direction:   "in",
			FileName:    ev.FileName,
			Kind:        ev.Kind,
			TotalSize:   ev.TotalSize,
			TotalChunks: ev.TotalChunks,
			ChunksDone:  ev.ChunksDone,
			Resume:      ev.Resume,
		}
		s.appendLogLocked("info", fmt.Sprintf("Incoming %s %q (%d chunks)", ev.Kind, ev.FileName, ev.TotalChunks))

	case session.EventTransferOffered:
		s.state.PendingOffer = &TransferOfferView{
			TransferID:  ev.TransferID,
			Direction:   "out",
			FileName:    ev.FileName,
			Kind:        ev.Kind,
			TotalSize:   ev.TotalSize,
			TotalChunks: ev.TotalChunks,
		}

	case session.EventTransferRejected:
		s.state.PendingOffer = nil
		s.state.ActiveTransfer = nil
		s.cleanupUploadLocked(ev.TransferID)
		s.appendLogLocked("warn", fmt.Sprintf("Transfer %q rejected: %s", ev.FileName, ev.Reason))

	case session.EventTransferProgress:
		dir := "in"
		kind := "file"
		if s.state.ActiveTransfer != nil {
			dir = s.state.ActiveTransfer.Direction
			kind = s.state.ActiveTransfer.Kind
		} else if s.state.PendingOffer != nil && s.state.PendingOffer.TransferID == ev.TransferID {
			dir = s.state.PendingOffer.Direction
			kind = s.state.PendingOffer.Kind
		}
		s.state.PendingOffer = nil
		s.state.ActiveTransfer = &ActiveTransferView{
			TransferID:  ev.TransferID,
			Direction:   dir,
			FileName:    ev.FileName,
			Kind:        kind,
			TotalSize:   ev.TotalSize,
			TotalChunks: ev.TotalChunks,
			ChunksDone:  ev.ChunksDone,
			BytesPerSec: ev.BytesPerSec,
		}

	case session.EventTransferDone:
		dir := "in"
		kind := "file"
		if s.state.ActiveTransfer != nil && s.state.ActiveTransfer.TransferID == ev.TransferID {
			dir = s.state.ActiveTransfer.Direction
			kind = s.state.ActiveTransfer.Kind
		} else if s.state.PendingOffer != nil && s.state.PendingOffer.TransferID == ev.TransferID {
			dir = s.state.PendingOffer.Direction
			kind = s.state.PendingOffer.Kind
		}
		s.state.PendingOffer = nil
		s.state.ActiveTransfer = nil
		s.cleanupUploadLocked(ev.TransferID)

		item := CompletedFileView{
			TransferID: ev.TransferID,
			Direction:  dir,
			FileName:   ev.FileName,
			Kind:       kind,
			TotalSize:  ev.TotalSize,
			FinalPath:  ev.FinalPath,
			Timestamp:  time.Now().Format(time.RFC3339),
		}
		if dir == "in" && ev.FinalPath != "" && isImageFilename(filepath.Base(ev.FinalPath)) {
			item.PreviewURL = "/api/preview?name=" + url.QueryEscape(filepath.Base(ev.FinalPath))
		}
		s.state.CompletedFiles = append([]CompletedFileView{item}, s.state.CompletedFiles...)
		if len(s.state.CompletedFiles) > maxCompleted {
			s.state.CompletedFiles = s.state.CompletedFiles[:maxCompleted]
		}
		_ = history.Append(s.destDir, history.Entry{
			Direction:  dir,
			PeerName:   ev.PeerName,
			TransferID: ev.TransferID,
			FileName:   ev.FileName,
			Kind:       kind,
			TotalSize:  ev.TotalSize,
			FinalPath:  ev.FinalPath,
			Status:     "completed",
		})
		s.appendLogLocked("info", fmt.Sprintf("Completed %s %q", dir, ev.FileName))

	case session.EventTransferAborted:
		s.state.PendingOffer = nil
		s.state.ActiveTransfer = nil
		s.cleanupUploadLocked(ev.TransferID)
		action := "paused"
		if ev.Rollback {
			action = "rolled back"
		}
		status := "paused"
		if ev.Rollback {
			status = "aborted"
		}
		_ = history.Append(s.destDir, history.Entry{
			Direction:  "in",
			PeerName:   ev.PeerName,
			TransferID: ev.TransferID,
			FileName:   ev.FileName,
			Status:     status,
			Reason:     ev.Reason,
		})
		s.appendLogLocked("warn", fmt.Sprintf("Transfer %s (%s)", action, ev.Reason))

	case session.EventRejected:
		s.appendLogLocked("warn", "Rejected connection: "+ev.Reason)

	case session.EventLocked:
		s.state.Status = "disconnected"
		s.state.InviteCode = ""
		s.appendLogLocked("error", "Pairing locked: "+ev.Reason)

	case session.EventTTLExpired:
		s.state.Status = "disconnected"
		s.state.InviteCode = ""
		s.appendLogLocked("warn", "Invite code TTL expired")

	case session.EventError:
		msg := ev.Reason
		if msg == "" && ev.Err != nil {
			msg = ev.Err.Error()
		}
		if msg != "" {
			s.appendLogLocked("error", msg)
		}
	}

	if p := s.peerLocked(); p != nil {
		s.state.Role = string(p.Role())
		s.state.RoleState = string(p.RoleState())
	}
	s.broadcastLocked()
}

func (s *Server) peerLocked() *session.PeerSession {
	if s.client != nil {
		return s.client
	}
	if s.host != nil {
		return s.host.ActivePeer()
	}
	return nil
}

// --- HTTP Handlers ---

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleState(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	snap := s.snapshotLocked()
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, snap)
}

func (s *Server) handleSSE(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeErr(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	ch := make(chan []byte, 16)
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.subs[ch] = struct{}{}
	initial, _ := json.Marshal(s.snapshotLocked())
	s.mu.Unlock()

	defer func() {
		s.mu.Lock()
		delete(s.subs, ch)
		s.mu.Unlock()
	}()

	_, _ = fmt.Fprintf(w, "event: snapshot\ndata: %s\n\n", initial)
	flusher.Flush()

	keepalive := time.NewTicker(20 * time.Second)
	defer keepalive.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case data, ok := <-ch:
			if !ok {
				return
			}
			_, _ = fmt.Fprintf(w, "event: snapshot\ndata: %s\n\n", data)
			flusher.Flush()
		case <-keepalive.C:
			_, _ = fmt.Fprint(w, ": ping\n\n")
			flusher.Flush()
		}
	}
}

func (s *Server) handlePreview(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get("name")
	safe, err := storage.SanitizeFilename(name)
	if err != nil || !isImageFilename(safe) {
		writeErr(w, http.StatusBadRequest, "invalid image name")
		return
	}
	full := filepath.Join(s.destDir, safe)
	if filepath.Dir(full) != filepath.Clean(s.destDir) {
		writeErr(w, http.StatusBadRequest, "invalid path")
		return
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeFile(w, r, full)
}

func isImageFilename(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".bmp", ".avif":
		return true
	default:
		return false
	}
}

type hostReq struct {
	Bind          string `json:"bind"`
	Port          int    `json:"port"`
	AdvertiseHost string `json:"advertise_host"`
	Name          string `json:"name"`
	TTL           string `json:"ttl"`
	UPnP          bool   `json:"upnp"`
	STUN          bool   `json:"stun"`
	STUNServer    string `json:"stun_server"`
	AutoAccept    bool   `json:"auto_accept"`
	EnablePhone   bool   `json:"enable_phone"`
}

func (s *Server) handleHost(w http.ResponseWriter, r *http.Request) {
	var req hostReq
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&req)
	}
	if req.Bind == "" {
		req.Bind = "0.0.0.0"
	}
	if req.Port == 0 {
		req.Port = 9443
	}
	if req.Name == "" {
		req.Name = defaultHostname("host")
	}
	ttl := session.DefaultPairingTTL
	if req.TTL != "" {
		parsed, err := time.ParseDuration(req.TTL)
		if err != nil || parsed <= 0 {
			writeErr(w, http.StatusBadRequest, "invalid ttl duration (example: 10m)")
			return
		}
		ttl = parsed
	}

	s.disconnectActive()

	bindAddr := net.JoinHostPort(req.Bind, strconv.Itoa(req.Port))
	h, err := session.StartHost(bindAddr, strings.TrimSpace(req.AdvertiseHost), session.Config{
		PeerName:   req.Name,
		PairingTTL: ttl,
		DestDir:    s.destDir,
		AutoAccept: req.AutoAccept,
	})
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	inv := h.Invite()
	addrs := transport.DetectLocalAddresses()
	altInvites := []AltInvite{}
	var natNotes []string
	var mapping *nat.Mapping

	if addrs.PublicIPv6 != "" && addrs.PublicIPv6 != inv.Host {
		v6Inv := inv
		v6Inv.Host = addrs.PublicIPv6
		if code, e := v6Inv.Encode(); e == nil {
			altInvites = append(altInvites, AltInvite{Label: "Public IPv6", Code: code})
		}
	}

	if req.UPnP {
		natCtx, cancelNAT := context.WithTimeout(r.Context(), 6*time.Second)
		m, mErr := nat.MapPort(natCtx, "UDP", addrs.LANIPv4, inv.Port, inv.Port, maxDuration(ttl, 30*time.Minute), "Knit P2P")
		cancelNAT()
		if mErr != nil {
			natNotes = append(natNotes, "UPnP/NAT-PMP failed: "+mErr.Error())
		} else {
			mapping = m
			natNotes = append(natNotes, fmt.Sprintf("%s mapped UDP %d -> %d", m.Method, m.ExternalPort, m.InternalPort))
			if m.ExternalIP != "" && m.ExternalIP != inv.Host {
				extInv := inv
				extInv.Host = m.ExternalIP
				extInv.Port = m.ExternalPort
				if code, e := extInv.Encode(); e == nil {
					altInvites = append(altInvites, AltInvite{Label: "Public (" + m.Method + ")", Code: code})
				}
			}
		}
	}

	if req.STUN {
		var servers []string
		if s := strings.TrimSpace(req.STUNServer); s != "" {
			servers = []string{s}
		}
		stunCtx, cancelSTUN := context.WithTimeout(r.Context(), 5*time.Second)
		ep, srv, sErr := nat.DiscoverPublicEndpoint(stunCtx, servers)
		cancelSTUN()
		if sErr != nil {
			natNotes = append(natNotes, "STUN failed: "+sErr.Error())
		} else {
			natNotes = append(natNotes, fmt.Sprintf("STUN (%s) sees %s", srv, ep.String()))
			if ep.IP != nil {
				stunInv := inv
				stunInv.Host = ep.IP.String()
				if mapping != nil {
					stunInv.Port = mapping.ExternalPort
				}
				if stunInv.Host != inv.Host {
					if code, e := stunInv.Encode(); e == nil {
						altInvites = append(altInvites, AltInvite{Label: "Public (STUN)", Code: code})
					}
				}
			}
		}
	}

	var wp *webpeer.Server
	if req.EnablePhone && inv.Code != "" {
		advIP := addrs.LANIPv4
		if advIP == "" {
			advIP = inv.Host
		}
		var wpErr error
		wp, wpErr = webpeer.Start(webpeer.Config{
			ListenAddr:    "0.0.0.0:0",
			AdvertiseHost: advIP,
			Code:          inv.Code,
			HostName:      req.Name,
			DestDir:       s.destDir,
			TTL:           ttl,
			Callbacks: webpeer.Callbacks{
				OnPaired: func(peerName string) {
					s.mu.Lock()
					s.phoneConnected = true
					s.state.PhoneConnected = true
					s.state.Status = "connected"
					s.state.PeerName = peerName
					s.state.Role = string(role.Sender)
					s.state.RoleState = string(role.StateIdle)
					s.state.Messages = []MessageItem{}
					s.appendLogLocked("info", fmt.Sprintf("Phone browser %q connected over LAN", peerName))
					s.broadcastLocked()
					s.mu.Unlock()
				},
				OnUnpaired: func(reason string) {
					s.mu.Lock()
					s.phoneConnected = false
					s.state.PhoneConnected = false
					if s.host != nil {
						s.state.Status = "listening"
					} else {
						s.state.Status = "disconnected"
					}
					s.state.PeerName = ""
					s.state.Role = ""
					s.state.RoleState = ""
					s.appendLogLocked("warn", "Phone disconnected: "+reason)
					s.broadcastLocked()
					s.mu.Unlock()
				},
				OnText: func(msgID, peerName, body string) {
					s.mu.Lock()
					s.state.Messages = append(s.state.Messages, MessageItem{
						ID:        msgID,
						Direction: "in",
						PeerName:  peerName,
						Body:      body,
						Acked:     true,
						Timestamp: time.Now().Format(time.RFC3339),
					})
					if len(s.state.Messages) > maxMessages {
						s.state.Messages = s.state.Messages[len(s.state.Messages)-maxMessages:]
					}
					s.broadcastLocked()
					s.mu.Unlock()
				},
				OnFileReceived: func(transferID, fileName, kind string, totalSize uint64, finalPath string) {
					s.mu.Lock()
					item := CompletedFileView{
						TransferID: transferID,
						Direction:  "in",
						FileName:   fileName,
						Kind:       kind,
						TotalSize:  totalSize,
						FinalPath:  finalPath,
						Timestamp:  time.Now().Format(time.RFC3339),
					}
					if finalPath != "" && isImageFilename(filepath.Base(finalPath)) {
						item.PreviewURL = "/api/preview?name=" + url.QueryEscape(filepath.Base(finalPath))
					}
					s.state.CompletedFiles = append([]CompletedFileView{item}, s.state.CompletedFiles...)
					if len(s.state.CompletedFiles) > maxCompleted {
						s.state.CompletedFiles = s.state.CompletedFiles[:maxCompleted]
					}
					_ = history.Append(s.destDir, history.Entry{
						Direction:  "in",
						PeerName:   s.state.PeerName,
						TransferID: transferID,
						FileName:   fileName,
						Kind:       kind,
						TotalSize:  totalSize,
						FinalPath:  finalPath,
						Status:     "completed",
					})
					s.appendLogLocked("info", fmt.Sprintf("Received %q from phone", fileName))
					s.broadcastLocked()
					s.mu.Unlock()
				},
			},
		})
		if wpErr != nil {
			natNotes = append(natNotes, "Phone browser server failed: "+wpErr.Error())
		} else {
			natNotes = append(natNotes, "Phone browser ready at "+wp.ShortURL())
		}
	}

	ctx, cancel := context.WithCancel(context.Background())
	s.mu.Lock()
	s.host = h
	s.webPeer = wp
	s.phoneConnected = false
	s.natMapping = mapping
	s.stopEvents = cancel
	s.state.Status = "listening"
	s.state.Mode = "host"
	s.state.InviteCode = h.InviteCode()
	s.state.AltInvites = altInvites
	s.state.NATStatus = strings.Join(natNotes, " · ")
	s.state.AutoAccept = req.AutoAccept
	s.state.PhoneConnected = false
	if wp != nil {
		s.state.PhoneURL = wp.URL()
		s.state.PhoneShortURL = wp.ShortURL()
		s.state.PhoneQRSVG = wp.QRSVG()
	} else {
		s.state.PhoneURL = ""
		s.state.PhoneShortURL = ""
		s.state.PhoneQRSVG = ""
	}
	s.state.HostAddr = h.Addr()
	s.state.LocalName = req.Name
	s.state.Role = string(role.Sender)
	s.state.RoleState = string(role.StateIdle)
	s.state.Messages = []MessageItem{}
	s.state.PendingOffer = nil
	s.state.ActiveTransfer = nil
	s.state.PendingRoleRequest = nil
	s.appendLogLocked("info", fmt.Sprintf("Hosting on %s (TTL %s)", h.Addr(), ttl))
	if s.state.NATStatus != "" {
		s.appendLogLocked("info", s.state.NATStatus)
	}
	snap := s.snapshotLocked()
	s.broadcastLocked()
	s.mu.Unlock()

	go s.watchEvents(ctx, h.Events(), true)
	writeJSON(w, http.StatusOK, snap)
}

func maxDuration(a, b time.Duration) time.Duration {
	if a > b {
		return a
	}
	return b
}

type joinReq struct {
	Code       string `json:"code"`
	Addr       string `json:"addr"`
	Token      string `json:"token"`
	FP         string `json:"fp"`
	Name       string `json:"name"`
	AutoAccept bool   `json:"auto_accept"`
}

func (s *Server) handleJoin(w http.ResponseWriter, r *http.Request) {
	var req joinReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if req.Name == "" {
		req.Name = defaultHostname("client")
	}

	var inv auth.Invite
	var err error
	if strings.TrimSpace(req.Code) != "" {
		inv, err = auth.ParseInvite(req.Code)
	} else {
		inv, err = auth.ParseInviteParts(req.Addr, req.Token, req.FP)
	}
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	s.disconnectActive()

	dialCtx, cancelDial := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancelDial()

	ps, err := session.Join(dialCtx, inv, session.Config{
		PeerName:   req.Name,
		DestDir:    s.destDir,
		AutoAccept: req.AutoAccept,
	})
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}

	ctx, cancel := context.WithCancel(context.Background())
	s.mu.Lock()
	s.client = ps
	s.stopEvents = cancel
	s.state.Status = "connected"
	s.state.Mode = "join"
	s.state.InviteCode = ""
	s.state.AltInvites = []AltInvite{}
	s.state.NATStatus = ""
	s.state.AutoAccept = req.AutoAccept
	s.state.HostAddr = inv.Addr()
	s.state.LocalName = req.Name
	s.state.PeerName = ps.PeerName()
	s.state.ConnID = ps.ConnID()
	s.state.Role = string(ps.Role())
	s.state.RoleState = string(ps.RoleState())
	s.state.Messages = []MessageItem{}
	s.state.PendingOffer = nil
	s.state.ActiveTransfer = nil
	s.state.PendingRoleRequest = nil
	s.appendLogLocked("info", fmt.Sprintf("Connected to %q at %s", ps.PeerName(), inv.Addr()))
	snap := s.snapshotLocked()
	s.broadcastLocked()
	s.mu.Unlock()

	go s.watchEvents(ctx, ps.Events(), false)
	writeJSON(w, http.StatusOK, snap)
}

func (s *Server) handleDisconnect(w http.ResponseWriter, _ *http.Request) {
	s.disconnectActive()
	s.mu.Lock()
	snap := s.snapshotLocked()
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, snap)
}

func (s *Server) handleText(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Body string `json:"body"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	s.mu.Lock()
	wp := s.webPeer
	phoneOn := s.phoneConnected
	s.mu.Unlock()
	if phoneOn && wp != nil {
		id, err := auth.GenerateID()
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		if err := wp.PushText(id, req.Body); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		s.mu.Lock()
		s.state.Messages = append(s.state.Messages, MessageItem{
			ID:        id,
			Direction: "out",
			PeerName:  s.state.LocalName,
			Body:      req.Body,
			Acked:     true,
			Timestamp: time.Now().Format(time.RFC3339),
		})
		if len(s.state.Messages) > maxMessages {
			s.state.Messages = s.state.Messages[len(s.state.Messages)-maxMessages:]
		}
		s.broadcastLocked()
		s.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]string{"msg_id": id})
		return
	}

	p := s.activePeer()
	if p == nil {
		writeErr(w, http.StatusConflict, "not connected to a peer")
		return
	}
	id, err := p.SendText(req.Body)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	s.mu.Lock()
	s.state.Messages = append(s.state.Messages, MessageItem{
		ID:        id,
		Direction: "out",
		PeerName:  s.state.LocalName,
		Body:      req.Body,
		Acked:     false,
		Timestamp: time.Now().Format(time.RFC3339),
	})
	if len(s.state.Messages) > maxMessages {
		s.state.Messages = s.state.Messages[len(s.state.Messages)-maxMessages:]
	}
	s.broadcastLocked()
	s.mu.Unlock()

	writeJSON(w, http.StatusOK, map[string]string{"msg_id": id})
}

func (s *Server) handleFileUpload(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	wp := s.webPeer
	phoneOn := s.phoneConnected
	s.mu.Unlock()

	p := s.activePeer()
	if !phoneOn && p == nil {
		writeErr(w, http.StatusConflict, "not connected to a peer")
		return
	}
	if !phoneOn && p.Role() != role.Sender {
		writeErr(w, http.StatusForbidden, session.ErrRoleViolation.Error())
		return
	}

	mr, err := r.MultipartReader()
	if err != nil {
		writeErr(w, http.StatusBadRequest, "expected multipart/form-data upload")
		return
	}

	var tmpDir, tmpPath, safeName string
	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			if tmpDir != "" {
				_ = os.RemoveAll(tmpDir)
			}
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		if part.FormName() != "file" {
			_ = part.Close()
			continue
		}

		safeName, err = storage.SanitizeFilename(part.FileName())
		if err != nil {
			_ = part.Close()
			writeErr(w, http.StatusBadRequest, "invalid filename")
			return
		}
		tmpDir, err = os.MkdirTemp("", "knit-upload-*")
		if err != nil {
			_ = part.Close()
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		tmpPath = filepath.Join(tmpDir, safeName)
		out, err := os.Create(tmpPath)
		if err != nil {
			_ = part.Close()
			_ = os.RemoveAll(tmpDir)
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		_, copyErr := io.Copy(out, part)
		_ = part.Close()
		closeErr := out.Close()
		if copyErr != nil || closeErr != nil {
			_ = os.RemoveAll(tmpDir)
			writeErr(w, http.StatusInternalServerError, "failed to save upload temp file")
			return
		}
		break
	}

	if tmpPath == "" {
		writeErr(w, http.StatusBadRequest, "missing 'file' form field")
		return
	}

	if phoneOn && wp != nil {
		tid, err := auth.GenerateID()
		if err != nil {
			_ = os.RemoveAll(tmpDir)
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		kind := "file"
		if isImageFilename(safeName) {
			kind = "image"
		}
		sz, err := wp.PushFile(tid, safeName, kind, tmpPath)
		if err != nil {
			_ = os.RemoveAll(tmpDir)
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		s.mu.Lock()
		s.uploadDirs[tid] = tmpDir
		s.state.CompletedFiles = append([]CompletedFileView{{
			TransferID: tid,
			Direction:  "out",
			FileName:   safeName,
			Kind:       kind,
			TotalSize:  sz,
			Timestamp:  time.Now().Format(time.RFC3339),
		}}, s.state.CompletedFiles...)
		if len(s.state.CompletedFiles) > maxCompleted {
			s.state.CompletedFiles = s.state.CompletedFiles[:maxCompleted]
		}
		_ = history.Append(s.destDir, history.Entry{
			Direction:  "out",
			PeerName:   s.state.PeerName,
			TransferID: tid,
			FileName:   safeName,
			Kind:       kind,
			TotalSize:  sz,
			Status:     "completed",
		})
		s.appendLogLocked("info", fmt.Sprintf("Sent %q to phone", safeName))
		s.broadcastLocked()
		s.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]string{
			"transfer_id": tid,
			"file_name":   safeName,
		})
		return
	}

	tid, err := p.SendFile(tmpPath)
	if err != nil {
		_ = os.RemoveAll(tmpDir)
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	s.mu.Lock()
	s.uploadDirs[tid] = tmpDir
	s.broadcastLocked()
	s.mu.Unlock()

	writeJSON(w, http.StatusOK, map[string]string{
		"transfer_id": tid,
		"file_name":   safeName,
	})
}

func (s *Server) handleTransferAccept(w http.ResponseWriter, _ *http.Request) {
	p := s.activePeer()
	if p == nil {
		writeErr(w, http.StatusConflict, "not connected")
		return
	}
	if err := p.AcceptTransfer(); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.mu.Lock()
	if s.state.PendingOffer != nil {
		po := s.state.PendingOffer
		s.state.PendingOffer = nil
		s.state.ActiveTransfer = &ActiveTransferView{
			TransferID:  po.TransferID,
			Direction:   po.Direction,
			FileName:    po.FileName,
			Kind:        po.Kind,
			TotalSize:   po.TotalSize,
			TotalChunks: po.TotalChunks,
			ChunksDone:  po.ChunksDone,
		}
	}
	s.broadcastLocked()
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]string{"status": "accepted"})
}

func (s *Server) handleTransferReject(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Reason string `json:"reason"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&req)
	}
	p := s.activePeer()
	if p == nil {
		writeErr(w, http.StatusConflict, "not connected")
		return
	}
	if err := p.RejectTransfer(req.Reason); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.mu.Lock()
	s.state.PendingOffer = nil
	s.broadcastLocked()
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]string{"status": "rejected"})
}

func (s *Server) handleTransferPause(w http.ResponseWriter, _ *http.Request) {
	p := s.activePeer()
	if p == nil {
		writeErr(w, http.StatusConflict, "not connected")
		return
	}
	if err := p.PauseTransfer(); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "paused"})
}

func (s *Server) handleTransferAbort(w http.ResponseWriter, _ *http.Request) {
	p := s.activePeer()
	if p == nil {
		writeErr(w, http.StatusConflict, "not connected")
		return
	}
	if err := p.AbortTransfer(); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "aborted"})
}

func (s *Server) handleRoleHandoff(w http.ResponseWriter, _ *http.Request) {
	p := s.activePeer()
	if p == nil {
		writeErr(w, http.StatusConflict, "not connected")
		return
	}
	if err := p.HandoffRole(); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.mu.Lock()
	s.state.RoleState = string(p.RoleState())
	s.broadcastLocked()
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]string{"status": "handoff_sent"})
}

func (s *Server) handleRoleRequest(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Reason string `json:"reason"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&req)
	}
	p := s.activePeer()
	if p == nil {
		writeErr(w, http.StatusConflict, "not connected")
		return
	}
	if err := p.RequestRole(req.Reason); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.mu.Lock()
	s.state.RoleState = string(p.RoleState())
	s.broadcastLocked()
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]string{"status": "requested"})
}

func (s *Server) handleRoleAccept(w http.ResponseWriter, _ *http.Request) {
	p := s.activePeer()
	if p == nil {
		writeErr(w, http.StatusConflict, "not connected")
		return
	}
	if err := p.AcceptRole(); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.mu.Lock()
	s.state.PendingRoleRequest = nil
	s.state.Role = string(p.Role())
	s.state.RoleState = string(p.RoleState())
	s.broadcastLocked()
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]string{"status": "accepted"})
}

func (s *Server) handleRoleDeny(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Reason string `json:"reason"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&req)
	}
	p := s.activePeer()
	if p == nil {
		writeErr(w, http.StatusConflict, "not connected")
		return
	}
	if err := p.DenyRole(req.Reason); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.mu.Lock()
	s.state.PendingRoleRequest = nil
	s.state.RoleState = string(p.RoleState())
	s.broadcastLocked()
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]string{"status": "denied"})
}

func defaultHostname(fallback string) string {
	h, err := os.Hostname()
	if err != nil || h == "" {
		return fallback
	}
	return h
}
