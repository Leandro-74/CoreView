package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"sort"
	"time"

	"coreview/internal/protocol"
)

// scanReportRows scans report rows in query order.
func scanReportRows(rows *sql.Rows) ([]ReportRow, error) {
	var out []ReportRow
	for rows.Next() {
		var rr ReportRow
		var ingestedAt string
		var collectedAt sql.NullString
		var cpu, mem, diskP sql.NullFloat64
		var dTotal, dUsed, rx, tx sql.NullInt64
		var batt, load sql.NullFloat64
		var cpuTemp, cpuPower, cpuFreq sql.NullFloat64
		var perCoreJSON, gpusJSON, extJSON sql.NullString
		if err := rows.Scan(&ingestedAt, &rr.Report.BootID, &rr.Report.AgentStartID,
			&rr.Report.Seq, &collectedAt, &rr.Report.UptimeSecs, &cpu, &mem, &diskP,
			&dTotal, &dUsed, &rx, &tx, &batt, &load,
			&cpuTemp, &cpuPower, &cpuFreq, &perCoreJSON, &gpusJSON, &extJSON); err != nil {
			return nil, err
		}
		rr.IngestedAt, _ = time.Parse(time.RFC3339Nano, ingestedAt)
		if collectedAt.Valid {
			rr.Report.CollectedAt, _ = time.Parse(time.RFC3339Nano, collectedAt.String)
		}
		rr.Report.CPUPercent = nullFloatPtr(cpu)
		rr.Report.MemoryPercent = nullFloatPtr(mem)
		rr.Report.DiskPercent = nullFloatPtr(diskP)
		rr.Report.BatteryPercent = nullFloatPtr(batt)
		rr.Report.LoadAvg1 = nullFloatPtr(load)
		rr.Report.DiskTotalBytes = nullUintPtr(dTotal)
		rr.Report.DiskUsedBytes = nullUintPtr(dUsed)
		rr.Report.NetworkRxBytes = nullUintPtr(rx)
		rr.Report.NetworkTxBytes = nullUintPtr(tx)
		rr.Report.CPUTempC = nullFloatPtr(cpuTemp)
		rr.Report.CPUPowerW = nullFloatPtr(cpuPower)
		rr.Report.CPUFreqMHz = nullFloatPtr(cpuFreq)
		if perCoreJSON.Valid && perCoreJSON.String != "" {
			var cores []float64
			if err := json.Unmarshal([]byte(perCoreJSON.String), &cores); err == nil {
				rr.Report.CPUPerCorePercent = cores
			}
		}
		if gpusJSON.Valid && gpusJSON.String != "" {
			var gpus []protocol.GPUStats
			if err := json.Unmarshal([]byte(gpusJSON.String), &gpus); err == nil {
				rr.Report.GPUs = gpus
			}
		}
		if extJSON.Valid && extJSON.String != "" {
			var exts map[string]protocol.ExtensionSample
			if err := json.Unmarshal([]byte(extJSON.String), &exts); err == nil {
				rr.Report.Extensions = exts
			}
		}
		out = append(out, rr)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

const reportColumns = `ingested_at, boot_id, agent_start_id, seq, collected_at, uptime_seconds,
	cpu_percent, memory_percent, disk_percent, disk_total_bytes, disk_used_bytes,
	network_rx_bytes, network_tx_bytes, battery_percent, load_avg_1,
	cpu_temp_c, cpu_power_w, cpu_freq_mhz, cpu_per_core_json, gpus_json, extensions_json`

// ReportHistory returns stored raw reports in [from, to) by ingest
// time, newest first unless asc is set. Raw tier only: after #7
// retention purges, older samples are gone by design.
func (s *Store) ReportHistory(deviceID string, from, to time.Time, asc bool, limit, offset int) ([]ReportRow, error) {
	if _, err := s.GetDevice(deviceID); err != nil {
		return nil, err
	}
	limit, offset = clampPaging(limit, offset)
	order := "DESC"
	if asc {
		order = "ASC"
	}
	q := fmt.Sprintf(`
		SELECT %s FROM reports
		WHERE device_id = ? AND ingested_at >= ? AND ingested_at < ?
		ORDER BY ingested_at %s, seq %s LIMIT ? OFFSET ?`,
		reportColumns, order, order)
	rows, err := s.db.Query(q, deviceID, fmtTime(from), fmtTime(to), limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanReportRows(rows)
}

func clampPaging(limit, offset int) (int, int) {
	if limit <= 0 {
		limit = 500
	}
	if limit > 5000 {
		limit = 5000
	}
	if offset < 0 {
		offset = 0
	}
	return limit, offset
}

func derivedEvent(deviceID, typ string, at time.Time) Event {
	return Event{
		ID:       fmt.Sprintf("derived:%s:%d", typ, at.UnixNano()),
		DeviceID: deviceID,
		Type:     typ,
		At:       at,
		Data:     map[string]any{},
	}
}

func inWindow(at, from, to time.Time) bool {
	return !at.Before(from) && at.Before(to)
}

func anyWindowCovers(windows []MaintenanceWindow, at time.Time) bool {
	for i := range windows {
		w := &windows[i]
		if !at.Before(w.StartsAt) && at.Before(w.EndsAt) {
			return true
		}
	}
	return false
}

// classifyGap assigns a retrospective segment cause to a closed
// silence gap (CONTRACT.md axis 2). Reboots and same-boot agent
// restarts explain identity transitions; suspend is probable when
// device wall clock advanced far more than uptime across the same
// boot/start; network is probable when the first post-gap sample is
// a backfilled spool entry collected long before it was ingested.
func classifyGap(prev, curr timelineReportMeta, th Thresholds) (cause, confidence string, isSuspend bool) {
	if prev.BootID != curr.BootID {
		return CauseReboot, ConfidenceProbable, false
	}
	if prev.AgentStartID != curr.AgentStartID {
		return CauseAgentRestartedSameBoot, ConfidenceProbable, false
	}
	if !prev.CollectedAt.IsZero() && !curr.CollectedAt.IsZero() {
		wall := curr.CollectedAt.Sub(prev.CollectedAt)
		upDelta := int64(curr.UptimeSecs) - int64(prev.UptimeSecs)
		if upDelta >= 0 && wall > time.Duration(upDelta)*time.Second+2*time.Minute &&
			wall > th.UnresponsiveAfter {
			return CauseSuspend, ConfidenceProbable, true
		}
	}
	if !curr.CollectedAt.IsZero() && curr.CollectedAt.After(prev.CollectedAt) &&
		curr.IngestedAt.Sub(curr.CollectedAt) > th.LateAfter {
		return CauseNetworkUnreachable, ConfidenceProbable, false
	}
	return CauseUnknown, ConfidenceNone, false
}

type timelineReportMeta struct {
	IngestedAt   time.Time
	CollectedAt  time.Time
	BootID       string
	AgentStartID string
	Seq          uint64
	UptimeSecs   uint64
}

const timelineReportColumns = `ingested_at, boot_id, agent_start_id, seq, collected_at, uptime_seconds`

func scanTimelineReportMeta(row interface{ Scan(...any) error }) (timelineReportMeta, error) {
	var m timelineReportMeta
	var ingestedAt string
	var collectedAt sql.NullString
	if err := row.Scan(&ingestedAt, &m.BootID, &m.AgentStartID, &m.Seq, &collectedAt, &m.UptimeSecs); err != nil {
		return timelineReportMeta{}, err
	}
	m.IngestedAt, _ = time.Parse(time.RFC3339Nano, ingestedAt)
	if collectedAt.Valid {
		m.CollectedAt, _ = time.Parse(time.RFC3339Nano, collectedAt.String)
	}
	return m, nil
}

var timelineTypeOrder = map[string]int{
	"device_seen":              0,
	"reboot_detected":          1,
	"agent_restarted":          1,
	"maintenance_started":      2,
	"contact_late":             3,
	"contact_unresponsive":     4,
	"suspend_resumed":          5,
	"contact_recovered":        6,
	"maintenance_ended":        6,
	"device_revoked":           7,
	"report_duplicate":         8,
	"ingest_rejected":          8,
	"server_correlated_outage": 9,
}

// Timeline merges derived contact/identity events (scanned from
// stored reports in [from, to), with the latest prior report as
// scan predecessor) with stored events, ordered by instant.
// Derived transitions crossing into the window from a pre-window
// report are emitted; history was never rewritten, only segment
// causes are retrospective (CONTRACT.md principle 3).
func (s *Store) Timeline(deviceID string, from, to time.Time, serverBoot time.Time, expectedSeconds int, asc bool, limit, offset int) ([]Event, error) {
	dev, err := s.GetDevice(deviceID)
	if err != nil {
		return nil, err
	}
	th := ThresholdsFor(dev.DeviceClass, expectedSeconds)
	windows, err := s.ListMaintenanceWindows(deviceID)
	if err != nil {
		return nil, err
	}
	// Predecessor: latest report ingested before the window.
	var prev *timelineReportMeta
	prows, err := s.db.Query(`
		SELECT `+timelineReportColumns+` FROM reports
		WHERE device_id = ? AND ingested_at < ?
		ORDER BY ingested_at DESC, seq DESC LIMIT 1`, deviceID, fmtTime(from))
	if err != nil {
		return nil, err
	}
	if prows.Next() {
		m, scanErr := scanTimelineReportMeta(prows)
		if scanErr != nil {
			prows.Close()
			return nil, scanErr
		}
		prev = &m
	}
	if err := prows.Err(); err != nil {
		prows.Close()
		return nil, err
	}
	prows.Close()

	winRows, err := s.db.Query(`
		SELECT `+timelineReportColumns+` FROM reports
		WHERE device_id = ? AND ingested_at >= ? AND ingested_at < ?
		ORDER BY ingested_at ASC, seq ASC`, deviceID, fmtTime(from), fmtTime(to))
	if err != nil {
		return nil, err
	}
	defer winRows.Close()

	var derived []Event
	recovering := false
	beats := 0
	segCause, segConfidence := CauseUnknown, ConfidenceNone
	for winRows.Next() {
		curr, err := scanTimelineReportMeta(winRows)
		if err != nil {
			return nil, err
		}
		at := curr.IngestedAt
		if prev == nil {
			ev := derivedEvent(deviceID, "device_seen", at)
			ev.Data["boot_id"] = curr.BootID
			ev.Data["agent_start_id"] = curr.AgentStartID
			ev.Data["seq"] = float64(curr.Seq)
			derived = append(derived, ev)
		} else {
			if curr.BootID != prev.BootID {
				ev := derivedEvent(deviceID, "reboot_detected", at)
				ev.Cause = CauseReboot
				ev.Confidence = ConfidenceProbable
				ev.Data["previous_boot_id"] = prev.BootID
				ev.Data["boot_id"] = curr.BootID
				derived = append(derived, ev)
			} else if curr.AgentStartID != prev.AgentStartID {
				ev := derivedEvent(deviceID, "agent_restarted", at)
				ev.Cause = CauseAgentRestartedSameBoot
				ev.Confidence = ConfidenceProbable
				ev.Data["previous_agent_start_id"] = prev.AgentStartID
				ev.Data["agent_start_id"] = curr.AgentStartID
				derived = append(derived, ev)
			}
			effPrev := prev.IngestedAt
			if !serverBoot.IsZero() && serverBoot.After(prev.IngestedAt) && serverBoot.Before(curr.IngestedAt) {
				effPrev = serverBoot.Add(th.LateAfter)
			}
			lateAt := effPrev.Add(th.LateAfter)
			unrespAt := effPrev.Add(th.UnresponsiveAfter)
			if curr.IngestedAt.After(lateAt) {
				var isSuspend bool
				segCause, segConfidence, isSuspend = classifyGap(*prev, curr, th)
				if inWindow(lateAt, from, to) && !anyWindowCovers(windows, lateAt) {
					derived = append(derived, derivedEvent(deviceID, "contact_late", lateAt))
				}
				if curr.IngestedAt.After(unrespAt) && inWindow(unrespAt, from, to) && !anyWindowCovers(windows, unrespAt) {
					derived = append(derived, derivedEvent(deviceID, "contact_unresponsive", unrespAt))
				}
				if isSuspend {
					ev := derivedEvent(deviceID, "suspend_resumed", at)
					ev.Cause = CauseSuspend
					ev.Confidence = ConfidenceProbable
					derived = append(derived, ev)
				}
				recovering = true
				beats = 1
			} else if recovering {
				if curr.IngestedAt.Sub(prev.IngestedAt) <= th.LateAfter {
					beats++
				} else {
					beats = 1
				}
				if beats >= 2 {
					ev := derivedEvent(deviceID, "contact_recovered", at)
					ev.Data["segment_cause"] = segCause
					ev.Data["segment_confidence"] = segConfidence
					derived = append(derived, ev)
					recovering = false
					beats = 0
				}
			}
		}
		p := curr
		prev = &p
	}
	if err := winRows.Err(); err != nil {
		return nil, err
	}
	if prev != nil {
		gapEnd := to
		if dev.RevokedAt != nil && dev.RevokedAt.Before(gapEnd) {
			gapEnd = *dev.RevokedAt
		}
		if gapEnd.After(prev.IngestedAt) {
			effPrev := prev.IngestedAt
			if !serverBoot.IsZero() && serverBoot.After(prev.IngestedAt) && serverBoot.Before(gapEnd) {
				effPrev = serverBoot.Add(th.LateAfter)
			}
			lateAt := effPrev.Add(th.LateAfter)
			unrespAt := effPrev.Add(th.UnresponsiveAfter)
			if gapEnd.After(lateAt) && inWindow(lateAt, from, to) && !anyWindowCovers(windows, lateAt) {
				derived = append(derived, derivedEvent(deviceID, "contact_late", lateAt))
			}
			if gapEnd.After(unrespAt) && inWindow(unrespAt, from, to) && !anyWindowCovers(windows, unrespAt) {
				derived = append(derived, derivedEvent(deviceID, "contact_unresponsive", unrespAt))
			}
		}
	}
	for _, w := range windows {
		if inWindow(w.StartsAt, from, to) {
			ev := derivedEvent(deviceID, "maintenance_started", w.StartsAt)
			ev.Data["window_id"] = w.ID
			ev.Data["ends_at"] = fmtTime(w.EndsAt)
			ev.Data["reason"] = w.Reason
			derived = append(derived, ev)
		}
		if inWindow(w.EndsAt, from, to) {
			ev := derivedEvent(deviceID, "maintenance_ended", w.EndsAt)
			ev.Data["window_id"] = w.ID
			ev.Data["starts_at"] = fmtTime(w.StartsAt)
			derived = append(derived, ev)
		}
	}
	if dev.RevokedAt != nil && inWindow(*dev.RevokedAt, from, to) {
		derived = append(derived, derivedEvent(deviceID, "device_revoked", *dev.RevokedAt))
	}
	stored, err := s.ListStoredEvents(deviceID, from, to)
	if err != nil {
		return nil, err
	}
	all := append(derived, stored...)
	sort.SliceStable(all, func(i, j int) bool {
		if !all[i].At.Equal(all[j].At) {
			return all[i].At.Before(all[j].At)
		}
		oi, oj := timelineTypeOrder[all[i].Type], timelineTypeOrder[all[j].Type]
		if oi != oj {
			return oi < oj
		}
		return all[i].ID < all[j].ID
	})
	limit, offset = clampPaging(limit, offset)
	if offset > len(all) {
		return nil, nil
	}
	if !asc {
		// Newest page first: take the last (limit) events skipping
		// (offset) from the end, then reverse to descending order.
		end := len(all) - offset
		start := end - limit
		if start < 0 {
			start = 0
		}
		page := all[start:end]
		for i, j := 0, len(page)-1; i < j; i, j = i+1, j-1 {
			page[i], page[j] = page[j], page[i]
		}
		return page, nil
	}
	all = all[offset:]
	if limit < len(all) {
		all = all[:limit]
	}
	return all, nil
}
