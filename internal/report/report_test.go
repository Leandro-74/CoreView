package report

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"coreview/internal/protocol"
	"coreview/internal/store"
)

func openStore(t *testing.T) *store.Store {
	t.Helper()
	s, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func makeDevice(t *testing.T, s *store.Store, code, name, class string) string {
	t.Helper()
	h := protocol.HashSecret(code)
	if _, _, err := s.CreateEnrollment(h, time.Minute); err != nil {
		t.Fatal(err)
	}
	dev, err := s.RedeemEnrollment(h, name, "pub-"+code, "fp-"+code)
	if err != nil {
		t.Fatal(err)
	}
	if class != "" {
		if err := s.SetDeviceClass(dev.ID, class); err != nil {
			t.Fatal(err)
		}
	}
	return dev.ID
}

func insertRich(t *testing.T, s *store.Store, deviceID string, seq uint64, collected, ingested time.Time, uptime uint64, disk, cpu *float64) {
	t.Helper()
	r := protocol.Report{BootID: "boot", AgentStartID: "start", Seq: seq,
		CollectedAt: collected, UptimeSecs: uptime}
	if disk != nil {
		v := *disk
		r.DiskPercent = &v
	}
	if cpu != nil {
		v := *cpu
		r.CPUPercent = &v
	}
	if _, err := s.InsertReport(deviceID, r, ingested); err != nil {
		t.Fatal(err)
	}
}

func fptr(v float64) *float64 { return &v }

func TestBuildDailyExcludesMaintenanceNoise(t *testing.T) {
	s := openStore(t)
	now := time.Date(2026, 12, 25, 9, 0, 0, 0, time.UTC)
	diskDev := makeDevice(t, s, "code-daily-disk", "diskdev", "")
	silentDev := makeDevice(t, s, "code-daily-silent", "silentdev", "")
	maintDev := makeDevice(t, s, "code-daily-maint", "maintdev", "")

	// Disk trend: 80% a day ago (rolled up), 92% now.
	insertRich(t, s, diskDev, 1, now.Add(-24*time.Hour), now.Add(-24*time.Hour), 1000, fptr(80), fptr(10))
	insertRich(t, s, diskDev, 2, now.Add(-10*time.Minute), now.Add(-10*time.Minute), 2000, fptr(92), fptr(10))
	if err := s.RollupRange(now.Add(-25*time.Hour), now); err != nil {
		t.Fatal(err)
	}
	insertRich(t, s, silentDev, 1, now.Add(-2*time.Hour), now.Add(-2*time.Hour), 1000, fptr(10), fptr(10))
	insertRich(t, s, maintDev, 1, now.Add(-2*time.Hour), now.Add(-2*time.Hour), 1000, fptr(10), fptr(10))
	if _, err := s.CreateMaintenanceWindow(store.MaintenanceWindow{
		DeviceID: maintDev, StartsAt: now.Add(-3 * time.Hour),
		EndsAt: now.Add(time.Hour), Timezone: "UTC", Reason: "upgrade",
	}); err != nil {
		t.Fatal(err)
	}
	for _, pair := range [][3]any{
		{store.Incident{Fingerprint: "r1|" + diskDev, RuleName: "disk-<b>rule</b>", DeviceID: diskDev,
			Dimension: "disk_percent", Metric: "disk_percent", Severity: store.SeverityWarning,
			State: store.IncidentFiring, FirstSeenAt: now.Add(-time.Hour)}, nil, nil},
		{store.Incident{Fingerprint: "r2|" + maintDev, RuleName: "maint-rule", DeviceID: maintDev,
			Dimension: "disk_percent", Metric: "disk_percent", Severity: store.SeverityWarning,
			State: store.IncidentFiring, FirstSeenAt: now.Add(-2 * time.Hour)}, nil, nil},
	} {
		inc := pair[0].(store.Incident)
		if _, err := s.CreateIncident(inc); err != nil {
			t.Fatal(err)
		}
	}

	b := &Builder{Store: s}
	rep, err := b.BuildDaily(now, time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	text := RenderText(rep)
	for _, want := range []string{"diskdev: disk at 92%", "full in", "silentdev: unresponsive", "disk-<b>rule</b>"} {
		if !strings.Contains(text, want) {
			t.Fatalf("daily digest missing %q:\n%s", want, text)
		}
	}
	for _, banned := range []string{"maint-rule", "maintdev: unresponsive"} {
		if strings.Contains(text, banned) {
			t.Fatalf("daily digest includes maintenance noise %q:\n%s", banned, text)
		}
	}
	html := RenderHTML(rep)
	if strings.Contains(html, "<b>rule</b>") || !strings.Contains(html, "&lt;b&gt;rule&lt;/b&gt;") {
		t.Fatalf("HTML rendering not escaped:\n%s", html)
	}
}

func TestBuildWeeklySuspendAvailability(t *testing.T) {
	s := openStore(t)
	day0 := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	dev := makeDevice(t, s, "code-weekly", "suspenddev", store.DeviceClassServer)
	insertRich(t, s, dev, 1, day0, day0, 1000, fptr(10), fptr(10))
	insertRich(t, s, dev, 2, day0.Add(2*time.Hour), day0.Add(2*time.Hour), 1300, fptr(10), fptr(10))
	insertRich(t, s, dev, 3, day0.Add(2*time.Hour+30*time.Second), day0.Add(2*time.Hour+30*time.Second), 1330, fptr(10), fptr(10))

	now := day0.Add(2*time.Hour + 45*time.Second)
	b := &Builder{Store: s, ExpectedSeconds: 30}
	rep, err := b.BuildWeekly(now, time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	text := RenderText(rep)
	if !strings.Contains(text, "suspended 1h58m") {
		t.Fatalf("weekly availability missing suspend bucket:\n%s", text)
	}
	if !strings.Contains(text, "down 0s") {
		t.Fatalf("weekly suspend segment counted as down:\n%s", text)
	}
}
