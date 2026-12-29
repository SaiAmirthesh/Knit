# Knit — Development Plan & Evolution Timeline (PLAN)

This document tracks **how Knit actually evolved** from the initial Go CLI idea into today's zero-install, browser-only WebRTC production app.

---

## Evolution at a Glance

```mermaid
flowchart LR
    P0["Phase 0–1<br/>Go CLI + Framed TCP<br/>(TLS 1.3 + HMAC)"]
    P1["Phase 2–3<br/>Role Swap + Chunking<br/>(Resume & Rollback)"]
    P2["Phase 4<br/>QUIC Transport +<br/>Next.js 15 Local UI"]
    P3["Phase 5<br/>Next.js 16 +<br/>7-Char Codes"]
    P4["Phase 6<br/>UPnP / STUN / QR +<br/>Single Binary"]
    P5["Phase 7<br/>LAN Phone Browser<br/>(QR Prototype)"]
    P6["Phase 8 (NOW)<br/>100% Browser-Only<br/>Vercel + Render<br/>WebRTC + E2E Relay"]

    P0 --> P1 --> P2 --> P3 --> P4 --> P5 --> P6
```

| Stage | Architecture | Why It Changed |
| --- | --- | --- |
| **Initial Plan (v0.1)** | Go CLI (`knit host` / `knit join`) over framed TCP + TLS 1.3 | Proved pairing, 2-device lock, 5-attempt lockout, logical role swap, chunking, resume, and rollback fast |
| **Transport Upgrade** | Switched TCP → **QUIC** (`quic-go`, UDP + TLS 1.3) | Faster transfers and better multiplexing |
| **Local Web UI (v0.2)** | Next.js 15 (later **Next.js 16**) talking to loopback Go bridge (`127.0.0.1:8787`) | Replaced terminal commands with drag-and-drop UI, previews, and live progress |
| **Short Codes (v0.2.x)** | Replaced long `knit://host:port#token.fp` URI with **7-char printable ASCII code** | Long base32 strings were painful to share/type; bound TLS cert fingerprint into HMAC instead |
| **Connectivity & Single Binary (v0.2.x)** | Added IPv6/UPnP/NAT-PMP/STUN/QR/history/cleanup + `go:embed` single binary (`knit web`) | Eliminated Bun/Node installs for desktop users |
| **Phone Browser Test** | Added LAN HTTP `webpeer` server + QR code | Exposed real friction: WSL2 NAT hid the laptop's hotspot IP, and normal phone users still couldn't run a Go binary |
| **Final Pivot (NOW — v1.0)** | **Browser-only:** static Next.js 16 on **Vercel** + pure Go stdlib WebSocket signaling & E2E relay on **Render** (`WebRTC P2P` + `AES-256-GCM` relay fallback) | **Zero downloads, zero releases, works on every phone & laptop on any network** |

---

## Completed Phases (Historical Record)

### Phase 0–1 — Initial Foundation & CLI MVP *(Superseded)*
- [x] Built Go packages (`protocol/`, `auth/`, `transport/`, `storage/`, `role/`, `transfer/`, `session/`).
- [x] Implemented `HELLO` → `HELLO_ACK` (32B nonce) → `AUTH` (HMAC-SHA256) → `AUTH_OK` handshake over pinned TLS 1.3.
- [x] Enforced strict 2-device limit (`BUSY`), 5-attempt lockout, 10m TTL, and keepalive pings.
- [x] Added `/text` messaging with ACKs.

### Phase 2–3 — Logical Role Swap, Chunking, Resume & Rollback *(Design Carried Forward)*
- [x] Separated fixed transport role from swappable logical `SENDER`/`RECEIVER` role (`ROLE_HANDOFF`, `ROLE_REQUEST`, `ROLE_ACCEPT`, `ROLE_DENY`).
- [x] Implemented chunked file/image transfer with upfront metadata, progress, pause/resume (`.knitpart`/`.knitmeta` + bitmap), rollback cleanup, and SHA-256 verification.
- *What changed later:* The logical role-swap UX, upfront offer, live progress, pause/cancel, and 2-device lock carried straight into the browser WebRTC implementation.

### Phase 4 — QUIC & Local Next.js Web UI *(Superseded)*
- [x] Upgraded transport from framed TCP to **QUIC** (`quic-go`).
- [x] Built loopback-only Go HTTP+SSE bridge (`core/internal/bridge`).
- [x] Built Next.js + Tailwind v4 UI (`web/`), then migrated cleanly to **Next.js 16** (`webui/`), removed `web/`, added Knit `K` icon (`icon.svg`), plain `Knit` title, and looping globe hero video.

### Phase 5 — Short Codes, NAT Traversal & Single Binary *(Partially Kept)*
- [x] Replaced long base32 invite strings with **7-character printable ASCII codes** (`core/internal/auth`) — **kept!**
- [x] Built pure-Go ISO/IEC 18004 QR code generator (`core/internal/qr`) — **kept (SVG endpoint `/qr`)!**
- [x] Built pure-Go LAN IPv4/IPv6 detection, UPnP IGD / NAT-PMP, STUN client, transfer history log, stale `.knit/` cleanup, and auto-retry loop *(removed in browser-only cleanup)*.
- [x] Embedded `webui/out` into `core/bin/knit` via `go:embed` with WSL-aware browser auto-open *(removed in browser-only cleanup)*.

### Phase 6 — LAN Phone Browser Prototype (`webpeer`) *(Validated the UX, Then Replaced)*
- [x] Built mobile-friendly QR-paired HTTP+SSE page served from the laptop.
- **Key lesson learned:** Testing laptop ↔ phone on a hotspot proved users wanted **zero installs and a real URL** — not running `.exe` binaries, fighting Windows Firewall, or dealing with WSL2 NAT IPs.

### Phase 7 — Pivot to 100% Browser-Only Production Architecture *(Current)*
- [x] Built pure-Go RFC 6455 WebSocket signaling & binary relay server (`core/internal/signal/`), keeping `core/` at **zero external Go dependencies**.
- [x] Fixed RFC 6455 `Sec-WebSocket-Accept` GUID (`258EAFA5-E914-47DA-95CA-C5AB0DC85B11`) and locked it with the official Section 1.3 test vector.
- [x] Added deployable entrypoint (`core/cmd/server/main.go`), minimal `core/Dockerfile`, and `render.yaml`.
- [x] Built native browser client (`webui/src/features/rtc/`): WebRTC DataChannel (64 KiB chunks + backpressure), automatic 7s fallback to **ECDH P-256 + HKDF-SHA256 + AES-256-GCM** encrypted WebSocket relay, role swap, text ACKs, inline image previews, and one-tap downloads.
- [x] Deployed backend to **Render** (`https://knit-v54t.onrender.com`) and frontend to **Vercel** (`https://tryknit.vercel.app/`), locked down via `ALLOWED_ORIGINS`.
- [x] Polished UX:
  - Kept the full original Knit landing design with simpler, jargon-free, command-free copy.
  - Added animated **Start Session | Join Session** slider with conditional rendering on `/connect`.
  - Switched Online/Offline indicator to a lightweight **WebSocket probe** so Brave Shields and adblockers never trigger false offline states, and ensured action buttons are never locked out by the probe.
- [x] Cleaned up repository: removed dead `webui/src/features/session/`, starter SVGs, `webui/README.md`, `core/fly.toml`, and all obsolete CLI/QUIC/bridge packages; ran `go mod tidy` (0 external Go deps); streamlined `Makefile`, `ci.yml`, `Dockerfile`, `.gitignore`, and `README.md`.
- [x] Rewrote documentation (`docs/GUIDE.md`, `docs/PRD.md`, `docs/SRS.md`, `docs/ARCH.md`, `docs/PLAN.md`) to match the current browser-only product.

---

## Future Roadmap (Optional Next Steps)

- [ ] **Optional TURN server support:** Configure `TURN_URLS`, `TURN_USERNAME`, `TURN_CREDENTIAL` on Render if relay traffic grows.
- [ ] **Transfer resume in browser:** Persist chunk progress temporarily via IndexedDB/checksums to resume interrupted large transfers.
- [ ] **Folder transfer:** Stream directories as zip archives in the browser without double memory usage.
- [ ] **Friendly short codes (optional):** Offer an easy-to-type alphanumeric/word code mode alongside printable ASCII codes.
- [ ] **QR fallback inside WebSocket `created` event:** Embed the QR SVG directly in the WebSocket message so even strict image blockers never hide the QR code.
