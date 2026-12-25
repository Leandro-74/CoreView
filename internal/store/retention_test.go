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
