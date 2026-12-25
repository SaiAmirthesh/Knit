package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"errors"
	"fmt"
	"math/big"
	"net"
	"strconv"
	"strings"
	"sync"
)

const (
	// InviteScheme is the URI scheme for Knit invite codes.
	InviteScheme = "knit"

	// ShortCodeLen is the length of the printable ASCII pairing code appended after '#'.
	ShortCodeLen = 7

	// TokenBytes is the raw entropy size of one-time session tokens (128 bits).
	TokenBytes = 16

	// NonceBytes is the raw entropy size of per-connection server nonces (256 bits).
	NonceBytes = 32

	// FingerprintBytes is the raw size of SHA-256 certificate fingerprints.
	FingerprintBytes = sha256.Size

	// DefaultMaxAuthAttempts is the consecutive failure threshold before lockout.
	DefaultMaxAuthAttempts = 5

	// Printable non-whitespace ASCII range ('!' .. '~', 94 chars).
	minShortCodeASCII = 0x21
	maxShortCodeASCII = 0x7e
)

var (
	b32 = base32.StdEncoding.WithPadding(base32.NoPadding)

	ErrInvalidInvite      = errors.New("auth: invalid invite code")
	ErrInvalidToken       = errors.New("auth: invalid token")
	ErrInvalidFingerprint = errors.New("auth: invalid certificate fingerprint")
	ErrLocked             = errors.New("auth: pairing locked due to too many failed attempts")
)

// Invite represents a parsed Knit pairing code:
//   - Short format:  knit://<host>:<port>#<7-char-ascii-code>
//   - Legacy format: knit://<host>:<port>#<token_b32>.<cert_fp_b32>
type Invite struct {
	Host        string
	Port        int
	Code        string
	Token       []byte
	Fingerprint [FingerprintBytes]byte
}

// HasPin reports whether this invite includes an explicit TLS certificate fingerprint pin.
func (inv Invite) HasPin() bool {
	var zero [FingerprintBytes]byte
	return inv.Fingerprint != zero
}

// Addr returns host:port formatted safely for both IPv4 and IPv6.
func (inv Invite) Addr() string {
	return net.JoinHostPort(inv.Host, strconv.Itoa(inv.Port))
}

// Encode formats an Invite into a shareable invite string.
// When Code is set, it emits the short knit://<host>:<port>#<7-char-ascii-code> form.
func (inv Invite) Encode() (string, error) {
	if inv.Host == "" || inv.Port <= 0 || inv.Port > 65535 {
		return "", fmt.Errorf("%w: invalid host/port %q:%d", ErrInvalidInvite, inv.Host, inv.Port)
	}
	if inv.Code != "" {
		if !IsValidShortCode(inv.Code) {
			return "", fmt.Errorf("%w: code must be %d printable ASCII characters", ErrInvalidInvite, ShortCodeLen)
		}
		return fmt.Sprintf("%s://%s#%s", InviteScheme, inv.Addr(), inv.Code), nil
	}
	if len(inv.Token) != TokenBytes {
		return "", fmt.Errorf("%w: got %d bytes, want %d", ErrInvalidToken, len(inv.Token), TokenBytes)
	}
	tokenStr := strings.ToLower(b32.EncodeToString(inv.Token))
	fpStr := strings.ToLower(b32.EncodeToString(inv.Fingerprint[:]))
	return fmt.Sprintf("%s://%s#%s.%s", InviteScheme, inv.Addr(), tokenStr, fpStr), nil
}

// ParseInvite parses either knit://<host>:<port>#<7-char-ascii-code>
// or the legacy knit://<host>:<port>#<token_b32>.<cert_fp_b32> format.
// It splits manually on the first '#' so arbitrary printable ASCII characters
// (including '%', '?', '#', '/', '\', etc.) are preserved verbatim.
func ParseInvite(raw string) (Invite, error) {
	s := strings.TrimSpace(raw)
	prefix := InviteScheme + "://"
	if len(s) <= len(prefix) || !strings.EqualFold(s[:len(prefix)], prefix) {
		return Invite{}, fmt.Errorf("%w: scheme must be %q", ErrInvalidInvite, InviteScheme)
	}
	rest := s[len(prefix):]
	addrPart, frag, ok := strings.Cut(rest, "#")
	if !ok {
		return Invite{}, fmt.Errorf("%w: missing '#' pairing code", ErrInvalidInvite)
	}
	host, portStr, err := net.SplitHostPort(addrPart)
	if err != nil || host == "" {
		return Invite{}, fmt.Errorf("%w: missing or invalid host:port %q", ErrInvalidInvite, addrPart)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port <= 0 || port > 65535 {
		return Invite{}, fmt.Errorf("%w: invalid port %q", ErrInvalidInvite, portStr)
	}

	if IsValidShortCode(frag) {
		return Invite{
			Host:  host,
			Port:  port,
			Code:  frag,
			Token: DeriveTokenFromCode(frag),
		}, nil
	}

	parts := strings.Split(frag, ".")
	if len(parts) != 2 {
		return Invite{}, fmt.Errorf("%w: fragment must be a %d-character code or <token>.<fingerprint>", ErrInvalidInvite, ShortCodeLen)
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

// GenerateShortCode returns a cryptographically random 7-character code
// drawn uniformly from printable non-whitespace ASCII ('!' .. '~', 94 chars).
func GenerateShortCode() (string, error) {
	alphabetSize := big.NewInt(maxShortCodeASCII - minShortCodeASCII + 1)
	out := make([]byte, ShortCodeLen)
	for i := range out {
		n, err := rand.Int(rand.Reader, alphabetSize)
		if err != nil {
			return "", err
		}
		out[i] = byte(minShortCodeASCII + n.Int64())
	}
	return string(out), nil
}

// IsValidShortCode reports whether s is exactly ShortCodeLen printable non-whitespace ASCII bytes.
func IsValidShortCode(s string) bool {
	if len(s) != ShortCodeLen {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < minShortCodeASCII || s[i] > maxShortCodeASCII {
			return false
		}
	}
	return true
}

// DeriveTokenFromCode deterministically derives a 16-byte session token from a pairing code.
func DeriveTokenFromCode(code string) []byte {
	sum := sha256.Sum256([]byte("knit-short-code-v1:" + code))
	tok := make([]byte, TokenBytes)
	copy(tok, sum[:TokenBytes])
	return tok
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

// ComputeBoundAuthMAC computes HMAC-SHA256(token, serverNonce || certFP) to bind
// authentication to the exact TLS 1.3 leaf certificate observed by each peer.
func ComputeBoundAuthMAC(token, serverNonce []byte, certFP [FingerprintBytes]byte) []byte {
	mac := hmac.New(sha256.New, token)
	mac.Write(serverNonce)
	mac.Write(certFP[:])
	return mac.Sum(nil)
}

// VerifyBoundAuthMAC verifies a certificate-bound HMAC proof in constant time.
func VerifyBoundAuthMAC(token, serverNonce []byte, certFP [FingerprintBytes]byte, candidate []byte) bool {
	if len(token) != TokenBytes || len(serverNonce) != NonceBytes || len(candidate) != sha256.Size {
		return false
	}
	expected := ComputeBoundAuthMAC(token, serverNonce, certFP)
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
