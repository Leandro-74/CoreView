# Device state, events, and read API contract

Status: **frozen v1 contract** (P1, #6). Implementation lands in #8
(state derivation) and later parts; this file freezes the shapes
they must produce. Directions come from ADR-0001–ADR-0004 and the
synthesis in `docs/RESEARCH.md`; exact numbers marked tunable are
starting defaults for spikes, not physical constants.

## Principles

1. **Three separate axes** — contact state (server-observed), cause
   classification (inference), evidence (what the agent/server
   recorded). The UI never mixes them: live silence reads
   "unresponsive since HH:MM — cause unknown", never a guessed
   cause.
2. **Server clock only**: last-seen and all timer math use server
   `ingest_time` (`MAX(reports.ingested_at)` semantics preserved).
   Device `collected_at` is diagnostic and never rejects data.
3. **Retrospective reclassification does not rewrite history**: an
   agent reconnecting with evidence reclassifies the past gap's
   cause segment, but the timeline still shows the device *was*
   `unresponsive` at the time.
4. **Protocol v1 is untouched by this contract**: existing
   endpoints and wire shapes stay as-is (see Compatibility). New
   read endpoints below are additive; breaking shape changes need
   a new version and an ADR (roadmap rule 1).

## Axis 1 — Contact state

| State | Meaning | Derivation |
| --- | --- | --- |
| `unknown_never_seen` | Enrolled, no report ever stored | No reports and not retired |
| `online` | Reporting within expected cadence | Last-seen age ≤ `late_after`, or recovered (below) |
| `late` | Overdue, not yet alarming | `late_after` < age ≤ `unresponsive_after`; also the recovering state after a gap (see anti-flap) |
| `unresponsive` | Silent beyond tolerance | Age > `unresponsive_after` |
| `paused_expected` | Planned silence | Silent beyond `late_after` **and** an active maintenance/routine-off window covers the gap (maintenance records are a stored overlay; see below) |
| `gracefully_off` | Agent announced shutdown | Only via a future agent `bye` (reserved; unreachable in protocol v1 today) |
| `retired` | Terminal | `revoked_at` set (revocation is the retire act in v1; a separate `retired_at` would be an additive contract revision) |

Precedence when several could apply: `retired` >
`unknown_never_seen` > `paused_expected` > `gracefully_off` >
timer states. If a device keeps reporting during a maintenance
window it stays `online` with `maintenance_active: true`.

**Anti-flap**: entry into `late`/`unresponsive` is immediate at the
threshold instant; exit back to `online` requires **2 consecutive
valid beats** (distinct reports inside expected cadence). Between
the first beat after a gap and the second, contact stays `late`
("recovering"). A `flapping` boolean (candidate rule: >3 contact
transitions in 15 min) is exposed in device views; its parameters
are provisional and tuned with #10 spikes — event emission for
flapping is not frozen in v1.

## Axis 2 — Cause classification

`cause` + `cause_confidence` (`none` | `suspected` | `probable` |
`confirmed`) describe the *current* silence segment, or the most
recent closed segment when online. Frozen values:
`unknown`, `planned_off` (paired with `paused_expected`),
`graceful_shutdown`, `suspend`, `reboot`,
`agent_restarted_same_boot`, `network_unreachable_reported`,
`server_unreachable_reported`, `server_correlated_outage`,
`android_doze_probable`. Live `unresponsive` always carries
`cause: unknown` until retrospective evidence arrives.

**Fleet correlation** (v1 defaults, tunable constants in #8):
when >50% of known, non-retired, non-paused devices (minimum 3)
cross into `unresponsive` within a 60 s window — equivalently
>70% within 2 min — emit one `server_correlated_outage` timeline
event and classify affected segments `server_correlated_outage`
at `probable`, suppressing per-device alerts (#10). After a server
restart, do not declare absences until `boot + 2 × late_after` for
each profile.

## Axis 3 — Evidence

Evidence kinds carried in timeline `data` and device detail:
`boot_id_changed`, `agent_start_id_changed` (derivable today from
stored reports), `bye_shutdown`, `suspend_clock_gap`,
`connection_error_network`, `connection_error_server` (future
agent diagnostics: suspend-inclusive vs suspend-excluding clock
pairs, last connection-error class — protocol v2 candidates under
ADR-0001), `server_boot_log`, `fleet_correlation` (server-side),
`maintenance_window` (stored record). Until the diagnostics exist,
causes needing them (`suspend`, `graceful_shutdown`,
`*_unreachable_reported`) stay unreachable rather than guessed.

## Axis 1 timers — per-class profiles

Desktop/server thresholds derive from the device's effective
interval (`expected`, today the server setting; per-device
assignment storage is #8). Android profiles are absolute because
WorkManager jitter dominates cadence math. `alert_after` is a
contact-side gate consumed by #10: crossing it permits (never
forces) a notification; notebook alerts additionally default to
slow/digest-friendly handling in #10. All values are v1 defaults
typed for spike tuning in #8/#10.

| Profile (`device_class`) | `late_after` | `unresponsive_after` | `alert_after` |
| --- | --- | --- | --- |
| `server` | max(2×expected, 30 s) | max(5×expected, 90 s) | max(10×expected, 5 min) |
| `notebook_desktop` (default for desktop agents) | max(2×expected, 60 s) | max(5×expected, 3 min) | max(10×expected, 10 min) |
| `android_economical` (default Android mode) | 45 min | 4 h | 24 h (configurable 12–24 h) |
| `android_fgs` (opt-in persistent mode, never default) | 1 h | 2 h | 6 h |

At fleet cadences (30 s servers, 60 s notebooks) the desktop rows
reproduce the research table (60 s/2.5 min/5 min and 2 min/5 min/
10 min); at the 1 s base spike the floors dominate. Android must
never reach `unresponsive` within its first hour — satisfied by
both profiles. No profile is assigned by the agent in protocol v1:
desktop defaults to `notebook_desktop`, server/android profiles
are operator/agent-mode assignments frozen here for #8/#15.

## Events (hybrid: derived + stored)

Timeline derivation (#8) scans a device's reports chronologically
(deduplicated by `(device_id, boot_id, agent_start_id, seq)`,
server `ingest_time` order) and merges stored records. Raw-report
retention (#7) bounds derivation horizon; stored events retain
≥1 year (ADR-0004) and survive rollups.

Derived on read:

| Type | Emitted when |
| --- | --- |
| `device_seen` | First stored report ever |
| `contact_late` | Age crosses `late_after` after a report |
| `contact_unresponsive` | Age crosses `unresponsive_after` |
| `contact_recovered` | Second consecutive valid beat restores `online` |
| `reboot_detected` | `boot_id` changes between consecutive reports |
| `agent_restarted` | Same `boot_id`, new `agent_start_id`, after a gap with no samples implied |
| `suspend_resumed` | Retrospective suspend evidence closes a gap (probable from stored `collected_at` vs `uptime_seconds` deltas across the gap; confirmed dual-clock diagnostics remain future protocol work) |
| `maintenance_started` / `maintenance_ended` | Stored window boundary crossed |
| `device_revoked` | `revoked_at` instant (contact becomes `retired`) |

Stored at ingest/admin time (#8 writes these; not derivable): `report_duplicate` (valid signature, already-seen tuple), `ingest_rejected` (401/413/429/400 with `reason` in `data`), `server_correlated_outage` (once per fleet window). Event object: `id` (stored UUID, or derived `derived:<type>:<at>`), `device_id`, `type`, `at` (RFC3339Nano UTC), optional `cause`, `cause_confidence`, and `data` (type-specific scalars: `boot_id`, `previous_boot_id`, `agent_start_id`, `reason`, window bounds). Consumers must tolerate unknown types/fields (additive evolution).

Maintenance semantics: windows are stored overlay records with
IANA timezone, start/end, and reason. Evaluation never stops
during a window; notifications may be suppressed by #10 rules.
At window end, state is re-evaluated from current evidence —
no stale alert dump. Ack/snooze/silence distinction is #10's,
not contact state.

## Read API (frozen shapes, implemented by #8+)

Common rules: JSON, RFC3339Nano UTC timestamps, snake_case fields;
errors keep today's `{"error":"..."}` shape and status mapping
(400 validation, 401 auth, 404 `device not found`, 429 rate
limited); unknown device id → 404. Auth is the admin bearer today;
#13 browser sessions gate the same shapes later. Lists are bare
JSON arrays (existing style), ordered as specified.

- `GET /api/v1/devices?state=<contact>&limit=<n>&offset=<n>` —
  `DeviceStateView[]`, ordered `created_at` ASC, `id` ASC.
  Defaults: no state filter, all rows; `limit` default 1000,
  max 1000, `offset` default 0. (`state` invalid → 400.)
- `GET /api/v1/devices/{id}` — `DeviceStateView` plus
  `latest_report` (report object below, omitted when none).
- `GET /api/v1/devices/{id}/reports?since&until&order&limit&offset`
  — report objects over `[since, until)` on `ingested_at`;
  `order=desc` (default, newest first) or `asc`; `limit` default
  500, max 5000. Reuses the protocol `Report` metric fields plus
  `ingested_at` (and `collected_at` as stored, nullable when
  absent). This is the raw tier; after #7 rollups the same paths
  keep serving retained raw windows only.
- `GET /api/v1/devices/{id}/timeline?since&until&limit&offset` —
  event objects above, `at` ASC; `limit` default 500, max 5000.

`DeviceStateView` fields: `id`, `name`, `fingerprint`,
`device_class`, `created_at`, `revoked_at` (omitted when null),
`last_seen_at` (omitted when null; `MAX(ingested_at)` semantics),
`contact_state`, `contact_since` (derived state-entry instant),
`cause`, `cause_confidence`, `maintenance_active` (bool),
`flapping` (bool, provisional rule), `expected_interval_seconds`,
`thresholds` (`late_after_seconds`, `unresponsive_after_seconds`,
`alert_after_seconds`). `public_key_b64` is never exposed.

## Compatibility and deferred items

Unchanged by this contract: `GET /healthz`, `POST /api/v1/enroll`,
`POST /api/v1/ingest`, all `/api/v1/admin/*` endpoints including
the bare-array `GET /api/v1/admin/devices` with its current fields
(additions allowed, renames/removals not), and
`GET`/`PUT /api/v1/admin/settings` (`report_interval_seconds`
1–3600, default 1).

Additive v1 additions governed by ADR-0007:
- Optional hardware telemetry fields on `Report` (`cpu_per_core_percent`,
  `cpu_temp_c`, `cpu_power_w`, `cpu_freq_mhz`, `gpus[]`) and extension
  samples (`extensions`, `extensions_hash`, plus `Ack.sync_extensions`).
- `PUT /api/v1/agent/extensions` (Ed25519-signed manifest sync) and
  `GET /api/v1/devices/{id}/extensions`.
- `GET /api/v1/devices/{id}/widgets` and
  `PUT`/`DELETE /api/v1/admin/devices/{id}/widgets` for per-device
  dashboard widget layout persistence.

Deferred decisions this contract opens but does not settle:
agent-originated service probes (HTTP/TCP/ping) are **out of the
MVP** — a future opt-in per-device capability needs a contract
revision; #10 starts from derived/hub-side evidence only.
Maintenance/silence CRUD endpoints, availability accounting for
reports, interval history, and materializing derived transitions
under #7 retention are implementation choices for #8/#10/#12
within the shapes above.

## References

- ADR-0001 (transport, idempotency, clock trust), ADR-0003
  (enrollment/revocation), ADR-0004 (retention interaction).
- `docs/RESEARCH.md` — three-axis model, timers, fleet heuristic,
  maintenance semantics, suspend forensics.
- `docs/ROADMAP.md` P1; issue #6 acceptance list.
