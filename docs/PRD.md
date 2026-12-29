# Knit — Product Requirements Document (PRD)

**Status:** Current (Browser-Only Production Architecture)  
**Product:** Knit (`webui/` on Vercel + `core/` Go signaling & E2E relay server on Render)  
**Core Principle:** Zero downloads, zero accounts, zero cloud file storage, strictly 2 devices per room.

---

## 1. Vision & Problem Statement

Sharing files, photos, and quick notes between two devices usually forces users to:
- Upload through a third-party cloud service (account friction, privacy concerns, size caps), or
- Install a native app on both devices (bad UX for quick one-off shares, especially between phones and laptops).

**Knit** lets any two people share files, photos, and notes **directly in their browser** with nothing to install. Open the site, create a one-time 7-character code (or scan a QR code), and start sharing immediately — on phones, tablets, or laptops, on Wi-Fi, hotspot, or mobile data.

---

## 2. How the Product Idea Evolved

Knit started as a local **Go CLI (`IP:Port` + TLS 1.3 + QUIC)** engine and evolved through real-world testing into a **browser-only WebRTC app**:

- **v0.1 (Direct CLI):** Proved the 2-device lock, 5-attempt lockout, logical role swap, and chunked transfer design.
- **v0.2 (NAT Traversal & Short Codes):** Replaced long `knit://host:port#token.fp` links with 7-character ASCII codes and added IPv6/UPnP/STUN/QR support.
- **v0.3 (Local Web UI & Single Binary):** Built a Next.js 16 UI (`webui/`), embedded it inside a single Go binary, and added a LAN QR phone-browser mode.
- **v1.0 Pivot (Browser-Only):** Testing on real hotspots & phones exposed friction with downloads, WSL2 NAT, and mobile browser limitations (browsers cannot speak raw QUIC/UDP). Moving to a **hosted Go WebSocket signaling server (`Render`) + Next.js static UI (`Vercel`) + WebRTC DataChannel with E2E encrypted relay fallback** solved all of those at once: **zero downloads, works on every phone and desktop browser, works across any network.**

---

## 3. Product Goals & Non-Goals

### Goals
1. **Zero-install browser experience:** Any two modern browsers (iOS Safari, Android Chrome, desktop Chrome/Brave/Firefox/Edge/Safari) can pair and share immediately.
2. **Strict 2-device maximum:** Once the second device joins, the room locks and rejects any 3rd device (`ROOM_FULL`).
3. **One-time code & QR pairing:** 7-character printable ASCII code with automatic `#fragment` QR auto-join, 5-attempt per-IP lockout, and automatic room TTL expiration (`15m`).
4. **Private & encrypted transfers:** Direct **WebRTC DataChannel** (DTLS/SCTP) first; automatic fallback to an **end-to-end encrypted WebSocket relay** (ECDH P-256 + HKDF-SHA256 + AES-256-GCM) when strict NAT/5G blocks P2P.
5. **No persistence:** No user accounts, no database, no files stored on the server.
6. **Two-way turn-taking:** Only one device sends at a time (`SENDER`/`RECEIVER`), with one-click handoff or request over the same live connection.
7. **Calm, minimal UI:** Clear Start/Join slider, plain-language copy, zero technical jargon or terminal commands shown to end users.

### Non-Goals
- Multi-device rooms, group chat, or broadcasting (strictly 2 devices max).
- Cloud file storage, link hosting, or persistent transfer history on the server.
- User accounts, logins, or contact lists.
- Shipping desktop/CLI release binaries or native mobile apps (superseded by the browser-only model).

---

## 4. Target Users & Core User Stories

- **US-1 (Create a Room):** As a sender, I want to click **Create Code** and get a short 7-character code and QR code to share without signing up.
- **US-2 (Join Easily):** As a receiver on a phone or laptop, I want to scan the QR code or enter the code in the **Join Session** tab and pair immediately.
- **US-3 (Private & Locked):** As either user, I want wrong guesses locked out and any 3rd device blocked automatically.
- **US-4 (Send Text):** As the sender, I want to send links or short notes right alongside files and see delivery confirmation.
- **US-5 (Send Files & Photos):** As the sender, I want to pick or drop files/photos and watch live chunk progress and speed.
- **US-6 (Consent & Preview):** As the receiver, I want to accept/decline incoming files (or enable auto-accept), preview photos inline, and save with one click.
- **US-7 (Swap Turns):** As the sender, I want to hand over sending (`Let Them Send ⇄`), and as the receiver, I want to request a turn (`Ask to Send ⇄`) without reconnecting.
- **US-8 (Works Everywhere):** As a mobile or desktop user on any network (Wi-Fi, hotspot, 5G), I want pairing and transfers to succeed even when direct P2P is blocked.

---

## 5. UX Principles

- **Exact Knit aesthetic:** Dark `#070807` surface, `#23f670` signal green, monospace eyebrows, crisp borders, looping globe hero video, and full landing flow (`Hero`, `StatsStrip`, `Features`, `HowToUse`, `AboutSection`, `FaqSection`, `CtaFooter`).
- **One choice at a time:** `/connect` uses an animated **Start Session | Join Session** slider that conditionally renders only one focused card.
- **Plain language:** Minimal technical detail — show `Online` / `Offline` and `Direct` / `Encrypted` instead of internal stack terms.
- **Privacy-browser friendly:** Connectivity probe uses WebSocket directly so Brave Shields and adblockers do not block status detection.

---

## 6. Future Ideas (Optional)

- Optional managed **TURN** credentials (`TURN_URLS` / `TURN_USERNAME` / `TURN_CREDENTIAL`) for higher direct-relay throughput on strict corporate/5G networks.
- Resume/retry support across temporary network drops using IndexedDB or chunk bitmaps.
- Folder transfer (stream zip in browser via Web Streams).
- Passphrase-optional or friendly word-code mode for easier voice sharing.
