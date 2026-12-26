# Status

## Current state

Base implementation exists and is verified on Arch Linux: a Go server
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
refined for neutral achromatic surfaces, unified `report_interval_seconds`
polling, accessibility, and backend handoff documentation in
`docs/GUI_CHANGES.md` (#16). A full security, API-contract, and
correctness review of the dashboard (#17, #18, #19) found no
critical/high/medium security issues and no exploitable XSS; all
confirmed findings are fixed: newest-window reports/timeline fetching
(with a new server `order` parameter on the timeline endpoint),
coalesced/stale-proof refreshes, scannable enrollment QR codes,
chart listener leak, focus/URL-state/dialog/routing bugs, fetch
timeouts, CSRF enforcement on auth mutations, directory-listing and
CSP hardening. The
project is licensed under Apache-2.0. macOS and iOS are out of scope
(maintainer decision); Android is a later phase. The project is
published at https://github.com/Leandro-74/CoreView (public, `main`
pushed). The current system for this session is Arch Linux.

## Verification

| System | Commit | Checks run | Result |
| --- | --- | --- | --- |
| Arch Linux | dashboard review fixes (#17, #18, #19) (2026-12-25) | `go vet ./...`, `go test -count=1 ./...` (incl. new CSRF, directory-listing/CSP, QR-source-pin, and timeline-desc store tests), `GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build ./...`, `node --check` on every static JS module, i18n parity script (297 keys per locale, no missing literal keys), QR rasterized + `zbarimg` decode of 5 payloads, live loopback smoke on `127.0.0.1:18080` with real `coreview-agent` (enrollment, restarts, reports) plus headless Firefox screenshot of the boot shell | All Go tests/vet/Windows build and JS checks pass; QR payloads decode exactly; live smoke confirms CSP + `X-Frame-Options` on `/`, `/js/` 404, CSRF 403 on headerless logout/password change, 401 for wrong current password, timeline `order=desc` newest-first, and newest-first reports. Limitation: no browser-automation driver was available this session (headless screenshot only captured the boot shell before async bootstrap), so an interactive browser re-check of the dashboard remains recommended |
| Arch Linux | base implementation; P0/P1 docs sessions, P2 retention (#7), P3 state/events (#8), P6 alerts (#10), P7 notify (#11), P8 reports (#12), P9 auth (#13), P10 web dashboard GUI (#4, #16) (2026-12-25) | `go vet ./...`, `go test -count=1 ./...`, `GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build ./...`, static UI detector scan, plus live end-to-end browser verification on `127.0.0.1:18080` with real `coreview-agent` at 1 s cadence | All Go tests, vet, Windows cross-compile, and detector checks pass; live browser verification confirmed pure neutral surfaces in light/dark themes, 1 s unified polling (19 consecutive ticks with 0 HTTP 429s), single interval selector, semantic links and URL state restore, skip link, PT-BR `Intl.NumberFormat` decimals, and mobile `390x844` drawer toggle with zero console/network errors |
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
  P10 complete: zero-dependency embedded web dashboard GUI (`//go:embed`
  in `internal/webui/`, `docs/GUI_API.md`, `GET /api/v1/auth/status`)
  covering light/dark/system themes, customizable accent colors,
  EN/pt-BR locale, sidebar device selector with status dots, fleet and
  device overview, interactive SVG metric charts, timeline, incident
  inbox, alert rules CRUD, QR device enrollment, and settings (#4);
  refined with pure neutral gray surfaces, unified
  `report_interval_seconds` dashboard cadence, web guidelines
  accessibility/performance pass, and backend handoff log in
  `docs/GUI_CHANGES.md` (#16). Post-P10 dashboard review complete:
  #17 (newest-window fetching via `order=desc` on reports/timeline,
  fixed 10 s slow-sync cadence, refresh coalescing with stale-response
  guards, segment-cause presentation, incident value formatting,
  explicit list-cap notes), #18 (QR format/alignment fixes, focus
  preservation across polls, deep-link and skip-link routing,
  enrollment dialog lifecycle, fetch timeout, auth-form state
  preservation, clipboard fallback, severity/metric/aria
  localization, unknown-enum fallbacks), and #19 (CSRF header on
  logout/password change, directory-listing rejection, CSP on early
  returns + `style-src-attr` split, `X-Frame-Options`, dialog secret
  clearing, chart-color validation).
  Research synthesis and external cross-checks remain recorded in
  `docs/RESEARCH.md`.

## Next steps

- Work the remaining roadmap parts (see `docs/ROADMAP.md` for
  dependencies and file ownership): agent service install #9 and
  Windows verification #2; release packaging #14; Android #15 as a
  later phase.
- Run the prototype spikes listed in `docs/RESEARCH.md` before fixing
  exact numbers (timers, thresholds, footprint), as called out in the
  accepted ADRs and the #6 contract defaults.
- Dashboard follow-ups from the #17–#19 review: full pagination
  beyond the current caps (fleet list 1000, firing badge 200;
  incidents/timeline caps are now surfaced but not paged), a QR
  scanner consumer for the enrollment payload (with Android, #15),
  and an interactive browser re-check (no automation driver was
  available in the review session).

## Blockers

- Windows notebook SSH service/firewall check pending (the SSH banner
  timed out despite the device being online in Tailscale).
- Windows support is a stated target with no verification record.
