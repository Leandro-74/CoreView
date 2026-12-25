# Status

## Current state

Base implementation exists for testing: a Go server API (enrollment,
signed ingest, settings, revocation) and a Linux/Windows agent, with no
graphical interface yet. macOS and iOS are out of scope (maintainer
decision); Android is a later phase. Formal ADRs for D1–D7 are still
pending. The project is published at
https://github.com/Leandro-74/CoreView (public, `main` pushed). The
current system for this session is Arch Linux.

## Verification

| System | Commit | Checks run | Result |
| --- | --- | --- | --- |
| Arch Linux | base implementation | `go vet ./...`, `go test ./...`, local smoke test (server + enroll + agent at 1 s, then interval change via settings API) | Base checks pass; product not yet verified end-to-end beyond the smoke test |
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

- Research phase: all five internal research fronts have returned and
  are synthesized in `docs/RESEARCH.md` (existing tools, agent↔server
  communication and failure states, security/enrollment, stack and
  footprint, alerts/reports/notifications). Candidate directions are
  recorded there but not yet accepted as ADRs.
- External research reports (Gemini, Qwen, Sonnet) received from the
  user and cross-checked against the internal synthesis in
  `docs/RESEARCH.md` (one granular commit per report). Consensus
  direction is recorded per decision D1–D7; divergent exact numbers are
  kept as hypotheses for prototype spikes, not adopted values. No ADR
  has been written yet.
- Base implementation (API + agent, no GUI): protocol, SQLite store,
  server, collector, agent loop with offline spool, and both binaries
  are committed in granular commits. The ARM64 smoke test on the Linux
  VPS test target passed (enrollment plus 4 reports at the 1 s default,
  metrics stored); the remote test directory was removed afterwards.

## Next steps

- Work the roadmap parts (see `docs/ROADMAP.md` for dependencies and
  file ownership): P0 ADRs #1 and license #5 first; contract #6, then
  retention #7 and state/events #8; alerts engine #10 → channels #11
  and reports #12 (#3 is the umbrella); dashboard auth #13 → GUI #4;
  agent service install #9 and Windows verification #2 in parallel;
  release packaging #14; Android #15 as a later phase.
- Resolve open decisions D1–D7 in `docs/ARCHITECTURE.md` via ADRs
  (tracked in #1); run the prototype spikes listed in
  `docs/RESEARCH.md` before fixing exact numbers (timers, thresholds,
  footprint).
- After the ADRs: alerts/notifications (#3), then hand the GUI (#4) to
  the dedicated interface work.

## Blockers

- License not chosen (tracked in #5).
- Windows notebook SSH service/firewall check pending (the SSH banner
  timed out despite the device being online in Tailscale).
- Windows support is a stated target with no verification record.
