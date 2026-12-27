package server

import (
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"coreview/internal/protocol"
	"coreview/internal/store"
)

// Alert evaluation (#10). Rules run server-side on every tick;
// incidents transition pending -> firing -> resolved with
// sustained `for`, hysteresis, and keep_firing_for semantics.
// Notifications are emitted only as persisted outbox rows
// (NotificationEvent) for the #11 channel workers; this engine
// decides policy, transports decide delivery.

func (s *Server) EvaluateAlerts(now time.Time) error {
	now = now.UTC()
	expected, err := s.cfg.Store.GetInterval()
	if err != nil {
		return err
	}
	rules, err := s.cfg.Store.ListRules()
	if err != nil {
		return err
	}
	states, err := s.cfg.Store.DeriveAll(now, s.cfg.BootTime, expected)
	if err != nil {
		return err
	}
	byDevice := make(map[string]store.DerivedState, len(states))
	latest := make(map[string]*protocol.Report, len(states))
	for _, st := range states {
		byDevice[st.Device.ID] = st
		if lr, err := s.cfg.Store.LatestReport(st.Device.ID); err == nil {
			r := lr.Report
			latest[st.Device.ID] = &r
		} else if !errors.Is(err, store.ErrNotFound) {
			return err
		}
	}
	ruleByID := make(map[string]store.Rule, len(rules))
	for _, rule := range rules {
		ruleByID[rule.ID] = rule
	}
	active, err := s.cfg.Store.ListActiveIncidents()
	if err != nil {
		return err
	}
	for _, inc := range active {
		r, ok := ruleByID[inc.RuleID]
		stale := !ok || !r.Enabled ||
			(r.DeviceID != "" && r.DeviceID != inc.DeviceID) ||
			(r.Type == store.RuleTypeMetricThreshold && (inc.Dimension != r.Metric || r.Metric != inc.Metric)) ||
			(r.Type == store.RuleTypeHeartbeatLoss && inc.Dimension != "contact")
		if stale {
			if rerr := s.cfg.Store.ResolveIncident(inc.ID, now); rerr != nil &&
				!errors.Is(rerr, store.ErrNotFound) && !errors.Is(rerr, store.ErrInvalidIncidentAction) {
				return rerr
			}
		}
	}
	// Heartbeat rules first so inhibition knows host-down devices.
	sort.SliceStable(rules, func(i, j int) bool {
		return rules[i].Type == store.RuleTypeHeartbeatLoss &&
			rules[j].Type != store.RuleTypeHeartbeatLoss
	})
	down := map[string]bool{}
	for _, rule := range rules {
		if !rule.Enabled {
			continue
		}
		targets := states
		if rule.DeviceID != "" {
			st, ok := byDevice[rule.DeviceID]
			if !ok {
				continue
			}
			targets = []store.DerivedState{st}
		}
		for _, st := range targets {
			switch rule.Type {
			case store.RuleTypeHeartbeatLoss:
				firing, err := s.evalHeartbeat(rule, st, now)
				if err != nil {
					return err
				}
				if firing {
					down[st.Device.ID] = true
				}
			case store.RuleTypeMetricThreshold:
				if err := s.evalMetric(rule, st, latest[st.Device.ID], down[st.Device.ID] || st.Flapping, now); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func compareValue(v float64, op string, threshold float64) bool {
	switch op {
	case "gt":
		return v > threshold
	case "gte":
		return v >= threshold
	case "lt":
		return v < threshold
	case "lte":
		return v <= threshold
	}
	return false
}

func metricValue(rep *protocol.Report, metric string) *float64 {
	if rep == nil {
		return nil
	}
	switch metric {
	case "cpu_percent":
		return rep.CPUPercent
	case "cpu_temp_c":
		return rep.CPUTempC
	case "cpu_power_w":
		return rep.CPUPowerW
	case "cpu_freq_mhz":
		return rep.CPUFreqMHz
	case "memory_percent":
		return rep.MemoryPercent
	case "disk_percent":
		return rep.DiskPercent
	case "battery_percent":
		return rep.BatteryPercent
	case "load_avg_1":
		return rep.LoadAvg1
	case "disk_used_bytes":
		if rep.DiskUsedBytes != nil {
			v := float64(*rep.DiskUsedBytes)
			return &v
		}
	}
	if strings.HasPrefix(metric, "gpu.") {
		parts := strings.Split(metric, ".")
		if len(parts) == 3 {
			idx, err := strconv.Atoi(parts[1])
			if err == nil && idx >= 0 {
				for i := range rep.GPUs {
					if rep.GPUs[i].Index != idx {
						continue
					}
					switch parts[2] {
					case "util_percent":
						return rep.GPUs[i].UtilPercent
					case "power_w":
						return rep.GPUs[i].PowerW
					case "freq_mhz":
						return rep.GPUs[i].FreqMHz
					case "vram_percent":
						return rep.GPUs[i].VRAMPercent
					case "temp_c":
						return rep.GPUs[i].TempC
					}
				}
			}
		}
	}
	if strings.HasPrefix(metric, "ext.") && len(rep.Extensions) > 0 {
		parts := strings.Split(metric, ".")
		if len(parts) == 3 {
			if sample, ok := rep.Extensions[parts[1]]; ok && len(sample.Values) > 0 {
				if raw, exists := sample.Values[parts[2]]; exists {
					switch v := raw.(type) {
					case float64:
						return &v
					case int:
						f := float64(v)
						return &f
					case int64:
						f := float64(v)
						return &f
					}
				}
			}
		}
	}
	return nil
}

func (s *Server) evalMetric(rule store.Rule, st store.DerivedState, rep *protocol.Report, inhibited bool, now time.Time) error {
	if st.ContactState == store.ContactRetired {
		_, err := s.evalIncident(rule, st, rule.Metric, nil, false, true, true, now)
		return err
	}
	if st.ContactState == store.ContactUnresponsive || st.ContactState == store.ContactUnknownNeverSeen {
		return nil // stale or missing sample: hold state until device reports again
	}
	v := metricValue(rep, rule.Metric)
	if v == nil {
		return nil // metric absent on this device: never fabricate
	}
	firingCond := compareValue(*v, rule.Operator, rule.Threshold)
	recoveryCond := false
	switch rule.Operator {
	case "gt":
		recoveryCond = *v <= rule.Threshold-rule.Hysteresis
	case "gte":
		recoveryCond = *v < rule.Threshold-rule.Hysteresis
	case "lt":
		recoveryCond = *v >= rule.Threshold+rule.Hysteresis
	case "lte":
		recoveryCond = *v > rule.Threshold+rule.Hysteresis
	}
	_, err := s.evalIncident(rule, st, rule.Metric, v, firingCond, recoveryCond, inhibited, now)
	return err
}

func (s *Server) evalHeartbeat(rule store.Rule, st store.DerivedState, now time.Time) (bool, error) {
	// ContactSince for unresponsive = effLast + unresponsive_after;
	// the alert gate adds the remaining alert_after delta.
	alertAt := st.ContactSince.Add(st.Thresholds.AlertAfter - st.Thresholds.UnresponsiveAfter)
	firingCond := st.ContactState == store.ContactUnresponsive && !now.Before(alertAt)
	bootGrace := !s.cfg.BootTime.IsZero() && !s.cfg.BootTime.After(now) &&
		(st.Device.LastSeenAt == nil || s.cfg.BootTime.After(*st.Device.LastSeenAt))
	// Hold active heartbeat incidents during restart grace until a post-boot
	// report arrives (or the device is retired / enters maintenance).
	recoveryCond := st.ContactState != store.ContactUnresponsive &&
		(!bootGrace || st.ContactState == store.ContactRetired || st.ContactState == store.ContactPausedExpected)
	return s.evalIncident(rule, st, "contact", nil, firingCond, recoveryCond, false, now)
}

// notifySuppressed reports whether a notification must not be
// emitted right now. Evaluation itself never stops: incidents
// keep transitioning while emissions pause. Acknowledging suppresses
// repeat firings, never the eventual resolution notice.
func notifySuppressed(st store.DerivedState, inc *store.Incident, now time.Time, resolved bool) bool {
	if st.ContactState == store.ContactRetired || st.ContactState == store.ContactPausedExpected {
		return true
	}
	if st.MaintenanceActive {
		return true
	}
	if st.ContactState == store.ContactUnresponsive && st.Cause == store.CauseServerCorrelated {
		return true
	}
	if inc == nil {
		return false
	}
	if !resolved && inc.AckedAt != nil {
		return true
	}
	if inc.SilenceUntil != nil && now.Before(*inc.SilenceUntil) {
		return true
	}
	if inc.SnoozeUntil != nil && now.Before(*inc.SnoozeUntil) {
		return true
	}
	return false
}

func incidentFingerprint(rule store.Rule, deviceID, dimension string) string {
	return rule.ID + "|" + deviceID + "|" + dimension
}

// evalIncident runs one pending/firing/resolved transition and
// returns whether the incident is firing afterwards.
func (s *Server) evalIncident(rule store.Rule, st store.DerivedState, dimension string, value *float64, firingCond, recoveryCond, inhibited bool, now time.Time) (bool, error) {
	fp := incidentFingerprint(rule, st.Device.ID, dimension)
	inc, found, err := s.cfg.Store.GetActiveIncident(fp)
	if err != nil {
		return false, err
	}
	if firingCond {
		if !found {
			pendingSince := now
			inc, err = s.cfg.Store.CreateIncident(store.Incident{
				Fingerprint: fp, RuleID: rule.ID, RuleName: rule.Name,
				DeviceID: st.Device.ID, Dimension: dimension, Metric: rule.Metric,
				Severity: rule.Severity, State: store.IncidentPending,
				FirstSeenAt: now, PendingSince: &pendingSince, LastSeenAt: now, Value: value,
			})
			if err != nil {
				return false, err
			}
			found = true
		} else if err := s.cfg.Store.TouchIncident(inc.ID, now, value); err != nil {
			return false, err
		}
		if inc.State == store.IncidentPending {
			pendingSince := now
			if inc.PendingSince != nil {
				pendingSince = *inc.PendingSince
			}
			if now.Sub(pendingSince) < time.Duration(rule.ForSeconds)*time.Second {
				return false, nil
			}
			if err := s.cfg.Store.MarkIncidentFiring(inc.ID, now); err != nil {
				return false, err
			}
			inc.State = store.IncidentFiring
			inc.ClearSince = nil
		}
		if inc.ClearSince != nil {
			if err := s.cfg.Store.ClearIncidentClearSince(inc.ID, now); err != nil {
				return false, err
			}
			inc.ClearSince = nil
		}
		if err := s.maybeEmitAlertNotification(rule, st, inc, value, inhibited, now); err != nil {
			return false, err
		}
		return true, nil
	}
	if !found {
		return false, nil
	}
	if inc.State == store.IncidentPending {
		// Pending requires continuous breach for `for_seconds`; dipping
		// below threshold (even inside hysteresis) clears pending state.
		return false, s.cfg.Store.ResolveIncident(inc.ID, now)
	}
	if recoveryCond {
		keepFor := time.Duration(rule.KeepFiringForSeconds) * time.Second
		if keepFor > 0 {
			if inc.ClearSince == nil {
				if err := s.cfg.Store.MarkIncidentClearSince(inc.ID, now); err != nil {
					return false, err
				}
				return true, nil
			}
			if now.Sub(*inc.ClearSince) < keepFor {
				return true, nil
			}
		}
		notifyCount := inc.NotifyCount
		if err := s.cfg.Store.ResolveIncident(inc.ID, now); err != nil {
			return false, err
		}
		// No stale dumps: a condition that cleared while suppressed
		// (silence/maintenance/inhibition) resolves silently.
		if notifyCount > 0 && !inhibited && !notifySuppressed(st, &inc, now, true) {
			if err := s.emitNotification(rule, st, inc, store.NotifyResolved, value, now); err != nil {
				return false, err
			}
		}
		return false, nil
	}
	// Hysteresis band: neither firing nor recovered. Stay firing,
	// restart keep_firing, and keep initial/repeat cadence alive.
	if err := s.cfg.Store.TouchIncident(inc.ID, now, value); err != nil {
		return false, err
	}
	if inc.ClearSince != nil {
		if err := s.cfg.Store.ClearIncidentClearSince(inc.ID, now); err != nil {
			return false, err
		}
		inc.ClearSince = nil
	}
	if err := s.maybeEmitAlertNotification(rule, st, inc, value, inhibited, now); err != nil {
		return false, err
	}
	return true, nil
}

func (s *Server) maybeEmitAlertNotification(rule store.Rule, st store.DerivedState, inc store.Incident, value *float64, inhibited bool, now time.Time) error {
	if inhibited || notifySuppressed(st, &inc, now, false) {
		return nil
	}
	due := inc.NotifyCount == 0 || inc.LastNotifiedAt == nil ||
		now.Sub(*inc.LastNotifiedAt) >= time.Duration(rule.RepeatIntervalSeconds)*time.Second
	if !due {
		return nil
	}
	kind := store.NotifyRepeat
	if inc.NotifyCount == 0 {
		kind = store.NotifyFired
	}
	return s.emitNotification(rule, st, inc, kind, value, now)
}

func formatMetricValue(metric string, v float64) string {
	if metric == "disk_used_bytes" {
		return fmt.Sprintf("%d bytes", int64(v))
	}
	return fmt.Sprintf("%g", v)
}

func (s *Server) emitNotification(rule store.Rule, st store.DerivedState, inc store.Incident, kind string, value *float64, now time.Time) error {
	deviceName := st.Device.Name
	upper := strings.ToUpper(inc.Severity)
	var title, body string
	switch kind {
	case store.NotifyResolved:
		title = fmt.Sprintf("[OK] %s resolved on %s", rule.Name, deviceName)
	default:
		title = fmt.Sprintf("[%s] %s firing on %s", upper, rule.Name, deviceName)
	}
	if rule.Type == store.RuleTypeHeartbeatLoss {
		last := "never"
		if st.Device.LastSeenAt != nil {
			last = st.Device.LastSeenAt.UTC().Format(time.RFC3339)
		}
		if kind == store.NotifyResolved {
			body = fmt.Sprintf("Device %s is reporting again (last report before alert: %s).", deviceName, last)
		} else {
			body = fmt.Sprintf("No report from %s since %s; contact state is unresponsive past its alert gate.", deviceName, last)
		}
	} else if value != nil {
		detail := fmt.Sprintf("%s = %s (rule: %s %g)", rule.Metric, formatMetricValue(rule.Metric, *value), rule.Operator, rule.Threshold)
		if kind == store.NotifyResolved {
			body = fmt.Sprintf("Device %s returned inside the recovery threshold: %s.", deviceName, detail)
		} else {
			body = fmt.Sprintf("Device %s breached its threshold: %s.", deviceName, detail)
		}
	} else {
		body = fmt.Sprintf("Alert %s on %s.", rule.Name, deviceName)
	}
	if _, err := s.cfg.Store.EnqueueNotification(store.Notification{
		IncidentID: inc.ID, DeviceID: st.Device.ID, Kind: kind,
		Fingerprint: inc.Fingerprint, Severity: inc.Severity,
		Title: title, Body: body, CreatedAt: now,
	}); err != nil {
		return err
	}
	return s.cfg.Store.RecordIncidentNotification(inc.ID, now)
}
