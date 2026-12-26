# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

## [0.2.2] - 2026-12-26

### Fixed

- Auto-assign Android `device_class` (`android_economical` or
  `android_fgs`) on `POST /api/v1/enroll` via an optional validated hint
  (ADR-0006), display localized `device_class` labels in Android UI
  screens, attempt `/proc/stat`, `cpufreq`, and `/proc/loadavg`
  telemetry collection in `AndroidMetricsCollector` where kernel/SELinux
  policy permits, and show an explicit Android OS CPU restriction note in
  the WebUI, Desktop UI, and Android UI when blocked (#35).

## [0.2.1] - 2026-12-26

### Added

- Interactive CLI wizard in `scripts/install-vps.sh` with non-interactive
  flags (`--caddy-sslip`, `--caddy-domain`, `--tailscale-serve`,
  `--configure-firewall`, `--enroll-self`), automating Caddy HTTPS setup
  (public IP via `<ip>.sslip.io` or custom domain), safe active-UFW port
  rules, and secret-safe VPS self-enrollment with `device_class=server`
  (#34).

### Fixed

- Exclude auxiliary `linuxdeploy*.AppImage` tools from Linux desktop
  installer uploads in `.github/workflows/release.yml` (#34).

## [0.2.0] - 2026-12-26

### Added

- Repository skeleton: README pair (EN/pt-BR), project `AGENTS.md`,
  `docs/` with index, draft architecture, research notes, and status.
- `.gitignore`, `.gitattributes`, and a fictitious `.env.example`.
- Architecture decision records ADR-0001–ADR-0004 deciding transport,
  stack, enrollment, and storage (D1–D4), plus ADR-0005 deciding
  Linux/Windows Tauri v2 desktop and Android Kotlin/Compose client app
  architecture and service boundaries (D5, D7, #29).
- Project license: Apache-2.0 (`LICENSE`), linked from both READMEs.
- Device state, timeline events, per-class contact timers, and the
  read API frozen in `docs/CONTRACT.md` (#6).
- Tiered retention, metric rollups, hourly cleanup, and `backup` /
  `restore` commands for the server database (#7).
- Contact-state derivation, timeline events, fleet-outage
  correlation, and the frozen read API endpoints (#8).
- Alert rules engine with incident store (ack/snooze/silence),
  anti-noise transitions, and a notification outbox (#10).
- Notification channels (Telegram, SMTP relay, webhook) with
  HMAC/SSRF-guarded webhooks, retry backoff, and channel health (#11).
- Scheduled daily/weekly reports and external dead-man switch (#12).
- Dashboard authentication: Argon2id accounts, server-side sessions,
  login throttling, and password rotation; bearer token kept for
  API/scripts (#13).
- Embedded web dashboard GUI served from the Go binary (light/dark/system
  themes, customizable accent colors, EN/pt-BR locale, device selector
  with status dots, fleet/device overview, interactive SVG metric charts,
  timeline, incident inbox with ack/snooze/silence, alert rules CRUD,
  QR device enrollment, and settings workspace) plus `GET /api/v1/auth/status` (#4).
- Web dashboard refinement: pure achromatic neutral light/dark surfaces,
  dashboard polling unified with `report_interval_seconds`, semantic
  link navigation with URL query state, accessibility and `Intl`
  formatting pass, and backend handoff documentation in `docs/GUI_CHANGES.md` (#16).
- Official CoreView logo registered in `assets/logo.jpeg`, shown in
  both READMEs and used as the web dashboard favicon (#26).
- Release packaging: per-platform release archives (linux/amd64,
  linux/arm64, windows/amd64) for server+agent built by
  `scripts/release.sh` with SHA-256 checksums and optional detached
  GPG signatures, a sandboxed systemd unit + env example for the
  server, a server-only Docker image and Compose file, CI checks,
  and install/deployment documentation (`docs/DEPLOYMENT.md`) (#14).
- Agent service install: `coreview-agent service install|uninstall|status`
  registers the agent as a systemd service on Linux (system unit by
  default, `-user` for a per-user unit, sandboxed with
  `ProtectSystem=strict`/`PrivateTmp`) and as an automatic
  delayed-start Windows Service managed by the SCM (logs to
  `agent.log` in the data directory); install and uninstall are
  idempotent (#9).
- Server-enforced read-only `viewer` session scope (`"scope": "viewer"`
  on `POST /api/v1/auth/login` returning an opaque bearer token with
  30-day absolute / 7-day idle TTL) plus `GET /api/v1/viewer/config`,
  granting read access to monitoring routes while enforcing `403` on
  all administrative and mutation endpoints (#28).
- Desktop companion app (`apps/desktop/`, Tauri v2 for Linux and
  Windows) featuring system tray integration, OS credential-store
  persistence for `viewer` tokens, secret-safe local `coreview-agent`
  enrollment (`-code-file`) and boot-time service management, and a
  read-only fleet/device monitoring dashboard (#30).
- Android companion app (`android/`, Kotlin + Jetpack Compose):
  `WorkManager` periodic boot-persistent background telemetry with
  opt-in Foreground Service mode, Keystore-encrypted Ed25519 device
  identity, bounded offline spool, CameraX/ZXing QR enrollment, and a
  read-only `viewer` monitoring dashboard (#15).
- Device profile assignment (`PUT /api/v1/admin/devices/{id}/class` and
  profile selector in WebUI Settings → Devices) supporting
  `notebook_desktop`, `server`, `android_economical`, and `android_fgs`
  timer profiles (#31).
- Full English and Brazilian Portuguese (`en` / `pt-BR`) localization
  across the Android Jetpack Compose UI (#15).
- Release workflow expansion (`.github/workflows/release.yml`): Linux
  (`.deb`, `.AppImage`) and Windows (`.msi`, NSIS `.exe`) desktop
  installers bundling `coreview-agent` as a sidecar, plus Android APK
  release artifacts with optional release signing and SHA-256
  checksums (#32).
- Automated Linux VPS installer script (`scripts/install-vps.sh`),
  bundled inside Linux release archives and published as a standalone
  release asset with SHA-256 verification, automatic token generation,
  optional TLS-proxy/Tailscale flags, and backup-safe upgrades (#33).

### Fixed

- Dashboard data freshness: reports and timeline are now fetched
  newest-first (new `order` parameter on the timeline endpoint) so
  charts and recent panels show the requested window instead of its
  oldest slice; stale refresh responses are discarded and forced
  refreshes coalesced (#17).
- Dashboard interaction bugs: unscannable enrollment QR codes
  (reversed format bits, skipped alignment patterns), keyboard focus
  destroyed by polls, deep-link URL state clobbering, skip-link hash
  hijack, enrollment dialog reopening after close, wrong-password
  logout bounce, missing fetch timeout, and leaked chart listeners
  (#18).
- Dashboard hardening: CSRF header now enforced on logout and
  password change, embedded directory listings rejected, CSP present
  on all dashboard responses with `style-src-attr` split,
  `X-Frame-Options: DENY`, enrollment codes cleared from the closed
  dialog DOM, and chart colors validated before interpolation (#19).
- Dashboard password policy updated to require 8–256 characters with
  uppercase, lowercase, digit, and special character requirements in
  both server auth and embedded UI (#20).
- Full-project security, correctness, and stability fixes across notify
  channels (URL redaction, webhook SSRF pinning, SMTP injection/TLS/context
  handling, retry caps and `RetryAfter` floor), server/CLI/backup
  (strict JSON decoding, ingest signature-before-quota ordering, graceful
  shutdown task tracking, immutable backup validation), SQLite store
  (fixed-width UTC timestamps, open timeline gaps, expired maintenance
  re-evaluation, aligned retention purge, session cleanup, incident
  guards), alert evaluation & reports (restart-grace incident hold,
  hysteresis/keep-firing edge cases, stale-metric guard, dead-man DB
  error handling, continuous healthy weekly availability), collector &
  agent (Linux guest CPU math, Windows `NtQuerySystemInformation` boot ID,
  strict key loading, poison-pill spool drop, atomic low-water spool
  compaction), and embedded WebUI lifecycle stability (#21, #22, #23, #24).
- Agent service & packaging polish: `service install -user` now defaults
  `-data-dir` to the per-user config directory, reinstalling a running
  service restarts it on Linux and Windows, Windows `service status`
  queries the SCM without requiring elevation, Windows service `agent.log`
  rotates at 5 MiB, Windows agent secret storage restricts directory/file
  ACLs, systemd server install instructions set `coreview:coreview`
  ownership on `/var/lib/coreview`, and `scripts/release.sh` checksums
  only the built `$VERSION` archives (#27).
