package role

import "sync"

// Role represents a device's logical turn-taking role over the shared TLS/TCP socket.
// Transport role (Host/Listener vs Client/Dialer) never changes; only this logical role swaps.
type Role string

const (
	Sender   Role = "SENDER"
	Receiver Role = "RECEIVER"
)

// Manager tracks the local peer's logical role safely across goroutines.
// Full handoff and request/accept/deny transitions are implemented in Phase 2.
type Manager struct {
	mu      sync.RWMutex
	current Role
}

// NewManager creates a Manager initialized to the given role.
func NewManager(initial Role) *Manager {
	return &Manager{current: initial}
}

// Current returns the current logical role.
func (m *Manager) Current() Role {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.current
}

// CanSend reports whether the local peer currently holds the SENDER baton.
func (m *Manager) CanSend() bool {
	return m.Current() == Sender
}

// Set updates the local logical role.
func (m *Manager) Set(r Role) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.current = r
}
