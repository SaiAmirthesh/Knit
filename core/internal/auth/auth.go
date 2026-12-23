package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
	"sync"
)

const (
	// InviteScheme is the URI scheme for Knit invite codes.
	InviteScheme = "knit"

	// TokenBytes is the raw entropy size of one-time session tokens (128 bits).
	TokenBytes = 16

	// NonceBytes is the raw entropy size of per-connection server nonces (256 bits).
	NonceBytes = 32

	// FingerprintBytes is the raw size of SHA-256 certificate fingerprints.
	FingerprintBytes = sha256.Size

	// DefaultMaxAuthAttempts is the consecutive failure threshold before lockout.
	DefaultMaxAuthAttempts = 5
)

var (
	b32 = base32.StdEncoding.WithPadding(base32.NoPadding)

	ErrInvalidInvite      = errors.New("auth: invalid invite code")
	ErrInvalidToken       = errors.New("auth: invalid token")
	ErrInvalidFingerprint = errors.New("auth: invalid certificate fingerprint")
	ErrLocked             = errors.New("auth: pairing locked due to too many failed attempts")
)

// Invite represents a parsed Knit pairing code:
// knit://<host>:<port>#<token_b32>.<cert_fp_b32>
type Invite struct {
	Host        string
	Port        int
	Token       []byte
	Fingerprint [FingerprintBytes]byte
}

// Addr returns host:port formatted safely for both IPv4 and IPv6.
func (inv Invite) Addr() string {
	return net.JoinHostPort(inv.Host, strconv.Itoa(inv.Port))
}

// Encode formats an Invite into a shareable invite string.
func (inv Invite) Encode() (string, error) {
	if inv.Host == "" || inv.Port <= 0 || inv.Port > 65535 {
		return "", fmt.Errorf("%w: invalid host/port %q:%d", ErrInvalidInvite, inv.Host, inv.Port)
	}
	if len(inv.Token) != TokenBytes {
		return "", fmt.Errorf("%w: got %d bytes, want %d", ErrInvalidToken, len(inv.Token), TokenBytes)
	}
	tokenStr := strings.ToLower(b32.EncodeToString(inv.Token))
	fpStr := strings.ToLower(b32.EncodeToString(inv.Fingerprint[:]))
	u := &url.URL{
		Scheme:   InviteScheme,
		Host:     inv.Addr(),
		Fragment: tokenStr + "." + fpStr,
	}
	return u.String(), nil
}

// ParseInvite parses knit://<host>:<port>#<token_b32>.<cert_fp_b32>.
func ParseInvite(raw string) (Invite, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return Invite{}, fmt.Errorf("%w: %v", ErrInvalidInvite, err)
	}
	if u.Scheme != InviteScheme {
		return Invite{}, fmt.Errorf("%w: scheme must be %q", ErrInvalidInvite, InviteScheme)
	}
	host, portStr, err := net.SplitHostPort(u.Host)
	if err != nil || host == "" {
		return Invite{}, fmt.Errorf("%w: missing or invalid host:port %q", ErrInvalidInvite, u.Host)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port <= 0 || port > 65535 {
		return Invite{}, fmt.Errorf("%w: invalid port %q", ErrInvalidInvite, portStr)
	}

	parts := strings.Split(u.Fragment, ".")
	if len(parts) != 2 {
		return Invite{}, fmt.Errorf("%w: fragment must be <token>.<fingerprint>", ErrInvalidInvite)
	}

	token, err := DecodeToken(parts[0])
	if err != nil {
		return Invite{}, err
	}
	fp, err := DecodeFingerprint(parts[1])
	if err != nil {
		return Invite{}, err
	}

	return Invite{
		Host:        host,
		Port:        port,
		Token:       token,
		Fingerprint: fp,
	}, nil
}

// ParseInviteParts builds an Invite from separate --addr, --token, and --fp values.
func ParseInviteParts(addr, tokenStr, fpStr string) (Invite, error) {
	host, portStr, err := net.SplitHostPort(strings.TrimSpace(addr))
	if err != nil || host == "" {
		return Invite{}, fmt.Errorf("%w: invalid addr %q", ErrInvalidInvite, addr)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port <= 0 || port > 65535 {
		return Invite{}, fmt.Errorf("%w: invalid port %q", ErrInvalidInvite, portStr)
	}
	token, err := DecodeToken(tokenStr)
	if err != nil {
		return Invite{}, err
	}
	fp, err := DecodeFingerprint(fpStr)
	if err != nil {
		return Invite{}, err
	}
	return Invite{
		Host:        host,
		Port:        port,
		Token:       token,
		Fingerprint: fp,
	}, nil
}

// GenerateToken returns a cryptographically random 128-bit session token.
func GenerateToken() ([]byte, error) {
	tok := make([]byte, TokenBytes)
	if _, err := rand.Read(tok); err != nil {
		return nil, err
	}
	return tok, nil
}

// GenerateNonce returns a cryptographically random 32-byte connection nonce.
func GenerateNonce() ([]byte, error) {
	nonce := make([]byte, NonceBytes)
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	return nonce, nil
}

// GenerateID returns a 16-byte random hex ID (suitable for conn_id or msg_id).
func GenerateID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16]), nil
}

// EncodeToken encodes a raw token to lowercase unpadded base32.
func EncodeToken(token []byte) string {
	return strings.ToLower(b32.EncodeToString(token))
}

// DecodeToken decodes a case-insensitive unpadded base32 token.
func DecodeToken(s string) ([]byte, error) {
	clean := strings.ToUpper(strings.TrimSpace(s))
	raw, err := b32.DecodeString(clean)
	if err != nil || len(raw) != TokenBytes {
		return nil, ErrInvalidToken
	}
	return raw, nil
}

// EncodeFingerprint encodes a 32-byte SHA-256 cert fingerprint to lowercase unpadded base32.
func EncodeFingerprint(fp [FingerprintBytes]byte) string {
	return strings.ToLower(b32.EncodeToString(fp[:]))
}

// DecodeFingerprint decodes a case-insensitive unpadded base32 SHA-256 cert fingerprint.
func DecodeFingerprint(s string) ([FingerprintBytes]byte, error) {
	var fp [FingerprintBytes]byte
	clean := strings.ToUpper(strings.TrimSpace(s))
	raw, err := b32.DecodeString(clean)
	if err != nil || len(raw) != FingerprintBytes {
		return fp, ErrInvalidFingerprint
	}
	copy(fp[:], raw)
	return fp, nil
}

// ComputeAuthMAC computes HMAC-SHA256(token, serverNonce).
func ComputeAuthMAC(token, serverNonce []byte) []byte {
	mac := hmac.New(sha256.New, token)
	mac.Write(serverNonce)
	return mac.Sum(nil)
}

// VerifyAuthMAC verifies a client HMAC proof in constant time.
func VerifyAuthMAC(token, serverNonce, candidate []byte) bool {
	if len(token) != TokenBytes || len(serverNonce) != NonceBytes || len(candidate) != sha256.Size {
		return false
	}
	expected := ComputeAuthMAC(token, serverNonce)
	return subtle.ConstantTimeCompare(expected, candidate) == 1
}

// AttemptLimiter tracks consecutive failed authentication attempts and enforces lockout.
type AttemptLimiter struct {
	mu       sync.Mutex
	maxFails int
	fails    int
	locked   bool
}

// NewAttemptLimiter creates a limiter that locks after maxFails consecutive failures.
func NewAttemptLimiter(maxFails int) *AttemptLimiter {
	if maxFails <= 0 {
		maxFails = DefaultMaxAuthAttempts
	}
	return &AttemptLimiter{maxFails: maxFails}
}

// IsLocked reports whether the limiter has permanently locked out pairing.
func (l *AttemptLimiter) IsLocked() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.locked
}

// RecordFailure increments the failure count and returns remaining attempts and whether lockout just triggered.
func (l *AttemptLimiter) RecordFailure() (remaining int, locked bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.locked {
		return 0, true
	}
	l.fails++
	if l.fails >= l.maxFails {
		l.locked = true
		return 0, true
	}
	return l.maxFails - l.fails, false
}

// RecordSuccess resets the failure counter unless already locked.
func (l *AttemptLimiter) RecordSuccess() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.locked {
		return ErrLocked
	}
	l.fails = 0
	return nil
}
