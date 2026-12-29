# Knit

Private **1-to-1** sharing for files, photos, and quick notes — straight in your browser with no downloads, no accounts, and no cloud storage.

Knit pairs **exactly two devices** using a one-time 7-character code or QR scan. Files flow directly browser-to-browser via **WebRTC DataChannel**, with an automatic **end-to-end encrypted WebSocket relay** fallback (ECDH P-256 + AES-256-GCM) when strict networks block direct connections.

---

## Features

- **Zero installs** — works in any modern phone or desktop browser (iOS, Android, macOS, Windows, Linux).
- **Strictly 2 devices max** — once the second device joins, the room locks automatically.
- **One-time code & QR pairing** — 7-character printable ASCII code with 5-attempt lockout and automatic room expiration.
- **Direct & encrypted** — WebRTC P2P first, seamless AES-256-GCM encrypted relay fallback if needed.
- **Two-way turns** — hand over or request sending anytime without reconnecting.
- **Files, photos & quick notes** — live transfer progress, inline image previews, one-tap download, and instant text messages.
- **Zero external Go dependencies** — pure Go standard library signaling/relay server.

---

## Project Layout

```text
Knit/
├── core/
│   ├── cmd/server/         # Deployable WebSocket signaling & E2E relay server
│   ├── internal/
│   │   ├── auth/           # 7-character code generator & validation
│   │   ├── qr/             # Pure-Go SVG QR code generator
│   │   └── signal/         # RFC 6455 WebSocket server, room matchmaking, lockout & relay
│   └── Dockerfile          # Minimal container image (Render / Railway / VPS)
├── webui/                  # Next.js 16 + React 19 + Tailwind v4 frontend (managed with Bun)
├── render.yaml             # Render Blueprint config for core/
├── Makefile                # Local dev, build, test, and check shortcuts
└── LICENSE                 # MIT License
```

---

## Local Development

**Prerequisites:** Go `1.22+` and Bun `1.x`.

```bash
# Install frontend dependencies
cd webui && bun install

# Terminal 1 — Go signaling & relay server (http://127.0.0.1:8080)
make dev-backend
# or: cd core && go run ./cmd/server

# Terminal 2 — Next.js UI (http://localhost:3000)
make dev-frontend
# or: cd webui && bun run dev
```

Open `http://localhost:3000/connect` in two browser tabs to test pairing and transfers.

---

## Deployment

### Backend (`core/`) → Render
- Deploy with [render.yaml](render.yaml) (or a Docker Web Service with Root Directory `core`).
- Health check path: `/health`
- Environment variables:
  - `PORT` = `8080`
  - `ENABLE_RELAY` = `true`
  - `ROOM_TTL` = `15m`
  - `ALLOWED_ORIGINS` = `https://your-app.vercel.app` *(exact origin, comma-separated for multiple)*
  - *(Optional TURN)* `TURN_URLS`, `TURN_USERNAME`, `TURN_CREDENTIAL`

### Frontend (`webui/`) → Vercel
- Root Directory: `webui`
- Environment variable: `NEXT_PUBLIC_SIGNAL_URL` = `https://your-render-service.onrender.com`

---

## Checks

```bash
make check         # Run all backend & frontend checks (fmt, vet, test, build, tsc, lint)
make test          # Run Go tests with race detector
make clean         # Remove build artifacts
```

---

## License

Released under the [MIT License](LICENSE).
