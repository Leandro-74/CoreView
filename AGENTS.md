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

## Project-specific rules

- No product code until `docs/ARCHITECTURE.md` open decisions are
  resolved through research synthesis and an ADR.
- The agent must be lightweight and must work behind NAT/firewalls
  (it initiates outbound connections; the server must not require
  inbound connections to devices).
- Telemetry collection must be data-minimal by default; anything beyond
  basic health/host metrics must be opt-in per device.
