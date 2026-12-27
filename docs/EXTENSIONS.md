# CoreView Extensions Protocol (v1)

CoreView allows local monitoring extensions on Linux and Windows agents
(`coreview-agent`) to publish custom metrics and render declarative
widgets in the CoreView dashboard. Extensions run strictly locally under
agent supervision, require no inbound listening ports, and reuse the
device's Ed25519 identity and offline spool.

## Directory Layout and Discovery

By default, `coreview-agent` scans `<data-dir>/extensions.d/` (override
with `-extensions-dir <path>`). Each extension resides in its own
subdirectory matching its `id`:

```text
<extensions-dir>/
  example-temp/
    manifest.json
    collect.sh
```

Security requirements enforced at load time:
- Maximum `16` extensions per device, `32` metrics per extension, and `12`
  blocks per widget.
- `id` and metric `key` values must match `^[a-z0-9][a-z0-9_-]{0,47}$`.
- `exec` must be a relative path that resolves (after `EvalSymlinks`)
  inside the extension's own directory to a regular file.
- On Unix/Linux, both the extension directory and the executable must not
  be group- or world-writable (`mode & 0o022 == 0`); unsafe extensions are
  skipped with a warning.

## Manifest Schema (`manifest.json`)

```json
{
  "schema_version": 1,
  "id": "example-temp",
  "name": "Custom Thermal Sensor",
  "version": "1.0.0",
  "description": "Reads an external board thermistor",
  "mode": "oneshot",
  "exec": "./collect.sh",
  "args": [],
  "interval_seconds": 5,
  "timeout_seconds": 3,
  "metrics": [
    {
      "key": "board_temp_c",
      "label": "Board Temperature",
      "unit": "°C",
      "kind": "gauge",
      "min": 0,
      "max": 120
    }
  ],
  "widget": {
    "title": "Board Thermals",
    "default_width": 1,
    "blocks": [
      {
        "type": "stat",
        "title": "Current",
        "metric": "board_temp_c"
      },
      {
        "type": "timeseries",
        "title": "History",
        "metrics": ["board_temp_c"]
      }
    ]
  }
}
```

### Fields

- `schema_version`: integer, must be `1`.
- `id`: extension identifier (`^[a-z0-9][a-z0-9_-]{0,47}$`), matching the directory name.
- `name`: human-readable title (max 64 chars).
- `version`: optional version string (max 32 chars).
- `description`: optional summary (max 240 chars).
- `mode`: `"oneshot"` (default) or `"persistent"`.
- `exec`: relative path to executable inside the extension directory (kept local to the agent; never sent to the server).
- `args`: optional array of CLI arguments (kept local to the agent).
- `interval_seconds`: collection cadence (`1..3600`, default `5`).
- `timeout_seconds`: per-collection timeout (`1..30`, default `3`).
- `metrics`: list of metric descriptors:
  - `key`: metric key (`^[a-z0-9][a-z0-9_-]{0,47}$`).
  - `label`: display label (max 64 chars).
  - `unit`: optional unit string (e.g. `"%"`, `"°C"`, `"W"`, `"MHz"`, `"bytes"`, `"B/s"`, `"ms"`, max 16 chars).
  - `kind`: `"gauge"` (default), `"counter"`, or `"string"`.
  - `min`, `max`: optional numeric bounds used for progress/bar scaling.
- `widget`: exactly **1** declarative widget definition:
  - `title`: optional widget title (defaults to extension `name`).
  - `default_width`: `1` (single column, default) or `2` (full row span).
  - `blocks`: ordered list of `1..12` native blocks.

## Execution Modes

### 1. `oneshot` (default)

Every `interval_seconds`, the agent runs `<exec> <args...>` with working
directory set to the extension folder and enforces `timeout_seconds`.
The executable must write a single JSON object (max 16 KiB) to `stdout`
and exit `0`:

```json
{
  "values": {
    "board_temp_c": 42.5
  }
}
```

### 2. `persistent`

Designed for fast (e.g. 1-second) collectors written in interpreted
languages without subprocess spawn overhead. The agent starts `<exec>
<args...>` once and communicates via newline-delimited JSON (NDJSON):

- On each tick, the agent writes one line to `stdin`:
  ```json
  {"cmd":"collect"}
  ```
- Within `timeout_seconds`, the process writes one JSON line to `stdout`
  (max 16 KiB):
  ```json
  {"values":{"board_temp_c":42.5}}
  ```
- If the process exits, times out, or produces invalid output, the agent
  terminates it, records an error on the sample, and restarts with
  exponential backoff (`1s` to `30s`).

## Server Synchronization & Ingest

1. The agent computes a canonical SHA-256 `manifest_hash` over all loaded
   extension manifests (excluding local-only `exec`/`args`).
2. On startup — and whenever `POST /api/v1/ingest` returns
   `"sync_extensions": true` in `Ack` — the agent signs and sends
   `PUT /api/v1/agent/extensions`:
   - Signature prefix: `coreview-ext-sync-v1\n<device_id>\n<timestamp_unix_nano>\n<sha256_hex(body)>`
   - Uses the same `X-CoreView-Device-Id`, `X-CoreView-Timestamp-Unix-Nano`,
     and `X-CoreView-Signature-Hex` headers as `/api/v1/ingest`.
3. Every `POST /api/v1/ingest` report carries only lightweight samples in
   `extensions` (`{ "<ext_id>": { "collected_at": "...", "values": {...}, "error": "..." } }`)
   and `extensions_hash`.
4. Scalar numeric extension metrics (`kind` `"gauge"` or `"counter"`)
   are automatically aggregated into 5-minute and 1-hour rollups and can
   be referenced in `metric_threshold` alert rules as
   `ext.<ext_id>.<metric_key>`.

## Declarative Widget Blocks

| Block `type` | Required fields | Description |
| --- | --- | --- |
| `stat` | `metric` | Large KPI value with unit and optional label/title. |
| `progress` | `metric` (optional `max_metric` or metric `max`) | Horizontal progress bar with current value and percentage. |
| `bar_grid` | `metrics` (1+ numeric keys) | Grid of labeled horizontal mini-bars (ideal for per-channel/per-sensor gauges). |
| `timeseries` | `metrics` (1+ numeric keys) | Multi-series line chart over the selected Overview time window (`15m..7d`). |
| `key_value` | `metrics` (1+ keys, any kind) | Compact two-column table of current values (supports `string` and numeric metrics). |

All titles, labels, units, and string values are escaped by the
dashboard before rendering; raw HTML or scripts are never interpreted.
