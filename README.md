<p align="center">
  <img src="assets/logo.jpeg" width="160" alt="CoreView logo">
</p>

<h1 align="center">CoreView</h1>

<p align="center">
  A lightweight, self-hosted dashboard to monitor servers, notebooks, and phones.
</p>

<p align="center">
  <a href="./README.md">English</a> | <a href="README.pt-BR.md">Português</a>
</p>

> ⚠️ In active development. The server API, embedded web dashboard GUI, and Linux/Windows agent exist and are tested. See `docs/ARCHITECTURE.md` and `docs/RESEARCH.md`.

## About

CoreView is a small, modular, self-hosted monitoring system. A lightweight agent on each device reports its state to a central server. Alerts and periodic reports will be sent by email or Telegram.

The goal is a tool that anyone can self-host on a home server, a local machine, or a small VPS, without being tied to one specific setup.

## Features

Implemented in the base:

- Enroll devices with a one-time pairing code and a per-device Ed25519 key.
- Receive signed reports from each agent over HTTPS.
- Report every 1 second by default; the interval is a server setting the agent honors.
- Store reports in a single SQLite file (WAL mode).
- Revoke a device instantly from the admin API.
- Evaluate alert rules, track incidents (ack/snooze/silence), and deliver notifications via Telegram, SMTP relay, or webhook.
- Generate daily digests and weekly summaries, and ping an optional external dead-man watchdog.
- Log in to the dashboard with an account password (Argon2id + server-side sessions); the admin token still serves API/scripts.
- Use the embedded web dashboard GUI (light/dark/system themes, customizable accent colors, English/Portuguese UI, device selector with active status dots, interactive SVG metric charts, timeline, incident inbox, alert rules editor, QR device enrollment, and settings).
- Run the Tauri v2 desktop companion app (`apps/desktop/`) on Linux and Windows with system tray support, local `coreview-agent` enrollment and boot-time service management, and a read-only viewer dashboard (released as `.deb`, `.AppImage`, `.msi`, and NSIS installers bundling `coreview-agent` as a sidecar).
- Use the Android Kotlin/Compose app (`android/`, `#15`, `en`/`pt-BR` UI) with WorkManager periodic background telemetry (opt-in Foreground Service), Keystore-protected Ed25519 identity, QR enrollment, and a read-only viewer dashboard; assign Android device profiles (`android_economical` / `android_fgs`) in Web Admin **Settings → Devices**.

Still planned:

- Multi-day OEM gap validation on physical Android devices (`#15`).
- GPG/Authenticode/Android release signing keys configured by the maintainer.

## Requirements

- Go 1.27 or higher, only to build from source (release archives need no toolchain).
- Linux or Windows for the server and the agent. macOS and iOS are not supported.
- A server machine or VPS to host CoreView. The server must be reachable from the agents, for example on the LAN or through a VPN such as Tailscale.

## Installation

### From a release archive or VPS installer (recommended on Linux)

On a Linux VPS, run the interactive CLI installer from the
[latest release](https://github.com/Leandro-74/CoreView/releases) after
verifying its checksum in `SHA256SUMS`. It guides access setup (Public
IP + automatic HTTPS via Caddy/`sslip.io`, custom domain, Tailscale
Serve, existing reverse proxy, loopback, or direct HTTP), optional UFW
rules, and automatic VPS agent enrollment (`device_class=server`);
re-running it backs up SQLite and upgrades safely:

```bash
curl -fsSLO https://github.com/Leandro-74/CoreView/releases/latest/download/install-vps.sh
curl -fsSLO https://github.com/Leandro-74/CoreView/releases/latest/download/SHA256SUMS
grep 'install-vps.sh' SHA256SUMS | sha256sum -c -
chmod +x install-vps.sh
sudo ./install-vps.sh
```

For unattended runs, pass flags such as `--non-interactive`,
`--caddy-sslip`, `--caddy-domain <host>`, `--tailscale-serve`,
`--configure-firewall`, and `--enroll-self`.

Or download the archive for your OS/architecture plus `SHA256SUMS`,
verify, unpack, and run `./install-vps.sh` (or install manually):

```bash
sha256sum -c SHA256SUMS
tar xzf coreview-vX.Y.Z-linux-amd64.tar.gz
cd coreview-vX.Y.Z-linux-amd64
./coreview version        # sanity check: prints the release version
```

Manual systemd installation (the archive bundles `install-vps.sh`, the
unit file, and an env example):

```bash
id coreview >/dev/null 2>&1 || sudo useradd --system --home /var/lib/coreview coreview
sudo install -m 0750 -o coreview -g coreview -d /var/lib/coreview
sudo install -m 0755 -d /etc/coreview
sudo install -m 0755 coreview coreview-agent /usr/local/bin/
sudo install -m 0644 coreview.service /etc/systemd/system/
sudo install -m 0600 server.env.example /etc/coreview/server.env
sudoedit /etc/coreview/server.env   # set COREVIEW_ADMIN_TOKEN
sudo systemctl daemon-reload && sudo systemctl enable --now coreview
```

Then open `http://127.0.0.1:8080` locally or via an SSH tunnel for
first-run setup. On each device, enroll the agent and install its
service (see [Options](#options)); on Windows, download the
windows/amd64 archive, verify checksums, enroll, and run
`coreview-agent.exe service install` from an elevated prompt.
Docker Compose deployment, TLS, upgrades, and signature
verification: see [docs/DEPLOYMENT.md](docs/DEPLOYMENT.md).

### From source

Clone the repository, then build both binaries:

```bash
git clone <repository-url>
cd CoreView
CGO_ENABLED=0 go build -o bin/coreview ./cmd/coreview
CGO_ENABLED=0 go build -o bin/coreview-agent ./cmd/coreview-agent
```

## Usage

Start the server. It listens on loopback by default and requires an admin token from the environment:

```bash
COREVIEW_ADMIN_TOKEN='choose-a-long-random-token' ./bin/coreview serve -listen 127.0.0.1:8080 -data-dir data
```

Create a one-time pairing code from the web dashboard (`+ Add device`) or with the admin API. The code is shown only once:

```bash
curl -X POST -H "Authorization: Bearer $COREVIEW_ADMIN_TOKEN" http://127.0.0.1:8080/api/v1/admin/enrollments
```

Run this command on each device to enroll and start reporting:

```bash
COREVIEW_ENROLL_CODE='<one-time-code>' ./bin/coreview-agent enroll -server http://127.0.0.1:8080
./bin/coreview-agent run
```

### First run

1. Start the server with a strong `COREVIEW_ADMIN_TOKEN`.
2. Open `http://127.0.0.1:8080/` in your browser and create the initial administrator account.
3. Click **Add device** in the dashboard to generate a QR code / one-time pairing code (or call the admin API above).
4. Run `enroll` and `run` on each device, passing the code through `COREVIEW_ENROLL_CODE`. It reports every second by default.
5. Adjust the report interval, alert rules, scheduled reports, theme, and accent color in the dashboard **Settings** (or via `PUT /api/v1/admin/settings`).

### Backup and restore

```bash
./bin/coreview backup -data-dir data -out data/backup.db
./bin/coreview restore -data-dir data -in data/backup.db  # stop the server first
```

Backup is a consistent `VACUUM INTO` copy (never a naive copy of the live WAL database); restore validates integrity before replacing `coreview.db`. While serving, the server also runs retention hourly: raw reports 7 days, 5-minute rollups 90 days, hourly rollups 24 months.

### Read API

All endpoints below require the admin token and expose derived state (see `docs/CONTRACT.md`):

- `GET /api/v1/devices` — devices with contact state, cause, and last-seen (`?state=`, `?limit=`, `?offset=`)
- `GET /api/v1/devices/{id}` — device state plus latest report
- `GET /api/v1/devices/{id}/reports` — raw report history (`since`, `until`, `order`, `limit`, `offset`)
- `GET /api/v1/devices/{id}/timeline` — derived and stored timeline events

### Notifications

Channels are configured only by environment variables (secrets never enter the database or logs; see `.env.example` for the full list):

```bash
export COREVIEW_TELEGRAM_BOT_TOKEN=...
export COREVIEW_TELEGRAM_CHAT_ID=...
export COREVIEW_SMTP_HOST=smtp.example.com
export COREVIEW_SMTP_FROM=coreview@example.com
export COREVIEW_SMTP_TO=ops@example.com
export COREVIEW_WEBHOOK_URL=https://hooks.example.com/coreview
export COREVIEW_WEBHOOK_SECRET=...
```

SMTP is client-only to your external relay (STARTTLS expected). Webhooks carry an HMAC signature and a stable event ID, and private/loopback targets are blocked unless `COREVIEW_WEBHOOK_ALLOW_PRIVATE=1` for a trusted LAN receiver. Delivery retries with backoff; check health at `GET /api/v1/notify/channels` or probe a channel with `POST /api/v1/notify/channels/{type}/test`.

### Reports and dead-man switch

Enable scheduled reports with `PUT /api/v1/admin/report-settings` (`enabled`, IANA `timezone`, `daily_hour`, `weekly_weekday` 1=Mon..7=Sun, `weekly_hour`). Due digests are queued through the same outbox/channels as HTML+text; maintenance-suppressed incidents are excluded. For the external dead-man watchdog set (env only; the URL holds a secret token and is never logged):

```bash
export COREVIEW_DEADMAN_URL=https://hc-ping.example/<token>
export COREVIEW_DEADMAN_INTERVAL_MINUTES=60
```

### Dashboard authentication

Browser accounts are separate from agent credentials and from the bearer admin token (which remains the API/scripts credential):

- First run only: `POST /api/v1/auth/setup` with `{"username":"...","password":"..."}` (password of 8–256 runes with uppercase, lowercase, digit, and special character) creates the first account and a session cookie; later calls get `409`.
- `POST /api/v1/auth/login`, `POST /api/v1/auth/logout`, `GET /api/v1/auth/me`, and `POST /api/v1/auth/password` (verifies the current password and rotates all other sessions, including client viewer tokens).
- Client apps can request a read-only `viewer` session (`"scope": "viewer"` on `POST /api/v1/auth/login`), receiving an opaque bearer token (30-day absolute / 7-day idle) that can read devices, reports, timeline, incidents, and `GET /api/v1/viewer/config` while receiving `403` on all administrative and mutation routes.
- Browser sessions are server-side (only token hashes stored), 7-day absolute / 24-hour idle expiry, `HttpOnly` + `SameSite=Lax` cookies; `Secure` is set under TLS, with `COREVIEW_COOKIE_SECURE=1`, or from `X-Forwarded-Proto` when `COREVIEW_TRUST_FORWARDED_PROTO=1` behind your own proxy.
- Browser mutations must send the `X-CoreView-Request: 1` header (CSRF defense); bearer-token requests are exempt.
- Login is throttled per IP and per account with generic errors. Agent enrollment/ingest (Ed25519) is unchanged.

### Options

- **Server `-listen`**: listen address. Plaintext HTTP outside loopback is refused unless TLS certificates are configured or `COREVIEW_ALLOW_PLAINTEXT_HTTP=1` is set explicitly, for example behind a TLS reverse proxy.
- **Server `-data-dir`**: directory holding the SQLite database.
- **Server `-tls-cert-file` / `-tls-key-file`**: serve HTTPS directly.
- **Agent `-server`**: server base URL. Stored at enrollment; `-data-dir` changes where the device key and offline spool live.
- **Agent `-interval-seconds`**: pin a local interval; `0` follows the server setting.
- **Agent `service install|uninstall|status`**: install the agent as a boot-time service (systemd on Linux — system unit by default, `-user` for a per-user unit; Windows Service on Windows, automatic delayed start). Enroll first with the same `-data-dir` the service will use (defaults: `/var/lib/coreview-agent` for Linux system units, `~/.config/coreview-agent` for `-user`, `C:\ProgramData\CoreView\Agent` on Windows); install/uninstall are idempotent (reinstalling restarts a running service so new options apply), `service status` on Windows works without elevation, and Windows service mode rotates `agent.log` at 5 MiB. The Linux system unit is sandboxed (`ProtectSystem=strict`, `ProtectHome=true`, `PrivateTmp=true`): keep the binary and data directory out of `/tmp` and `/home`, or use `-user`.

## Project structure

```
CoreView/
├── android/              # Kotlin/Compose Android app (WorkManager agent, QR enroll, read-only dashboard)
├── apps/desktop/         # Tauri v2 companion app (Linux/Windows tray, service control, read-only dashboard)
├── cmd/coreview/         # server binary (API and embedded web dashboard)
├── cmd/coreview-agent/   # agent binary (Linux/Windows)
├── internal/protocol/    # wire types and Ed25519 signing
├── internal/store/       # SQLite storage (WAL, single writer)
├── internal/server/      # HTTP API: enroll, ingest, admin settings
├── internal/agent/       # enrollment, reporting loop, offline spool
├── internal/collector/   # host metrics (CPU, memory, disk, network, uptime)
├── docs/                 # architecture, status, and research notes
└── README.md             # this file
```

## How it works

Each device runs a small agent. The agent connects outward to the CoreView server, so it works behind home routers and firewalls. At enrollment the agent generates its own Ed25519 key pair; the private key never leaves the device. Every report is signed with that key, and the server rejects reports with invalid signatures, duplicates, or from revoked devices.

The agent reports every second by default, following the server-side interval setting. If the server is unreachable, reports are buffered in a bounded local spool and sent when connectivity returns. The server stores the last known state of each device. When reports stop, the honest state is "unresponsive since HH:MM": from the server side, powered off, no network, suspended, and agent stopped look the same live. Detailed design decisions are tracked in `docs/ARCHITECTURE.md` and `docs/RESEARCH.md`.

## Contributing

Found a bug or have an idea? Open an issue on [GitHub Issues](https://github.com/Leandro-74/CoreView/issues). See `docs/STATUS.md` for current verification status and next steps.

## License

Licensed under the Apache License, Version 2.0. See [LICENSE](LICENSE) for the full text.
