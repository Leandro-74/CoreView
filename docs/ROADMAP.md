# Roadmap and work breakdown

How the remaining work is split into parts, what each part depends on,
which files it owns, and how parallel work avoids conflicts. GitHub
Issues is the task tracker (one issue per part below); this file is the
map. Update it when a part completes or its scope changes, in the same
commit as the change.

## Status legend

- **Done** — implemented and verified at least by local/VPS smoke tests.
- **Next** — unblocked or unblocked once its dependencies land.
- **Later** — planned phase, not yet to be started.

## Parts

| Part | Issue | Depends on | Main files owned | Gate (done when) |
| --- | --- | --- | --- | --- |
| Base (protocol, store, server API, collector, agent, binaries) | — | — | `internal/*`, `cmd/*` | Done: `go test ./...` passes; smoke tests on Arch Linux and Linux ARM64 VPS |
| P0 — ADRs: transport, stack, enrollment, storage (**Done**) | #1 | — | `docs/adr/`, `docs/ARCHITECTURE.md` | ADR files merged; D1–D4 marked decided |
| P0b — License decision (**Done**) | #5 | — | `LICENSE`, READMEs | License chosen and linked from both READMEs |
| P1 — Device state, events, and read API contract (**Done**) | #6 | #1 (decisions) | `docs/` (contract), no code | State model, event types, per-class timers, and read endpoints frozen in docs |
| P2 — Retention tiers, rollups, cleanup, backup (**Done**) | #7 | #1 (storage) | `internal/store` (migrations) | Late-sample rollups correct in tests; backup/restore round-trip tested |
| P3 — Contact-state derivation and timeline events (**Done**) | #8 | #6, after #7 | `internal/store`, `internal/server` | State/event tests pass for suspend, reboot, network backfill, fleet outage |
| P4 — Agent service install (systemd / Windows Service) (**Done**) | #9 | Protocol v1 freeze (#1) | `internal/agent`, `cmd/coreview-agent` | Agent reports after reboot on Linux; install/uninstall idempotent |
| P5 — Windows agent runtime verification (**Done**) | #2 | Notebook SSH access (external) | Test-only; fixes in `internal/agent`/`internal/collector` if found | Windows agent enrolls and reports; result recorded in `docs/STATUS.md` |
| P6 — Alert rules engine and incident store (**Done**) | #10 | #8 | `internal/store` (migrations), `internal/server`, new alert code | Anti-flap/dedup/silence tests pass; emits `NotificationEvent` to outbox |
| P7 — Notification channels (Telegram, SMTP, webhook) (**Done**) | #11 | #10 (event/outbox interface) | New `internal/notify` package | Fake-transport tests: chunking, retry, HMAC, SSRF rejection, restart recovery |
| P8 — Scheduled reports and external dead-man switch (**Done**) | #12 | #10, #7 | `internal/server`/`internal/report` (new), settings | Fake-clock tests; digests exclude maintenance noise |
| P9 — Dashboard authentication (accounts/sessions) (**Done**) | #13 | #1 (auth decision) | `internal/store` (after #10), new auth files in `internal/server` | Login throttling/session tests pass; agent credentials unaffected |
| P10 — Web dashboard GUI (**Done**) | #4 | #6, #8, #13; #10 for inbox | `internal/webui/*`, `docs/GUI_API.md` | Done: G1–G4 embedded in server binary (`//go:embed`) and verified end-to-end |
| P11 — Release packaging and signed releases (**Done**) | #14 | #1 | `packaging/`, release docs/scripts | Outsider installs from artifacts using only the README; checksums verify |
| P12 — Desktop companion app (Tauri v2, Linux & Windows) (**Done**) | #30 | #9, #28, ADR-0005 | `apps/desktop/` | System tray, local agent enrollment/service control, and read-only viewer dashboard built/tested on Linux & Windows CI |
| P13 — Android agent & viewer app (Kotlin, Compose, WorkManager) | #15 | #6, #28, ADR-0005 | `android/` | App + tests + CI APK build landed; open pending multi-day OEM gap measurements on ≥2 devices |

Umbrella issues: #3 (alerts and reports) is the epic for P6–P8 —
implement in the child issues, not in #3. #4 is P10 itself.

## Dependency graph

```mermaid
flowchart TD
    P0["P0 ADRs #1"] --> P1["P1 State/read contract #6"]
    P0 --> P2["P2 Retention/rollups #7"]
    P1 --> P3["P3 State + events #8"]
    P2 --> P3
    P3 --> P6["P6 Alert engine #10"]
    P6 --> P7["P7 Notify channels #11"]
    P6 --> P8["P8 Reports + dead-man #12"]
    P3 --> P10["P10 GUI #4"]
    P9["P9 Dashboard auth #13"] --> P10
    P0 --> P9
    P0 --> P11["P11 Release packaging #14"]
    P1 --> P13["P13 Android app #15"]
    P4["P4 Agent service install #9"] -. parallel, agent-only .-> P5["P5 Windows verification #2"]
    P4 --> P12["P12 Desktop app (Tauri v2)"]
```

P4, P5, P0b, and P11 (docs/scripts side) can proceed in parallel with
the P1→P3→P6 chain because they own disjoint files.

## GUI sub-parts (inside #4, sequential)

The GUI is handled as a separate workstream by a dedicated interface
agent, consuming only the documented API — never server internals.

- **G1** App shell + device list with contact state and last-seen
  (needs #6 endpoints, #8 states).
- **G2** Device detail: latest metrics, history charts, timeline
  (needs #6, #8; honest "cause unknown live" wording).
- **G3** Incident inbox: ack / snooze / silence / maintenance actions
  (needs #10).
- **G4** Enrollment (QR), device revocation, settings (interval,
  channels with test action), login (needs #13).

## Conflict-avoidance rules

1. **Protocol is a contract.** Wire-format changes require an ADR and a
   protocol version bump, implemented for agent and server in the same
   issue. While a part is in flight, nobody else edits
   `internal/protocol` for a different feature.
2. **Store migrations are sequential and single-owner.** Migration-
   owning parts land in this order: #7 → #8 → #10 → #13. Never edit a
   migration that already merged; add a new one. Each migration is its
   own granular commit.
3. **Server routing is integrator-only.** `internal/server/server.go`
   route registration changes are small and land with the owning part;
   new features prefer new files in the package.
4. **Package ownership.** Agent/collector parts (`internal/agent`,
   `internal/collector`, `cmd/coreview-agent`) do not touch server or
   store code, and vice versa. Notifications live in a new
   `internal/notify` package behind the interface defined in P6.
5. **GUI consumes the contract.** The GUI workstream must not import
   server internals or change API shapes; API gaps go back to the
   owning server part as a contract change (rule 1/2).
6. **Main stays green.** Every push passes `go vet ./...` and
   `go test ./...` on the development system. Granular commits, one
   logical step each; reference the issue (`Refs #N` while in progress,
   `Closes #N` when the part completes).
7. **No secrets in issues, commits, or docs.** Test-device hostnames,
   addresses, users, and keys stay in maintainer-local configuration
   only (see `AGENTS.md`).
8. **Long-running parallel parts** may use a short-lived branch or
   worktree per part, merged in dependency order; short parts commit
   directly to `main` as before.

## Open maintainer decisions (defaults assumed until decided)

- **Dashboard auth model**: **decided in #13** — the bearer admin token
  stays for API/scripts; browser login uses accounts/sessions
  (Argon2id, server-side sessions).
- **Agent-side service probes** (HTTP/TCP/ping from the agent, blocks
  part of #10): decided in the #6 contract.
- **PDF reports**: assumed later phase; P8 ships text/HTML first.
- **Network gear via SNMP** (routers/switches): out of scope unless the
  maintainer says otherwise; revisit as a separate plugin idea.
- **Public status page**: later GUI option, not in G1–G4 by default.
