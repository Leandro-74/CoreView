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

Partial. Conclusions per question, chosen direction per open decision
D1–D7 (see `ARCHITECTURE.md`), and candidate ADRs are filled in as each
research front returns. Nothing below is accepted until cross-checked
against the external reports.

Maintainer decision (2026-12-24): **macOS and iOS are out of scope** and
will not be supported; Android is a later phase. Mentions of macOS/iOS
below are the historical research record only. Default report interval
is 1 second, server-configurable; the base implementation has no GUI.

### Existing tools landscape (internal research, received)

The market splits into three tracks, none of which covers CoreView's
combination well: (1) external uptime (Uptime Kuma, Gatus) without host
metrics; (2) host metrics via agent (Beszel, Nezha, Glances, Netdata),
focused on Linux servers, without an Android agent; (3) full platforms
(Prometheus+Grafana, Zabbix, Checkmk, LibreNMS), powerful but heavy to
configure and operate. The gaps a lightweight tool can own: Android as a
first-class monitored device, intermittent fleets behind NAT, and a
scheduled consolidated digest (daily/weekly) over email/Telegram.

- **Beszel (MIT) — closest reference.** Hub + agent; the agent opens an
  outbound WebSocket to the hub with a token and a machine fingerprint,
  so it works behind NAT with no inbound port. Single-binary hub
  (PocketBase), reported agent footprint around 8 MB RAM. No Android
  agent, short retention by design, no scheduled reports. Steal the
  hub/agent design and agent-side probes; avoid coupling to PocketBase
  if CoreView wants its own data model.
- **Uptime Kuma (MIT).** Agentless pull (HTTP/TCP/ping/DNS) plus push
  heartbeat monitors for jobs, public status pages, 90+ notification
  channels, one container with SQLite. No host CPU/RAM/disk metrics and
  no scheduled digest. Steal status-page UX, push monitors, and the
  notification catalog ergonomics.
- **Netdata.** Per-second local collection with child→parent streaming
  and offline-capable alerting, but roughly 200 MB RAM and 4 GiB disk
  per node by default, a split license (proprietary modern UI), mobile
  apps as viewers only, and scheduled reports only in its cloud.
- **Glances (LGPL-3.0).** Excellent real-time host view, but history is
  in-memory (~1 h) and alerting is a shell command, not a system.
- **Prometheus stack (Apache-2.0).** The pull model needs inbound reach
  to every target, which conflicts with NAT fleets; `node_exporter` has
  no Android support. Steal `up`/dead-man semantics and the
  detection/delivery separation (rules vs. Alertmanager grouping,
  dedup, silences); avoid PromQL/YAML as the MVP alert language and do
  not require Grafana.
- **Zabbix (AGPLv3).** Active agent + proxy with local buffering is the
  right shape for bad links, and it is the only full self-hosted stack
  with native scheduled PDF reports — at the cost of server + database
  + PHP frontend + web service. Steal media-type templates and
  first-class scheduled reports; avoid the stack as a starting point.
- **LibreNMS / Checkmk.** SNMP-centric network monitoring (LibreNMS)
  and open-core with push agents/auto-update locked in paid editions
  (Checkmk): useful references, wrong center of gravity for the MVP.
- **Nezha (Apache-2.0).** Direct Beszel competitor whose agents run
  checks from behind NAT — but its web terminal, file manager, and
  remote tasks are explicitly **out of scope** for CoreView's MVP
  trust boundary (read-only, data-minimal agent).
- **Excluded with justification:** Wazuh (SIEM/HIDS; its indexer dominates
  cost/operations) and Fleet/osquery (on-demand SQL inventory/MDM, not
  time-series uptime/metrics or alerting). At most future integrations
  via webhook.

Top lessons: (1) outbound agent metrics plus an external probe/dead-man
witness are both needed — neither alone detects the other's death;
(2) start read-only, data-minimal, and modular, refusing scope creep
(SNMP suites, terminals, MDM, HIDS) into the base agent; (3) alerting
and scheduled reporting are the product, not add-ons — a silent pipeline
must never look like "all green".

### Security and enrollment (internal research, received)

- **Enrollment flow**: a QR code is only transport, not authentication.
  An authenticated admin generates a single-use pairing code (≥128-bit
  entropy, ~10 min TTL, stored hashed, rate-limited). The QR carries the
  one-time code plus the server URL and the fingerprint of the server's
  public key (the agent pins it after pairing, mitigating fake-server
  attacks via rogue DHCP/DNS on a LAN). The agent generates a local
  keypair — Android Keystore (non-exportable) on Android, a `0600` file
  or TPM where available on desktop — proves possession, and the server
  stores the device fingerprint + public key. A typable code is the
  headless-Linux fallback. Revoking an enrollment code and revoking a
  registered device are distinct operations (Tailscale's auth-key lesson).
- **Durable credential**: MVP emits a per-device random token (256-bit,
  only its hash stored server-side), scoped to ingest for that device
  only, revocable in one click with immediate disconnect. Hardened mode
  migrates the same pairing UX to mTLS with short-lived client
  certificates (30–90 days, auto-renewal) on a separate agent hostname;
  the dashboard hostname never requires a client certificate.
- **Dashboard authentication is separate from agent credentials**:
  first-run account only, Argon2id password (≥15 chars) with passkeys
  (optional in MVP, mandatory or OIDC via `forward_auth` in hardened
  mode), throttling per account and per IP with generic errors, and
  server-side sessions (Secure/HttpOnly/SameSite cookies, hashed session
  IDs, rotation on privilege change, idle/absolute timeouts). Agent
  tokens never travel in URLs.
- **TLS**: prefer a reverse proxy (Caddy) as the only public component —
  Automatic HTTPS for public names, internal CA for LAN names — with the
  app bound to loopback/private interfaces. Built-in autocert needs
  public 80/443, a persistent cert cache, and a mandatory host
  allowlist, and cannot serve LAN IPs. `X-Forwarded-*` headers are only
  trusted from the operator's own proxy.
- **Agent privilege**: dedicated unprivileged user by default (the
  `node_exporter` policy: no external commands, no root for basic
  collectors), hardened systemd unit (`DynamicUser`, `NoNewPrivileges`,
  `ProtectSystem=strict`, empty `CapabilityBoundingSet`, seccomp filter,
  restricted address families). Anything privileged (Docker socket,
  SMART, eBPF) is opt-in via a separate minimal helper, never the whole
  agent as root/SYSTEM. Secrets at rest: DPAPI/Keychain/Keystore per OS.
- **Android limits are a product constraint**: since Android 14,
  foreground services need a declared type, and the default battery
  "Optimized" mode defers/kills background work ("Restricted" blocks
  almost everything). Onboarding must ask the user for "Unrestricted"
  battery explicitly, the server must treat gaps as *stale* rather than
  *dead*, and real-time on Android is best-effort by design.
- **Privacy defaults**: aggregate host metrics only (CPU, RAM, disk,
  network throughput, uptime, battery %). Never collect process command
  lines/args/env, installed-app lists, location, or per-connection flows
  by default; each is granular opt-in per device.
- **Threat model highlights**: fake telemetry (per-device credential +
  strict schema/size/rate validation; telemetry is untrusted input —
  unescaped rendering is stored XSS), agent→server pivot (ingest accepts
  only that device's telemetry; no admin routes; no server-issued
  commands in the MVP), server→agent pivot (no updates over the telemetry
  channel), and credential theft (hash-only storage, 1-click revocation,
  anomaly logging). LAN deployments face rogue-DHCP/DNS fake servers;
  public VPS deployments face enrollment abuse and ingest floods.
- **Supply chain**: signed releases (Cosign/Sigstore keyless or an
  offline Ed25519/minisign key; checksums alone do not prove origin),
  SLSA provenance as a later phase, and **no auto-update in the MVP** —
  a compromised update server is fleet-wide RCE. If auto-update ever
  exists: pinned signature verification, anti-rollback, separate
  privileged updater, staged rollout.

### Agent↔server communication and failure states (internal research, received)

**Recommended direction (candidate for ADR, D1/D3/D6): agent-initiated
HTTPS push (REST/JSON) plus SSE from server to the *browser*.** The
agent only makes outbound connections (port 443), which traverses NAT
and proxies; SSE decouples dashboard real-time updates from device
battery. MQTT is deferred to a possible v2 (it only wins with frequent
messages, multiple subscribers, or low-latency server→agent commands —
none are the base case; it also adds a broker to operate). gRPC
streaming is avoided as the primary path (codegen across four OSes,
keepalive/LB friction, no offline queueing for free). Prometheus-style
pull cannot be primary because it requires inbound reach to devices
behind NAT. A mesh VPN (Tailscale/WireGuard/Headscale) is an optional
admin/evidence plane, never a telemetry dependency — except as a
rendezvous/relay when the server itself sits behind CGNAT with no
public endpoint, where no direct push can work at all.

Mechanics of the recommended model:

- The agent samples locally but sends aggregated batches (desktop
  target 30–60 s; Android opportunistic, ~15 min when screen-on/charging).
  The heartbeat is a cheap status POST whose response carries server
  time and any pending commands — no persistent downstream channel.
- Every payload carries `(device_id, boot_id, seq)` with a persisted
  monotonic `seq` per boot, plus wall/monotonic/uptime diagnostics,
  recent connection-error classes, and suspend counters. The server is
  idempotent on `(boot_id, seq)` and uses only its own `ingest_time` for
  last-seen and alerting; device clocks are diagnostics, never trusted
  and never a reason to reject data (flag clock skew instead).
- Offline buffering is a local bounded outbox (e.g. SQLite WAL): delete
  only after server ACK, exponential backoff with jitter, priority for
  `bye`/state events over telemetry (telemetry may coalesce to the
  newest snapshot under pressure).

**Failure states — the fundamental limit.** From the server, silence is
one bit compatible with every cause (powered off, no network, agent
crashed, suspended, Android Doze, server/DNS/TLS down). Live, "powered
off" vs. "no network" are indistinguishable; MQTT's Last Will only
speeds up the conclusion and distinguishes graceful from ungraceful
disconnects, never the cause. The design therefore keeps three
separate axes in the UI/data model:

1. **Contact state** (server-observed): `unknown_never_seen → online ⇄
   late → unresponsive`, plus terminal `gracefully_off` (only via an
   agent `bye`), `paused_expected` (user maintenance/routine-off
   windows), and `retired`.
2. **Cause classification** (inference with confidence): unknown,
   confirmed graceful shutdown, agent-reported network/server
   unreachable, agent restarted within same boot, confirmed suspend,
   reboot, server-correlated outage, probable Android Doze.
3. **Evidence**: `bye` payloads, agent connection-error logs, suspend
   counters, `boot_id` changes. Most evidence is retrospective — it
   arrives on reconnect, and the server then reclassifies the past
   interval (e.g. "no network 10:02–10:40, agent alive") without
   rewriting that it was "unresponsive" at the time.

Honest live wording is therefore "unresponsive since HH:MM — cause
unknown", never a guessed cause. Suggested timers per device class
(alert only after the last column; exit fast on a valid beat but require
one stable beat to resolve, for anti-flap):

| Device class | Target period | `late` after | `unresponsive` after | Alert after |
| --- | --- | --- | --- | --- |
| Server (Linux/Win/macOS, always on) | 30 s | ~60 s | ~2.5 min | 5 min |
| Notebook/desktop | 60 s | ~2 min | ~5 min | 10 min |
| Android | opportunistic ~15 min | ~45 min | ~4 h | 12–24 h (configurable) |

Android must never be marked down within the first hour without an
explicit battery exemption — Doze gaps are normal. Fleet correlation
(many agents silent together, plus the server's own boot log) reclassifies
individual outages as a probable server/link outage and suppresses
per-device alerts. A supervisor (systemd/launchd/Windows service
recovery) restarting the agent is essential: without it, a crashed agent
is silent forever.

### Stack and footprint (internal research, received)

**Recommended candidate for ADR (D2/D4/D5/D6/D7): Go for both server and
desktop agent, single static binaries (`CGO_ENABLED=0`), SQLite embedded
in the server, frontend embedded with `go:embed`, HTTPS batch push from
agent to server, SSE from server to browser.**

- **Server:** Go standard `net/http`, `modernc.org/sqlite` (cgo-free
  SQLite), embedded static frontend, SSE for live views. Wins on
  operations (one-file install on a Pi or small VPS, no Docker/pip/npm
  prerequisite), not raw performance.
- **Desktop agent:** same Go codebase, `gopsutil` for OS metrics
  (pure Go, no cgo: `/proc` on Linux, sysctl on macOS, WMI on Windows),
  `kardianos/service` for one API across systemd/Windows Service/
  launchd, basic collection every 30–60 s sent in batches. The real CPU
  cost is collection frequency (e.g. enumerating all processes), not the
  language — process lists are opt-in and slower-interval.
- **Why Go over the alternatives** (public benchmark ranges, order of
  magnitude only): idle RAM roughly Go 5–21 MB, Rust 2.6–7 MB, Python
  50–253 MB, Node 29–162 MB; .NET NativeAOT is competitive (~11 MB) but
  publish must run on the target OS. Cross-compilation is trivial in Go
  (`GOOS`/`GOARCH`, e.g. Linux/arm64 for Pi 4/5) versus Rust's
  musl-linker/sysroot setup per target; Python has no native static
  binary (PyInstaller `--onefile` extracts to temp and draws antivirus
  false positives) and Node SEA binaries are 103–142 MB, dynamic, and
  per-platform. Rust end-to-end (Axum/Tokio + `rusqlite`/`sysinfo`) is
  the credible alternative — justified only if the team is already
  Rust-fluent or sub-5 MB becomes a hard requirement; a later agent
  rewrite in Rust remains possible once the protocol stabilizes.
- **Footprint targets (MVP contract):** desktop agent ≤15 MB idle RSS
  median (≤30 MB peak during collect+send), stripped binary ≤12 MB,
  ≤0.5% of one core at 30 s collection, startup <200 ms; server on Pi 4
  ≤30 MB idle, ≤64 MB with 100 agents at 30 s batched, ≤25 MB binary
  including UI; basic payload ≤~2 KB per collection (gzip above that).
- **Storage:** SQLite (WAL, single file) from day one — backup via the
  SQLite backup API or `VACUUM INTO`, never by copying the live WAL
  database file naively — and WAL writes must be batched transactionally
  (per-row commits destroy SD-card wear budgets on a Pi). Design for graduation: standard
  SQL behind a repository layer, `busy_timeout`, tiered retention.
  Graduate to PostgreSQL on concrete signals: need for multiple servers
  sharing one database/HA, `database is locked` under normal load,
  >300–500 sustained tx/s even batched, >20–50 GB despite retention, or
  long analytic queries stalling checkpoints. Driver choice
  (`modernc` pure-Go vs cgo `mattn`) is a spike: `modernc` is ~1.4–2×
  slower, irrelevant at this scale, while cgo silently breaks
  macOS→Linux cross-compilation.
- **Frontend:** embedded in the binary (no separate UI server, no CORS,
  UI version atomic with backend). MVP shape: server-rendered pages with
  htmx for CRUD/configuration, SSE for live metric fragments, vanilla
  canvas/uPlot only for charts; polling as SSE fallback. No SPA
  framework unless interactive charts come to dominate.
- **Packaging:** binary + built-in `install`/`uninstall` service setup,
  config under `/etc/coreview` (or `%ProgramData%\CoreView` on Windows),
  release matrix `linux/amd64`, `linux/arm64`, `windows/amd64`,
  `darwin/amd64+arm64` with SHA-256 checksums. Docker Compose is a
  server-only convenience, never for the agent. Unsigned binaries
  trigger SmartScreen/Gatekeeper warnings — accepted consciously for
  the MVP, code signing is an explicit later phase.
- **Android (phase 2):** native Kotlin + Foreground Service is the only
  sanctioned path — declared FGS type required since Android 14,
  `dataSync` capped at 6 h per 24 h since Android 15, aggressive OEM
  process killers (Samsung sleeping apps, Xiaomi autostart/lock), and
  Android 13+ notification permission denied by default (the service
  looks silently stuck). Legitimately collectable: battery, storage,
  traffic totals, own memory, model/OS, uptime — no other apps'
  CPU/process lists, and `gopsutil` does not run on Android, so the
  collector is separate Kotlin code. Termux is rejected as a product
  (no background guarantees, phantom-process limits); a shared
  Go/Rust core via gomobile/FFI only reuses protocol/retry logic and
  does not solve lifecycle — deferred.
- **iOS:** no agent, ever — background refresh is opportunistic (minutes
  to hours, system-decided) and silent push is rate-limited and dead
  after force-quit, so periodic heartbeats do not exist there. Viewer
  (responsive web/PWA) only.
- **Desktop limits:** Windows service install needs admin; macOS deep
  metrics may need Full Disk Access (TCC/SIP) and distribution beyond
  developers needs notarization.
- **Spikes before the ADR:** `modernc` vs `mattn` on a Pi with real
  batched telemetry; `gopsutil` metric quality/cost on Windows/macOS
  (including process-list cost); `kardianos/service` launchd/TCC
  behavior on macOS; an Android FGS prototype across Pixel + Samsung +
  Xiaomi measuring real gaps; SQLite write volume on Pi/SD with
  batching + rollups to fix default retention.

### Alerts, reports, and notifications (internal research, received)

- **Rule model**: evaluate at the server from received metrics, service
  checks, and heartbeat loss. Rule types: metric thresholds (only where
  the metric exists on that device), service up/down, heartbeat loss
  with grace period per device profile (servers vs. sleeping
  notebooks/phones). Severities suffice at three levels for the MVP:
  `info`, `warning`, `critical`.
- **Anti-noise state machine** (borrow from Alertmanager/Grafana rather
  than inventing): `pending → firing → resolved` with a sustained
  duration (`for`) before notifying, hysteresis between fire and
  recovery thresholds, `keep_firing_for`, deduplication by stable
  fingerprint (rule + device + dimension), grouping with timers
  (e.g. `group_wait` 30s, `group_interval` 5m, `repeat_interval` 4h),
  and inhibition (host down suppresses that host's metric alerts).
- **Ack vs. snooze vs. silence must stay distinct**: ack means a human
  saw it; silence/snooze suppresses notifications for a bounded window
  with a mandatory end time and reason; maintenance windows are planned
  suppressions. Alert evaluation never stops during suppression.
- **Notification channels are modular** behind one interface
  (`validate`/`test`/`send` per channel type), with a persistent outbox
  (write before send, retry with backoff, delivery log):
  - Telegram: Bot API text limit is 4096 characters (1024 for media
    captions), so renderers must chunk long digests; documents up to
    50 MB allow PDF reports as attachments; honor `429`/retry-after.
  - Email: CoreView is only an SMTP *client* pointing at an external
    relay/smarthost — never an embedded mail server. Self-hosted
    sending in practice needs SPF/DKIM alignment at the provider;
    accepted-by-relay still does not guarantee inbox delivery.
  - Webhook: generic JSON POST with templates and backoff; signing
    (HMAC) is a later phase.
- **Reports**: build a structured `Report` object and render per channel
  (`text` for Telegram, `html`/text for email; PDF later). MVP reports:
  daily digest of open/pending incidents, weekly uptime summary.
  No headless-browser dashboard screenshots in the MVP.
- **Retention tiers** (storage-agnostic): raw samples 7–14 days,
  5-minute rollups (average *and* maximum) ~90 days, hourly/daily
  rollups 12–24 months, events/incidents at least 1 year. Keeping the
  maximum matters because averages hide the peaks that fired alerts.
- **Dead-man switch for the server itself**: a down CoreView server
  cannot notify anyone, so the server should optionally ping an
  external watchdog (healthchecks.io-style pattern, as in Beszel's
  heartbeat feature) located outside the monitored site.
- **Dashboard UX patterns**: incident inbox ordered by unacknowledged
  firings, per-device timeline including notification deliveries, and
  an internal status view first (public status page later).
- **Deferred past the MVP**: escalation/on-call routing, recurring
  mute timings, public multi-domain status pages, PDF-with-charts
  reports, Telegram inline ack/silence buttons (needs an authenticated
  webhook receiver), native mobile push, anomaly detection.

Sources: Alertmanager and Prometheus alerting docs; Grafana alerting
(silences, recovery thresholds, reporting); Beszel notifications and
heartbeat docs; Uptime Kuma maintenance/status-page docs; Telegram Bot
API (`sendMessage`, `sendDocument`); Gmail sender requirements;
healthchecks.io cron monitoring docs.

### External report 3 cross-check (received, model not identified in the document)

Overall: strong convergence with the internal synthesis on direction
(HTTPS batch push + SSE, Go + SQLite WAL + embedded UI, honest failure
states with retrospective reclassification, modular channels, no remote
execution/terminal/auto-update in the MVP, Linux-first agent). Treat
its exact numbers as organized hypotheses, not evidence: the language
benchmark rests on a single 2024 hello-world test, several footprint
figures are user reports, timers/thresholds are author-chosen design
parameters, and its RSS targets are internally inconsistent (agent
≤20 MB vs <25 MB). Direction: high confidence. Exact values:
medium-low until revalidated or measured in a prototype.

Adopt or prototype from this report:

- **Two-monotonic-clock suspend forensics** (the most valuable addition):
  compare a clock that includes suspend against one that excludes it —
  Linux `CLOCK_BOOTTIME` (or `/proc/uptime`) vs `CLOCK_MONOTONIC`,
  Windows `GetTickCount64` vs `QueryUnbiasedInterruptTime`, macOS
  `mach_continuous_time` vs `mach_absolute_time`. A large wall-clock gap
  with a small monotonic gap indicates suspend; a changed `boot_id`
  indicates reboot. Add these diagnostics to the spike list; account for
  NTP adjustments and VM/container time namespaces.
- **Resolve after 2 consecutive valid beats** — a clearer anti-flap rule
  than the internal wording; adopt as the candidate rule.
- **Quantified fleet-correlation heuristic**: >70% of devices silent
  within the same 2 min window ⇒ probable server/link outage. Use only
  as a tunable starting heuristic, not a fact.
- **Concrete starter alert thresholds** (e.g. disk/CPU/memory/battery/
  temperature with hysteresis and cooldowns) as draft defaults to be
  tuned — only evaluable at a sample cadence finer than the threshold
  duration, which excludes e.g. 15 min Android samples.
- **MVP exit criteria** as candidate acceptance tests: ≥14 days with ≥5
  real devices (including a suspending notebook and an Android device),
  <1 false-offline per device-week, enrollment <2 min, 1 h network chaos
  with backfill and no duplicate alerts, verified backup restore.
- **Legal grounding for data minimization** (Brazilian LGPD, Lei
  13.709/2018, art. 6º III — necessity): collect only what serves the
  stated purpose; keep SSID, public IP, and geolocation out of defaults.
- **Optional Prometheus `/metrics` export in a later phase** for users
  who already run Grafana, without coupling the MVP to it.

Internal positions retained after divergence review:

- **Enrollment/security**: one-time code ≥128-bit entropy, TTL ~10 min,
  stored hashed; agent-generated local keypair with proof of possession;
  server public-key fingerprint pinned via the QR code (mitigates
  fake-server attacks). The report's ~40-bit short code, hub-issued
  durable secret, and 24–72 h mTLS certificates are rejected as too
  fragile for offline/suspended devices. Dashboard: Argon2id, server-side
  rotating sessions, passkeys; Caddy as the only public component in
  hardened mode. The report's claim about Let's Encrypt IP certificates
  (2026) must be revalidated before it changes any LAN-TLS decision.
- **Idempotency key** is `(boot_id, seq)`, not `(device_id, seq)`, which
  collides when `seq` resets on reboot. Server `ingest_time` remains the
  only trusted clock.
- **Android timers stay conservative** (late ~45 min, unresponsive ~4 h,
  alert after 12–24 h configurable), not the report's ~90 min/~3 h:
  Doze gaps are normal and must be measured (p95 by OEM) in a prototype.
  Termux stays rejected as a product; iOS Shortcuts automation is an
  unproven hypothesis, not a plan — baseline remains viewer-only.
- **SQLite**: transactional batching and SD-wear discipline plus explicit
  PostgreSQL graduation criteria are retained over extrapolating
  "<100K hits/day" web-serving figures, and over weekly `VACUUM`.
- **Frontend**: server-rendered + htmx retained (the report itself calls
  htmx lighter, with zero JS build chain); named Go libraries
  (`modernc.org/sqlite`, `gopsutil`, `kardianos/service`) retained.
- **Packaging/trust**: no unverified `curl | sh` enrollment, signed
  releases and no auto-update in the MVP; `armv7` only with a real
  hardware smoke test. License claims affecting code reuse (e.g. Nezha
  agent license, Zabbix AGPLv3 since 7.0) are single-source in the
  report and must be checked directly in the upstream repositories
  before copying any code.
- The report's optional LAN health-probe idea is acceptable only as a
  hub-side probe (same-L2 ARP/ICMP as orthogonal evidence); an inbound
  listener port on the agent would break the outbound-only invariant
  and is not adopted.

### External report 2 cross-check (received, model not identified in the document)

Overall: direction again convergent (HTTPS push, Go + SQLite WAL, SSE,
QR/one-time enrollment exchanging for a 256-bit per-device token,
mTLS 30–90 days as hardened mode, least-privilege agent, tiered
retention keeping max). Factual reliability is medium-low: several
"[verified]" items rest on 2026 SEO blogs without methodology, and it
has internal inconsistencies (proof-of-possession phased as phase 2 in
one section and phase 3 in another; PostgreSQL threshold >200 vs
>200–500 devices; a unified mobile profile contradicting its own iOS
section). Merge as a menu of mechanisms to prototype, keeping the
internal synthesis where it diverges with stronger justification.
Flagged claims needing primary-source checks before any ADR cites them:
Netdata "~0.6 bytes/sample", Gmail "~100/day via SMTP" (its own cited
thread title says 500), DigitalOcean blocking ports 465/587 by default,
SSE over HTTP/2 "100 streams" as a universal constant, a 2012 MQTT
battery study, and a load-bearing Nezha RCE advisory cited without
CVE/CVSS (the zero-RCE *design* stands regardless; the *fact* needs a
primary fetch first).

Adopt or prototype from this report:

- **Concrete OS sleep/shutdown hooks** (removes the internal "generic
  `bye`" vagueness): Linux D-Bus `PrepareForSleep` plus a delay
  inhibitor released after the final POST (proposed 1–2 s timeout),
  Windows `WM_POWERBROADCAST`/`PBT_APMSUSPEND`, macOS
  `willSleepNotification`. Caveat from the report's own open questions:
  Wi-Fi may drop before the hook delivers — measure delivery rate per OS.
- **Linux shutdown disambiguation**: on SIGTERM, query logind's
  `PreparingForShutdown` to distinguish system shutdown from agent stop.
- **Quantified ingest envelope as starting hypothesis**: offline buffer
  cap 10 MB/24 h, chunks ≤100 samples or 256 KB/request, backoff
  5→60 s with jitter, `batch_id` UUIDv7 + monotonic sequence. Retained
  over blind FIFO discard: `bye`/state events keep priority and telemetry
  may coalesce; delete only after ACK.
- **SQLite PRAGMA recipe to prototype**: `synchronous=NORMAL`,
  `busy_timeout=5000`, `foreign_keys=ON`, bounded `cache_size`.
- **Webhook SSRF as a named threat** (absent internally): on a public
  VPS, block link-local/metadata and private targets unless the admin
  explicitly allows them, 10 s timeout, HMAC signature header in the
  initial design — not a later phase.
- **Provider-quota awareness for channels** as a category (Telegram
  per-chat/group rates, SMTP relay limits): numbers must be revalidated
  against primary sources; the category itself is adopted.
- **Consolidated `FLAPPING` state** (>3 transitions/15 min ⇒ one alert,
  pause): concrete anti-flap add-on; exact numbers are hypotheses.
- **Adaptive live-view cadence** via a response header
  (`X-CoreView-Interval: 5` for 2 min when a human opens live view):
  cadence only, never commands; battery/backoff interaction unmeasured —
  phase-2 spike, not MVP.
- **Platform traps**: avoid kernel-driver temperature tools on Windows
  (e.g. WinRing0-based monitors); Windows Modern Standby (S0ix) suspends
  gradually; on macOS the agent is a LaunchDaemon, not a normal app
  subject to App Nap.
- **Definition of Done candidates** (merged with report 3's): 14 days /
  ≥5 real devices, zero false positives from announced suspend, drain
  2 h offline without duplicates or `SQLITE_BUSY`, install <5 min.
- Useful references the internal research missed: Komari (minimal Rust
  community agent) and Home Assistant Companion (WorkManager +
  event-driven mobile pattern).

Internal positions retained, plus one revision:

- **Android mechanism revised**: default is WorkManager-periodic
  (15–30 min) + event receivers, **without** a permanent foreground
  service; FGS becomes an explicit opt-in "unrestricted battery" mode
  for fixed/plugged devices. This supersedes the internal phrasing
  "Kotlin + Foreground Service is the only sanctioned path" — at a
  15 min cadence a permanent FGS buys little (6 h/24 h `dataSync` cap,
  OEM killers, denied-by-default notification permission) and
  WorkManager + events is the proven pattern. Conservative alert grace
  (12–24 h configurable) is retained over the report's 120 min
  unresponsive threshold; iOS Shortcuts events remain a spike hypothesis
  (reliability unsourced), baseline viewer-only.
- **State model**: the internal three-axis model (contact × cause ×
  evidence) is retained over the report's single-state enum
  (ONLINE/STALE/UNREACHABLE/SLEEPING/...), which mixes observation with
  cause and has no place for planned-off/maintenance. The report's UX
  microcopy labels can be reused on top of the three-axis model.
- **Enrollment**: proof-of-possession with an agent-generated keypair at
  enrollment time is retained (cheap, kills token replay) over the
  report's token-only MVP with optional Ed25519 later.
- **TLS**: Caddy reverse proxy as the only public component is retained
  over "embedded ACME **or** Caddy" without the checklist (public
  80/443, persistent cache, mandatory host allowlist).
- **Frontend**: server-rendered + htmx retained over an embedded SPA
  sized by an unsourced <150 KB estimate.
- **Agent language**: Go-first retained over giving Rust equal billing
  on a single anecdotal footprint report; Rust remains a possible later
  agent rewrite.
- **Retention/PostgreSQL**: internal retention windows (including an
  events tier ≥1 year) and graduation by measured signals are retained
  over device-count thresholds; the report's disk sizing
  (~85–110 MiB/20 devices/year) is an optimistic hypothesis for the
  spike, not a fact.
- **Dead-man switch**: the external watchdog is retained; the report's
  DNS/HTTP canary only runs while the server is alive, so a dead server
  would stay invisible under its design.

### External report 1 cross-check (received, model not identified in the document)

Overall: direction convergent again, and the most transparent of the
three about uncertainty (it separates verified from conjectured items
and admits no prototype was built). A spot-check of its most
surprising claims found them real (a Raspberry Pi 5 Go-vs-Rust
benchmark on arXiv, Let's Encrypt IP certificates valid 160 h since
January 2026, Android `dataSync` 6 h/24 h cap, WireGuard's 25 s
keepalive recommendation, RFC 10027/BCP 247) — the weakness is
secondary sourcing (a Beszel fork instead of upstream, blog-reported
footprints measured with incompatible methods, single-source Netdata
numbers the cited repository does not document) plus conjectured
thresholds and timelines. Enter its numbers in ADRs only as dated
hypotheses (24/12/2026), never as established facts.

Adopt, correct, or prototype from this report:

- **WAL backup correction (adopted; internal text fixed)**. Backups use
  the SQLite backup API or `VACUUM INTO`. Copying the live WAL database
  file without checkpoint/API can corrupt the backup.
- **Idempotency key refined**: `(device_id, agent_start_id, seq)` from
  this report combined with the internal `boot_id` and suspend-clock
  diagnostics gives the candidate key
  `(device_id, boot_id, agent_start_id, seq)`, which also supports the
  "same boot, agent restarted without samples ⇒ agent stopped" diagnosis.
- **Quantified protocol envelope** (converges with report 2): batches up
  to ~500 samples, buffer 24 h/10 MB with loss counting, backoff
  5 s→5 min with ±20% jitter, current heartbeat prioritized over backlog,
  bandwidth budget ~1.5 KB per 30 s ≈ 4.3 MB/day ≈ 130 MB/month. The
  internal priority/coalescing policy is retained over blind
  drop-oldest (which can discard exactly the `bye`/state events that
  explain an absence).
- **Two Android modes with separate timer profiles**: economical
  WorkManager-only (15 min period; alert only after ~24 h) vs. opt-in
  persistent foreground-service mode (much tighter timers, alert after
  ~6 h). Combined with report 2, this supersedes the internal single
  "opportunistic" profile: timers are per-mode, and the persistent mode
  is explicit opt-in, never the default.
- **Contact timers vs. alert timers for suspend-prone devices**: a
  notebook may go `unresponsive` within minutes in the dashboard, but
  *alerting* after ~10 min would fire on every nightly suspend. Alert
  notification delays are per device class (servers fast; notebooks
  slow or digest-only unless the pattern breaks); planned-off windows
  (`paused_expected`) remain the explicit mechanism.
- **Footprint exit gates vs. goals**: this report's gates (agent
  ≤25 MB RSS — consistent with reported Go agent measurements of
  18–32 MB — server ≤100 MB with 50 devices) are adopted as MVP *exit
  thresholds*; the stricter internal numbers stay as design *goals*
  until the Pi spike measures reality.
- **Rollups accept late samples** and recompute the affected interval;
  rollups keep min/avg/max/count (count allows correct weighted
  averages). Internal retention windows (raw 7–14 d, 5 min ~90 d,
  hourly 12–24 months, events ≥1 year) are retained over this report's
  much shorter 48 h/30 d tiers, which are too thin for incident forensics.
- **Let's Encrypt IP certificates are real but narrow**: 160 h validity
  since January 2026 helps a VPS reachable only by public IP, at the
  cost of frequent renewal over public challenges; it does not solve
  private LAN IPs. The Caddy reverse-proxy position is retained; IP
  certificates are at most an optional public-VPS path.
- **Enrollment ergonomics**: a typable short code (~34.5 bits for
  8 chars over a 20-symbol alphabet, uniform generation assumed) is a
  realistic headless fallback *only* with short TTL + strict rate
  limiting; the ≥128-bit QR/token flow stays primary. Tokens must never
  be passed as CLI arguments (shell history, `ps`) — use stdin/file/env.
  Novel threat added: cross-device QR consent-phishing (RFC 10027 /
  BCP 247), mitigated by proximity/confirmation UX in the pairing flow.
- **Webhook hardening now, not later**: 10 s timeout, HMAC signature,
  and a stable idempotent event ID are cheap; combined with report 2's
  SSRF protections this is the initial design, not a later phase.
- **Maintenance semantics refined**: maintenance is an overlay marker,
  not a contact state; windows carry an IANA timezone; when a window
  ends, re-evaluate current state instead of dumping stale alerts;
  derived alerts are suppressed while a device is unresponsive.
- **Fleet-correlation variant**: >50% of devices (minimum 3) silent
  within 60 s ⇒ single "probable server-side problem" alert; after a
  server restart, wait ~2 heartbeat intervals before declaring absences.
  Recorded as a heuristic range alongside report 3's >70%/2 min.
- **Flapping variants recorded as hypotheses** (report 1: 4 transitions/
  10 min ⇒ unstable, silence until 15 min stable; report 2: >3/15 min ⇒
  pause 30 min; report 3: ≥4/hour ⇒ one summary). The prototype tunes
  one concrete rule; no number is adopted yet.
- **Report content specifics**: daily digest (local morning) listing
  pendencies — disk filling forecast, pending updates/reboot, silent
  devices — plus 24 h changes; weekly summary with availability split
  into down/unknown/suspended/maintenance and longest incidents.
- **MVP exit criteria merged from all three reports** (candidate
  acceptance tests): ≥14 days with ≥5 real devices including a
  suspending notebook and a device behind NAT; zero false assertions in
  live states; ≥90% correct retrospective diagnoses over a defined
  50-scenario test set; 6 h offline recovered with no loss/duplication;
  an outsider installs server + one agent in ≤15 min using only the
  README; backup restore verified.
- **Experiment backlog mapped to decisions** (from §10 of the reports):
  72 h Android screen-off across several OEMs; battery cost at
  1/5/15 min cadence on Wi-Fi vs. mobile data (target ≤2%/day); 50
  suspend/shutdown cycles per OS; wrong-clock and VM-snapshot-restore
  behavior; cloned agents sharing one credential; 100 agents returning
  simultaneously with 24 h of buffer (thundering herd); Go agent RSS on
  ARM64/x86-64 over 7 days; LAN-CA usability test with 5 people; and
  running Beszel for two weeks before coding, to test the niche.
- **Project license decision** must precede accepting contributions
  (MIT/Apache-2.0 vs AGPL-3.0); no code with an incompatible license
  should be copied — see `docs/STATUS.md` blockers.

Internal positions retained: PostgreSQL graduation by measurable signals
over device counts or the "100K accesses/day" web-serving estimate;
server-rendered htmx frontend over an embedded SPA sized by conjecture;
Go-first agent with named libraries over conjectured Python/Node
footprint budgets; Termux rejected as a product (unsupported path at
most); reverse-proxy TLS position (above).
