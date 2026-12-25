package server

import (
	"net/http"
	"testing"
	"time"

	"coreview/internal/report"
)

func TestReportSettingsAPI(t *testing.T) {
	fixed := time.Now().UTC()
	_, ts, st := setupWithClock(t, func() time.Time { return fixed })

	var view reportSettingsView
	if status := getJSON(t, ts, "/api/v1/admin/report-settings", &view); status != http.StatusOK {
		t.Fatalf("get settings status = %d", status)
	}
	if view.Enabled || view.Timezone != "UTC" || view.DailyHour != 8 || view.WeeklyWeekday != 1 {
		t.Fatalf("defaults = %+v", view)
	}
	body := []byte(`{"enabled":true,"timezone":"America/Sao_Paulo","daily_hour":7,"weekly_weekday":5,"weekly_hour":10}`)
	resp := adminDo(t, ts, http.MethodPut, "/api/v1/admin/report-settings", body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("put settings status = %d", resp.StatusCode)
	}
	resp.Body.Close()
	sch, err := report.LoadSchedule(st)
	if err != nil || !sch.Enabled || sch.Timezone != "America/Sao_Paulo" ||
		sch.DailyHour != 7 || sch.WeeklyWeekday != 5 || sch.WeeklyHour != 10 {
		t.Fatalf("saved schedule = %+v, %v", sch, err)
	}
	resp = adminDo(t, ts, http.MethodPut, "/api/v1/admin/report-settings",
		[]byte(`{"timezone":"Mars/Olympus","daily_hour":8,"weekly_weekday":1,"weekly_hour":9}`))
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("bad timezone status = %d, want 400", resp.StatusCode)
	}
	resp.Body.Close()
	resp = adminDo(t, ts, http.MethodPut, "/api/v1/admin/report-settings",
		[]byte(`{"timezone":"UTC","daily_hour":24,"weekly_weekday":1,"weekly_hour":9}`))
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("bad hour status = %d, want 400", resp.StatusCode)
	}
	resp.Body.Close()
}
