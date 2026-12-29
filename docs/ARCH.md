# Knit — Architecture Document (ARCH)

**Version:** 1.0 (Browser-Only Production Architecture)  
**Repository Layout:** `core/` (pure Go stdlib signaling & relay server on Render), `webui/` (Next.js 16 static UI on Vercel), `docs/`

---

## 1. Architectural Principles

1. **Zero Downloads for Users:** Everything runs inside standard mobile and desktop browsers.
2. **Zero File Persistence:** The backend is completely stateless and in-memory — no database, no disk storage, no cloud bucket.
3. **Pure Standard Library Backend:** `core/` has **zero external Go dependencies** (including a minimal RFC 6455 WebSocket server and pure-Go QR encoder), building in under a second into a tiny Docker image.
4. **P2P First, Encrypted Relay Always Available:** Direct WebRTC DataChannel delivers maximum speed and zero server bandwidth; if strict NAT/5G blocks P2P, traffic transparently falls back to an **end-to-end encrypted WebSocket relay** where the server only sees opaque ciphertext.
5. **Strict 2-Device Rooms & Logical Turn-Taking:** Keeps pairing, security, and UI state simple and predictable.

---

## 2. System Topology

```mermaid
flowchart TB
    subgraph HOSTING["Hosted Services"]
        VERCEL["Vercel<br/>(Static Next.js 16 Export)"]
        RENDER["Render<br/>(Docker: core/cmd/server)"]
    end

    subgraph CLIENT_A["Browser A (Host / Initial SENDER)"]
        UI_A["Next.js UI<br/>(Pairing / Workspace / Activity)"]
        RTC_A["useWebRTCSession<br/>(WebRTC + WebCrypto + Chunker)"]
    end

    subgraph CLIENT_B["Browser B (Guest / Initial RECEIVER)"]
        UI_B["Next.js UI<br/>(Pairing / Workspace / Activity)"]
        RTC_B["useWebRTCSession<br/>(WebRTC + WebCrypto + Chunker)"]
    end

    VERCEL -. "Serves HTML/JS/CSS" .-> UI_A
    VERCEL -. "Serves HTML/JS/CSS" .-> UI_B
    UI_A --> RTC_A
    UI_B --> RTC_B

    RTC_A -- "WSS /ws (signaling)" --> RENDER
    RTC_B -- "WSS /ws (signaling)" --> RENDER
    RTC_A <-- "Direct DTLS/SCTP<br/>WebRTC DataChannel (64 KiB chunks)" --> RTC_B
    RTC_A -. "Fallback: AES-256-GCM binary relay" .-> RENDER
    RENDER -. "Opaque ciphertext" .-> RTC_B
```

---

## 3. Package & Module Boundaries

### Backend (`core/`) — 100% Go stdlib
- **`core/cmd/server/main.go`**: Reads environment configuration (`PORT`, `ALLOWED_ORIGINS`, `ROOM_TTL`, `ENABLE_RELAY`, `TURN_*`), mounts `signal.Server`, handles `SIGINT`/`SIGTERM` graceful shutdown.
- **`core/internal/auth/auth.go`**: Cryptographically random **7-character printable ASCII** code generation (`crypto/rand`, uniform rejection sampling across `0x21`–`0x7E`), validation, and attempt limiter helpers.
- **`core/internal/qr/qr.go`**: Self-contained ISO/IEC 18004 QR code generator (Byte mode, EC-L, Versions 1–6 up to 134 bytes) emitting crisp `image/svg+xml` via `RenderSVG()` (and terminal rendering via `RenderTerminal()`).
- **`core/internal/signal/ws.go`**: Minimal RFC 6455 WebSocket server with exact Section 1.3 handshake (`258EAFA5-E914-47DA-95CA-C5AB0DC85B11`), frame masking/fragmentation, auto-Pong, write mutex, and size limits (`256 KiB` text / `2 MiB` binary).
- **`core/internal/signal/server.go`**: In-memory room registry, constant-time code matching, strict 2-device lock, per-IP 5-attempt lockout, 30s TTL/lockout reaper, 25s WebSocket keepalive pings, exact-origin CORS middleware, and HTTP handlers (`/health`, `/ice`, `/qr`, `/ws`).

### Frontend (`webui/`) — Next.js 16 + React 19 + Tailwind v4
- **`src/app/layout.tsx`**: App shell, top banner strip, metadata (`title: "Knit"`), `icon.svg` favicon.
- **`src/app/page.tsx` + `src/features/landing/`**: Marketing/intro landing page (`Hero` with looping MP4 video, `StatsStrip`, `Features`, `HowToUse`, `AboutSection`, `FaqSection`, `CtaFooter`).
- **`src/app/connect/page.tsx`**: Main app header (`Online`/`Offline`, peer status, `Direct`/`Encrypted` transport pill, role badge, log toggle, disconnect) switching between `Pairing` and `Workspace`.
- **`src/features/rtc/`**:
  - `signal.ts`: Normalizes `NEXT_PUBLIC_SIGNAL_URL` (`http`/`https`/`ws`/`wss` → `httpBase` + `wsUrl`), fetches `/ice`, builds `/qr` URLs.
  - `crypto.ts`: Native WebCrypto helpers — `generateKeyPair()` (ECDH P-256), `deriveSharedKey()` (HKDF-SHA256 salted with room code → AES-256-GCM 256-bit key), `encryptBytes`/`decryptBytes`, `encryptJSON`/`decryptJSON`.
  - `types.ts`: Strongly typed snapshot, message, transfer, and role types.
  - `useWebRTCSession.ts`: Core browser session hook handling WebSocket signaling, WebSocket reachability probe (Brave-safe), WebRTC negotiation, 7s relay fallback, chunk streaming with backpressure, Blob assembly, role swap, and logging.
- **`src/features/pairing/Pairing.tsx`**: Animated **Start Session | Join Session** slider toggle with conditional rendering, waiting room code/link/QR card, and `#fragment` auto-join.
- **`src/features/workspace/`**: `RoleBar`, `TransferPanel` (drag-drop, progress bar, previews, download button), `MessagePanel` (live chat + ACKs).
- **`src/features/activity/Activity.tsx`**: Collapsible activity log drawer.
- **`src/shared/`**: `Brand.tsx` (geometric K mark) and `format.ts` (bytes, speed, time).

---

## 4. Pairing, Negotiation & Fallback Flow

```mermaid
sequenceDiagram
    participant A as Host Browser
    participant S as Go Server (/ws)
    participant B as Guest Browser

    A->>S: create { name }
    S-->>A: created { code, ttl_sec, relay }
    Note over A: Shows 7-char code + QR (/connect#code)

    B->>S: join { code, name }
    S-->>A: peer_joined { peer_name, initiator: true, relay }
    S-->>B: peer_joined { peer_name, initiator: false, relay }

    par Both generate ECDH P-256 key pairs
        A->>S: signal { kind: "e2e_pub", jwk }
        B->>S: signal { kind: "e2e_pub", jwk }
    and WebRTC handshake (initiator = Host)
        A->>S: signal { kind: "sdp", offer }
        S-->>B: signal { kind: "sdp", offer }
        B->>S: signal { kind: "sdp", answer }
        S-->>A: signal { kind: "sdp", answer }
        A<<->>B: Trickled ICE candidates via signal
    end

    alt DataChannel "knit-data" opens within 7s
        Note over A,B: transport_mode = "p2p" (Direct)
    else ICE fails or 7s timeout expires
        Note over A,B: transport_mode = "relay" (AES-256-GCM via /ws)
    end
```

---

## 5. Relay Encryption & Binary Chunk Layout

### Binary Chunk Packet
Every file chunk (up to **64 KiB**) uses a minimal 4-byte header:

```text
+---------------------------+----------------------------------------+
| chunk_index (4B uint32BE) | raw_chunk_bytes (0 .. 65,536 bytes)    |
+---------------------------+----------------------------------------+
```

### Relay Envelope (when `transport_mode === "relay"`)
- **Binary chunks** sent as WebSocket binary frames:
  ```text
  [ 12B random IV ] [ AES-256-GCM ciphertext + 16B auth tag ]
  ```
- **Control packets** (`text`, `file_offer`, `role_handoff`, etc.) sent via `relay_meta` JSON:
  ```json
  { "type": "relay_meta", "payload": { "box": "<base64(12B IV || ciphertext)>" } }
  ```
- Both sides derive the 256-bit AES-GCM key independently using:
  `HKDF-SHA256(ikm = ECDH_P256(ownPriv, peerPub), salt = "knit-e2e-v1:" + roomCode, info = "knit-aes-gcm-key")`.
- Because `peerPub` is exchanged during signaling and mixed with the shared room code, the relay server never holds the key and cannot read or modify transferred data.

---

## 6. State Machines

### Transfer State Machine (per browser)
```mermaid
stateDiagram-v2
    [*] --> Idle
    Idle --> Offered: file_offer sent/received
    Offered --> Idle: file_reject / file_abort
    Offered --> Active: file_accept (or auto-accept)
    Active --> Idle: file_abort (pause/cancel)
    Active --> Completed: all chunks + file_done (Blob URL created)
    Completed --> Idle: ready for next transfer
```

### Role-Swap State Machine
```mermaid
stateDiagram-v2
    [*] --> HostSending: peer_joined
    HostSending --> GuestSending: Host role_handoff -> Guest role_ack
    HostSending --> RequestedByGuest: Guest role_request
    RequestedByGuest --> GuestSending: Host Accept (role_handoff -> role_ack)
    RequestedByGuest --> HostSending: Host Deny (role_deny)
    GuestSending --> HostSending: Guest role_handoff -> Host role_ack
    GuestSending --> RequestedByHost: Host role_request
    RequestedByHost --> HostSending: Guest Accept (role_handoff -> role_ack)
    RequestedByHost --> GuestSending: Guest Deny (role_deny)
```

---

## 7. Reliability Notes & Real-World Findings

- **Brave Shields & Privacy Blockers:** Cross-origin `fetch("/health")` requests to `onrender.com` are blocked by Brave Shields (`0 B transferred`). Knit therefore checks reachability with a lightweight **WebSocket probe** directly on `/ws`, matching the real pairing transport.
- **Render Free-Tier Cold Starts:** Services sleep after ~15 minutes idle and take 20–30s to wake. The probe uses a `25s` timeout and retries every `6s` while offline, and **Create Code** / **Join Session** are never disabled by the indicator.
- **Exact Origin Allowlisting:** `ALLOWED_ORIGINS` matches `scheme://host` strictly (e.g., `https://tryknit.vercel.app`) with no trailing path.
- **RFC 6455 Compliance:** Handshake vector `dGhlIHNhbXBsZSBub25jZQ==` → `s3pPLMBiTxaQ9kYGzzhZRbK+xOo=` is verified by automated tests in `core/internal/signal/server_test.go`.
