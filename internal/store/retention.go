package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"coreview/internal/protocol"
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
	{name: "cpu_temp_c", column: "cpu_temp_c"},
	{name: "cpu_power_w", column: "cpu_power_w"},
	{name: "cpu_freq_mhz", column: "cpu_freq_mhz"},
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
	Query(query string, args ...any) (*sql.Rows, error)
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
	if err := recompute5mGPUs(ex, fromStr, toStr); err != nil {
		return err
	}
	return recompute5mExtensions(ex, fromStr, toStr)
}

func recompute5mExtensions(ex execer, fromStr, toStr string) error {
	// Load metric kinds per device/extension so counters set sum_value=NULL
	// and string metrics are skipped.
	kindMap := make(map[string]string) // "<deviceID>|<extID>|<key>" -> kind
	extRows, err := ex.Query(`SELECT device_id, ext_id, manifest_json FROM device_extensions`)
	if err != nil {
		return fmt.Errorf("query extension manifests for rollups: %w", err)
	}
	for extRows.Next() {
		var devID, extID, mRaw string
		if err := extRows.Scan(&devID, &extID, &mRaw); err != nil {
			extRows.Close()
			return err
		}
		var m protocol.ExtensionManifest
		if err := json.Unmarshal([]byte(mRaw), &m); err != nil {
			continue
		}
		for _, met := range m.Metrics {
			kindMap[devID+"|"+extID+"|"+met.Key] = met.Kind
		}
	}
	if err := extRows.Err(); err != nil {
		extRows.Close()
		return err
	}
	extRows.Close()

	rows, err := ex.Query(`
		SELECT device_id, `+ingestedUnix+`, extensions_json
		FROM reports
		WHERE extensions_json IS NOT NULL AND extensions_json != ''
		  AND ingested_at >= ? AND ingested_at < ?`, fromStr, toStr)
	if err != nil {
		return fmt.Errorf("query extension rollups: %w", err)
	}
	defer rows.Close()

	const maxExtRollupKeysPerDevice = 512
	acc := make(map[rollupKey]*rollupAccum)
	devKeys := make(map[string]map[string]struct{})
	for rows.Next() {
		var deviceID, extRaw string
		var unixSec int64
		if err := rows.Scan(&deviceID, &unixSec, &extRaw); err != nil {
			return err
		}
		var exts map[string]protocol.ExtensionSample
		if err := json.Unmarshal([]byte(extRaw), &exts); err != nil {
			continue
		}
		bucket := floorDiv(unixSec, bucket5mSeconds)
		seen := devKeys[deviceID]
		for extID, sample := range exts {
			if !protocol.ValidExtensionID(extID) {
				continue
			}
			for key, rawVal := range sample.Values {
				if !protocol.ValidExtensionID(key) {
					continue
				}
				kind, ok := kindMap[deviceID+"|"+extID+"|"+key]
				if !ok || kind == "string" {
					continue
				}
				fval, ok := rawVal.(float64)
				if !ok {
					continue
				}
				metricName := "ext." + extID + "." + key
				if seen == nil {
					seen = make(map[string]struct{})
					devKeys[deviceID] = seen
				}
				if _, exists := seen[metricName]; !exists {
					if len(seen) >= maxExtRollupKeysPerDevice {
						continue
					}
					seen[metricName] = struct{}{}
				}
				addRollupSample(acc, deviceID, bucket, metricName, fval, kind == "counter")
			}
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	return flushRollupAccum(ex, acc)
}

type rollupAccum struct {
	deviceID    string
	bucketStart int64
	metric      string
	count       int64
	min         float64
	max         float64
	sum         float64
	counter     bool
}

type rollupKey struct {
	deviceID    string
	bucketStart int64
	metric      string
}

func addRollupSample(acc map[rollupKey]*rollupAccum, deviceID string, bucketStart int64, metric string, val float64, counter bool) {
	k := rollupKey{deviceID: deviceID, bucketStart: bucketStart, metric: metric}
	a, ok := acc[k]
	if !ok {
		acc[k] = &rollupAccum{
			deviceID: deviceID, bucketStart: bucketStart, metric: metric,
			count: 1, min: val, max: val, sum: val, counter: counter,
		}
		return
	}
	a.count++
	if val < a.min {
		a.min = val
	}
	if val > a.max {
		a.max = val
	}
	if !counter {
		a.sum += val
	}
}

func flushRollupAccum(ex execer, acc map[rollupKey]*rollupAccum) error {
	for _, a := range acc {
		var sumArg any
		if !a.counter {
			sumArg = a.sum
		}
		if _, err := ex.Exec(`
			INSERT INTO metric_rollups(
				device_id, bucket_start, bucket_seconds, metric,
				sample_count, min_value, max_value, sum_value)
			VALUES(?, ?, ?, ?, ?, ?, ?, ?)`,
			a.deviceID, a.bucketStart, bucket5mSeconds, a.metric,
			a.count, a.min, a.max, sumArg); err != nil {
			return err
		}
	}
	return nil
}

func recompute5mGPUs(ex execer, fromStr, toStr string) error {
	rows, err := ex.Query(`
		SELECT device_id, `+ingestedUnix+`, gpus_json
		FROM reports
		WHERE gpus_json IS NOT NULL AND gpus_json != ''
		  AND ingested_at >= ? AND ingested_at < ?`, fromStr, toStr)
	if err != nil {
		return fmt.Errorf("query gpu rollups: %w", err)
	}
	defer rows.Close()

	acc := make(map[rollupKey]*rollupAccum)
	for rows.Next() {
		var deviceID, gpusRaw string
		var unixSec int64
		if err := rows.Scan(&deviceID, &unixSec, &gpusRaw); err != nil {
			return err
		}
		var gpus []protocol.GPUStats
		if err := json.Unmarshal([]byte(gpusRaw), &gpus); err != nil {
			continue
		}
		bucket := floorDiv(unixSec, bucket5mSeconds)
		for _, g := range gpus {
			if g.Index < 0 || g.Index >= 16 {
				continue
			}
			prefix := fmt.Sprintf("gpu.%d.", g.Index)
			if g.UtilPercent != nil {
				addRollupSample(acc, deviceID, bucket, prefix+"util_percent", *g.UtilPercent, false)
			}
			if g.PowerW != nil {
				addRollupSample(acc, deviceID, bucket, prefix+"power_w", *g.PowerW, false)
			}
			if g.FreqMHz != nil {
				addRollupSample(acc, deviceID, bucket, prefix+"freq_mhz", *g.FreqMHz, false)
			}
			if g.VRAMPercent != nil {
				addRollupSample(acc, deviceID, bucket, prefix+"vram_percent", *g.VRAMPercent, false)
			}
			if g.TempC != nil {
				addRollupSample(acc, deviceID, bucket, prefix+"temp_c", *g.TempC, false)
			}
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	return flushRollupAccum(ex, acc)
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
