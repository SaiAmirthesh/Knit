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
	"Knit/internal/bridge"
	"Knit/internal/session"
	"Knit/internal/storage"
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
	case "web":
		if err := runWeb(os.Args[2:]); err != nil {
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
	fmt.Println("Knit - 1-to-1 encrypted peer-to-peer sharing (MVP v0.1)")
	fmt.Println()
	fmt.Println("Usage:")
	fmt.Println("  knit host [--bind 0.0.0.0] [--port 9443] [--host <ip>] [--ttl 10m] [--name <name>]")
	fmt.Println("  knit join <code> [--name <name>]")
	fmt.Println("  knit join --addr <ip:port> --token <token> --fp <fp> [--name <name>]")
	fmt.Println("  knit web [--listen 127.0.0.1:8787]")
	if dir, err := storage.DefaultDestDir(); err == nil {
		fmt.Printf("\nDownloads are always saved to: %s\n", dir)
	}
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
	port := fs.Int("port", 9443, "UDP port to listen on for QUIC (0 for ephemeral)")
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

	fmt.Printf("Connecting to %s (pinned QUIC / TLS 1.3)...\n", inv.Addr())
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

func runWeb(args []string) error {
	fs := flag.NewFlagSet("web", flag.ContinueOnError)
	listen := fs.String("listen", bridge.DefaultListenAddr, "loopback HTTP address for local web UI bridge")
	if err := fs.Parse(args); err != nil {
		return err
	}

	srv, err := bridge.NewServer(bridge.Config{})
	if err != nil {
		return err
	}
	dest, _ := storage.DefaultDestDir()
	fmt.Printf("Knit local web bridge listening on http://%s\n", *listen)
	fmt.Printf("Downloads are always saved to: %s\n", dest)
	fmt.Println("Start the Next.js UI with: cd webui && bun run dev")

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	errCh := make(chan error, 1)
	go func() {
		errCh <- srv.ListenAndServe(*listen)
	}()

	select {
	case <-ctx.Done():
		return srv.Close()
	case err := <-errCh:
		return err
	}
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
				fmt.Println("  /send <path>            Send a file or image (SENDER only)")
				fmt.Println("  /accept                 Accept a pending incoming transfer (RECEIVER only)")
				fmt.Println("  /reject [reason]        Reject a pending incoming transfer (RECEIVER only)")
				fmt.Println("  /pause                  Pause active transfer (keeps partial data for resume)")
				fmt.Println("  /abort                  Abort & roll back active transfer (deletes partial data)")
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

			case strings.HasPrefix(line, "/send "):
				filePath := strings.TrimSpace(strings.TrimPrefix(line, "/send "))
				p, ok := getPeer()
				if !ok {
					fmt.Println("Not connected to a peer yet.")
					continue
				}
				id, err := p.SendFile(filePath)
				if err != nil {
					fmt.Printf("Send file failed: %v\n", err)
				} else {
					fmt.Printf("Offered file %q (transfer=%s)\n", filePath, id[:8])
				}

			case line == "/accept":
				p, ok := getPeer()
				if !ok {
					fmt.Println("Not connected to a peer yet.")
					continue
				}
				if err := p.AcceptTransfer(); err != nil {
					fmt.Printf("Accept transfer failed: %v\n", err)
				}

			case line == "/reject" || strings.HasPrefix(line, "/reject "):
				reason := strings.TrimSpace(strings.TrimPrefix(line, "/reject"))
				p, ok := getPeer()
				if !ok {
					fmt.Println("Not connected to a peer yet.")
					continue
				}
				if err := p.RejectTransfer(reason); err != nil {
					fmt.Printf("Reject transfer failed: %v\n", err)
				}

			case line == "/pause":
				p, ok := getPeer()
				if !ok {
					fmt.Println("Not connected to a peer yet.")
					continue
				}
				if err := p.PauseTransfer(); err != nil {
					fmt.Printf("Pause failed: %v\n", err)
				}

			case line == "/abort":
				p, ok := getPeer()
				if !ok {
					fmt.Println("Not connected to a peer yet.")
					continue
				}
				if err := p.AbortTransfer(); err != nil {
					fmt.Printf("Abort failed: %v\n", err)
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
	case session.EventTransferOffer:
		if ev.Resume {
			fmt.Printf("[transfer-offer] %q wants to RESUME %s %q (%s, %d/%d chunks already saved). Run /accept or /reject\n",
				ev.PeerName, ev.Kind, ev.FileName, formatBytes(ev.TotalSize), ev.ChunksDone, ev.TotalChunks)
		} else {
			fmt.Printf("[transfer-offer] %q wants to send %s %q (%s, %d chunks). Run /accept or /reject\n",
				ev.PeerName, ev.Kind, ev.FileName, formatBytes(ev.TotalSize), ev.TotalChunks)
		}
	case session.EventTransferOffered:
		fmt.Printf("[transfer-offered] waiting for %q to accept %q (%s, %d chunks)\n",
			ev.PeerName, ev.FileName, formatBytes(ev.TotalSize), ev.TotalChunks)
	case session.EventTransferRejected:
		fmt.Printf("[transfer-rejected] %q declined %q (%s)\n", ev.PeerName, ev.FileName, ev.Reason)
	case session.EventTransferProgress:
		pct := 100.0
		if ev.TotalChunks > 0 {
			pct = float64(ev.ChunksDone) * 100.0 / float64(ev.TotalChunks)
		}
		fmt.Printf("[transfer] %s: %d/%d chunks (%.1f%%) @ %.2f MB/s\n",
			ev.FileName, ev.ChunksDone, ev.TotalChunks, pct, ev.BytesPerSec/(1024*1024))
	case session.EventTransferDone:
		if ev.FinalPath != "" {
			fmt.Printf("[transfer-done] %q saved to %s (%s)\n", ev.FileName, ev.FinalPath, formatBytes(ev.TotalSize))
		} else {
			fmt.Printf("[transfer-done] %q completed (%s)\n", ev.FileName, formatBytes(ev.TotalSize))
		}
	case session.EventTransferAborted:
		action := "paused"
		if ev.Rollback {
			action = "rolled back"
		}
		fmt.Printf("[transfer-%s] id=%s (%s)\n", action, shortID(ev.TransferID), ev.Reason)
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

func shortID(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

func formatBytes(n uint64) string {
	const (
		KB = 1024
		MB = 1024 * KB
		GB = 1024 * MB
	)
	switch {
	case n >= GB:
		return fmt.Sprintf("%.2f GiB", float64(n)/GB)
	case n >= MB:
		return fmt.Sprintf("%.2f MiB", float64(n)/MB)
	case n >= KB:
		return fmt.Sprintf("%.1f KiB", float64(n)/KB)
	default:
		return fmt.Sprintf("%d B", n)
	}
}
