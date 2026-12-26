# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Added

- Repository skeleton: README pair (EN/pt-BR), project `AGENTS.md`,
  `docs/` with index, draft architecture, research notes, and status.
- `.gitignore`, `.gitattributes`, and a fictitious `.env.example`.
- Architecture decision records ADR-0001–ADR-0004 deciding transport,
  stack, enrollment, and storage (D1–D4).
- Project license: Apache-2.0 (`LICENSE`), linked from both READMEs.
- Device state, timeline events, per-class contact timers, and the
  read API frozen in `docs/CONTRACT.md` (#6).
- Tiered retention, metric rollups, hourly cleanup, and `backup` /
  `restore` commands for the server database (#7).
- Contact-state derivation, timeline events, fleet-outage
  correlation, and the frozen read API endpoints (#8).
- Alert rules engine with incident store (ack/snooze/silence),
  anti-noise transitions, and a notification outbox (#10).
- Notification channels (Telegram, SMTP relay, webhook) with
  HMAC/SSRF-guarded webhooks, retry backoff, and channel health (#11).
- Scheduled daily/weekly reports and external dead-man switch (#12).
- Dashboard authentication: Argon2id accounts, server-side sessions,
  login throttling, and password rotation; bearer token kept for
  API/scripts (#13).
- Embedded web dashboard GUI served from the Go binary (light/dark/system
  themes, customizable accent colors, EN/pt-BR locale, device selector
  with status dots, fleet/device overview, interactive SVG metric charts,
  timeline, incident inbox with ack/snooze/silence, alert rules CRUD,
  QR device enrollment, and settings workspace) plus `GET /api/v1/auth/status` (#4).
- Web dashboard refinement: pure achromatic neutral light/dark surfaces,
  dashboard polling unified with `report_interval_seconds`, semantic
  link navigation with URL query state, accessibility and `Intl`
  formatting pass, and backend handoff documentation in `docs/GUI_CHANGES.md` (#16).
