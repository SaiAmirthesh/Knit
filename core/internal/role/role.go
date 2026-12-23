package role

import (
	"errors"
	"sync"
)

// Role represents a device's logical turn-taking role over the shared TLS/TCP socket.
// Transport role (Host/Listener vs Client/Dialer) never changes; only this logical role swaps.
type Role string

const (
	Sender   Role = "SENDER"
	Receiver Role = "RECEIVER"
)

// State tracks any in-flight role-swap handshake to prevent split-brain transitions.
type State string

const (
	StateIdle           State = "IDLE"
	StateHandoffSent    State = "HANDOFF_SENT"
	StateRequestSent    State = "REQUEST_SENT"
	StateRequestPending State = "REQUEST_PENDING"
)

var (
	ErrNotSender        = errors.New("role: action requires SENDER role")
	ErrNotReceiver      = errors.New("role: action requires RECEIVER role")
	ErrSwapInProgress   = errors.New("role: a role swap is already pending")
	ErrNoPendingRequest = errors.New("role: no pending role request from peer")
	ErrNoHandoffPending = errors.New("role: no pending handoff")
)

// Manager tracks the local peer's logical role and swap state safely across goroutines.
type Manager struct {
	mu            sync.RWMutex
	current       Role
	state         State
	pendingReason string
}

// NewManager creates a Manager initialized to the given role in StateIdle.
func NewManager(initial Role) *Manager {
	return &Manager{
		current: initial,
		state:   StateIdle,
	}
}

// Current returns the current logical role.
func (m *Manager) Current() Role {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.current
}

// State returns the current swap state.
func (m *Manager) State() State {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.state
}

// PendingReason returns the reason attached to an incoming ROLE_REQUEST, if any.
func (m *Manager) PendingReason() string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.pendingReason
}

// CanSend reports whether the local peer holds the SENDER baton and has not handed it off.
func (m *Manager) CanSend() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.current == Sender && m.state != StateHandoffSent
}

// Set updates the local logical role and resets swap state to idle.
func (m *Manager) Set(r Role) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.current = r
	m.state = StateIdle
	m.pendingReason = ""
}

// BeginHandoff transitions an idle SENDER into StateHandoffSent before sending ROLE_HANDOFF.
func (m *Manager) BeginHandoff() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.current != Sender {
		return ErrNotSender
	}
	if m.state != StateIdle {
		return ErrSwapInProgress
	}
	m.state = StateHandoffSent
	return nil
}

// CancelHandoff rolls back StateHandoffSent back to idle SENDER (e.g., send error or TRANSFER_BUSY).
func (m *Manager) CancelHandoff() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.state == StateHandoffSent {
		m.state = StateIdle
	}
}

// CompleteHandoff completes a voluntary handoff once ROLE_ACK is received from the peer.
func (m *Manager) CompleteHandoff() (Role, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.state != StateHandoffSent {
		return m.current, ErrNoHandoffPending
	}
	m.current = Receiver
	m.state = StateIdle
	m.pendingReason = ""
	return m.current, nil
}

// ReceiveHandoff accepts an incoming ROLE_HANDOFF from the authoritative remote SENDER.
// If the local RECEIVER simultaneously sent a ROLE_REQUEST, the incoming handoff wins cleanly.
func (m *Manager) ReceiveHandoff() (Role, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.current != Receiver {
		return m.current, ErrNotReceiver
	}
	m.current = Sender
	m.state = StateIdle
	m.pendingReason = ""
	return m.current, nil
}

// BeginRequest transitions an idle RECEIVER into StateRequestSent before sending ROLE_REQUEST.
func (m *Manager) BeginRequest() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.current != Receiver {
		return ErrNotReceiver
	}
	if m.state != StateIdle {
		return ErrSwapInProgress
	}
	m.state = StateRequestSent
	return nil
}

// CancelRequest rolls back StateRequestSent to idle RECEIVER (e.g., send error or TRANSFER_BUSY).
func (m *Manager) CancelRequest() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.state == StateRequestSent {
		m.state = StateIdle
	}
}

// ReceiveRequest records an incoming ROLE_REQUEST from the remote RECEIVER.
// Returns accepted=false if a swap is already in progress (e.g., handoff already sent).
func (m *Manager) ReceiveRequest(reason string) (accepted bool, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.current != Sender {
		return false, ErrNotSender
	}
	if m.state != StateIdle {
		return false, nil
	}
	m.state = StateRequestPending
	m.pendingReason = reason
	return true, nil
}

// AcceptPendingRequest approves a pending ROLE_REQUEST and immediately relinquishes SENDER.
func (m *Manager) AcceptPendingRequest() (Role, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.current != Sender {
		return m.current, ErrNotSender
	}
	if m.state != StateRequestPending {
		return m.current, ErrNoPendingRequest
	}
	m.current = Receiver
	m.state = StateIdle
	m.pendingReason = ""
	return m.current, nil
}

// DenyPendingRequest denies a pending ROLE_REQUEST and keeps the SENDER role.
func (m *Manager) DenyPendingRequest() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.current != Sender {
		return ErrNotSender
	}
	if m.state != StateRequestPending {
		return ErrNoPendingRequest
	}
	m.state = StateIdle
	m.pendingReason = ""
	return nil
}

// ReceiveAccept promotes a requesting RECEIVER to SENDER when ROLE_ACCEPT arrives.
func (m *Manager) ReceiveAccept() (Role, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.current != Receiver {
		return m.current, ErrNotReceiver
	}
	if m.state != StateRequestSent {
		return m.current, ErrNoPendingRequest
	}
	m.current = Sender
	m.state = StateIdle
	m.pendingReason = ""
	return m.current, nil
}

// ReceiveDeny clears StateRequestSent while keeping the RECEIVER role when ROLE_DENY arrives.
func (m *Manager) ReceiveDeny() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.current != Receiver {
		return ErrNotReceiver
	}
	if m.state != StateRequestSent {
		return ErrNoPendingRequest
	}
	m.state = StateIdle
	m.pendingReason = ""
	return nil
}
