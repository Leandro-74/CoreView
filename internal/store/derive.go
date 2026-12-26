package store

import (
	"database/sql"
	"fmt"
	"sort"
	"time"

	"coreview/internal/protocol"
)

// Contact states (CONTRACT.md axis 1) and cause confidences.
const (
	ContactUnknownNeverSeen = "unknown_never_seen"
	ContactOnline           = "online"
	ContactLate             = "late"
	ContactUnresponsive     = "unresponsive"
	ContactGracefullyOff    = "gracefully_off" // reserved: needs future agent bye
	ContactPausedExpected   = "paused_expected"
	ContactRetired          = "retired"

	CauseUnknown                = "unknown"
	CausePlannedOff             = "planned_off"
	CauseGracefulShutdown       = "graceful_shutdown"
	CauseSuspend                = "suspend"
	CauseReboot                 = "reboot"
	CauseAgentRestartedSameBoot = "agent_restarted_same_boot"
	CauseNetworkUnreachable     = "network_unreachable_reported"
	CauseServerUnreachable      = "server_unreachable_reported"
	CauseServerCorrelated       = "server_correlated_outage"
	CauseAndroidDozeProbable    = "android_doze_probable"

	ConfidenceNone      = "none"
	ConfidenceSuspected = "suspected"
	ConfidenceProbable  = "probable"
	ConfidenceConfirmed = "confirmed"
)

// Thresholds are the per-profile contact timers (CONTRACT.md).
// AlertAfter is a gate for #10, never a contact state.
type Thresholds struct {
	LateAfter         time.Duration
	UnresponsiveAfter time.Duration
	AlertAfter        time.Duration
}

func ThresholdsFor(class string, expectedSeconds int) Thresholds {
	expected := time.Duration(expectedSeconds) * time.Second
	maxd := func(a, b time.Duration) time.Duration {
		if a > b {
			return a
		}
		return b
	}
	switch class {
	case DeviceClassServer:
		return Thresholds{
			LateAfter:         maxd(2*expected, 30*time.Second),
			UnresponsiveAfter: maxd(5*expected, 90*time.Second),
			AlertAfter:        maxd(10*expected, 5*time.Minute),
		}
	case DeviceClassAndroidEconomical:
		return Thresholds{
			LateAfter:         45 * time.Minute,
			UnresponsiveAfter: 4 * time.Hour,
			AlertAfter:        24 * time.Hour,
		}
	case DeviceClassAndroidFGS:
		return Thresholds{
			LateAfter:         time.Hour,
			UnresponsiveAfter: 2 * time.Hour,
			AlertAfter:        6 * time.Hour,
		}
	default: // notebook_desktop and defensive fallback
		return Thresholds{
			LateAfter:         maxd(2*expected, 60*time.Second),
			UnresponsiveAfter: maxd(5*expected, 3*time.Minute),
			AlertAfter:        maxd(10*expected, 10*time.Minute),
		}
	}
}

// ReportRow is one stored report with its server ingest instant.
type ReportRow struct {
	IngestedAt time.Time
	Report     protocol.Report
}

// DerivedState is the axis-1/2 result for one device at an instant.
type DerivedState struct {
	Device                  Device
	ContactState            string
	ContactSince            time.Time
	Cause                   string
	CauseConfidence         string
	MaintenanceActive       bool
	Flapping                bool // provisional rule, tuned with #10
	ExpectedIntervalSeconds int
	Thresholds              Thresholds
}

// RecentReports returns up to limit stored reports, ascending by
// ingest time (oldest of the recent window first).
func (s *Store) RecentReports(deviceID string, limit int) ([]ReportRow, error) {
	if limit <= 0 {
		limit = 16
	}
	rows, err := s.db.Query(`
		SELECT ingested_at, boot_id, agent_start_id, seq, collected_at, uptime_seconds,
		       cpu_percent, memory_percent, disk_percent, disk_total_bytes, disk_used_bytes,
		       network_rx_bytes, network_tx_bytes, battery_percent, load_avg_1
		FROM reports WHERE device_id = ?
		ORDER BY ingested_at DESC, seq DESC LIMIT ?`, deviceID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var desc []ReportRow
	for rows.Next() {
		var rr ReportRow
		var ingestedAt string
		var collectedAt sql.NullString
		var cpu, mem, diskP sql.NullFloat64
		var dTotal, dUsed, rx, tx sql.NullInt64
		var batt, load sql.NullFloat64
		if err := rows.Scan(&ingestedAt, &rr.Report.BootID, &rr.Report.AgentStartID,
			&rr.Report.Seq, &collectedAt, &rr.Report.UptimeSecs, &cpu, &mem, &diskP,
			&dTotal, &dUsed, &rx, &tx, &batt, &load); err != nil {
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
		desc = append(desc, rr)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i, j := 0, len(desc)-1; i < j; i, j = i+1, j-1 {
		desc[i], desc[j] = desc[j], desc[i]
	}
	return desc, nil
}

// DeriveCurrent computes contact state for one device at now.
// serverBoot implements the restart grace (CONTRACT.md): silence
// before server boot never counts toward absence thresholds.
func (s *Store) DeriveCurrent(deviceID string, now, serverBoot time.Time, expectedSeconds int) (DerivedState, error) {
	dev, err := s.GetDevice(deviceID)
	if err != nil {
		return DerivedState{}, err
	}
	windows, err := s.ListMaintenanceWindows(deviceID)
	if err != nil {
		return DerivedState{}, err
	}
	recent, err := s.RecentReports(deviceID, 16)
	if err != nil {
		return DerivedState{}, err
	}
	st := deriveCurrentFrom(dev, recent, windows, now, serverBoot, expectedSeconds)
	var lastIngested time.Time
	if len(recent) > 0 {
		lastIngested = recent[len(recent)-1].IngestedAt
	} else if dev.LastSeenAt != nil {
		lastIngested = *dev.LastSeenAt
	}
	bootGrace := !serverBoot.IsZero() && !lastIngested.IsZero() &&
		serverBoot.After(lastIngested) && !serverBoot.After(now)
	if st.ContactState == ContactOnline && len(recent) > 0 && !bootGrace {
		// Exact run start via SQL gap search (recent window is capped).
		if start, ok := s.currentRunStart(deviceID, st.Thresholds.LateAfter); ok {
			st.ContactSince = start
		}
	}
	if !st.Flapping && st.ContactState != ContactRetired && st.ContactState != ContactUnknownNeverSeen {
		if fl, err := s.hasRecentFlaps(deviceID, now, st.Thresholds.LateAfter); err == nil && fl {
			st.Flapping = true
		}
	}
	return st, nil
}

// DeriveAll derives every device and applies fleet correlation to
// currently-unresponsive devices (cause only; stored emission is
// DetectFleetOutage in the evaluator, #8 C4).
func (s *Store) DeriveAll(now, serverBoot time.Time, expectedSeconds int) ([]DerivedState, error) {
	devices, err := s.ListDevices()
	if err != nil {
		return nil, err
	}
	out := make([]DerivedState, 0, len(devices))
	for _, dev := range devices {
		st, err := s.DeriveCurrent(dev.ID, now, serverBoot, expectedSeconds)
		if err != nil {
			return nil, err
		}
		out = append(out, st)
	}
	if cluster, _, ok := fleetCluster(out); ok {
		for i := range out {
			if cluster[out[i].Device.ID] && out[i].ContactState == ContactUnresponsive {
				out[i].Cause = CauseServerCorrelated
				out[i].CauseConfidence = ConfidenceProbable
			}
		}
	}
	return out, nil
}

func deriveCurrentFrom(dev Device, recent []ReportRow, windows []MaintenanceWindow, now, serverBoot time.Time, expectedSeconds int) DerivedState {
	th := ThresholdsFor(dev.DeviceClass, expectedSeconds)
	st := DerivedState{
		Device:                  dev,
		Cause:                   CauseUnknown,
		CauseConfidence:         ConfidenceNone,
		ExpectedIntervalSeconds: expectedSeconds,
		Thresholds:              th,
	}
	for _, w := range windows {
		if !now.Before(w.StartsAt) && now.Before(w.EndsAt) {
			st.MaintenanceActive = true
		}
	}
	if dev.RevokedAt != nil {
		st.ContactState = ContactRetired
		st.ContactSince = *dev.RevokedAt
		return st
	}
	var lastIngested time.Time
	if len(recent) > 0 {
		lastIngested = recent[len(recent)-1].IngestedAt
	} else if dev.LastSeenAt != nil {
		// Raw tier fully expired; archived last-seen still drives timers.
		lastIngested = *dev.LastSeenAt
	} else {
		st.ContactState = ContactUnknownNeverSeen
		st.ContactSince = dev.CreatedAt
		return st
	}
	effLast := lastIngested
	bootGrace := false
	if !serverBoot.IsZero() && serverBoot.After(lastIngested) && !serverBoot.After(now) {
		// CONTRACT.md: after server restart, wait boot + 2*late_after before
		// declaring absences. Offset effLast by +LateAfter so age <= LateAfter
		// holds up to boot + 2*LateAfter, then progresses normally through Late.
		effLast = serverBoot.Add(th.LateAfter)
		bootGrace = true
	}
	age := now.Sub(effLast)
	st.Flapping = isFlapping(recent, th.LateAfter, now)
	if age > th.LateAfter {
		if w := activeWindow(windows, now); w != nil {
			since := effLast.Add(th.LateAfter)
			if w.StartsAt.After(since) {
				since = w.StartsAt
			}
			st.ContactState = ContactPausedExpected
			st.ContactSince = since
			st.Cause = CausePlannedOff
			st.CauseConfidence = ConfidenceConfirmed
			return st
		}
	}
	switch {
	case age <= th.LateAfter:
		if !bootGrace && len(recent) >= 2 {
			prev := recent[len(recent)-2]
			last := recent[len(recent)-1]
			if last.IngestedAt.Sub(prev.IngestedAt) > th.LateAfter {
				// First beat after a late/unresponsive gap: recovering
				// until a second consecutive beat (anti-flap).
				st.ContactState = ContactLate
				st.ContactSince = last.IngestedAt
				return st
			}
		}
		st.ContactState = ContactOnline
		st.ContactSince = lastIngested
		if len(recent) > 0 {
			st.ContactSince = onlineRunStart(recent, th.LateAfter, lastIngested)
		}
		if bootGrace {
			st.ContactSince = serverBoot
		}
	case age <= th.UnresponsiveAfter:
		st.ContactState = ContactLate
		st.ContactSince = effLast.Add(th.LateAfter)
	default:
		st.ContactState = ContactUnresponsive
		st.ContactSince = effLast.Add(th.UnresponsiveAfter)
	}
	return st
}

func onlineRunStart(recent []ReportRow, lateAfter time.Duration, fallback time.Time) time.Time {
	if len(recent) == 0 {
		return fallback
	}
	start := recent[len(recent)-1].IngestedAt
	for i := len(recent) - 1; i > 0; i-- {
		if recent[i].IngestedAt.Sub(recent[i-1].IngestedAt) > lateAfter {
			break
		}
		start = recent[i-1].IngestedAt
	}
	return start
}

// currentRunStart finds the ingest instant where the current online
// run began: the first report after the last gap exceeding lateAfter.
func (s *Store) currentRunStart(deviceID string, lateAfter time.Duration) (time.Time, bool) {
	var gapAt sql.NullString
	err := s.db.QueryRow(`
		SELECT MAX(cur) FROM (
			SELECT ingested_at AS cur,
			       LAG(ingested_at) OVER (ORDER BY ingested_at, seq) AS prev
			FROM reports WHERE device_id = ?
		) WHERE prev IS NOT NULL
		  AND ((strftime('%s', substr(cur, 1, 19)) - strftime('%s', substr(prev, 1, 19))) * 1000000000
		       + (CAST(substr(cur, 21, 9) AS INTEGER) - CAST(substr(prev, 21, 9) AS INTEGER))) > ?`,
		deviceID, lateAfter.Nanoseconds()).Scan(&gapAt)
	if err != nil {
		return time.Time{}, false
	}
	if gapAt.Valid {
		t, err := time.Parse(time.RFC3339Nano, gapAt.String)
		return t, err == nil
	}
	var minAt sql.NullString
	err = s.db.QueryRow(`SELECT MIN(ingested_at) FROM reports WHERE device_id = ?`, deviceID).Scan(&minAt)
	if err != nil || !minAt.Valid {
		return time.Time{}, false
	}
	t, err := time.Parse(time.RFC3339Nano, minAt.String)
	return t, err == nil
}

func activeWindow(windows []MaintenanceWindow, at time.Time) *MaintenanceWindow {
	for i := range windows {
		w := &windows[i]
		if !w.StartsAt.After(at) && at.Before(w.EndsAt) {
			return w
		}
	}
	return nil
}

func (s *Store) hasRecentFlaps(deviceID string, now time.Time, lateAfter time.Duration) (bool, error) {
	cutoff := now.Add(-15 * time.Minute)
	startStr := fmtTime(cutoff)
	var seedAt sql.NullString
	err := s.db.QueryRow(
		`SELECT MAX(ingested_at) FROM reports WHERE device_id = ? AND ingested_at <= ?`,
		deviceID, startStr).Scan(&seedAt)
	if err != nil {
		return false, err
	}
	if seedAt.Valid {
		startStr = seedAt.String
	}
	rows, err := s.db.Query(`
		SELECT ingested_at FROM reports
		WHERE device_id = ? AND ingested_at >= ? AND ingested_at <= ?
		ORDER BY ingested_at ASC, seq ASC`,
		deviceID, startStr, fmtTime(now))
	if err != nil {
		return false, err
	}
	defer rows.Close()
	var prev time.Time
	hasPrev := false
	transitions := 0
	for rows.Next() {
		var sAt string
		if err := rows.Scan(&sAt); err != nil {
			return false, err
		}
		t, err := time.Parse(time.RFC3339Nano, sAt)
		if err != nil {
			continue
		}
		if hasPrev && t.After(cutoff) && t.Sub(prev) > lateAfter {
			transitions++
			if transitions > 3 {
				return true, nil
			}
		}
		prev = t
		hasPrev = true
	}
	return false, rows.Err()
}

func isFlapping(recent []ReportRow, lateAfter time.Duration, now time.Time) bool {
	transitions := 0
	for i := 1; i < len(recent); i++ {
		gap := recent[i].IngestedAt.Sub(recent[i-1].IngestedAt)
		if gap > lateAfter && recent[i].IngestedAt.After(now.Add(-15*time.Minute)) {
			transitions++
		}
	}
	return transitions > 3
}

// fleetCluster finds a correlated unresponsive cluster per
// CONTRACT.md defaults: >50% (min 3) crossing within 60 s, or
// >70% (min 3) within 2 min. Crossing instant is ContactSince for
// unresponsive devices. Returns the device set and window start.
func fleetCluster(states []DerivedState) (map[string]bool, time.Time, bool) {
	eligible := 0
	type crossing struct {
		deviceID string
		at       time.Time
	}
	var crossed []crossing
	for _, st := range states {
		switch st.ContactState {
		case ContactRetired, ContactUnknownNeverSeen, ContactPausedExpected:
			continue
		}
		eligible++
		if st.ContactState == ContactUnresponsive {
			crossed = append(crossed, crossing{st.Device.ID, st.ContactSince})
		}
	}
	if eligible == 0 || len(crossed) < 3 {
		return nil, time.Time{}, false
	}
	sort.Slice(crossed, func(i, j int) bool { return crossed[i].at.Before(crossed[j].at) })
	try := func(window time.Duration, pct float64) (map[string]bool, time.Time, bool) {
		var bestMembers []string
		var bestAt time.Time
		for i := range crossed {
			var members []string
			for _, c := range crossed[i:] {
				if c.at.Sub(crossed[i].at) > window {
					break
				}
				members = append(members, c.deviceID)
			}
			if len(members) >= 3 && float64(len(members)) > pct*float64(eligible) && len(members) > len(bestMembers) {
				bestMembers = members
				bestAt = crossed[i].at
			}
		}
		if len(bestMembers) > 0 {
			set := make(map[string]bool, len(bestMembers))
			for _, id := range bestMembers {
				set[id] = true
			}
			return set, bestAt, true
		}
		return nil, time.Time{}, false
	}
	if set, at, ok := try(time.Minute, 0.50); ok {
		return set, at, true
	}
	return try(2*time.Minute, 0.70)
}

// DetectFleetOutage evaluates fleet correlation at now and stores
// one server_correlated_outage event per affected device (unique
// IDs per window make repeated evaluation idempotent). The serve
// loop calls this periodically; read paths use the same cluster
// computation without writing.
func (s *Store) DetectFleetOutage(now, serverBoot time.Time, expectedSeconds int) (created int, windowStart time.Time, err error) {
	states, err := s.DeriveAll(now, serverBoot, expectedSeconds)
	if err != nil {
		return 0, time.Time{}, err
	}
	cluster, start, ok := fleetCluster(states)
	if !ok {
		return 0, time.Time{}, nil
	}
	ids := make([]string, 0, len(cluster))
	for id := range cluster {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		recent, err := s.ListStoredEvents(id, start.Add(-5*time.Minute), start.Add(5*time.Minute))
		if err == nil {
			already := false
			for _, ev := range recent {
				if ev.Type == "server_correlated_outage" {
					already = true
					break
				}
			}
			if already {
				continue
			}
		}
		ev := Event{
			ID:         fmt.Sprintf("fleet:%d:%s", start.Unix(), id),
			DeviceID:   id,
			Type:       "server_correlated_outage",
			At:         start,
			Cause:      CauseServerCorrelated,
			Confidence: ConfidenceProbable,
			Data:       map[string]any{"devices_affected": float64(len(ids))},
		}
		c, err := s.RecordEvent(ev)
		if err != nil {
			return created, start, err
		}
		if c {
			created++
		}
	}
	return created, start, nil
}
