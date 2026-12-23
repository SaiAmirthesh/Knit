# Knit — Architecture Document (ARCH)

**Version:** 0.2 (MVP Architecture — Logical Role Swap & Pinned TLS/HMAC Framing Locked In)  
**Repository Layout:** `core/` (Go engine + CLI), `web/` (future), `mobile/` (future), `docs/`

---

## 1. Architectural Principles

1. **Simple & Monolithic Core First:** Everything needed for networking, security, chunking, resume, rollback, and role swap lives inside `core/internal/...` as a clean Go library with a thin CLI in `core/cmd/Knit`.
2. **Zero Central File Server:** Devices talk strictly peer-to-peer (max 2 devices).
3. **Separate Transport Role from Logical Role:** Keeps role swaps instant and reliable even behind NAT/firewalls.
4. **Pluggable Transport Interface:** MVP uses direct TLS/TCP (`IP:Port` + pinned cert + token). Future versions can plug in UPnP/IPv6, WebRTC DataChannels, or hole-punching without changing the session/protocol/transfer engine.
5. **Crash-Safe Staging:** Writes never touch the final path until every chunk and the full-file SHA-256 digest pass verification.

---

## 2. High-Level Architecture

```mermaid
flowchart TB
    subgraph UI["Interfaces (Thin Frontends)"]
        CLI["CLI (core/cmd/Knit) - v0.1"]
        WEB["Web UI (web/) - Future"]
        MOB["Mobile App (mobile/) - Future"]
    end

    subgraph CORE["Knit Core Engine (core/internal/)"]
        API["session: Coordinator & Event API"]
        ROLE["role: Turn-Taking State Machine"]
        XFER["transfer: Chunker, Integrity, Resume & Rollback"]
        PROTO["protocol: Binary Frame Codec"]
        AUTH["auth: Invite Code, Token & Rate Limit"]
        TRANS["transport: TLS/TCP Listener & Dialer (Pluggable)"]
        STORE["storage: .knitpart & .knitmeta Atomic Disk I/O"]
    end

    CLI --> API
    WEB -.-> API
    MOB -.-> API
    API --> ROLE
    API --> XFER
    API --> AUTH
    XFER --> STORE
    XFER --> PROTO
    ROLE --> PROTO
    AUTH --> PROTO
    PROTO --> TRANS
```

### Key Package Boundaries (`core/internal/`)
- `core/internal/auth` — Generates ephemeral one-time tokens, encodes/parses invite codes (`knit://host:port#token.fp`), computes HMAC challenge-response, enforces brute-force lockout.
- `core/internal/transport` — Generates ephemeral self-signed TLS 1.3 cert + SHA-256 fingerprint, binds Host TCP listener (max 1 active authenticated peer), dials Client with strict cert pinning. Defines a small `Conn` interface for future transports (UPnP, WebRTC, etc.).
- `core/internal/protocol` — Encodes/decodes length-prefixed binary frames with strict max-size bounds and mutex-protected writer (allows control/text frames to interleave between chunks).
- `core/internal/role` — Holds logical state (`SENDER` / `RECEIVER`), handles `ROLE_HANDOFF`, `ROLE_REQUEST`, `ROLE_ACCEPT`, `ROLE_DENY`, and guards outgoing sends.
- `core/internal/storage` — Manages `<dest>/.knit/<transfer_id>.knitpart`, `<dest>/.knit/<transfer_id>.knitmeta`, chunk bitmap tracking, disk-space checks, filename sanitization, and atomic rename/rollback cleanup.
- `core/internal/transfer` — Streams outgoing chunks (default 1 MiB), computes per-chunk CRC32 & full-file SHA-256, tracks ACKs, retries failed chunks, orchestrates pause/abort/rollback/resume.
- `core/internal/session` — Ties everything together into a single event-driven API (`Events() <-chan Event`, `SendText()`, `SendFile()`, `RequestRole()`, `HandoffRole()`, `AcceptTransfer()`, `AbortTransfer()`). Future `web/` or `mobile/` bindings simply subscribe to `Events()`.

---

## 3. Connection & Security Architecture

### 3.1 Invite Code Format (MVP)
A single copy-pasteable string containing everything needed to connect securely without a server:

```text
knit://<host>:<port>#<token>.<cert_fp_b32>
```
- `<host>:<port>` — Reachable IPv4/IPv6 (e.g., `192.168.1.42:9443` or `[2001:db8::1]:9443`).
- `<token>` — Random 128-bit one-time secret (base32/base64url encoded). Never logged after display.
- `<cert_fp_b32>` — **Mandatory** SHA-256 fingerprint of the Host's ephemeral TLS 1.3 cert so the Client strictly pins the exact Host identity (blocks MITM even on untrusted networks). Connections without a matching fingerprint MUST be aborted during TLS handshake.

*(Manual mode also supported: `knit join --addr <ip:port> --token <token> --fp <fp>`)*

### 3.2 Authentication Handshake

```mermaid
sequenceDiagram
    participant C as Client (Dialer)
    participant H as Host (Listener)

    Note over H: Generate ephemeral TLS 1.3 cert + token + invite code
    C->>H: TCP + TLS 1.3 (Client verifies Host cert fingerprint)
    alt Already has 1 authenticated peer
        H-->>C: ERROR(BUSY) & Close
    else Slot available
        C->>H: HELLO (proto_version)
        H-->>C: HELLO_ACK (32-byte random server_nonce)
        C->>H: AUTH (HMAC-SHA256(token, server_nonce), peer_name)
        alt Valid HMAC (constant-time) & not locked out
            H-->>C: AUTH_OK (conn_id, host_role=SENDER, client_role=RECEIVER)
            Note over C,H: 1-to-1 lock active; ready for transfers
        else Invalid HMAC
            H-->>C: AUTH_ERR (attempts_remaining; locks after 5 fails) & Close
        end
    end
```

### 3.3 Why Logical Role Swap Beats Transport Re-Bind
```text
Transport Layer (fixed for session lifetime):
  Host = TCP Listener  <====== TLS 1.3 Socket ======>  Client = TCP Dialer

Application Layer (swappable anytime when idle):
  Initially:   Host [SENDER]   --- files/text --->   Client [RECEIVER]
  After Swap:  Host [RECEIVER] <--- files/text ---   Client [SENDER]
```
If the Client happens to be behind carrier NAT/CGNAT (e.g., phone on 5G), re-binding a listener on the Client would fail immediately. Swapping only the logical Sender baton keeps the single healthy TLS 1.3 socket alive with zero downtime and zero extra port-forwarding.

*Decision:* Logical role swap is the sole role-swap mechanism for Knit. The TCP listener/dialer roles never swap mid-session.

---

## 4. Wire Protocol Framing

Simple binary header (8 bytes, big-endian) + payload:

```text
+-------------------+-------------------+-------------------+------------------------+
|  Version (1 byte) |   Type (1 byte)   |  Flags (2 bytes)  |  Payload Len (4 bytes) |
+-------------------+-------------------+-------------------+------------------------+
|                    Payload (0 .. 16 MiB, bounded by frame type)                    |
+------------------------------------------------------------------------------------+
```

- **Control / Metadata / Text frames** (`HELLO`, `AUTH`, `ROLE_*`, `TEXT_MSG`, `TRANSFER_INIT`, `TRANSFER_ACCEPT`, `TRANSFER_ABORT`, `ERROR`): JSON payload, max `64 KiB`. Easy to debug, extend, and inspect during early iterations.
- **Data frames** (`CHUNK_DATA`): Compact binary payload with a fixed **32-byte chunk header** followed by raw chunk bytes (avoids base64 bloat; max total frame payload `16 MiB`):
  ```text
  [16B transfer_id (UUID)] [8B chunk_index] [4B chunk_len] [4B crc32_ieee] [chunk_bytes...]
  ```
- **Writer Synchronization & Priority:** One dedicated write loop/goroutine reads from a `ctrlCh` (high priority: `PING/PONG`, `ROLE_*`, `TEXT_MSG`, `TRANSFER_ABORT`) and a `dataCh` (chunks). Every iteration drains `ctrlCh` before pulling the next chunk, preventing head-of-line stalling of control messages or text.

---

## 5. Multipart Transfer, Resume & Rollback Design

### 5.1 Transfer Sequence

```mermaid
sequenceDiagram
    participant S as Current Sender
    participant R as Current Receiver

    S->>R: TRANSFER_INIT (transfer_id, name, size, chunk_size, total_chunks, sha256)
    Note over R: Sanitize name, check disk space, check existing .knitmeta
    alt New transfer accepted
        R-->>S: TRANSFER_ACCEPT (resume=false, missing=all)
    else Matching partial .knitmeta found
        R-->>S: TRANSFER_ACCEPT (resume=true, verified_bitmap)
    else Declined / no space
        R-->>S: TRANSFER_REJECT (reason)
    end

    loop For each unverified chunk index
        S->>R: CHUNK_DATA (transfer_id, idx, crc32, bytes)
        Note over R: Verify CRC32 -> write at offset (idx * chunk_size) -> update bitmap
        R-->>S: CHUNK_ACK (idx)
    end

    S->>R: TRANSFER_COMMIT (transfer_id)
    Note over R: Verify full-file SHA-256 on .knitpart
    alt Digest matches
        Note over R: Atomic rename .knitpart -> safe dest path; delete .knitmeta
        R-->>S: TRANSFER_DONE (final_path)
    else Abort / Rollback requested anytime
        S->>R: TRANSFER_ABORT (transfer_id, rollback=true)
        Note over R: Close & delete .knitpart and .knitmeta
        R-->>S: TRANSFER_ABORTED
    end
```

### 5.2 On-Disk Staging Format (`<dest_dir>/.knit/`)
- `<transfer_id>.knitpart` — Sparse or pre-allocated file written via `WriteAt(data, int64(chunkIndex) * int64(chunkSize))`.
- `<transfer_id>.knitmeta` — Small JSON file updated atomically (write temp file + `fs.Rename`) after each flush window:
  ```json
  {
    "transfer_id": "7f3c...",
    "file_name": "archive.tar.gz",
    "mime_type": "application/gzip",
    "total_size": 1073741824,
    "chunk_size": 1048576,
    "total_chunks": 1024,
    "file_sha256": "a1b2c3...",
    "received_bitmap_b64": "...",
    "updated_at": "2026-12-23T06:30:00Z"
  }
  ```
- **Why `WriteAt` + bitmap?**
  - Supports **exact chunk resume** even if chunks arrive out of order in future parallel-stream upgrades.
  - Zero temporary chunk-file explosion (10,000 chunks = still just **1** `.knitpart` file + **1** `.knitmeta` file).
  - Rollback is just closing the file handle and deleting those 2 files.

### 5.3 Transfer State Machine

```mermaid
stateDiagram-v2
    [*] --> Idle
    Idle --> Offered: Send/Recv TRANSFER_INIT
    Offered --> Rejected: TRANSFER_REJECT
    Offered --> Active: TRANSFER_ACCEPT
    Active --> Paused: Disconnect / ABORT(rollback=false)
    Paused --> Offered: Reconnect & re-send TRANSFER_INIT
    Active --> Committing: All chunks sent (TRANSFER_COMMIT)
    Committing --> Completed: SHA-256 OK & atomic rename
    Committing --> Failed: SHA-256 mismatch
    Active --> RolledBack: ABORT(rollback=true)
    Paused --> RolledBack: ABORT(rollback=true)
    Failed --> RolledBack: Rollback requested
    Rejected --> Idle
    Completed --> Idle
    RolledBack --> Idle
```

---

## 6. Role-Swap State Machine

```mermaid
stateDiagram-v2
    [*] --> HostSending: AUTH_OK
    HostSending --> ClientSending: Host sends ROLE_HANDOFF + Client ROLE_ACK
    HostSending --> SwapRequestedByClient: Client sends ROLE_REQUEST
    SwapRequestedByClient --> ClientSending: Host sends ROLE_ACCEPT
    SwapRequestedByClient --> HostSending: Host sends ROLE_DENY
    ClientSending --> HostSending: Client sends ROLE_HANDOFF + Host ROLE_ACK
    ClientSending --> SwapRequestedByHost: Host sends ROLE_REQUEST
    SwapRequestedByHost --> HostSending: Client sends ROLE_ACCEPT
    SwapRequestedByHost --> ClientSending: Client sends ROLE_DENY
```

---

## 7. Future Connectivity Evolution (Zero Core Rewrite)

Because `core/internal/session` depends only on a small `transport.Conn` interface (`Read`, `Write`, `Close`, `RemoteAddr`), future iterations can swap or layer connection strategies cleanly:

1. **v0.1 (Now):** Direct `IP:Port` + TLS 1.3 pinned cert + one-time password token.
2. **v0.2:** Auto-detect LAN IP + public IPv6 + optional UPnP/NAT-PMP port mapping + public STUN reflexive IP discovery.
3. **v0.3:** Local `web/` dashboard served on `127.0.0.1` over HTTP/WebSocket driving `core/internal/session`.
4. **v0.4+:** WebRTC DataChannel (ICE/STUN) or manual SDP / PAKE rendezvous transport for strict CGNAT mobile-to-mobile connections, plus `mobile/` client wrapping `core`.
