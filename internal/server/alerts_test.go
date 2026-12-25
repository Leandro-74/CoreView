package server

import (
	"strings"
	"testing"
	"time"

	"coreview/internal/protocol"
	"coreview/internal/store"
)

func insertCPUAt(t *testing.T, st *store.Store, deviceID string, seq uint64, at time.Time, cpu float64) {
	t.Helper()
	r := protocol.Report{BootID: "boot", AgentStartID: "start", Seq: seq,
		CollectedAt: at, UptimeSecs: uint64(at.Unix() % 100000), CPUPercent: &cpu}
	if _, err := st.InsertReport(deviceID, r, at); err != nil {
		t.Fatal(err)
	}
}

func pendingKinds(t *testing.T, st *store.Store, now time.Time) []store.Notification {
	t.Helper()
	rows, err := st.ListPendingNotifications(now.Add(24*time.Hour), 100)
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

func TestAlertSustainedHysteresisKeepFiring(t *testing.T) {
	fixed := time.Now().UTC()
	srv, ts, st := setupWithClock(t, func() time.Time { return fixed })
	deviceID, _, _ := enrollAgent(t, ts, createCode(t, ts), "srv")
	base := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	insertCPUAt(t, st, deviceID, 1, base, 95)
	if _, err := st.CreateRule(store.Rule{Name: "cpu-high", DeviceID: deviceID,
		Type: store.RuleTypeMetricThreshold, Metric: "cpu_percent", Operator: "gte",
		Threshold: 90, Severity: store.SeverityWarning, ForSeconds: 60,
		Hysteresis: 5, KeepFiringForSeconds: 30, RepeatIntervalSeconds: 3600, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	fp := ""
	rules, _ := st.ListRules()
	for _, r := range rules {
		if r.Name == "cpu-high" {
			fp = incidentFingerprint(r, deviceID, "cpu_percent")
		}
	}
	eval := func(at time.Time) {
		t.Helper()
		if err := srv.EvaluateAlerts(at); err != nil {
			t.Fatal(err)
		}
	}
	eval(base)
	inc, found, _ := st.GetActiveIncident(fp)
	if !found || inc.State != store.IncidentPending {
		t.Fatalf("at base inc = %+v found=%v, want pending", inc, found)
	}
	eval(base.Add(30 * time.Second))
	inc, _, _ = st.GetActiveIncident(fp)
	if inc.State != store.IncidentPending || len(pendingKinds(t, st, base)) != 0 {
		t.Fatalf("at +30s inc=%+v outbox=%v, want pending/no emit", inc, pendingKinds(t, st, base))
	}
	eval(base.Add(61 * time.Second))
	inc, _, _ = st.GetActiveIncident(fp)
	if inc.State != store.IncidentFiring || len(pendingKinds(t, st, base)) != 1 {
		t.Fatalf("at +61s inc=%+v outbox=%v, want firing/1 fired", inc, pendingKinds(t, st, base))
	}
	// Hysteresis band (85..90): no flap to resolved.
	insertCPUAt(t, st, deviceID, 2, base.Add(70*time.Second), 88)
	eval(base.Add(70 * time.Second))
	inc, _, _ = st.GetActiveIncident(fp)
	if inc.State != store.IncidentFiring {
		t.Fatalf("band inc = %+v, want firing", inc)
	}
	// Recovery threshold crossed: keep_firing_for 30 s must elapse.
	insertCPUAt(t, st, deviceID, 3, base.Add(80*time.Second), 80)
	eval(base.Add(80 * time.Second))
	eval(base.Add(100 * time.Second))
	inc, found, _ = st.GetActiveIncident(fp)
	if !found || inc.State != store.IncidentFiring {
		t.Fatalf("within keep_firing inc=%+v found=%v", inc, found)
	}
	eval(base.Add(111 * time.Second))
	if _, found, _ := st.GetActiveIncident(fp); found {
		t.Fatal("incident still active after keep_firing elapsed")
	}
	rows := pendingKinds(t, st, base)
	if len(rows) != 2 || rows[1].Kind != store.NotifyResolved {
		t.Fatalf("outbox = %+v, want fired+resolved", rows)
	}
}

func TestAlertDedupRepeatAndSilenceExpiry(t *testing.T) {
	fixed := time.Now().UTC()
	srv, ts, st := setupWithClock(t, func() time.Time { return fixed })
	deviceID, _, _ := enrollAgent(t, ts, createCode(t, ts), "srv")
	base := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	insertCPUAt(t, st, deviceID, 1, base, 95)
	rule, err := st.CreateRule(store.Rule{Name: "cpu-repeat", DeviceID: deviceID,
		Type: store.RuleTypeMetricThreshold, Metric: "cpu_percent", Operator: "gte",
		Threshold: 90, Severity: store.SeverityWarning, ForSeconds: 0,
		RepeatIntervalSeconds: 60, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.EvaluateAlerts(base); err != nil {
		t.Fatal(err)
	}
	fp := incidentFingerprint(rule, deviceID, "cpu_percent")
	inc, found, _ := st.GetActiveIncident(fp)
	if !found || inc.NotifyCount != 1 {
		t.Fatalf("first eval inc=%+v found=%v", inc, found)
	}
	if err := st.SilenceIncident(inc.ID, base.Add(5*time.Minute), "planned work", base); err != nil {
		t.Fatal(err)
	}
	if err := srv.EvaluateAlerts(base.Add(2 * time.Minute)); err != nil {
		t.Fatal(err)
	}
	if rows := pendingKinds(t, st, base); len(rows) != 1 {
		t.Fatalf("silenced repeat emitted: %+v", rows)
	}
	if err := srv.EvaluateAlerts(base.Add(6 * time.Minute)); err != nil {
		t.Fatal(err)
	}
	rows := pendingKinds(t, st, base)
	if len(rows) != 2 || rows[1].Kind != store.NotifyRepeat {
		t.Fatalf("after silence expiry outbox = %+v, want fired+repeat", rows)
	}
	list, err := st.ListIncidents("", deviceID, 10, 0)
	if err != nil || len(list) != 1 {
		t.Fatalf("dedup incidents = %+v, %v, want exactly 1", list, err)
	}
}

func TestAlertMaintenanceEndNoStaleDump(t *testing.T) {
	fixed := time.Now().UTC()
	srv, ts, st := setupWithClock(t, func() time.Time { return fixed })
	base := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	if _, err := st.CreateRule(store.Rule{Name: "cpu-maint", Type: store.RuleTypeMetricThreshold,
		Metric: "cpu_percent", Operator: "gte", Threshold: 90, Severity: store.SeverityWarning,
		RepeatIntervalSeconds: 3600, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	mk := func(name string) string {
		t.Helper()
		deviceID, _, _ := enrollAgent(t, ts, createCode(t, ts), name)
		if _, err := st.CreateMaintenanceWindow(store.MaintenanceWindow{
			DeviceID: deviceID, StartsAt: base, EndsAt: base.Add(10 * time.Minute),
			Timezone: "UTC", Reason: "upgrade",
		}); err != nil {
			t.Fatal(err)
		}
		insertCPUAt(t, st, deviceID, 1, base, 95)
		return deviceID
	}
	// Device A clears during the window: no fired, no resolved dump.
	devA := mk("a")
	insertCPUAt(t, st, devA, 2, base.Add(5*time.Minute), 10)
	if err := srv.EvaluateAlerts(base.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := srv.EvaluateAlerts(base.Add(5 * time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := srv.EvaluateAlerts(base.Add(5*time.Minute + time.Second)); err != nil {
		t.Fatal(err)
	}
	if err := srv.EvaluateAlerts(base.Add(11 * time.Minute)); err != nil {
		t.Fatal(err)
	}
	for _, n := range pendingKinds(t, st, base) {
		if n.DeviceID == devA {
			t.Fatalf("maintenance device emitted stale notifications: %+v", n)
		}
	}
	// Device B still breaches at window end: fires on re-evaluation.
	devB := mk("b")
	insertCPUAt(t, st, devB, 2, base.Add(10*time.Minute+30*time.Second), 95)
	if err := srv.EvaluateAlerts(base.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := srv.EvaluateAlerts(base.Add(11 * time.Minute)); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, n := range pendingKinds(t, st, base) {
		if n.DeviceID == devB && n.Kind == store.NotifyFired {
			found = true
		}
	}
	if !found {
		t.Fatal("device still breaching at maintenance end did not emit on re-evaluation")
	}
}

func TestAlertHeartbeatInhibitsMetricsAndFleetSuppresses(t *testing.T) {
	fixed := time.Now().UTC()
	srv, ts, st := setupWithClock(t, func() time.Time { return fixed })
	base := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	if _, err := st.CreateRule(store.Rule{Name: "cpu-inhibit", Type: store.RuleTypeMetricThreshold,
		Metric: "cpu_percent", Operator: "gte", Threshold: 90, Severity: store.SeverityWarning,
		RepeatIntervalSeconds: 3600, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	// Single server-class device silent past its 5 min alert gate.
	dev, _, _ := enrollAgent(t, ts, createCode(t, ts), "srv")
	if err := st.SetDeviceClass(dev, store.DeviceClassServer); err != nil {
		t.Fatal(err)
	}
	insertCPUAt(t, st, dev, 1, base, 95)
	if err := srv.EvaluateAlerts(base.Add(6 * time.Minute)); err != nil {
		t.Fatal(err)
	}
	rows := pendingKinds(t, st, base)
	fired := map[string]bool{}
	for _, n := range rows {
		fired[n.Title] = true
	}
	heartbeatFired := false
	for title := range fired {
		if strings.Contains(title, "device-unresponsive") {
			heartbeatFired = true
		}
		if strings.Contains(title, "cpu-inhibit") {
			t.Fatalf("metric alert not inhibited by host-down: %v", fired)
		}
	}
	if !heartbeatFired {
		t.Fatalf("heartbeat fired missing, outbox titles = %v", fired)
	}

	// Fleet: three silent servers correlate; per-device emissions
	// are suppressed (one fleet marker lives in timelines, #8).
	srv2, ts2, st2 := setupWithClock(t, func() time.Time { return fixed })
	_ = srv2
	var ids []string
	for _, name := range []string{"f1", "f2", "f3"} {
		id, _, _ := enrollAgent(t, ts2, createCode(t, ts2), name)
		if err := st2.SetDeviceClass(id, store.DeviceClassServer); err != nil {
			t.Fatal(err)
		}
		insertCPUAt(t, st2, id, 1, base, 10)
		ids = append(ids, id)
	}
	if err := srv2.EvaluateAlerts(base.Add(6 * time.Minute)); err != nil {
		t.Fatal(err)
	}
	for _, n := range pendingKinds(t, st2, base) {
		if strings.Contains(n.Title, "device-unresponsive") {
			t.Fatalf("fleet-correlated device emitted per-device alert: %+v", n)
		}
	}
}
