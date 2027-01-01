package signal

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"Knit/internal/auth"
	"Knit/internal/qr"
)

const (
	// DefaultRoomTTL bounds how long an unpaired room stays open.
	DefaultRoomTTL = 15 * time.Minute
	// DefaultMaxFailAttempts matches Knit's 5-attempt lockout policy.
	DefaultMaxFailAttempts = 5
	// DefaultFailWindow resets per-IP failed join counters after inactivity.
	DefaultFailWindow = 10 * time.Minute
)

// ICEServer matches the browser RTCIceServer JSON format.
type ICEServer struct {
	URLs       []string `json:"urls"`
	Username   string   `json:"username,omitempty"`
	Credential string   `json:"credential,omitempty"`
}

// Config configures the stateless WebSocket signaling + optional relay server.
type Config struct {
	AllowedOrigins  []string // Empty allows all origins.
	RoomTTL         time.Duration
	EnableRelay     bool
	MaxFailAttempts int
	FailWindow      time.Duration
	ICEServers      []ICEServer
}

type clientMsg struct {
	Type    string          `json:"type"`
	Code    string          `json:"code,omitempty"`
	Name    string          `json:"name,omitempty"`
	Payload json.RawMessage `json:"payload,omitempty"`
}

type peer struct {
	ws   *WSConn
	name string
	ip   string
}

type room struct {
	code      string
	createdAt time.Time
	host      *peer
	guest     *peer
}

type ipFailState struct {
	fails     int
	firstFail time.Time
	lockedOut time.Time
}

// Server coordinates 2-device WebRTC signaling rooms by 7-character ASCII code
// and optionally forwards opaque E2E-encrypted binary relay chunks in memory.
type Server struct {
	cfg Config

	mu    sync.Mutex
	rooms map[string]*room
	fails map[string]*ipFailState

	mux  *http.ServeMux
	done chan struct{}
	once sync.Once
}

// NewServer creates a signaling server ready to mount on an http.Server.
func NewServer(cfg Config) *Server {
	if cfg.RoomTTL <= 0 {
		cfg.RoomTTL = DefaultRoomTTL
	}
	if cfg.MaxFailAttempts <= 0 {
		cfg.MaxFailAttempts = DefaultMaxFailAttempts
	}
	if cfg.FailWindow <= 0 {
		cfg.FailWindow = DefaultFailWindow
	}
	if len(cfg.ICEServers) == 0 {
		cfg.ICEServers = []ICEServer{
			{URLs: []string{
				"stun:stun.l.google.com:19302",
				"stun:stun1.l.google.com:19302",
				"stun:stun.cloudflare.com:3478",
			}},
		}
	}

	s := &Server{
		cfg:   cfg,
		rooms: make(map[string]*room),
		fails: make(map[string]*ipFailState),
		mux:   http.NewServeMux(),
		done:  make(chan struct{}),
	}

	s.mux.HandleFunc("GET /health", s.handleHealth)
	s.mux.HandleFunc("GET /ice", s.handleICE)
	s.mux.HandleFunc("GET /qr", s.handleQR)
	s.mux.HandleFunc("GET /ws", s.handleWS)

	go s.reapLoop()
	return s
}

// Handler returns the HTTP handler with CORS headers applied.
func (s *Server) Handler() http.Handler {
	return s.withCORS(s.mux)
}

// Close stops background reaping and closes all active room sockets.
func (s *Server) Close() {
	s.once.Do(func() {
		close(s.done)
		s.mu.Lock()
		var conns []*WSConn
		for code, r := range s.rooms {
			if r.host != nil {
				conns = append(conns, r.host.ws)
			}
			if r.guest != nil {
				conns = append(conns, r.guest.ws)
			}
			delete(s.rooms, code)
		}
		s.mu.Unlock()
		for _, c := range conns {
			_ = c.Close()
		}
	})
}

func (s *Server) reapLoop() {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-s.done:
			return
		case now := <-ticker.C:
			var expired []*WSConn
			s.mu.Lock()
			for code, r := range s.rooms {
				if r.guest == nil && now.Sub(r.createdAt) > s.cfg.RoomTTL {
					if r.host != nil {
						expired = append(expired, r.host.ws)
					}
					delete(s.rooms, code)
				}
			}
			for ip, st := range s.fails {
				if !st.lockedOut.IsZero() && now.Sub(st.lockedOut) > s.cfg.FailWindow {
					delete(s.fails, ip)
				} else if st.lockedOut.IsZero() && now.Sub(st.firstFail) > s.cfg.FailWindow {
					delete(s.fails, ip)
				}
			}
			s.mu.Unlock()
			for _, c := range expired {
				_ = sendJSON(c, map[string]any{"type": "error", "code": "EXPIRED", "message": "Room expired."})
				_ = c.Close()
			}
		}
	}
}

func (s *Server) withCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if origin != "" && s.isOriginAllowed(origin) {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Vary", "Origin")
			w.Header().Set("Access-Control-Allow-Methods", "GET, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) isOriginAllowed(origin string) bool {
	if len(s.cfg.AllowedOrigins) == 0 {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	norm := strings.ToLower(u.Scheme + "://" + u.Host)
	for _, allowed := range s.cfg.AllowedOrigins {
		a := strings.TrimRight(strings.ToLower(strings.TrimSpace(allowed)), "/")
		if a == "*" || a == norm {
			return true
		}
	}
	return false
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	count := len(s.rooms)
	s.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"status": "ok",
		"rooms":  count,
		"relay":  s.cfg.EnableRelay,
	})
}

func (s *Server) handleICE(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ice_servers": s.cfg.ICEServers,
		"relay":       s.cfg.EnableRelay,
	})
}

func (s *Server) handleQR(w http.ResponseWriter, r *http.Request) {
	text := strings.TrimSpace(r.URL.Query().Get("text"))
	if text == "" || len(text) > 134 {
		http.Error(w, "text must be 1..134 bytes", http.StatusBadRequest)
		return
	}
	svg, err := qr.RenderSVG(text)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "image/svg+xml; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(svg))
}

func (s *Server) handleWS(w http.ResponseWriter, r *http.Request) {
	if origin := r.Header.Get("Origin"); origin != "" && !s.isOriginAllowed(origin) {
		http.Error(w, "origin not allowed", http.StatusForbidden)
		return
	}
	ws, err := AcceptWS(w, r)
	if err != nil {
		return
	}
	defer ws.Close()

	ip := clientIP(r)
	var currentRoom *room

	defer func() {
		if currentRoom != nil {
			s.detachPeer(currentRoom, ws)
		}
	}()

	// Keep WebSocket warm through cloud load balancers / reverse proxies.
	pingDone := make(chan struct{})
	defer close(pingDone)
	go func() {
		t := time.NewTicker(25 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-pingDone:
				return
			case <-s.done:
				return
			case <-t.C:
				if err := ws.WritePing(); err != nil {
					return
				}
			}
		}
	}()

	for {
		op, data, err := ws.ReadMessage()
		if err != nil {
			return
		}

		// Binary frames carry opaque E2E-encrypted relay chunks between paired peers.
		if op == wsOpBinary {
			if !s.cfg.EnableRelay || currentRoom == nil {
				continue
			}
			other := s.otherPeer(currentRoom, ws)
			if other != nil {
				_ = other.ws.WriteBinary(data)
			}
			continue
		}

		var msg clientMsg
		if err := json.Unmarshal(data, &msg); err != nil {
			_ = sendJSON(ws, map[string]any{"type": "error", "code": "BAD_MSG", "message": "Invalid JSON message."})
			continue
		}

		switch msg.Type {
		case "create":
			if currentRoom != nil {
				s.detachPeer(currentRoom, ws)
				currentRoom = nil
			}
			rObj, err := s.createRoom(ws, sanitizeName(msg.Name, "Host"), ip)
			if err != nil {
				_ = sendJSON(ws, map[string]any{"type": "error", "code": "CREATE_FAILED", "message": err.Error()})
				continue
			}
			currentRoom = rObj
			_ = sendJSON(ws, map[string]any{
				"type":    "created",
				"code":    rObj.code,
				"ttl_sec": int(s.cfg.RoomTTL.Seconds()),
				"relay":   s.cfg.EnableRelay,
			})

		case "join":
			if currentRoom != nil {
				s.detachPeer(currentRoom, ws)
				currentRoom = nil
			}
			rObj, hostName, code, errMsg := s.joinRoom(ws, msg.Code, sanitizeName(msg.Name, "Guest"), ip)
			if code != "" {
				_ = sendJSON(ws, map[string]any{"type": "error", "code": code, "message": errMsg})
				continue
			}
			currentRoom = rObj
			guestName := sanitizeName(msg.Name, "Guest")
			_ = sendJSON(rObj.host.ws, map[string]any{
				"type":        "peer_joined",
				"peer_name":   guestName,
				"initiator":   true,
				"relay":       s.cfg.EnableRelay,
				"ice_servers": s.cfg.ICEServers,
			})
			_ = sendJSON(ws, map[string]any{
				"type":        "peer_joined",
				"peer_name":   hostName,
				"initiator":   false,
				"relay":       s.cfg.EnableRelay,
				"ice_servers": s.cfg.ICEServers,
			})

		case "signal":
			if currentRoom == nil {
				continue
			}
			other := s.otherPeer(currentRoom, ws)
			if other != nil {
				_ = sendJSON(other.ws, map[string]any{
					"type":    "signal",
					"payload": msg.Payload,
				})
			}

		case "relay_meta":
			if !s.cfg.EnableRelay || currentRoom == nil {
				continue
			}
			other := s.otherPeer(currentRoom, ws)
			if other != nil {
				_ = sendJSON(other.ws, map[string]any{
					"type":    "relay_meta",
					"payload": msg.Payload,
				})
			}

		case "leave":
			if currentRoom != nil {
				s.detachPeer(currentRoom, ws)
				currentRoom = nil
			}
			_ = sendJSON(ws, map[string]any{"type": "left"})

		default:
			_ = sendJSON(ws, map[string]any{"type": "error", "code": "UNKNOWN_TYPE", "message": "Unknown message type."})
		}
	}
}

func (s *Server) createRoom(ws *WSConn, name, ip string) (*room, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	for i := 0; i < 16; i++ {
		code, err := auth.GenerateShortCode()
		if err != nil {
			return nil, err
		}
		if _, exists := s.rooms[code]; exists {
			continue
		}
		r := &room{
			code:      code,
			createdAt: time.Now(),
			host:      &peer{ws: ws, name: name, ip: ip},
		}
		s.rooms[code] = r
		return r, nil
	}
	return nil, errors.New("could not allocate unique room code")
}

func (s *Server) joinRoom(ws *WSConn, rawCode, name, ip string) (rObj *room, hostName string, errCode string, errMsg string) {
	code := strings.TrimSpace(rawCode)
	s.mu.Lock()
	defer s.mu.Unlock()

	now := time.Now()
	if st, ok := s.fails[ip]; ok && !st.lockedOut.IsZero() && now.Sub(st.lockedOut) < s.cfg.FailWindow {
		return nil, "", "LOCKED", "Too many failed attempts. Try again later."
	}

	if !auth.IsValidShortCode(code) {
		return s.recordFailLocked(ip, now)
	}

	// Constant-time lookup across active rooms to avoid timing leaks.
	var matched *room
	for k, r := range s.rooms {
		if len(k) == len(code) && subtle.ConstantTimeCompare([]byte(k), []byte(code)) == 1 {
			matched = r
		}
	}
	if matched == nil || matched.host == nil {
		return s.recordFailLocked(ip, now)
	}
	if matched.guest != nil {
		return nil, "", "ROOM_FULL", "This room already has 2 connected devices."
	}

	delete(s.fails, ip)
	matched.guest = &peer{ws: ws, name: name, ip: ip}
	return matched, matched.host.name, "", ""
}

func (s *Server) recordFailLocked(ip string, now time.Time) (*room, string, string, string) {
	st, ok := s.fails[ip]
	if !ok || now.Sub(st.firstFail) > s.cfg.FailWindow {
		st = &ipFailState{firstFail: now}
		s.fails[ip] = st
	}
	st.fails++
	if st.fails >= s.cfg.MaxFailAttempts {
		st.lockedOut = now
		return nil, "", "LOCKED", "Too many failed attempts. Try again later."
	}
	return nil, "", "INVALID_CODE", "Room not found or code is incorrect."
}

func (s *Server) otherPeer(r *room, self *WSConn) *peer {
	s.mu.Lock()
	defer s.mu.Unlock()
	if r.host != nil && r.host.ws == self {
		return r.guest
	}
	if r.guest != nil && r.guest.ws == self {
		return r.host
	}
	return nil
}

func (s *Server) detachPeer(r *room, self *WSConn) {
	s.mu.Lock()
	cur, ok := s.rooms[r.code]
	if !ok || cur != r {
		s.mu.Unlock()
		return
	}
	var notify *peer
	if r.host != nil && r.host.ws == self {
		notify = r.guest
		delete(s.rooms, r.code)
	} else if r.guest != nil && r.guest.ws == self {
		notify = r.host
		r.guest = nil
	}
	s.mu.Unlock()

	if notify != nil {
		_ = sendJSON(notify.ws, map[string]any{"type": "peer_left", "reason": "Peer disconnected."})
	}
}

func sendJSON(ws *WSConn, v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return ws.WriteText(raw)
}

func sanitizeName(s, fallback string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return fallback
	}
	if len(s) > 40 {
		s = s[:40]
	}
	return s
}

func clientIP(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		parts := strings.Split(xff, ",")
		if ip := strings.TrimSpace(parts[0]); ip != "" {
			return ip
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
