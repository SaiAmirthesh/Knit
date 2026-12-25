package session

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"Knit/internal/auth"
	"Knit/internal/protocol"
	"Knit/internal/role"
	"Knit/internal/storage"
	"Knit/internal/transfer"
	"Knit/internal/transport"
)

const (
	DefaultPingInterval     = 15 * time.Second
	DefaultPingTimeout      = 45 * time.Second
	DefaultPairingTTL       = 10 * time.Minute
	DefaultAuthReadTimeout  = 10 * time.Second
	DefaultMaxTextBodyBytes = 1 << 20 // 1 MiB
)

var (
	ErrRoleViolation = errors.New("session: only the current SENDER can send payloads")
	ErrSessionClosed = errors.New("session: connection closed")
	ErrTextTooLarge  = errors.New("session: text message exceeds 1 MiB limit")
	ErrTextEmpty     = errors.New("session: text message cannot be empty")
	ErrPeerBusy      = errors.New("session: host already has 2 connected devices")
	ErrPairingLocked = errors.New("session: host pairing is locked")
	ErrTransferBusy  = errors.New("session: cannot swap roles while a transfer is active")
	ErrNoTransfer    = errors.New("session: no active or pending transfer")
)

// EventType identifies lifecycle and messaging events emitted by Session / Host.
type EventType string

const (
	EventListening        EventType = "listening"
	EventConnected        EventType = "connected"
	EventDisconnected     EventType = "disconnected"
	EventTextReceived     EventType = "text_received"
	EventTextAck          EventType = "text_ack"
	EventRoleChanged      EventType = "role_changed"
	EventRoleRequested    EventType = "role_requested"
	EventRoleDenied       EventType = "role_denied"
	EventTransferOffer    EventType = "transfer_offer"
	EventTransferOffered  EventType = "transfer_offered"
	EventTransferRejected EventType = "transfer_rejected"
	EventTransferProgress EventType = "transfer_progress"
	EventTransferDone     EventType = "transfer_done"
	EventTransferAborted  EventType = "transfer_aborted"
	EventRejected         EventType = "peer_rejected"
	EventLocked           EventType = "pairing_locked"
	EventTTLExpired       EventType = "ttl_expired"
	EventError            EventType = "error"
)

// Event delivers asynchronous session updates to CLI / future Web / Mobile UIs.
type Event struct {
	Type        EventType
	PeerName    string
	Role        role.Role
	MsgID       string
	Body        string
	Reason      string
	Err         error
	TransferID  string
	FileName    string
	Kind        string
	TotalSize   uint64
	TotalChunks uint64
	ChunksDone  uint64
	BytesPerSec float64
	Resume      bool
	Rollback    bool
	FinalPath   string
}

// Config configures keepalive, pairing, and transfer options. Zero values use defaults.
type Config struct {
	PeerName     string
	PingInterval time.Duration
	PingTimeout  time.Duration
	PairingTTL   time.Duration
	MaxAuthFails int
	DestDir      string // Internal override (tests). Empty always resolves to <Home>/Downloads/Knit.
	ChunkSize    uint32
	AutoAccept   bool
}

func (c Config) withDefaults() Config {
	if c.PingInterval <= 0 {
		c.PingInterval = DefaultPingInterval
	}
	if c.PingTimeout <= 0 {
		c.PingTimeout = DefaultPingTimeout
	}
	if c.PairingTTL <= 0 {
		c.PairingTTL = DefaultPairingTTL
	}
	if c.MaxAuthFails <= 0 {
		c.MaxAuthFails = auth.DefaultMaxAuthAttempts
	}
	if c.PeerName == "" {
		c.PeerName = "peer"
	}
	if c.ChunkSize == 0 {
		c.ChunkSize = transfer.DefaultChunkSize
	}
	if c.DestDir == "" {
		if dir, err := storage.DefaultDestDir(); err == nil {
			c.DestDir = dir
		}
	}
	return c
}

// PeerSession wraps an authenticated 1-to-1 encrypted connection with priority framing,
// keepalive, role state, and text messaging.
type PeerSession struct {
	conn     transport.Conn
	connID   string
	peerName string
	roleMgr  *role.Manager
	cfg      Config

	ctrlCh chan protocol.Frame
	dataCh chan protocol.Frame
	events chan Event

	lastSeen       atomic.Int64
	transferActive atomic.Bool

	xferMu       sync.Mutex
	outXfer      *outgoingTransfer
	inXfer       *incomingTransfer
	pendingOffer *protocol.TransferInitPayload

	done      chan struct{}
	closeOnce sync.Once
	wg        sync.WaitGroup
	onClose   func()
}

func newPeerSession(conn transport.Conn, connID, peerName string, initialRole role.Role, cfg Config, events chan Event, onClose func()) *PeerSession {
	s := &PeerSession{
		conn:     conn,
		connID:   connID,
		peerName: peerName,
		roleMgr:  role.NewManager(initialRole),
		cfg:      cfg,
		ctrlCh:   make(chan protocol.Frame, 64),
		dataCh:   make(chan protocol.Frame, 8),
		events:   events,
		done:     make(chan struct{}),
		onClose:  onClose,
	}
	s.lastSeen.Store(time.Now().UnixNano())
	s.wg.Add(3)
	go s.writeLoop()
	go s.readLoop()
	go s.keepaliveLoop()
	return s
}

// ConnID returns the authenticated connection identifier.
func (s *PeerSession) ConnID() string { return s.connID }

// PeerName returns the remote peer's display name.
func (s *PeerSession) PeerName() string { return s.peerName }

// Role returns the local peer's current logical role (SENDER or RECEIVER).
func (s *PeerSession) Role() role.Role { return s.roleMgr.Current() }

// RoleState returns the local peer's current role-swap state.
func (s *PeerSession) RoleState() role.State { return s.roleMgr.State() }

// SetTransferActive toggles the FR-15 role-swap guard while an unpaused chunk transfer is streaming.
func (s *PeerSession) SetTransferActive(active bool) { s.transferActive.Store(active) }

// HandoffRole voluntarily hands off the SENDER role to the peer over the existing socket.
func (s *PeerSession) HandoffRole() error {
	if s.transferActive.Load() {
		return ErrTransferBusy
	}
	if err := s.roleMgr.BeginHandoff(); err != nil {
		return err
	}
	f, err := protocol.NewJSONFrame(protocol.MsgRoleHandoff, protocol.RoleDecisionPayload{
		NewSender: s.peerName,
	})
	if err != nil {
		s.roleMgr.CancelHandoff()
		return err
	}
	if err := s.enqueueCtrl(f); err != nil {
		s.roleMgr.CancelHandoff()
		return err
	}
	return nil
}

// RequestRole asks the current SENDER for permission to become SENDER.
func (s *PeerSession) RequestRole(reason string) error {
	if s.transferActive.Load() {
		return ErrTransferBusy
	}
	if err := s.roleMgr.BeginRequest(); err != nil {
		return err
	}
	f, err := protocol.NewJSONFrame(protocol.MsgRoleRequest, protocol.RoleRequestPayload{
		Reason: reason,
	})
	if err != nil {
		s.roleMgr.CancelRequest()
		return err
	}
	if err := s.enqueueCtrl(f); err != nil {
		s.roleMgr.CancelRequest()
		return err
	}
	return nil
}

// AcceptRole approves a pending ROLE_REQUEST and immediately relinquishes the SENDER role.
func (s *PeerSession) AcceptRole() error {
	if s.transferActive.Load() {
		return ErrTransferBusy
	}
	newRole, err := s.roleMgr.AcceptPendingRequest()
	if err != nil {
		return err
	}
	f, err := protocol.NewJSONFrame(protocol.MsgRoleAccept, protocol.RoleDecisionPayload{
		NewSender: s.peerName,
	})
	if err != nil {
		s.roleMgr.Set(role.Sender)
		return err
	}
	if err := s.enqueueCtrl(f); err != nil {
		s.roleMgr.Set(role.Sender)
		return err
	}
	emit(s.events, Event{
		Type:     EventRoleChanged,
		PeerName: s.peerName,
		Role:     newRole,
		Reason:   "accepted peer role request",
	})
	return nil
}

// DenyRole denies a pending ROLE_REQUEST and retains the SENDER role.
func (s *PeerSession) DenyRole(reason string) error {
	if err := s.roleMgr.DenyPendingRequest(); err != nil {
		return err
	}
	f, err := protocol.NewJSONFrame(protocol.MsgRoleDeny, protocol.RoleDecisionPayload{
		Reason: reason,
	})
	if err != nil {
		return err
	}
	return s.enqueueCtrl(f)
}

// Done is closed when the peer connection terminates.
func (s *PeerSession) Done() <-chan struct{} { return s.done }

// Events returns the event stream for this session.
func (s *PeerSession) Events() <-chan Event { return s.events }

// Wait blocks until all background loops exit.
func (s *PeerSession) Wait() { s.wg.Wait() }

// Close terminates the peer session gracefully.
func (s *PeerSession) Close() error {
	var err error
	s.closeOnce.Do(func() {
		close(s.done)
		s.cleanupTransfersOnClose()
		err = s.conn.Close()
		if s.onClose != nil {
			s.onClose()
		}
		emit(s.events, Event{
			Type:     EventDisconnected,
			PeerName: s.peerName,
			Role:     s.roleMgr.Current(),
		})
	})
	return err
}

// SendText sends a UTF-8 text message if the local peer holds the SENDER role.
func (s *PeerSession) SendText(body string) (string, error) {
	if !s.roleMgr.CanSend() {
		return "", ErrRoleViolation
	}
	if body == "" {
		return "", ErrTextEmpty
	}
	if len(body) > DefaultMaxTextBodyBytes {
		return "", ErrTextTooLarge
	}

	msgID, err := auth.GenerateID()
	if err != nil {
		return "", err
	}
	f, err := protocol.NewJSONFrame(protocol.MsgTextMsg, protocol.TextMsgPayload{
		MsgID: msgID,
		Body:  body,
	})
	if err != nil {
		return "", err
	}
	if err := s.enqueueCtrl(f); err != nil {
		return "", err
	}
	return msgID, nil
}

// enqueueCtrl queues a high-priority control/text frame.
func (s *PeerSession) enqueueCtrl(f protocol.Frame) error {
	select {
	case <-s.done:
		return ErrSessionClosed
	default:
	}
	select {
	case s.ctrlCh <- f:
		return nil
	case <-s.done:
		return ErrSessionClosed
	}
}

// writeLoop drains ctrlCh before dataCh on every iteration so pings, text,
// role swaps, and aborts are never stalled behind bulk chunk traffic.
func (s *PeerSession) writeLoop() {
	defer s.wg.Done()
	for {
		var f protocol.Frame
		select {
		case <-s.done:
			return
		case f = <-s.ctrlCh:
		default:
			select {
			case <-s.done:
				return
			case f = <-s.ctrlCh:
			case f = <-s.dataCh:
			}
		}

		_ = s.conn.SetWriteDeadline(time.Now().Add(s.cfg.PingTimeout))
		if err := protocol.WriteFrame(s.conn, f); err != nil {
			_ = s.Close()
			return
		}
	}
}

func (s *PeerSession) readLoop() {
	defer s.wg.Done()
	for {
		select {
		case <-s.done:
			return
		default:
		}

		_ = s.conn.SetReadDeadline(time.Now().Add(s.cfg.PingTimeout))
		f, err := protocol.ReadFrame(s.conn)
		if err != nil {
			select {
			case <-s.done:
			default:
				emit(s.events, Event{Type: EventError, Err: err})
			}
			_ = s.Close()
			return
		}
		s.lastSeen.Store(time.Now().UnixNano())
		s.handleFrame(f)
	}
}

func (s *PeerSession) handleFrame(f protocol.Frame) {
	switch f.Type {
	case protocol.MsgPing:
		var p protocol.PingPayload
		_ = protocol.DecodeJSON(f, &p)
		pong, err := protocol.NewJSONFrame(protocol.MsgPong, p)
		if err == nil {
			_ = s.enqueueCtrl(pong)
		}

	case protocol.MsgPong:
		// lastSeen already updated.

	case protocol.MsgRoleHandoff:
		if s.transferActive.Load() {
			s.sendError(protocol.ErrCodeTransferBusy, "cannot accept handoff while transfer is active")
			return
		}
		newRole, err := s.roleMgr.ReceiveHandoff()
		if err != nil {
			s.sendError(protocol.ErrCodeRoleViolation, err.Error())
			return
		}
		ack, err := protocol.NewJSONFrame(protocol.MsgRoleAck, protocol.RoleDecisionPayload{
			NewSender: s.cfg.PeerName,
		})
		if err == nil {
			_ = s.enqueueCtrl(ack)
		}
		emit(s.events, Event{
			Type:     EventRoleChanged,
			PeerName: s.peerName,
			Role:     newRole,
			Reason:   "peer handed off sender role",
		})

	case protocol.MsgRoleRequest:
		if s.transferActive.Load() {
			s.sendError(protocol.ErrCodeTransferBusy, "cannot request role while transfer is active")
			return
		}
		var req protocol.RoleRequestPayload
		if len(f.Payload) > 0 {
			if err := protocol.DecodeJSON(f, &req); err != nil {
				s.sendError(protocol.ErrCodeBadFrame, "invalid ROLE_REQUEST payload")
				return
			}
		}
		accepted, err := s.roleMgr.ReceiveRequest(req.Reason)
		if err != nil {
			s.sendError(protocol.ErrCodeRoleViolation, err.Error())
			return
		}
		if accepted {
			emit(s.events, Event{
				Type:     EventRoleRequested,
				PeerName: s.peerName,
				Reason:   req.Reason,
			})
		}

	case protocol.MsgRoleAccept:
		newRole, err := s.roleMgr.ReceiveAccept()
		if err != nil {
			s.sendError(protocol.ErrCodeBadFrame, err.Error())
			return
		}
		ack, err := protocol.NewJSONFrame(protocol.MsgRoleAck, protocol.RoleDecisionPayload{
			NewSender: s.cfg.PeerName,
		})
		if err == nil {
			_ = s.enqueueCtrl(ack)
		}
		emit(s.events, Event{
			Type:     EventRoleChanged,
			PeerName: s.peerName,
			Role:     newRole,
			Reason:   "peer accepted your role request",
		})

	case protocol.MsgRoleDeny:
		var dec protocol.RoleDecisionPayload
		if len(f.Payload) > 0 {
			_ = protocol.DecodeJSON(f, &dec)
		}
		if err := s.roleMgr.ReceiveDeny(); err != nil {
			return
		}
		emit(s.events, Event{
			Type:     EventRoleDenied,
			PeerName: s.peerName,
			Reason:   dec.Reason,
		})

	case protocol.MsgRoleAck:
		if s.roleMgr.State() == role.StateHandoffSent {
			newRole, err := s.roleMgr.CompleteHandoff()
			if err == nil {
				emit(s.events, Event{
					Type:     EventRoleChanged,
					PeerName: s.peerName,
					Role:     newRole,
					Reason:   "handoff acknowledged by peer",
				})
			}
		}

	case protocol.MsgTextMsg:
		if s.roleMgr.Current() == role.Sender {
			// Local peer is SENDER, so remote peer is RECEIVER and cannot send payloads.
			s.sendError(protocol.ErrCodeRoleViolation, "only the current SENDER may send TEXT_MSG")
			return
		}
		var msg protocol.TextMsgPayload
		if err := protocol.DecodeJSON(f, &msg); err != nil {
			s.sendError(protocol.ErrCodeBadFrame, "invalid TEXT_MSG payload")
			return
		}
		ack, err := protocol.NewJSONFrame(protocol.MsgTextAck, protocol.TextAckPayload{MsgID: msg.MsgID})
		if err == nil {
			_ = s.enqueueCtrl(ack)
		}
		emit(s.events, Event{
			Type:     EventTextReceived,
			PeerName: s.peerName,
			MsgID:    msg.MsgID,
			Body:     msg.Body,
		})

	case protocol.MsgTextAck:
		var ack protocol.TextAckPayload
		if err := protocol.DecodeJSON(f, &ack); err == nil {
			emit(s.events, Event{
				Type:     EventTextAck,
				PeerName: s.peerName,
				MsgID:    ack.MsgID,
			})
		}

	case protocol.MsgError:
		var ep protocol.ErrorPayload
		if err := protocol.DecodeJSON(f, &ep); err == nil {
			if ep.Code == protocol.ErrCodeTransferBusy {
				s.roleMgr.CancelHandoff()
				s.roleMgr.CancelRequest()
			}
			emit(s.events, Event{
				Type:   EventError,
				Reason: fmt.Sprintf("%s: %s", ep.Code, ep.Message),
				Err:    fmt.Errorf("%s: %s", ep.Code, ep.Message),
			})
		}

	case protocol.MsgTransferInit:
		s.handleTransferInit(f)
	case protocol.MsgTransferAccept:
		s.handleTransferAccept(f)
	case protocol.MsgTransferReject:
		s.handleTransferReject(f)
	case protocol.MsgChunkData:
		s.handleChunkData(f)
	case protocol.MsgChunkAck:
		s.handleChunkAck(f)
	case protocol.MsgTransferCommit:
		s.handleTransferCommit(f)
	case protocol.MsgTransferDone:
		s.handleTransferDone(f)
	case protocol.MsgTransferAbort:
		s.handleTransferAbort(f)
	case protocol.MsgTransferAborted:
		s.handleTransferAborted(f)

	default:
		s.sendError(protocol.ErrCodeBadFrame, fmt.Sprintf("unsupported message type 0x%02x in current phase", f.Type))
	}
}

func (s *PeerSession) sendError(code, message string) {
	errFrame, err := protocol.NewJSONFrame(protocol.MsgError, protocol.ErrorPayload{
		Code:    code,
		Message: message,
	})
	if err == nil {
		_ = s.enqueueCtrl(errFrame)
	}
}

func (s *PeerSession) keepaliveLoop() {
	defer s.wg.Done()
	ticker := time.NewTicker(s.cfg.PingInterval)
	defer ticker.Stop()

	for {
		select {
		case <-s.done:
			return
		case <-ticker.C:
			last := time.Unix(0, s.lastSeen.Load())
			if time.Since(last) > s.cfg.PingTimeout {
				emit(s.events, Event{
					Type:   EventError,
					Reason: "keepalive timeout",
					Err:    errors.New("keepalive timeout"),
				})
				_ = s.Close()
				return
			}
			ping, err := protocol.NewJSONFrame(protocol.MsgPing, protocol.PingPayload{
				TimestampUnixMilli: time.Now().UnixMilli(),
			})
			if err == nil {
				_ = s.enqueueCtrl(ping)
			}
		}
	}
}

// Host owns the TLS 1.3 listener, enforces 1-to-1 max peers, rate-limits failed auth,
// and exposes an event stream for the UI/CLI.
type Host struct {
	listener  *transport.QUICHostListener
	invite    auth.Invite
	inviteStr string
	cfg       Config
	limiter   *auth.AttemptLimiter
	events    chan Event

	mu         sync.Mutex
	token      []byte
	activePeer *PeerSession
	closed     bool

	done      chan struct{}
	closeOnce sync.Once
	wg        sync.WaitGroup
}

// StartHost binds a TLS 1.3 listener, generates an ephemeral cert and 128-bit token,
// and begins accepting a single authenticated peer.
func StartHost(bindAddr, advertiseHost string, cfg Config) (*Host, error) {
	cfg = cfg.withDefaults()

	cert, err := transport.GenerateEphemeralCert(24 * time.Hour)
	if err != nil {
		return nil, err
	}
	code, err := auth.GenerateShortCode()
	if err != nil {
		return nil, err
	}
	token := auth.DeriveTokenFromCode(code)

	ln, err := transport.ListenQUIC(bindAddr, cert)
	if err != nil {
		return nil, err
	}

	var port int
	switch a := ln.Addr().(type) {
	case *net.UDPAddr:
		port = a.Port
	case *net.TCPAddr:
		port = a.Port
	default:
		_ = ln.Close()
		return nil, fmt.Errorf("session: unexpected listener addr type %T", ln.Addr())
	}

	if advertiseHost == "" {
		advertiseHost = transport.DetectAdvertiseHost()
	}

	inv := auth.Invite{
		Host:        advertiseHost,
		Port:        port,
		Code:        code,
		Token:       token,
		Fingerprint: cert.Fingerprint,
	}
	invStr, err := inv.Encode()
	if err != nil {
		_ = ln.Close()
		return nil, err
	}

	h := &Host{
		listener:  ln,
		invite:    inv,
		inviteStr: invStr,
		cfg:       cfg,
		limiter:   auth.NewAttemptLimiter(cfg.MaxAuthFails),
		events:    make(chan Event, 64),
		token:     token,
		done:      make(chan struct{}),
	}

	emit(h.events, Event{Type: EventListening, Reason: ln.Addr().String(), Role: role.Sender})
	h.wg.Add(2)
	go h.acceptLoop()
	go h.ttlLoop()
	return h, nil
}

// InviteCode returns the shareable knit:// invite URI.
func (h *Host) InviteCode() string { return h.inviteStr }

// Invite returns the parsed Invite metadata (host, port, token, fingerprint).
func (h *Host) Invite() auth.Invite { return h.invite }

// Addr returns the listener's bound address.
func (h *Host) Addr() string { return h.listener.Addr().String() }

// Events returns the unified host + peer event channel.
func (h *Host) Events() <-chan Event { return h.events }

// ActivePeer returns the currently connected authenticated peer session, if any.
func (h *Host) ActivePeer() *PeerSession {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.activePeer
}

// SendText sends a text message via the active peer session.
func (h *Host) SendText(body string) (string, error) {
	peer := h.ActivePeer()
	if peer == nil {
		return "", ErrSessionClosed
	}
	return peer.SendText(body)
}

// HandoffRole voluntarily hands off SENDER role via the active peer session.
func (h *Host) HandoffRole() error {
	peer := h.ActivePeer()
	if peer == nil {
		return ErrSessionClosed
	}
	return peer.HandoffRole()
}

// RequestRole asks the current SENDER peer for the SENDER role.
func (h *Host) RequestRole(reason string) error {
	peer := h.ActivePeer()
	if peer == nil {
		return ErrSessionClosed
	}
	return peer.RequestRole(reason)
}

// AcceptRole approves a pending ROLE_REQUEST on the active peer session.
func (h *Host) AcceptRole() error {
	peer := h.ActivePeer()
	if peer == nil {
		return ErrSessionClosed
	}
	return peer.AcceptRole()
}

// DenyRole denies a pending ROLE_REQUEST on the active peer session.
func (h *Host) DenyRole(reason string) error {
	peer := h.ActivePeer()
	if peer == nil {
		return ErrSessionClosed
	}
	return peer.DenyRole(reason)
}

// SendFile initiates a chunked file or image transfer via the active peer session.
func (h *Host) SendFile(path string) (string, error) {
	peer := h.ActivePeer()
	if peer == nil {
		return "", ErrSessionClosed
	}
	return peer.SendFile(path)
}

// AcceptTransfer accepts a pending incoming transfer into Downloads/Knit.
func (h *Host) AcceptTransfer() error {
	peer := h.ActivePeer()
	if peer == nil {
		return ErrSessionClosed
	}
	return peer.AcceptTransfer()
}

// RejectTransfer rejects a pending incoming transfer.
func (h *Host) RejectTransfer(reason string) error {
	peer := h.ActivePeer()
	if peer == nil {
		return ErrSessionClosed
	}
	return peer.RejectTransfer(reason)
}

// PauseTransfer pauses the active transfer while preserving staging files for resume.
func (h *Host) PauseTransfer() error {
	peer := h.ActivePeer()
	if peer == nil {
		return ErrSessionClosed
	}
	return peer.PauseTransfer()
}

// AbortTransfer aborts and rolls back the active transfer, deleting staging files.
func (h *Host) AbortTransfer() error {
	peer := h.ActivePeer()
	if peer == nil {
		return ErrSessionClosed
	}
	return peer.AbortTransfer()
}

// Close shuts down the listener and any active peer session.
func (h *Host) Close() error {
	var err error
	h.closeOnce.Do(func() {
		close(h.done)
		h.mu.Lock()
		h.closed = true
		peer := h.activePeer
		h.activePeer = nil
		// Zero token bytes in memory.
		for i := range h.token {
			h.token[i] = 0
		}
		h.mu.Unlock()

		err = h.listener.Close()
		if peer != nil {
			_ = peer.Close()
		}
	})
	h.wg.Wait()
	return err
}

func (h *Host) acceptLoop() {
	defer h.wg.Done()
	for {
		conn, err := h.listener.Accept()
		if err != nil {
			select {
			case <-h.done:
				return
			default:
				if errors.Is(err, net.ErrClosed) {
					return
				}
				// Handshake failure or transient error on one inbound peer should not kill Host.
				emit(h.events, Event{Type: EventRejected, Err: err, Reason: err.Error()})
				continue
			}
		}
		go h.handleInbound(conn)
	}
}

func (h *Host) ttlLoop() {
	defer h.wg.Done()
	timer := time.NewTimer(h.cfg.PairingTTL)
	defer timer.Stop()

	for {
		select {
		case <-h.done:
			return
		case <-timer.C:
			h.mu.Lock()
			hasPeer := h.activePeer != nil
			locked := h.limiter.IsLocked()
			h.mu.Unlock()
			if !hasPeer && !locked {
				emit(h.events, Event{Type: EventTTLExpired, Reason: "pairing invite TTL expired"})
				go func() { _ = h.Close() }()
				return
			}
			// Re-arm TTL check while a peer is still active.
			timer.Reset(h.cfg.PairingTTL)
		}
	}
}

func (h *Host) handleInbound(conn transport.Conn) {
	// Reject immediately if locked out or already paired (strict 2-device max).
	h.mu.Lock()
	busy := h.activePeer != nil
	locked := h.limiter.IsLocked() || h.closed
	h.mu.Unlock()

	if locked {
		writeErrorAndClose(conn, protocol.ErrCodeLocked, "pairing locked due to failed attempts")
		return
	}
	if busy {
		writeErrorAndClose(conn, protocol.ErrCodeBusy, "session already has 2 connected devices")
		emit(h.events, Event{Type: EventRejected, Reason: "rejected 3rd device (BUSY)"})
		return
	}

	_ = conn.SetDeadline(time.Now().Add(DefaultAuthReadTimeout))

	// 1. Expect HELLO
	helloFrame, err := protocol.ReadFrame(conn)
	if err != nil {
		if errors.Is(err, protocol.ErrVersionMismatch) {
			writeErrorAndClose(conn, protocol.ErrCodeVersionMismatch, err.Error())
			return
		}
		_ = conn.Close()
		return
	}
	if helloFrame.Type != protocol.MsgHello {
		writeErrorAndClose(conn, protocol.ErrCodeBadFrame, "expected HELLO")
		return
	}
	var hello protocol.HelloPayload
	if err := protocol.DecodeJSON(helloFrame, &hello); err != nil {
		writeErrorAndClose(conn, protocol.ErrCodeBadFrame, "invalid HELLO payload")
		return
	}
	if hello.ProtoVersion != protocol.Version {
		writeErrorAndClose(conn, protocol.ErrCodeVersionMismatch, fmt.Sprintf("unsupported protocol version %d", hello.ProtoVersion))
		return
	}

	// 2. Send HELLO_ACK with fresh 32-byte server nonce
	nonce, err := auth.GenerateNonce()
	if err != nil {
		_ = conn.Close()
		return
	}
	ackFrame, err := protocol.NewJSONFrame(protocol.MsgHelloAck, protocol.HelloAckPayload{
		ProtoVersion: protocol.Version,
		ServerNonce:  nonce,
		HostName:     h.cfg.PeerName,
	})
	if err != nil || protocol.WriteFrame(conn, ackFrame) != nil {
		_ = conn.Close()
		return
	}

	// 3. Expect AUTH with HMAC-SHA256(token, server_nonce)
	authFrame, err := protocol.ReadFrame(conn)
	if err != nil || authFrame.Type != protocol.MsgAuth {
		writeErrorAndClose(conn, protocol.ErrCodeBadFrame, "expected AUTH")
		return
	}
	var authPayload protocol.AuthPayload
	if err := protocol.DecodeJSON(authFrame, &authPayload); err != nil {
		writeErrorAndClose(conn, protocol.ErrCodeBadFrame, "invalid AUTH payload")
		return
	}

	h.mu.Lock()
	tokenCopy := make([]byte, len(h.token))
	copy(tokenCopy, h.token)
	closedOrLocked := h.closed || h.limiter.IsLocked()
	h.mu.Unlock()

	if closedOrLocked {
		writeErrorAndClose(conn, protocol.ErrCodeLocked, "pairing locked")
		return
	}

	if !auth.VerifyBoundAuthMAC(tokenCopy, nonce, h.listener.Fingerprint(), authPayload.MAC) {
		remaining, justLocked := h.limiter.RecordFailure()
		code := protocol.ErrCodeInvalidAuth
		msg := fmt.Sprintf("invalid credentials (%d attempts remaining)", remaining)
		if justLocked {
			code = protocol.ErrCodeLocked
			msg = "too many failed auth attempts; pairing locked"
		}
		errFrame, fErr := protocol.NewJSONFrame(protocol.MsgAuthErr, protocol.AuthErrPayload{
			Code:              code,
			Message:           msg,
			AttemptsRemaining: remaining,
		})
		if fErr == nil {
			_ = protocol.WriteFrame(conn, errFrame)
		}
		_ = conn.Close()
		emit(h.events, Event{Type: EventRejected, Reason: msg})
		if justLocked {
			emit(h.events, Event{Type: EventLocked, Reason: msg})
			// Wait briefly so QUIC can flush AUTH_ERR(LOCKED) on the shared UDP socket before closing.
			go func() {
				time.Sleep(200 * time.Millisecond)
				_ = h.Close()
			}()
		}
		return
	}

	// 4. Atomically claim the single active peer slot.
	h.mu.Lock()
	if h.closed || h.limiter.IsLocked() {
		h.mu.Unlock()
		writeErrorAndClose(conn, protocol.ErrCodeLocked, "pairing locked")
		return
	}
	if h.activePeer != nil {
		h.mu.Unlock()
		writeErrorAndClose(conn, protocol.ErrCodeBusy, "session already has 2 connected devices")
		emit(h.events, Event{Type: EventRejected, Reason: "rejected 3rd device (BUSY)"})
		return
	}
	if err := h.limiter.RecordSuccess(); err != nil {
		h.mu.Unlock()
		writeErrorAndClose(conn, protocol.ErrCodeLocked, "pairing locked")
		return
	}

	connID, err := auth.GenerateID()
	if err != nil {
		h.mu.Unlock()
		_ = conn.Close()
		return
	}

	peerName := authPayload.PeerName
	if peerName == "" {
		peerName = hello.ClientName
	}
	if peerName == "" {
		peerName = "client"
	}

	okFrame, err := protocol.NewJSONFrame(protocol.MsgAuthOK, protocol.AuthOKPayload{
		ConnID:     connID,
		HostRole:   string(role.Sender),
		ClientRole: string(role.Receiver),
		HostName:   h.cfg.PeerName,
	})
	if err != nil || protocol.WriteFrame(conn, okFrame) != nil {
		h.mu.Unlock()
		_ = conn.Close()
		return
	}

	_ = conn.SetDeadline(time.Time{})
	peer := newPeerSession(conn, connID, peerName, role.Sender, h.cfg, h.events, func() {
		h.mu.Lock()
		h.activePeer = nil
		h.mu.Unlock()
	})
	h.activePeer = peer
	h.mu.Unlock()

	emit(h.events, Event{
		Type:     EventConnected,
		PeerName: peerName,
		Role:     role.Sender,
	})
}

// Join connects a Client to a Host using an Invite code, optionally verifies a pinned
// TLS 1.3 cert fingerprint, authenticates with a cert-bound HMAC-SHA256 proof, and starts the session.
func Join(ctx context.Context, inv auth.Invite, cfg Config) (*PeerSession, error) {
	cfg = cfg.withDefaults()

	conn, peerFP, err := transport.DialQUICWithCert(ctx, inv.Addr(), inv.Fingerprint, inv.HasPin())
	if err != nil {
		return nil, err
	}

	_ = conn.SetDeadline(time.Now().Add(DefaultAuthReadTimeout))

	// 1. Send HELLO
	helloFrame, err := protocol.NewJSONFrame(protocol.MsgHello, protocol.HelloPayload{
		ProtoVersion: protocol.Version,
		ClientName:   cfg.PeerName,
	})
	if err != nil || protocol.WriteFrame(conn, helloFrame) != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("session: send HELLO: %w", err)
	}

	// 2. Receive HELLO_ACK (or ERROR such as BUSY / LOCKED)
	resp, err := protocol.ReadFrame(conn)
	if err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("session: read HELLO_ACK: %w", err)
	}
	if resp.Type == protocol.MsgError {
		_ = conn.Close()
		return nil, parseProtocolErr(resp)
	}
	if resp.Type != protocol.MsgHelloAck {
		_ = conn.Close()
		return nil, fmt.Errorf("session: expected HELLO_ACK, got 0x%02x", resp.Type)
	}
	var ack protocol.HelloAckPayload
	if err := protocol.DecodeJSON(resp, &ack); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("session: decode HELLO_ACK: %w", err)
	}
	if len(ack.ServerNonce) != auth.NonceBytes {
		_ = conn.Close()
		return nil, fmt.Errorf("session: invalid server nonce length %d", len(ack.ServerNonce))
	}

	// 3. Send AUTH with cert-bound HMAC-SHA256(token, server_nonce || cert_fp) — raw token/code never sent.
	mac := auth.ComputeBoundAuthMAC(inv.Token, ack.ServerNonce, peerFP)
	authFrame, err := protocol.NewJSONFrame(protocol.MsgAuth, protocol.AuthPayload{
		MAC:      mac,
		PeerName: cfg.PeerName,
	})
	if err != nil || protocol.WriteFrame(conn, authFrame) != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("session: send AUTH: %w", err)
	}

	// 4. Receive AUTH_OK or AUTH_ERR / ERROR
	authResp, err := protocol.ReadFrame(conn)
	if err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("session: read AUTH response: %w", err)
	}
	switch authResp.Type {
	case protocol.MsgAuthOK:
		var okPayload protocol.AuthOKPayload
		if err := protocol.DecodeJSON(authResp, &okPayload); err != nil {
			_ = conn.Close()
			return nil, fmt.Errorf("session: decode AUTH_OK: %w", err)
		}
		peerName := okPayload.HostName
		if peerName == "" {
			peerName = ack.HostName
		}
		if peerName == "" {
			peerName = "host"
		}
		_ = conn.SetDeadline(time.Time{})
		events := make(chan Event, 64)
		ps := newPeerSession(conn, okPayload.ConnID, peerName, role.Receiver, cfg, events, nil)
		emit(events, Event{
			Type:     EventConnected,
			PeerName: peerName,
			Role:     role.Receiver,
		})
		return ps, nil

	case protocol.MsgAuthErr:
		_ = conn.Close()
		var ep protocol.AuthErrPayload
		if err := protocol.DecodeJSON(authResp, &ep); err != nil {
			return nil, errors.New("session: authentication failed")
		}
		if ep.Code == protocol.ErrCodeLocked {
			return nil, fmt.Errorf("%w: %s", ErrPairingLocked, ep.Message)
		}
		return nil, fmt.Errorf("session: auth rejected (%s): %s", ep.Code, ep.Message)

	case protocol.MsgError:
		_ = conn.Close()
		return nil, parseProtocolErr(authResp)

	default:
		_ = conn.Close()
		return nil, fmt.Errorf("session: unexpected AUTH response type 0x%02x", authResp.Type)
	}
}

func parseProtocolErr(f protocol.Frame) error {
	var ep protocol.ErrorPayload
	if err := protocol.DecodeJSON(f, &ep); err != nil {
		return errors.New("session: remote protocol error")
	}
	switch ep.Code {
	case protocol.ErrCodeBusy:
		return fmt.Errorf("%w: %s", ErrPeerBusy, ep.Message)
	case protocol.ErrCodeLocked:
		return fmt.Errorf("%w: %s", ErrPairingLocked, ep.Message)
	default:
		return fmt.Errorf("session: remote error (%s): %s", ep.Code, ep.Message)
	}
}

func writeErrorAndClose(conn transport.Conn, code, msg string) {
	_ = conn.SetWriteDeadline(time.Now().Add(2 * time.Second))
	f, err := protocol.NewJSONFrame(protocol.MsgError, protocol.ErrorPayload{
		Code:    code,
		Message: msg,
	})
	if err == nil {
		_ = protocol.WriteFrame(conn, f)
	}
	_ = conn.Close()
}

func emit(ch chan Event, ev Event) {
	select {
	case ch <- ev:
	default:
		// Never block protocol loops if UI consumer falls behind.
	}
}
