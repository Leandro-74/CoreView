package store

import (
	"database/sql"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"coreview/internal/protocol"
)

// Alert rule types, severities, operators, incident states, and
// outbox kinds (CONTRACT.md + RESEARCH.md alert synthesis).
const (
	RuleTypeMetricThreshold = "metric_threshold"
	RuleTypeHeartbeatLoss   = "heartbeat_loss"

	SeverityInfo     = "info"
	SeverityWarning  = "warning"
	SeverityCritical = "critical"

	IncidentPending  = "pending"
	IncidentFiring   = "firing"
	IncidentResolved = "resolved"

	NotifyFired          = "fired"
	NotifyRepeat         = "repeat"
	NotifyResolved       = "resolved"
	NotifyReport         = "report"
	OutboxPending        = "pending"
	OutboxSent           = "sent"
	OutboxFailed         = "failed"
	DefaultRepeatSeconds = 14400
)

var (
	ErrInvalidRule           = errors.New("invalid alert rule")
	ErrInvalidIncidentAction = errors.New("invalid incident action")
)

// AlertMetricNames are the fixed scalar gauge metrics a threshold rule may use.
var AlertMetricNames = map[string]bool{
	"cpu_percent": true, "cpu_temp_c": true, "cpu_power_w": true, "cpu_freq_mhz": true,
	"memory_percent": true, "disk_percent": true,
	"disk_used_bytes": true, "battery_percent": true, "load_avg_1": true,
}

// ValidAlertMetric reports whether metric is a supported threshold metric
// (fixed CPU/host scalar or gpu.<0..15>.<field>).
func ValidAlertMetric(metric string) bool {
	if AlertMetricNames[metric] {
		return true
	}
	if strings.HasPrefix(metric, "gpu.") {
		parts := strings.Split(metric, ".")
		if len(parts) != 3 {
			return false
		}
		idx, err := strconv.Atoi(parts[1])
		if err != nil || idx < 0 || idx >= 16 {
			return false
		}
		switch parts[2] {
		case "util_percent", "power_w", "freq_mhz", "vram_percent", "temp_c":
			return true
		}
	}
	if strings.HasPrefix(metric, "ext.") {
		parts := strings.Split(metric, ".")
		return len(parts) == 3 &&
			protocol.ValidExtensionID(parts[1]) &&
			protocol.ValidExtensionID(parts[2])
	}
	return false
}

func ValidSeverity(v string) bool {
	switch v {
	case SeverityInfo, SeverityWarning, SeverityCritical:
		return true
	}
	return false
}

func validOperator(v string) bool {
	switch v {
	case "gt", "gte", "lt", "lte":
		return true
	}
	return false
}

// Rule is one server-side alert rule. DeviceID empty means all
// devices. For heartbeat_loss rules Metric/Operator/Threshold are
// unused and the per-profile alert_after gate applies.
type Rule struct {
	ID                    string
	Name                  string
	DeviceID              string
	Type                  string
	Metric                string
	Operator              string
	Threshold             float64
	Severity              string
	ForSeconds            int64
	Hysteresis            float64
	KeepFiringForSeconds  int64
	RepeatIntervalSeconds int64
	Enabled               bool
	CreatedAt             time.Time
	UpdatedAt             time.Time
}

func validateRule(r Rule) error {
	if strings.TrimSpace(r.Name) == "" || !ValidSeverity(r.Severity) ||
		r.ForSeconds < 0 || r.KeepFiringForSeconds < 0 ||
		r.RepeatIntervalSeconds <= 0 || r.Hysteresis < 0 {
		return ErrInvalidRule
	}
	for _, ch := range r.Name {
		if ch < 0x20 || ch == 0x7f {
			return ErrInvalidRule
		}
	}
	switch r.Type {
	case RuleTypeHeartbeatLoss:
		return nil
	case RuleTypeMetricThreshold:
		if !ValidAlertMetric(r.Metric) || !validOperator(r.Operator) {
			return ErrInvalidRule
		}
		return nil
	}
	return ErrInvalidRule
}

const ruleColumns = `id, name, COALESCE(device_id, ''), type, metric, operator,
	threshold, severity, for_seconds, hysteresis, keep_firing_for_seconds,
	repeat_interval_seconds, enabled, created_at, updated_at`

func scanRule(row interface{ Scan(...any) error }) (Rule, error) {
	var r Rule
	var created, updated string
	var enabled int
	err := row.Scan(&r.ID, &r.Name, &r.DeviceID, &r.Type, &r.Metric, &r.Operator,
		&r.Threshold, &r.Severity, &r.ForSeconds, &r.Hysteresis,
		&r.KeepFiringForSeconds, &r.RepeatIntervalSeconds, &enabled, &created, &updated)
	if err != nil {
		return Rule{}, err
	}
	r.Enabled = enabled != 0
	r.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
	r.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updated)
	return r, nil
}

func (s *Store) CreateRule(r Rule) (Rule, error) {
	if err := validateRule(r); err != nil {
		return Rule{}, err
	}
	if r.DeviceID != "" {
		if _, err := s.GetDevice(r.DeviceID); err != nil {
			return Rule{}, err
		}
	}
	if r.ID == "" {
		r.ID = uuid.NewString()
	}
	now := time.Now().UTC()
	if r.CreatedAt.IsZero() {
		r.CreatedAt = now
	}
	r.UpdatedAt = now
	var deviceAny any
	if r.DeviceID != "" {
		deviceAny = r.DeviceID
	}
	_, err := s.db.Exec(`
		INSERT INTO alert_rules(
			id, name, device_id, type, metric, operator, threshold, severity,
			for_seconds, hysteresis, keep_firing_for_seconds,
			repeat_interval_seconds, enabled, created_at, updated_at)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		r.ID, r.Name, deviceAny, r.Type, r.Metric, r.Operator, r.Threshold,
		r.Severity, r.ForSeconds, r.Hysteresis, r.KeepFiringForSeconds,
		r.RepeatIntervalSeconds, boolInt(r.Enabled),
		fmtTime(r.CreatedAt), fmtTime(r.UpdatedAt))
	if err != nil {
		return Rule{}, err
	}
	return r, nil
}

func (s *Store) GetRule(id string) (Rule, error) {
	r, err := scanRule(s.db.QueryRow(`SELECT `+ruleColumns+` FROM alert_rules WHERE id = ?`, id))
	if err == sql.ErrNoRows {
		return Rule{}, ErrNotFound
	}
	return r, err
}

func (s *Store) ListRules() ([]Rule, error) {
	rows, err := s.db.Query(`SELECT ` + ruleColumns + ` FROM alert_rules ORDER BY created_at, name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Rule
	for rows.Next() {
		r, err := scanRule(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) UpdateRule(r Rule) (Rule, error) {
	if err := validateRule(r); err != nil {
		return Rule{}, err
	}
	if r.DeviceID != "" {
		if _, err := s.GetDevice(r.DeviceID); err != nil {
			return Rule{}, err
		}
	}
	r.UpdatedAt = time.Now().UTC()
	var deviceAny any
	if r.DeviceID != "" {
		deviceAny = r.DeviceID
	}
	res, err := s.db.Exec(`
		UPDATE alert_rules SET name = ?, device_id = ?, type = ?, metric = ?,
			operator = ?, threshold = ?, severity = ?, for_seconds = ?,
			hysteresis = ?, keep_firing_for_seconds = ?,
			repeat_interval_seconds = ?, enabled = ?, updated_at = ?
		WHERE id = ?`,
		r.Name, deviceAny, r.Type, r.Metric, r.Operator, r.Threshold, r.Severity,
		r.ForSeconds, r.Hysteresis, r.KeepFiringForSeconds,
		r.RepeatIntervalSeconds, boolInt(r.Enabled),
		fmtTime(r.UpdatedAt), r.ID)
	if err != nil {
		return Rule{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return Rule{}, ErrNotFound
	}
	return r, nil
}

func (s *Store) DeleteRule(id string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	now := fmtTime(time.Now())
	if _, err := tx.Exec(`
		UPDATE incidents
		SET state = 'resolved', resolved_at = COALESCE(resolved_at, ?),
		    clear_since = NULL, active_fingerprint = NULL, updated_at = ?
		WHERE rule_id = ? AND state != 'resolved'`, now, now, id); err != nil {
		return err
	}
	res, err := tx.Exec(`DELETE FROM alert_rules WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return tx.Commit()
}

// ListActiveIncidents returns all non-resolved incidents oldest first.
func (s *Store) ListActiveIncidents() ([]Incident, error) {
	rows, err := s.db.Query(`
		SELECT `+incidentColumns+` FROM incidents
		WHERE state != 'resolved'
		ORDER BY first_seen_at, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Incident
	for rows.Next() {
		inc, err := scanIncident(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, inc)
	}
	return out, rows.Err()
}

// ResolveActiveIncidentsForRule resolves active incidents belonging
// to ruleID and returns the transitioned incidents (before state
// changed to resolved, with ResolvedAt populated to at).
func (s *Store) ResolveActiveIncidentsForRule(ruleID string, at time.Time) ([]Incident, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	rows, err := tx.Query(`
		SELECT `+incidentColumns+` FROM incidents
		WHERE rule_id = ? AND state != 'resolved'
		ORDER BY first_seen_at, id`, ruleID)
	if err != nil {
		return nil, err
	}
	var resolved []Incident
	for rows.Next() {
		inc, err := scanIncident(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		resolved = append(resolved, inc)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	if len(resolved) == 0 {
		return nil, nil
	}
	atStr := fmtTime(at)
	if _, err := tx.Exec(`
		UPDATE incidents
		SET state = 'resolved', resolved_at = COALESCE(resolved_at, ?),
		    clear_since = NULL, active_fingerprint = NULL, updated_at = ?
		WHERE rule_id = ? AND state != 'resolved'`, atStr, atStr, ruleID); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return resolved, nil
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// Incident is one deduped alert occurrence. Active incidents hold
// a unique active_fingerprint; resolving clears it.
type Incident struct {
	ID             string
	Fingerprint    string
	RuleID         string
	RuleName       string
	DeviceID       string
	Dimension      string
	Metric         string
	Severity       string
	State          string
	FirstSeenAt    time.Time
	PendingSince   *time.Time
	FiringSince    *time.Time
	ClearSince     *time.Time
	ResolvedAt     *time.Time
	LastSeenAt     time.Time
	Value          *float64
	AckedAt        *time.Time
	SnoozeUntil    *time.Time
	SnoozeReason   string
	SilenceUntil   *time.Time
	SilenceReason  string
	LastNotifiedAt *time.Time
	NotifyCount    int
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

const incidentColumns = `id, fingerprint, COALESCE(rule_id, ''), rule_name, device_id,
	dimension, metric, severity, state, first_seen_at, pending_since, firing_since,
	clear_since, resolved_at, last_seen_at, value, acked_at, snooze_until,
	snooze_reason, silence_until, silence_reason, last_notified_at, notify_count,
	created_at, updated_at`

func scanIncident(row interface{ Scan(...any) error }) (Incident, error) {
	var inc Incident
	var firstSeen, lastSeen, created, updated string
	var pending, firing, cleared, resolved, acked, snooze, silence, notified sql.NullString
	var value sql.NullFloat64
	err := row.Scan(&inc.ID, &inc.Fingerprint, &inc.RuleID, &inc.RuleName,
		&inc.DeviceID, &inc.Dimension, &inc.Metric, &inc.Severity, &inc.State,
		&firstSeen, &pending, &firing, &cleared, &resolved, &lastSeen, &value,
		&acked, &snooze, &inc.SnoozeReason, &silence, &inc.SilenceReason,
		&notified, &inc.NotifyCount, &created, &updated)
	if err != nil {
		return Incident{}, err
	}
	inc.FirstSeenAt, _ = time.Parse(time.RFC3339Nano, firstSeen)
	inc.PendingSince = nullTimePtr(pending)
	inc.FiringSince = nullTimePtr(firing)
	inc.ClearSince = nullTimePtr(cleared)
	inc.ResolvedAt = nullTimePtr(resolved)
	inc.LastSeenAt, _ = time.Parse(time.RFC3339Nano, lastSeen)
	if value.Valid {
		v := value.Float64
		inc.Value = &v
	}
	inc.AckedAt = nullTimePtr(acked)
	inc.SnoozeUntil = nullTimePtr(snooze)
	inc.SilenceUntil = nullTimePtr(silence)
	inc.LastNotifiedAt = nullTimePtr(notified)
	inc.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
	inc.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updated)
	return inc, nil
}

func nullTimePtr(v sql.NullString) *time.Time {
	if !v.Valid {
		return nil
	}
	t, err := time.Parse(time.RFC3339Nano, v.String)
	if err != nil {
		return nil
	}
	return &t
}

func fmtTimePtr(t *time.Time) any {
	if t == nil {
		return nil
	}
	return fmtTime(*t)
}

// CreateIncident inserts a new active incident. The partial unique
// index on active_fingerprint enforces one active row per
// fingerprint; callers check GetActiveIncident first.
func (s *Store) CreateIncident(inc Incident) (Incident, error) {
	if inc.Fingerprint == "" || inc.DeviceID == "" || !ValidSeverity(inc.Severity) {
		return Incident{}, ErrInvalidIncidentAction
	}
	if inc.ID == "" {
		inc.ID = uuid.NewString()
	}
	if inc.State == "" {
		inc.State = IncidentPending
	}
	if inc.FirstSeenAt.IsZero() {
		inc.FirstSeenAt = time.Now().UTC()
	}
	if inc.LastSeenAt.IsZero() {
		inc.LastSeenAt = inc.FirstSeenAt
	}
	if inc.CreatedAt.IsZero() {
		inc.CreatedAt = inc.FirstSeenAt
	}
	inc.UpdatedAt = inc.CreatedAt
	var ruleAny, valueAny any
	if inc.RuleID != "" {
		ruleAny = inc.RuleID
	}
	if inc.Value != nil {
		valueAny = *inc.Value
	}
	_, err := s.db.Exec(`
		INSERT INTO incidents(
			id, fingerprint, active_fingerprint, rule_id, rule_name, device_id,
			dimension, metric, severity, state, first_seen_at, pending_since,
			firing_since, clear_since, resolved_at, last_seen_at, value, acked_at,
			snooze_until, snooze_reason, silence_until, silence_reason,
			last_notified_at, notify_count, created_at, updated_at)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		inc.ID, inc.Fingerprint, inc.Fingerprint, ruleAny, inc.RuleName, inc.DeviceID,
		inc.Dimension, inc.Metric, inc.Severity, inc.State, fmtTime(inc.FirstSeenAt),
		fmtTimePtr(inc.PendingSince), fmtTimePtr(inc.FiringSince), fmtTimePtr(inc.ClearSince),
		fmtTimePtr(inc.ResolvedAt), fmtTime(inc.LastSeenAt), valueAny, fmtTimePtr(inc.AckedAt),
		fmtTimePtr(inc.SnoozeUntil), inc.SnoozeReason, fmtTimePtr(inc.SilenceUntil),
		inc.SilenceReason, fmtTimePtr(inc.LastNotifiedAt), inc.NotifyCount,
		fmtTime(inc.CreatedAt), fmtTime(inc.UpdatedAt))
	if err != nil {
		return Incident{}, err
	}
	return inc, nil
}

func (s *Store) GetIncident(id string) (Incident, error) {
	inc, err := scanIncident(s.db.QueryRow(`SELECT `+incidentColumns+` FROM incidents WHERE id = ?`, id))
	if err == sql.ErrNoRows {
		return Incident{}, ErrNotFound
	}
	return inc, err
}

func (s *Store) GetActiveIncident(fingerprint string) (Incident, bool, error) {
	inc, err := scanIncident(s.db.QueryRow(
		`SELECT `+incidentColumns+` FROM incidents WHERE active_fingerprint = ?`, fingerprint))
	if err == sql.ErrNoRows {
		return Incident{}, false, nil
	}
	if err != nil {
		return Incident{}, false, err
	}
	return inc, true, nil
}

// ListIncidents orders the inbox as RESEARCH.md prescribes:
// unacknowledged firings first, then severity, then recency.
func (s *Store) ListIncidents(state, deviceID string, limit, offset int) ([]Incident, error) {
	limit, offset = clampPaging(limit, offset)
	q := `SELECT ` + incidentColumns + ` FROM incidents WHERE 1=1`
	args := []any{}
	if state != "" {
		q += ` AND state = ?`
		args = append(args, state)
	}
	if deviceID != "" {
		q += ` AND device_id = ?`
		args = append(args, deviceID)
	}
	q += ` ORDER BY (state = 'firing' AND acked_at IS NULL) DESC,
		CASE severity WHEN 'critical' THEN 0 WHEN 'warning' THEN 1 ELSE 2 END,
		last_seen_at DESC, id LIMIT ? OFFSET ?`
	args = append(args, limit, offset)
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Incident
	for rows.Next() {
		inc, err := scanIncident(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, inc)
	}
	return out, rows.Err()
}

func (s *Store) incidentExec(id string, query string, args ...any) error {
	full := append([]any{}, args...)
	full = append(full, id)
	res, err := s.db.Exec(query, full...)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) incidentExecActive(id string, query string, args ...any) error {
	full := append([]any{}, args...)
	full = append(full, id)
	res, err := s.db.Exec(query, full...)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		if _, gerr := s.GetIncident(id); gerr != nil {
			return gerr
		}
		return ErrInvalidIncidentAction
	}
	return nil
}

// TouchIncident records the latest evaluation sighting.
func (s *Store) TouchIncident(id string, at time.Time, value *float64) error {
	var valueAny any
	if value != nil {
		valueAny = *value
	}
	return s.incidentExecActive(id,
		`UPDATE incidents SET last_seen_at = ?, value = ?, updated_at = ? WHERE id = ? AND state != 'resolved'`,
		fmtTime(at), valueAny, fmtTime(at))
}

func (s *Store) MarkIncidentFiring(id string, at time.Time) error {
	return s.incidentExecActive(id,
		`UPDATE incidents SET state = 'firing', firing_since = ?, clear_since = NULL, updated_at = ? WHERE id = ? AND state != 'resolved'`,
		fmtTime(at), fmtTime(at))
}

func (s *Store) MarkIncidentClearSince(id string, at time.Time) error {
	return s.incidentExecActive(id,
		`UPDATE incidents SET clear_since = COALESCE(clear_since, ?), updated_at = ? WHERE id = ? AND state != 'resolved'`,
		fmtTime(at), fmtTime(at))
}

func (s *Store) ClearIncidentClearSince(id string, at time.Time) error {
	return s.incidentExecActive(id,
		`UPDATE incidents SET clear_since = NULL, updated_at = ? WHERE id = ? AND state != 'resolved'`, fmtTime(at))
}

func (s *Store) ResolveIncident(id string, at time.Time) error {
	return s.incidentExecActive(id,
		`UPDATE incidents SET state = 'resolved', resolved_at = ?, clear_since = NULL,
			active_fingerprint = NULL, updated_at = ? WHERE id = ? AND state != 'resolved'`,
		fmtTime(at), fmtTime(at))
}

func (s *Store) RecordIncidentNotification(id string, at time.Time) error {
	return s.incidentExec(id,
		`UPDATE incidents SET last_notified_at = ?, notify_count = notify_count + 1, updated_at = ? WHERE id = ?`,
		fmtTime(at), fmtTime(at))
}

// AckIncident marks a human as having seen the incident. Ack alone
// never resolves it and suppresses further repeat notifications.
func (s *Store) AckIncident(id string, at time.Time) error {
	return s.incidentExecActive(id,
		`UPDATE incidents SET acked_at = COALESCE(acked_at, ?), updated_at = ? WHERE id = ? AND state != 'resolved'`,
		fmtTime(at), fmtTime(at))
}

// SnoozeIncident suppresses notifications until a bounded instant.
func (s *Store) SnoozeIncident(id string, until time.Time, reason string, now time.Time) error {
	if !until.After(now) {
		return ErrInvalidIncidentAction
	}
	return s.incidentExecActive(id,
		`UPDATE incidents SET snooze_until = ?, snooze_reason = ?, updated_at = ? WHERE id = ? AND state != 'resolved'`,
		fmtTime(until), strings.TrimSpace(reason), fmtTime(now))
}

// SilenceIncident suppresses notifications until a bounded instant
// and requires a reason. Evaluation continues regardless; only
// emission pauses, and it resumes by itself at expiry.
func (s *Store) SilenceIncident(id string, until time.Time, reason string, now time.Time) error {
	if strings.TrimSpace(reason) == "" || !until.After(now) {
		return ErrInvalidIncidentAction
	}
	return s.incidentExecActive(id,
		`UPDATE incidents SET silence_until = ?, silence_reason = ?, updated_at = ? WHERE id = ? AND state != 'resolved'`,
		fmtTime(until), strings.TrimSpace(reason), fmtTime(now))
}

// Notification is one persisted outbox row: the stable,
// idempotent unit #11 channel workers deliver.
type Notification struct {
	ID            string
	IncidentID    string
	DeviceID      string
	Kind          string
	Fingerprint   string
	Severity      string
	Title         string
	Body          string
	HTML          string
	Status        string
	Attempts      int
	NextAttemptAt *time.Time
	LastError     string
	CreatedAt     time.Time
	SentAt        *time.Time
}

const outboxColumns = `id, COALESCE(incident_id, ''), COALESCE(device_id, ''), kind,
	fingerprint, severity, title, body, html, status, attempts, next_attempt_at,
	last_error, created_at, sent_at`

func scanNotification(row interface{ Scan(...any) error }) (Notification, error) {
	var n Notification
	var next, created, sent sql.NullString
	var createdStr string
	err := row.Scan(&n.ID, &n.IncidentID, &n.DeviceID, &n.Kind, &n.Fingerprint,
		&n.Severity, &n.Title, &n.Body, &n.HTML, &n.Status, &n.Attempts, &next,
		&n.LastError, &createdStr, &sent)
	if err != nil {
		return Notification{}, err
	}
	n.NextAttemptAt = nullTimePtr(next)
	n.SentAt = nullTimePtr(sent)
	n.CreatedAt, _ = time.Parse(time.RFC3339Nano, createdStr)
	_ = created
	return n, nil
}

// EnqueueNotification persists n write-before-send. Provided IDs
// make enqueue idempotent (INSERT OR IGNORE).
func (s *Store) EnqueueNotification(n Notification) (bool, error) {
	if n.ID == "" {
		n.ID = uuid.NewString()
	}
	if n.Status == "" {
		n.Status = OutboxPending
	}
	if n.CreatedAt.IsZero() {
		n.CreatedAt = time.Now().UTC()
	}
	var incidentAny, deviceAny any
	if n.IncidentID != "" {
		incidentAny = n.IncidentID
	}
	if n.DeviceID != "" {
		deviceAny = n.DeviceID
	}
	res, err := s.db.Exec(`
		INSERT OR IGNORE INTO notification_outbox(
			id, incident_id, device_id, kind, fingerprint, severity, title, body, html,
			status, attempts, next_attempt_at, last_error, created_at, sent_at)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		n.ID, incidentAny, deviceAny, n.Kind, n.Fingerprint, n.Severity,
		n.Title, n.Body, n.HTML, n.Status, n.Attempts, fmtTimePtr(n.NextAttemptAt),
		n.LastError, fmtTime(n.CreatedAt), fmtTimePtr(n.SentAt))
	if err != nil {
		return false, err
	}
	count, _ := res.RowsAffected()
	return count > 0, nil
}

func (s *Store) GetNotification(id string) (Notification, error) {
	n, err := scanNotification(s.db.QueryRow(
		`SELECT `+outboxColumns+` FROM notification_outbox WHERE id = ?`, id))
	if err == sql.ErrNoRows {
		return Notification{}, ErrNotFound
	}
	return n, err
}

// ListPendingNotifications returns due pending rows for the #11
// delivery worker, oldest first.
func (s *Store) ListPendingNotifications(now time.Time, limit int) ([]Notification, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := s.db.Query(`
		SELECT `+outboxColumns+` FROM notification_outbox
		WHERE status = 'pending'
		  AND (next_attempt_at IS NULL OR next_attempt_at <= ?)
		ORDER BY created_at, id LIMIT ?`, fmtTime(now), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Notification
	for rows.Next() {
		n, err := scanNotification(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

func (s *Store) MarkNotificationSent(id string, at time.Time) error {
	res, err := s.db.Exec(`
		UPDATE notification_outbox
		SET status = 'sent', sent_at = ?, last_error = '' WHERE id = ?`,
		fmtTime(at), id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// IncidentsBetween returns incidents first seen in [from, to),
// ordered by first_seen_at. Used by report builders (#12).
func (s *Store) IncidentsBetween(from, to time.Time) ([]Incident, error) {
	rows, err := s.db.Query(`
		SELECT `+incidentColumns+` FROM incidents
		WHERE first_seen_at >= ? AND first_seen_at < ?
		ORDER BY first_seen_at, id`, fmtTime(from), fmtTime(to))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Incident
	for rows.Next() {
		inc, err := scanIncident(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, inc)
	}
	return out, rows.Err()
}

// IncidentsOverlappingWindow returns incidents active during any
// portion of [from, to) (first_seen_at < to and unresolved or
// resolved_at >= from), ordered by first_seen_at. Used by report
// builders (#12).
func (s *Store) IncidentsOverlappingWindow(from, to time.Time) ([]Incident, error) {
	rows, err := s.db.Query(`
		SELECT `+incidentColumns+` FROM incidents
		WHERE first_seen_at < ?
		  AND (resolved_at IS NULL OR resolved_at >= ?)
		ORDER BY first_seen_at, id`, fmtTime(to), fmtTime(from))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Incident
	for rows.Next() {
		inc, err := scanIncident(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, inc)
	}
	return out, rows.Err()
}

// MarkNotificationFailed records an attempt and schedules the next
// one; the row stays pending for the worker's retry policy.
func (s *Store) MarkNotificationFailed(id, message string, nextAttempt time.Time) error {
	res, err := s.db.Exec(`
		UPDATE notification_outbox
		SET attempts = attempts + 1, next_attempt_at = ?, last_error = ?
		WHERE id = ?`, fmtTime(nextAttempt), message, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// MarkNotificationPermanentFailure moves a permanently failing outbox
// row out of pending so retries stop starving healthy deliveries.
func (s *Store) MarkNotificationPermanentFailure(id, message string, _ time.Time) error {
	res, err := s.db.Exec(`
		UPDATE notification_outbox
		SET status = ?, attempts = attempts + 1, next_attempt_at = NULL, last_error = ?
		WHERE id = ?`, OutboxFailed, message, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}
