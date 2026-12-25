package server

import (
	"net/http"

	"coreview/internal/report"
)

// Report schedule settings (#12). The dead-man URL is env-only
// operator config (cmd wiring) and intentionally never exposed
// or stored through this API.

type reportSettingsView struct {
	Enabled       bool   `json:"enabled"`
	Timezone      string `json:"timezone"`
	DailyHour     int    `json:"daily_hour"`
	WeeklyWeekday int    `json:"weekly_weekday"`
	WeeklyHour    int    `json:"weekly_hour"`
}

func toReportSettingsView(sch report.Schedule) reportSettingsView {
	return reportSettingsView{
		Enabled: sch.Enabled, Timezone: sch.Timezone, DailyHour: sch.DailyHour,
		WeeklyWeekday: sch.WeeklyWeekday, WeeklyHour: sch.WeeklyHour,
	}
}

func (s *Server) handleGetReportSettings(w http.ResponseWriter, r *http.Request) {
	sch, err := report.LoadSchedule(s.cfg.Store)
	if err != nil {
		s.cfg.Logger.Error("load report schedule failed", "err", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	writeJSON(w, http.StatusOK, toReportSettingsView(sch))
}

func (s *Server) handlePutReportSettings(w http.ResponseWriter, r *http.Request) {
	var req reportSettingsView
	if !decodeStrict(w, r, &req, 4*1024) {
		return
	}
	sch := report.Schedule{
		Enabled: req.Enabled, Timezone: req.Timezone, DailyHour: req.DailyHour,
		WeeklyWeekday: req.WeeklyWeekday, WeeklyHour: req.WeeklyHour,
	}
	if err := sch.Validate(); err != nil {
		writeError(w, http.StatusBadRequest, "invalid report settings")
		return
	}
	if err := report.SaveSchedule(s.cfg.Store, sch); err != nil {
		s.cfg.Logger.Error("save report schedule failed", "err", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	writeJSON(w, http.StatusOK, toReportSettingsView(sch))
}
