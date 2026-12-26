package server

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"coreview/internal/store"
)

// Rules and incidents API (#10). Channel delivery stays in #11;
// this surface only manages policy and the incident inbox.

type ruleView struct {
	ID                    string    `json:"id"`
	Name                  string    `json:"name"`
	DeviceID              string    `json:"device_id,omitempty"`
	Type                  string    `json:"type"`
	Metric                string    `json:"metric,omitempty"`
	Operator              string    `json:"operator,omitempty"`
	Threshold             float64   `json:"threshold"`
	Severity              string    `json:"severity"`
	ForSeconds            int64     `json:"for_seconds"`
	Hysteresis            float64   `json:"hysteresis"`
	KeepFiringForSeconds  int64     `json:"keep_firing_for_seconds"`
	RepeatIntervalSeconds int64     `json:"repeat_interval_seconds"`
	Enabled               bool      `json:"enabled"`
	CreatedAt             time.Time `json:"created_at"`
	UpdatedAt             time.Time `json:"updated_at"`
}

func toRuleView(r store.Rule) ruleView {
	return ruleView{
		ID: r.ID, Name: r.Name, DeviceID: r.DeviceID, Type: r.Type,
		Metric: r.Metric, Operator: r.Operator, Threshold: r.Threshold,
		Severity: r.Severity, ForSeconds: r.ForSeconds, Hysteresis: r.Hysteresis,
		KeepFiringForSeconds:  r.KeepFiringForSeconds,
		RepeatIntervalSeconds: r.RepeatIntervalSeconds, Enabled: r.Enabled,
		CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}
}

type ruleRequest struct {
	Name                  string  `json:"name"`
	DeviceID              string  `json:"device_id"`
	Type                  string  `json:"type"`
	Metric                string  `json:"metric"`
	Operator              string  `json:"operator"`
	Threshold             float64 `json:"threshold"`
	Severity              string  `json:"severity"`
	ForSeconds            int64   `json:"for_seconds"`
	Hysteresis            float64 `json:"hysteresis"`
	KeepFiringForSeconds  int64   `json:"keep_firing_for_seconds"`
	RepeatIntervalSeconds int64   `json:"repeat_interval_seconds"`
	Enabled               *bool   `json:"enabled"`
}

func (req ruleRequest) toRule(id string) store.Rule {
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	repeat := req.RepeatIntervalSeconds
	if repeat == 0 {
		repeat = store.DefaultRepeatSeconds
	}
	return store.Rule{
		ID: id, Name: req.Name, DeviceID: req.DeviceID, Type: req.Type,
		Metric: req.Metric, Operator: req.Operator, Threshold: req.Threshold,
		Severity: req.Severity, ForSeconds: req.ForSeconds, Hysteresis: req.Hysteresis,
		KeepFiringForSeconds:  req.KeepFiringForSeconds,
		RepeatIntervalSeconds: repeat, Enabled: enabled,
	}
}

func isUniqueErr(err error) bool {
	return err != nil && strings.Contains(err.Error(), "UNIQUE")
}

func (s *Server) ruleWriteError(w http.ResponseWriter, err error, id string) {
	switch {
	case errors.Is(err, store.ErrInvalidRule):
		writeError(w, http.StatusBadRequest, "invalid rule")
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "rule not found")
	case isUniqueErr(err):
		writeError(w, http.StatusConflict, "rule name exists")
	default:
		s.cfg.Logger.Error("rule write failed", "rule_id", id, "err", err)
		writeError(w, http.StatusInternalServerError, "internal error")
	}
}

func (s *Server) handleListRules(w http.ResponseWriter, r *http.Request) {
	rules, err := s.cfg.Store.ListRules()
	if err != nil {
		s.cfg.Logger.Error("list rules failed", "err", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	views := make([]ruleView, 0, len(rules))
	for _, rule := range rules {
		views = append(views, toRuleView(rule))
	}
	writeJSON(w, http.StatusOK, views)
}

func (s *Server) handleCreateRule(w http.ResponseWriter, r *http.Request) {
	var req ruleRequest
	if !decodeStrict(w, r, &req, 16*1024) {
		return
	}
	if req.DeviceID != "" {
		if _, err := s.cfg.Store.GetDevice(req.DeviceID); err != nil {
			if errors.Is(err, store.ErrNotFound) {
				writeError(w, http.StatusNotFound, "device not found")
				return
			}
			s.cfg.Logger.Error("get device failed", "err", err)
			writeError(w, http.StatusInternalServerError, "internal error")
			return
		}
	}
	created, err := s.cfg.Store.CreateRule(req.toRule(""))
	if err != nil {
		s.ruleWriteError(w, err, "")
		return
	}
	writeJSON(w, http.StatusCreated, toRuleView(created))
}

func (s *Server) handleUpdateRule(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var req ruleRequest
	if !decodeStrict(w, r, &req, 16*1024) {
		return
	}
	existing, err := s.cfg.Store.GetRule(id)
	if err != nil {
		s.ruleWriteError(w, err, id)
		return
	}
	if req.DeviceID != "" {
		if _, err := s.cfg.Store.GetDevice(req.DeviceID); err != nil {
			if errors.Is(err, store.ErrNotFound) {
				writeError(w, http.StatusNotFound, "device not found")
				return
			}
			s.cfg.Logger.Error("get device failed", "err", err)
			writeError(w, http.StatusInternalServerError, "internal error")
			return
		}
	}
	rule := req.toRule(id)
	rule.CreatedAt = existing.CreatedAt
	updated, err := s.cfg.Store.UpdateRule(rule)
	if err != nil {
		s.ruleWriteError(w, err, id)
		return
	}
	if !updated.Enabled || updated.DeviceID != existing.DeviceID || updated.Type != existing.Type ||
		(updated.Type == store.RuleTypeMetricThreshold && updated.Metric != existing.Metric) {
		if _, rerr := s.cfg.Store.ResolveActiveIncidentsForRule(updated.ID, s.cfg.Now().UTC()); rerr != nil {
			s.cfg.Logger.Error("resolve updated rule incidents failed", "rule_id", id, "err", rerr)
		}
	}
	writeJSON(w, http.StatusOK, toRuleView(updated))
}

func (s *Server) handleDeleteRule(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.cfg.Store.DeleteRule(id); err != nil {
		s.ruleWriteError(w, err, id)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type incidentView struct {
	ID             string     `json:"id"`
	Fingerprint    string     `json:"fingerprint"`
	RuleID         string     `json:"rule_id,omitempty"`
	RuleName       string     `json:"rule_name"`
	DeviceID       string     `json:"device_id"`
	Dimension      string     `json:"dimension"`
	Metric         string     `json:"metric,omitempty"`
	Severity       string     `json:"severity"`
	State          string     `json:"state"`
	FirstSeenAt    time.Time  `json:"first_seen_at"`
	PendingSince   *time.Time `json:"pending_since,omitempty"`
	FiringSince    *time.Time `json:"firing_since,omitempty"`
	ClearSince     *time.Time `json:"clear_since,omitempty"`
	ResolvedAt     *time.Time `json:"resolved_at,omitempty"`
	LastSeenAt     time.Time  `json:"last_seen_at"`
	Value          *float64   `json:"value,omitempty"`
	AckedAt        *time.Time `json:"acked_at,omitempty"`
	SnoozeUntil    *time.Time `json:"snooze_until,omitempty"`
	SnoozeReason   string     `json:"snooze_reason,omitempty"`
	SilenceUntil   *time.Time `json:"silence_until,omitempty"`
	SilenceReason  string     `json:"silence_reason,omitempty"`
	LastNotifiedAt *time.Time `json:"last_notified_at,omitempty"`
	NotifyCount    int        `json:"notify_count"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
}

func toIncidentView(inc store.Incident) incidentView {
	return incidentView{
		ID: inc.ID, Fingerprint: inc.Fingerprint, RuleID: inc.RuleID,
		RuleName: inc.RuleName, DeviceID: inc.DeviceID, Dimension: inc.Dimension,
		Metric: inc.Metric, Severity: inc.Severity, State: inc.State,
		FirstSeenAt: inc.FirstSeenAt, PendingSince: inc.PendingSince,
		FiringSince: inc.FiringSince, ClearSince: inc.ClearSince,
		ResolvedAt: inc.ResolvedAt, LastSeenAt: inc.LastSeenAt, Value: inc.Value,
		AckedAt: inc.AckedAt, SnoozeUntil: inc.SnoozeUntil, SnoozeReason: inc.SnoozeReason,
		SilenceUntil: inc.SilenceUntil, SilenceReason: inc.SilenceReason,
		LastNotifiedAt: inc.LastNotifiedAt, NotifyCount: inc.NotifyCount,
		CreatedAt: inc.CreatedAt, UpdatedAt: inc.UpdatedAt,
	}
}

func validIncidentState(v string) bool {
	switch v {
	case store.IncidentPending, store.IncidentFiring, store.IncidentResolved:
		return true
	}
	return false
}

func (s *Server) handleListIncidents(w http.ResponseWriter, r *http.Request) {
	state := r.URL.Query().Get("state")
	if state != "" && !validIncidentState(state) {
		writeError(w, http.StatusBadRequest, "invalid query")
		return
	}
	limit, offset, ok := parseLimitOffset(w, r, 500, 5000)
	if !ok {
		return
	}
	incidents, err := s.cfg.Store.ListIncidents(state, r.URL.Query().Get("device_id"), limit, offset)
	if err != nil {
		s.cfg.Logger.Error("list incidents failed", "err", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	views := make([]incidentView, 0, len(incidents))
	for _, inc := range incidents {
		views = append(views, toIncidentView(inc))
	}
	writeJSON(w, http.StatusOK, views)
}

func (s *Server) writeIncident(w http.ResponseWriter, id string) {
	inc, err := s.cfg.Store.GetIncident(id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "incident not found")
			return
		}
		s.cfg.Logger.Error("get incident failed", "incident_id", id, "err", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	writeJSON(w, http.StatusOK, toIncidentView(inc))
}

func (s *Server) handleGetIncident(w http.ResponseWriter, r *http.Request) {
	s.writeIncident(w, r.PathValue("id"))
}

func (s *Server) incidentActionError(w http.ResponseWriter, err error, id string) {
	switch {
	case errors.Is(err, store.ErrInvalidIncidentAction):
		writeError(w, http.StatusBadRequest, "invalid incident action")
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "incident not found")
	default:
		s.cfg.Logger.Error("incident action failed", "incident_id", id, "err", err)
		writeError(w, http.StatusInternalServerError, "internal error")
	}
}

func (s *Server) handleAckIncident(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.cfg.Store.AckIncident(id, s.cfg.Now().UTC()); err != nil {
		s.incidentActionError(w, err, id)
		return
	}
	s.writeIncident(w, id)
}

type incidentWindowRequest struct {
	Until  string `json:"until"`
	Reason string `json:"reason"`
}

func (s *Server) decodeIncidentWindow(w http.ResponseWriter, r *http.Request) (time.Time, string, bool) {
	var req incidentWindowRequest
	if !decodeStrict(w, r, &req, 4*1024) {
		return time.Time{}, "", false
	}
	until, err := time.Parse(time.RFC3339Nano, req.Until)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid incident action")
		return time.Time{}, "", false
	}
	return until.UTC(), req.Reason, true
}

func (s *Server) handleSnoozeIncident(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	until, reason, ok := s.decodeIncidentWindow(w, r)
	if !ok {
		return
	}
	if err := s.cfg.Store.SnoozeIncident(id, until, reason, s.cfg.Now().UTC()); err != nil {
		s.incidentActionError(w, err, id)
		return
	}
	s.writeIncident(w, id)
}

func (s *Server) handleSilenceIncident(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	until, reason, ok := s.decodeIncidentWindow(w, r)
	if !ok {
		return
	}
	if err := s.cfg.Store.SilenceIncident(id, until, reason, s.cfg.Now().UTC()); err != nil {
		s.incidentActionError(w, err, id)
		return
	}
	s.writeIncident(w, id)
}
