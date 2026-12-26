package store

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestBackupRestoreRoundTrip(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "coreview.db")
	s := openPath(t, src)
	dev := enrollTestDevice(t, s, "code-backup", "srv")
	at := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	insertCPUReport(t, s, dev.ID, 7, at, 42)
	if _, err := s.RunRetention(at.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}

	bak := filepath.Join(dir, "backup.db")
	if err := s.Backup(bak); err != nil {
		t.Fatal(err)
	}
	if err := s.Backup(bak); err == nil {
		t.Fatal("second backup to existing dest accepted")
	}

	dest := filepath.Join(dir, "restored", "coreview.db")
	// Stale sidecars must not survive the restore.
	if err := os.MkdirAll(filepath.Dir(dest), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dest+"-wal", []byte("stale"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := RestoreFile(bak, dest); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dest + "-wal"); !os.IsNotExist(err) {
		t.Fatalf("stale WAL survived restore (stat err = %v)", err)
	}

	s2 := openPath(t, dest)
	got, err := s2.GetDevice(dev.ID)
	if err != nil || got.Fingerprint != dev.Fingerprint {
		t.Fatalf("restored device = %+v, %v", got, err)
	}
	latest, err := s2.LatestReport(dev.ID)
	if err != nil || latest.Report.Seq != 7 {
		t.Fatalf("restored latest = %+v, %v", latest, err)
	}
	rows, err := s2.Rollups(dev.ID, bucket5mSeconds, at.Add(-time.Hour), at.Add(time.Hour))
	if err != nil || len(rows) == 0 {
		t.Fatalf("restored rollups = %+v, %v", rows, err)
	}
}

func TestRestoreRejectsNonDatabase(t *testing.T) {
	dir := t.TempDir()
	bad := filepath.Join(dir, "bad.db")
	if err := os.WriteFile(bad, []byte("not a sqlite database"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := RestoreFile(bad, filepath.Join(dir, "out.db")); err == nil {
		t.Fatal("restore of non-database accepted")
	}
	missing := filepath.Join(dir, "does-not-exist.db")
	if err := RestoreFile(missing, filepath.Join(dir, "out.db")); err == nil {
		t.Fatal("restore of missing backup accepted")
	}
	if _, err := os.Stat(missing); !os.IsNotExist(err) {
		t.Fatalf("validate created stray file at missing path: err=%v", err)
	}
	if runtime.GOOS != "windows" {
		s := openPath(t, filepath.Join(dir, "perm.db"))
		bak := filepath.Join(dir, "perm-bak.db")
		if err := s.Backup(bak); err != nil {
			t.Fatal(err)
		}
		info, err := os.Stat(bak)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Fatalf("backup mode = %o, want 0600", info.Mode().Perm())
		}
	}
}
