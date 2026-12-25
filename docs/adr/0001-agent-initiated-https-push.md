# ADR-0001: Agent-initiated HTTPS push, SSE only to the browser

- Status: Accepted
- Date: 2026-12-24
- Decides: D1 in `docs/ARCHITECTURE.md`
- Issue: #1

## Context

Monitored devices sit behind home routers, NAT, and restrictive
firewalls; the server must never need inbound reach to a device.
Agents also lose connectivity for hours (suspend, travel, dead
zones) and must report later without losing the ability to explain
the gap. The research synthesis in `docs/RESEARCH.md` compared
HTTPS push, MQTT, gRPC streaming, WebSocket, server pull, and VPN
overlays against NAT traversal, footprint, offline behavior, and
operational complexity. Direction converged on agent-initiated
HTTPS push with SSE reserved for the browser; the exact batching
envelope, backoff numbers, and timer values were kept there as
hypotheses for prototype spikes, not adopted constants.

## Decision

1. **Primary transport is agent-initiated HTTPS push**: the agent
   opens outbound connections only (no inbound listener on the
   agent, no permanent agent-to-server stream in the MVP) and POSTs signed
   reports to the server (authentication in ADR-0003). Push polling
   from the server is rejected as primary because it needs inbound
   reach to every device.
2. **No downstream channel to the agent**: ingest responses carry
   server time and the current report interval, and nothing else.
   The server issues no commands and no updates over this channel;
   cadence hints are configuration, never control. The current
   implementation sends one report per request, adopts the
   server-provided interval (default 1 s, bounds 1–3600 s) unless
   locally pinned, and refuses plaintext HTTP off loopback unless
   the operator explicitly opts in or configures TLS.
3. **Idempotency and clock trust**: every report carries
   `(device_id, boot_id, agent_start_id, seq)` and the server
   deduplicates on that tuple (`INSERT OR IGNORE`, duplicate ACKs).
   Only the server `ingest_time` is trusted for last-seen and
   alerting; device `collected_at` is diagnostic, never a reason to
   reject data. Signed-request freshness is bounded separately
   (5 min window at acceptance).
4. **Store-and-forward**: the agent buffers reports in a bounded
   local spool (10 MiB JSONL at acceptance) and deletes only after
   server ACK, oldest first. Aggregated batches, backoff with
   jitter, priority for state/`bye` events over telemetry,
   coalescing under pressure, and loss counting are the accepted
   direction for the #6 contract; none of that exists yet, and any
   wire change needs a protocol version bump under roadmap rule 1.
5. **SSE is server-to-browser only**, for dashboard live views in
   the GUI phase (#4, D6 still open). Battery-friendly device
   reporting never depends on a persistent downstream connection.
6. **TLS placement**: in hardened deployments a reverse proxy
   (Caddy) is the only public component and the app binds
   loopback/private interfaces. That topology is direction, not
   implemented auto-configuration; `X-Forwarded-*` trust must come
   only from the operator's own proxy when it lands.

## Alternatives rejected or deferred

- **MQTT**: deferred to a possible v2. It wins only with frequent
  messages, multiple subscribers, or low-latency server-to-agent
  commands — none is the base case — and adds a broker to operate.
  Its Last Will would only speed up "unresponsive", never name the
  cause.
- **gRPC streaming / persistent WebSocket from the agent**: avoided
  as primary (codegen across targets, keepalive/load-balancer
  friction, no offline queueing for free).
- **Mesh VPN (Tailscale/WireGuard/Headscale)**: an optional
  admin/evidence plane, never a telemetry dependency — except as a
  rendezvous when the server itself has no public endpoint, where
  no direct push can work at all.

## Consequences

- Traverses NAT and proxies on ordinary HTTPS, with one honest
  failure mode the UI must carry everywhere: server-side silence is
  compatible with powered-off, no-network, crashed agent, and
  suspended alike. Live wording is "unresponsive since HH:MM —
  cause unknown"; cause classification is retrospective evidence
  handled by #6/#8, not by this transport.
- No low-latency server-to-agent path exists by design; anything
  needing one must re-open this ADR.
- The 1-second default interval makes the un-batched current wire
  expensive at fleet scale until #6/#7 batching and rollups land;
  that cost is accepted for the base spike and tracked there, not
  hidden.

## References

- `docs/RESEARCH.md` — communication and failure-state synthesis
  and external cross-checks.
- `docs/ARCHITECTURE.md` — D1; `internal/protocol` — wire types and
  signing; `internal/agent` — reporting loop and spool.
