# Knit — Complete Technical Guide (Current Working State)

This guide explains **exactly what is built and working in Knit right now**, written clearly from top to bottom: architecture, protocols, exact byte layouts, message flows, on-disk storage, CI/CD, and **what to improve next with the exact effect of each upgrade**.

---

## 1. What Is Working Today

Knit is a **1-to-1 encrypted peer-to-peer sharing app** for files, photos, and text—no cloud server, no user accounts, and no upload limits.

| Feature | Status | Notes |
| --- | --- | --- |
| **QUIC Transport (UDP + TLS 1.3)** | Working | `github.com/quic-go/quic-go v0.48.2`, ALPN `knit-quic/1`, Go 1.22.2 |
| **One-Time Invite Code & Cert Pinning** | Working | `knit://<host>:<port>#<token>.<cert_sha256>` (base32), mandatory SHA-256 cert pin |
| **HMAC-SHA256 Auth & Lockout** | Working | 32-byte fresh server nonce, constant-time verify, 5-attempt lockout zeros token & closes listener |
| **Strict 2-Device Limit** | Working | 3rd device immediately receives `ERROR(BUSY)` and closes |
| **Logical Role Swap (Turn-Taking)** | Working | Voluntary handoff (`/handoff`) + request/accept/deny (`/request-send`), no reconnect needed |
| **Chunked Files & Images (1 MiB)** | Working | Raw binary chunks (0% encoding bloat), IEEE CRC32 per chunk, full-file SHA-256 on commit |
| **Pause, Resume & Rollback** | Working | Deterministic `transfer_id` resumes automatically; rollback deletes `.knitpart` and `.knitmeta` |
| **Fixed Download Location** | Working | Always saves to `~/Downloads/Knit` (`%USERPROFILE%\Downloads\Knit` on Windows) |
| **Text Alongside Files** | Working | `ctrlCh` drains before `dataCh`, so text/ping/abort interleave between 1 MiB chunks |
| **Local Web Bridge + Next.js / Bun UI** | Working | Loopback `127.0.0.1:8787` HTTP + SSE bridge + feature-based dark/green UI |
| **CI/CD Pipeline + `make check`** | Working | GitHub Actions (`backend`, `frontend`, tag-triggered cross-platform releases) + local parity |

---

## 2. Repository Map

```text
Knit/
├── core/
│   ├── cmd/Knit/main.go               # CLI entrypoint: host, join, web + interactive REPL
│   └── internal/
│       ├── protocol/                  # 8B frame header, 32B CHUNK_DATA header, JSON msgs, UUID helpers
│       ├── auth/                      # Invite URI, 128b token, 32B nonce, HMAC-SHA256, 5-fail limiter
│       ├── transport/                 # Ephemeral P-256 cert, QUIC listener/dialer, Conn adapter, LAN IP detect
│       ├── role/                      # SENDER / RECEIVER + swap state machine (prevents split-brain)
│       ├── storage/                   # Downloads/Knit, sanitize, collision rename, Statfs, bitmap, .knitpart/.knitmeta
│       ├── transfer/                  # Streaming SHA-256, MIME sniff, deterministic transfer_id, ReadAt slicer
│       ├── session/                   # Handshake, 2-device lock, lockout, priority writer, keepalive, transfers
│       └── bridge/                    # Loopback-only HTTP + SSE bridge for web/ (non-nil JSON slices)
├── web/
│   └── src/
│       ├── app/                       # / (landing page) and /connect (live workspace)
│       ├── shared/                    # Brand SVG mark + format helpers
│       └── features/                  # landing, session, pairing, workspace, activity
├── docs/                              # PRD.md, SRS.md, ARCH.md, PLAN.md, GUIDE.md
├── .github/workflows/ci.yml           # Backend CI, Frontend CI, tag-triggered Release CD
├── Makefile                           # setup, dev-*, build, test, check, clean
├── README.md                          # Quick-start instructions
└── LICENSE                            # MIT License
```

---

## 3. High-Level Architecture

```mermaid
flowchart TB
    subgraph Browser["Browser (localhost:3000)"]
        UI["Next.js 15 + React 19 UI (Bun)"]
    end

    subgraph Local["Same Computer (Loopback Only)"]
        BRIDGE["Go HTTP + SSE Bridge (127.0.0.1:8787)"]
        CLI["Terminal CLI (knit host / knit join)"]
    end

    subgraph Core["Knit Core Engine (core/internal/)"]
        SESS["session (PeerSession + Host)"]
        ROLE["role (State Machine)"]
        XFER["transfer (PrepareFile + ReadChunk)"]
        STOR["storage (.knitpart + .knitmeta + Bitmap)"]
        AUTH["auth (Invite + HMAC + Limiter)"]
        PROTO["protocol (8B Frame + 32B Chunk Codec)"]
        QUIC["transport (QUIC: UDP + TLS 1.3)"]
    end

    UI -- "REST POST /api/* & SSE GET /api/events" --> BRIDGE
    BRIDGE --> SESS
    CLI --> SESS
    SESS --> ROLE
    SESS --> XFER
    SESS --> STOR
    SESS --> AUTH
    SESS --> PROTO
    PROTO --> QUIC
    QUIC <== "Encrypted QUIC over UDP (port 9443, max 2 devices)" ==> PEER["Remote Knit Peer"]
```

**Why this separation matters:** CLI and Web UI are both thin shells over `core/internal/session`. Swapping or upgrading the network layer only touches `core/internal/transport`.

---

## 4. Protocol Stack (Bottom to Top)

```text
+-------------------------------------------------------------------+
|  Interface: CLI REPL or Next.js UI (via 127.0.0.1 HTTP + SSE)     |
+-------------------------------------------------------------------+
|  Knit Session Rules: 2-device lock, role baton, resume, rollback  |
+-------------------------------------------------------------------+
|  Knit Framing: 8-byte header + JSON control + raw binary chunks   |
+-------------------------------------------------------------------+
|  Auth: HMAC-SHA256(token, 32B server_nonce) + 5-attempt lockout   |
+-------------------------------------------------------------------+
|  QUIC (quic-go v0.48.2): TLS 1.3 (ALPN knit-quic/1), cert pin,    |
|  reliability, congestion/flow control, 15s keepalive, 45s idle    |
+-------------------------------------------------------------------+
|  UDP (default port 9443) over direct IPv4 / IPv6                  |
+-------------------------------------------------------------------+
```

### Why These Choices (and Why Not Alternatives)
- **QUIC (UDP + TLS 1.3)** instead of **TFTP / FTP / raw TCP:** TFTP has no encryption, no auth, no congestion control, and tiny 512-byte stop-and-wait blocks. FTP breaks firewalls with extra ports. QUIC gives built-in TLS 1.3, 1-RTT handshakes, modern congestion control, and sets up a clean path to multi-stream transfers and Wi-Fi ↔ 5G migration.
- **Raw binary chunks** instead of **uuencode / base64:** Encoding adds ~33–37% bloat with **zero** security benefit. Encryption is what keeps bytes private—raw binary inside QUIC's TLS 1.3 AEAD tunnel looks like random ciphertext on the wire.
- **1 MiB chunk + IEEE CRC32 + full-file SHA-256** instead of **Hamming code / P-384:** Hamming code is for one-way noisy links (radio/DRAM) where retransmission is impossible; QUIC already retransmits lost/corrupted packets. P-384 is an asymmetric elliptic curve for key exchange, not a file checksum.
- **Deterministic `transfer_id`** (`SHA256("knit-xfer:" + file_sha256 + ":" + size + ":" + name)[:16]`): re-sending the same file after a drop/restart matches the existing `.knitmeta` automatically with **zero** sender-side database.
- **Logical role swap** instead of **re-binding a new listener:** avoids NAT/firewall failures when the original receiver is on a stricter network.
- **HTTP + SSE for local Web bridge** instead of **WebSockets:** uses pure Go `net/http`, auto-reconnects via `EventSource`, and pushes full normalized snapshots (no nil-slice `null` bugs in JSON).

> **Current QUIC nuance:** `quicConn` in [quic.go](file:///home/saiamirthesh/dev/go/Knit/core/internal/transport/quic.go) currently runs **one** bidirectional QUIC stream per session behind the existing `transport.Conn` interface. Control/text prioritization is handled in software by `ctrlCh` vs. `dataCh` until multi-stream QUIC is enabled.

---

## 5. Exact Wire Formats

### 5.1 Outer Frame Header (8 bytes, big-endian)
```text
[1B Version=1] [1B MsgType] [2B Flags=0] [4B PayloadLen] [Payload...]
```
Payload limits enforced *before* allocating memory (prevents OOM attacks):
- `CHUNK_DATA` (`0x43`): **16 MiB** max
- `TEXT_MSG` (`0x30`): **1 MiB + 64 KiB** max
- All other control frames: **64 KiB** max

### 5.2 Binary `CHUNK_DATA` Payload (32-byte header + raw bytes)
```text
[16B TransferID (UUID)] [8B ChunkIndex] [4B ChunkLen] [4B CRC32 IEEE] [Raw Bytes...]
```
Total overhead per 1 MiB chunk: `8B + 32B = 40 bytes` (**0.0038%**).

### 5.3 Message Catalog
| Range | Messages | Channel | Format |
| --- | --- | --- | --- |
| `0x01–0x05` | `HELLO`, `HELLO_ACK` (32B nonce), `AUTH` (HMAC), `AUTH_OK`, `AUTH_ERR` | Direct | JSON |
| `0x10–0x11` | `PING`, `PONG` | `ctrlCh` | JSON |
| `0x20–0x24` | `ROLE_REQUEST`, `ROLE_ACCEPT`, `ROLE_DENY`, `ROLE_HANDOFF`, `ROLE_ACK` | `ctrlCh` | JSON |
| `0x30–0x31` | `TEXT_MSG`, `TEXT_ACK` | `ctrlCh` | JSON |
| `0x40–0x42` | `TRANSFER_INIT`, `TRANSFER_ACCEPT` (resume bitmap), `TRANSFER_REJECT` | `ctrlCh` | JSON |
| `0x43` | `CHUNK_DATA` | **`dataCh`** | Binary |
| `0x44` | `CHUNK_ACK` (index + contiguous count) | `ctrlCh` | JSON |
| `0x45` | `TRANSFER_COMMIT` *(strictly behind final chunk!)* | **`dataCh`** | JSON |
| `0x46–0x48` | `TRANSFER_DONE`, `TRANSFER_ABORT` (pause/rollback), `TRANSFER_ABORTED` | `ctrlCh` | JSON |
| `0xFF` | `ERROR` (`BUSY`, `LOCKED`, `ROLE_VIOLATION`, `TRANSFER_BUSY`, `checksum_mismatch`) | `ctrlCh` | JSON |

---

## 6. How Packets Flow

### 6.1 Pairing, Lockout & 3rd-Device Rejection

```mermaid
sequenceDiagram
    participant C as Client (UDP)
    participant H as Host (UDP :9443)
    participant X as 3rd Device

    C->>H: QUIC + TLS 1.3 Handshake (ALPN knit-quic/1, SHA-256 cert pin)
    C->>H: Open bidi stream + HELLO (v1)
    Note over H: Lazy AcceptStream wakes up (stalled peers never block Accept)
    H-->>C: HELLO_ACK (32B random server_nonce)
    C->>H: AUTH (HMAC-SHA256(token, server_nonce))
    alt Valid HMAC & slot free
        H-->>C: AUTH_OK (conn_id, Host=SENDER, Client=RECEIVER)
    else 5th consecutive wrong attempt
        H-->>C: AUTH_ERR(LOCKED)
        Note over H: 150ms stream flush + 200ms UDP socket grace -> zero token & close
    end
    X->>H: QUIC connect while already paired
    H-->>X: ERROR(BUSY) + 150ms flush -> Close
```

**Why the 150ms / 200ms flush grace?** Unlike TCP (where closing the listener leaves accepted sockets alive), **all QUIC connections share one UDP socket**. Closing the listener immediately would drop `AUTH_ERR(LOCKED)` before the packet left the machine.

### 6.2 Role Swap (Same Live QUIC Connection)

```mermaid
sequenceDiagram
    participant S as Current SENDER
    participant R as Current RECEIVER

    Note over S,R: Voluntary handoff
    S->>R: ROLE_HANDOFF
    Note over S: State = HANDOFF_SENT (stops sending)
    R-->>S: ROLE_ACK (R becomes SENDER)
    Note over S: S becomes RECEIVER

    Note over S,R: Request from Receiver
    S->>R: ROLE_REQUEST ("need to send")
    alt Allowed
        R-->>S: ROLE_ACCEPT (R immediately drops to RECEIVER)
        S-->>R: ROLE_ACK (S becomes SENDER)
    else Denied
        R-->>S: ROLE_DENY (reason)
    end
```

- Simultaneous `ROLE_HANDOFF` + `ROLE_REQUEST` resolves cleanly: the current `SENDER`'s handoff always wins.
- Role swaps are blocked with `ERROR(TRANSFER_BUSY)` while a file transfer is active.

### 6.3 Chunked Transfer, Resume & Rollback

1. Sender runs `PrepareFile`: streams full-file SHA-256, sniffs MIME type (tags `image` vs `file`), computes `total_chunks`, derives deterministic `transfer_id`.
2. Sender transmits `TRANSFER_INIT` on `ctrlCh`.
3. Receiver sanitizes filename (`filepath.Base`, blocks `..` and null bytes), verifies `total_chunks`, checks free disk space (`Statfs`), checks for matching `.knitmeta` (resume), and prompts user (`Accept` / `Decline`).
4. On `TRANSFER_ACCEPT`, Receiver sends its `received_bitmap_b64`. Sender skips any already-verified chunk index and pushes missing `CHUNK_DATA` frames onto `dataCh`.
5. For each chunk: Receiver verifies CRC32 → `WriteAt(idx * chunkSize)` into `.knitpart` → atomically flushes `.knitmeta` (`.tmp` + `rename`) **before** sending `CHUNK_ACK` (guarantees ACKed chunks survive crashes).
6. After the final missing chunk, Sender pushes `TRANSFER_COMMIT` onto **`dataCh`** (strict FIFO—never overtakes the last chunk!).
7. Receiver verifies full-file SHA-256, picks a collision-safe name (`photo (1).png` if needed), atomically renames `.knitpart` → `Downloads/Knit/<name>`, deletes `.knitmeta`, and sends `TRANSFER_DONE`.
8. **Pause / disconnect:** flushes `.knitmeta`, keeps `.knitpart` + `.knitmeta` for instant resume. **Abort / rollback:** closes and deletes both files immediately.

---

## 7. On-Disk Storage & Web Bridge Safety

```text
~/Downloads/Knit/                         (Windows: %USERPROFILE%\Downloads\Knit\)
├── photo.png                             # Verified final file
├── photo (1).png                         # Auto-renamed on collision
└── .knit/                                # Same filesystem = instant atomic rename
    ├── <transfer_id>.knitpart            # Sparse staging file (WriteAt)
    └── <transfer_id>.knitmeta            # JSON metadata + base64 chunk bitmap
```

- **Local Web bridge (`127.0.0.1:8787`):** refuses non-loopback binds (`ensureLoopback`), allows only `localhost`/loopback CORS origins, guarantees non-nil JSON arrays (`[]`, never `null`), serves image previews strictly from inside `Downloads/Knit` with `X-Content-Type-Options: nosniff`, and removes temporary upload folders once a transfer completes, rejects, aborts, or disconnects.

---

## 8. CI/CD & Quality Checks

- **Local verification:** `make check` runs `gofmt -l`, `go vet`, `go test -race -v ./...` (over real QUIC), `go build`, CGo-free cross-compile (`linux/amd64`, `darwin/arm64`, `windows/amd64`), `bunx tsc --noEmit`, and `bun run build`.
- **GitHub Actions ([ci.yml](file:///home/saiamirthesh/dev/go/Knit/.github/workflows/ci.yml)):**
  - `backend` job runs the exact same Go checks with `go.sum` caching.
  - `frontend` job runs `bun install --frozen-lockfile`, `tsc --noEmit`, and `bun run build`.
  - `release-build` + `release` CD jobs trigger on `v*` tags to build stripped binaries with `.sha256` checksums and publish one GitHub Release without race conditions.

---

## 9. What to Improve Next — And How Each Change Will Affect Knit

| Improvement | Current State | How It Will Affect Knit | Tradeoff / Effort |
| --- | --- | --- | --- |
| **1. Multi-Stream QUIC** (control on Stream 0, each file on Stream N) | Single bidirectional QUIC stream; `ctrlCh` & `dataCh` share one stream | **Big responsiveness win:** if a file chunk packet drops on UDP, text messages, pings, and `/abort` keep flowing with **zero head-of-line blocking**. Enables future parallel transfers. | Medium — small redesign of `transport.Conn` + `session` read/write loops |
| **2. Batched `.knitmeta` Flushes + Adaptive Chunk Size** | Flushes JSON `.knitmeta` on every 1 MiB chunk; fixed 1 MiB chunks | **Much higher throughput** on large files & SSDs (fewer disk renames & frame headers on fast LAN/fiber; smaller chunks on flaky mobile links waste less data on drop). | Low — flush every 4–8 chunks or 250ms; at most a few chunks re-sent after hard power loss |
| **3. NAT / CGNAT Traversal (UPnP/NAT-PMP, IPv6, STUN, or WebRTC/hole-punch)** | Direct UDP `IP:Port` only (works on LAN, IPv6, VPN, port-forward) | **Biggest real-world UX win:** two devices on different home Wi-Fi or mobile 5G networks connect without manual router port forwarding. | Medium (UPnP/STUN) to High (hole-punching/ICE/relay fallback) |
| **4. Automatic Single-Chunk Retry & Auto-Reconnect Loop** | CRC mismatch emits `ERROR(checksum_mismatch)`; drop requires re-running `/send` | **True set-and-forget reliability:** flaky Wi-Fi blinks recover and finish the transfer automatically without human intervention. | Low–Medium |
| **5. BLAKE3 Per-Chunk Hashing (Merkle Tree)** | Per-chunk IEEE CRC32 + full-file SHA-256 at end | **Stronger & faster integrity:** catches tampering/corruption per chunk cryptographically (even on resumed partials) and enables parallel chunk verification at GB/s speeds. | Low — adds one small Go dependency |
| **6. QR Code Pairing (Terminal + Web UI)** | Copy-paste `knit://...` URI string | **Much smoother pairing**, especially when `mobile/` arrives—point camera and connect instantly instead of typing/pasting long tokens. | Low |
| **7. Folder Transfer (Streaming Archive)** | Single regular files only | **Everyday convenience:** drop an entire folder and stream it as tar/zip on the fly without doubling disk space. | Medium |
| **8. Stale `.knit/` Cleanup (`knit clean`) & Resume List UI** | Paused `.knitpart`/`.knitmeta` stay until manually aborted or overwritten | **Cleaner disk:** lets users see half-finished transfers right inside `/connect` and resume or clear old ones in one click. | Low |
| **9. Local Bridge Session Token** | Bound to `127.0.0.1` + loopback CORS only | **Stronger security on shared/multi-user PCs:** blocks other local users/processes from calling the bridge API. | Low |
| **10. Streaming Web Upload (No Double Copy)** | Browser → temp dir → Go reads temp dir → peer | **Faster starts & lower temp disk use** for giant (10+ GB) files sent from the UI (especially if later wrapped in Tauri/Wails desktop app). | Medium–High |
| **11. Mobile Client (`mobile/`)** | Empty placeholder folder | Brings Knit to Android/iOS with share-sheet sending, QR scanning, and background-safe transfers. | High |
| **12. ESLint Setup in `web/`** | CI runs `tsc --noEmit` + `next build` (no ESLint config) | Catches React hook/a11y mistakes automatically in `make check` and GitHub Actions. | Very Low |

### Practical Recommended Order
1. **Quick wins (big payoff, low effort):** Multi-stream QUIC → batched `.knitmeta` flush + adaptive chunk size → auto-retry/reconnect → `knit clean` + ESLint.
2. **Everyday usability:** QR code pairing → folder streaming → bridge session token.
3. **Internet everywhere:** UPnP/NAT-PMP + IPv6 + STUN → hole-punching / WebRTC transport → `mobile/` app.
