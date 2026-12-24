package store

import (
	"path/filepath"
	"testing"
	"time"

	"coreview/internal/protocol"
)

func openTemp(t *testing.T) *Store {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestEnrollmentSingleUseAndDeviceLifecycle(t *testing.T) {
	s := openTemp(t)
	hash := protocol.HashSecret("pairing-code-1")
	if _, _, err := s.CreateEnrollment(hash, 10*time.Minute); err != nil {
		t.Fatal(err)
	}
	dev, err := s.RedeemEnrollment(hash, "laptop", "pubkey-a", "fp-a")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.RedeemEnrollment(hash, "laptop2", "pubkey-b", "fp-b"); err != ErrEnrollmentBad {
		t.Fatalf("second redeem: got %v, want ErrEnrollmentBad", err)
	}
	got, err := s.GetDevice(dev.ID)
	if err != nil || got.Fingerprint != "fp-a" {
		t.Fatalf("get device = %+v, %v", got, err)
	}
	if err := s.RevokeDevice(dev.ID); err != nil {
		t.Fatal(err)
	}
	got, _ = s.GetDevice(dev.ID)
	if got.RevokedAt == nil {
		t.Fatal("device not marked revoked")
	}
	if err := s.RevokeDevice("missing"); err != ErrNotFound {
		t.Fatalf("revoke missing = %v, want ErrNotFound", err)
	}
}

func TestExpiredEnrollmentRejected(t *testing.T) {
	s := openTemp(t)
	hash := protocol.HashSecret("pairing-code-2")
	if _, _, err := s.CreateEnrollment(hash, -time.Minute); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RedeemEnrollment(hash, "x", "pubkey-x", "fp-x"); err != ErrEnrollmentBad {
		t.Fatalf("expired redeem = %v, want ErrEnrollmentBad", err)
	}
}

func TestDuplicateKeyRejected(t *testing.T) {
	s := openTemp(t)
	h1 := protocol.HashSecret("code-a")
	h2 := protocol.HashSecret("code-b")
	s.CreateEnrollment(h1, time.Minute)
	s.CreateEnrollment(h2, time.Minute)
	if _, err := s.RedeemEnrollment(h1, "a", "same-pub", "same-fp"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RedeemEnrollment(h2, "b", "same-pub", "same-fp"); err != ErrDuplicateKey {
		t.Fatalf("duplicate key = %v, want ErrDuplicateKey", err)
	}
}

func TestReportIdempotencyAndLatest(t *testing.T) {
	s := openTemp(t)
	h := protocol.HashSecret("code-c")
	s.CreateEnrollment(h, time.Minute)
	dev, err := s.RedeemEnrollment(h, "srv", "pub", "fp")
	if err != nil {
		t.Fatal(err)
	}
	cpu := 42.0
	r := protocol.Report{BootID: "boot", AgentStartID: "start", Seq: 7,
		CollectedAt: time.Now(), CPUPercent: &cpu}
	dup, err := s.InsertReport(dev.ID, r, time.Now())
	if err != nil || dup {
		t.Fatalf("first insert dup=%v err=%v", dup, err)
	}
	dup, err = s.InsertReport(dev.ID, r, time.Now())
	if err != nil || !dup {
		t.Fatalf("second insert dup=%v err=%v, want duplicate", dup, err)
	}
	latest, err := s.LatestReport(dev.ID)
	if err != nil {
		t.Fatal(err)
	}
	if latest.Report.Seq != 7 || latest.Report.CPUPercent == nil || *latest.Report.CPUPercent != 42 {
		t.Fatalf("latest = %+v", latest.Report)
	}
	list, err := s.ListDevices()
	if err != nil || len(list) != 1 || list[0].LastSeenAt == nil {
		t.Fatalf("list = %+v, %v", list, err)
	}
}

func TestIntervalDefaultAndBounds(t *testing.T) {
	s := openTemp(t)
	n, err := s.GetInterval()
	if err != nil || n != protocol.DefaultIntervalSecond {
		t.Fatalf("default interval = %d, %v", n, err)
	}
	if err := s.SetInterval(5); err != nil {
		t.Fatal(err)
	}
	if n, _ := s.GetInterval(); n != 5 {
		t.Fatalf("interval after set = %d", n)
	}
	if err := s.SetInterval(0); err == nil {
		t.Fatal("interval 0 accepted")
	}
}
