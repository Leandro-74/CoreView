package server

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"coreview/internal/protocol"
	"coreview/internal/store"
)

// Read API (CONTRACT.md freeze, #8): derived device state, raw
// report history, and merged timelines. Shapes are additive-only
// evolution; admin bearer auth applies until #13 sessions land.

type thresholdsView struct {
	LateAfterSeconds         int64 `json:"late_after_seconds"`
	UnresponsiveAfterSeconds int64 `json:"unresponsive_after_seconds"`
	AlertAfterSeconds        int64 `json:"alert_after_seconds"`
}

type deviceStateView struct {
	ID                      string         `json:"id"`
	Name                    string         `json:"name"`
	Fingerprint             string         `json:"fingerprint"`
	DeviceClass             string         `json:"device_class"`
	CreatedAt               time.Time      `json:"created_at"`
	RevokedAt               *time.Time     `json:"revoked_at,omitempty"`
	LastSeenAt              *time.Time     `json:"last_seen_at,omitempty"`
	ContactState            string         `json:"contact_state"`
	ContactSince            time.Time      `json:"contact_since"`
	Cause                   string         `json:"cause"`
	CauseConfidence         string         `json:"cause_confidence"`
	MaintenanceActive       bool           `json:"maintenance_active"`
	Flapping                bool           `json:"flapping"`
	ExpectedIntervalSeconds int            `json:"expected_interval_seconds"`
	Thresholds              thresholdsView `json:"thresholds"`
	LatestReport            *reportView    `json:"latest_report,omitempty"`
}

type reportView struct {
	BootID            string              `json:"boot_id"`
	AgentStartID      string              `json:"agent_start_id"`
	Seq               uint64              `json:"seq"`
	CollectedAt       time.Time           `json:"collected_at"`
	IngestedAt        time.Time           `json:"ingested_at"`
	UptimeSecs        uint64              `json:"uptime_seconds"`
	CPUPercent        *float64            `json:"cpu_percent,omitempty"`
	CPUPerCorePercent []float64           `json:"cpu_per_core_percent,omitempty"`
	CPUTempC          *float64            `json:"cpu_temp_c,omitempty"`
	CPUPowerW         *float64            `json:"cpu_power_w,omitempty"`
	CPUFreqMHz        *float64            `json:"cpu_freq_mhz,omitempty"`
	MemPercent        *float64            `json:"memory_percent,omitempty"`
	DiskPercent       *float64            `json:"disk_percent,omitempty"`
	DiskTotal         *uint64             `json:"disk_total_bytes,omitempty"`
	DiskUsed          *uint64             `json:"disk_used_bytes,omitempty"`
	NetworkRx         *uint64             `json:"network_rx_bytes,omitempty"`
	NetworkTx         *uint64             `json:"network_tx_bytes,omitempty"`
	BatteryPct        *float64                            `json:"battery_percent,omitempty"`
	LoadAvg1          *float64                            `json:"load_avg_1,omitempty"`
	GPUs              []protocol.GPUStats                 `json:"gpus,omitempty"`
	Extensions        map[string]protocol.ExtensionSample `json:"extensions,omitempty"`
}

func toReportView(rr store.ReportRow) reportView {
	r := rr.Report
	return reportView{
		BootID: r.BootID, AgentStartID: r.AgentStartID, Seq: r.Seq,
		CollectedAt: r.CollectedAt, IngestedAt: rr.IngestedAt,
		UptimeSecs: r.UptimeSecs, CPUPercent: r.CPUPercent,
		CPUPerCorePercent: r.CPUPerCorePercent,
		CPUTempC: r.CPUTempC, CPUPowerW: r.CPUPowerW, CPUFreqMHz: r.CPUFreqMHz,
		MemPercent: r.MemoryPercent, DiskPercent: r.DiskPercent,
		DiskTotal: r.DiskTotalBytes, DiskUsed: r.DiskUsedBytes,
		NetworkRx: r.NetworkRxBytes, NetworkTx: r.NetworkTxBytes,
		BatteryPct: r.BatteryPercent, LoadAvg1: r.LoadAvg1,
		GPUs: r.GPUs, Extensions: r.Extensions,
	}
}

type eventView struct {
	ID         string         `json:"id"`
	DeviceID   string         `json:"device_id"`
	Type       string         `json:"type"`
	At         time.Time      `json:"at"`
	Cause      string         `json:"cause,omitempty"`
	Confidence string         `json:"confidence,omitempty"`
	Data       map[string]any `json:"data"`
}

func toStateView(st store.DerivedState) deviceStateView {
	return deviceStateView{
		ID: st.Device.ID, Name: st.Device.Name,
		Fingerprint: st.Device.Fingerprint, DeviceClass: st.Device.DeviceClass,
		CreatedAt: st.Device.CreatedAt, RevokedAt: st.Device.RevokedAt,
		LastSeenAt:   st.Device.LastSeenAt,
		ContactState: st.ContactState, ContactSince: st.ContactSince,
		Cause: st.Cause, CauseConfidence: st.CauseConfidence,
		MaintenanceActive: st.MaintenanceActive, Flapping: st.Flapping,
		ExpectedIntervalSeconds: st.ExpectedIntervalSeconds,
		Thresholds: thresholdsView{
			LateAfterSeconds:         int64(st.Thresholds.LateAfter / time.Second),
			UnresponsiveAfterSeconds: int64(st.Thresholds.UnresponsiveAfter / time.Second),
			AlertAfterSeconds:        int64(st.Thresholds.AlertAfter / time.Second),
		},
	}
}

func validContactState(v string) bool {
	switch v {
	case store.ContactUnknownNeverSeen, store.ContactOnline, store.ContactLate,
		store.ContactUnresponsive, store.ContactGracefullyOff,
		store.ContactPausedExpected, store.ContactRetired:
		return true
	}
	return false
}

func parseLimitOffset(w http.ResponseWriter, r *http.Request, defLimit, maxLimit int) (int, int, bool) {
	q := r.URL.Query()
	limit := defLimit
	if raw := q.Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 {
			writeError(w, http.StatusBadRequest, "invalid query")
			return 0, 0, false
		}
		if n > 0 {
			limit = n
		}
	}
	if limit > maxLimit {
		limit = maxLimit
	}
	offset := 0
	if raw := q.Get("offset"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 {
			writeError(w, http.StatusBadRequest, "invalid query")
			return 0, 0, false
		}
		offset = n
	}
	return limit, offset, true
}

func parseWindow(w http.ResponseWriter, r *http.Request, now time.Time) (time.Time, time.Time, bool) {
	q := r.URL.Query()
	from := time.Time{}
	// Store window predicates are second-granular; including the
	// current second keeps just-ingested reports visible at once.
	to := now.Add(time.Second)
	var err error
	if raw := q.Get("since"); raw != "" {
		from, err = time.Parse(time.RFC3339Nano, raw)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid query")
			return from, to, false
		}
	}
	if raw := q.Get("until"); raw != "" {
		to, err = time.Parse(time.RFC3339Nano, raw)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid query")
			return from, to, false
		}
	}
	if !from.IsZero() && !to.After(from) {
		writeError(w, http.StatusBadRequest, "invalid query")
		return from, to, false
	}
	return from.UTC(), to.UTC(), true
}

func (s *Server) deriveAll() ([]store.DerivedState, bool) {
	expected, err := s.cfg.Store.GetInterval()
	if err != nil {
		s.cfg.Logger.Error("get interval failed", "err", err)
		return nil, false
	}
	states, err := s.cfg.Store.DeriveAll(s.cfg.Now().UTC(), s.cfg.BootTime, expected)
	if err != nil {
		s.cfg.Logger.Error("derive device states failed", "err", err)
		return nil, false
	}
	return states, true
}

func (s *Server) handleReadDevices(w http.ResponseWriter, r *http.Request) {
	if state := r.URL.Query().Get("state"); state != "" && !validContactState(state) {
		writeError(w, http.StatusBadRequest, "invalid query")
		return
	}
	limit, offset, ok := parseLimitOffset(w, r, 1000, 1000)
	if !ok {
		return
	}
	states, ok := s.deriveAll()
	if !ok {
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	stateFilter := r.URL.Query().Get("state")
	views := make([]deviceStateView, 0, len(states))
	for _, st := range states {
		if stateFilter != "" && st.ContactState != stateFilter {
			continue
		}
		views = append(views, toStateView(st))
	}
	if offset > len(views) {
		views = views[:0]
	} else {
		views = views[offset:]
	}
	if limit < len(views) {
		views = views[:limit]
	}
	writeJSON(w, http.StatusOK, views)
}

func (s *Server) handleReadDevice(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	states, ok := s.deriveAll()
	if !ok {
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	for _, st := range states {
		if st.Device.ID != id {
			continue
		}
		view := toStateView(st)
		latest, err := s.cfg.Store.LatestReport(id)
		if err == nil {
			rv := toReportView(store.ReportRow{IngestedAt: latest.IngestedAt, Report: latest.Report})
			view.LatestReport = &rv
		} else if !errors.Is(err, store.ErrNotFound) {
			s.cfg.Logger.Error("latest report failed", "device_id", id, "err", err)
			writeError(w, http.StatusInternalServerError, "internal error")
			return
		}
		writeJSON(w, http.StatusOK, view)
		return
	}
	writeError(w, http.StatusNotFound, "device not found")
}

func (s *Server) deviceExists(w http.ResponseWriter, id string) bool {
	if _, err := s.cfg.Store.GetDevice(id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "device not found")
		} else {
			s.cfg.Logger.Error("get device failed", "device_id", id, "err", err)
			writeError(w, http.StatusInternalServerError, "internal error")
		}
		return false
	}
	return true
}

func (s *Server) handleReadReports(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !s.deviceExists(w, id) {
		return
	}
	from, to, ok := parseWindow(w, r, s.cfg.Now().UTC())
	if !ok {
		return
	}
	asc := false
	switch r.URL.Query().Get("order") {
	case "", "desc":
	case "asc":
		asc = true
	default:
		writeError(w, http.StatusBadRequest, "invalid query")
		return
	}
	limit, offset, ok := parseLimitOffset(w, r, 500, 5000)
	if !ok {
		return
	}
	rows, err := s.cfg.Store.ReportHistory(id, from, to, asc, limit, offset)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "device not found")
			return
		}
		s.cfg.Logger.Error("report history failed", "device_id", id, "err", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	views := make([]reportView, 0, len(rows))
	for _, rr := range rows {
		views = append(views, toReportView(rr))
	}
	writeJSON(w, http.StatusOK, views)
}

func (s *Server) handleReadTimeline(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !s.deviceExists(w, id) {
		return
	}
	from, to, ok := parseWindow(w, r, s.cfg.Now().UTC())
	if !ok {
		return
	}
	asc := true
	switch r.URL.Query().Get("order") {
	case "", "asc":
	case "desc":
		asc = false
	default:
		writeError(w, http.StatusBadRequest, "invalid query")
		return
	}
	limit, offset, ok := parseLimitOffset(w, r, 500, 5000)
	if !ok {
		return
	}
	expected, err := s.cfg.Store.GetInterval()
	if err != nil {
		s.cfg.Logger.Error("get interval failed", "err", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	events, err := s.cfg.Store.Timeline(id, from, to, s.cfg.BootTime, expected, asc, limit, offset)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "device not found")
			return
		}
		s.cfg.Logger.Error("timeline failed", "device_id", id, "err", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	views := make([]eventView, 0, len(events))
	for _, ev := range events {
		views = append(views, eventView{
			ID: ev.ID, DeviceID: ev.DeviceID, Type: ev.Type, At: ev.At,
			Cause: ev.Cause, Confidence: ev.Confidence, Data: ev.Data,
		})
	}
	writeJSON(w, http.StatusOK, views)
}
