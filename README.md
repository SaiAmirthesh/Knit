# Knit

Private, server-less **1-to-1** sharing for files, photos, and text—encrypted, resumable, and saved straight to your `Downloads/Knit` folder.

Knit connects **exactly two devices** directly using a one-time invite code, with no cloud server, no account, and no upload limits. Either device can hand off or request a turn to send without reconnecting.

---

## Features

- **Strictly 2 devices max** — once the second device joins, any extra connection attempt is immediately rejected.
- **One-time invite code** — `knit://<host>:<port>#<token>.<fingerprint>` over **QUIC (UDP + TLS 1.3)** with mandatory certificate pinning, HMAC-SHA256 challenge-response auth, and **5-attempt lockout**.
- **Large files, resumable** — files and images stream as **1 MiB** raw binary chunks (zero encoding bloat) with per-chunk CRC32 and full-file SHA-256 verification. Interrupted transfers resume automatically instead of restarting from 0%.
- **Safe staging & rollback** — incoming data writes to `Downloads/Knit/.knit/` and moves atomically into `Downloads/Knit/` only after verification. Aborting/rolling back deletes temporary files cleanly.
- **Turn-taking role swap** — send voluntarily (`Let Them Send` / `/handoff`) or ask for a turn (`Ask to Send` / `/request-send`) over the same live connection.
- **Quick text alongside files** — control and text frames interleave between file chunks so large uploads never stall messages or aborts.
- **Go core + Next.js / Bun UI** — Go 1.22 backend (`core/`, using `quic-go` for QUIC transport) paired with a local Next.js + Tailwind v4 frontend (`webui/`).

---

## Project Layout

```text
Knit/
├── core/               # Go 1.22 engine, CLI (host / join / web), and localhost HTTP+SSE bridge
├── webui/              # Next.js 16 + React 19 + Tailwind v4 UI (managed with Bun)
├── mobile/             # Reserved for future mobile client
├── docs/               # PRD.md, SRS.md, ARCH.md, PLAN.md, GUIDE.md
├── Makefile            # Setup, dev, build, test, and clean shortcuts
└── LICENSE             # MIT License
```

> **Note:** All received files always save directly to `~/Downloads/Knit` (Windows: `%USERPROFILE%\Downloads\Knit`).

---

## Prerequisites

- **Go** `1.22+` (for `core/`)
- **Bun** `1.x` (for `webui/`)
- **make** (optional, for shortcut commands below)

---

## Setup

### Using Make (recommended)

```bash
make setup
```

### Manual Setup

```bash
# Backend (Go core)
cd core && go mod download && go vet ./...

# Frontend (Next.js + Bun)
cd webui && bun install
```

---

## Running Knit

### Option 1: Web UI (Recommended)

Start the local Go bridge and the Next.js UI in two terminals:

```bash
# Terminal 1 — Local Go bridge (binds strictly to 127.0.0.1:8787)
make dev-backend
# or: cd core && go run ./cmd/Knit web

# Terminal 2 — Next.js UI via Bun (http://localhost:3000)
make dev-frontend
# or: cd webui && bun run dev
```

Open **http://localhost:3000**, click **Start Sharing**, then either **Start a session** (Host) or **Join a session** (Client).

> **Testing two peers on the same machine:** run a second bridge on another port (`cd core && go run ./cmd/Knit web --listen 127.0.0.1:8788`) and a second UI pointing at it (`cd webui && NEXT_PUBLIC_BRIDGE_URL=http://127.0.0.1:8788 bun run dev -- --port 3001`), or pair the browser with the CLI below.

### Option 2: Terminal CLI

```bash
# Terminal 1 — Host (initial SENDER)
cd core && go run ./cmd/Knit host --host 127.0.0.1 --port 9443

# Terminal 2 — Client (initial RECEIVER)
cd core && go run ./cmd/Knit join '<invite-code-printed-by-host>'
```

**CLI Commands:**

| Command | Role | Description |
| --- | --- | --- |
| `/text <message>` | `SENDER` | Send a UTF-8 text message |
| `/send <path>` | `SENDER` | Offer a file or image for chunked transfer |
| `/accept` / `/reject [reason]` | `RECEIVER` | Accept or decline an incoming transfer |
| `/pause` | Both | Pause active transfer (keeps partial data for resume) |
| `/abort` | Both | Cancel and roll back (deletes partial staging files) |
| `/handoff` | `SENDER` | Hand off the `SENDER` role to the peer |
| `/request-send [reason]` | `RECEIVER` | Ask to become the `SENDER` |
| `/accept-role` / `/deny-role [reason]` | `SENDER` | Approve or deny a pending role request |
| `/status` | Both | Show connection status, peer name, and role |
| `/quit` | Both | Close session and exit |

---

## Testing & Building

```bash
make check         # Run all CI pipeline checks locally (fmt, vet, test, build, cross-compile, typecheck)
make test          # Run Go tests with race detector
make vet           # Run go vet on core/
make typecheck     # Run TypeScript typecheck on webui/
make build         # Build core binary (core/bin/knit) and Next.js production bundle
make clean         # Remove build artifacts (core/bin, webui/.next)
```

---

## Networking Note (v0.1)

Knit v0.1 uses direct **QUIC (UDP `IP:Port`)** connections with zero central servers. It works out-of-the-box on the **same Wi-Fi/LAN**, **IPv6**, **overlay VPNs** (Tailscale, WireGuard, ZeroTier), **public IPs**, or **port-forwarded home routers** (forward UDP). Automatic NAT/CGNAT traversal (UPnP/NAT-PMP, STUN, hole-punching) is planned for future iterations.

---

## Documentation

- [docs/GUIDE.md](docs/GUIDE.md) — Complete technical deep dive (protocols, wire layout, packet flows, tradeoffs)
- [docs/PRD.md](docs/PRD.md) — Product requirements & roadmap
- [docs/SRS.md](docs/SRS.md) — Software & security requirements
- [docs/ARCH.md](docs/ARCH.md) — Architecture & state machines
- [docs/PLAN.md](docs/PLAN.md) — Incremental implementation plan

---

## License

Released under the [MIT License](LICENSE).
