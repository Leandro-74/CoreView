# Status

## Current state

Base implementation exists and is verified on Arch Linux and (runtime
test, 2026-12-26) on the maintainer's Windows notebook: a Go server
API (enrollment, signed ingest, settings, revocation) with an embedded
web dashboard GUI (`internal/webui/`, #4) and a Linux/Windows agent.
Decisions D1–D4 are accepted in `docs/adr/` (ADR-0001 transport,
ADR-0002 stack, ADR-0003 enrollment, ADR-0004 storage); D5–D7 remain
open. The P1 contract (#6) is frozen in `docs/CONTRACT.md`
(contact/cause/evidence axes, hybrid events, per-class timers, read API
shapes; agent probes deferred from the MVP). Tiered retention, metric
rollups, hourly cleanup, and backup/restore commands are implemented (#7).
Contact-state derivation, timeline events, fleet correlation, and the
read API implementing `docs/CONTRACT.md` are in place (#8). The alert
rules engine, incident store, and notification outbox are implemented
(#10), and notification delivery via Telegram/SMTP/webhook channels
(env-configured) is implemented (#11). Scheduled daily/weekly reports
and an external dead-man switch are implemented (#12). Dashboard
authentication (Argon2id accounts + server-side sessions; bearer kept
for API/scripts) is implemented (#13), with `GET /api/v1/auth/status`
and the embedded web dashboard GUI covering G1–G4 implemented (#4) and
refined (#16, #17, #18, #19).

In addition, password policy and full-project review issues #20–#24
have been completed on `main`:
- `#20`: Password policy updated across server auth and WebUI from
  minimum 15 characters to 8–256 characters requiring uppercase,
  lowercase, digit, and special character rules (`internal/server/auth.go`,
  `internal/webui/static/js/password.js`).
- `#21`: Notification secret URL redaction and webhook SSRF pinning,
  SMTP header/MIME injection and context/TLS hardening, strict server JSON
  decoding and Ed25519 signature verification before per-device quota
  accounting, bounded rate-limiter sweeps, CLI secret handling and tracked
  graceful shutdown, and backup file permission/validation hardening.
- `#22`: Fixed-width 9-digit UTC timestamp formatting with one-time
  migration, `LatestReport` `seq DESC` tie-breaking, expired maintenance
  window re-evaluation, `2 * late_after` restart boot grace, `Timeline`
  trailing open-gap events and multi-window overlap checks, aligned
  retention raw purging and expired session cleanup, and guarded incident
  state transitions.
- `#23`: Alert restart-grace false-recovery guard, stale-metric guard for
  unresponsive/retired devices, hysteresis and `keep_firing_for_seconds`
  boundary fixes, ack resolution emission, disabled/modified rule
  incident resolution, notify `RetryAfter` jitter floor and retry cap
  (`12` passes), shutdown cancel guard, dead-man store error safety,
  deterministic report outbox IDs, and continuous healthy weekly
  availability calculation.
- `#24`: Protocol `±Inf` rejection and public-key length guard, Linux CPU
  guest-time double-count fix, metric sanitization, Windows
  `SystemDrive` and `NtQuerySystemInformation(3)` boot ID lookup, strict
  agent `loadKey` separation, atomic config/key/spool persistence,
  HTTP 400 poison-pill drop with capped spool flushing and 8 MiB
  low-water compaction, plus WebUI chart disposal, `collected_at`
  network rate calculation, modal `AbortController` backdrop dismissal,
  store reset/staleness fixes, and live-poll render stability.

The project is licensed under Apache-2.0. macOS and iOS are out of scope
(maintainer decision); Android is a later phase. The project is
published at https://github.com/Leandro-74/CoreView (public, `main`
pushed). The current system for this session is Arch Linux.

## Verification

| System | Commit | Checks run | Result |
| --- | --- | --- | --- |
| Arch Linux | official logo (#26) (2026-12-26) | `go test -count=1 ./internal/webui/`; favicon request asserted in `TestHandlerRoutesAndHeaders` | Maintainer-supplied logo registered as official at `assets/logo.jpeg`, shown in both READMEs, and derived (64×64 PNG) as the dashboard favicon; Android app icon adoption is part of the outsourced #15 work |
| Arch Linux + Windows notebook + Linux ARM64 VPS + GitHub Actions | release packaging (#14) (2026-12-26) | `scripts/release.sh v0.1.0` matrix (linux/amd64, linux/arm64, windows/amd64) with `sha256sum -c` pass and version-stamped binaries; extracted linux/amd64 archive smoke (server+agent loopback) on this host; linux/arm64 archive smoke on the ARM64 VPS over SSH (enroll + online device); CI workflow green on GitHub (vet, race tests, Windows cross-build/vet, JS syntax, Docker image build); tag `v0.1.0` published via release workflow with 3 archives + `SHA256SUMS` assets and GHCR image tags `v0.1.0`/`latest`; downloaded release asset re-verified against published `SHA256SUMS` | Pass. v0.1.0 is checksummed but **unsigned**: no GPG key is configured yet (workflow signs `SHA256SUMS` when `COREVIEW_GPG_PRIVATE_KEY` secret + `COREVIEW_GPG_KEY_ID` var are set); first Docker push attempt was denied by GHCR and succeeded after splitting workflow jobs (`03aa926`) |
| Arch Linux + Windows notebook | agent service install (#9) (2026-12-26) | `go vet ./...`, `go test -count=1 ./...`, Windows cross-vet/build; Linux per-user systemd end-to-end on the Arch dev host (install → `active (enabled)` → signed reports flowing under the sandboxed unit → uninstall → `not installed`; `systemd-analyze verify` clean; binary/data under `/tmp` correctly fails with 226/NAMESPACE under `PrivateTmp`); Windows SCM end-to-end on the test notebook over SSH (enroll into `ProgramData`, install → Running/Automatic delayed start, CLI status `running`, `agent.log` present, device online with flowing reports, uninstall → absent, double install/uninstall idempotent) | Pass on both platforms. The first Windows attempt exposed that `mgr.CreateService` ignores `Config.BinaryPathName` (service created without arguments exited immediately); fixed by passing run arguments explicitly (`15e742f`) and re-verified. System-wide Linux unit install path is unit-tested with a stubbed systemctl (requires root; per-user path verified live) |
| Arch Linux | docs alignment (#25) (2026-12-26) | grep sweep of README pair and `docs/` for stale password/JSON claims; independent re-verification of #20–#24: `go vet ./...`, `go test -count=1 ./...`, `go test -race` on server/store/agent/notify/report, `GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go vet ./...`, `node --check` on all WebUI JS, i18n parity (305 keys per locale), QR `zbarimg` decode of 4 payloads | README pair now states the current password policy (8–256 runes with upper/lower/digit/special, maintainer decision kept); `GUI_API.md` documents strict `Content-Type: application/json` single-object bodies and the password-change policy; all re-verification checks pass and no #20–#24 regressions were found |
| Arch Linux | `f93c303` (2026-12-26) | `go vet ./...`, `go test -race -count=1 ./...` (all packages), `GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build ./...`, `GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go vet ./...`, `node --check` on all WebUI JS modules, static UI detector scan, live browser verification on `127.0.0.1:18080` (setup + settings 8-char password rules, Add Device & New Rule inside+backdrop clicks, 0 console errors, 0 HTTP 5xx), and `coreview-agent` loopback enroll + 1 s ingest run | All Go checks (`vet`, `test -race -count=1`, Windows cross-vet and cross-build), JS syntax checks, detector scan, browser checks, and loopback smoke run pass |
| Arch Linux | dashboard review fixes (#17, #18, #19) (2026-12-25) | `go vet ./...`, `go test -count=1 ./...`, `GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build ./...`, `node --check`, i18n parity check, QR raster + `zbarimg` decode, loopback smoke | All Go/JS/QR/smoke checks pass |
| Arch Linux | base + P0–P10 (#1–#16) (2026-12-25) | `go vet ./...`, `go test -count=1 ./...`, `GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build ./...`, live browser verification with `coreview-agent` at 1 s cadence | Pass |
| Windows (maintainer notebook, amd64) | #20–#24 code on `main` (2026-12-26) | Loopback runtime test over SSH: server healthz, dashboard 200 + CSP, `/js/` 404, enrollment, two agent runs at 1 s cadence (device_seen + agent_restarted timeline events), newest-first reports, collector metrics present (cpu/memory/disk/network rx+tx/load; battery absent on this host), backup + restore into a fresh data dir serving the restored device; test directory removed afterwards | Pass — first runtime verification of both server and agent binaries on Windows (#2) |
| Linux ARM64 VPS (Ubuntu 24.04, Tailscale SSH) | base implementation | ARM64 server + agent smoke test on loopback | Base smoke test passes on aarch64 |

Test-device probe (2026-12-24, from the Arch Linux development machine):
both test targets (Linux ARM64 VPS and Windows notebook, over
Tailscale) appear online in Tailscale. SSH to the Linux ARM64 VPS works
with the maintainer-local SSH key from this machine (host/user/key stay
in local configuration only — see `AGENTS.md`). That VPS runs Ubuntu
24.04 LTS on aarch64 (4 cores, 23 GiB RAM). SSH to the Windows notebook
initially timed out during the banner exchange; the maintainer enabled
SSH access and reachability was re-verified on 2026-12-26 (see the
Windows Verification row).

## Work in progress

- P0 (#1, #5), P1 (#6), P2 (#7), P3 (#8), P6 (#10), P7 (#11), P8 (#12),
  P9 (#13), P10 (#4, #16), GUI review (#17–#19), full-project review
  plus password policy update (#20–#24), and Windows runtime
  verification (#2) are complete on `main`.
- Agent service install (#9) is complete on `main`: systemd unit
  (system by default, `-user` supported, sandboxed) and Windows
  Service (SCM-managed, delayed automatic start), both idempotent;
  verified end-to-end on Arch Linux (per-user unit) and on the
  Windows notebook over SSH (see Verification).
- Release packaging (#14) is complete on `main` with release
  `v0.1.0` published: matrix archives with SHA-256 checksums,
  optional GPG detached signatures (not yet keyed), systemd unit +
  Docker Compose server deployment options (`docs/DEPLOYMENT.md`),
  and CI/release GitHub workflows. No silent auto-update.
- Research synthesis and external cross-checks remain recorded in
  `docs/RESEARCH.md`.

## Next steps

- Work the remaining roadmap parts (see `docs/ROADMAP.md` for
  dependencies and file ownership): Android #15 as a later phase.
  Remaining polish from this line of work: publish the maintainer
  GPG signing key (fingerprint + CI secrets) so future releases are
  signed, and extend the dashboard beyond current list caps
  (pagination).
- Run the prototype spikes listed in `docs/RESEARCH.md` before fixing
  exact numbers (timers, thresholds, footprint), as called out in the
  accepted ADRs and the #6 contract defaults.
- Dashboard follow-ups from #17–#19: full pagination beyond the current
  caps (fleet list 1000, firing badge 200; incidents/timeline caps are
  surfaced but not paged) and a QR scanner consumer for the enrollment
  payload (with Android, #15).

## Blockers

- None currently. (Windows notebook SSH access was enabled by the
  maintainer and runtime verification completed 2026-12-26; see the
  Verification table.)
