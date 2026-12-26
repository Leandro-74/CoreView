# Web Dashboard GUI Changes & Backend Handoff

Record of every backend and frontend change introduced during the web
dashboard GUI workstreams (#4, #16), plus API contract nuances and
deferred backend capabilities for the server/backend workstream.

## Backend Changes Made

Only minimal additive changes were made outside `internal/webui/`:

1. **`GET /api/v1/auth/status` (`internal/server/auth.go`, `internal/server/server.go`, `internal/server/auth_test.go`)**
   - Public (non-authenticated) endpoint returning `{"setup_required": bool}`
     based on `Store.CountUsers() == 0`.
   - Rate-limited under `auth-status:<ip>` using `adminRatePerMinute` (120/min).
   - Allows the GUI to route directly to First-Run Setup vs. Sign In without
     probing protected routes.
   - Tested in `TestAuthStatus`.
2. **Embedded UI mount (`internal/server/server.go`)**
   - Mounted `webui.Handler()` at `"/"` after all `/api/*` and `/healthz` routes.
   - Unknown `/api` and `/api/*` paths are intercepted by `webui.Handler()`
     and return `404 {"error":"not found"}` JSON (never HTML fallback).
3. **Package / command comments (`internal/server/server.go`, `cmd/coreview/main.go`)**
   - Updated top comments to reflect the embedded web dashboard.

No changes were made to `go.mod`, `internal/store`, `internal/protocol`,
`internal/agent`, `internal/collector`, `internal/notify`, or
`internal/report`.

## Embedded Web UI Package (`internal/webui/`)

Zero external build or runtime dependencies (no Node/npm step,
`CGO_ENABLED=0` static builds remain unchanged):

- `internal/webui/webui.go` — `//go:embed all:static` asset handler,
  strict `Content-Security-Policy` (`script-src 'self'`), `Cache-Control: no-cache`,
  `GET`/`HEAD` only (`405` otherwise), and JSON 404 guard for `/api/*`.
- `internal/webui/webui_test.go` — route, MIME, CSP, and `/api/*` 404 tests.
- `internal/webui/static/index.html` — shell document, `theme-color` meta,
  skip-to-main-content link, `<dialog id="app-dialog">`, toast region.
- `internal/webui/static/styles/`:
  - `tokens.css` — pure 0%-saturation neutral gray surfaces (light
    `#f3f3f3`/`#eaeaea`/`#fafafa`; dark `#1c1c1c`/`#161616`/`#242424`),
    `color-scheme`, semantic status tokens, touch/pointer rules, and
    targeted `prefers-reduced-motion` overrides.
  - `components.css` — buttons, segmented controls, switches, native
    `<dialog>`, `<select>` dark-mode colors, inset grouped rows with
    `content-visibility: auto`, chart stage, toasts.
  - `layout.css` — sidebar + device selector popover, mobile topbar &
    slide-in drawer (`visibility: hidden; pointer-events: none` when
    closed), safe-area insets, settings 2-column layout.
- `internal/webui/static/js/`:
  - `theme-init.js` — synchronous theme (`system`|`light`|`dark`), 7
    soft accent presets + custom HSL-clamped accent, dynamic `--accent-fg`
    contrast threshold (`lum > 0.22`), dynamic `meta[name="theme-color"]`.
  - `i18n.js` — `en` (default) and `pt-BR` dictionaries.
  - `icons.js` — monochrome 1.65px-stroke SVG icons.
  - `api.js` — fetch wrapper sending `X-CoreView-Request: 1`, `same-origin`
    session cookies, and 401 redirect hook.
  - `format.js` — `Intl.NumberFormat` locale numbers/bytes, `CONTRACT.md`
    3-axis honest contact/cause/confidence formatting.
  - `charts.js` — interactive SVG time-series renderer, `boot_id`-aware
    network Rx/Tx rate derivation, cached `getBoundingClientRect()` hover.
  - `qr.js` — pure-JS ISO 18004 QR code SVG encoder (Byte mode, Level M, V1–V10).
  - `state.js` — store, unified polling scheduler, and URL hash query sync.
  - `main.js` — auth bootstrap, hash router (`#/<route>?...`), shell lifecycle.
  - `components/`: `sidebar.js`, `modals.js`, `toast.js`.
  - `views/`: `auth.js`, `overview.js`, `metrics.js`, `timeline.js`,
    `incidents.js`, `rules.js`, `settings.js`.

## API Contract & Polling Behavior for Backend Reference

1. **Unified polling cadence (`report_interval_seconds`)**
   - The GUI reads `GET /api/v1/admin/settings` on session startup and sets
     its refresh timer to `report_interval_seconds` (1 s by default). There
     is no separate dashboard polling setting.
   - To respect `adminRatePerMinute = 120` at a 1 s cadence without server
     changes, polling is split into:
     - **Fast cadence** (`report_interval_seconds`): 1 request per tick for
       the active view (`GET /api/v1/devices/{id}` appending `latest_report`
       incrementally into chart history and updating `store.devices` in place,
       or `GET /api/v1/devices` on fleet overview).
     - **Slow metadata cadence** (`max(5 × interval, 10 s)`): refreshes
       `GET /api/v1/devices`, `GET /api/v1/incidents?state=firing`, and
       `GET /api/v1/admin/settings` (plus recent timeline on device overview).
     - Pauses when `document.hidden === true` and backs off automatically on `429`.
   - **Backend note (D6)**: Multiple concurrent browser tabs open from the
     same client IP at 1 s cadence share the `120 req/min` `admin:<ip>` bucket;
     moving live updates to SSE (`docs/ARCHITECTURE.md` D6) or separating
     read vs. mutation rate limits remains a clean backend improvement.
2. **Strict JSON decoding on `PUT /api/v1/alert-rules/{id}`**
   - `internal/server/alerts_api.go` decodes `ruleRequest` with
     `DisallowUnknownFields()`. The GUI explicitly constructs `ruleRequest`
     payloads without `id`, `created_at`, or `updated_at` from `ruleView`.
3. **Read-only backend capabilities (no HTTP write endpoints yet)**
   - Maintenance windows (`maintenance_active`, `paused_expected`,
     `maintenance_started`/`ended` timeline events) exist in `internal/store/state.go`
     but have no HTTP CRUD routes in `internal/server/`; the GUI surfaces
     them read-only.
   - `device_class` (`server`, `notebook_desktop`, `android_*`) is displayed
     in device views, with no HTTP edit endpoint yet.

## Dashboard Password Policy & Review Hardening (#20, #24)

1. **Updated password policy (`internal/server/auth.go`, `internal/webui/static/js/password.js`)**:
   - Minimum length reduced from 15 characters to 8 characters (maximum
     256 characters), requiring at least one uppercase letter, one
     lowercase letter, one digit, and one special character (punctuation
     or symbol).
   - Shared `password.js` client meter mirrors server validation across
     First-Run Setup (`auth.js`) and Settings -> Account (`settings.js`)
     with bilingual (`en` and `pt-BR`) inline checklist rules.
2. **Frontend lifecycle and polling fixes (`internal/webui/static/js/`)**:
   - Chart controllers are tracked and disposed via `disposeCharts()` on
     route transitions, and `deriveNetworkRates()` computes delta time
     from `collected_at` (with `ingested_at` fallback) to avoid spikes
     from spooled backfill bursts.
   - Modal backdrop listeners use a per-dialog `AbortController` without
     `{ once: true }` so clicking inside a dialog never disables subsequent
     backdrop dismissal, and `openRuleDialog` preserves unknown device IDs
     outside the first 1000-device page.
   - `state.js` resets store caches on logout/401, includes filter/window
     parameters in staleness checks, avoids self-tripping `isStale()` on
     missing-device auto-clear, and tracks `reportsMeta` across window
     switches; `main.js` guards live poll renders against active `<select>`,
     text selection, visible chart tooltips, and busy action buttons while
     clearing `?device=` consistently on `hashchange`.
