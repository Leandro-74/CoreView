package store

import (
	"path/filepath"
	"testing"
	"time"

	"coreview/internal/protocol"
)

func enrollTestDevice(t *testing.T, s *Store, code, name string) Device {
	t.Helper()
	h := protocol.HashSecret(code)
	if _, _, err := s.CreateEnrollment(h, time.Minute); err != nil {
		t.Fatal(err)
	}
	dev, err := s.RedeemEnrollment(h, name, "pub-"+code, "fp-"+code)
	if err != nil {
		t.Fatal(err)
	}
	return dev
}

func openPath(t *testing.T, path string) *Store {
	t.Helper()
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestRetentionSchemaMigration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db")
	s := openPath(t, path)
	dev := enrollTestDevice(t, s, "code-schema", "srv")
	at := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	cpu := 10.0
	r := protocol.Report{BootID: "boot", AgentStartID: "start", Seq: 1,
		CollectedAt: at, CPUPercent: &cpu}
	if _, err := s.InsertReport(dev.ID, r, at); err != nil {
		t.Fatal(err)
	}
	// Simulate a pre-#7 database: drop the new column, reopen, and
	// require migrate() to re-add it without losing the device.
	if _, err := s.db.Exec(`ALTER TABLE devices DROP COLUMN last_seen_at`); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s2 := openPath(t, path)
	var n int
	if err := s2.db.QueryRow(`SELECT COUNT(*) FROM metric_rollups`).Scan(&n); err != nil {
		t.Fatalf("metric_rollups missing after migration: %v", err)
	}
	got, err := s2.GetDevice(dev.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.LastSeenAt == nil || !got.LastSeenAt.Equal(at) {
		t.Fatalf("last_seen_at = %v, want %v", got.LastSeenAt, at)
	}
}

func insertCPUReport(t *testing.T, s *Store, deviceID string, seq uint64, at time.Time, cpu float64) {
	t.Helper()
	r := protocol.Report{BootID: "boot", AgentStartID: "start", Seq: seq,
		CollectedAt: at, CPUPercent: &cpu}
	if _, err := s.InsertReport(deviceID, r, at); err != nil {
		t.Fatal(err)
	}
}

func findRollup(t *testing.T, rows []Rollup, bucket time.Time, metric string) Rollup {
	t.Helper()
	for _, r := range rows {
		if r.BucketStart.Equal(bucket) && r.Metric == metric {
			return r
		}
	}
	t.Fatalf("rollup bucket %v metric %s not found in %+v", bucket, metric, rows)
	return Rollup{}
}

func TestRollupRangeCorrectAndLateSample(t *testing.T) {
	s := openTemp(t)
	dev := enrollTestDevice(t, s, "code-rollup", "srv")
	base := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	insertCPUReport(t, s, dev.ID, 1, base.Add(10*time.Second), 10)
	insertCPUReport(t, s, dev.ID, 2, base.Add(130*time.Second), 30)
	insertCPUReport(t, s, dev.ID, 3, base.Add(310*time.Second), 50)

	from := base.Add(-time.Hour)
	to := base.Add(2 * time.Hour)
	if err := s.RollupRange(from, to); err != nil {
		t.Fatal(err)
	}
	rows, err := s.Rollups(dev.ID, bucket5mSeconds, from, to)
	if err != nil {
		t.Fatal(err)
	}
	first := findRollup(t, rows, base, "cpu_percent")
	if first.SampleCount != 2 || first.MinValue != 10 || first.MaxValue != 30 ||
		first.SumValue == nil || *first.SumValue != 40 {
		t.Fatalf("first 5m bucket = %+v", first)
	}
	second := findRollup(t, rows, base.Add(300*time.Second), "cpu_percent")
	if second.SampleCount != 1 || second.MaxValue != 50 {
		t.Fatalf("second 5m bucket = %+v", second)
	}
	hourly, err := s.Rollups(dev.ID, bucket1hSeconds, from, to)
	if err != nil {
		t.Fatal(err)
	}
	h := findRollup(t, hourly, base, "cpu_percent")
	if h.SampleCount != 3 || h.MinValue != 10 || h.MaxValue != 50 ||
		h.SumValue == nil || *h.SumValue != 90 {
		t.Fatalf("hourly bucket = %+v (weighted avg must be 30)", h)
	}

	// Late sample inside the first bucket: recompute must fold it in.
	insertCPUReport(t, s, dev.ID, 4, base.Add(60*time.Second), 20)
	if err := s.RollupRange(from, to); err != nil {
		t.Fatal(err)
	}
	rows, _ = s.Rollups(dev.ID, bucket5mSeconds, from, to)
	first = findRollup(t, rows, base, "cpu_percent")
	if first.SampleCount != 3 || first.MinValue != 10 || first.MaxValue != 30 ||
		first.SumValue == nil || *first.SumValue != 60 {
		t.Fatalf("late-sample bucket = %+v", first)
	}
	// Idempotent: a third run changes nothing.
	if err := s.RollupRange(from, to); err != nil {
		t.Fatal(err)
	}
	again, _ := s.Rollups(dev.ID, bucket5mSeconds, from, to)
	if len(again) != len(rows) {
		t.Fatalf("idempotent rerun rows %d -> %d", len(rows), len(again))
	}
}

func TestRunRetentionPurgesRawAndKeepsRollupsAndLastSeen(t *testing.T) {
	s := openTemp(t)
	dev := enrollTestDevice(t, s, "code-retention", "srv")
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	old := now.Add(-3 * 24 * time.Hour)
	recent := now.Add(-time.Hour)
	insertCPUReport(t, s, dev.ID, 1, old, 10)
	insertCPUReport(t, s, dev.ID, 2, recent, 20)

	stats, err := s.RunRetention(now)
	if err != nil {
		t.Fatal(err)
	}
	if stats.RawDeleted != 0 {
		t.Fatalf("first run raw deleted = %d, want 0", stats.RawDeleted)
	}
	rows, _ := s.Rollups(dev.ID, bucket5mSeconds, old.Add(-time.Hour), now)
	findRollup(t, rows, old.Truncate(300*time.Second), "cpu_percent")

	// Advance 8 days: both raw rows expire, buckets stand, and
	// last-seen survives full raw expiry via the archived column.
	later := now.Add(8 * 24 * time.Hour)
	stats, err = s.RunRetention(later)
	if err != nil {
		t.Fatal(err)
	}
	if stats.RawDeleted != 2 {
		t.Fatalf("second run raw deleted = %d, want 2", stats.RawDeleted)
	}
	rows, _ = s.Rollups(dev.ID, bucket5mSeconds, old.Add(-time.Hour), now)
	findRollup(t, rows, old.Truncate(300*time.Second), "cpu_percent")
	got, err := s.GetDevice(dev.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.LastSeenAt == nil || !got.LastSeenAt.Equal(recent) {
		t.Fatalf("last_seen_at after purge = %v, want %v", got.LastSeenAt, recent)
	}
	if _, err := s.LatestReport(dev.ID); err != ErrNotFound {
		t.Fatalf("latest after purge err = %v, want ErrNotFound", err)
	}

	// Advance past the 5-minute window: 5m tier purges, hourly stays.
	far := now.Add(100 * 24 * time.Hour)
	stats, err = s.RunRetention(far)
	if err != nil {
		t.Fatal(err)
	}
	if stats.Rollup5mDeleted == 0 {
		t.Fatal("5m rollups not purged past 90d window")
	}
	rows, _ = s.Rollups(dev.ID, bucket5mSeconds, old.Add(-time.Hour), now)
	if len(rows) != 0 {
		t.Fatalf("5m rows after purge = %+v", rows)
	}
	hourly, _ := s.Rollups(dev.ID, bucket1hSeconds, old.Add(-time.Hour), now)
	findRollup(t, hourly, old.Truncate(time.Hour), "cpu_percent")
}
