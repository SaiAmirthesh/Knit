package auth

import (
	"crypto/sha256"
	"errors"
	"strings"
	"testing"
)

func TestInviteEncodeParseIPv4AndIPv6(t *testing.T) {
	tok, err := GenerateToken()
	if err != nil {
		t.Fatalf("GenerateToken: %v", err)
	}
	fp := sha256.Sum256([]byte("test-cert-der"))

	cases := []struct {
		name string
		host string
		port int
	}{
		{"ipv4", "192.168.1.42", 9443},
		{"ipv6", "2001:db8::1", 9443},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := Invite{Host: tc.host, Port: tc.port, Token: tok, Fingerprint: fp}
			encoded, err := in.Encode()
			if err != nil {
				t.Fatalf("Encode: %v", err)
			}
			// Verify case-insensitive parsing as well.
			out, err := ParseInvite(strings.ToUpper(encoded[:7]) + encoded[7:strings.Index(encoded, "#")+1] + strings.ToUpper(encoded[strings.Index(encoded, "#")+1:]))
			if err != nil {
				t.Fatalf("ParseInvite: %v", err)
			}
			if out.Host != tc.host || out.Port != tc.port {
				t.Fatalf("host/port mismatch: got %s:%d, want %s:%d", out.Host, out.Port, tc.host, tc.port)
			}
			if out.Fingerprint != fp {
				t.Fatalf("fingerprint mismatch")
			}
			if EncodeToken(out.Token) != EncodeToken(tok) {
				t.Fatalf("token mismatch")
			}
		})
	}
}

func TestParseInvitePartsAndErrors(t *testing.T) {
	tok, _ := GenerateToken()
	fp := sha256.Sum256([]byte("cert"))
	inv, err := ParseInviteParts("127.0.0.1:9443", EncodeToken(tok), EncodeFingerprint(fp))
	if err != nil {
		t.Fatalf("ParseInviteParts: %v", err)
	}
	if inv.Addr() != "127.0.0.1:9443" {
		t.Fatalf("unexpected addr: %s", inv.Addr())
	}

	if _, err := ParseInvite("https://127.0.0.1:9443#abc.def"); !errors.Is(err, ErrInvalidInvite) {
		t.Fatalf("expected ErrInvalidInvite for bad scheme, got %v", err)
	}
	if _, err := ParseInvite("knit://127.0.0.1:9443#short"); !errors.Is(err, ErrInvalidInvite) {
		t.Fatalf("expected ErrInvalidInvite for short code < 7 chars, got %v", err)
	}
	if _, err := ParseInvite("knit://127.0.0.1:9443#toolongcode"); !errors.Is(err, ErrInvalidInvite) {
		t.Fatalf("expected ErrInvalidInvite for invalid fragment, got %v", err)
	}
}

func TestShortCodeInviteEncodeParseAndBoundHMAC(t *testing.T) {
	code, err := GenerateShortCode()
	if err != nil {
		t.Fatalf("GenerateShortCode: %v", err)
	}
	if !IsValidShortCode(code) {
		t.Fatalf("generated invalid short code %q", code)
	}

	// Include tricky URI/shell ASCII chars (%, #, ?, ., /, \, ', ") to ensure verbatim parsing.
	for _, sample := range []string{code, "%#?.ab!", "a/b\\c'\"", "0~9!@$&", "a.b.c.d"} {
		for _, tc := range []struct {
			name string
			host string
			port int
		}{
			{"ipv4", "192.168.1.42", 9443},
			{"ipv6", "2001:db8::1", 9443},
		} {
			in := Invite{Host: tc.host, Port: tc.port, Code: sample, Token: DeriveTokenFromCode(sample)}
			encoded, err := in.Encode()
			if err != nil {
				t.Fatalf("Encode(%s, %q): %v", tc.name, sample, err)
			}
			out, err := ParseInvite(encoded)
			if err != nil {
				t.Fatalf("ParseInvite(%q): %v", encoded, err)
			}
			if out.Host != tc.host || out.Port != tc.port || out.Code != sample {
				t.Fatalf("round-trip mismatch: got %+v, want host=%s port=%d code=%q", out, tc.host, tc.port, sample)
			}
			if out.HasPin() {
				t.Fatalf("expected short code invite to have HasPin()==false")
			}
			if EncodeToken(out.Token) != EncodeToken(in.Token) {
				t.Fatalf("derived token mismatch for %q", sample)
			}
		}
	}

	// Reject whitespace / control characters / wrong length.
	for _, bad := range []string{"abc def", "abcdef", "abcdefgh", "abc\tdef", "abc\x7fdef"} {
		if IsValidShortCode(bad) {
			t.Fatalf("expected invalid short code %q to be rejected", bad)
		}
	}

	// Case-sensitivity: changing case yields a different derived token.
	tLower := DeriveTokenFromCode("abcdefg")
	tUpper := DeriveTokenFromCode("Abcdefg")
	if EncodeToken(tLower) == EncodeToken(tUpper) {
		t.Fatal("expected short codes to be case-sensitive")
	}

	// Certificate-bound HMAC rejects a mismatched cert fingerprint.
	nonce, err := GenerateNonce()
	if err != nil {
		t.Fatalf("GenerateNonce: %v", err)
	}
	fp1 := sha256.Sum256([]byte("real-host-cert"))
	fp2 := sha256.Sum256([]byte("mitm-cert"))
	mac := ComputeBoundAuthMAC(tLower, nonce, fp1)
	if !VerifyBoundAuthMAC(tLower, nonce, fp1, mac) {
		t.Fatal("expected matching cert-bound MAC to verify")
	}
	if VerifyBoundAuthMAC(tLower, nonce, fp2, mac) {
		t.Fatal("expected mismatched cert fingerprint to fail verification")
	}
}

func TestAuthHMACVerify(t *testing.T) {
	tok, err := GenerateToken()
	if err != nil {
		t.Fatalf("GenerateToken: %v", err)
	}
	wrongTok, _ := GenerateToken()
	nonce, err := GenerateNonce()
	if err != nil {
		t.Fatalf("GenerateNonce: %v", err)
	}
	wrongNonce, _ := GenerateNonce()

	mac := ComputeAuthMAC(tok, nonce)
	if !VerifyAuthMAC(tok, nonce, mac) {
		t.Fatal("expected valid MAC to pass")
	}
	if VerifyAuthMAC(wrongTok, nonce, mac) {
		t.Fatal("expected wrong token to fail")
	}
	if VerifyAuthMAC(tok, wrongNonce, mac) {
		t.Fatal("expected wrong nonce to fail")
	}
	if VerifyAuthMAC(tok, nonce, mac[:len(mac)-1]) {
		t.Fatal("expected truncated MAC to fail")
	}
}

func TestAttemptLimiterLockoutAndReset(t *testing.T) {
	lim := NewAttemptLimiter(5)

	// 2 failures then success resets counter.
	rem, locked := lim.RecordFailure()
	if rem != 4 || locked {
		t.Fatalf("attempt 1: got rem=%d locked=%v", rem, locked)
	}
	rem, locked = lim.RecordFailure()
	if rem != 3 || locked {
		t.Fatalf("attempt 2: got rem=%d locked=%v", rem, locked)
	}
	if err := lim.RecordSuccess(); err != nil {
		t.Fatalf("RecordSuccess: %v", err)
	}

	// 5 consecutive failures lock permanently.
	for i := 1; i <= 5; i++ {
		rem, locked = lim.RecordFailure()
		wantRem := 5 - i
		wantLocked := i == 5
		if rem != wantRem || locked != wantLocked {
			t.Fatalf("fail %d: got rem=%d locked=%v, want rem=%d locked=%v", i, rem, locked, wantRem, wantLocked)
		}
	}
	if !lim.IsLocked() {
		t.Fatal("expected limiter to be locked")
	}
	if err := lim.RecordSuccess(); !errors.Is(err, ErrLocked) {
		t.Fatalf("expected ErrLocked after lockout, got %v", err)
	}
}
