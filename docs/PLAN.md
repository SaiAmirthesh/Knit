# Knit — Incremental Implementation Plan (PLAN)

**Goal:** Get a clean, working, end-to-end **Go CLI MVP** in `core/` first, then layer connectivity, UI, and NAT traversal across iterations.

---

## Phase 0 — Foundation & Skeleton (Day 1)
**Objective:** Lock down module layout, shared types, and protocol constants with zero external dependencies.

- [x] Confirm Go module structure inside `core/` (`module Knit`, Go 1.22+).
- [x] Create packages under `core/internal/`:
  - `protocol/` (frame header, message IDs, JSON control structs, binary `CHUNK_DATA` codec)
  - `auth/` (token generator, invite code encode/parse, HMAC helpers, attempt limiter)
  - `transport/` (ephemeral TLS 1.3 cert + fingerprint, pinned client dialer, 1-to-1 Host listener)
  - `storage/` (safe filename check, disk space helper, `.knitpart` + `.knitmeta` + bitmap)
  - `role/` (logical `SENDER`/`RECEIVER` state machine)
  - `transfer/` (chunked reader/writer, CRC32 + SHA-256 verification, resume, rollback)
  - `session/` (orchestrator exposing clean methods + event channel)
- [x] Add unit tests for `protocol` frame round-trips, oversized frame rejection, and `auth` code parsing/HMAC verification.

**Exit Criteria:** `go test ./...` passes inside `core/` for frame codec and invite-code/HMAC auth. *(Passed)*

---

## Phase 1 — Secure Pairing & Text Chat MVP (Days 2–3)
**Objective:** Two CLI instances connect using a code (`IP:Port` + password + cert fingerprint) and exchange text safely.

- [x] Implement `knit host [--port 9443] [--ttl 10m]` printing the invite code `knit://<ip>:<port>#<token>.<fp>`.
- [x] Implement `knit join <code>` (or `--addr`, `--token`, `--fp`) connecting over TLS 1.3 with **mandatory** SHA-256 cert fingerprint pinning.
- [x] Implement `HELLO` -> `HELLO_ACK` (32-byte random `server_nonce`) -> `AUTH` (`HMAC-SHA256(token, server_nonce)`) -> `AUTH_OK` / `AUTH_ERR` handshake using constant-time comparison (raw token never sent on wire).
- [x] Enforce **2-device max** (3rd peer immediately gets `ERROR(BUSY)`).
- [x] Enforce **5-attempt auth lockout** (closes listener and invalidates token after 5 consecutive failures).
- [x] Add `PING`/`PONG` keepalive (15s interval, 45s timeout).
- [x] Add `/text <message>` command (`TEXT_MSG` / `TEXT_ACK`).

**Exit Criteria:** Two terminals connect over loopback and LAN; wrong password fails; 3rd terminal gets rejected; text messages round-trip with ACKs. *(Loopback verified via `session` integration tests.)*

---

## Phase 2 — Role Swap (Handoff & Request) (Day 4)
**Objective:** Turn-taking works bidirectionally over the existing TLS 1.3 / TCP socket without tearing down or re-binding listeners.

- [x] Enforce `SENDER`-only sending rule (`ROLE_VIOLATION` if `RECEIVER` tries to send).
- [x] Add `/handoff` command (`ROLE_HANDOFF` -> `ROLE_ACK`) for voluntary swap.
- [x] Add `/request-send` command (`ROLE_REQUEST`) for Receiver to ask for Sender role.
- [x] Add interactive prompt (`/accept-role` / `/deny-role`) on Sender side.
- [x] Guard role swap while an active unpaused transfer is streaming (`TRANSFER_BUSY`).

**Exit Criteria:** Host sends text -> Host hands off -> Client sends text -> Host requests role -> Client accepts -> Host sends text again, all on the same TCP connection. *(Passed via `TestRoleSwapHandoffRequestDenyAndAccept`.)*

---

## Phase 3 — Chunked File/Image Transfer, Rollback & Resume (Days 5–8)
**Objective:** Reliably transfer large files and images with upfront chunk count, crash recovery, and clean rollback. Downloads always save directly to `<Home>/Downloads/Knit` (not user-customizable).

- [x] Implement `storage`:
  - Filename sanitization + safe collision renaming (`file (1).ext`).
  - Pre-transfer free disk-space check (Unix `Statfs`, stubbed gracefully elsewhere).
  - Fixed default destination `<Home>/Downloads/Knit` with `.knit/<transfer_id>.knitpart` (`WriteAt`) + atomic `.knitmeta` updates with chunk bitmap.
- [x] Implement `transfer`:
  - `TRANSFER_INIT` upfront metadata (`total_chunks`, `chunk_size=1MiB`, `file_sha256`, `mime_type`, deterministic `transfer_id` for automatic resume).
  - Interactive accept/reject prompt on Receiver (`/accept` / `/reject`).
  - Chunk streaming (`CHUNK_DATA` + CRC32 + `CHUNK_ACK`).
  - Full-file SHA-256 check on `TRANSFER_COMMIT` (queued on FIFO `dataCh` after final chunk) -> atomic rename to `Downloads/Knit` -> delete `.knitmeta` -> `TRANSFER_DONE`.
  - Priority writer loop so `TEXT_MSG` / `TRANSFER_ABORT` / `PING` interleave cleanly between chunks.
- [x] Implement `/send <path>` CLI command with progress output (chunks `X/Y`, %, MB/s).
- [x] Implement `/pause` (`TRANSFER_ABORT`, `rollback=false`) and `/abort` (`TRANSFER_ABORT`, `rollback=true`) wiping `.knitpart`/`.knitmeta`.
- [x] Implement resume: reconnect -> re-issue `TRANSFER_INIT` with same deterministic `transfer_id` & `file_sha256` -> Receiver replies with bitmap -> Sender streams only missing chunks.
- [x] Add zero-byte file handling and unit/integration tests for resume, rollback cleanup, collision renaming, and path-traversal sanitization.

**Exit Criteria (MVP v0.1 Done):**
- Chunked files and zero-byte files transfer cleanly with matching SHA-256. *(Passed via `TestChunkedFileTransferAndZeroByte`.)*
- Interrupted/dropped transfer resumes cleanly without re-sending verified chunks. *(Passed via `TestTransferResumeSkipsVerifiedChunks` — verified exactly 4/8 chunks sent.)*
- Rollback deletes `.knitpart` and `.knitmeta`, leaving the destination directory clean. *(Passed via `TestTransferRollbackDeletesStaging`.)*
- Path traversal filenames (e.g., `../../evil.sh`) are sanitized/rejected. *(Passed via `TestSanitizeAndCollision`.)*

---

## Phase 4 — Better Connectivity & Quality of Life (v0.2)
**Objective:** Make connecting over real home networks much smoother without needing a central server.

- [ ] Auto-detect LAN IP + public IPv6 address when generating invite code.
- [ ] Add optional **UPnP / NAT-PMP** auto port-forwarding on Host (`--upnp`).
- [ ] Add optional **STUN** public endpoint discovery for displaying reachable address.
- [ ] Render invite code as an ASCII **QR code** in the terminal for mobile scanning.
- [ ] Add `--auto-accept` flag, automatic retry-on-drop loop, and local transfer history log.
- [ ] Add stale `.knit/` cleanup (`knit clean --older-than 24h`).

---

## Phase 5 — Web UI (`web/`) & Desktop Experience (v0.3)
**Objective:** Friendly local browser interface sitting on top of `core/`.

- [x] Add lightweight local HTTP/SSE bridge in `core/` (`core/internal/bridge`, `knit web`) bound strictly to `127.0.0.1` (zero external Go deps).
- [x] Build Next.js + Bun `web/` UI with drag-and-drop file sending, live chunk progress, pause/rollback, resume badge, inline image preview, text chat box, and role-swap controls.
- [ ] Add folder transfer (stream zip/tar on the fly through the same chunk pipeline).

---

## Phase 6 — Universal Internet Traversal & Mobile (`mobile/`) (v0.4+)
**Objective:** Work seamlessly even across strict mobile 5G / symmetric NATs.

- [ ] Implement alternate `transport.Conn` provider:
  - Option 1: WebRTC DataChannel with ICE/STUN (copy-paste SDP or minimal signaling).
  - Option 2: Optional stateless PAKE rendezvous + encrypted relay fallback only when direct P2P hole-punching fails.
- [ ] Build `mobile/` client wrapping `core` (gomobile / shared protocol) with OS share-sheet support and QR scanner pairing.

---

## Risks & Mitigations

| Risk | Impact | Mitigation |
| --- | --- | --- |
| Home NAT / CGNAT blocks direct inbound TCP | High (internet UX) | Document honestly for v0.1 (LAN/IPv6/VPN/port-forward); add UPnP/STUN in v0.2 and hole-punching in v0.4+ behind pluggable `transport` interface |
| Role swap drops connection if receiver can't listen | High | Solved in MVP via logical role swap over the existing authenticated TCP socket |
| Disk corruption or partial files left behind | Medium | Write only to `.knitpart`, verify CRC32 per chunk + SHA-256 on commit, atomic rename, explicit rollback wipe |
| Head-of-line blocking during big upload | Medium | Dedicated writer goroutine drains high-priority control/text channel before sending the next chunk |
| Brute-forcing open Host port | Medium | 128-bit one-time token + TLS 1.3 cert pinning + HMAC auth + 5-attempt lockout + 10m TTL |
| Scope creep before MVP works | High | Strictly defer UPnP, Web UI, Mobile, and hole-punching until Phases 0–3 pass exit criteria |
