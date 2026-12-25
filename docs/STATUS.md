# Status

## Current state

Base implementation exists for testing: a Go server API (enrollment,
signed ingest, settings, revocation) and a Linux/Windows agent, with no
graphical interface yet. Decisions D1–D4 are accepted in
`docs/adr/` (ADR-0001 transport, ADR-0002 stack, ADR-0003 enrollment,
ADR-0004 storage); D5–D7 remain open. The P1 contract (#6) is frozen
in `docs/CONTRACT.md` (contact/cause/evidence axes, hybrid events,
per-class timers, read API shapes; agent probes deferred from the
MVP). Tiered retention, metric rollups, hourly cleanup, and
backup/restore commands are implemented (#7). Contact-state
derivation, timeline events, fleet correlation, and the read API
implementing `docs/CONTRACT.md` are in place (#8). The alert rules
engine, incident store, and notification outbox are implemented
(#10), and notification delivery via Telegram/SMTP/webhook
channels (env-configured) is implemented (#11). Scheduled daily/weekly reports and an external dead-man
switch are implemented (#12). Dashboard authentication (Argon2id
accounts + server-side sessions; bearer kept for API/scripts) is
implemented (#13). The project is licensed under
Apache-2.0. macOS and iOS are out of scope (maintainer decision);
Android is a later phase. The project is published at
https://github.com/Leandro-74/CoreView (public, `main` pushed). The
current system for this session is Arch Linux.

## Verification

| System | Commit | Checks run | Result |
| --- | --- | --- | --- |
| Arch Linux | base implementation; P0/P1 docs sessions, P2 retention (#7), P3 state/events (#8), P6 alerts (#10), P7 notify (#11), P8 reports (#12), P9 auth (#13) (2026-12-25) | `go vet ./...`, `go test ./...`, local smoke test (server + enroll + agent at 1 s, then interval change via settings API); P0/P1 sessions re-ran `go vet ./...` + `go test ./...` (docs-only); #7 adds rollup late-sample, tier-purge bound, and backup/restore round-trip tests plus `GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build ./...` | Base checks pass; P0/P1 docs checks pass; #7 retention and #8 state/event/read-API and #10 alert engine and #11 notify (chunking/HMAC/SSRF/retry/restart-recovery) and #12 report tests pass (fake-clock due logic, maintenance exclusion, dead-man URL sanitization) and #13 auth tests (login throttling, session expiry/rotation, CSRF header, agents unaffected) and Windows cross-compile passes (runtime still unverified); product not yet verified end-to-end beyond the smoke test |
| Windows | — | amd64 cross-compile of both binaries | Unverified at runtime (notebook SSH pending, below) |
| Linux ARM64 VPS (Ubuntu 24.04, Tailscale SSH) | base implementation | ARM64 server + agent smoke test on loopback: health check, enrollment, 4 reports at 1 s stored with metrics; test directory removed afterwards | Base smoke test passes on aarch64 |

Checks run on Arch Linux for the skeleton: `git check-ignore` confirms
`.env` is ignored, `.env.example` contains only fictitious placeholders,
README pair links to each other. Base-implementation checks: full
`go test ./...` suite passes (protocol signing, store idempotency and
enrollment lifecycle, server HTTP flow including revocation and
settings, collector, agent loop), and a manual smoke test ran the real
binaries on loopback: device enrolled, reports stored every 1 s, and
the agent adopted a 3 s interval after the settings change.

Test-device probe (2026-12-24, from the Arch Linux development machine):
both test targets (Linux ARM64 VPS and Windows notebook, over
Tailscale) appear online in Tailscale. SSH to the Linux ARM64 VPS works
with the maintainer-local SSH key from this machine (the key lives
outside `~/.ssh/` on this machine; exact host/user/key path stay in
local configuration only — see `AGENTS.md`). That VPS runs Ubuntu
24.04 LTS on aarch64 (4 cores, 23 GiB RAM). SSH to the Windows notebook
still timed out during the banner exchange; its SSH service/firewall
setup is pending before it can be used for integration tests.

## Work in progress

- P0 complete: ADRs ADR-0001–ADR-0004 accepted (D1–D4 decided, formalizing
  the researched direction already followed by the base implementation;
  exact timers/thresholds/footprint remain spike hypotheses) and the
  Apache-2.0 license chosen (#1, #5). P1 complete: device-state/event/
  timer/read-API contract frozen in `docs/CONTRACT.md` (#6), with
  agent-originated probes deferred from the MVP. P2 complete: tiered
  retention (raw 7 d, 5-minute rollups 90 d, hourly rollups 24 months),
  late-sample-safe rollup recompute, hourly cleanup in `serve`, and
  `VACUUM INTO` backup / verified restore commands (#7). P3 complete:
  contact-state derivation, hybrid timeline events (suspend/reboot/
  backfill/agent-restart scenarios tested), fleet-outage correlation
  with stored markers, stored duplicate/rejected ingest events, and
  the frozen read API (#8). P6 complete: alert rules engine
  (pending/firing/resolved with for/hysteresis/keep_firing, dedup
  fingerprint, heartbeat inhibition, fleet suppression), incident
  store with distinct ack/snooze/silence, and a persisted
  notification outbox (#10). P7 complete: `internal/notify`
  channels (Telegram chunking with retry-after, SMTP relay client,
  HMAC/SSRF-guarded webhook), per-channel delivery tracking with
  exponential backoff and restart recovery, and channel health
  surfaced in the API (#11). P8 complete: structured daily/weekly
  reports (text+HTML through the outbox, maintenance noise excluded,
  time-weighted weekly availability) and an env-configured external
  dead-man ping with sanitized errors (#12); umbrella #3 closes with
  this part. P9 complete: first-run Argon2id account setup, login
  throttling with generic errors, hashed server-side sessions
  (7d absolute / 24h idle, HttpOnly/SameSite=Lax, rotation on
  password change), CSRF header for cookie mutations, and bearer/
  session coexistence with agent credentials untouched (#13).
  Research synthesis and
  external cross-checks remain recorded in `docs/RESEARCH.md`.
- Base implementation (API + agent, no GUI): protocol, SQLite store,
  server, collector, agent loop with offline spool, and both binaries
  are committed in granular commits. The ARM64 smoke test on the Linux
  VPS test target passed (enrollment plus 4 reports at the 1 s default,
  metrics stored); the remote test directory was removed afterwards.

## Next steps

- Work the roadmap parts (see `docs/ROADMAP.md` for dependencies and
  file ownership): GUI #4 workstream next (maintainer-run via Antigravity with
  Opus/Gemini; create the `docs/` bridge report from the #6 contract
  and #13 auth endpoints before UI work starts); agent service
  install #9 and Windows verification #2 in parallel backend tracks;
  release packaging #14; Android #15 as a later phase.
- Run the prototype spikes listed in `docs/RESEARCH.md` before fixing
  exact numbers (timers, thresholds, footprint), as called out in the
  accepted ADRs and the #6 contract defaults.
- After #8 states: alerts/notifications (#3), then hand the GUI (#4)
  to the dedicated interface work (maintainer-run, via Antigravity;
  create the `docs/` bridge report when UI work starts).

## Blockers

- Windows notebook SSH service/firewall check pending (the SSH banner
  timed out despite the device being online in Tailscale).
- Windows support is a stated target with no verification record.
