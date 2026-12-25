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
