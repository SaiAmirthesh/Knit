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

func TestRoleSwapHandoffRequestDenyAndAccept(t *testing.T) {
	host := startLocalHost(t, Config{PeerName: "host-dev"})
	inv, err := auth.ParseInvite(host.InviteCode())
	if err != nil {
		t.Fatalf("ParseInvite: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	client, err := Join(ctx, inv, Config{PeerName: "client-dev"})
	if err != nil {
		t.Fatalf("Join: %v", err)
	}
	defer client.Close()

	waitEvent(t, host.Events(), EventConnected, 2*time.Second)
	origConnID := host.ActivePeer().ConnID()

	// 1. Host sends initial text.
	id1, err := host.SendText("from host 1")
	if err != nil {
		t.Fatalf("host SendText 1: %v", err)
	}
	if ev := waitEvent(t, client.Events(), EventTextReceived, 2*time.Second); ev.Body != "from host 1" || ev.MsgID != id1 {
		t.Fatalf("unexpected msg 1: %+v", ev)
	}
	waitEvent(t, host.Events(), EventTextAck, 2*time.Second)

	// 2. Host hands off SENDER role to Client over the same connection.
	if err := host.HandoffRole(); err != nil {
		t.Fatalf("host HandoffRole: %v", err)
	}
	if ev := waitEvent(t, client.Events(), EventRoleChanged, 2*time.Second); ev.Role != role.Sender {
		t.Fatalf("expected client role SENDER, got %+v", ev)
	}
	if ev := waitEvent(t, host.Events(), EventRoleChanged, 2*time.Second); ev.Role != role.Receiver {
		t.Fatalf("expected host role RECEIVER, got %+v", ev)
	}
	if _, err := host.SendText("should fail"); !errors.Is(err, ErrRoleViolation) {
		t.Fatalf("expected ErrRoleViolation for host after handoff, got %v", err)
	}

	// 3. Client sends text as new SENDER.
	id2, err := client.SendText("from client")
	if err != nil {
		t.Fatalf("client SendText: %v", err)
	}
	if ev := waitEvent(t, host.Events(), EventTextReceived, 2*time.Second); ev.Body != "from client" || ev.MsgID != id2 {
		t.Fatalf("unexpected msg 2: %+v", ev)
	}
	waitEvent(t, client.Events(), EventTextAck, 2*time.Second)

	// 4. Host requests role -> Client denies -> roles stay unchanged.
	if err := host.RequestRole("need to send"); err != nil {
		t.Fatalf("host RequestRole (deny): %v", err)
	}
	if ev := waitEvent(t, client.Events(), EventRoleRequested, 2*time.Second); ev.Reason != "need to send" {
		t.Fatalf("unexpected role request: %+v", ev)
	}
	if err := client.DenyRole("still sending"); err != nil {
		t.Fatalf("client DenyRole: %v", err)
	}
	if ev := waitEvent(t, host.Events(), EventRoleDenied, 2*time.Second); ev.Reason != "still sending" {
		t.Fatalf("unexpected role denied: %+v", ev)
	}
	if client.Role() != role.Sender || host.ActivePeer().Role() != role.Receiver {
		t.Fatal("roles should remain unchanged after deny")
	}

	// 5. Host requests role -> Client accepts -> roles swap back.
	if err := host.RequestRole("ready now"); err != nil {
		t.Fatalf("host RequestRole (accept): %v", err)
	}
	waitEvent(t, client.Events(), EventRoleRequested, 2*time.Second)
	if err := client.AcceptRole(); err != nil {
		t.Fatalf("client AcceptRole: %v", err)
	}
	if ev := waitEvent(t, client.Events(), EventRoleChanged, 2*time.Second); ev.Role != role.Receiver {
		t.Fatalf("expected client role RECEIVER, got %+v", ev)
	}
	if ev := waitEvent(t, host.Events(), EventRoleChanged, 2*time.Second); ev.Role != role.Sender {
		t.Fatalf("expected host role SENDER, got %+v", ev)
	}

	// 6. Host sends text again on the exact same connection ID.
	id3, err := host.SendText("from host 2")
	if err != nil {
		t.Fatalf("host SendText 2: %v", err)
	}
	if ev := waitEvent(t, client.Events(), EventTextReceived, 2*time.Second); ev.Body != "from host 2" || ev.MsgID != id3 {
		t.Fatalf("unexpected msg 3: %+v", ev)
	}
	if host.ActivePeer().ConnID() != origConnID {
		t.Fatalf("connection ID changed across role swaps: got %s want %s", host.ActivePeer().ConnID(), origConnID)
	}
}

func TestRoleSwapBlockedWhenTransferActive(t *testing.T) {
	host := startLocalHost(t, Config{PeerName: "host-dev"})
	inv, _ := auth.ParseInvite(host.InviteCode())

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	client, err := Join(ctx, inv, Config{PeerName: "client-dev"})
	if err != nil {
		t.Fatalf("Join: %v", err)
	}
	defer client.Close()
	waitEvent(t, host.Events(), EventConnected, 2*time.Second)

	// Mark transfer active on Host (SENDER).
	host.ActivePeer().SetTransferActive(true)
	if err := host.HandoffRole(); !errors.Is(err, ErrTransferBusy) {
		t.Fatalf("expected ErrTransferBusy on local handoff, got %v", err)
	}

	// Client sends ROLE_REQUEST -> Host responds ERROR(TRANSFER_BUSY), Client cancels pending state.
	if err := client.RequestRole("interrupt"); err != nil {
		t.Fatalf("client RequestRole: %v", err)
	}
	waitEvent(t, client.Events(), EventError, 2*time.Second)
	if client.RoleState() != role.StateIdle {
		t.Fatalf("expected client role state IDLE after TRANSFER_BUSY, got %s", client.RoleState())
	}
	if host.ActivePeer().Role() != role.Sender || client.Role() != role.Receiver {
		t.Fatal("roles must remain unchanged when transfer is active")
	}

	// Once transfer finishes, role request succeeds cleanly.
	host.ActivePeer().SetTransferActive(false)
	if err := client.RequestRole("now idle"); err != nil {
		t.Fatalf("client RequestRole after idle: %v", err)
	}
	waitEvent(t, host.Events(), EventRoleRequested, 2*time.Second)
}
