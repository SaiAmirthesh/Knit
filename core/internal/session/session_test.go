package session

import (
	"context"
	"errors"
	"testing"
	"time"

	"Knit/internal/auth"
	"Knit/internal/role"
	"Knit/internal/transport"
)

func waitEvent(t *testing.T, ch <-chan Event, want EventType, timeout time.Duration) Event {
	t.Helper()
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	for {
		select {
		case ev := <-ch:
			if ev.Type == want {
				return ev
			}
		case <-deadline.C:
			t.Fatalf("timed out waiting for event %q", want)
		}
	}
}

func startLocalHost(t *testing.T, cfg Config) *Host {
	t.Helper()
	h, err := StartHost("127.0.0.1:0", "127.0.0.1", cfg)
	if err != nil {
		t.Fatalf("StartHost: %v", err)
	}
	t.Cleanup(func() { _ = h.Close() })
	return h
}

func TestPairAndTextRoundTripAndRoleEnforcement(t *testing.T) {
	host := startLocalHost(t, Config{
		PeerName:     "host-dev",
		PingInterval: 100 * time.Millisecond,
		PingTimeout:  1 * time.Second,
	})

	inv, err := auth.ParseInvite(host.InviteCode())
	if err != nil {
		t.Fatalf("ParseInvite: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	client, err := Join(ctx, inv, Config{
		PeerName:     "client-dev",
		PingInterval: 100 * time.Millisecond,
		PingTimeout:  1 * time.Second,
	})
	if err != nil {
		t.Fatalf("Join: %v", err)
	}
	defer client.Close()

	connEv := waitEvent(t, host.Events(), EventConnected, 2*time.Second)
	if connEv.Role != role.Sender || connEv.PeerName != "client-dev" {
		t.Fatalf("unexpected host connected event: %+v", connEv)
	}
	if client.Role() != role.Receiver {
		t.Fatalf("expected client role RECEIVER, got %s", client.Role())
	}

	// Client (RECEIVER) must not be allowed to send text in Phase 1.
	if _, err := client.SendText("illegal"); !errors.Is(err, ErrRoleViolation) {
		t.Fatalf("expected ErrRoleViolation, got %v", err)
	}

	// Host (SENDER) sends text and receives ACK.
	msgID, err := host.SendText("hello over pinned TLS 1.3")
	if err != nil {
		t.Fatalf("SendText: %v", err)
	}
	recvEv := waitEvent(t, client.Events(), EventTextReceived, 2*time.Second)
	if recvEv.Body != "hello over pinned TLS 1.3" || recvEv.MsgID != msgID {
		t.Fatalf("unexpected text received: %+v", recvEv)
	}
	ackEv := waitEvent(t, host.Events(), EventTextAck, 2*time.Second)
	if ackEv.MsgID != msgID {
		t.Fatalf("unexpected ack msgID: got %s want %s", ackEv.MsgID, msgID)
	}

	// Keepalive should hold the idle connection open well past 2 ping intervals.
	time.Sleep(350 * time.Millisecond)
	if host.ActivePeer() == nil {
		t.Fatal("expected active peer to stay connected via keepalive")
	}
}

func TestThirdDeviceRejectedWithBusy(t *testing.T) {
	host := startLocalHost(t, Config{PeerName: "host"})
	inv, _ := auth.ParseInvite(host.InviteCode())

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	c1, err := Join(ctx, inv, Config{PeerName: "peer1"})
	if err != nil {
		t.Fatalf("peer1 Join: %v", err)
	}
	defer c1.Close()
	waitEvent(t, host.Events(), EventConnected, 2*time.Second)

	// 3rd device must be rejected immediately with BUSY.
	_, err = Join(ctx, inv, Config{PeerName: "peer2"})
	if !errors.Is(err, ErrPeerBusy) {
		t.Fatalf("expected ErrPeerBusy for 3rd device, got %v", err)
	}
}

func TestWrongFingerprintRejected(t *testing.T) {
	host := startLocalHost(t, Config{PeerName: "host"})
	inv, _ := auth.ParseInvite(host.InviteCode())
	inv.Fingerprint[0] ^= 0xAA // tamper cert pin

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	_, err := Join(ctx, inv, Config{PeerName: "mitm"})
	if !errors.Is(err, transport.ErrFingerprintMismatch) {
		t.Fatalf("expected ErrFingerprintMismatch, got %v", err)
	}
}

func TestFiveFailedAuthAttemptsLockOutHost(t *testing.T) {
	host := startLocalHost(t, Config{PeerName: "host", MaxAuthFails: 5})
	goodInv, _ := auth.ParseInvite(host.InviteCode())

	badInv := goodInv
	badInv.Token = make([]byte, len(goodInv.Token))
	copy(badInv.Token, goodInv.Token)
	badInv.Token[0] ^= 0xFF

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	for i := 1; i <= 4; i++ {
		_, err := Join(ctx, badInv, Config{PeerName: "attacker"})
		if err == nil {
			t.Fatalf("attempt %d unexpectedly succeeded", i)
		}
		if errors.Is(err, ErrPairingLocked) {
			t.Fatalf("attempt %d locked too early: %v", i, err)
		}
	}

	// 5th consecutive failure must lock pairing.
	_, err := Join(ctx, badInv, Config{PeerName: "attacker"})
	if !errors.Is(err, ErrPairingLocked) {
		t.Fatalf("expected ErrPairingLocked on 5th failure, got %v", err)
	}

	waitEvent(t, host.Events(), EventLocked, 2*time.Second)

	// Even with the valid invite code, Host must refuse/be closed now.
	_, err = Join(ctx, goodInv, Config{PeerName: "legit"})
	if err == nil {
		t.Fatal("expected locked host to refuse subsequent valid join")
	}
}
