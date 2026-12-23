package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"net"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"Knit/internal/auth"
	"Knit/internal/session"
)

func main() {
	if len(os.Args) < 2 {
		printUsage()
		os.Exit(2)
	}

	switch os.Args[1] {
	case "host":
		if err := runHost(os.Args[2:]); err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			os.Exit(1)
		}
	case "join":
		if err := runJoin(os.Args[2:]); err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			os.Exit(1)
		}
	case "help", "-h", "--help":
		printUsage()
	default:
		fmt.Fprintf(os.Stderr, "unknown command: %s\n\n", os.Args[1])
		printUsage()
		os.Exit(2)
	}
}

func printUsage() {
	fmt.Println("Knit - 1-to-1 encrypted peer-to-peer sharing (MVP Phase 1)")
	fmt.Println()
	fmt.Println("Usage:")
	fmt.Println("  knit host [--bind 0.0.0.0] [--port 9443] [--host <ip>] [--ttl 10m] [--name <name>]")
	fmt.Println("  knit join <code> [--name <name>]")
	fmt.Println("  knit join --addr <ip:port> --token <token> --fp <fp> [--name <name>]")
}

func defaultPeerName(fallback string) string {
	h, err := os.Hostname()
	if err != nil || h == "" {
		return fallback
	}
	return h
}

func runHost(args []string) error {
	fs := flag.NewFlagSet("host", flag.ContinueOnError)
	bind := fs.String("bind", "0.0.0.0", "interface to bind")
	port := fs.Int("port", 9443, "TCP port to listen on (0 for ephemeral)")
	advHost := fs.String("host", "", "advertised IP/hostname for the invite code (auto-detected if empty)")
	ttl := fs.Duration("ttl", session.DefaultPairingTTL, "unpaired invite code TTL")
	name := fs.String("name", defaultPeerName("host"), "display name shown to peer")
	if err := fs.Parse(args); err != nil {
		return err
	}

	bindAddr := net.JoinHostPort(*bind, strconv.Itoa(*port))
	host, err := session.StartHost(bindAddr, *advHost, session.Config{
		PeerName:   *name,
		PairingTTL: *ttl,
	})
	if err != nil {
		return err
	}
	defer host.Close()

	fmt.Printf("Listening on %s (TTL: %s)\n", host.Addr(), *ttl)
	fmt.Printf("Share this invite code with your peer (shown once):\n\n  %s\n\n", host.InviteCode())
	fmt.Println("Waiting for peer... Type /help for commands.")

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-ctx.Done():
				return
			case ev := <-host.Events():
				printEvent(ev)
				if ev.Type == session.EventLocked || ev.Type == session.EventTTLExpired {
					stop()
					return
				}
			}
		}
	}()

	runREPL(ctx, func() (*session.PeerSession, bool) {
		p := host.ActivePeer()
		return p, p != nil
	}, stop)

	<-done
	return nil
}

func runJoin(args []string) error {
	fs := flag.NewFlagSet("join", flag.ContinueOnError)
	addr := fs.String("addr", "", "host address ip:port")
	token := fs.String("token", "", "one-time base32 token")
	fp := fs.String("fp", "", "host TLS certificate SHA-256 fingerprint (base32)")
	name := fs.String("name", defaultPeerName("client"), "display name shown to peer")
	if err := fs.Parse(args); err != nil {
		return err
	}

	var inv auth.Invite
	var err error
	if *addr != "" || *token != "" || *fp != "" {
		inv, err = auth.ParseInviteParts(*addr, *token, *fp)
	} else {
		if fs.NArg() != 1 {
			return fmt.Errorf("provide an invite code or --addr, --token, and --fp")
		}
		inv, err = auth.ParseInvite(fs.Arg(0))
	}
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	dialCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	fmt.Printf("Connecting to %s (pinned TLS 1.3)...\n", inv.Addr())
	ps, err := session.Join(dialCtx, inv, session.Config{PeerName: *name})
	if err != nil {
		return err
	}
	defer ps.Close()

	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case ev := <-ps.Events():
				printEvent(ev)
				if ev.Type == session.EventDisconnected {
					stop()
					return
				}
			}
		}
	}()

	runREPL(ctx, func() (*session.PeerSession, bool) {
		return ps, true
	}, stop)

	return nil
}

func runREPL(ctx context.Context, getPeer func() (*session.PeerSession, bool), stop func()) {
	inputCh := make(chan string)
	go func() {
		scanner := bufio.NewScanner(os.Stdin)
		scanner.Buffer(make([]byte, 64*1024), session.DefaultMaxTextBodyBytes+1024)
		for scanner.Scan() {
			inputCh <- scanner.Text()
		}
		close(inputCh)
	}()

	for {
		select {
		case <-ctx.Done():
			return
		case line, ok := <-inputCh:
			if !ok {
				stop()
				return
			}
			line = strings.TrimSpace(line)
			if line == "" {
				continue
			}

			switch {
			case line == "/help":
				fmt.Println("Commands:")
				fmt.Println("  /text <message>         Send a UTF-8 text message (SENDER only)")
				fmt.Println("  /handoff                Hand off SENDER role to peer (SENDER only)")
				fmt.Println("  /request-send [reason]  Request SENDER role from peer (RECEIVER only)")
				fmt.Println("  /accept-role            Accept a pending role request (SENDER only)")
				fmt.Println("  /deny-role [reason]     Deny a pending role request (SENDER only)")
				fmt.Println("  /status                 Show connection status and role")
				fmt.Println("  /quit                   Close session and exit")

			case line == "/quit":
				stop()
				return

			case line == "/status":
				p, ok := getPeer()
				if !ok {
					fmt.Println("Status: waiting for peer")
				} else {
					fmt.Printf("Status: connected to %q | role=%s (%s) | conn=%s\n", p.PeerName(), p.Role(), p.RoleState(), p.ConnID())
				}

			case line == "/handoff":
				p, ok := getPeer()
				if !ok {
					fmt.Println("Not connected to a peer yet.")
					continue
				}
				if err := p.HandoffRole(); err != nil {
					fmt.Printf("Handoff failed: %v\n", err)
				} else {
					fmt.Println("Handoff sent; waiting for peer acknowledgement...")
				}

			case line == "/request-send" || strings.HasPrefix(line, "/request-send "):
				reason := strings.TrimSpace(strings.TrimPrefix(line, "/request-send"))
				p, ok := getPeer()
				if !ok {
					fmt.Println("Not connected to a peer yet.")
					continue
				}
				if err := p.RequestRole(reason); err != nil {
					fmt.Printf("Role request failed: %v\n", err)
				} else {
					fmt.Println("Role request sent; waiting for peer decision...")
				}

			case line == "/accept-role":
				p, ok := getPeer()
				if !ok {
					fmt.Println("Not connected to a peer yet.")
					continue
				}
				if err := p.AcceptRole(); err != nil {
					fmt.Printf("Accept role failed: %v\n", err)
				}

			case line == "/deny-role" || strings.HasPrefix(line, "/deny-role "):
				reason := strings.TrimSpace(strings.TrimPrefix(line, "/deny-role"))
				p, ok := getPeer()
				if !ok {
					fmt.Println("Not connected to a peer yet.")
					continue
				}
				if err := p.DenyRole(reason); err != nil {
					fmt.Printf("Deny role failed: %v\n", err)
				} else {
					fmt.Println("Denied peer role request.")
				}

			case strings.HasPrefix(line, "/text "):
				body := strings.TrimPrefix(line, "/text ")
				p, ok := getPeer()
				if !ok {
					fmt.Println("Not connected to a peer yet.")
					continue
				}
				id, err := p.SendText(body)
				if err != nil {
					fmt.Printf("Send failed: %v\n", err)
				} else {
					fmt.Printf("Sent text (id=%s)\n", id[:8])
				}

			default:
				fmt.Println("Unknown command. Type /help for available commands.")
			}
		}
	}
}

func printEvent(ev session.Event) {
	switch ev.Type {
	case session.EventConnected:
		fmt.Printf("[connected] peer=%q role=%s\n", ev.PeerName, ev.Role)
	case session.EventDisconnected:
		fmt.Printf("[disconnected] peer=%q\n", ev.PeerName)
	case session.EventTextReceived:
		fmt.Printf("[%s]: %s\n", ev.PeerName, ev.Body)
	case session.EventTextAck:
		id := ev.MsgID
		if len(id) > 8 {
			id = id[:8]
		}
		fmt.Printf("[ack] %s received message %s\n", ev.PeerName, id)
	case session.EventRoleChanged:
		if ev.Reason != "" {
			fmt.Printf("[role] now %s (%s)\n", ev.Role, ev.Reason)
		} else {
			fmt.Printf("[role] now %s\n", ev.Role)
		}
	case session.EventRoleRequested:
		if ev.Reason != "" {
			fmt.Printf("[role-request] %q asks to become SENDER (%s). Run /accept-role or /deny-role [reason]\n", ev.PeerName, ev.Reason)
		} else {
			fmt.Printf("[role-request] %q asks to become SENDER. Run /accept-role or /deny-role [reason]\n", ev.PeerName)
		}
	case session.EventRoleDenied:
		if ev.Reason != "" {
			fmt.Printf("[role-denied] %q kept SENDER role (%s)\n", ev.PeerName, ev.Reason)
		} else {
			fmt.Printf("[role-denied] %q kept SENDER role\n", ev.PeerName)
		}
	case session.EventRejected:
		fmt.Printf("[rejected] %s\n", ev.Reason)
	case session.EventLocked:
		fmt.Printf("[locked] %s\n", ev.Reason)
	case session.EventTTLExpired:
		fmt.Printf("[expired] %s\n", ev.Reason)
	case session.EventError:
		if ev.Reason != "" {
			fmt.Printf("[error] %s\n", ev.Reason)
		} else if ev.Err != nil {
			fmt.Printf("[error] %v\n", ev.Err)
		}
	}
}
