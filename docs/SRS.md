# Knit — Software Requirements Specification (SRS)

**Version:** 0.2 (MVP Baseline — Logical Role Swap & Pinned TLS/HMAC Framing Locked In)  
**Scope:** `core/` Go engine & CLI (designed to be wrapped by `web/` and `mobile/` in later versions)

---

## 1. Purpose & Conventions

This document defines the testable functional, non-functional, security, and protocol requirements for **Knit**.

- **MUST / SHALL:** Mandatory for MVP (v0.1).
- **SHOULD:** Strongly recommended; may land in v0.1 or v0.2.
- **MAY:** Optional future enhancement.

### Key Terminology
- **Host (Transport Listener):** The device that opens the TCP listening socket and generates the session invite code.
- **Client (Transport Dialer):** The device that dials the Host's `IP:Port` and authenticates with the code/password.
- **Sender (Logical Role):** The single device currently authorized to initiate text, image, and file transfers. Defaults to **Host** upon connection.
- **Receiver (Logical Role):** The device currently authorized to receive transfers and request the Sender role. Defaults to **Client** upon connection.
- **Transfer Session:** A unique transfer identified by a `transfer_id` (UUID) with a deterministic state, staging file, and resume metadata.
- **Connection Session:** The single authenticated, encrypted TCP session between exactly 2 peers, identified by `conn_id`.

---

## 2. Functional Requirements

### 2.1 Session Creation & Connection (Code-Based Pairing)
- **FR-01 (Listen):** The Host MUST bind a TCP listener on a configurable interface and port (default: random ephemeral port or user-specified `--port`).
- **FR-02 (Invite Code Generation):** The Host MUST generate a cryptographically random one-time password/token (minimum 128 bits entropy, or human-readable code mapped to a strong token via HKDF/PBKDF2) and output a shareable invite string containing:
  - Target host/IP and port
  - One-time session password/token
  - Ephemeral TLS certificate SHA-256 fingerprint (for MITM protection)
  - Optional expiry timestamp (default TTL: 10 minutes)
- **FR-03 (Code-Based Connect):** The Client MUST parse the invite code (or accept `--addr` and `--code` flags) and connect to the specified `IP:Port`.
- **FR-04 (Password Verification):** The Host MUST send a fresh 32-byte cryptographically random `server_nonce` in `HELLO_ACK` and verify the Client's `HMAC-SHA256(token, server_nonce)` in constant time (`crypto/subtle.ConstantTimeCompare`) before allowing any application messages. Invalid proofs MUST receive `AUTH_ERR` (with remaining attempt count) and close the connection.
- **FR-05 (Strict 2-Device Limit):** The Host MUST accept at most **one** authenticated Client at a time. Any 2nd simultaneous connection attempt (3rd device overall) MUST be immediately rejected with `BUSY` and closed.
- **FR-06 (Session TTL):** Unpaired invite codes SHOULD expire after a configurable timeout (default: 10 minutes).
- **FR-07 (Reconnect Window for Resume):** After an unexpected drop during an active transfer, the Host MUST keep the listener alive (for a configurable grace period, default: 5 minutes) so the same Client can reconnect with the same session credentials and resume.

### 2.2 Role Management (Sender / Receiver Swap)
- **FR-10 (Initial Roles):** On successful authentication, `Host` starts as `SENDER` and `Client` starts as `RECEIVER`.
- **FR-11 (Strict Turn-Taking):** Only the device currently holding the `SENDER` role MAY initiate new `TRANSFER_INIT` or `TEXT_MSG` payloads. If the `RECEIVER` attempts to send payload frames, the peer MUST reject them with `ROLE_VIOLATION`.
- **FR-12 (Voluntary Handoff):** The current `SENDER` MUST be able to hand off the `SENDER` role to the `RECEIVER` via a `ROLE_HANDOFF` message. Both sides switch roles atomically after `ROLE_ACK`.
- **FR-13 (Role Request):** The current `RECEIVER` MUST be able to request the `SENDER` role by sending `ROLE_REQUEST` (with an optional short reason string).
- **FR-14 (Role Approval/Denial):** The current `SENDER` MUST respond to `ROLE_REQUEST` with either `ROLE_ACCEPT` (swapping roles) or `ROLE_DENY` (keeping current roles).
- **FR-15 (Swap Safety):** Role swaps MUST NOT be allowed while an unpaused chunk transfer is actively streaming (or MUST gracefully pause the active transfer first and prompt the user).
- **FR-16 (Keep Connection Alive):** Role swaps MUST reuse the existing authenticated TLS 1.3 / TCP connection by transferring only the logical `SENDER` role baton. Tearing down the socket or re-binding a listener on the Client MUST NOT be performed during role swap.

### 2.3 Text & Media Transfers
- **FR-20 (Text Messages):** The `SENDER` MUST be able to send UTF-8 text payloads (up to 1 MiB per message in MVP) via `TEXT_MSG`. The `RECEIVER` MUST acknowledge receipt via `TEXT_ACK`.
- **FR-21 (Files & Images):** The `SENDER` MUST be able to send any regular file (including images with MIME type hint, e.g., `image/png`, `image/jpeg`) using the chunked transfer protocol.
- **FR-22 (Upfront Metadata Handshake):** Before sending chunk bytes, the `SENDER` MUST transmit `TRANSFER_INIT` containing:
  - `transfer_id` (unique ID for session tracking & resume)
  - `kind` (`file` or `image`)
  - `file_name` (sanitized base name only — no directory traversal)
  - `mime_type` (best-effort detection)
  - `total_size` (bytes, `uint64`)
  - `chunk_size` (bytes, default `1 MiB` = `1048576`)
  - `total_chunks` (`uint32` / `uint64`)
  - `file_sha256` (32-byte digest of the complete file)
- **FR-23 (Receiver Consent & Space Check):** Upon receiving `TRANSFER_INIT`, the `RECEIVER` MUST check available disk space and sanitize the filename, then reply with `TRANSFER_ACCEPT` (including `start_offset`/missing chunk bitmap for resume) or `TRANSFER_REJECT` (with reason: `user_declined`, `insufficient_space`, `invalid_name`).
- **FR-24 (Chunk Streaming & Verification):** Each `CHUNK_DATA` frame MUST carry `transfer_id`, `chunk_index`, `length`, `chunk_crc32` (or SHA-256), and raw bytes. The `RECEIVER` MUST verify each chunk's checksum before marking it received and flushing to staging.
- **FR-25 (Periodic Checkpoints / ACKs):** The `RECEIVER` MUST send `CHUNK_ACK` (confirming verified chunk indices / contiguous progress) periodically (e.g., every chunk or configurable window of N chunks) so both sides track exact resume state.
- **FR-26 (Completion & Final Integrity):** After all `total_chunks` are received, the `SENDER` sends `TRANSFER_COMMIT`. The `RECEIVER` computes the full-file SHA-256 over the `.knitpart` staging file:
  - If valid: atomically renames `.knitpart` to the final safe destination path, deletes `.knitmeta`, and sends `TRANSFER_DONE`.
  - If invalid: reports `TRANSFER_ERROR` (`checksum_mismatch`) and allows retry of corrupted chunks or rollback.

### 2.4 Rollback & Resume
- **FR-30 (Staging Isolation):** Incoming data MUST be written to `<dest_dir>/.knit/<transfer_id>.knitpart` with metadata in `<dest_dir>/.knit/<transfer_id>.knitmeta`. Final destination files MUST NOT be created or overwritten until full verification succeeds.
- **FR-31 (Safe Filename Collisions):** If a file with the same name already exists at destination, Knit MUST avoid silent overwrite (auto-rename like `photo (1).jpg` or prompt user).
- **FR-32 (Explicit Rollback / Abort):** Either peer MAY send `TRANSFER_ABORT` (with `transfer_id` and `rollback: true|false`).
  - If `rollback: true`, the `RECEIVER` MUST immediately close and delete `.knitpart` and `.knitmeta` and emit `TRANSFER_ABORTED`.
  - If `rollback: false` (pause/suspend), the `RECEIVER` MUST persist `.knitpart` and `.knitmeta` for later resume.
- **FR-33 (Resume on Failure):** When re-initiating a `TRANSFER_INIT` whose `transfer_id` **and** `file_sha256` match an existing `.knitmeta` on the `RECEIVER`, the `RECEIVER` MUST verify existing metadata and respond with `TRANSFER_ACCEPT` containing the list/bitmap of already-verified chunks. The `SENDER` MUST skip those chunks and transmit only missing chunks.
- **FR-34 (Partial File Cleanup Policy):** Stale `.knitpart`/`.knitmeta` files SHOULD be garbage-collected after a configurable TTL (default: 24 hours) or via a CLI cleanup command.

### 2.5 Interleaving & Keepalive
- **FR-40 (Frame Interleaving):** Control frames (`PING`, `PONG`, `ROLE_REQUEST`, `TRANSFER_ABORT`, `TEXT_MSG`) MUST be allowed between `CHUNK_DATA` frames on the single connection so transfers can be cancelled or messaged promptly.
- **FR-41 (Heartbeat):** Peers MUST exchange `PING` / `PONG` heartbeats (e.g., every 15s idle, 45s timeout) to detect silent network drops quickly.

---

## 3. Non-Functional Requirements

- **NFR-01 (Simplicity & Zero Dependencies):** Core MVP SHOULD rely primarily on the Go standard library (`net`, `crypto/tls`, `crypto/sha256`, `encoding/binary`, `encoding/json`, `hash/crc32`).
- **NFR-02 (Memory Efficiency):** Large files (multi-GB) MUST be streamed chunk-by-chunk; peak memory usage per transfer MUST remain bounded (e.g., `< 64 MiB`), never loading whole files into RAM.
- **NFR-03 (Throughput):** On loopback/LAN, chunked streaming overhead SHOULD stay below 10% relative to raw TLS/TCP copy.
- **NFR-04 (Cross-Platform Core):** `core/` MUST compile cleanly on Linux, macOS, and Windows without CGo.
- **NFR-05 (Graceful Shutdown):** `SIGINT`/`SIGTERM` MUST flush resume metadata cleanly rather than corrupting `.knitmeta`.
- **NFR-06 (Observability):** Clear structured CLI output showing connection state, current role (`SENDER`/`RECEIVER`), chunk progress (`chunk X/Y`), transfer speed, and clear error messages.

---

## 4. Security Requirements

- **SEC-01 (Encrypted Transport):** All traffic (including password auth, metadata, text, and chunks) MUST be encrypted using **TLS 1.3** (with an ephemeral self-signed certificate generated per Host session).
- **SEC-02 (Certificate Pinning):** The Client MUST verify the Host's TLS certificate SHA-256 fingerprint against the fingerprint included in the invite code (prevents active MITM).
- **SEC-03 (No Plaintext Password on Wire):** The raw password/token MUST NEVER be transmitted on the wire, even inside TLS. Authentication MUST use `HMAC-SHA256(token, server_nonce)` verified via `crypto/subtle.ConstantTimeCompare`.
- **SEC-04 (Rate Limiting & Lockout):** After **5 consecutive failed auth attempts** (from any IP), the Host MUST immediately close the pairing listener and invalidate the invite token.
- **SEC-05 (Path Traversal Prevention):** The Receiver MUST strip all directory components from incoming `file_name` (`filepath.Base`) and reject `..`, empty names, null bytes, or OS-reserved paths before writing anything.
- **SEC-06 (Frame Size Limits):** Every incoming frame MUST enforce a strict maximum length header (e.g., max `16 MiB` for `CHUNK_DATA`, max `64 KiB` for JSON control frames) to prevent OOM DoS attacks.
- **SEC-07 (No Sensitive Logs):** Logs MUST NOT print raw passwords or session tokens once generated for the user to copy.

---

## 5. Wire Protocol Message Catalog (v1)

Every frame uses a fixed **8-byte big-endian binary header** (`Version`, `Type`, `Flags`, `PayloadLen`) followed by payload bytes over TLS 1.3 / TCP (see `ARCH.md` for exact byte layout and size caps: max `64 KiB` for JSON control/text frames, max `16 MiB` for binary `CHUNK_DATA`).

| Type ID | Name | Direction | Purpose |
| --- | --- | --- | --- |
| `0x01` | `HELLO` | C -> H | Protocol version + peer capability info |
| `0x02` | `HELLO_ACK` | H -> C | 32-byte random `server_nonce` + protocol version (or `BUSY` error) |
| `0x03` | `AUTH` | C -> H | HMAC-SHA256(token, server_nonce) + peer display name |
| `0x04` | `AUTH_OK` | H -> C | Auth accepted, `conn_id`, initial roles |
| `0x05` | `AUTH_ERR` | H -> C | Invalid credentials / locked / version mismatch |
| `0x10` | `PING` | Both | Keepalive ping |
| `0x11` | `PONG` | Both | Keepalive pong |
| `0x20` | `ROLE_REQUEST` | R -> S | Request to become Sender |
| `0x21` | `ROLE_ACCEPT` | S -> R | Approve request & swap logical roles |
| `0x22` | `ROLE_DENY` | S -> R | Deny request |
| `0x23` | `ROLE_HANDOFF` | S -> R | Voluntary handoff to Receiver |
| `0x24` | `ROLE_ACK` | Both | Confirm new active Sender role |
| `0x30` | `TEXT_MSG` | S -> R | UTF-8 text message + `msg_id` |
| `0x31` | `TEXT_ACK` | R -> S | Confirm text receipt |
| `0x40` | `TRANSFER_INIT` | S -> R | Upfront metadata, `total_chunks`, `file_sha256`, `transfer_id` |
| `0x41` | `TRANSFER_ACCEPT` | R -> S | Accepted + resume chunk bitmap / missing ranges |
| `0x42` | `TRANSFER_REJECT` | R -> S | Rejected + reason code |
| `0x43` | `CHUNK_DATA` | S -> R | `transfer_id` + `chunk_index` + `crc32` + raw chunk bytes |
| `0x44` | `CHUNK_ACK` | R -> S | Verified chunk index / watermark |
| `0x45` | `TRANSFER_COMMIT` | S -> R | All chunks sent; trigger full-file SHA-256 verification |
| `0x46` | `TRANSFER_DONE` | R -> S | Verified & committed to final path |
| `0x47` | `TRANSFER_ABORT` | Both | Pause (`rollback=false`) or cancel & wipe (`rollback=true`) |
| `0x48` | `TRANSFER_ABORTED` | Both | Confirmation that abort/rollback finished |
| `0xFF` | `ERROR` | Both | Structured protocol error (`code`, `message`) |

---

## 6. Error Handling Matrix

| Condition | Expected Behavior |
| --- | --- |
| Wrong password / token | Respond `AUTH_ERR`, increment fail counter, close socket; lock after 5 failures |
| 3rd device tries connecting | Immediately respond `ERROR(BUSY)` and close socket |
| Disk full on Receiver | Respond `TRANSFER_REJECT(insufficient_space)` before receiving chunks |
| Single chunk CRC mismatch | Do not mark chunk verified; request resend (up to 3 retries) or abort |
| Network drops mid-transfer | Persist `.knitpart` + `.knitmeta`; Host stays in reconnect grace window; resume on reconnect |
| Full-file SHA-256 mismatch | Keep `.knitpart` un-renamed, send `ERROR(checksum_mismatch)`, offer rollback |
| Receiver tries sending file | Reject with `ERROR(ROLE_VIOLATION)` |
| Role swap during active transfer | Return `ERROR(TRANSFER_BUSY)` until paused or finished |
| Zero-byte file | Handle cleanly (`total_chunks = 0`); `TRANSFER_INIT` -> `TRANSFER_ACCEPT` -> `TRANSFER_COMMIT` -> `TRANSFER_DONE` |
