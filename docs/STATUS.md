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
dashboard GUI covering G1–G4 (#4, refined #16–#19), and server-enforced
read-only `viewer` sessions (`scope: "viewer"`, `GET /api/v1/viewer/config`)
for client apps (#28).

In addition, password policy, full-project review issues #20–#24, and
agent service/deployment review fixes (#27) are complete on `main`:
- `#20`: Password policy updated across server auth and WebUI from
  minimum 15 characters to 8–256 characters requiring uppercase,
  lowercase, digit, and special character rules (`internal/server/auth.go`,
  `internal/webui/static/js/password.js`).
- `#21`–`#24`: Security, store timestamp ordering, alert evaluation,
  collector/agent spool hardening, and WebUI lifecycle fixes.
- `#27`: `coreview-agent service install -user` defaults `-data-dir` to
  the per-user config directory; reinstalling a running service restarts
  it on Linux and Windows; Windows `service status` queries the SCM with
  read-only access (no elevation needed); Windows service `agent.log`
  rotates at 5 MiB; Windows agent secret storage tightens directory/file
  ACLs; systemd server install docs set `coreview:coreview` ownership on
  `/var/lib/coreview`; `scripts/release.sh` checksums only the built
  `$VERSION` archives.

The project is licensed under Apache-2.0. macOS and iOS are out of scope
(maintainer decision). The project is published at
https://github.com/Leandro-74/CoreView (public, `main` pushed). The
current system for this session is Arch Linux.

## Verification

| System | Commit | Checks run | Result |
| --- | --- | --- | --- |
| Arch Linux | Phase 1 (#27, #28, #29) (`d98a6fe`, 2026-12-26) | `go vet ./...`, `GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go vet ./...`, `GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build ./...`, `go test -race -count=1 ./...` (all packages including new `cmd/coreview-agent`, `store`, `server` viewer-scope/auth, and log-rotation tests), `bash -n scripts/release.sh`; GitHub Actions CI green on `#27` and `#28` | Pass on Arch Linux. Windows SCM/ACL runtime fixes (#27: non-admin `service status`, 5 MiB `agent.log` rotation, protected SDDL ACLs, service restart on reinstall) are cross-compiled and vetted on Arch Linux, pending live runtime verification on the Windows notebook |
| Arch Linux | official logo (#26) (2026-12-26) | `go test -count=1 ./internal/webui/`; favicon request asserted in `TestHandlerRoutesAndHeaders` | Maintainer-supplied logo registered as official at `assets/logo.jpeg`, shown in both READMEs, and derived (64×64 PNG) as the dashboard favicon |
| Arch Linux + Windows notebook + Linux ARM64 VPS + GitHub Actions | release packaging (#14) (2026-12-26) | `scripts/release.sh v0.1.0` matrix (linux/amd64, linux/arm64, windows/amd64) with `sha256sum -c` pass; linux/amd64 and linux/arm64 archive smoke tests; CI workflow green on GitHub; tag `v0.1.0` published with 3 archives + `SHA256SUMS` + GHCR image | Pass. v0.1.0 is checksummed but **unsigned** (no GPG key configured yet) |
| Arch Linux + Windows notebook | agent service install (#9) (2026-12-26) | `go vet ./...`, `go test -count=1 ./...`, Windows cross-vet/build; Linux per-user systemd end-to-end; Windows SCM end-to-end over SSH | Pass on both platforms for initial #9; post-#27 Windows runtime re-verification pending |
| Arch Linux | docs alignment (#25) (2026-12-26) | Grep sweep of README pair and `docs/`; `go vet`, `go test -race`, `node --check`, i18n parity, QR `zbarimg` decode | Pass |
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
  #20–#29, and ADR-0005 are complete on `main`.

## Next steps

- P12: Tauri v2 Desktop companion app for Linux and Windows
  (`apps/desktop/`, ADR-0005) — system tray, local agent pairing and
  service control, and read-only viewer monitoring dashboard.
- P13 (#15): Android agent and read-only viewer dashboard app
  (`android/`, Kotlin + Jetpack Compose + WorkManager).
- Remaining polish: publish the maintainer GPG signing key
  (fingerprint + CI secrets) so future releases are signed, live-verify
  #27 Windows SCM/ACL fixes on the Windows notebook, and extend the
  dashboard beyond current list caps (pagination).

## Blockers

- None currently.
