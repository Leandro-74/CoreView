# Web Dashboard GUI API Bridge

Reference of the HTTP API endpoints consumed by the embedded web
dashboard (`internal/webui/`, issue #4). The GUI is a pure API consumer
and must never depend on server internals.

All endpoints that accept a body require
`Content-Type: application/json` carrying a single JSON object with
no trailing data; violations return `400`. API clients and scripts
must send the header explicitly.

## Authentication & Sessions (#13)

- `GET /api/v1/auth/status` — returns `{"setup_required": bool}` (true
  when zero dashboard user accounts exist).
- `POST /api/v1/auth/setup` — creates the initial account when none
  exists and sets the `HttpOnly; SameSite=Lax` `coreview_session` cookie.
  Requires bootstrap authorization via either the JSON `admin_token`
  field matching `COREVIEW_ADMIN_TOKEN` or an `Authorization: Bearer`
  admin token header; missing or invalid authorization returns `401`.
  Body: `{"username": "...", "password": "...", "admin_token": "..."}`.
  Validation: username `^[a-z0-9_.-]{3,64}$` (lowercased/trimmed),
  password `8..256` runes containing uppercase, lowercase, digit, and
  special character. Returns `201 {"username": "..."}` or `409` if
  already configured.
- `POST /api/v1/auth/login` — authenticates an existing account. Body:
  `{"username": "...", "password": "...", "scope": "admin" | "viewer"}`
  (`scope` is optional and defaults to `"admin"`).
  - `"admin"` (browser): sets the `HttpOnly; SameSite=Lax`
    `coreview_session` cookie (7-day absolute, 24-hour idle) and returns
    `200 {"username": "...", "via": "session", "scope": "admin"}`.
  - `"viewer"` (client apps): sets no cookie, persists a read-only
    session (30-day absolute, 7-day idle), and returns
    `200 {"username": "...", "via": "session", "scope": "viewer",
    "token": "...", "expires_at": "..."}` for use as
    `Authorization: Bearer <token>`.
  Returns generic `401` on bad credentials, `400` on invalid scope, or
  `429` when throttled.
- `POST /api/v1/auth/logout` — deletes the server-side session (either
  via `coreview_session` cookie with `X-CoreView-Request: 1`, or via a
  viewer `Authorization: Bearer` token) and clears the cookie when set.
  Returns `200 {"ok": true}`.
- `GET /api/v1/auth/me` — returns `200 {"username": "...", "via":
  "session" | "bearer", "scope": "admin" | "viewer"}` or `401`.
- `POST /api/v1/auth/password` — rotates the password for an
  admin session-authenticated user and rotates sessions (including
  revoking active viewer sessions). Body:
  `{"current_password": "...", "new_password": "..."}`. The new
  password follows the same `8..256` rune complexity policy as setup.
  Viewer sessions receive `403`.

### CSRF & Rate-Limit Rules

- All session-authenticated non-`GET`/`HEAD` requests to `/api/v1/*`
  MUST include `X-CoreView-Request: 1` (the server returns `403`
  without it). This covers the admin endpoints and the
  session-authenticated auth mutations (`POST /auth/logout`,
  `POST /auth/password`); the pre-auth endpoints (`setup`, `login`)
  hold no ambient credential yet and are exempt server-side, but the
  dashboard sends the header on every call regardless. Viewer bearer
  sessions (`scope: "viewer"`) may `GET`/`HEAD` the read-only
  monitoring routes (`/api/v1/devices*`, `GET /api/v1/incidents*`,
  `GET /api/v1/viewer/config`, `GET /api/v1/auth/me`) and revoke
  themselves via `POST /api/v1/auth/logout`, and receive `403` on all
  admin settings, enrollments, device revocation, alert rule, incident
  mutation, notification channel, and password-change endpoints.
- The session cookie is `HttpOnly; SameSite=Lax`; its `Secure` flag
  requires TLS, a trusted `X-Forwarded-Proto: https`, or
  `COREVIEW_COOKIE_SECURE=1`. Behind a TLS-terminating proxy set
  `COREVIEW_COOKIE_SECURE=1` so the cookie is never sent over
  plaintext HTTP off-loopback.
- Admin endpoints share an IP rate limit of **120 requests/minute**
  (`adminRatePerMinute`). The dashboard matches the server's
  `report_interval_seconds` (1 s default), pauses when the tab is hidden,
  uses 1-request-per-tick incremental fast polling plus a 10 s slow
  metadata cadence, and backs off on `429`.

## Devices, Metrics & Timeline (`docs/CONTRACT.md`, #6, #8)

- `GET /api/v1/devices?state=&limit=&offset=` — returns
  `DeviceStateView[]` ordered by `created_at ASC, id ASC`.
  Contact states: `unknown_never_seen`, `online`, `late`,
  `unresponsive`, `paused_expected`, `gracefully_off`, `retired`.
- `GET /api/v1/devices/{id}` — returns `DeviceStateView` with optional
  `latest_report`.
- `GET /api/v1/devices/{id}/reports?since=&until=&order=&limit=&offset=`
  — returns raw report objects (`order=asc|desc`, `limit` up to 5000).
  Pointer metrics (`cpu_percent`, `cpu_temp_c`, `cpu_power_w`,
  `cpu_freq_mhz`, `memory_percent`, `disk_percent`, `disk_total_bytes`,
  `disk_used_bytes`, `network_rx_bytes`, `network_tx_bytes`,
  `battery_percent`, `load_avg_1`), arrays (`cpu_per_core_percent`,
  `gpus`), and `extensions` maps are omitted when absent; UI must
  display `"Not reported"` rather than `0`.
  `network_rx_bytes` and `network_tx_bytes` are cumulative counters;
  throughput rates are derived across consecutive samples with matching
  `boot_id` and non-decreasing counter values.
- `GET /api/v1/devices/{id}/extensions` — returns active synced local
  extension manifests (`id`, `manifest_hash`, `active`, `updated_at`,
  `manifest`) for the device (`viewer` and `admin`).
- `GET /api/v1/devices/{id}/widgets` — returns the effective dashboard
  widget layout (`layout`: `[{"id", "width"}]`, `customized`: bool) and
  available widget `catalog` (`builtin:*` + active `ext:*` manifests) for
  the device (`viewer` and `admin`).
- `PUT /api/v1/admin/devices/{id}/widgets` — saves a customized widget
  layout (`{"layout": [{"id": "...", "width": 1|2}]}`; `admin` only).
- `DELETE /api/v1/admin/devices/{id}/widgets` — resets the device to
  its automatic default widget preset (`admin` only).
- `GET /api/v1/devices/{id}/timeline?since=&until=&order=&limit=&offset=`
  — returns merged derived and stored timeline events. `order=asc`
  (default) returns the oldest page (`at ASC`); `order=desc` returns
  the newest page first, with `limit`/`offset` applied from the end
  of the window — fetch `desc` and reverse client-side when only the
  most recent events matter. Retrospective gap causes on
  `contact_recovered` events arrive as `data.segment_cause` /
  `data.segment_confidence` (not top-level `cause`).

### Honest State Presentation

Per `docs/CONTRACT.md`, contact state, cause classification, and
evidence are three separate axes:

- Live `unresponsive` with `cause: "unknown"` MUST render honestly as
  `"Unresponsive since HH:MM — cause unknown"` (never guess a cause).
- Retrospective causes (`reboot`, `suspend`, `agent_restarted_same_boot`,
  `server_correlated_outage`, `planned_off`, etc.) display together with
  their `cause_confidence` (`suspected`, `probable`, `confirmed`).

## Device Management & Server Settings

- `POST /api/v1/admin/enrollments` — creates a single-use pairing code.
  Returns `201 {"code": "...", "expires_at": "..."}`.
  CLI enrollment uses `COREVIEW_ENROLL_CODE='<code>'` so the secret
  stays out of shell history/process arguments. Creating a new code
  does not invalidate earlier codes; they stay valid until their TTL.
  The dashboard QR encodes `{"server": "<dashboard origin>", "code":
  "<code>"}`: no in-repo scanner consumes it yet (the agent CLI takes
  `-server`/`-code` flags), and `server` is only reachable from
  another device if the dashboard origin itself is.
- `POST /api/v1/admin/devices/{id}/revoke` — immediately revokes a
  device (`retired` state). Returns `200 {"revoked": true}`.
- `PUT /api/v1/admin/devices/{id}/class` — assigns the contracted
  `device_class` (`notebook_desktop`, `server`, `android_economical`,
  `android_fgs`) for timer thresholds (`400` invalid class, `404`
  unknown device, `403` for `viewer` sessions). Returns
  `200 {"id": "...", "device_class": "..."}`. Clients may also send an
  optional validated `device_class` hint on `POST /api/v1/enroll`
  (ADR-0006; defaults to `notebook_desktop` when omitted).
- `GET /api/v1/viewer/config` — read-only polling configuration
  for client apps (`{"report_interval_seconds": <1..3600>}`),
  accessible to `viewer` and `admin` sessions.
- `GET /api/v1/admin/settings` — returns
  `{"report_interval_seconds": <1..3600>}`.
- `PUT /api/v1/admin/settings` — updates `report_interval_seconds`
  (`1..3600`). Agents adapt on their next ingest acknowledgement.
- `GET /api/v1/admin/report-settings` — returns
  `{"enabled": bool, "timezone": "<IANA>", "daily_hour": 0..23,
  "weekly_weekday": 1..7, "weekly_hour": 0..23}`.
- `PUT /api/v1/admin/report-settings` — validates and saves the report
  schedule.

## Alert Rules, Incidents & Notifications (#10, #11)

- `GET /api/v1/alert-rules` — lists all alert rules.
- `POST /api/v1/alert-rules` — creates a rule (`type`:
  `metric_threshold` | `heartbeat_loss`; `severity`: `info` | `warning`
  | `critical`; `metric`: `cpu_percent` | `cpu_temp_c` | `cpu_power_w` |
  `cpu_freq_mhz` | `memory_percent` | `disk_percent` | `disk_used_bytes`
  | `battery_percent` | `load_avg_1` | `gpu.<idx>.<util_percent|power_w|freq_mhz|vram_percent|temp_c>`
  | `ext.<ext_id>.<metric_key>`; `operator`: `gt` | `gte` | `lt` | `lte`).
- `PUT /api/v1/alert-rules/{id}` — updates a rule.
- `DELETE /api/v1/alert-rules/{id}` — deletes a rule (`204`).
- `GET /api/v1/incidents?state=&device_id=&limit=&offset=` — lists
  incidents ordered by unacked firing, severity, recency.
- `POST /api/v1/incidents/{id}/ack` — acknowledges an incident.
- `POST /api/v1/incidents/{id}/snooze` — body
  `{"until": "<RFC3339Nano>", "reason": "..."}` (`until` must be future).
- `POST /api/v1/incidents/{id}/silence` — body
  `{"until": "<RFC3339Nano>", "reason": "..."}` (`until` must be future
  and `reason` is required).
- `GET /api/v1/notify/channels` — returns configured channel types and
  delivery health (`type`, `last_success_at`, `last_error`). Secrets are
  never returned.
- `POST /api/v1/notify/channels/{type}/test` — sends a test notification
  via that channel.
