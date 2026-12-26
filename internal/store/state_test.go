package store

import (
	"errors"
	"path/filepath"
	"testing"
	"time"

	"coreview/internal/protocol"
)

func TestDeviceClassDefaultAndSet(t *testing.T) {
	s := openTemp(t)
	dev := enrollTestDevice(t, s, "code-class", "srv")
	got, err := s.GetDevice(dev.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.DeviceClass != DefaultDeviceClass {
		t.Fatalf("default class = %q, want %q", got.DeviceClass, DefaultDeviceClass)
	}
	if err := s.SetDeviceClass(dev.ID, DeviceClassServer); err != nil {
		t.Fatal(err)
	}
	got, _ = s.GetDevice(dev.ID)
	if got.DeviceClass != DeviceClassServer {
		t.Fatalf("class after set = %q", got.DeviceClass)
	}
	if err := s.SetDeviceClass(dev.ID, "router"); err != ErrInvalidDeviceClass {
		t.Fatalf("bogus class err = %v, want ErrInvalidDeviceClass", err)
	}
	if err := s.SetDeviceClass("missing", DeviceClassServer); err != ErrNotFound {
		t.Fatalf("missing device err = %v, want ErrNotFound", err)
	}
}

func TestRedeemEnrollmentWithClass(t *testing.T) {
	s := openTemp(t)
	if _, _, err := s.CreateEnrollment(protocol.HashSecret("code-bad"), time.Hour); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RedeemEnrollmentWithClass(protocol.HashSecret("code-bad"), "dev", "pk-1", "fp-1", "router"); err != ErrInvalidDeviceClass {
		t.Fatalf("invalid class err = %v, want ErrInvalidDeviceClass", err)
	}
	// Pairing code must remain unconsumed after ErrInvalidDeviceClass.
	devFGS, err := s.RedeemEnrollmentWithClass(protocol.HashSecret("code-bad"), "phone-fgs", "pk-1", "fp-1", DeviceClassAndroidFGS)
	if err != nil {
		t.Fatalf("retry valid class failed: %v", err)
	}
	if devFGS.DeviceClass != DeviceClassAndroidFGS {
		t.Fatalf("devFGS.DeviceClass = %q, want %q", devFGS.DeviceClass, DeviceClassAndroidFGS)
	}
	gotFGS, err := s.GetDevice(devFGS.ID)
	if err != nil || gotFGS.DeviceClass != DeviceClassAndroidFGS {
		t.Fatalf("stored device_class = %q, err=%v", gotFGS.DeviceClass, err)
	}

	if _, _, err := s.CreateEnrollment(protocol.HashSecret("code-eco"), time.Hour); err != nil {
		t.Fatal(err)
	}
	devEco, err := s.RedeemEnrollmentWithClass(protocol.HashSecret("code-eco"), "phone-eco", "pk-2", "fp-2", DeviceClassAndroidEconomical)
	if err != nil || devEco.DeviceClass != DeviceClassAndroidEconomical {
		t.Fatalf("devEco = %+v, err=%v", devEco, err)
	}

	if _, _, err := s.CreateEnrollment(protocol.HashSecret("code-def"), time.Hour); err != nil {
		t.Fatal(err)
	}
	devDef, err := s.RedeemEnrollmentWithClass(protocol.HashSecret("code-def"), "laptop", "pk-3", "fp-3", "")
	if err != nil || devDef.DeviceClass != DefaultDeviceClass {
		t.Fatalf("devDef = %+v, err=%v", devDef, err)
	}
}

func TestStoredEventsRoundTripIdempotent(t *testing.T) {
	s := openTemp(t)
	dev := enrollTestDevice(t, s, "code-events", "srv")
	at := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	ev := Event{ID: "ev-1", DeviceID: dev.ID, Type: "report_duplicate", At: at,
		Data: map[string]any{"seq": float64(3), "reason": "duplicate"}}
	created, err := s.RecordEvent(ev)
	if err != nil || !created {
		t.Fatalf("first record created=%v err=%v", created, err)
	}
	created, err = s.RecordEvent(ev)
	if err != nil || created {
		t.Fatalf("second record created=%v err=%v, want idempotent no-op", created, err)
	}
	list, err := s.ListStoredEvents(dev.ID, at.Add(-time.Hour), at.Add(time.Hour))
	if err != nil || len(list) != 1 {
		t.Fatalf("list = %+v, %v", list, err)
	}
	if list[0].Data["reason"] != "duplicate" {
		t.Fatalf("data = %+v", list[0].Data)
	}
}

func TestMaintenanceWindowCRUD(t *testing.T) {
	s := openTemp(t)
	dev := enrollTestDevice(t, s, "code-maint", "srv")
	start := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	w := MaintenanceWindow{DeviceID: dev.ID, StartsAt: start,
		EndsAt: start.Add(2 * time.Hour), Timezone: "America/Sao_Paulo",
		Reason: "kernel upgrade"}
	id, err := s.CreateMaintenanceWindow(w)
	if err != nil {
		t.Fatal(err)
	}
	list, err := s.ListMaintenanceWindows(dev.ID)
	if err != nil || len(list) != 1 || list[0].ID != id || list[0].Reason != "kernel upgrade" {
		t.Fatalf("list = %+v, %v", list, err)
	}
	bad := w
	bad.EndsAt = bad.StartsAt
	if _, err := s.CreateMaintenanceWindow(bad); err != ErrInvalidMaintenanceWindow {
		t.Fatalf("zero-length window err = %v", err)
	}
	bad = w
	bad.Timezone = "Mars/Olympus"
	if _, err := s.CreateMaintenanceWindow(bad); !errors.Is(err, ErrInvalidMaintenanceWindow) {
		t.Fatalf("bad timezone err = %v", err)
	}
	if err := s.DeleteMaintenanceWindow(id); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteMaintenanceWindow(id); err != ErrNotFound {
		t.Fatalf("second delete err = %v, want ErrNotFound", err)
	}
}

func TestStateSchemaReopenAddsColumns(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db")
	s := openPath(t, path)
	dev := enrollTestDevice(t, s, "code-reopen", "srv")
	if err := s.SetDeviceClass(dev.ID, DeviceClassAndroidEconomical); err != nil {
		t.Fatal(err)
	}
	// Simulate a pre-#8 database for the new artifacts.
	for _, q := range []string{
		`ALTER TABLE devices DROP COLUMN device_class`,
		`DROP TABLE device_events`,
		`DROP TABLE maintenance_windows`,
	} {
		if _, err := s.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s2 := openPath(t, path)
	got, err := s2.GetDevice(dev.ID)
	if err != nil {
		t.Fatal(err)
	}
	// Re-added with the migration default; the #8 assignment is gone
	// with the dropped column, which reopen proves idempotent DDL.
	if got.DeviceClass != DefaultDeviceClass {
		t.Fatalf("class after reopen = %q", got.DeviceClass)
	}
	if _, err := s2.ListStoredEvents(dev.ID, time.Now().Add(-time.Hour), time.Now().Add(time.Hour)); err != nil {
		t.Fatalf("device_events missing after reopen: %v", err)
	}
}

func TestDeriveCurrentStatesAndTiers(t *testing.T) {
	s := openTemp(t)
	base := time.Now().UTC().Truncate(time.Second)

	// Unknown: enrolled, never reported.
	unknown := enrollTestDevice(t, s, "code-d-unknown", "unknown")
	st, err := s.DeriveCurrent(unknown.ID, base, time.Time{}, 30)
	if err != nil || st.ContactState != ContactUnknownNeverSeen {
		t.Fatalf("unknown = %+v, %v", st, err)
	}

	// Server profile at 30 s expected: late 60 s, unresponsive 150 s.
	srv := enrollTestDevice(t, s, "code-d-server", "srv")
	if err := s.SetDeviceClass(srv.ID, DeviceClassServer); err != nil {
		t.Fatal(err)
	}
	insertCPUReport(t, s, srv.ID, 1, base, 10)
	st, _ = s.DeriveCurrent(srv.ID, base.Add(10*time.Second), time.Time{}, 30)
	if st.ContactState != ContactOnline {
		t.Fatalf("fresh = %+v, want online", st)
	}
	st, _ = s.DeriveCurrent(srv.ID, base.Add(61*time.Second), time.Time{}, 30)
	if st.ContactState != ContactLate || !st.ContactSince.Equal(base.Add(60*time.Second)) {
		t.Fatalf("late = %+v", st)
	}
	st, _ = s.DeriveCurrent(srv.ID, base.Add(3*time.Minute), time.Time{}, 30)
	if st.ContactState != ContactUnresponsive || !st.ContactSince.Equal(base.Add(150*time.Second)) {
		t.Fatalf("unresponsive = %+v", st)
	}

	// Notebook floors at 1 s expected: late 60 s, unresponsive 3 min.
	nb := enrollTestDevice(t, s, "code-d-nb", "nb")
	insertCPUReport(t, s, nb.ID, 1, base, 10)
	st, _ = s.DeriveCurrent(nb.ID, base.Add(61*time.Second), time.Time{}, 1)
	if st.ContactState != ContactLate {
		t.Fatalf("notebook late = %+v", st)
	}
	st, _ = s.DeriveCurrent(nb.ID, base.Add(181*time.Second), time.Time{}, 1)
	if st.ContactState != ContactUnresponsive {
		t.Fatalf("notebook unresponsive = %+v", st)
	}

	// Anti-flap: after an unresponsive-class gap, one beat is still
	// late (recovering); the second consecutive beat restores online.
	rec := enrollTestDevice(t, s, "code-d-rec", "rec")
	if err := s.SetDeviceClass(rec.ID, DeviceClassServer); err != nil {
		t.Fatal(err)
	}
	insertCPUReport(t, s, rec.ID, 1, base, 10)
	insertCPUReport(t, s, rec.ID, 2, base.Add(10*time.Minute), 10)
	st, _ = s.DeriveCurrent(rec.ID, base.Add(10*time.Minute+10*time.Second), time.Time{}, 30)
	if st.ContactState != ContactLate {
		t.Fatalf("recovering = %+v, want late", st)
	}
	insertCPUReport(t, s, rec.ID, 3, base.Add(10*time.Minute+30*time.Second), 10)
	st, _ = s.DeriveCurrent(rec.ID, base.Add(10*time.Minute+40*time.Second), time.Time{}, 30)
	if st.ContactState != ContactOnline {
		t.Fatalf("recovered = %+v, want online", st)
	}

	// Retired: revocation is terminal.
	if err := s.RevokeDevice(rec.ID); err != nil {
		t.Fatal(err)
	}
	st, _ = s.DeriveCurrent(rec.ID, base.Add(11*time.Minute), time.Time{}, 30)
	if st.ContactState != ContactRetired {
		t.Fatalf("retired = %+v", st)
	}

	// Paused: silence covered by a maintenance window.
	paused := enrollTestDevice(t, s, "code-d-paused", "paused")
	if err := s.SetDeviceClass(paused.ID, DeviceClassServer); err != nil {
		t.Fatal(err)
	}
	insertCPUReport(t, s, paused.ID, 1, base, 10)
	if _, err := s.CreateMaintenanceWindow(MaintenanceWindow{
		DeviceID: paused.ID, StartsAt: base.Add(time.Minute),
		EndsAt: base.Add(time.Hour), Timezone: "UTC", Reason: "upgrade",
	}); err != nil {
		t.Fatal(err)
	}
	st, _ = s.DeriveCurrent(paused.ID, base.Add(30*time.Minute), time.Time{}, 30)
	if st.ContactState != ContactPausedExpected || st.Cause != CausePlannedOff {
		t.Fatalf("paused = %+v", st)
	}
	insertCPUReport(t, s, paused.ID, 2, base.Add(20*time.Minute), 10)
	insertCPUReport(t, s, paused.ID, 3, base.Add(20*time.Minute+30*time.Second), 10)
	st, _ = s.DeriveCurrent(paused.ID, base.Add(21*time.Minute), time.Time{}, 30)
	if st.ContactState != ContactOnline || !st.MaintenanceActive {
		t.Fatalf("online during window = %+v", st)
	}

	// Server boot grace: silence before boot + 2*late_after does not count.
	booted := enrollTestDevice(t, s, "code-d-boot", "booted")
	if err := s.SetDeviceClass(booted.ID, DeviceClassServer); err != nil {
		t.Fatal(err)
	}
	insertCPUReport(t, s, booted.ID, 1, base, 10)
	boot := base.Add(time.Hour)
	st, _ = s.DeriveCurrent(booted.ID, boot.Add(115*time.Second), boot, 30)
	if st.ContactState != ContactOnline || !st.ContactSince.Equal(boot) {
		t.Fatalf("boot grace = %+v, want online since boot", st)
	}
	st, _ = s.DeriveCurrent(booted.ID, boot.Add(125*time.Second), boot, 30)
	if st.ContactState != ContactLate || !st.ContactSince.Equal(boot.Add(120*time.Second)) {
		t.Fatalf("post-boot-grace late = %+v", st)
	}

	// Expired maintenance window must re-evaluate current evidence rather
	// than keeping the device paused_expected permanently.
	st, _ = s.DeriveCurrent(paused.ID, base.Add(2*time.Hour), time.Time{}, 30)
	if st.ContactState != ContactUnresponsive {
		t.Fatalf("expired maintenance state = %+v, want unresponsive", st)
	}
}

func insertFullReport(t *testing.T, s *Store, deviceID, boot, start string, seq uint64, collected time.Time, uptime uint64, ingested time.Time) {
	t.Helper()
	r := protocol.Report{BootID: boot, AgentStartID: start, Seq: seq,
		CollectedAt: collected, UptimeSecs: uptime}
	if _, err := s.InsertReport(deviceID, r, ingested); err != nil {
		t.Fatal(err)
	}
}

func eventTypes(events []Event) []string {
	out := make([]string, len(events))
	for i, e := range events {
		out[i] = e.Type
	}
	return out
}

func findEvent(t *testing.T, events []Event, typ string) Event {
	t.Helper()
	for _, e := range events {
		if e.Type == typ {
			return e
		}
	}
	t.Fatalf("event %s not found in %v", typ, eventTypes(events))
	return Event{}
}

func hasEvent(events []Event, typ string) bool {
	for _, e := range events {
		if e.Type == typ {
			return true
		}
	}
	return false
}

func TestTimelineDescReturnsNewestPage(t *testing.T) {
	base := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	from, to := base.Add(-time.Hour), base.Add(45*time.Second)
	s := openTemp(t)
	dev := enrollTestDevice(t, s, "code-t-tldesc", "srv")
	insertFullReport(t, s, dev.ID, "boot-a", "start-1", 1, base, 100, base)
	insertFullReport(t, s, dev.ID, "boot-b", "start-2", 1, base.Add(30*time.Second), 5, base.Add(30*time.Second))

	ascPage, err := s.Timeline(dev.ID, from, to, time.Time{}, 30, true, 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(ascPage) != 1 || ascPage[0].Type != "device_seen" {
		t.Fatalf("asc limit=1 = %v, want [device_seen]", eventTypes(ascPage))
	}

	descPage, err := s.Timeline(dev.ID, from, to, time.Time{}, 30, false, 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(descPage) != 1 || descPage[0].Type != "reboot_detected" {
		t.Fatalf("desc limit=1 = %v, want [reboot_detected]", eventTypes(descPage))
	}

	descAll, err := s.Timeline(dev.ID, from, to, time.Time{}, 30, false, 500, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(descAll) != 2 || descAll[0].Type != "reboot_detected" || descAll[1].Type != "device_seen" {
		t.Fatalf("desc all = %v, want [reboot_detected device_seen]", eventTypes(descAll))
	}

	descOff, err := s.Timeline(dev.ID, from, to, time.Time{}, 30, false, 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(descOff) != 1 || descOff[0].Type != "device_seen" {
		t.Fatalf("desc limit=1 offset=1 = %v, want [device_seen]", eventTypes(descOff))
	}
}

func TestTimelineRebootAgentRestartSuspendBackfill(t *testing.T) {
	base := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	from, to := base.Add(-time.Hour), base.Add(3*time.Hour)

	t.Run("reboot", func(t *testing.T) {
		s := openTemp(t)
		dev := enrollTestDevice(t, s, "code-t-reboot", "srv")
		insertFullReport(t, s, dev.ID, "boot-a", "start-1", 1, base, 100, base)
		insertFullReport(t, s, dev.ID, "boot-b", "start-2", 1, base.Add(30*time.Second), 5, base.Add(30*time.Second))
		events, err := s.Timeline(dev.ID, from, to, time.Time{}, 30, true, 500, 0)
		if err != nil {
			t.Fatal(err)
		}
		findEvent(t, events, "device_seen")
		findEvent(t, events, "reboot_detected")
		if hasEvent(events, "agent_restarted") {
			t.Fatalf("reboot also emitted agent_restarted: %v", eventTypes(events))
		}
	})

	t.Run("agent restart same boot", func(t *testing.T) {
		s := openTemp(t)
		dev := enrollTestDevice(t, s, "code-t-restart", "srv")
		insertFullReport(t, s, dev.ID, "boot-a", "start-1", 9, base, 900, base)
		insertFullReport(t, s, dev.ID, "boot-a", "start-2", 1, base.Add(30*time.Second), 930, base.Add(30*time.Second))
		events, err := s.Timeline(dev.ID, from, to, time.Time{}, 30, true, 500, 0)
		if err != nil {
			t.Fatal(err)
		}
		findEvent(t, events, "agent_restarted")
		if hasEvent(events, "reboot_detected") {
			t.Fatalf("same-boot restart emitted reboot: %v", eventTypes(events))
		}
	})

	t.Run("suspend", func(t *testing.T) {
		s := openTemp(t)
		dev := enrollTestDevice(t, s, "code-t-suspend", "srv")
		insertFullReport(t, s, dev.ID, "boot-a", "start-1", 1, base, 1000, base)
		insertFullReport(t, s, dev.ID, "boot-a", "start-1", 2, base.Add(2*time.Hour), 1300, base.Add(2*time.Hour))
		insertFullReport(t, s, dev.ID, "boot-a", "start-1", 3, base.Add(2*time.Hour+30*time.Second), 1330, base.Add(2*time.Hour+30*time.Second))
		events, err := s.Timeline(dev.ID, from, to, time.Time{}, 30, true, 500, 0)
		if err != nil {
			t.Fatal(err)
		}
		findEvent(t, events, "contact_unresponsive")
		sus := findEvent(t, events, "suspend_resumed")
		if sus.Cause != CauseSuspend || sus.Confidence != ConfidenceProbable {
			t.Fatalf("suspend event = %+v", sus)
		}
		rec := findEvent(t, events, "contact_recovered")
		if rec.Data["segment_cause"] != CauseSuspend {
			t.Fatalf("recovered segment = %+v", rec.Data)
		}
	})

	t.Run("network backfill", func(t *testing.T) {
		s := openTemp(t)
		dev := enrollTestDevice(t, s, "code-t-backfill", "srv")
		insertFullReport(t, s, dev.ID, "boot-a", "start-1", 1, base, 1000, base)
		// Spooled during a 1 h network loss, delivered at base+1h.
		insertFullReport(t, s, dev.ID, "boot-a", "start-1", 2, base.Add(30*time.Minute), 2800, base.Add(time.Hour))
		insertFullReport(t, s, dev.ID, "boot-a", "start-1", 3, base.Add(31*time.Minute), 2860, base.Add(time.Hour+time.Minute))
		events, err := s.Timeline(dev.ID, from, to, time.Time{}, 30, true, 500, 0)
		if err != nil {
			t.Fatal(err)
		}
		findEvent(t, events, "contact_unresponsive")
		rec := findEvent(t, events, "contact_recovered")
		if rec.Data["segment_cause"] != CauseNetworkUnreachable {
			t.Fatalf("recovered segment = %+v, want network backfill", rec.Data)
		}
		for _, banned := range []string{"suspend_resumed", "reboot_detected", "agent_restarted"} {
			if hasEvent(events, banned) {
				t.Fatalf("backfill emitted %s: %v", banned, eventTypes(events))
			}
		}
	})
}

func TestFleetOutageDetectionAndIdempotence(t *testing.T) {
	s := openTemp(t)
	base := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	var firstID string
	for i, code := range []string{"code-f-1", "code-f-2", "code-f-3", "code-f-4"} {
		dev := enrollTestDevice(t, s, code, "fleet")
		if i == 0 {
			firstID = dev.ID
		}
		if err := s.SetDeviceClass(dev.ID, DeviceClassServer); err != nil {
			t.Fatal(err)
		}
		insertCPUReport(t, s, dev.ID, 1, base, 10)
	}
	now := base.Add(3 * time.Minute)
	created, start, err := s.DetectFleetOutage(now, time.Time{}, 30)
	if err != nil {
		t.Fatal(err)
	}
	if created != 4 || !start.Equal(base.Add(150*time.Second)) {
		t.Fatalf("detect created=%d start=%v", created, start)
	}
	states, err := s.DeriveAll(now, time.Time{}, 30)
	if err != nil {
		t.Fatal(err)
	}
	for _, st := range states {
		if st.ContactState != ContactUnresponsive ||
			st.Cause != CauseServerCorrelated || st.CauseConfidence != ConfidenceProbable {
			t.Fatalf("fleet state = %+v", st)
		}
	}
	created, _, err = s.DetectFleetOutage(now, time.Time{}, 30)
	if err != nil || created != 0 {
		t.Fatalf("redetect created=%d err=%v, want idempotent 0", created, err)
	}
	events, err := s.Timeline(firstID, base.Add(-time.Hour), base.Add(time.Hour), time.Time{}, 30, true, 500, 0)
	if err != nil {
		t.Fatal(err)
	}
	findEvent(t, events, "server_correlated_outage")
}

func TestFleetOutageMinorityNoDetection(t *testing.T) {
	s := openTemp(t)
	base := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	for i, code := range []string{"code-m-1", "code-m-2", "code-m-3", "code-m-4"} {
		dev := enrollTestDevice(t, s, code, "fleet")
		if err := s.SetDeviceClass(dev.ID, DeviceClassServer); err != nil {
			t.Fatal(err)
		}
		at := base
		if i > 0 {
			at = base.Add(170 * time.Second) // fresh at detection time
		}
		insertCPUReport(t, s, dev.ID, 1, at, 10)
	}
	created, _, err := s.DetectFleetOutage(base.Add(3*time.Minute), time.Time{}, 30)
	if err != nil || created != 0 {
		t.Fatalf("minority created=%d err=%v, want 0", created, err)
	}
}

func TestTimelineOpenGapAndRebootSegmentCause(t *testing.T) {
	s := openTemp(t)
	base := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	dev := enrollTestDevice(t, s, "code-t-opengap", "srv")
	if err := s.SetDeviceClass(dev.ID, DeviceClassServer); err != nil {
		t.Fatal(err)
	}
	insertFullReport(t, s, dev.ID, "boot-a", "start-1", 1, base, 100, base)
	// Query open outage without a recovery report yet.
	openEvents, err := s.Timeline(dev.ID, base.Add(-time.Minute), base.Add(5*time.Minute), time.Time{}, 30, true, 500, 0)
	if err != nil {
		t.Fatal(err)
	}
	findEvent(t, openEvents, "contact_late")
	findEvent(t, openEvents, "contact_unresponsive")

	// Reboot closes the gap and contact_recovered must carry CauseReboot.
	insertFullReport(t, s, dev.ID, "boot-b", "start-2", 1, base.Add(6*time.Minute), 5, base.Add(6*time.Minute))
	insertFullReport(t, s, dev.ID, "boot-b", "start-2", 2, base.Add(6*time.Minute+30*time.Second), 35, base.Add(6*time.Minute+30*time.Second))
	closedEvents, err := s.Timeline(dev.ID, base.Add(-time.Minute), base.Add(7*time.Minute), time.Time{}, 30, true, 500, 0)
	if err != nil {
		t.Fatal(err)
	}
	rec := findEvent(t, closedEvents, "contact_recovered")
	if rec.Data["segment_cause"] != CauseReboot || rec.Data["segment_confidence"] != ConfidenceProbable {
		t.Fatalf("reboot recovery segment = %+v", rec.Data)
	}
}

func TestCurrentRunStartFirstPostGapReport(t *testing.T) {
	s := openTemp(t)
	base := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	dev := enrollTestDevice(t, s, "code-t-runstart", "srv")
	if err := s.SetDeviceClass(dev.ID, DeviceClassServer); err != nil {
		t.Fatal(err)
	}
	insertCPUReport(t, s, dev.ID, 1, base, 10)
	postGap := base.Add(5 * time.Minute)
	insertCPUReport(t, s, dev.ID, 2, postGap, 10)
	insertCPUReport(t, s, dev.ID, 3, postGap.Add(10*time.Second), 10)
	st, err := s.DeriveCurrent(dev.ID, postGap.Add(15*time.Second), time.Time{}, 30)
	if err != nil {
		t.Fatal(err)
	}
	if st.ContactState != ContactOnline || !st.ContactSince.Equal(postGap) {
		t.Fatalf("ContactSince = %v, want first post-gap %v (state=%s)", st.ContactSince, postGap, st.ContactState)
	}
}
