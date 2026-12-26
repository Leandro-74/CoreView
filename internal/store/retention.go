package store

import (
	"database/sql"
	"fmt"
	"time"
)

// Retention window defaults (ADR-0004 ranges made concrete for #7).
// Raw keeps 7 days: at the 1 s base interval that is already
// ~605k rows/device/week. Hourly rollups keep the full 24 months:
// long-format storage makes the upper bound cheap. Events (from
// #8) retain >= 1 year separately and are not purged here.
const (
	RawRetention      = 7 * 24 * time.Hour
	Rollup5mRetention = 90 * 24 * time.Hour
	Rollup1hRetention = 730 * 24 * time.Hour

	bucket5mSeconds = 300
	bucket1hSeconds = 3600
)

// Rollup is one aggregated metric bucket (CONTRACT.md raw tier is
// reports; rollups feed charts/reports in later parts).
type Rollup struct {
	DeviceID      string
	BucketStart   time.Time
	BucketSeconds int
	Metric        string
	SampleCount   int64
	MinValue      float64
	MaxValue      float64
	// SumValue is nil for counter metrics (network bytes), whose
	// average is meaningless; gauges always carry a sum so higher
	// tiers can compute count-weighted averages.
	SumValue *float64
}

type rollupMetric struct {
	name    string
	column  string
	counter bool
}

// rollupMetrics is the fixed metric registry. Gauge metrics keep
// min/max/sum; counters keep min/max only. disk_total_bytes,
// uptime_seconds, and seq/boot fields are raw-tier only.
var rollupMetrics = []rollupMetric{
	{name: "cpu_percent", column: "cpu_percent"},
	{name: "memory_percent", column: "memory_percent"},
	{name: "disk_percent", column: "disk_percent"},
	{name: "disk_used_bytes", column: "disk_used_bytes"},
	{name: "battery_percent", column: "battery_percent"},
	{name: "load_avg_1", column: "load_avg_1"},
	{name: "network_rx_bytes", column: "network_rx_bytes", counter: true},
	{name: "network_tx_bytes", column: "network_tx_bytes", counter: true},
}

type execer interface {
	Exec(query string, args ...any) (sql.Result, error)
}

// ingestedUnix extracts whole-second unix time from the stored
// RFC3339Nano text. Sub-second digits are ignored: retention and
// rollup boundaries are second-granular by contract.
const ingestedUnix = `CAST(strftime('%s', substr(ingested_at, 1, 19)) AS INTEGER)`

func floorDiv(n, size int64) int64 { return (n / size) * size }

func ceilDiv(n, size int64) int64 {
	if n%size == 0 {
		return n
	}
	return (n/size + 1) * size
}

// alignedWindow returns [start, end) bucket bounds covering [from, to).
func alignedWindow(from, to time.Time, size int64) (int64, int64) {
	toSec := to.Unix()
	if to.Nanosecond() > 0 {
		toSec++
	}
	return floorDiv(from.Unix(), size), ceilDiv(toSec, size)
}

// RollupRange recomputes 5-minute and hourly rollups for buckets
// overlapping [from, to). It is idempotent and accepts late
// samples: re-running after inserting an old report rewrites only
// the affected buckets from the retained raw tier.
func (s *Store) RollupRange(from, to time.Time) error {
	if !to.After(from) {
		return nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := recompute5m(tx, from, to); err != nil {
		return err
	}
	if err := recompute1h(tx, from, to); err != nil {
		return err
	}
	return tx.Commit()
}

func recompute5m(ex execer, from, to time.Time) error {
	start, end := alignedWindow(from, to, bucket5mSeconds)
	if _, err := ex.Exec(
		`DELETE FROM metric_rollups
		 WHERE bucket_seconds = ? AND bucket_start >= ? AND bucket_start < ?`,
		bucket5mSeconds, start, end); err != nil {
		return err
	}
	fromStr := fmtTime(time.Unix(start, 0).UTC())
	toStr := fmtTime(time.Unix(end, 0).UTC())
	bucket := fmt.Sprintf("(%s / %d) * %d", ingestedUnix, bucket5mSeconds, bucket5mSeconds)
	for _, m := range rollupMetrics {
		sumExpr := "SUM(" + m.column + ")"
		if m.counter {
			sumExpr = "NULL"
		}
		q := fmt.Sprintf(`
			INSERT INTO metric_rollups(
				device_id, bucket_start, bucket_seconds, metric,
				sample_count, min_value, max_value, sum_value)
			SELECT device_id, %s AS bucket, %d, ?, COUNT(%s), MIN(%s), MAX(%s), %s
			FROM reports
			WHERE %s IS NOT NULL AND ingested_at >= ? AND ingested_at < ?
			GROUP BY device_id, bucket`,
			bucket, bucket5mSeconds, m.column, m.column, m.column, sumExpr, m.column)
		if _, err := ex.Exec(q, m.name, fromStr, toStr); err != nil {
			return fmt.Errorf("rollup 5m metric %s: %w", m.name, err)
		}
	}
	return nil
}

func recompute1h(ex execer, from, to time.Time) error {
	start, end := alignedWindow(from, to, bucket1hSeconds)
	if _, err := ex.Exec(
		`DELETE FROM metric_rollups
		 WHERE bucket_seconds = ? AND bucket_start >= ? AND bucket_start < ?`,
		bucket1hSeconds, start, end); err != nil {
		return err
	}
	// Hourly aggregates weight 5-minute sums by sample_count:
	// SUM(sum_value) / SUM(sample_count) is the correct average.
	_, err := ex.Exec(`
		INSERT INTO metric_rollups(
			device_id, bucket_start, bucket_seconds, metric,
			sample_count, min_value, max_value, sum_value)
		SELECT device_id, (bucket_start / 3600) * 3600 AS bucket, 3600,
		       metric, SUM(sample_count), MIN(min_value), MAX(max_value),
		       SUM(sum_value)
		FROM metric_rollups
		WHERE bucket_seconds = 300 AND bucket_start >= ? AND bucket_start < ?
		GROUP BY device_id, bucket, metric`, start, end)
	if err != nil {
		return fmt.Errorf("rollup 1h: %w", err)
	}
	return nil
}

// Rollups returns stored rollup rows for one device and tier over
// [from, to), ordered by bucket then metric.
func (s *Store) Rollups(deviceID string, bucketSeconds int, from, to time.Time) ([]Rollup, error) {
	if bucketSeconds != bucket5mSeconds && bucketSeconds != bucket1hSeconds {
		return nil, fmt.Errorf("unsupported bucket_seconds %d", bucketSeconds)
	}
	start, end := alignedWindow(from, to, int64(bucketSeconds))
	rows, err := s.db.Query(`
		SELECT device_id, bucket_start, metric, sample_count,
		       min_value, max_value, sum_value
		FROM metric_rollups
		WHERE device_id = ? AND bucket_seconds = ?
		  AND bucket_start >= ? AND bucket_start < ?
		ORDER BY bucket_start, metric`, deviceID, bucketSeconds, start, end)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Rollup
	for rows.Next() {
		var r Rollup
		var bucket int64
		var sum sql.NullFloat64
		if err := rows.Scan(&r.DeviceID, &bucket, &r.Metric,
			&r.SampleCount, &r.MinValue, &r.MaxValue, &sum); err != nil {
			return nil, err
		}
		r.BucketStart = time.Unix(bucket, 0).UTC()
		r.BucketSeconds = bucketSeconds
		if sum.Valid {
			v := sum.Float64
			r.SumValue = &v
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// RetentionStats summarizes one RunRetention pass.
type RetentionStats struct {
	WindowFrom      time.Time
	WindowTo        time.Time
	RawDeleted      int64
	Rollup5mDeleted int64
	Rollup1hDeleted int64
}

// RunRetention recomputes rollups over the retained raw window
// ([now-RawRetention, now], 5-minute aligned) and then purges each
// tier past its window, in one transaction. Late samples are
// honored while their raw row survives; after raw purge the
// already-computed buckets stand. Caller cadence is hourly (see
// cmd/coreview); tests pass a fake now for determinism.
func (s *Store) RunRetention(now time.Time) (RetentionStats, error) {
	now = now.UTC()
	winStart, winEnd := alignedWindow(now.Add(-RawRetention), now, bucket5mSeconds)
	stats := RetentionStats{
		WindowFrom: time.Unix(winStart, 0).UTC(),
		WindowTo:   time.Unix(winEnd, 0).UTC(),
	}
	tx, err := s.db.Begin()
	if err != nil {
		return stats, err
	}
	defer tx.Rollback()

	// Preserve last-seen monotonically before raw purge can erase it
	// (deviceSelect coalesces the archived column with any surviving
	// raw rows).
	if _, err := tx.Exec(`
		UPDATE devices
		SET last_seen_at = (
			SELECT MAX(v) FROM (
				SELECT MAX(r.ingested_at) AS v FROM reports r WHERE r.device_id = devices.id
				UNION ALL
				SELECT devices.last_seen_at AS v WHERE devices.last_seen_at IS NOT NULL
			)
		)
		WHERE EXISTS (SELECT 1 FROM reports r WHERE r.device_id = devices.id)`); err != nil {
		return stats, fmt.Errorf("preserve last-seen: %w", err)
	}
	// Roll up any older unrolled raw rows (e.g., after downtime) before purging < winStart.
	rollupFrom := stats.WindowFrom
	var minOld sql.NullString
	if err := tx.QueryRow(
		`SELECT MIN(ingested_at) FROM reports WHERE ingested_at < ?`,
		fmtTime(stats.WindowFrom)).Scan(&minOld); err != nil {
		return stats, fmt.Errorf("scan unrolled raw rows: %w", err)
	}
	if minOld.Valid {
		if t, parseErr := time.Parse(time.RFC3339Nano, minOld.String); parseErr == nil && t.Before(rollupFrom) {
			rollupFrom = t
		}
	}
	if err := recompute5m(tx, rollupFrom, stats.WindowTo); err != nil {
		return stats, err
	}
	if err := recompute1h(tx, rollupFrom, stats.WindowTo); err != nil {
		return stats, err
	}
	// Purge strictly older than aligned winStart so active boundary buckets stay intact across reruns.
	res, err := tx.Exec(`DELETE FROM reports WHERE ingested_at < ?`, fmtTime(stats.WindowFrom))
	if err != nil {
		return stats, err
	}
	stats.RawDeleted, _ = res.RowsAffected()
	deleted, err := purgeOlder(tx,
		`DELETE FROM metric_rollups WHERE bucket_seconds = 300 AND bucket_start < ?`,
		floorDiv(now.Add(-Rollup5mRetention).Unix(), bucket5mSeconds))
	if err != nil {
		return stats, err
	}
	stats.Rollup5mDeleted = deleted
	deleted, err = purgeOlder(tx,
		`DELETE FROM metric_rollups WHERE bucket_seconds = 3600 AND bucket_start < ?`,
		floorDiv(now.Add(-Rollup1hRetention).Unix(), bucket1hSeconds))
	if err != nil {
		return stats, err
	}
	stats.Rollup1hDeleted = deleted
	if _, err := tx.Exec(`DELETE FROM sessions WHERE expires_at <= ?`, fmtTime(now)); err != nil {
		return stats, fmt.Errorf("purge expired sessions: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return stats, err
	}
	return stats, nil
}

func purgeOlder(ex execer, query string, beforeUnix int64) (int64, error) {
	res, err := ex.Exec(query, beforeUnix)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return n, nil
}
