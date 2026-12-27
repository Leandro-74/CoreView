# Status

## Current state

Base implementation exists and is verified on Arch Linux and (runtime
test, 2026-12-26) on the maintainer's Windows notebook: a Go server
API (enrollment, signed ingest, settings, revocation) with an embedded
web dashboard GUI (`internal/webui/`, #4) and a Linux/Windows agent.
Decisions D1–D5 and D7 are accepted in `docs/adr/` (ADR-0001 transport,
ADR-0002 stack, ADR-0003 enrollment, ADR-0004 storage, ADR-0005 client
apps and service architecture); ADR-0006 (#35) accepts the optional
backward-compatible `device_class` hint on `POST /api/v1/enroll`;
ADR-0007 (#37) defines detailed CPU/multi-GPU hardware telemetry, the
local agent extensions protocol, and the unified per-device widget
dashboard; D6 remains open. The P1 contract (#6) is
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
- `#35`: Added optional validated `device_class` hint on
  `POST /api/v1/enroll` (ADR-0006) so Android phones auto-register as
  `android_economical` / `android_fgs`, localized Android `device_class`
  labels, implemented best-effort `/proc/stat` + `cpufreq` + `/proc/loadavg`
  telemetry in `AndroidMetricsCollector` (`docs/PITFALLS.md`), and
  surfaced an explicit `"Restricted by Android OS"` / `"Restrito pelo
  Android"` CPU subtitle across WebUI, Desktop UI, and Android UI.
- `#36`: Bumped desktop and Android versions to `0.2.2`, cut
  `CHANGELOG.md` `0.2.2`, and published release `v0.2.2`.
- `#37`: Added ADR-0007 (`docs/adr/0007-extensions-and-widgets.md`) and
  `docs/EXTENSIONS.md`, and updated `AGENTS.md`, `docs/CONTRACT.md`,
  and `docs/INDEX.md`.
- `#38`: Added first-class detailed CPU telemetry (`cpu_per_core_percent`,
  `cpu_temp_c`, `cpu_power_w`, `cpu_freq_mhz`) and multi-GPU telemetry
  (`gpus[]`: utilization, power, clock, VRAM, temperature) across
  `internal/protocol`, Linux/Windows collectors (`sysfs`/`hwmon`/`powercap`/`drm`/
  `nvidia-smi` on Linux; `powrprof`/`nvml.dll`/`nvidia-smi`/WMI +
  read-only LibreHardwareMonitor/OpenHardwareMonitor fallback on Windows),
  SQLite storage, 5m/1h rollups, threshold alert evaluation, and Read API.
- `#39`: Added local agent extensions protocol under `<data-dir>/extensions.d/`
  (`-extensions-dir`, `oneshot` and `persistent` NDJSON runners, Unix
  permission/symlink checks, reference `examples/extensions/example-temp/`),
  Ed25519-signed `PUT /api/v1/agent/extensions` manifest sync triggered
  on boot and `Ack.sync_extensions`, `GET /api/v1/devices/{id}/extensions`,
  and 5m/1h rollups + `ext.<id>.<metric>` alert rules.
- `#40`: Added server-persisted per-device widget layout API
  (`GET /api/v1/devices/{id}/widgets`, `PUT`/`DELETE /api/v1/admin/devices/{id}/widgets`),
  unified the device Overview (retiring the separate Metrics tab) with
  add/remove/reorder/1x-2x widget editing and declarative extension block
  rendering (`stat`, `progress`, `bar_grid`, `timeseries`, `key_value`) in
  `internal/webui/`, and updated the Desktop Tauri app (`apps/desktop/`)
  to render unified read-only widgets (`get_device_widgets`).
- `#42`: Hardened agent extension loading and execution (ownership,
  permissions, non-symlink checks, clean environment, process-group
  cleanup, bounded stdout/manifest reads, control-char filtering), Windows
  and Linux collector/service hardening (`NewLazySystemDLL`, `.Find()` checks,
  trusted binary paths, ACLs, systemd escaping), server bootstrap token on
  `POST /api/v1/auth/setup` (`admin_token` or bearer admin token) +
  WebUI field, split fail-closed `authLimiter` + IPv6 `/64` rate-limit
  normalization, streaming `Store.Timeline`, registered-only extension
  rollups, atomic symlink-safe `Store.Backup`, extension-sync replay
  rejection, and SMTP/Telegram/dead-man ping hardening.
- `#43`: Hardened Desktop Tauri elevation (`-EncodedCommand`,
  `CommandLineToArgvW` quoting, `%SystemRoot%` PowerShell, trusted binary
  discovery, `--` in `pkexec`, validated device name, atomic secret/session
  files, narrowed CSP and capabilities, path ID & query/fragment URL
  checks) and Android security (literal loopback checks with zero DNS,
  QR payload caps & scheme checks without auto-enabling plaintext HTTP,
  `data_extraction_rules.xml`, `@Synchronized` Keystore creation, path ID
  validation).
- `#44`: Hardened `scripts/install-vps.sh` (trusted-root `--local` check,
  single-line flag validation, ephemeral `/etc/coreview` temp staging,
  Caddyfile mode/owner preservation, access-mode flag cleanup, pre-backup
  service stop, `--no-same-owner --no-same-permissions`, `--gpg-key`
  signature verification, first-run `COREVIEW_ADMIN_TOKEN` setup hint),
  hardened systemd/Docker/`server.env.example`/ignore files, and updated
  `.github/workflows/release.yml` with scoped permissions,
  `actions/attest-build-provenance@v2` SLSA/Sigstore provenance for Go,
  Desktop, Android, and GHCR Docker images, plus unified `SHA256SUMS` and
  optional GPG `SHA256SUMS.asc` signing across all release artifacts.

The project is licensed under Apache-2.0. macOS and iOS are out of scope
(maintainer decision). The project is published at
https://github.com/Leandro-74/CoreView (public, `main` pushed). The
current system for this session is Arch Linux.

## Verification

| System | Commit | Checks run | Result |
| --- | --- | --- | --- |
| Arch Linux + GitHub Actions (Linux, Windows, Android) | #42–#44 (`d7cc248`..`acba7d3`, 2026-12-27) | Local Arch Linux: `bash -n scripts/install-vps.sh scripts/release.sh`, `go vet ./...`, `GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go vet ./...`, `GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build ./...`, `go test -race -count=1 ./...`, `cargo test --manifest-path apps/desktop/src-tauri/Cargo.toml` (6/6), `cargo check`, `node --check` on modified WebUI JS modules; GitHub Actions CI run `52141180405` (`check`, `desktop (ubuntu-latest)`, `desktop (windows-latest)`, `android`, including `docker build` and `gradle testDebugUnitTest assembleDebug`) | Pass on Arch Linux, Windows cross-compile, and all 4 CI jobs (`52141180405`). End-to-end tag `release.yml` execution with populated maintainer GPG (`COREVIEW_GPG_*`) and Android (`COREVIEW_ANDROID_KEYSTORE_*`) secrets remains pending secret configuration and next release tag; physical Windows hardware sensor probes (`nvml.dll`, `powrprof`, WMI) and Android widget parity (#41) remain pending target hardware |
| Arch Linux (Go + Rust + JS + Windows cross-build) | #37–#40 (`50c2e1f`, 2026-12-27) | `go vet ./...`, `GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go vet ./...`, `GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build ./...`, `go test -race -count=1 ./...`, `cargo check --manifest-path apps/desktop/src-tauri/Cargo.toml`, `cargo test --manifest-path apps/desktop/src-tauri/Cargo.toml` (5/5), `node --check` on WebUI and Desktop JS modules | Pass on Arch Linux and Windows cross-compile. Live Windows hardware sensor probes (`nvml.dll`, `powrprof`, WMI LHM/OHM) and Android widget parity (#41) remain unverified on physical target hardware |
| Arch Linux + GitHub Actions (Linux, Windows, Android) | #36 / `v0.2.2` (`f94d38a`, tag `v0.2.2`, 2026-12-26) | Local Arch Linux: `cargo test --manifest-path apps/desktop/src-tauri/Cargo.toml` (5/5), `cargo check`, `go vet ./...`, `GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go vet ./...`, `GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build ./...`, `go test -race -count=1 ./...`; GitHub Actions CI run `52025565980` (`check` `1m4s`, `desktop (ubuntu-latest)` `1m15s`, `desktop (windows-latest)` `1m41s`, `android` `1m31s`); GitHub Actions Release run `52025807494` (`docker` `44s`, `artifacts` `1m25s`, `android` `1m11s`, `desktop (ubuntu-latest)` `5m59s`, `desktop (windows-latest)` `7m41s`) | Pass on Arch Linux, all 4 CI jobs, and all 5 `v0.2.2` Release jobs (13 clean assets published on `v0.2.2` plus `ghcr.io/leandro-74/coreview-server:v0.2.2`; binaries/APK unsigned pending maintainer signing keys). Remaining unverified on physical target hardware: upgrading VPS to `v0.2.2` and testing fresh Android enroll (`android_economical`/`android_fgs`) with `v0.2.2` APK, live Windows `v0.2.2` installer & post-#27 SCM/ACL checks, and multi-day Android OEM gap measurements (#15) |
| Arch Linux + GitHub Actions (Linux, Windows, Android) | #35 (`eba9b18`, 2026-12-26) | Local Arch Linux + GitHub Actions CI run `52021612096` (all 4 CI jobs) | Pass |
| Arch Linux + GitHub Actions (Linux, Windows, Android) | #34 / `v0.2.1` (`d21db7a`, tag `v0.2.1`, 2026-12-26) | Local Arch Linux + CI run `52007617888` + Release run `52007830688` (`13` clean assets + Docker) | Pass (live VPS oracle/Caddy setup reported working by maintainer) |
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
  P12 (#30), #20–#40, #42–#44, releases `v0.2.0`–`v0.2.2`, ADR-0005,
  ADR-0006, and ADR-0007 are complete on `main`.
- P13 (#15): Android app (`android/`) implemented, localized (`en`/`pt-BR`),
  unit-tested, and APK-built in CI (`v0.2.2` release asset published);
  remains open pending physical multi-day OEM gap measurements.
- `#41`: Android parity for unified widgets, detailed CPU/multi-GPU, and
  declarative extension blocks (follow-up after `#40`).

## Next steps

- Physical-device verification:
  - Test `#38`–`#40` on physical Windows hardware (live `nvml.dll`,
    `powrprof`, WMI LibreHardwareMonitor/OpenHardwareMonitor sensors,
    and Desktop UI) plus `#27` SCM/ACL checks.
  - Upgrade VPS to `v0.2.2` via `sudo ./install-vps.sh` and test `v0.2.2`
    desktop installers on Linux/Windows.
  - Sideload/test the `v0.2.2` Android APK on ≥2 physical Android OEM
    devices, verify automatic `android_economical` / `android_fgs`
    assignment on fresh enroll, and record multi-day gap measurements to
    close #15.
- Implement `#41` (Android Jetpack Compose parity for unified widgets,
  detailed CPU/GPU, and declarative extensions).
- Maintainer signing keys: generate local GPG and Android `.jks` keys,
  upload `COREVIEW_GPG_*` and `COREVIEW_ANDROID_KEYSTORE_*` GitHub
  secrets/variables, publish/pin the GPG public fingerprint in
  `docs/DEPLOYMENT.md`, and exercise `.github/workflows/release.yml` on
  the next release tag (`v0.3.0`). Optional future OS signing: Windows
  Authenticode if needed.
- Remaining polish: formalize D6 and extend dashboard pagination beyond
  current list caps.

## Blockers

- None currently.
