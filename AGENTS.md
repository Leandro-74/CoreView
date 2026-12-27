# CoreView — project instructions

Project-specific information only. Global rules live in the user's global
`AGENTS.md` and are not duplicated here.

## Stack

Go (single static binaries, `CGO_ENABLED=0`): server with `net/http`
and embedded SQLite via `modernc.org/sqlite` (WAL, one writer
connection); agent uses `gopsutil` for host metrics on Linux/Windows.
The base implementation is API-only (no GUI yet), built to validate
enrollment, signed ingest, storage, and reporting. Formal ADRs for
decisions D1–D7 in `docs/ARCHITECTURE.md` are still pending; features
beyond this base wait for them.

## Target systems

- Development now: Arch Linux.
- Supported targets: Linux servers and desktops, Windows desktops.
  Android phones are a planned later phase. macOS and iOS are
  explicitly **not supported** — do not add code paths for them.
- All targets are unverified until recorded in `docs/STATUS.md`.

## Issue tracking

Yes — this is a developed/shared project, so changes require a GitHub
issue first, per the global workflow. Remote:
https://github.com/Leandro-74/CoreView (public, default branch `main`).
Initial backlog: #1 ADRs, #2 Windows agent verification, #3 alerts and
reports, #4 web dashboard GUI, #5 license decision.

## Commands

- Build (current system, Arch Linux):
  `CGO_ENABLED=0 go build -o bin/coreview ./cmd/coreview && CGO_ENABLED=0 go build -o bin/coreview-agent ./cmd/coreview-agent`
- Test: `go test ./...`
- Vet: `go vet ./...`
- Windows cross-compile check:
  `GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build ./...`
- Run server:
  `COREVIEW_ADMIN_TOKEN=... ./bin/coreview serve -listen 127.0.0.1:8080 -data-dir data`
- Enroll agent:
  `./bin/coreview-agent enroll -server http://127.0.0.1:8080 -code <one-time-code>`
- Run agent: `./bin/coreview-agent run`

## Documentation

See `docs/INDEX.md` for the map of project documentation.
Current state and per-system verification live in `docs/STATUS.md`.

## Commit granularity

This project is worked on across multiple devices and across sessions,
so a complete, solid history matters more than a tidy-looking one.
Prefer very granular commits: one logical step per commit, even when
several steps happen in one session. Do not squash or group unrelated
steps to make the history look shorter. Update `docs/STATUS.md` as part
of the session's documentation commits so each device/session can pick
up exactly where the previous one stopped.

## Test devices

Two maintainer test targets are intended to be reachable over SSH via
Tailscale for integration tests: a Linux ARM64 VPS and a Windows
notebook. Exact tailnet hostnames, addresses, SSH users, and keys are
maintainer-local configuration (local `.env`, SSH config, Tailscale)
and must never be committed; only the variable names belong in
`.env.example` (`COREVIEW_TEST_HOST_*`). Before relying on these
targets in a session, check the probe record in `docs/STATUS.md` and
re-verify reachability — SSH access counts as unverified until a
passing probe is recorded there.

## Project-specific rules

- No product code until `docs/ARCHITECTURE.md` open decisions are
  resolved through research synthesis and an ADR.
- The agent must be lightweight and must work behind NAT/firewalls
  (it initiates outbound connections; the server must not require
  inbound connections to devices).
- Telemetry collection must be data-minimal by default: aggregate CPU,
  detailed CPU health sensors (per-core utilization, temperature, power,
  frequency), GPU health sensors (utilization, power, frequency, VRAM,
  temperature), memory, root disk usage, aggregate network counters,
  uptime, load average, and battery (where applicable). Process lists,
  command lines, per-connection flows, locations, and custom extensions
  are never collected by default (custom extensions remain opt-in locally
  under `extensions.d/`).
- Security is a release blocker, not a later phase: plaintext HTTP only
  on loopback or behind an explicit operator opt-in; enrollment codes
  and credentials are hashed at rest and never logged; the agent holds
  no inbound listener and accepts no commands from the server.
- Default report interval is 1 second, configurable on the server
  (dashboard settings API); the agent must honor the server-provided
  interval. There is no graphical interface in the base implementation
  (API only) — the GUI is separate, later work by a dedicated agent.
