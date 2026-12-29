package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"Knit/internal/auth"
	"Knit/internal/bridge"
	"Knit/internal/history"
	"Knit/internal/nat"
	"Knit/internal/qr"
	"Knit/internal/session"
	"Knit/internal/storage"
	"Knit/internal/transport"
	"Knit/internal/webpeer"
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
	case "clean":
		if err := runClean(os.Args[2:]); err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			os.Exit(1)
		}
	case "history":
		if err := runHistory(os.Args[2:]); err != nil {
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
	fmt.Println("Knit - 1-to-1 encrypted peer-to-peer sharing (v0.2)")
	fmt.Println()
	fmt.Println("Usage:")
	fmt.Println("  knit host [--bind 0.0.0.0] [--port 9443] [--host <ip>] [--ttl 10m] [--name <name>] [--upnp] [--stun] [--stun-server <addr>] [--auto-accept] [--phone] [--no-qr]")
	fmt.Println("  knit join <code> [--name <name>] [--auto-accept] [--max-retries 5] [--retry-delay 2s]")
	fmt.Println("  knit join --addr <ip:port> --token <token> --fp <fp> [--name <name>] [--auto-accept]")
	fmt.Println("  knit web [--listen 127.0.0.1:8787] [--no-open]")
	fmt.Println("  knit clean [--older-than 24h] [--dry-run]")
	fmt.Println("  knit history [--limit 20]")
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
	enableUPnP := fs.Bool("upnp", false, "attempt UPnP / NAT-PMP automatic UDP port forwarding")
	enableSTUN := fs.Bool("stun", false, "query STUN servers to discover public reflexive endpoint")
	stunServer := fs.String("stun-server", "", "custom STUN server host:port (used with --stun)")
	autoAccept := fs.Bool("auto-accept", false, "automatically accept incoming file transfers")
	enablePhone := fs.Bool("phone", false, "start a local HTTP phone-browser QR endpoint on your Wi-Fi/hotspot")
	noQR := fs.Bool("no-qr", false, "do not print QR code in the terminal")
	if err := fs.Parse(args); err != nil {
		return err
	}

	destDir, _ := storage.DefaultDestDir()
	bindAddr := net.JoinHostPort(*bind, strconv.Itoa(*port))
	host, err := session.StartHost(bindAddr, *advHost, session.Config{
		PeerName:   *name,
		PairingTTL: *ttl,
		DestDir:    destDir,
		AutoAccept: *autoAccept,
	})
	if err != nil {
		return err
	}
	defer host.Close()

	inv := host.Invite()
	addrs := transport.DetectLocalAddresses()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	var mapping *nat.Mapping
	if *enableUPnP {
		natCtx, cancel := context.WithTimeout(ctx, 6*time.Second)
		lease := *ttl
		if lease < 30*time.Minute {
			lease = 30 * time.Minute
		}
		m, mErr := nat.MapPort(natCtx, "UDP", addrs.LANIPv4, inv.Port, inv.Port, lease, "Knit P2P")
		cancel()
		if mErr != nil {
			fmt.Printf("NAT port-forwarding unavailable: %v\n", mErr)
		} else {
			mapping = m
			defer func() {
				cctx, ccancel := context.WithTimeout(context.Background(), 3*time.Second)
				_ = mapping.Close(cctx)
				ccancel()
			}()
			fmt.Printf("NAT mapping active (%s): UDP %d -> %s:%d\n", m.Method, m.ExternalPort, m.InternalIP, m.InternalPort)
		}
	}

	var stunAddr *net.UDPAddr
	if *enableSTUN {
		var servers []string
		if s := strings.TrimSpace(*stunServer); s != "" {
			servers = []string{s}
		}
		stunCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		ep, srv, sErr := nat.DiscoverPublicEndpoint(stunCtx, servers)
		cancel()
		if sErr != nil {
			fmt.Printf("STUN discovery unavailable: %v\n", sErr)
		} else {
			stunAddr = ep
			fmt.Printf("STUN (%s) discovered public endpoint: %s\n", srv, ep.String())
		}
	}

	primaryCode := host.InviteCode()
	fmt.Printf("Listening on %s (TTL: %s", host.Addr(), *ttl)
	if *autoAccept {
		fmt.Print(", auto-accept ON")
	}
	fmt.Println(")")
	fmt.Printf("Share this invite code with your peer (shown once):\n\n  %s\n\n", primaryCode)

	if addrs.PublicIPv6 != "" && addrs.PublicIPv6 != inv.Host {
		v6Inv := inv
		v6Inv.Host = addrs.PublicIPv6
		if code, e := v6Inv.Encode(); e == nil {
			fmt.Printf("Public IPv6 invite code (works across networks with IPv6):\n  %s\n\n", code)
		}
	}
	if mapping != nil && mapping.ExternalIP != "" && mapping.ExternalIP != inv.Host {
		extInv := inv
		extInv.Host = mapping.ExternalIP
		extInv.Port = mapping.ExternalPort
		if code, e := extInv.Encode(); e == nil {
			fmt.Printf("Public IPv4 invite code (%s):\n  %s\n\n", mapping.Method, code)
		}
	}
	if stunAddr != nil && stunAddr.IP != nil {
		stunInv := inv
		stunInv.Host = stunAddr.IP.String()
		if mapping != nil {
			stunInv.Port = mapping.ExternalPort
		}
		if stunInv.Host != inv.Host && (mapping == nil || stunInv.Host != mapping.ExternalIP) {
			if code, e := stunInv.Encode(); e == nil {
				fmt.Printf("Public STUN invite code (requires open/forwarded UDP %d):\n  %s\n\n", stunInv.Port, code)
			}
		}
	}

	var wp *webpeer.Server
	if *enablePhone && inv.Code != "" {
		advIP := addrs.LANIPv4
		if advIP == "" {
			advIP = inv.Host
		}
		var wpErr error
		wp, wpErr = webpeer.Start(webpeer.Config{
			ListenAddr:    "0.0.0.0:0",
			AdvertiseHost: advIP,
			Code:          inv.Code,
			HostName:      *name,
			DestDir:       destDir,
			TTL:           *ttl,
			Callbacks: webpeer.Callbacks{
				OnPaired: func(peerName string) {
					fmt.Printf("[phone-connected] %q paired over LAN browser\n", peerName)
				},
				OnUnpaired: func(reason string) {
					fmt.Printf("[phone-disconnected] %s\n", reason)
				},
				OnText: func(_, peerName, body string) {
					fmt.Printf("[%s]: %s\n", peerName, body)
				},
				OnFileReceived: func(transferID, fileName, kind string, totalSize uint64, finalPath string) {
					_ = history.Append(destDir, history.Entry{
						Direction:  "in",
						TransferID: transferID,
						FileName:   fileName,
						Kind:       kind,
						TotalSize:  totalSize,
						FinalPath:  finalPath,
						Status:     "completed",
					})
					fmt.Printf("[phone-file] %q saved to %s (%s)\n", fileName, finalPath, formatBytes(totalSize))
				},
			},
		})
		if wpErr != nil {
			fmt.Printf("Phone browser server unavailable: %v\n", wpErr)
		} else {
			defer wp.Close()
			fmt.Printf("Phone browser sharing ready!\n  Open on phone: %s\n  Code: %s\n\n", wp.ShortURL(), inv.Code)
			if !*noQR {
				if rendered, qErr := qr.RenderTerminal(wp.URL()); qErr == nil {
					fmt.Println("Scan this QR code with your phone camera (opens Safari/Chrome):")
					fmt.Print(rendered)
					fmt.Println()
				}
			}
		}
	}

	if !*noQR && wp == nil {
		if rendered, qErr := qr.RenderTerminal(primaryCode); qErr == nil {
			fmt.Println("Scan QR code (primary invite):")
			fmt.Print(rendered)
			fmt.Println()
		}
	}

	if addrs.PublicIPv6 == "" && mapping == nil {
		fmt.Println("Note: No public IPv6 or UPnP/NAT-PMP mapping active.")
		fmt.Println("Works on same LAN/hotspot/VPN directly; for internet peers use --upnp, IPv6, or forward UDP", inv.Port)
	}
	fmt.Println("Waiting for peer... Type /help for commands.")

	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-ctx.Done():
				return
			case ev := <-host.Events():
				recordHistoryEvent(destDir, ev)
				printEvent(ev)
				if ev.Type == session.EventDisconnected {
					fmt.Println("Still listening — peer can reconnect with the same invite code to resume.")
				}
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
	autoAccept := fs.Bool("auto-accept", false, "automatically accept incoming file transfers")
	maxRetries := fs.Int("max-retries", 5, "automatic reconnect attempts on connection drop (0 disables)")
	retryDelay := fs.Duration("retry-delay", 2*time.Second, "initial delay before reconnecting (exponential backoff up to 15s)")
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

	destDir, _ := storage.DefaultDestDir()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	delay := *retryDelay
	if delay <= 0 {
		delay = 2 * time.Second
	}
	const maxBackoff = 15 * time.Second

	for attempt := 0; ; attempt++ {
		if attempt > 0 {
			fmt.Printf("Reconnecting in %s (attempt %d/%d)...\n", delay, attempt, *maxRetries)
			select {
			case <-ctx.Done():
				return nil
			case <-time.After(delay):
			}
			delay *= 2
			if delay > maxBackoff {
				delay = maxBackoff
			}
		}

		dialCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		fmt.Printf("Connecting to %s (QUIC / TLS 1.3)...\n", inv.Addr())
		ps, jErr := session.Join(dialCtx, inv, session.Config{
			PeerName:   *name,
			DestDir:    destDir,
			AutoAccept: *autoAccept,
		})
		cancel()
		if jErr != nil {
			if ctx.Err() != nil {
				return nil
			}
			if isNonRetryableJoinErr(jErr) || attempt >= *maxRetries {
				return jErr
			}
			fmt.Printf("Connection failed: %v\n", jErr)
			continue
		}

		// Reset backoff after a successful connection.
		delay = *retryDelay
		if delay <= 0 {
			delay = 2 * time.Second
		}

		dropped := make(chan struct{}, 1)
		sessionCtx, cancelSession := context.WithCancel(ctx)
		go func() {
			for {
				select {
				case <-sessionCtx.Done():
					return
				case ev := <-ps.Events():
					recordHistoryEvent(destDir, ev)
					printEvent(ev)
					if ev.Type == session.EventDisconnected {
						select {
						case dropped <- struct{}{}:
						default:
						}
						cancelSession()
						return
					}
				}
			}
		}()

		userQuit := runREPLWithQuit(sessionCtx, func() (*session.PeerSession, bool) {
			return ps, true
		}, stop)
		cancelSession()
		_ = ps.Close()

		if userQuit || ctx.Err() != nil {
			return nil
		}
		select {
		case <-dropped:
			if attempt >= *maxRetries {
				return fmt.Errorf("connection dropped and max retries (%d) reached", *maxRetries)
			}
			fmt.Println("Connection dropped — will attempt to reconnect...")
		default:
			return nil
		}
	}
}

func isNonRetryableJoinErr(err error) bool {
	if errors.Is(err, session.ErrPairingLocked) || errors.Is(err, session.ErrPeerBusy) {
		return true
	}
	msg := err.Error()
	return strings.Contains(msg, "auth rejected") || strings.Contains(msg, "fingerprint mismatch")
}

func runClean(args []string) error {
	fs := flag.NewFlagSet("clean", flag.ContinueOnError)
	olderThan := fs.Duration("older-than", 24*time.Hour, "delete .knitpart/.knitmeta files older than this duration")
	dryRun := fs.Bool("dry-run", false, "show what would be deleted without removing files")
	if err := fs.Parse(args); err != nil {
		return err
	}

	destDir, err := storage.DefaultDestDir()
	if err != nil {
		return err
	}
	res, err := storage.CleanStaging(destDir, *olderThan, *dryRun)
	if err != nil {
		return err
	}
	if res.FilesRemoved == 0 {
		fmt.Printf("No stale staging files older than %s in %s/%s.\n", *olderThan, destDir, storage.StagingDirName)
		return nil
	}
	verb := "Removed"
	if *dryRun {
		verb = "Would remove"
	}
	fmt.Printf("%s %d stale file(s) (%s) from %s/%s:\n", verb, res.FilesRemoved, formatBytes(res.BytesFreed), destDir, storage.StagingDirName)
	for _, name := range res.Removed {
		fmt.Printf("  - %s\n", name)
	}
	return nil
}

func runHistory(args []string) error {
	fs := flag.NewFlagSet("history", flag.ContinueOnError)
	limit := fs.Int("limit", 20, "maximum number of recent entries to display")
	if err := fs.Parse(args); err != nil {
		return err
	}

	destDir, err := storage.DefaultDestDir()
	if err != nil {
		return err
	}
	entries, err := history.Load(destDir, *limit)
	if err != nil {
		return err
	}
	if len(entries) == 0 {
		fmt.Printf("No transfer history yet (%s).\n", history.Path(destDir))
		return nil
	}
	for _, e := range entries {
		sizeStr := ""
		if e.TotalSize > 0 {
			sizeStr = " (" + formatBytes(e.TotalSize) + ")"
		}
		fmt.Printf("[%s] %-9s %-3s %s%s peer=%q\n", e.Timestamp, e.Status, e.Direction, e.FileName, sizeStr, e.PeerName)
	}
	return nil
}

func recordHistoryEvent(destDir string, ev session.Event) {
	switch ev.Type {
	case session.EventTransferDone:
		dir := "out"
		if ev.FinalPath != "" {
			dir = "in"
		}
		_ = history.Append(destDir, history.Entry{
			Direction:  dir,
			PeerName:   ev.PeerName,
			TransferID: ev.TransferID,
			FileName:   ev.FileName,
			Kind:       ev.Kind,
			TotalSize:  ev.TotalSize,
			FinalPath:  ev.FinalPath,
			Status:     "completed",
		})
	case session.EventTransferAborted:
		status := "paused"
		if ev.Rollback {
			status = "aborted"
		}
		_ = history.Append(destDir, history.Entry{
			Direction:  "in",
			PeerName:   ev.PeerName,
			TransferID: ev.TransferID,
			FileName:   ev.FileName,
			Status:     status,
			Reason:     ev.Reason,
		})
	case session.EventTransferRejected:
		_ = history.Append(destDir, history.Entry{
			Direction:  "in",
			PeerName:   ev.PeerName,
			TransferID: ev.TransferID,
			FileName:   ev.FileName,
			Status:     "rejected",
			Reason:     ev.Reason,
		})
	}
}

func runWeb(args []string) error {
	fs := flag.NewFlagSet("web", flag.ContinueOnError)
	listen := fs.String("listen", bridge.DefaultListenAddr, "loopback HTTP address for local web UI bridge")
	noOpen := fs.Bool("no-open", false, "do not automatically open the web UI in a browser")
	if err := fs.Parse(args); err != nil {
		return err
	}

	srv, err := bridge.NewServer(bridge.Config{})
	if err != nil {
		return err
	}
	dest, _ := storage.DefaultDestDir()
	url := "http://" + *listen
	fmt.Printf("Knit listening on %s\n", url)
	fmt.Printf("Downloads are always saved to: %s\n", dest)
	if bridge.HasEmbeddedUI() {
		fmt.Println("Built-in Web UI is ready — opening in your browser (use --no-open to skip).")
		if !*noOpen {
			go func() {
				time.Sleep(250 * time.Millisecond)
				openBrowser(url)
			}()
		}
	} else {
		fmt.Println("UI not embedded in this build. Run `make build-single` or: cd webui && bun run dev")
	}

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

func openBrowser(url string) {
	var candidates [][]string
	switch runtime.GOOS {
	case "darwin":
		candidates = [][]string{{"open", url}}
	case "windows":
		candidates = [][]string{{"rundll32", "url.dll,FileProtocolHandler", url}}
	default:
		if isWSL() {
			candidates = [][]string{
				{"wslview", url},
				{"cmd.exe", "/c", "start", "", url},
				{"explorer.exe", url},
				{"xdg-open", url},
			}
		} else {
			candidates = [][]string{{"xdg-open", url}}
		}
	}

	for _, args := range candidates {
		path, err := exec.LookPath(args[0])
		if err != nil {
			continue
		}
		if err := exec.Command(path, args[1:]...).Start(); err == nil {
			return
		}
	}
	fmt.Printf("Could not open browser automatically — open %s manually.\n", url)
}

func isWSL() bool {
	if os.Getenv("WSL_DISTRO_NAME") != "" {
		return true
	}
	data, err := os.ReadFile("/proc/sys/kernel/osrelease")
	if err != nil {
		return false
	}
	return strings.Contains(strings.ToLower(string(data)), "microsoft")
}

func runREPL(ctx context.Context, getPeer func() (*session.PeerSession, bool), stop func()) {
	_ = runREPLWithQuit(ctx, getPeer, stop)
}

func runREPLWithQuit(ctx context.Context, getPeer func() (*session.PeerSession, bool), stop func()) bool {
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
			return false
		case line, ok := <-inputCh:
			if !ok {
				stop()
				return true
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
				return true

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
