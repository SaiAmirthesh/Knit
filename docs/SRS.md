# Knit — Software Requirements Specification (SRS)

**Version:** 1.0 (Browser-Only Production Baseline)  
**Scope:** `webui/` (Next.js 16 static frontend on Vercel) + `core/` (pure Go stdlib signaling & E2E relay server on Render)

---

## 1. Purpose & Conventions

This document defines the testable functional, non-functional, security, and protocol requirements for the current browser-only version of **Knit**.

- **MUST / SHALL:** Mandatory behavior.
- **SHOULD:** Strongly recommended behavior.
- **MAY:** Optional enhancement.

### Terminology
- **Host:** The browser that creates a room (`Start Session`) and starts as `SENDER`.
- **Guest:** The browser that joins a room (`Join Session`) and starts as `RECEIVER`.
- **Signaling Server:** The stateless Go WebSocket server (`core/cmd/server`) that manages ephemeral room codes, forwards WebRTC SDP/ICE messages, and optionally relays opaque E2E-encrypted binary chunks.
- **Sender / Receiver (Logical Role):** Application-level turn-taking role controlling who may initiate text or file transfers.

---

## 2. Functional Requirements

### 2.1 Room Pairing & Signaling
- **FR-01 (Create Room):** Sending `{"type":"create","name":"..."}` over `/ws` MUST generate a unique **7-character printable non-whitespace ASCII** room code (`0x21`–`0x7E`, case-sensitive) and return `{"type":"created","code":"...","ttl_sec":900,"relay":true}`.
- **FR-02 (Join Room):** Sending `{"type":"join","code":"...","name":"..."}` over `/ws` MUST pair the Guest with the Host and notify both peers with `peer_joined` (`initiator: true` for Host, `initiator: false` for Guest).
- **FR-03 (QR Code Auto-Join):** The Host UI MUST display a QR code encoding `<origin>/connect#<code>` fetched from `GET /qr?text=...`. Opening that URL MUST extract the `#fragment` code safely (handling literal `%` and special ASCII chars) and auto-join.
- **FR-04 (Strict 2-Device Limit):** Once a room has both a Host and a Guest, any 3rd join attempt MUST receive `{"type":"error","code":"ROOM_FULL"}`.
- **FR-05 (Room Expiration):** Unpaired rooms MUST expire automatically after `ROOM_TTL` (default `15m`) and notify the Host with `{"type":"error","code":"EXPIRED"}`.
- **FR-06 (Disconnect Cleanup):** When the Host disconnects, the room MUST be deleted and the Guest notified with `peer_left`. When the Guest disconnects, the Guest slot is cleared and the Host notified with `peer_left`.
- **FR-07 (Online/Offline Probe):** The `/connect` UI MUST detect server reachability using a lightweight WebSocket probe to `/ws` (compatible with Brave Shields and adblockers), retrying every `6s` when offline and `60s` when online. Action buttons (**Create Code** / **Join Session**) MUST remain clickable regardless of probe state.

### 2.2 Transport Negotiation (P2P + Encrypted Relay Fallback)
- **FR-10 (ICE Discovery):** Clients SHOULD fetch STUN/TURN configuration from `GET /ice`, falling back to built-in public STUN servers if blocked.
- **FR-11 (Direct WebRTC First):** On `peer_joined`, peers MUST exchange SDP offer/answer and ICE candidates via `signal` messages to establish an ordered `RTCDataChannel` named `knit-data`.
- **FR-12 (Automatic Encrypted Relay Fallback):** If `knit-data` does not open within `7s` (or transitions to `failed`) and server relay is enabled, the session MUST switch seamlessly to the WebSocket relay using browser-derived **ECDH P-256 + HKDF-SHA256 + AES-256-GCM** encryption.
- **FR-13 (Transport Badge):** The UI MUST display `Direct` for WebRTC P2P, `Encrypted` for E2E relay fallback, or `Connecting...` during negotiation.

### 2.3 Role Management (Turn-Taking)
- **FR-20 (Initial Roles):** Host starts as `SENDER`; Guest starts as `RECEIVER`.
- **FR-21 (Voluntary Handoff):** `SENDER` MUST be able to hand off sending via `role_handoff` → `role_ack` without tearing down the connection.
- **FR-22 (Role Request):** `RECEIVER` MUST be able to request sending via `role_request` (with optional reason); `SENDER` can approve (`Allow`) or deny (`Not Now`, `role_deny`).
- **FR-23 (Swap Guard):** Role-swap buttons MUST be disabled while a transfer is active or pending.

### 2.4 Text & File Transfers
- **FR-30 (Quick Text — Full-Duplex):** Either peer MUST be able to send UTF-8 text messages (`t: "text"`) anytime (regardless of `SENDER`/`RECEIVER` role) and receive delivery acknowledgements (`t: "text_ack"`).
- **FR-31 (Chunked Files & Photos):** `SENDER` MUST send an upfront `file_offer` (`id`, `file_name`, `kind`, `mime_type`, `total_size`, `total_chunks`) before streaming **64 KiB** binary chunks (`[4B uint32be index][chunk bytes]`).
- **FR-32 (Receiver Consent & Auto-Accept):** `RECEIVER` MUST be able to accept (`file_accept`) or decline (`file_reject`) incoming offers, or enable **Auto-accept incoming files**.
- **FR-33 (Backpressure & Progress):** Outgoing WebRTC transfers MUST apply DataChannel backpressure (`bufferedAmountLowThreshold = 256 KiB`). Both sides MUST display live chunk count, percentage, and speed (MB/s).
- **FR-34 (Preview & Download):** Upon `file_done`, the receiver MUST assemble the `Blob`, generate a local `blob:` URL for inline image preview (when `kind === "image"`), and expose a **Save / Download** link. Zero-byte files MUST be handled cleanly (`total_chunks = 1`).
- **FR-35 (Pause & Cancel):** Either peer MAY send `file_abort` (`rollback: false|true`) to stop streaming and clear active transfer state.

### 2.5 UI Requirements
- **FR-40 (Landing Page):** `/` MUST preserve the full Knit design (`Hero` with looping video, `StatsStrip`, `Features`, `HowToUse` interactive steps, `AboutSection`, `FaqSection` accordion, `CtaFooter`) with plain, jargon-free copy and zero terminal commands.
- **FR-41 (Start/Join Slider):** `/connect` MUST present an animated **Start Session | Join Session** slider defaulting to **Start Session** and conditionally rendering only the selected form.

---

## 3. Non-Functional Requirements

- **NFR-01 (Zero External Go Dependencies):** `core/go.mod` MUST rely exclusively on the Go standard library (`1.22+`).
- **NFR-02 (Zero Extra Frontend Dependencies):** `webui/` relies only on Next.js, React, Tailwind, and native browser APIs (`WebSocket`, `RTCPeerConnection`, `RTCDataChannel`, `SubtleCrypto`).
- **NFR-03 (Static Frontend Export):** `webui/` builds cleanly with `output: "export"` for static hosting on Vercel.
- **NFR-04 (Stateless Backend):** The Go server keeps all room state strictly in memory with no database or disk writes.
- **NFR-05 (Cross-Browser):** Works on modern Chrome, Brave, Edge, Firefox, iOS Safari, and Android Chrome.
- **NFR-06 (Keepalive):** The signaling server sends WebSocket `Ping` frames every `25s` to prevent idle proxy disconnects.

---

## 4. Security Requirements

- **SEC-01 (Transport Security):** Production uses `https://` and `wss://` (TLS terminated by Vercel and Render).
- **SEC-02 (End-to-End Encryption):**
  - Direct mode uses WebRTC DTLS/SCTP encryption.
  - Relay mode encrypts every JSON control message and binary chunk in the browser using **AES-256-GCM** with a fresh random 12-byte IV per message/chunk and an ECDH P-256 shared secret derived via HKDF-SHA256 salted with the room code.
- **SEC-03 (Constant-Time Code Lookup):** Room lookup MUST compare codes with `crypto/subtle.ConstantTimeCompare`.
- **SEC-04 (Brute-Force Lockout):** After **5 consecutive failed join attempts** from an IP, that IP MUST receive `LOCKED` for `10m`.
- **SEC-05 (Frame Size Caps):** The WebSocket server MUST cap text signaling frames at `256 KiB` and binary relay frames at `2 MiB`.
- **SEC-06 (Origin Allowlisting):** When `ALLOWED_ORIGINS` is configured, both CORS responses and WebSocket upgrades MUST allow only matching exact origins (`scheme://host`).
- **SEC-07 (Fragment-Only QR Codes):** Shareable links MUST place the room code in the URL `#fragment` so it is not sent to static page servers in HTTP request paths.

---

## 5. HTTP & WebSocket API Catalog

### HTTP Endpoints
| Endpoint | Method | Response |
| --- | --- | --- |
| `/health` | `GET` | `{"status":"ok","rooms":N,"relay":bool}` |
| `/ice` | `GET` | `{"ice_servers":[...],"relay":bool}` |
| `/qr?text=...` | `GET` | `image/svg+xml` QR code (1–134 bytes) |
| `/ws` | `GET` | RFC 6455 WebSocket upgrade (`Sec-WebSocket-Accept` verified) |

### WebSocket Messages (JSON text frames)
| Type | Direction | Fields |
| --- | --- | --- |
| `create` | Client → Server | `name` |
| `created` | Server → Client | `code`, `ttl_sec`, `relay` |
| `join` | Client → Server | `code`, `name` |
| `peer_joined` | Server → Both | `peer_name`, `initiator`, `relay` |
| `signal` | Both (relayed) | `payload` (`e2e_pub`, `sdp`, `ice`) |
| `relay_meta` | Both (relayed) | `payload` (`{ "box": "<base64 AES-GCM JSON>" }`) |
| `leave` | Client → Server | — |
| `left` | Server → Client | — |
| `peer_left` | Server → Peer | `reason` |
| `error` | Server → Client | `code` (`INVALID_CODE`, `ROOM_FULL`, `LOCKED`, `EXPIRED`, `BAD_MSG`, `UNKNOWN_TYPE`, `CREATE_FAILED`), `message` |

### Peer-to-Peer / Relayed Control Packets (`CtrlPacket`)
`text`, `text_ack`, `role_handoff`, `role_ack`, `role_request`, `role_deny`, `file_offer`, `file_accept`, `file_reject`, `file_done`, `file_abort`.
