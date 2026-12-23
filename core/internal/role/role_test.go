package role

import (
	"errors"
	"testing"
)

func TestVoluntaryHandoff(t *testing.T) {
	host := NewManager(Sender)
	client := NewManager(Receiver)

	if err := client.BeginHandoff(); !errors.Is(err, ErrNotSender) {
		t.Fatalf("expected ErrNotSender, got %v", err)
	}
	if err := host.BeginHandoff(); err != nil {
		t.Fatalf("host BeginHandoff: %v", err)
	}
	// While handoff is in flight, host must stop sending payloads.
	if host.CanSend() {
		t.Fatal("expected host CanSend=false while handoff is in flight")
	}

	newClientRole, err := client.ReceiveHandoff()
	if err != nil || newClientRole != Sender {
		t.Fatalf("client ReceiveHandoff: role=%s err=%v", newClientRole, err)
	}
	newHostRole, err := host.CompleteHandoff()
	if err != nil || newHostRole != Receiver {
		t.Fatalf("host CompleteHandoff: role=%s err=%v", newHostRole, err)
	}
	if !client.CanSend() || host.CanSend() {
		t.Fatal("expected client=SENDER, host=RECEIVER after handoff")
	}
}

func TestRequestAcceptAndDeny(t *testing.T) {
	host := NewManager(Sender)
	client := NewManager(Receiver)

	// Deny flow
	if err := client.BeginRequest(); err != nil {
		t.Fatalf("client BeginRequest: %v", err)
	}
	ok, err := host.ReceiveRequest("need to send logs")
	if err != nil || !ok || host.PendingReason() != "need to send logs" {
		t.Fatalf("host ReceiveRequest: ok=%v err=%v reason=%q", ok, err, host.PendingReason())
	}
	if err := host.DenyPendingRequest(); err != nil {
		t.Fatalf("host DenyPendingRequest: %v", err)
	}
	if err := client.ReceiveDeny(); err != nil {
		t.Fatalf("client ReceiveDeny: %v", err)
	}
	if !host.CanSend() || client.CanSend() {
		t.Fatal("expected roles unchanged after deny")
	}

	// Accept flow
	if err := client.BeginRequest(); err != nil {
		t.Fatalf("client BeginRequest 2: %v", err)
	}
	ok, err = host.ReceiveRequest("sending image")
	if err != nil || !ok {
		t.Fatalf("host ReceiveRequest 2: ok=%v err=%v", ok, err)
	}
	if r, err := host.AcceptPendingRequest(); err != nil || r != Receiver {
		t.Fatalf("host AcceptPendingRequest: role=%s err=%v", r, err)
	}
	if r, err := client.ReceiveAccept(); err != nil || r != Sender {
		t.Fatalf("client ReceiveAccept: role=%s err=%v", r, err)
	}
	if !client.CanSend() || host.CanSend() {
		t.Fatal("expected client=SENDER, host=RECEIVER after accept")
	}
}

func TestSimultaneousHandoffAndRequest(t *testing.T) {
	host := NewManager(Sender)
	client := NewManager(Receiver)

	if err := host.BeginHandoff(); err != nil {
		t.Fatalf("host BeginHandoff: %v", err)
	}
	if err := client.BeginRequest(); err != nil {
		t.Fatalf("client BeginRequest: %v", err)
	}

	// Host ignores incoming ROLE_REQUEST because handoff is already in flight.
	ok, err := host.ReceiveRequest("race")
	if err != nil || ok {
		t.Fatalf("expected host to ignore request during handoff, got ok=%v err=%v", ok, err)
	}
	// Client accepts authoritative ROLE_HANDOFF cleanly.
	r, err := client.ReceiveHandoff()
	if err != nil || r != Sender || client.State() != StateIdle {
		t.Fatalf("expected client=SENDER IDLE, got role=%s state=%s err=%v", r, client.State(), err)
	}
	r, err = host.CompleteHandoff()
	if err != nil || r != Receiver || host.State() != StateIdle {
		t.Fatalf("expected host=RECEIVER IDLE, got role=%s state=%s err=%v", r, host.State(), err)
	}
}
