# ADR-0004: Embedded SQLite storage with measured graduation signals

- Status: Accepted
- Date: 2026-12-24
- Decides: D4 in `docs/ARCHITECTURE.md`
- Issue: #1

## Context

The server must install with zero configuration on a home machine, a
small VPS, or a single-board computer, store per-device latest state
plus bounded history, and survive power loss without corrupting the
database. An external database would add an install and operations
burden the target user does not need at MVP scale. The research
synthesis in `docs/RESEARCH.md` converged on embedded SQLite (WAL,
single file) behind standard SQL, with tiered retention and
rollups deferred to roadmap P2 (#7). Device-count and traffic
thresholds quoted by opponents of this direction are extrapolations,
not measurements; graduation is therefore tied to measured signals.

## Decision

1. **Embedded SQLite, one file** (`<data-dir>/coreview.db`) via the
   cgo-free `modernc.org/sqlite` driver, so server binaries stay
   static with `CGO_ENABLED=0` (see ADR-0002).
2. **WAL journal mode with a single writer connection**
   (`SetMaxOpenConns(1)`), plus `busy_timeout=5000`,
   `foreign_keys=ON`, and `synchronous=NORMAL` as implemented at
   acceptance. A bounded `cache_size` is a prototype item for #7,
   not set today.
3. **Batched writes only**: ingest must not commit per row; on
   flash/SD media, per-row commits destroy wear budgets. The store
   is the single owner of write discipline.
4. **Schema today** is idempotent DDL (`CREATE TABLE/INDEX IF NOT
   EXISTS`) executed on open, with a unique
   `(device_id, boot_id, agent_start_id, seq)` idempotency key on
   reports. No migration version table exists yet; future parts add
   sequential, never-edited migrations in roadmap order
   (#7 → #8 → #10 → #13), each in its own granular commit.
5. **Backup** (roadmap P2, #7) must use the SQLite backup API or
   `VACUUM INTO`. Copying the live WAL database file without a
   checkpoint or the backup API can corrupt the backup and is
   forbidden. No backup command exists at acceptance.
6. **Retention tiers** (roadmap P2, #7) are part of this decision's
   direction: raw samples on the order of 7–14 days, 5-minute
   rollups keeping average and maximum for ~90 days, hourly/daily
   rollups for 12–24 months, events/incidents for at least a year,
   with late samples recomputing the affected rollup interval. No
   retention, rollup, or cleanup code exists at acceptance; the
   reports table grows until #7 lands.
7. **Graduation to PostgreSQL** happens on concrete measured
   signals, not device counts alone: multiple servers needing one
   shared database/HA, `database is locked` under normal load,
   sustained batched throughput beyond what SQLite sustains on the
   target hardware, database size beyond retention targets despite
   rollups, or long analytic queries stalling checkpoints.

## Consequences

- Zero-config install: one data directory, one file to back up
  (through the backup API), no external database to provision,
  secure, or upgrade.
- The MVP ceiling is one server process writing to one file. That is
  the accepted trade for the target scale; the graduation signals
  above are the agreed trigger to revisit, and storage access stays
  behind `internal/store` so a later driver swap is contained.
- Until #7 lands, operators must bound growth externally; the
  default 1-second report interval makes this urgent at fleet scale,
  which is why #7 immediately follows the #6 contract in the roadmap.
- Driver performance (`modernc` versus a cgo driver) was a spike
  hypothesis in the research and remains one for #7 hardware tests;
  cgo-freeness wins by default because it keeps static
  cross-compilation intact.

## References

- `docs/RESEARCH.md` — storage synthesis, retention tiers, and the
  WAL-backup correction adopted from external cross-checks.
- `docs/ARCHITECTURE.md` — D4; `internal/store/store.go` — current
  pragmas, schema, and idempotent ingest.
