# CoreView — project instructions

Project-specific information only. Global rules live in the user's global
`AGENTS.md` and are not duplicated here.

## Stack

Not decided yet. The project is in a research/planning phase: no product
code exists and no language, framework, or storage choice is accepted.
Decisions must be recorded as ADRs in `docs/adr/` before implementation.

## Target systems

- Development now: Arch Linux.
- Intended targets (unverified until recorded in `docs/STATUS.md`):
  Linux servers and desktops, Windows desktops, macOS desktops, and
  Android phones. Mobile support limits are an open research question.

## Issue tracking

Yes — this is a developed/shared project, so changes require a GitHub
issue first, per the global workflow. The GitHub remote has not been
created yet; creating it (owner, visibility, license) is a pending
decision. Until then, do not invent issue numbers.

## Commands

None yet. There is no build, test, lint, or run command until a stack is
chosen and recorded here.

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
- Telemetry collection must be data-minimal by default; anything beyond
  basic health/host metrics must be opt-in per device.
