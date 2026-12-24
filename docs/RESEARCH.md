# Research

Status: **in progress — synthesis pending**. This file collects the
questions, hypotheses, and conclusions of the research phase. External
reports are summarized here once received; raw reports are not pasted
verbatim.

## Research questions

1. What existing self-hosted monitoring tools are closest to CoreView
   (e.g. Uptime Kuma, Beszel, Netdata, Glances, Prometheus + exporters),
   and what should CoreView borrow or avoid?
2. Which agent↔server communication model fits best: agent-initiated
   HTTPS push, MQTT, gRPC, WebSocket, server-pull, or a VPN overlay?
3. How should device states be classified when reports stop (powered
   off, no network, agent crashed, suspended), given that some causes
   look identical from the server?
4. What enrollment/authentication design is both secure and simple
   (pairing codes, QR codes, per-device tokens, mTLS)?
5. Which stack keeps server and agent lightweight and distributable as
   single binaries across Linux, Windows, macOS — and what is honestly
   possible on Android/iOS?
6. How should alerts, scheduled reports, and notifications (email,
   Telegram, webhooks) be designed to avoid alert fatigue?
7. What is the right storage and retention model for a small,
   zero-config, self-hosted deployment?

## Working hypotheses (to validate or discard)

- H1: Agent-initiated periodic HTTPS reports + heartbeats are simpler
  and lighter than a permanent streaming connection or an external
  broker for the MVP.
- H2: A single-binary server with an embedded file database gives the
  easiest zero-config install; an external database can come later.
- H3: "Unreachable since HH:MM" plus agent-reported explanations after
  reconnect is more honest and more useful than guessing causes.
- H4: Notifications should be modular channels behind one interface,
  with email and Telegram first.

## External research reports

Pending. Reports produced by external research models (Gemini, Qwen,
Sonnet) will be compared question by question against the findings above
before any ADR is written. Expect a comparison table here, not a copy of
the raw outputs.

## Synthesis

To be filled after all research inputs are in: conclusions per question,
chosen direction per open decision D1–D7 (see `ARCHITECTURE.md`), and
candidate ADRs.
