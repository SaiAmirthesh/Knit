# Knit — Architecture & Working Guide

This guide explains how **Knit** works today in plain, easy-to-follow terms: how two browsers find each other, how files and messages travel securely, what each file in the repository does, and how to run or deploy it.

---

## 1. The Big Picture

Knit is a **100% browser-only** private 1-to-1 sharing app. Users never download or install anything — they just open the website on any phone or laptop.

There are only **two moving parts**:

| Part | Technology | Hosted On | Job |
| --- | --- | --- | --- |
| **Frontend (`webui/`)** | Next.js 16, React 19, Tailwind v4 | **Vercel** | Shows the UI, handles WebRTC, encryption, chunking, previews, and downloads |
| **Signaling Server (`core/`)** | Pure Go stdlib (0 external deps) | **Render** (Docker) | Creates 7-character room codes, pairs exactly 2 browsers, generates QR SVGs, and forwards encrypted fallback bytes when needed |

```mermaid
flowchart LR
    A["Device A Browser<br/>(Phone or Laptop)"]
    B["Device B Browser<br/>(Phone or Laptop)"]
    V["Vercel<br/>(Static Next.js UI)"]
    S["Render<br/>(Go WebSocket Server)"]

    V -. "Loads web app" .-> A
    V -. "Loads web app" .-> B
    A -- "1. Signaling (WSS)" --> S
    B -- "1. Signaling (WSS)" --> S
    A <-- "2. Direct Encrypted P2P<br/>(WebRTC DataChannel)" --> B
    A -. "2b. Fallback: E2E Encrypted<br/>Relay (AES-256-GCM)" .-> S
    S -. "Opaque ciphertext only" .-> B
```

> **Key idea:** The Go server is a **matchmaker**, not a storage server. There is **no database**, **no login**, and **no file saved on disk**.

---

## 2. How Two Devices Connect (Step by Step)

```mermaid
sequenceDiagram
    participant Host as Device A (Start Session)
    participant Sig as Go Server (/ws)
    participant Guest as Device B (Join Session)

    Host->>Sig: {"type": "create", "name": "Laptop"}
    Sig-->>Host: {"type": "created", "code": "aB3!x9Q"}
    Note over Host: Displays 7-char code + QR link (/connect#aB3!x9Q)

    Guest->>Sig: {"type": "join", "code": "aB3!x9Q", "name": "Phone"}
    Sig-->>Host: {"type": "peer_joined", "initiator": true, "peer_name": "Phone"}
    Sig-->>Guest: {"type": "peer_joined", "initiator": false, "peer_name": "Laptop"}
    Note over Sig: Room is now locked (2 devices max)

    Host->>Guest: Exchange WebRTC SDP/ICE + ECDH public key (via Sig)
    Guest-->>Host: SDP answer + ICE + ECDH public key (via Sig)

    alt Direct P2P succeeds (most networks)
        Host<<->>Guest: Files & text flow directly via WebRTC DataChannel
    else Direct P2P blocked (strict 5G / firewall, after 7s)
        Host<<->>Guest: E2E-encrypted chunks (AES-256-GCM) relayed in memory via Sig
    end
```

### What happens on the server during pairing
1. **Room creation:** The server generates a random **7-character printable ASCII code** (`crypto/rand`, case-sensitive, ~45.9 bits of entropy) and keeps the room in memory.
2. **QR code auto-join:** The host's screen shows a QR code encoding `https://<site>/connect#<code>`. Because the code lives in the URL `#fragment`, phones auto-fill and auto-join immediately without sending the code in HTTP page logs.
3. **2-device limit:** Once the second device joins, any 3rd device gets `ROOM_FULL` immediately.
4. **Lockout & expiration:**
   - **5 wrong guesses** from an IP lock that IP out for 10 minutes (`LOCKED`).
   - Unpaired rooms expire automatically after `ROOM_TTL` (default `15m`).

---

## 3. How Files, Photos, and Messages Travel

### Two transport modes
When two devices pair, Knit tries direct P2P first and automatically falls back if a network blocks it:

| Mode | Badge | How it works | What the server sees |
| --- | --- | --- | --- |
| **WebRTC DataChannel** | `Direct` | Encrypted peer-to-peer link (DTLS/SCTP) directly between both browsers | **Nothing** — bytes never touch the server |
| **WebSocket Relay Fallback** | `Encrypted` | Activates after 7s if direct P2P fails (e.g., strict 5G/corporate NAT). Each chunk is encrypted in the browser with **ECDH P-256 → HKDF-SHA256 → AES-256-GCM** using a fresh 12-byte random IV | **Only random encrypted bytes** — server never has the key |

### Chunked file transfer (64 KiB chunks)
1. **Sender** picks or drops a file and sends a `file_offer` (name, MIME type, size, chunk count).
2. **Receiver** clicks **Accept** (or accepts automatically if **Auto-accept incoming files** is checked).
3. **Sender** slices the file into **64 KiB** binary chunks (`[4-byte chunk index][chunk bytes]`) and sends them with DataChannel backpressure (`bufferedAmountLowThreshold`) so large files don't overload phone memory.
4. **Receiver** tracks live progress (chunks, %, speed) and, once complete, builds a local `Blob` URL:
   - Photos show an **inline preview** right away.
   - Every received file gets a **Save / Download** button.
5. **Pause / Cancel:** Stops streaming and clears in-flight state cleanly.

### Two-way turn-taking (Roles)
Only one device is `SENDER` at a time to keep transfers tidy:
- The host starts as `SENDER`; the joiner starts as `RECEIVER`.
- `SENDER` can click **Let Them Send ⇄** to hand over sending anytime.
- `RECEIVER` can click **Ask to Send ⇄** (with an optional short note) to request a turn.
- Swapping turns happens over the **same live connection** — no reconnecting needed.

### Quick text messages (full-duplex)
- Both devices can send and receive text messages anytime — even while a file is transferring — with delivery acknowledgements (`✓ Received`).
- Turn-taking (`Let Them Send ⇄` / `Ask to Send ⇄`) only applies to **file transfers**.

---

## 4. Online / Offline Status Check

The status badge in the `/connect` header (`Checking` / `Online` / `Offline`) checks reachability using a **lightweight WebSocket probe** (`wss://.../ws`) instead of calling `fetch("/health")`:

- Tests the **exact transport** Knit uses for pairing.
- Opens, marks **Online**, and closes cleanly without creating a room.
- Works even in **Brave Browser** or with strict adblockers/privacy extensions that block cross-origin `fetch("/health")` requests.
- Retries every **6s** while offline (handy when Render's free tier is waking up from sleep) and every **60s** while online.
- **Create Code** and **Join Session** are never locked out by the indicator.

---

## 5. Repository Layout

```text
Knit/
├── core/                           # Pure Go stdlib signaling & E2E relay server
│   ├── cmd/server/main.go          # Reads env vars, mounts server, handles graceful shutdown
│   ├── internal/
│   │   ├── auth/                   # 7-char code generation & validation
│   │   ├── qr/                     # Self-contained SVG QR generator (Versions 1–6, EC-L)
│   │   └── signal/
│   │       ├── ws.go               # Minimal RFC 6455 WebSocket server
│   │       └── server.go           # Room matchmaking, lockout, TTL reaper, CORS, relay
│   ├── Dockerfile                  # Tiny multi-stage Alpine container image
│   └── go.mod                      # Zero external dependencies
├── webui/                          # Next.js 16 + React 19 + Tailwind v4 frontend
│   ├── public/
│   │   └── 0_Earth_Global_1280x720.mp4  # Looping hero background video
│   └── src/
│       ├── app/
│       │   ├── layout.tsx          # Top strip, metadata (title: "Knit"), shell
│       │   ├── globals.css         # Theme tokens and utility styles
│       │   ├── icon.svg            # Knit "K" favicon
│       │   ├── page.tsx            # Landing page
│       │   └── connect/page.tsx    # App page (status badge, Pairing / Workspace, Log)
│       ├── features/
│       │   ├── landing/            # Hero, StatsStrip, Features, HowToUse, About, FAQ, Footer
│       │   ├── rtc/                # Browser WebRTC + E2E relay engine
│       │   │   ├── signal.ts       # Signal URL parsing, ICE fetch, QR URL builder
│       │   │   ├── crypto.ts       # WebCrypto ECDH P-256 + HKDF + AES-256-GCM
│       │   │   ├── types.ts        # Shared UI snapshot & transfer types
│       │   │   └── useWebRTCSession.ts  # Full session hook + WS reachability probe
│       │   ├── pairing/Pairing.tsx # Start/Join slider card + waiting code & QR card
│       │   ├── workspace/          # RoleBar, TransferPanel, MessagePanel
│       │   └── activity/Activity.tsx  # Collapsible event log
│       └── shared/                 # Brand logo & byte/speed/time formatters
├── render.yaml                     # Render Blueprint for core/
├── Makefile                        # Local dev, build, and check shortcuts
└── .github/workflows/ci.yml        # Automated Go & frontend CI checks
```

---

## 6. Server Endpoints (`core/`)

| Endpoint | Method | Purpose |
| --- | --- | --- |
| `/health` | `GET` | Returns `{"status":"ok","rooms":N,"relay":true}` (used by Render health checks) |
| `/ice` | `GET` | Returns STUN (and optional TURN) servers for WebRTC |
| `/qr?text=...` | `GET` | Returns a crisp `image/svg+xml` QR code (1–134 bytes) |
| `/ws` | `GET` (WebSocket) | Signaling JSON messages + optional opaque binary relay chunks |

### WebSocket JSON messages
- **Client → Server:** `create`, `join`, `signal`, `relay_meta`, `leave`
- **Server → Client:** `created`, `peer_joined`, `signal`, `relay_meta`, `peer_left`, `left`, `error` (`ROOM_FULL`, `INVALID_CODE`, `LOCKED`, `EXPIRED`)

---

## 7. Security & Privacy Model

- **Encrypted everywhere:** WebRTC encrypts direct traffic (DTLS 1.3 / SCTP); relay fallback encrypts every message and chunk in the browser using **AES-256-GCM** before sending.
- **Zero persistence:** No database, no cloud bucket, no transfer history stored on the server.
- **Constant-time checks & lockout:** Room code matching uses `subtle.ConstantTimeCompare`; 5 failed joins lock an IP out for 10 minutes.
- **Origin allowlisting:** Set `ALLOWED_ORIGINS` on Render to restrict CORS and WebSocket upgrades to your exact frontend domain(s).
- **Safe local rendering:** Received files stay in browser memory as `Blob` URLs until downloaded and are freed when the tab closes.

---

## 8. Configuration & Deployment

### Backend environment variables (Render)

| Variable | Default | Description |
| --- | --- | --- |
| `PORT` | `8080` | HTTP/WebSocket listen port |
| `ENABLE_RELAY` | `true` | Allow opaque E2E-encrypted WebSocket relay fallback |
| `ROOM_TTL` | `15m` | How long an unpaired room stays open |
| `ALLOWED_ORIGINS` | *(allow all)* | Comma-separated exact origins (e.g., `https://tryknit.vercel.app`) |
| `TURN_URLS` | *(none)* | Optional comma-separated TURN server URLs |
| `TURN_USERNAME` | *(none)* | Optional TURN username |
| `TURN_CREDENTIAL` | *(none)* | Optional TURN credential |

### Frontend environment variable (Vercel)

| Variable | Default | Description |
| --- | --- | --- |
| `NEXT_PUBLIC_SIGNAL_URL` | `http://127.0.0.1:8080` | Full URL of your Go server (e.g., `https://knit-v54t.onrender.com`). Automatically converted to `wss://` for WebSockets. **Redeploy Vercel after changing.** |

### Running locally

```bash
# Terminal 1 — Go signaling & relay server
make dev-backend

# Terminal 2 — Next.js UI
make dev-frontend

# Run all checks (fmt, vet, race tests, build, tsc, lint)
make check
```
