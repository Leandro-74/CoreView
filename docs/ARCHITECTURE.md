# Architecture

Status: D1–D5 and D7 decided by ADR-0001–ADR-0005 in `docs/adr/`; D6
remains open. Decisions become binding only through an ADR there.
Implementation is split into parts with dependencies and file-boundary
rules in `docs/ROADMAP.md`.

## Concept

CoreView is a self-hosted monitoring system with two parts:

1. A **server** that hosts a web dashboard, stores device state, evaluates
   alerts, and sends notifications (email, Telegram, webhooks).
2. **Agents** — a lightweight program installed on each monitored device
   (server, notebook, phone).

The working hypothesis is that the agent initiates outbound connections to
the server. This matters because devices are often behind home routers,
NAT, or restrictive firewalls where the server cannot reach them inbound.

## Preliminary components

| Component | Responsibility (hypothesis) |
| --- | --- |
| Agent | Collect basic health data, send heartbeats, buffer data while offline |
| Server | Receive reports, track last-seen state, expose the dashboard API |
| Storage | Latest state per device plus a bounded history of events/metrics |
| Notifier | Modular channels: email, Telegram, generic webhook |
| Dashboard | Web UI showing current state and recent history per device |

## Device state: the hard part

The server can only observe reports arriving (or not arriving). Some
failure causes are indistinguishable from the server's side:

| Situation | What the server sees | Distinguishable? |
| --- | --- | --- |
| Device online, agent running | Regular heartbeats/reports | Yes |
| Device powered off | Heartbeats stop | No — same view as network loss |
| Device lost internet / network down | Heartbeats stop | No — same view as powered off |
| Device suspended/sleeping | Heartbeats stop (or gap) | Partially, via timing patterns |
| Agent process crashed/stopped | Heartbeats stop, device may still respond to network probes | Only with extra probes |
| Server unreachable from device | Agent-side failure; server sees nothing | Agent can report it after reconnecting |

Honest design implication: the dashboard should say **"unreachable — no
report since HH:MM"** instead of inventing a cause. When the agent
reconnects, it can report what happened on its side (reboot, network loss,
agent restart), which turns the unknown into a recorded explanation.

## Invariants under study

- The agent connects outbound only; the server never needs inbound access
  to devices.
- The agent runs with the least privilege needed for basic metrics.
- Loss of connectivity must not lose the device's ability to report later
  (store-and-forward while offline, with bounded local storage).
- Secrets live only in local `.env`/config files, never in the repository.
- Telemetry is data-minimal by default; richer collection is opt-in.

## Open decisions

| ID | Decision | Why it matters |
| --- | --- | --- |
| D1 | Transport: HTTPS push, MQTT, gRPC, WebSocket, or other (**decided: ADR-0001**) | NAT traversal, footprint, complexity, offline behavior |
| D2 | Languages/stack for server and agent (possibly different) (**decided: ADR-0002**) | Single-binary distribution, OS coverage, footprint |
| D3 | Device enrollment and authentication (pairing code, QR, tokens, mTLS) (**decided: ADR-0003**) | Security vs. ease of onboarding, revocation |
| D4 | Storage: embedded file database vs. external database (**decided: ADR-0004**) | Zero-config install vs. scale |
| D5 | Platform strategy: Linux + Windows now, Android later; macOS/iOS out of scope (**decided: ADR-0005**) | Background execution limits, especially on Android |
| D6 | Dashboard real-time strategy (SSE, WebSocket, polling) | Simplicity and resource use |
| D7 | Packaging and client apps: Tauri v2 desktop + `coreview-agent` service, Android Kotlin/Compose, release archives/installers (**decided: ADR-0005**) | "Easy to use" for non-experts |

## Timing and interface decisions (base implementation)

- Default report interval: **1 second**, configurable on the server via
  the settings API (the future dashboard edits it there); ingest
  responses carry the current interval and the agent adapts.
- The embedded web dashboard GUI (`internal/webui/`) is served directly by
  the Go binary alongside the API, consuming the documented read, admin,
  alerting, and auth endpoints (`docs/GUI_API.md`).
- Device state, timeline events, per-class timers, and the read API
  shapes are frozen in `docs/CONTRACT.md` (#6); implementation in #8+.

## Non-goals (for now)

- macOS and iOS support (explicit maintainer decision; do not add
  code paths for either platform).
- Replacing full observability stacks (metrics platform, log pipeline,
  APM) — CoreView targets host/device health and presence.
- Requiring cloud accounts or third-party SaaS to operate.
- Hard-coding one person's network setup; deployments vary from LAN-only
  to a public VPS.
