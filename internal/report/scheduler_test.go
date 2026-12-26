package report

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestScheduleDueFakeClock(t *testing.T) {
	sch := Schedule{Enabled: true, Timezone: "UTC", DailyHour: 8, WeeklyWeekday: 1, WeeklyHour: 9}
	// 2026-12-21 is a Monday.
	mon8 := time.Date(2026, 12, 21, 8, 0, 0, 0, time.UTC)
	mon9 := time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC)
	tue9 := time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC)
	if DailyDue(mon9.Add(-time.Hour-time.Minute), sch, "") {
		t.Fatal("daily due before hour")
	}
	if !DailyDue(mon9.Add(-time.Hour).Add(time.Hour), sch, "") {
		t.Fatal("daily not due at hour")
	}
	if DailyDue(mon9, sch, "2026-12-21") {
		t.Fatal("daily due despite already sent today")
	}
	if WeeklyDue(mon8, sch, "") {
		t.Fatal("weekly due before hour on Monday")
	}
	if !WeeklyDue(mon9, sch, "") {
		t.Fatal("weekly not due Monday 09:00")
	}
	if WeeklyDue(mon9, sch, WeekKey(mon9)) {
		t.Fatal("weekly due despite sent this week")
	}
	if !WeeklyDue(tue9, sch, "2026-W51") {
		t.Fatal("weekly catch-up missed on Tuesday (last week key is placeholder)")
	}
	// Catch-up: last sent key is last week's, today is Tuesday.
	lastWeek := WeekKey(mon9.Add(-7 * 24 * time.Hour))
	if !WeeklyDue(tue9, sch, lastWeek) {
		t.Fatal("weekly catch-up not due Tuesday after missed Monday")
	}
}

func TestSchedulerDailyOnceAndDeadman(t *testing.T) {
	s := openStore(t)
	now := time.Date(2026, 12, 25, 9, 0, 0, 0, time.UTC)
	dev := makeDevice(t, s, "code-sched", "srv", "")
	insertRich(t, s, dev, 1, now.Add(-time.Minute), now.Add(-time.Minute), 100, fptr(20), fptr(10))
	if err := SaveSchedule(s, Schedule{Enabled: true, Timezone: "UTC", DailyHour: 8, WeeklyWeekday: 1, WeeklyHour: 9}); err != nil {
		t.Fatal(err)
	}
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	sch := &Scheduler{Store: s, DeadmanURL: srv.URL + "/super-secret-token", DeadmanInterval: time.Hour}
	// Friday 09:00 with a fresh store: today's daily is due and the
	// weekly summary catches up its missed Monday slot.
	sent, pinged, err := sch.RunOnce(context.Background(), now)
	if err != nil || sent != 2 || !pinged || hits != 1 {
		t.Fatalf("first pass sent=%d pinged=%v err=%v hits=%d", sent, pinged, err, hits)
	}
	// Same instant again: daily already sent, dead-man not due.
	sent, pinged, err = sch.RunOnce(context.Background(), now)
	if err != nil || sent != 0 || pinged || hits != 1 {
		t.Fatalf("second pass sent=%d pinged=%v err=%v hits=%d", sent, pinged, err, hits)
	}
	pending, err := s.ListPendingNotifications(now, 10)
	if err != nil || len(pending) != 2 {
		t.Fatalf("outbox reports = %+v, %v, want daily+weekly", pending, err)
	}
	for _, n := range pending {
		if n.Kind != "report" {
			t.Fatalf("outbox kind = %+v, want report", n)
		}
	}
	// After the interval the watchdog is pinged again.
	_, pinged, _ = sch.RunOnce(context.Background(), now.Add(61*time.Minute))
	if !pinged || hits != 2 {
		t.Fatalf("dead-man reping pinged=%v hits=%d", pinged, hits)
	}
}

func TestDeadmanFailureDoesNotLeakURL(t *testing.T) {
	s := openStore(t)
	secretURL := "http://127.0.0.1:9/super-secret-token"
	sch := &Scheduler{Store: s, DeadmanURL: secretURL, DeadmanInterval: time.Hour}
	_, _, err := sch.RunOnce(context.Background(), time.Date(2026, 12, 25, 9, 0, 0, 0, time.UTC))
	if err == nil {
		t.Fatal("dead-man failure swallowed")
	}
	if strings.Contains(err.Error(), "super-secret") {
		t.Fatalf("error leaks dead-man URL: %v", err)
	}
}

func TestLoadDeadmanConfig(t *testing.T) {
	url, mins, err := LoadDeadmanConfig(envMap(map[string]string{}))
	if err != nil || url != "" || mins != 60 {
		t.Fatalf("empty config url=%q mins=%d err=%v", url, mins, err)
	}
	url, mins, err = LoadDeadmanConfig(envMap(map[string]string{
		"COREVIEW_DEADMAN_URL":              "https://hc.example/ping",
		"COREVIEW_DEADMAN_INTERVAL_MINUTES": "30",
	}))
	if err != nil || mins != 30 || url == "" {
		t.Fatalf("config url=%q mins=%d err=%v", url, mins, err)
	}
	if _, _, err := LoadDeadmanConfig(envMap(map[string]string{
		"COREVIEW_DEADMAN_INTERVAL_MINUTES": "0",
	})); err == nil {
		t.Fatal("zero interval accepted")
	}
	if _, _, err := LoadDeadmanConfig(envMap(map[string]string{
		"COREVIEW_DEADMAN_URL": "ftp://invalid.example/secret-token",
	})); err == nil {
		t.Fatal("non-http deadman URL accepted")
	}
	if err := (Schedule{Enabled: true, Timezone: "", DailyHour: 8, WeeklyWeekday: 1, WeeklyHour: 9}).Validate(); err == nil {
		t.Fatal("empty timezone accepted")
	}
	if err := (Schedule{Enabled: true, Timezone: "Local", DailyHour: 8, WeeklyWeekday: 1, WeeklyHour: 9}).Validate(); err == nil {
		t.Fatal("Local timezone accepted")
	}
	// Backwards clock date must not re-trigger when lastDate is in the future.
	sch := Schedule{Enabled: true, Timezone: "UTC", DailyHour: 8, WeeklyWeekday: 1, WeeklyHour: 9}
	mon9 := time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC)
	if DailyDue(mon9, sch, "2026-12-22") {
		t.Fatal("DailyDue triggered for earlier date than lastDate")
	}
	if WeeklyDue(mon9, sch, "2026-W53") {
		t.Fatal("WeeklyDue triggered for earlier week than lastKey")
	}
	// Closed store in deadmanDue must return error and NOT attempt ping.
	s := openStore(t)
	s.Close()
	rs := &Scheduler{Store: s, DeadmanURL: "https://hc.example/ping"}
	if due, err := rs.deadmanDue(mon9); err == nil || due {
		t.Fatalf("deadmanDue on closed store = (%v, %v), want (false, err)", due, err)
	}
}

func envMap(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}
