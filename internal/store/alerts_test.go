package store

import (
	"errors"
	"testing"
	"time"
)

func TestSeededHeartbeatRuleAndRuleValidation(t *testing.T) {
	s := openTemp(t)
	rules, err := s.ListRules()
	if err != nil || len(rules) != 1 || rules[0].Type != RuleTypeHeartbeatLoss ||
		rules[0].Severity != SeverityCritical || !rules[0].Enabled {
		t.Fatalf("seeded rules = %+v, %v", rules, err)
	}
	dev := enrollTestDevice(t, s, "code-rule", "srv")
	bad := Rule{Name: "x", Type: RuleTypeMetricThreshold, Metric: "nope",
		Operator: "gte", Severity: SeverityWarning, RepeatIntervalSeconds: 60}
	if _, err := s.CreateRule(bad); err != ErrInvalidRule {
		t.Fatalf("bogus metric err = %v, want ErrInvalidRule", err)
	}
	good, err := s.CreateRule(Rule{Name: "disk-high", DeviceID: dev.ID,
		Type: RuleTypeMetricThreshold, Metric: "disk_percent", Operator: "gte",
		Threshold: 90, Severity: SeverityWarning, ForSeconds: 60,
		Hysteresis: 5, RepeatIntervalSeconds: 3600, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	good.Threshold = 95
	if _, err := s.UpdateRule(good); err != nil {
		t.Fatal(err)
	}
	got, _ := s.GetRule(good.ID)
	if got.Threshold != 95 {
		t.Fatalf("updated threshold = %v", got.Threshold)
	}
	if err := s.DeleteRule(good.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteRule(good.ID); err != ErrNotFound {
		t.Fatalf("second delete err = %v", err)
	}
}

func TestIncidentDedupLifecycleAndActions(t *testing.T) {
	s := openTemp(t)
	dev := enrollTestDevice(t, s, "code-inc", "srv")
	at := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	val := 99.0
	inc, err := s.CreateIncident(Incident{
		Fingerprint: "rule1|" + dev.ID + "|disk_percent", RuleName: "disk-high",
		DeviceID: dev.ID, Dimension: "disk_percent", Metric: "disk_percent",
		Severity: SeverityWarning, State: IncidentPending,
		FirstSeenAt: at, PendingSince: &at, Value: &val})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateIncident(Incident{
		Fingerprint: inc.Fingerprint, RuleName: "disk-high", DeviceID: dev.ID,
		Dimension: "disk_percent", Severity: SeverityWarning, FirstSeenAt: at}); err == nil {
		t.Fatal("second active incident with same fingerprint accepted")
	}
	again, found, err := s.GetActiveIncident(inc.Fingerprint)
	if err != nil || !found || again.ID != inc.ID {
		t.Fatalf("active = %+v found=%v err=%v", again, found, err)
	}
	if err := s.MarkIncidentFiring(inc.ID, at.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := s.AckIncident(inc.ID, at.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	past := at
	if err := s.SilenceIncident(inc.ID, at.Add(time.Hour), "  ", at); err != ErrInvalidIncidentAction {
		t.Fatalf("blank silence reason err = %v", err)
	}
	if err := s.SilenceIncident(inc.ID, past, "maintenance", at); err != ErrInvalidIncidentAction {
		t.Fatalf("past silence err = %v", err)
	}
	if err := s.SilenceIncident(inc.ID, at.Add(time.Hour), "maintenance", at); err != nil {
		t.Fatal(err)
	}
	if err := s.ResolveIncident(inc.ID, at.Add(2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, found, _ := s.GetActiveIncident(inc.Fingerprint); found {
		t.Fatal("resolved incident still active")
	}
	// A later firing gets a fresh incident row under the same fingerprint.
	if _, err := s.CreateIncident(Incident{
		Fingerprint: inc.Fingerprint, RuleName: "disk-high", DeviceID: dev.ID,
		Dimension: "disk_percent", Severity: SeverityWarning, FirstSeenAt: at.Add(3 * time.Hour)}); err != nil {
		t.Fatalf("create after resolve: %v", err)
	}
}

func TestOutboxEnqueueListMark(t *testing.T) {
	s := openTemp(t)
	dev := enrollTestDevice(t, s, "code-outbox", "srv")
	at := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	inc, err := s.CreateIncident(Incident{
		Fingerprint: "r|" + dev.ID + "|contact", RuleName: "device-unresponsive",
		DeviceID: dev.ID, Dimension: "contact", Severity: SeverityCritical,
		State: IncidentFiring, FirstSeenAt: at})
	if err != nil {
		t.Fatal(err)
	}
	created, err := s.EnqueueNotification(Notification{
		ID: "evt-1", IncidentID: inc.ID, DeviceID: dev.ID, Kind: NotifyFired,
		Fingerprint: inc.Fingerprint, Severity: SeverityCritical,
		Title: "[CRITICAL] firing", Body: "silent", CreatedAt: at})
	if err != nil || !created {
		t.Fatalf("enqueue created=%v err=%v", created, err)
	}
	created, _ = s.EnqueueNotification(Notification{ID: "evt-1", Title: "dup"})
	if created {
		t.Fatal("duplicate outbox id created a second row")
	}
	pending, err := s.ListPendingNotifications(at, 10)
	if err != nil || len(pending) != 1 || pending[0].ID != "evt-1" {
		t.Fatalf("pending = %+v, %v", pending, err)
	}
	if err := s.MarkNotificationFailed("evt-1", "boom", at.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	pending, _ = s.ListPendingNotifications(at, 10)
	if len(pending) != 0 {
		t.Fatalf("future retry listed as due: %+v", pending)
	}
	if err := s.MarkNotificationSent("evt-1", at.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetNotification("evt-1")
	if err != nil || got.Status != OutboxSent || got.Attempts != 1 || got.SentAt == nil {
		t.Fatalf("notification = %+v, %v", got, err)
	}
	if !errors.Is(err, nil) {
		t.Fatal(err)
	}
}

func TestSettingsAndIncidentsBetween(t *testing.T) {
	s := openTemp(t)
	if _, ok, err := s.GetSetting("reports_enabled"); err != nil || ok {
		t.Fatalf("unset setting ok=%v err=%v", ok, err)
	}
	if err := s.SetSetting("reports_enabled", "1"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetSetting("reports_enabled", "0"); err != nil {
		t.Fatal(err)
	}
	v, ok, _ := s.GetSetting("reports_enabled")
	if !ok || v != "0" {
		t.Fatalf("setting = %q ok=%v, want upserted 0", v, ok)
	}
	dev := enrollTestDevice(t, s, "code-between", "srv")
	base := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)
	for i, at := range []time.Time{base.Add(-time.Hour), base, base.Add(time.Hour)} {
		if _, err := s.CreateIncident(Incident{
			Fingerprint: string(rune('a'+i)) + "|" + dev.ID,
			RuleName:    "r", DeviceID: dev.ID, Dimension: "contact",
			Severity: SeverityWarning, State: IncidentFiring, FirstSeenAt: at}); err != nil {
			t.Fatal(err)
		}
	}
	list, err := s.IncidentsBetween(base, base.Add(2*time.Hour))
	if err != nil || len(list) != 2 {
		t.Fatalf("between = %+v, %v, want 2 in [from,to)", list, err)
	}
}

func TestDeleteRuleResolvesActiveAndGuardsResolved(t *testing.T) {
	s := openTemp(t)
	dev := enrollTestDevice(t, s, "code-delrule", "srv")
	r, err := s.CreateRule(Rule{
		Name: "cpu-hi", DeviceID: dev.ID, Type: RuleTypeMetricThreshold,
		Metric: "cpu_percent", Operator: "gt", Threshold: 80,
		Severity: SeverityWarning, RepeatIntervalSeconds: 60, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateRule(Rule{
		Name: "bad\r\nheader", Type: RuleTypeHeartbeatLoss,
		Severity: SeverityWarning, RepeatIntervalSeconds: 60, Enabled: true,
	}); err != ErrInvalidRule {
		t.Fatalf("control-char rule name err = %v, want ErrInvalidRule", err)
	}
	at := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)
	inc, err := s.CreateIncident(Incident{
		Fingerprint: r.ID + "|" + dev.ID + "|cpu_percent", RuleID: r.ID, RuleName: r.Name,
		DeviceID: dev.ID, Dimension: "metric", Metric: "cpu_percent",
		Severity: SeverityWarning, State: IncidentFiring, FirstSeenAt: at,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteRule(r.ID); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetIncident(inc.ID)
	if err != nil || got.State != IncidentResolved || got.ResolvedAt == nil {
		t.Fatalf("incident after rule delete = %+v, %v, want resolved", got, err)
	}
	if err := s.AckIncident(inc.ID, at.Add(time.Minute)); err != ErrInvalidIncidentAction {
		t.Fatalf("ack on resolved = %v, want ErrInvalidIncidentAction", err)
	}
	if err := s.MarkIncidentFiring(inc.ID, at.Add(time.Minute)); err != ErrInvalidIncidentAction {
		t.Fatalf("mark firing on resolved = %v, want ErrInvalidIncidentAction", err)
	}
	if _, err := s.EnqueueNotification(Notification{
		ID: "perm-fail-1", DeviceID: dev.ID, Kind: NotifyFired,
		Fingerprint: "fp", Severity: SeverityWarning, Title: "t", Body: "b", CreatedAt: at,
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.MarkNotificationPermanentFailure("perm-fail-1", "dead", at.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	pending, err := s.ListPendingNotifications(at.Add(time.Hour), 10)
	if err != nil || len(pending) != 0 {
		t.Fatalf("permanently failed notification still pending: %+v, %v", pending, err)
	}
}
