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

func TestRunRetentionBoundarySafetyAndUnrolledOldRows(t *testing.T) {
	s := openTemp(t)
	dev := enrollTestDevice(t, s, "code-ret-bound", "srv")
	now := time.Date(2026, 12, 24, 12, 3, 0, 0, time.UTC)
	// Raw sample inside the active boundary 5m bucket [winStart, now-RawRetention):
	// winStart = 12:00 on Dec 17; sample at 12:01 on Dec 17 must survive raw purge.
	boundarySample := now.Add(-RawRetention).Add(-2 * time.Minute)
	// Much older unrolled sample (10 days old) must be rolled up before raw purge deletes it.
	ancientSample := now.Add(-10 * 24 * time.Hour).Add(500 * time.Millisecond)
	insertCPUReport(t, s, dev.ID, 1, boundarySample, 25)
	insertCPUReport(t, s, dev.ID, 2, ancientSample, 75)

	stats, err := s.RunRetention(now)
	if err != nil {
		t.Fatal(err)
	}
	if stats.RawDeleted != 1 {
		t.Fatalf("raw deleted = %d, want only the 10d ancient sample", stats.RawDeleted)
	}
	// Rerun at the next minute: boundary sample survived, so bucket remains intact.
	if _, err := s.RunRetention(now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	rows, err := s.Rollups(dev.ID, bucket5mSeconds, boundarySample.Add(-5*time.Minute), boundarySample.Add(5*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	findRollup(t, rows, boundarySample.Truncate(300*time.Second), "cpu_percent")

	// Ancient 10d sample was rolled up before purge!
	ancientRows, err := s.Rollups(dev.ID, bucket5mSeconds, ancientSample.Truncate(300*time.Second), ancientSample.Truncate(300*time.Second).Add(5*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	findRollup(t, ancientRows, ancientSample.Truncate(300*time.Second), "cpu_percent")

	// alignedWindow includes trailing bucket when `to` has non-zero nanoseconds past boundary.
	bStart, bEnd := alignedWindow(time.Unix(300, 0).UTC(), time.Unix(600, 1).UTC(), 300)
	if bStart != 300 || bEnd != 900 {
		t.Fatalf("alignedWindow ns ceiling = [%d,%d), want [300,900)", bStart, bEnd)
	}

	// Verify expired sessions are purged by RunRetention.
	u, err := s.CreateUser("retuser", "hash-x")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.CreateSession(Session{
		IDHash: "exp-hash", UserID: u.ID,
		CreatedAt: now.Add(-time.Hour), ExpiresAt: now.Add(-time.Second), LastSeenAt: now.Add(-time.Minute),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RunRetention(now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetSessionUser("exp-hash"); err != ErrNotFound {
		t.Fatalf("expired session still exists: %v", err)
	}
}

func TestCPUDetailedAndGPURollupsAndMigration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hw.db")
	s := openPath(t, path)
	dev := enrollTestDevice(t, s, "code-hw", "ws")
	base := time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)

	f64p := func(v float64) *float64 { return &v }
	u64p := func(v uint64) *uint64 { return &v }

	r1 := protocol.Report{
		BootID: "b1", AgentStartID: "a1", Seq: 1, CollectedAt: base.Add(10 * time.Second),
		CPUPercent: f64p(30), CPUPerCorePercent: []float64{20, 40},
		CPUTempC: f64p(55), CPUPowerW: f64p(25), CPUFreqMHz: f64p(3200),
		GPUs: []protocol.GPUStats{{
			Index: 0, Name: "RTX", Vendor: "nvidia",
			UtilPercent: f64p(40), PowerW: f64p(80), FreqMHz: f64p(1500),
			VRAMUsedBytes: u64p(2 << 30), VRAMTotalBytes: u64p(8 << 30),
			VRAMPercent: f64p(25), TempC: f64p(50),
		}},
	}
	r2 := protocol.Report{
		BootID: "b1", AgentStartID: "a1", Seq: 2, CollectedAt: base.Add(20 * time.Second),
		CPUPercent: f64p(50), CPUPerCorePercent: []float64{45, 55},
		CPUTempC: f64p(65), CPUPowerW: f64p(45), CPUFreqMHz: f64p(4000),
		GPUs: []protocol.GPUStats{{
			Index: 0, Name: "RTX", Vendor: "nvidia",
			UtilPercent: f64p(80), PowerW: f64p(120), FreqMHz: f64p(2100),
			VRAMUsedBytes: u64p(4 << 30), VRAMTotalBytes: u64p(8 << 30),
			VRAMPercent: f64p(50), TempC: f64p(64),
		}},
	}
	if _, err := s.InsertReport(dev.ID, r1, base.Add(10*time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.InsertReport(dev.ID, r2, base.Add(20*time.Second)); err != nil {
		t.Fatal(err)
	}

	latest, err := s.LatestReport(dev.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(latest.Report.CPUPerCorePercent) != 2 || *latest.Report.CPUTempC != 65 ||
		len(latest.Report.GPUs) != 1 || *latest.Report.GPUs[0].TempC != 64 {
		t.Fatalf("latest hardware round-trip mismatch: %+v", latest.Report)
	}

	if err := s.RollupRange(base, base.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	rows, err := s.Rollups(dev.ID, bucket5mSeconds, base, base.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	cpuTemp := findRollup(t, rows, base, "cpu_temp_c")
	if cpuTemp.SampleCount != 2 || cpuTemp.MinValue != 55 || cpuTemp.MaxValue != 65 || *cpuTemp.SumValue != 120 {
		t.Fatalf("cpu_temp_c rollup = %+v", cpuTemp)
	}
	gpuTemp := findRollup(t, rows, base, "gpu.0.temp_c")
	if gpuTemp.SampleCount != 2 || gpuTemp.MinValue != 50 || gpuTemp.MaxValue != 64 || *gpuTemp.SumValue != 114 {
		t.Fatalf("gpu.0.temp_c rollup = %+v", gpuTemp)
	}
}
