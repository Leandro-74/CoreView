# Status

## Current state

Base implementation exists and is verified on Arch Linux and (runtime
test, 2026-12-26) on the maintainer's Windows notebook: a Go server
API (enrollment, signed ingest, settings, revocation) with an embedded
web dashboard GUI (`internal/webui/`, #4) and a Linux/Windows agent.
Decisions D1–D5 and D7 are accepted in `docs/adr/` (ADR-0001 transport,
ADR-0002 stack, ADR-0003 enrollment, ADR-0004 storage, ADR-0005 client
apps and service architecture); D6 remains open. The P1 contract (#6) is
frozen in `docs/CONTRACT.md` (contact/cause/evidence axes, hybrid
events, per-class timers, read API shapes; agent probes deferred from
the MVP). Tiered retention, metric rollups, hourly cleanup, and
backup/restore commands are implemented (#7). Contact-state derivation,
timeline events, fleet correlation, and the read API implementing
`docs/CONTRACT.md` are in place (#8). The alert rules engine, incident
store, and notification outbox are implemented (#10), and notification
delivery via Telegram/SMTP/webhook channels (env-configured) is
implemented (#11). Scheduled daily/weekly reports and an external
dead-man switch are implemented (#12). Dashboard authentication (Argon2id
accounts + server-side sessions; bearer kept for API/scripts) is
implemented (#13), with `GET /api/v1/auth/status`, the embedded web
dashboard GUI covering G1–G4 (#4, refined #16–#19), server-enforced
read-only `viewer` sessions (`scope: "viewer"`, `GET /api/v1/viewer/config`)
for client apps (#28), and `PUT /api/v1/admin/devices/{id}/class` +
WebUI device profile assignment (#31).

Phases 1 (#27–#29), 2 (#30), 3 (`android/`, #15 implementation), and
profile/packaging polish (#31, #32) have landed on `main`:
- `#20`–`#24`: Password policy (8–256 chars with upper/lower/digit/special),
  security hardening, store timestamp ordering, alert evaluation,
  collector/agent spool hardening, and WebUI lifecycle fixes.
- `#27`: `coreview-agent service install -user` defaults `-data-dir` to
  the per-user config directory; reinstalling a running service restarts
  it on Linux and Windows; Windows `service status` queries the SCM with
  read-only access (no elevation needed); Windows service `agent.log`
  rotates at 5 MiB; Windows agent secret storage tightens directory/file
  ACLs; systemd server install docs set `coreview:coreview` ownership on
  `/var/lib/coreview`; `scripts/release.sh` checksums only the built
  `$VERSION` archives.
- `#28`: Server-enforced `viewer` session scope (`POST /api/v1/auth/login`
  with `"scope": "viewer"`, opaque bearer token, `GET /api/v1/viewer/config`,
  `403` on all admin/mutation endpoints).
- `#29`: ADR-0005 (`docs/adr/0005-client-apps-and-service-architecture.md`)
  deciding D5 and D7.
- `#30`: Tauri v2 desktop companion app (`apps/desktop/`) for Linux and
  Windows with system tray, OS keyring + fallback token storage,
  secret-safe `coreview-agent` enrollment (`-code-file`) and boot-time
  service control, and a read-only fleet/device monitoring dashboard.
- `#15` (code landed, issue open pending field testing): Native Kotlin +
  Jetpack Compose Android app (`android/`) with `WorkManager` periodic
  background collection (`BOOT_COMPLETED` / `MY_PACKAGE_REPLACED`),
  opt-in `CoreViewForegroundService` (`dataSync`), `AndroidKeyStore`
  AES-256-GCM encryption, bounded offline spool, CameraX/ZXing QR
  enrollment, `en`/`pt-BR` localization, and a read-only `viewer`
  monitoring dashboard.
- `#31`: `PUT /api/v1/admin/devices/{id}/class` and WebUI Settings →
  Devices selector for `notebook_desktop`, `server`, `android_economical`,
  and `android_fgs`.
- `#32`: Extended `.github/workflows/release.yml` to build Linux
  (`.deb`/`.AppImage`) and Windows (`.msi`/NSIS) desktop installers
  bundling `coreview-agent` as a sidecar (`tauri.release.conf.json`),
  plus Android APK release artifacts with optional keystore signing.
- `#33`: Added `scripts/install-vps.sh` (bundled in Linux release
  archives and published as a standalone release asset covered by
  `SHA256SUMS`) to automate systemd installation and backup-safe
  upgrades on Linux VPS hosts, bumped package versions to `0.2.0`,
  cut `CHANGELOG.md` `0.2.0`, and published release `v0.2.0`.
- `#34`: Upgraded `scripts/install-vps.sh` with a styled interactive CLI
  wizard (plus matching non-interactive flags `--caddy-sslip`,
  `--caddy-domain`, `--tailscale-serve`, `--configure-firewall`,
  `--enroll-self`) automating Caddy HTTPS, active-UFW rules, and
  secret-safe VPS self-enrollment (`device_class=server`), filtered
  auxiliary `linuxdeploy*.AppImage` assets out of `.github/workflows/release.yml`,
  and published `v0.2.1`.

The project is licensed under Apache-2.0. macOS and iOS are out of scope
(maintainer decision). The project is published at
https://github.com/Leandro-74/CoreView (public, `main` pushed). The
current system for this session is Arch Linux.

## Verification

| System | Commit | Checks run | Result |
| --- | --- | --- | --- |
| Arch Linux + GitHub Actions (Linux, Windows, Android) | #34 / `v0.2.1` (`d21db7a`, tag `v0.2.1`, 2026-12-26) | Local Arch Linux: `bash -n` on `scripts/{install-vps,release}.sh`, `scripts/release.sh v0.2.1` archive + `sha256sum -c SHA256SUMS`, `install-vps.sh` `--help` / `--dry-run` / `--interactive --dry-run` piped wizard tests (`--caddy-sslip`, `--caddy-domain`, `--tailscale-serve`) / invalid-arg rejection, YAML parse on `.github/workflows/release.yml`, `cargo test --manifest-path apps/desktop/src-tauri/Cargo.toml` (5/5), `cargo check`, `go vet ./...`, `GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go vet ./...`, `GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build ./...`, `go test -race -count=1 ./...`; GitHub Actions CI run `52007617888` (`check` `1m5s`, `desktop (ubuntu-latest)` `58s`, `desktop (windows-latest)` `1m32s`, `android` `1m35s`); GitHub Actions Release run `52007830688` (`artifacts` `1m7s`, `docker` `46s`, `desktop (ubuntu-latest)` `6m28s`, `desktop (windows-latest)` `6m36s`, `android` `1m12s`) | Pass on Arch Linux, all 4 CI jobs, and all 5 `v0.2.1` Release jobs (13 clean published assets on `v0.2.1` plus `ghcr.io/leandro-74/coreview-server:v0.2.1`; binaries/APK unsigned pending maintainer signing keys). Remaining unverified on physical target hardware: live `install-vps.sh` execution on a VPS, live Windows desktop/installer & post-#27 SCM/ACL runtime checks on the Windows notebook, and physical Android device boot/QR tests plus multi-day OEM gap measurements (#15) |
| Arch Linux + GitHub Actions (Linux, Windows, Android) | #33 / `v0.2.0` (`a4531d3`, tag `v0.2.0`, 2026-12-26) | Local Arch Linux + CI run `52003362611` + Release run `52003617032` | Pass |
| Arch Linux + GitHub Actions (Linux, Windows, Android) | #31, Android `pt-BR`, #32 (`8646918`, 2026-12-26) | Local Arch Linux + GitHub Actions run `52001973172` (all 4 CI jobs) | Pass |
| Arch Linux + GitHub Actions (Linux, Windows, Android) | Phase 3 (#15 implementation) (`5c9dbc0`, 2026-12-26) | Local Go/Rust/JS checks + GitHub Actions run `51994191408` (all 4 jobs) | Pass |
| Arch Linux + GitHub Actions (Linux & Windows) | Phase 2 (#30) (`0943a46`, 2026-12-26) | Local Go/Rust/JS checks + GitHub Actions run `51991426676` | Pass |
| Arch Linux | Phase 1 (#27, #28, #29) (`d98a6fe`, 2026-12-26) | `go vet`, Windows cross-vet/build, `go test -race -count=1 ./...`, `bash -n scripts/release.sh`; CI green | Pass |
| Arch Linux | official logo (#26) (2026-12-26) | `go test -count=1 ./internal/webui/` | Pass |
| Arch Linux + Windows notebook + Linux ARM64 VPS + GitHub Actions | release packaging (#14) (2026-12-26) | `scripts/release.sh v0.1.0` matrix, `sha256sum -c`, linux/amd64 + linux/arm64 smoke, tag `v0.1.0` assets + GHCR | Pass (unsigned: no GPG key configured yet) |
| Arch Linux + Windows notebook | agent service install (#9) (2026-12-26) | Linux per-user systemd end-to-end; Windows SCM end-to-end over SSH | Pass for initial #9; post-#27 re-verification pending |
| Windows (maintainer notebook, amd64) | #20–#24 code on `main` (2026-12-26) | Loopback runtime test over SSH: server + agent at 1 s cadence, metrics, backup/restore | Pass (#2) |
| Linux ARM64 VPS (Ubuntu 24.04, Tailscale SSH) | base implementation | ARM64 server + agent smoke test on loopback | Pass on aarch64 |

Test-device probe (2026-12-24, from the Arch Linux development machine):
both test targets (Linux ARM64 VPS and Windows notebook, over
Tailscale) appear online in Tailscale. SSH access to both targets was
verified in prior sessions (2026-12-24 / 2026-12-26); host/user/key
stay in local configuration only (see `AGENTS.md`).

## Work in progress

- P0 (#1, #5), P1 (#6), P2 (#7), P3 (#8), P4 (#9), P5 (#2), P6 (#10),
  P7 (#11), P8 (#12), P9 (#13), P10 (#4, #16–#19), P11 (#14),
  P12 (#30), #20–#34, releases `v0.2.0` and `v0.2.1`, and ADR-0005 are
  complete on `main`.
- P13 (#15): Android app (`android/`) implemented, localized (`en`/`pt-BR`),
  unit-tested, and APK-built in CI (`v0.2.1` release asset published);
  remains open pending physical multi-day OEM gap measurements and device
  smoke tests.

## Next steps

- Physical-device verification:
  - Test `install-vps.sh` live on the maintainer's Linux ARM64 VPS
    (interactive wizard, Caddy HTTPS / Tailscale, UFW, and self-enrollment
    as `device_class=server`).
  - Test #27 (Windows SCM/ACL fixes) and #30 / `v0.2.1` installers
    (`.msi` / NSIS `.exe` / `.deb` / `.AppImage`) live on the
    maintainer's Windows notebook and Linux desktop.
  - Sideload/test the `v0.2.1` Android APK on ≥2 physical Android OEM
    devices, assign `android_economical` / `android_fgs` in Web Admin,
    verify QR enrollment and boot persistence, and record multi-day gap
    measurements to close #15.
- Maintainer signing keys (optional future release hardening): configure
  GPG (`COREVIEW_GPG_*`), Authenticode, and Android release keystore
  (`COREVIEW_ANDROID_KEYSTORE_*`) secrets.
- Remaining polish: formalize D6 and extend dashboard pagination beyond
  current list caps.

## Blockers

- None currently.
