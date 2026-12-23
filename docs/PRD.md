# Knit — Product Requirements Document (PRD)

**Status:** Draft v0.2 (Gotchas #2 and #3 locked in; #1 kept as direct `IP:Port` for MVP)  
**Project:** Knit (`core/` Go engine, future `web/` and `mobile/` clients)  
**Core Principle:** Simple working MVP first, zero central file servers, strict 1-to-1 (2-device max) sharing.

---

## 1. Vision & Problem Statement

Sharing files, images, and text between two devices today usually requires either:
- Uploading through a third-party cloud/relay server (privacy concerns, file size caps, account friction), or
- Being physically close on the same Wi-Fi/Bluetooth (AirDrop, LocalSend, Bluetooth).

**Knit** is a lightweight, server-less, peer-to-peer sharing tool designed for exactly **two devices** to exchange **files, images, and text** directly over a network using a simple, secure code-based connection. One device acts as the **Sender (Host)** and the other as the **Receiver (Client)**, with an explicit **role-swap (handoff)** mechanism so either side can send without leaving the session.

---

## 2. Idea Review & Constructive Feedback

Your core idea is solid, minimal, and very buildable in Go. Here are the key strengths, real-world gotchas, and practical refinements:

### What Works Great
- **2-device max cap:** Eliminates group-sync complexity, CRDTs, and multi-peer routing. Everything stays predictable and easy to secure.
- **Password/code-gated direct listener:** Zero external server dependency in the MVP, fast to build, and easy to reason about.
- **Upfront packet/chunk count + session ID:** Enables disk-space checks, progress bars, clean rollback, and resumable transfers right from the start.
- **Turn-taking role swap:** A clear "who holds the sender baton" UX prevents chaotic simultaneous uploads and fits the 2-device mental model well.

### Key Gotchas & Decisions (Confirmed)
1. **Direct IP:Port over the Public Internet (Deferred — Kept As-Is for MVP)**
   - Connecting directly to `IP:PORT` works cleanly on LAN, public IPs, port-forwarded home routers, IPv6, or overlay VPNs (Tailscale, WireGuard, ZeroTier).
   - It **fails by default** when both devices are behind home NAT routers or mobile carrier NAT (CGNAT) without port forwarding or NAT traversal.
   - **Decision (Kept As-Is):** Ship direct `IP:PORT` + password/code in **MVP** (zero server, proves the whole protocol fast). NAT traversal (**IPv6 + UPnP/NAT-PMP + STUN** in v0.2, and **P2P hole-punching / manual SDP or PAKE pairing** in v0.4+) is deferred to upcoming iterations.

2. **Sender-as-Server Role Swap (Fixed — Logical Role Swap)**
   - Tearing down the TCP connection and forcing the *initial receiver* to start listening on a new port breaks whenever that receiver is behind a stricter firewall/NAT than the original host.
   - **Decision (Fixed):** Keep the **already-authenticated TLS/TCP connection alive** and separate the *transport role* (`Host/Listener` vs. `Peer/Dialer`) from the *application role* (`Sender` vs. `Receiver`). Swapping roles simply passes an authenticated "Sender Token" over the existing connection (`ROLE_REQUEST` -> `ROLE_ACCEPT` / `ROLE_DENY`, or voluntary `ROLE_HANDOFF` -> `ROLE_ACK`). Same exact UX, zero reconnect failures.

3. **Password Security & Packet Framing (Fixed — Pinned TLS 1.3 + HMAC + 8-Byte Frames)**
   - Sending a plaintext password over raw TCP exposes it to sniffing and allows brute-force probing on an open port, and re-implementing TCP packet reliability adds unnecessary complexity.
   - **Decision (Fixed):** Encrypt the transport with ephemeral self-signed **TLS 1.3** (certificate SHA-256 fingerprint mandatory in the invite code), authenticate via **HMAC-SHA256 challenge-response** against a per-connection 32-byte server nonce with **5-attempt lockout**, and run a simple **8-byte length-prefixed binary frame protocol** over TLS/TCP (JSON control frames + binary `CHUNK_DATA`) starting each transfer with an `OFFER`/`TRANSFER_INIT` frame (`transfer_id`, `file_name`, `size`, `chunk_size`, `total_chunks`, `sha256`).

4. **Atomic Staging for True Rollback**
   - Write incoming chunks to a temporary `.knitpart` file alongside a tiny `.knitmeta` progress file, never directly to the final destination path. On completion + SHA-256 verification, atomically rename into place. On cancel/rollback, delete both temp files immediately—no corrupt half-files ever touch the user's folder.

### Recommended Additions (High Value, Low Complexity)
- **Single-use ephemeral connection code + TTL** (e.g., expires in 10 minutes or once a peer pairs).
- **Strict 2-device lock:** Once Peer 2 authenticates, reject all other inbound connections immediately.
- **Explicit receiver consent** before writing an incoming file to disk (with optional "auto-accept for this session" toggle).
- **Interleaved control/text frames:** Allow short text messages and cancel/role-swap requests to slip between file chunks so a large upload never freezes the chat/control channel.
- **Image content hint:** Send images through the exact same chunked pipeline, tagged with MIME type so future `web/` and `mobile/` UIs can show inline previews.
- **QR code / deep-link format** (e.g., `knit://<host>:<port>#<token>` or compact base32 code) for painless mobile pairing in later iterations.
- **Transfer metrics:** Speed, ETA, Pause/Resume button, and local-only session history.
- **Folder transfer (future):** Stream a directory as an on-the-fly archive without double disk usage.

---

## 3. Connection Proposals (Evaluated)

| Option | How It Works | Central Server? | Works Across Home NAT / Mobile Data? | Complexity | Target Phase |
| --- | --- | --- | --- | --- | --- |
| **A. Direct IP:Port + Password Code** | Host listens on TCP port, displays encoded `IP:Port` + one-time password (+ TLS fingerprint). Client dials directly and authenticates. | None | LAN, Public IP, Port-Forward, IPv6, or VPN (Tailscale/ZeroTier) only | **Low** | **MVP (v0.1)** |
| **B. Smart Direct Code (IPv6 + UPnP/NAT-PMP + STUN)** | Host auto-maps router port via UPnP/NAT-PMP, prefers public IPv6, or reads public endpoint via a public STUN server. Encodes best reachable address + password into one shareable code. | No file server (public STUN only returns your IP) | Most home Wi-Fi routers & IPv6 networks; still struggles with strict symmetric NAT/CGNAT | **Medium** | **v0.2** |
| **C. Serverless Signaling (Copy-Paste SDP / WebRTC DataChannel)** | Devices exchange a short offer/answer blob out-of-band (chat/email) to perform ICE/STUN hole-punching directly. | No app server (uses public STUN) | Most NATs; fails only on dual symmetric NAT without TURN | **Medium–High** | **v0.3+** |
| **D. PAKE Mailbox / Relay Fallback (Magic Wormhole / Iroh style)** | Tiny stateless rendezvous server matches a short human word-code (`7-tiger-lamp`); direct P2P hole-punch attempted first, encrypted relay only if impossible. | Minimal stateless signaling (never reads payload) | **Yes — ~99% of networks incl. mobile 5G** | **High** | **v1.0 (Optional)** |

> **Recommendation:** Build **Option A** first with a clean `Transport` interface in Go so **Option B/C/D** can plug in later without rewriting the protocol, session engine, or chunker.

---

## 4. Product Goals & Non-Goals

### Goals (MVP — v0.1)
1. Establish a secure, password-gated, 1-to-1 connection between two devices using a code (`IP:Port` + one-time password + pinned TLS cert fingerprint).
2. Enforce a strict **2-device maximum** per session.
3. Transfer **text messages**, **images**, and **arbitrary large files** from Sender to Receiver.
4. Support **role swap (handoff)**: Sender can hand off sender role to Receiver; Receiver can send a request asking to become Sender.
5. Support **chunked (multipart) transfer** with upfront metadata & total chunk count.
6. Support **session-based rollback** (abort & clean up temp state) and **resume after failure** (skip already-verified chunks).
7. Ship as a clean, testable **Go CLI** in `core/` that serves as the reusable engine for future `web/` and `mobile/` frontends.

### Non-Goals (MVP — v0.1)
- Multi-device rooms or broadcasting (strictly 2 devices max).
- Hosting a cloud relay or central file-storage server.
- User accounts, login systems, or persistent contact lists.
- End-to-end NAT traversal across symmetric mobile CGNAT (deferred to v0.2+/v0.3+).
- GUI, web dashboard, or native mobile app (directories `web/` and `mobile/` stay reserved for v0.3+).
- Background daemon / always-on file server.

---

## 5. Target Users & Core User Stories

- **US-1 (Pair):** As a Host, I want to start a Knit session and receive a single shareable code (`IP:Port` + one-time password) so my peer can connect securely without creating an account.
- **US-2 (Authenticate & Lock):** As a Host, I want Knit to reject wrong passwords and block any 3rd device once my peer has connected.
- **US-3 (Send Text):** As a Sender, I want to send a short text message and see confirmation that the Receiver got it.
- **US-4 (Send File/Image):** As a Sender, I want to send a large file or image in chunks, showing total chunk count and live progress.
- **US-5 (Accept/Reject):** As a Receiver, I want to inspect incoming file metadata (name, size, chunk count) and accept or reject it before saving.
- **US-6 (Resume):** As a Sender/Receiver, if the connection drops halfway through a large file, I want to reconnect with the same session and resume from the last verified chunk instead of restarting from 0%.
- **US-7 (Rollback):** As either user, I want to cancel an active transfer and roll back any incomplete data so no corrupted files remain.
- **US-8 (Role Swap — Push):** As a Sender, I want to voluntarily hand off the Sender role to the Receiver.
- **US-9 (Role Swap — Request):** As a Receiver, I want to request the Sender role; the current Sender can approve or deny my request.

---

## 6. Release Roadmap (Summary)

- **v0.1 (MVP):** Direct `IP:Port` + password + pinned TLS code, Go CLI (`knit host` / `knit join`), text + chunked file/image transfer, resume, rollback, logical role swap.
- **v0.2 (Better Connectivity & UX):** UPnP/NAT-PMP + IPv6 detection, compact invite code encoding, QR generation in terminal, local transfer history, clipboard paste/copy helper, auto-reconnect retry loop.
- **v0.3 (Interfaces):** Local web UI (`web/`) served over localhost driving `core/`, drag-and-drop, inline image previews, folder streaming.
- **v0.4+ (Universal NAT Traversal & Mobile):** WebRTC/ICE or hole-punching transport plugin, optional stateless rendezvous, `mobile/` app sharing sheet integration.

---

## 7. Success Metrics (MVP)

- Successfully transfers a **1 GB file** between two machines over loopback and LAN with matching SHA-256 hash.
- Resumes a transfer interrupted at **~50%** with **0 bytes** of already-verified chunks re-transmitted.
- Cleanly deletes `.knitpart` and `.knitmeta` on explicit abort/rollback.
- Rejects a wrong password and rejects a 3rd simultaneous connection attempt 100% of the time.
- Completes bidirectional **role swap** (both voluntary handoff and receiver-requested swap) without dropping the TCP connection.
