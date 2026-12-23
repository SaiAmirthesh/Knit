# Knit — Complete Technical Deep Dive (v0.1 + Web UI)

This document explains everything currently implemented in **Knit** at the protocol, byte, architecture, concurrency, security, and storage levels—including **why each choice was made, why alternatives were rejected, and what to improve next**.

---

## 1. Repository & Runtime Overview

Knit is intentionally split into a **pure Go standard-library engine** (`core/`, Go 1.22.2, **zero external dependencies**) and a thin **Next.js 15 + React 19 + Tailwind v4 UI** (`web/`, managed with **Bun 1.5.0**).

| Path | Responsibility | Key Files |
| --- | --- | --- |
| `core/internal/protocol` | Wire framing, message catalog, payload caps, JSON envelopes, binary `CHUNK_DATA` codec with CRC32, UUID helpers | [frame.go](file:///home/saiamirthesh/dev/go/Knit/core/internal/protocol/frame.go), [messages.go](file:///home/saiamirthesh/dev/go/Knit/core/internal/protocol/messages.go) |
| `core/internal/auth` | Invite URI encode/parse, 128-bit token & 32-byte nonce RNG, HMAC-SHA256 compute/verify, 5-attempt lockout limiter | [auth.go](file:///home/saiamirthesh/dev/go/Knit/core/internal/auth/auth.go) |
| `core/internal/transport` | Ephemeral ECDSA P-256 TLS 1.3 cert generation, Host TLS listener, Client pinned dialer, pluggable `Conn` interface, LAN IP detection | [tls.go](file:///home/saiamirthesh/dev/go/Knit/core/internal/transport/tls.go) |
| `core/internal/role` | Turn-taking role state machine (`SENDER`/`RECEIVER`, swap states) preventing split-brain | [role.go](file:///home/saiamirthesh/dev/go/Knit/core/internal/role/role.go) |
| `core/internal/storage` | Fixed `Downloads/Knit` path, filename sanitization, collision renaming, Unix disk-space probe, bitmap, `.knitpart`/`.knitmeta`, atomic commit/pause/rollback | [storage.go](file:///home/saiamirthesh/dev/go/Knit/core/internal/storage/storage.go), [disk_unix.go](file:///home/saiamirthesh/dev/go/Knit/core/internal/storage/disk_unix.go), [disk_other.go](file:///home/saiamirthesh/dev/go/Knit/core/internal/storage/disk_other.go) |
| `core/internal/transfer` | Streaming SHA-256, MIME/image sniffing, deterministic `transfer_id`, `ReadAt` chunk slicer | [transfer.go](file:///home/saiamirthesh/dev/go/Knit/core/internal/transfer/transfer.go) |
| `core/internal/session` | Connection coordinator: handshake, 2-device lock, lockout, priority writer loop, keepalive, text, role swap, chunked transfer, resume, rollback | [session.go](file:///home/saiamirthesh/dev/go/Knit/core/internal/session/session.go), [transfer.go](file:///home/saiamirthesh/dev/go/Knit/core/internal/session/transfer.go) |
| `core/internal/bridge` | Loopback-only (`127.0.0.1`) HTTP + SSE bridge connecting the Go core to Next.js without adding Go dependencies | [bridge.go](file:///home/saiamirthesh/dev/go/Knit/core/internal/bridge/bridge.go) |
| `core/cmd/Knit` | Thin CLI entrypoint: `host`, `join`, `web`, and interactive REPL | [main.go](file:///home/saiamirthesh/dev/go/Knit/core/cmd/Knit/main.go) |
| `web/src` | Next.js App Router UI consuming `/api/*` and SSE `/api/events` | [bridge.ts](file:///home/saiamirthesh/dev/go/Knit/web/src/lib/bridge.ts), [KnitApp.tsx](file:///home/saiamirthesh/dev/go/Knit/web/src/components/KnitApp.tsx) |

---

## 2. Full System Architecture

```mermaid
flowchart TB
    subgraph Browser["Browser (localhost:3000)"]
        UI["Next.js 15 + React 19 (KnitApp.tsx)"]
    end

    subgraph LocalHost["Local Machine (Loopback 127.0.0.1:8787)"]
        HTTP["Go HTTP + SSE Bridge (bridge.go)"]
    end

    subgraph CLIApp["Terminal Mode"]
        CLI["knit host / knit join REPL (main.go)"]
    end

    subgraph Core["Knit Core Engine (Pure Go Stdlib)"]
        SESS["session (PeerSession + Host)"]
        ROLE["role (State Machine)"]
        XFER["transfer (PrepareFile + ReadChunk)"]
        STOR["storage (.knitpart + .knitmeta + Bitmap)"]
        AUTH["auth (Invite + HMAC + AttemptLimiter)"]
        PROTO["protocol (8B Frame + 32B Chunk Codec)"]
        TRANS["transport (Pinned TLS 1.3 / TCP)"]
    end

    UI -- "REST POST /api/* & SSE GET /api/events" --> HTTP
    HTTP --> SESS
    CLI --> SESS
    SESS --> ROLE
    SESS --> XFER
    SESS --> STOR
    SESS --> AUTH
    SESS --> PROTO
    PROTO --> TRANS
    TRANS <== "Encrypted TLS 1.3 over TCP (Single Socket)" ==> PEER["Remote Knit Peer (Max 2 Devices)"]
```

### Why This Layering?
- **Same core powers CLI and Web (and future Mobile):** Neither `main.go` nor `bridge.go` touches sockets, framing, HMAC, or `.knitpart` files. They just call methods (`SendText`, `SendFile`, `AcceptTransfer`, `HandoffRole`, etc.) and subscribe to `Events() <-chan Event`.
- **Pluggable `transport.Conn` interface:** [tls.go](file:///home/saiamirthesh/dev/go/Knit/core/internal/transport/tls.go#L28-L37) abstracts the connection behind `Read`, `Write`, `Close`, deadlines, and addresses. When NAT traversal (UPnP/STUN, WebRTC DataChannel, QUIC, or hole-punching) is added later, `session`, `protocol`, `role`, `transfer`, and `storage` do not need to be rewritten.

---

## 3. Protocol Stack: What Is Used, Why, and Why Not Alternatives

```text
+----------------------------------------------------------------------+
|  Application UX: CLI REPL or Next.js UI (via 127.0.0.1 HTTP + SSE)   |
+----------------------------------------------------------------------+
|  Knit Session Protocol (JSON control/text + raw binary CHUNK_DATA)   |
+----------------------------------------------------------------------+
|  Knit Framing Layer (8-byte big-endian header, max size caps)        |
+----------------------------------------------------------------------+
|  Auth Layer (HMAC-SHA256 over 32-byte nonce + 5-attempt lockout)     |
+----------------------------------------------------------------------+
|  Security Layer (TLS 1.3, ephemeral ECDSA P-256 cert, SHA-256 pin)   |
+----------------------------------------------------------------------+
|  Transport Layer (TCP byte stream)                                   |
+----------------------------------------------------------------------+
|  Network Layer (Direct IPv4/IPv6; NAT traversal deferred to v0.2+)   |
+----------------------------------------------------------------------+
```

### Layer-by-Layer Tradeoff Table

| Layer | Chosen | Why Chosen | Alternatives Rejected & Why |
| --- | --- | --- | --- |
| **Transport** | **TCP** | Built-in reliability, in-order delivery, congestion control, flow control, zero extra deps, works cleanly with Go `crypto/tls`. | **Raw UDP:** forces you to re-invent retransmission, ordering, congestion control, and packet loss recovery. **QUIC:** great future option (0-RTT, no head-of-line blocking across streams), but requires external Go libraries (`quic-go`) and adds complexity for v0.1. **WebRTC:** great for NAT traversal later, but pulls in heavy ICE/STUN/SDP/SCTP machinery. |
| **Encryption & MITM Defense** | **TLS 1.3** + **ephemeral self-signed ECDSA P-256 cert** + **mandatory SHA-256 pin** | Native Go stdlib (`crypto/tls`), forward secrecy (ECDHE), fast 1-RTT handshake, AEAD encryption on every record, no CA/domain needed for raw IPs. Pinning in the invite code stops active MITM even on public Wi-Fi. | **Plain TCP:** exposes password, metadata, text, and files to eavesdropping and tampering. **CA-signed certs (Let's Encrypt):** impossible for arbitrary private/home IPs without DNS/public servers. **TLS 1.2:** older cipher suites, slower 2-RTT handshake, more config footguns. **Custom AES/XOR:** famously easy to break (nonce reuse, missing auth, replay bugs). |
| **Peer Auth** | **128-bit random token** + **HMAC-SHA256(token, 32-byte server nonce)** + **constant-time compare** + **5-attempt lockout** | Proves knowledge of the token without ever sending the raw token on the wire; fresh 32-byte nonce per connection defeats replay attacks; `subtle.ConstantTimeCompare` prevents timing side channels; 5-fail lockout stops brute-force probing. | **Raw password comparison:** exposes secret on the wire (even inside TLS, bad hygiene against proxies/logs/bugs). **PAKE (SPAKE2):** great upgrade if you want *short human-memorizable codes* like `7-tiger-lamp` instead of 26-char base32 tokens—deferred because it requires external crypto deps or non-trivial custom curve math. **User accounts / OAuth:** violates the serverless, zero-account goal. |
| **Invite Encoding** | **`knit://<host>:<port>#<token_b32>.<cert_fp_b32>`** (unpadded base32, case-insensitive) | Single copy-pasteable URI containing everything needed (address, secret, MITM pin). Unpadded base32 avoids `=` padding and case errors when typed manually. Supports IPv4 and `[IPv6]`. | **Hex:** longer than base32 for the same entropy (32 chars vs 26 for 128-bit token; 64 vs 52 for SHA-256). **Base64:** case-sensitive and contains `+`/`/` characters that collide with URLs. |
| **Framing** | **Fixed 8-byte header** + **JSON control** + **raw binary `CHUNK_DATA`** | Minimal overhead (8 bytes/frame), trivial `io.ReadFull` parsing, strict payload caps prevent OOM DoS. JSON makes control/debug frames readable and easy to evolve; raw binary avoids 33–37% bloat on large files. | **HTTP/1.1 or REST peer-to-peer:** awkward for bidirectional control (`ROLE_REQUEST`, `PING`, `ABORT`), role swaps, and server-initiated pushes without a second connection or polling. **gRPC/Protobuf:** adds codegen, external deps, and schema toolchain overhead for a 22-message protocol. **Base64/uuencode chunks:** wastes ~33–37% bandwidth & CPU with zero security gain. |
| **Role Swap** | **Logical baton over the existing TLS/TCP socket** | Zero reconnect latency, zero extra port forwarding, works even when the Client is behind a stricter NAT/firewall/CGNAT than the Host. | **Tearing down TCP & making Client listen:** breaks whenever the initial receiver is behind home NAT, corporate firewall, or mobile 5G CGNAT. |
| **Chunking & Integrity** | **1 MiB fixed chunks** + **per-chunk IEEE CRC32** + **full-file SHA-256 on commit** + **TLS 1.3 AEAD** | 1 MiB keeps memory bounded and resume waste tiny while keeping header overhead at `40 bytes / 1 MiB ≈ 0.004%`. CRC32 is hardware-accelerated/fast for accidental corruption; full-file SHA-256 cryptographically guarantees exact file identity before commit. | **Hamming Code:** forward error correction is for noisy one-way links (radio/DRAM), redundant over TCP+TLS retransmission. **P-384 per chunk:** asymmetric elliptic-curve math, ~1000x slower and meant for key exchange/signatures, not hashing. **Whole-file-only transfer:** loses 100% progress on a disconnect at 99%. |
| **Resume ID** | **Deterministic `transfer_id`** = `SHA256("knit-xfer:" + file_sha256 + ":" + total_size + ":" + base_name)[:16]` | Same file re-sent after crash/restart automatically matches existing `.knitmeta` with **zero sender-side database**. Modified file yields a different hash and different ID, preventing chunk mixing. | **Random UUID per attempt:** forces sender to maintain its own local SQLite/JSON resume DB just to remember which UUID went with which file. |
| **Local Web Bridge** | **Loopback-only HTTP + SSE (`127.0.0.1:8787`)** | Pure Go stdlib (`net/http`), automatic browser reconnection via `EventSource`, zero external Go deps, simple REST mutations + full-snapshot SSE eliminates client/server state drift. | **WebSockets:** requires external Go package (`gorilla/websocket` or `nhooyr/websocket`) for something that is strictly command-POST + event-stream. **Running Knit P2P directly inside the browser:** browsers cannot open raw TCP listeners or raw TLS 1.3 sockets with custom cert pinning (only WebRTC/WebSocket/HTTP). |

---

## 4. Exact Wire Protocol Specification

### 4.1 Outer Frame Header (8 bytes, Big-Endian)

Every single message on the TLS 1.3 stream uses this header ([frame.go](file:///home/saiamirthesh/dev/go/Knit/core/internal/protocol/frame.go#L101-L152)):

```text
 0                   1                   2                   3
 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1
+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
|  Version (1B) |   Type (1B)   |         Flags (2B)            |
+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
|                     Payload Length (4B)                       |
+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
|                Payload (0 .. max_for_type bytes)              |
+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
```

- `Version`: must be `1` (otherwise `ErrVersionMismatch`).
- `Flags`: reserved (`0x0000`) for future extensions (compression, ack flags, etc.).
- **Enforced Payload Caps** (checked *before* `make([]byte, payloadLen)` so a hostile peer cannot trigger OOM):
  - `CHUNK_DATA` (`0x43`): max **16 MiB** (`16,777,216` bytes)
  - `TEXT_MSG` (`0x30`): max **1 MiB + 64 KiB** (`1,114,112` bytes, allowing 1 MiB UTF-8 body + JSON envelope)
  - All other control frames: max **64 KiB** (`65,536` bytes)

### 4.2 Binary `CHUNK_DATA` Payload (32-byte header + raw bytes)

```text
 0                                                               15
+------------------------------------------------------------------+
|                      Transfer ID (16 bytes UUID)                 |
+------------------------------------------------------------------+
|                      Chunk Index (8 bytes uint64 BE)             |
+------------------------------------------------------------------+
|  Chunk Len (4 bytes uint32 BE)  |  CRC32 IEEE (4 bytes uint32 BE)|
+------------------------------------------------------------------+
|                  Raw File Bytes (Chunk Len bytes)                |
+------------------------------------------------------------------+
```

- **Overhead per 1 MiB chunk:** `8B` outer frame + `32B` chunk header = **40 bytes** (`0.0038%` overhead).
- Decode immediately validates `len(payload) >= 32`, `len(payload)-32 == chunkLen`, and `crc32.ChecksumIEEE(data) == headerCRC`.

### 4.3 Complete Message ID Catalog

| ID | Name | Direction | Channel | Payload Format |
| --- | --- | --- | --- | --- |
| `0x01` | `HELLO` | C → H | Direct | JSON: `{proto_version, client_name}` |
| `0x02` | `HELLO_ACK` | H → C | Direct | JSON: `{proto_version, server_nonce (32B), host_name}` |
| `0x03` | `AUTH` | C → H | Direct | JSON: `{mac (32B HMAC-SHA256), peer_name}` |
| `0x04` | `AUTH_OK` | H → C | Direct | JSON: `{conn_id, host_role, client_role, host_name}` |
| `0x05` | `AUTH_ERR` | H → C | Direct | JSON: `{code, message, attempts_remaining}` |
| `0x10` | `PING` | Both | `ctrlCh` | JSON: `{ts_ms}` |
| `0x11` | `PONG` | Both | `ctrlCh` | JSON: `{ts_ms}` |
| `0x20` | `ROLE_REQUEST` | R → S | `ctrlCh` | JSON: `{reason}` |
| `0x21` | `ROLE_ACCEPT` | S → R | `ctrlCh` | JSON: `{new_sender}` |
| `0x22` | `ROLE_DENY` | S → R | `ctrlCh` | JSON: `{reason}` |
| `0x23` | `ROLE_HANDOFF` | S → R | `ctrlCh` | JSON: `{new_sender}` |
| `0x24` | `ROLE_ACK` | Both | `ctrlCh` | JSON: `{new_sender}` |
| `0x30` | `TEXT_MSG` | S → R | `ctrlCh` | JSON: `{msg_id, body}` |
| `0x31` | `TEXT_ACK` | R → S | `ctrlCh` | JSON: `{msg_id}` |
| `0x40` | `TRANSFER_INIT` | S → R | `ctrlCh` | JSON: `{transfer_id, kind, file_name, mime_type, total_size, chunk_size, total_chunks, file_sha256}` |
| `0x41` | `TRANSFER_ACCEPT` | R → S | `ctrlCh` | JSON: `{transfer_id, resume, received_bitmap_b64}` |
| `0x42` | `TRANSFER_REJECT` | R → S | `ctrlCh` | JSON: `{transfer_id, reason}` |
| `0x43` | `CHUNK_DATA` | S → R | **`dataCh`** | Binary: `32B header + raw bytes` |
| `0x44` | `CHUNK_ACK` | R → S | `ctrlCh` | JSON: `{transfer_id, chunk_index, contiguous}` |
| `0x45` | `TRANSFER_COMMIT` | S → R | **`dataCh`** | JSON: `{transfer_id}` *(FIFO behind last chunk!)* |
| `0x46` | `TRANSFER_DONE` | R → S | `ctrlCh` | JSON: `{transfer_id, final_path, file_sha256}` |
| `0x47` | `TRANSFER_ABORT` | Both | `ctrlCh` | JSON: `{transfer_id, rollback, reason}` |
| `0x48` | `TRANSFER_ABORTED` | Both | `ctrlCh` | JSON: `{transfer_id, rollback}` |
| `0xFF` | `ERROR` | Both | `ctrlCh` | JSON: `{code, message}` |

---

## 5. Concurrency Model & Priority Frame Interleaving

Each authenticated `PeerSession` runs **3 core goroutines** (plus 1 temporary `streamChunks` goroutine while sending a file):

```mermaid
flowchart LR
    CTRL["ctrlCh (cap 64): PING/PONG, TEXT, ROLE_*, ABORT, INIT, ACK"] --> W["writeLoop"]
    DATA["dataCh (cap 8): CHUNK_DATA + trailing TRANSFER_COMMIT"] --> W
    W --> SOCK["TLS 1.3 Conn"]
    SOCK --> R["readLoop (updates lastSeen)"]
    R --> EV["events chan (cap 64, non-blocking emit)"]
    KA["keepaliveLoop (15s tick / 45s timeout)"] --> CTRL
```

### Two Crucial Ordering Invariants
1. **Control never starves behind bulk uploads:** On every iteration, `writeLoop` ([session.go](file:///home/saiamirthesh/dev/go/Knit/core/internal/session/session.go#L228-L249)) runs a non-blocking `select` on `ctrlCh` *first*. Only if `ctrlCh` is empty does it pull from `dataCh`. So `/text`, `PING`, `PONG`, and `/abort` cut in line between 1 MiB chunks even during a multi-GB upload.
2. **`TRANSFER_COMMIT` never overtakes the last chunk:** Both `CHUNK_DATA` and `TRANSFER_COMMIT` enter `dataCh` ([transfer.go](file:///home/saiamirthesh/dev/go/Knit/core/internal/session/transfer.go#L350-L392)). Because `dataCh` is strictly FIFO, the Receiver is guaranteed to process every single chunk before receiving `TRANSFER_COMMIT`.

---

## 6. Complete Packet & Message Flows

### 6.1 Pairing, Cert Pinning, HMAC Auth, 2-Device Lock & Lockout

```mermaid
sequenceDiagram
    participant C as Client (Dialer)
    participant H as Host (Listener)
    participant A as 3rd Device

    Note over H: Generate ECDSA P-256 cert + 128b token<br/>Print knit://host:port#token.fp (TTL 10m)
    C->>H: TCP Connect + TLS 1.3 Handshake (10s timeout)
    Note over C: VerifyPeerCertificate:<br/>ConstantTimeCompare(SHA256(cert), fp)
    C->>H: HELLO (version=1, client_name)
    H-->>C: HELLO_ACK (version=1, 32B server_nonce, host_name)
    C->>H: AUTH (HMAC-SHA256(token, server_nonce), peer_name)
    alt Valid HMAC & slot free & not locked
        H-->>C: AUTH_OK (conn_id, host=SENDER, client=RECEIVER)
        Note over C,H: 1-to-1 lock active; keepalive 15s/45s
    else Invalid HMAC
        H-->>C: AUTH_ERR (attempts_remaining) & Close
        Note over H: On 5th consecutive failure:<br/>zero token, emit EventLocked, close listener
    end

    A->>H: TCP + TLS 1.3 Connect
    H-->>A: ERROR(BUSY) & Close immediately
```

### 6.2 Logical Role Swap (Handoff, Request/Deny/Accept, Race Handling)

```mermaid
sequenceDiagram
    participant H as Host (Initial SENDER)
    participant C as Client (Initial RECEIVER)

    Note over H,C: Same TLS 1.3 socket (ConnID unchanged)
    H->>C: ROLE_HANDOFF
    Note over H: State = HANDOFF_SENT (CanSend() == false)
    Note over C: Current = SENDER, State = IDLE
    C-->>H: ROLE_ACK
    Note over H: Current = RECEIVER, State = IDLE

    C->>H: TEXT_MSG ("now I am sender")
    H-->>C: TEXT_ACK

    H->>C: ROLE_REQUEST ("need to send logs")
    Note over H: State = REQUEST_SENT
    C-->>H: ROLE_DENY ("not yet")
    Note over H,C: Roles stay C=SENDER, H=RECEIVER

    H->>C: ROLE_REQUEST ("ready now")
    Note over C: User approves (/accept-role)
    C-->>H: ROLE_ACCEPT
    Note over C: Immediately drops to RECEIVER (prevents overlap)
    Note over H: Switches to SENDER, State = IDLE
    H-->>C: ROLE_ACK
```

- **Simultaneous race safety:** If `Host` sends `ROLE_HANDOFF` at the exact instant `Client` sends `ROLE_REQUEST`: `Host` ignores `ROLE_REQUEST` (because `state != IDLE`) and `Client` accepts the authoritative `ROLE_HANDOFF` cleanly (`ReceiveHandoff` transitions `Client` to `SENDER` and sends `ROLE_ACK`). Neither side ever gets stuck or split-brained.
- **Active transfer guard (`FR-15`):** While `transferActive == true`, both local calls return `ErrTransferBusy` and incoming swaps return `ERROR(TRANSFER_BUSY)`, rolling back the requester's pending state back to `IDLE`.

### 6.3 Chunked Transfer, Resume After Drop & Rollback

```mermaid
sequenceDiagram
    participant S as Current SENDER
    participant R as Current RECEIVER

    Note over S: PrepareFile: stream SHA-256, sniff MIME,<br/>compute total_chunks, derive deterministic transfer_id
    S->>R: TRANSFER_INIT (transfer_id, name, kind, size, chunk_size, total_chunks, sha256)
    Note over R: Sanitize name, verify total_chunks,<br/>check .knitmeta, check free disk space (Statfs)
    alt Resuming matching .knitmeta
        R-->>S: TRANSFER_ACCEPT (resume=true, received_bitmap_b64)
    else Fresh transfer
        R-->>S: TRANSFER_ACCEPT (resume=false, empty bitmap)
    else Declined / no space / unsafe name
        R-->>S: TRANSFER_REJECT (reason)
    end

    loop Every chunk index NOT set in bitmap
        S->>R: [dataCh] CHUNK_DATA (16B UUID, 8B idx, 4B len, 4B CRC32, bytes)
        Note over R: Verify CRC32 -> WriteAt(idx*chunkSize)<br/>-> bitmap.Set(idx) -> atomic FlushMeta (.tmp + rename)
        R-->>S: [ctrlCh] CHUNK_ACK (idx, contiguous)
    end

    S->>R: [dataCh] TRANSFER_COMMIT (transfer_id)
    Note over R: Sync -> Full-file SHA-256 check<br/>-> ResolveCollisionPath -> os.Rename -> delete .knitmeta
    R-->>S: [ctrlCh] TRANSFER_DONE (final_path, sha256)

    Note over S,R: On Pause (or disconnect): FlushMeta + close (keep .knitpart/.knitmeta)<br/>On Abort (rollback=true): close + delete .knitpart and .knitmeta
```

### 6.4 Local Web UI ↔ Go Bridge Flow

```mermaid
sequenceDiagram
    participant B as Next.js UI (localhost:3000)
    participant G as Go Bridge (127.0.0.1:8787)
    participant P as Remote Knit Peer

    B->>G: GET /api/events (SSE EventSource)
    G-->>B: event: snapshot (initial non-nil JSON state)

    B->>G: POST /api/file (multipart/form-data)
    Note over G: Stream to temp dir/<safeName>
    G->>P: TRANSFER_INIT over TLS 1.3
    P-->>G: TRANSFER_ACCEPT -> CHUNK_DATA -> TRANSFER_DONE
    G-->>B: SSE event: snapshot (live chunks, MB/s, completed list)
    Note over G: Auto-remove temp upload dir on done/reject/abort/disconnect

    opt Received image preview
        B->>G: GET /api/preview?name=photo.png
        Note over G: Verify inside Downloads/Knit + image ext + nosniff
        G-->>B: Raw image bytes
    end
```

---

## 7. On-Disk Storage Layout

Downloads are **fixed** at `<Home>/Downloads/Knit` (not user-customizable in CLI or Web UI):

```text
~/Downloads/Knit/                         (Windows: %USERPROFILE%\Downloads\Knit\)
├── photo.png                             # Committed file (SHA-256 verified)
├── photo (1).png                         # Auto-renamed on collision (never silent overwrite)
└── .knit/                                # Hidden staging dir (SAME volume = instant atomic rename)
    ├── <transfer_id>.knitpart            # Sparse/random-access staging file (WriteAt)
    └── <transfer_id>.knitmeta            # Atomically replaced JSON resume state (.tmp + rename)
```

Example `.knitmeta`:
```json
{
  "transfer_id": "7f3c9b2e-...",
  "kind": "image",
  "file_name": "photo.png",
  "mime_type": "image/png",
  "total_size": 5242880,
  "chunk_size": 1048576,
  "total_chunks": 5,
  "file_sha256": "a1b2c3...",
  "received_bitmap_b64": "Bw==",
  "updated_at": "2026-12-23T08:40:00Z"
}
```
- **Why flush `.knitmeta` *before* sending `CHUNK_ACK`?** Guarantees durability: any chunk the Sender knows was ACKed is already safely recorded on the Receiver's disk even if power dies a millisecond later.
- **Why keep `.knit/` inside `Downloads/Knit`?** Guarantees source and destination of `os.Rename` are on the same filesystem/mount point—committing a 10 GB file takes <1 ms with zero extra disk copy.

---

## 8. Security Model & Honest Boundaries

### What Knit Defends Against
- **Passive eavesdropping & active tampering:** TLS 1.3 AEAD encrypts/authenticates every byte (headers, raw binary chunks, text).
- **Man-in-the-middle (MITM):** Mandatory SHA-256 cert fingerprint pinning in the invite code rejects any spoofed certificate at handshake time.
- **Credential sniffing / replay / brute-force:** Raw 128-bit token never hits the wire; HMAC uses a fresh 32-byte server nonce per connection; constant-time comparison blocks timing leaks; 5 consecutive failures permanently lock the session and zero the token in memory.
- **Unauthorized 3rd peer:** Strict 1-to-1 lock immediately sends `ERROR(BUSY)` and closes any extra connection.
- **Path traversal & silent overwrites:** `SanitizeFilename` strips paths and rejects `..`/null bytes; collisions rename to `file (1).ext`.
- **OOM DoS:** Frame payload lengths are strictly capped before allocation.
- **Localhost exposure (Web bridge):** `ensureLoopback` refuses to bind non-loopback addresses; CORS allows only `localhost`/loopback origins; `/api/preview` verifies `filepath.Dir == destDir`, image extension, and sets `X-Content-Type-Options: nosniff`.

### Honest Boundaries (Not Yet Solved / Out of Scope in v0.1)
- **NAT / CGNAT across the public internet:** Direct `IP:Port` works on LAN, public IPs, port-forwarded routers, IPv6, and VPN meshes (Tailscale/WireGuard/ZeroTier), but fails between two devices behind home NAT or mobile carrier CGNAT.
- **Malicious file contents:** Encryption protects bytes *in transit*, not whether an accepted file is safe to execute/open.
- **Local bridge auth token:** On a *multi-user* machine, another local process could reach `127.0.0.1:8787` (single-user laptops are unaffected, though adding a random session header/cookie is an easy hardening win).
- **No automatic retransmission on single corrupted chunk:** Currently a CRC mismatch emits `ERROR(checksum_mismatch)` without automatic single-chunk resend (rare over TCP+TLS, which already recovers bit flips at the transport layer).

---

## 9. What Can Be Improved Further (Prioritized Roadmap)

### High Impact — Connectivity & Real-World Internet (Phase 4 & 6)
1. **UPnP / NAT-PMP + IPv6 detection (`--upnp`)**: Automatically open a temporary router port and prefer global IPv6 when available so home Wi-Fi peers connect with zero manual port forwarding.
2. **Public STUN reflexive address discovery**: Show the Host's reachable public `IP:Port` in the invite code without running a file server.
3. **WebRTC DataChannel (ICE/STUN) or hole-punching transport plugin**: Plugs right into `transport.Conn` for mobile-to-mobile CGNAT networks (optional stateless PAKE rendezvous + encrypted relay fallback as a last resort).
4. **QR code pairing**: Terminal ASCII QR + Web UI QR modal so `mobile/` can scan instead of pasting `knit://...`.

### Medium Impact — Speed, Reliability & Integrity
5. **Sliding-window / pipelined transfer & adaptive chunk size**: Currently `streamChunks` streams sequentially into `dataCh` (cap 8) and the Receiver flushes `.knitmeta` on *every* 1 MiB chunk. Batching metadata flushes (e.g., every 4–8 chunks or 250ms) and scaling chunk size (256 KiB on slow links → 4–8 MiB on fast LAN/fiber) significantly boosts throughput on large files.
6. **BLAKE3 per chunk (Merkle tree)**: Replaces CRC32 with cryptographically strong, multi-GB/s per-chunk hashing and enables parallel chunk verification/streaming.
7. **Automatic retry on chunk CRC error & auto-reconnect loop**: Re-dial and resume automatically after transient Wi-Fi drops instead of requiring the user to re-run `/send`.
8. **Stale `.knit/` cleanup command (`knit clean --older-than 24h`)**: Reclaims disk space from abandoned paused transfers.
9. **Double-upload optimization in Web bridge**: Currently `POST /api/file` copies browser → temp dir → Go reads temp dir → peer. Acceptable on loopback SSDs, and can be improved with direct streaming or a native desktop shell (Tauri/Wails) that passes the real file path directly to `SendFile`.

### Polish & UX
10. **Folder transfer**: Stream a directory as an on-the-fly tar/zip archive through the same chunk pipeline (no double disk usage).
11. **Per-launch local bridge CSRF/session token**: Extra hardening for shared multi-user machines.
12. **Transfer ETA, pause/resume list UI**: Show remaining paused `.knit/` files right inside `web/` so users can resume or delete old partials with one click.
13. **Mobile client (`mobile/`)**: Wrap `core/` via `gomobile` (or React Native/Flutter talking to the Go engine) with OS share-sheet and QR scanner support.
