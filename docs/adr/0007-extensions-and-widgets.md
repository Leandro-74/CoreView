# ADR-0007: Local agent extensions, unified widgets, and hardware telemetry

- Status: Accepted
- Date: 2026-12-27
- Issue: #37

## Context

CoreView v0.2 collects a small set of aggregate host metrics (`cpu_percent`,
`memory_percent`, `disk_percent`, `network_rx_bytes`, `network_tx_bytes`,
`battery_percent`, `load_avg_1`, `uptime_seconds`) rendered on two separate
per-device views (`Overview` and `Metrics`). Users need:

1. Richer default hardware health metrics inside the built-in CPU block
   (per-core utilization, temperature, power draw, clock frequency) and a
   new multi-GPU block (utilization, power draw, clock frequency, VRAM
   usage, temperature).
2. An extensible mechanism to add custom monitors (e.g. specialized sensors
   or application health probes) without forking CoreView or opening
   inbound ports on monitored hosts.
3. A unified, widget-based device dashboard where built-in and extension
   monitors can be added, removed, reordered, and resized.

## Decision

1. **First-class hardware telemetry for CPU and multi-GPU (`#38`)**:
   - Extend `protocol.Report` additively with `cpu_per_core_percent`,
     `cpu_temp_c`, `cpu_power_w`, `cpu_freq_mhz`, and `gpus[]`
     (`index`, `name`, `vendor`, `util_percent`, `power_w`, `freq_mhz`,
     `vram_used_bytes`, `vram_total_bytes`, `vram_percent`, `temp_c`).
   - Collect these metrics automatically (best-effort, non-opt-in) on
     Linux and Windows using pure Go (`CGO_ENABLED=0`) and native OS
     interfaces (`sysfs`/`hwmon`/`powercap`/`drm` and `nvidia-smi` on
     Linux; `powrprof`/`nvml.dll`/`nvidia-smi`/PDH/DXGI plus read-only
     WMI queries to `root\LibreHardwareMonitor` /
     `root\OpenHardwareMonitor` when already installed on Windows).
     Unavailable sensors remain `null`/omitted and are surfaced honestly
     in the UI.
   - Update `AGENTS.md` to recognize detailed CPU and GPU health sensors
     as part of default host telemetry.

2. **Local agent extensions protocol (`#39`)**:
   - Extensions live locally on the device under
     `<data-dir>/extensions.d/<id>/` (overridable via `-extensions-dir`),
     containing a static `manifest.json` and an executable.
   - Two execution modes are supported: `oneshot` (own `interval_seconds`
     and timeout) and `persistent` (long-lived child process speaking
     NDJSON over `stdin`/`stdout` for 1-second cadence without spawn
     overhead). Extensions run in isolated goroutines so a slow or
     failing extension never blocks the core 1-second ingest loop.
   - Each extension declares **exactly 1 widget** composed of safe,
     declarative CoreView native blocks (`stat`, `timeseries`, `progress`,
     `bar_grid`, `key_value`). Arbitrary client-side HTML/JS is never
     accepted or executed.
   - The agent keeps executable paths (`exec`, `args`) local and
     synchronizes sanitized manifests + SHA-256 `manifest_hash` via a
     new Ed25519-signed endpoint `PUT /api/v1/agent/extensions`
     (`coreview-ext-sync-v1`) on startup and whenever the ingest `Ack`
     reports `sync_extensions: true`. High-frequency `POST /api/v1/ingest`
     payloads carry only lightweight `extensions` sample maps and
     `extensions_hash`.

3. **Storage, retention, and alerting**:
   - Raw reports (7-day retention) persist all detailed CPU/GPU fields
     and extension samples.
   - 5-minute (90-day) and 1-hour (730-day) rollups in `metric_rollups`
     and `metric_threshold` alert rules cover scalar CPU/GPU metrics
     (`cpu_temp_c`, `cpu_power_w`, `cpu_freq_mhz`, `gpu.<idx>.<field>`)
     and numeric extension metrics (`ext.<ext_id>.<metric_key>`).
   - High-cardinality arrays (`cpu_per_core_percent`) and string-typed
     extension fields remain raw-tier only.

4. **Unified widget dashboard across WebUI and Desktop (`#40`)**:
   - Merge the per-device `Overview` and `Metrics` views into a single
     `Overview` view (retiring the separate `Metrics` tab) containing the
     contact banner, time-window selector (`15m..7d`), customizable widget
     grid (`1x`/`2x` width, reorder, add/remove), and recent timeline.
   - Persist per-device widget layouts server-side via
     `GET /api/v1/devices/{id}/widgets` (`viewer` and `admin`) and
     `PUT`/`DELETE /api/v1/admin/devices/{id}/widgets` (`admin` only).
   - Devices without a custom layout receive an automatic preset based on
     reported capabilities. Newly discovered extensions appear in the
     `+ Add widget` catalog without automatically mutating existing
     layouts.
   - WebUI supports full editing (`admin`) and read-only viewing (`viewer`);
     the Tauri Desktop app renders the unified widget dashboard read-only.
     Android parity is tracked separately in `#41`.

## Consequences

- Existing `coreview-agent` deployments and `POST /api/v1/ingest` remain
  backward-compatible; older agents omit the new fields cleanly.
- Pure Go `CGO_ENABLED=0` static binaries and zero-driver Windows
  installations remain intact.
- Third-party monitors can be written in any language (Shell, Python, Go,
  Rust) and inherit Ed25519 signing, offline spooling, and declarative
  multi-client rendering automatically.

## References

- `docs/EXTENSIONS.md` — wire protocol, manifest schema, and declarative widget specification.
- `docs/CONTRACT.md` — v1 compatibility and additive API contracts.
- Issues `#37`, `#38`, `#39`, `#40`, `#41`.
