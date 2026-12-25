package store

import (
	"testing"
	"time"
)

func TestChannelHealthPreservesSuccessOnError(t *testing.T) {
	s := openTemp(t)
	at := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)
	if err := s.RecordChannelSuccess("telegram", at); err != nil {
		t.Fatal(err)
	}
	if err := s.RecordChannelError("telegram", "boom", at.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	list, err := s.ListChannelHealth()
	if err != nil || len(list) != 1 {
		t.Fatalf("health = %+v, %v", list, err)
	}
	if list[0].LastSuccessAt == nil || !list[0].LastSuccessAt.Equal(at) ||
		list[0].LastError != "boom" {
		t.Fatalf("health after error = %+v", list[0])
	}
	if err := s.RecordChannelSuccess("telegram", at.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	list, _ = s.ListChannelHealth()
	if list[0].LastError != "" || list[0].LastSuccessAt == nil ||
		!list[0].LastSuccessAt.Equal(at.Add(2*time.Minute)) {
		t.Fatalf("health after recovery = %+v", list[0])
	}
}

func TestOutboxDeliveryTracking(t *testing.T) {
	s := openTemp(t)
	dev := enrollTestDevice(t, s, "code-delivery", "srv")
	at := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)
	inc, err := s.CreateIncident(Incident{
		Fingerprint: "r|" + dev.ID + "|contact", RuleName: "device-unresponsive",
		DeviceID: dev.ID, Dimension: "contact", Severity: SeverityCritical,
		State: IncidentFiring, FirstSeenAt: at})
	if err != nil {
		t.Fatal(err)
	}
	n := Notification{ID: "evt-delivery", IncidentID: inc.ID, DeviceID: dev.ID,
		Kind: NotifyFired, Fingerprint: inc.Fingerprint, Severity: SeverityCritical,
		Title: "t", Body: "b", CreatedAt: at}
	if _, err := s.EnqueueNotification(n); err != nil {
		t.Fatal(err)
	}
	if err := s.RecordDeliverySuccess("evt-delivery", "telegram", at); err != nil {
		t.Fatal(err)
	}
	if err := s.RecordDeliveryFailure("evt-delivery", "webhook", "timeout", at); err != nil {
		t.Fatal(err)
	}
	if err := s.RecordDeliveryFailure("evt-delivery", "webhook", "timeout2", at.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	list, err := s.ListDeliveries("evt-delivery")
	if err != nil || len(list) != 2 {
		t.Fatalf("deliveries = %+v, %v", list, err)
	}
	byChannel := map[string]OutboxDelivery{}
	for _, d := range list {
		byChannel[d.Channel] = d
	}
	if got := byChannel["telegram"]; got.Status != DeliverySent || got.Attempts != 1 || got.SentAt == nil {
		t.Fatalf("telegram delivery = %+v", got)
	}
	if got := byChannel["webhook"]; got.Status != DeliveryFailed || got.Attempts != 2 ||
		got.LastError != "timeout2" {
		t.Fatalf("webhook delivery = %+v", got)
	}
}

func TestOutboxHTMLRoundTrip(t *testing.T) {
	s := openTemp(t)
	if _, err := s.EnqueueNotification(Notification{
		ID: "evt-html", Kind: NotifyReport, Fingerprint: "report:daily:2026-12-25",
		Severity: SeverityInfo, Title: "digest", Body: "plain",
		HTML: "<p>html</p>"}); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetNotification("evt-html")
	if err != nil || got.HTML != "<p>html</p>" || got.Body != "plain" {
		t.Fatalf("notification = %+v, %v", got, err)
	}
}
