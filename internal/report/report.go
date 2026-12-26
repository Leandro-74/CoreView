// Package report builds scheduled digests (#12) from store state:
// daily pendencies and a weekly availability summary. Builders
// are pure over store snapshots at an explicit instant, so tests
// run on a fake clock with no sleeping or wall-clock reads.
package report

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"coreview/internal/store"
)

const (
	KindDaily  = "daily"
	KindWeekly = "weekly"
)

// Section is one titled block of report lines.
type Section struct {
	Heading string
	Lines   []string
}

// Report is the structured scheduled-report model rendered per
// channel (text for Telegram, HTML+text for email #11/#12).
type Report struct {
	Kind        string
	Title       string
	PeriodStart time.Time
	PeriodEnd   time.Time
	GeneratedAt time.Time
	Sections    []Section
}

// Builder constructs reports from a store snapshot.
type Builder struct {
	Store           *store.Store
	BootTime        time.Time
	ExpectedSeconds int // 0 means read the server setting
}

func (b *Builder) expected() (int, error) {
	if b.ExpectedSeconds > 0 {
		return b.ExpectedSeconds, nil
	}
	return b.Store.GetInterval()
}

func (b *Builder) states(now time.Time) ([]store.DerivedState, map[string]string, error) {
	expected, err := b.expected()
	if err != nil {
		return nil, nil, err
	}
	states, err := b.Store.DeriveAll(now, b.BootTime, expected)
	if err != nil {
		return nil, nil, err
	}
	names := make(map[string]string, len(states))
	for _, st := range states {
		names[st.Device.ID] = st.Device.Name
	}
	return states, names, nil
}

func overlapsWindow(windows []store.MaintenanceWindow, from, to time.Time) bool {
	for _, w := range windows {
		if w.StartsAt.Before(to) && w.EndsAt.After(from) {
			return true
		}
	}
	return false
}

// maintenanceExcluded reports whether an incident's lifetime
// overlaps a maintenance window for its device (digest noise gate).
func (b *Builder) maintenanceExcluded(inc store.Incident, now time.Time) bool {
	windows, err := b.Store.ListMaintenanceWindows(inc.DeviceID)
	if err != nil {
		return false
	}
	end := now
	if inc.ResolvedAt != nil {
		end = *inc.ResolvedAt
	}
	return overlapsWindow(windows, inc.FirstSeenAt, end)
}

func incidentLine(inc store.Incident, names map[string]string) string {
	name := names[inc.DeviceID]
	if name == "" {
		name = inc.DeviceID
	}
	return fmt.Sprintf("- [%s] %s on %s (%s since %s)",
		strings.ToUpper(inc.Severity), inc.RuleName, name, inc.State,
		inc.FirstSeenAt.UTC().Format(time.RFC3339))
}

// BuildDaily builds the morning digest for the 24 h ending at now.
func (b *Builder) BuildDaily(now time.Time, loc *time.Location) (Report, error) {
	if loc == nil {
		loc = time.UTC
	}
	now = now.UTC()
	start := now.Add(-24 * time.Hour)
	rep := Report{
		Kind:        KindDaily,
		Title:       fmt.Sprintf("CoreView daily digest %s", now.In(loc).Format("2006-01-02")),
		PeriodStart: start, PeriodEnd: now, GeneratedAt: now,
	}
	states, names, err := b.states(now)
	if err != nil {
		return rep, err
	}
	expected, _ := b.expected()

	// Open incidents, maintenance noise excluded.
	var openLines []string
	for _, state := range []string{store.IncidentFiring, store.IncidentPending} {
		incidents, err := b.Store.ListIncidents(state, "", 500, 0)
		if err != nil {
			return rep, err
		}
		for _, inc := range incidents {
			if b.maintenanceExcluded(inc, now) {
				continue
			}
			openLines = append(openLines, incidentLine(inc, names))
		}
	}
	if len(openLines) == 0 {
		openLines = []string{"- None."}
	}
	rep.Sections = append(rep.Sections, Section{Heading: "Open incidents", Lines: openLines})

	// Silent devices (paused_expected is planned silence, not noise).
	var silent []string
	for _, st := range states {
		if st.ContactState != store.ContactUnresponsive {
			continue
		}
		last := "never"
		if st.Device.LastSeenAt != nil {
			last = st.Device.LastSeenAt.UTC().Format(time.RFC3339)
		}
		silent = append(silent, fmt.Sprintf("- %s: unresponsive since %s (last seen %s)",
			st.Device.Name, st.ContactSince.UTC().Format(time.RFC3339), last))
	}
	if len(silent) == 0 {
		silent = []string{"- None."}
	}
	rep.Sections = append(rep.Sections, Section{Heading: "Silent devices", Lines: silent})

	// Pendencies: disks nearing full (with a simple 24 h trend
	// forecast) and very long uptimes (reboot candidates).
	var pendencies []string
	for _, st := range states {
		if st.ContactState == store.ContactRetired {
			continue
		}
		latest, err := b.Store.LatestReport(st.Device.ID)
		if err != nil {
			continue
		}
		r := latest.Report
		if r.DiskPercent != nil && *r.DiskPercent >= 85 {
			line := fmt.Sprintf("- %s: disk at %s%%", st.Device.Name, formatPct(*r.DiskPercent))
			if eta := b.diskFullETA(st.Device.ID, *r.DiskPercent, now); eta != "" {
				line += " (" + eta + ")"
			}
			pendencies = append(pendencies, line)
		}
		if r.UptimeSecs > 30*24*3600 {
			pendencies = append(pendencies, fmt.Sprintf("- %s: uptime %dd (consider reboot)",
				st.Device.Name, r.UptimeSecs/(24*3600)))
		}
	}
	if len(pendencies) == 0 {
		pendencies = []string{"- None."}
	}
	rep.Sections = append(rep.Sections, Section{Heading: "Pendencies", Lines: pendencies})

	// Changes in the last 24 h.
	recent, err := b.Store.IncidentsOverlappingWindow(start, now)
	if err != nil {
		return rep, err
	}
	opened := 0
	resolved := 0
	for _, inc := range recent {
		if !inc.FirstSeenAt.Before(start) && inc.FirstSeenAt.Before(now) {
			opened++
		}
		if inc.ResolvedAt != nil && !inc.ResolvedAt.Before(start) && inc.ResolvedAt.Before(now) {
			resolved++
		}
	}
	_ = expected
	rep.Sections = append(rep.Sections, Section{
		Heading: "Last 24 hours",
		Lines: []string{
			fmt.Sprintf("- Incidents opened: %d", opened),
			fmt.Sprintf("- Incidents resolved: %d", resolved),
		},
	})
	return rep, nil
}

func formatPct(v float64) string {
	return strings.TrimSuffix(fmt.Sprintf("%.1f", v), ".0")
}

// diskFullETA estimates days until 100% from the 5-minute rollup
// average a day ago. Empty when no rising trend is measurable.
func (b *Builder) diskFullETA(deviceID string, latest float64, now time.Time) string {
	dayAgo := now.Add(-24 * time.Hour)
	rows, err := b.Store.Rollups(deviceID, 300, dayAgo.Add(-time.Hour), dayAgo.Add(time.Hour))
	if err != nil || len(rows) == 0 {
		return ""
	}
	var sum float64
	var count int64
	var minAt time.Time
	for _, r := range rows {
		if r.Metric != "disk_percent" || r.SumValue == nil {
			continue
		}
		if minAt.IsZero() || r.BucketStart.Before(minAt) {
			minAt = r.BucketStart
		}
		sum += *r.SumValue
		count += r.SampleCount
	}
	if count == 0 {
		return ""
	}
	oldAvg := sum / float64(count)
	slopePerDay := latest - oldAvg
	if slopePerDay <= 0.5 {
		return ""
	}
	days := (100 - latest) / slopePerDay
	return fmt.Sprintf("rising ~%s%%/day, full in ~%.1f days", formatPct(slopePerDay), days)
}

type segment struct {
	bucket string
	dur    time.Duration
}

// availabilityBuckets time-weights a device's week from its
// timeline events into down/unknown/suspended/maintenance/online.
// Segments before the first event count as unknown (v1
// approximation documented in the weekly heading at render time
// callers keep the raw durations).
func (b *Builder) availabilityBuckets(deviceID string, from, to time.Time, expected int) (map[string]time.Duration, error) {
	dev, err := b.Store.GetDevice(deviceID)
	if err != nil {
		return nil, err
	}
	events, err := b.Store.Timeline(deviceID, from, to, b.BootTime, expected, true, 5000, 0)
	if err != nil {
		return nil, err
	}
	var segs []segment
	cur := "unknown"
	prior, err := b.Store.ReportHistory(deviceID, time.Time{}, from, false, 2, 0)
	if err != nil {
		return nil, err
	}
	windows, err := b.Store.ListMaintenanceWindows(deviceID)
	if err != nil {
		return nil, err
	}
	inMaintAtFrom := false
	for _, w := range windows {
		if !from.Before(w.StartsAt) && from.Before(w.EndsAt) {
			inMaintAtFrom = true
			break
		}
	}
	if inMaintAtFrom {
		cur = "maintenance"
	} else if len(prior) > 0 {
		th := store.ThresholdsFor(dev.DeviceClass, expected)
		effLast := prior[0].IngestedAt
		bootGrace := false
		if !b.BootTime.IsZero() && b.BootTime.After(effLast) && !b.BootTime.After(from) {
			effLast = b.BootTime.Add(th.LateAfter)
			bootGrace = true
		}
		age := from.Sub(effLast)
		switch {
		case age <= th.LateAfter:
			if !bootGrace && len(prior) >= 2 && prior[0].IngestedAt.Sub(prior[1].IngestedAt) > th.LateAfter {
				cur = "unknown"
			} else {
				cur = "online"
			}
		case age <= th.UnresponsiveAfter:
			cur = "unknown"
		default:
			cur = "down"
		}
	}
	curStart := from
	flush := func(at time.Time) {
		if at.After(curStart) {
			segs = append(segs, segment{cur, at.Sub(curStart)})
		}
		curStart = at
	}
	for _, ev := range events {
		switch ev.Type {
		case "device_seen", "contact_recovered":
			flush(ev.At)
			cur = "online"
		case "contact_late":
			flush(ev.At)
			cur = "unknown"
		case "contact_unresponsive":
			flush(ev.At)
			cur = "down"
		case "suspend_resumed":
			// The segment that just ended was a suspend, not downtime.
			if cur == "down" {
				segs = append(segs, segment{"suspended", ev.At.Sub(curStart)})
				curStart = ev.At
				cur = "online"
			}
		case "maintenance_started":
			flush(ev.At)
			cur = "maintenance"
		case "maintenance_ended":
			flush(ev.At)
			cur = "unknown"
		}
	}
	flush(to)
	out := map[string]time.Duration{}
	for _, sg := range segs {
		out[sg.bucket] += sg.dur
	}
	return out, nil
}

// BuildWeekly builds the 7-day summary ending at now.
func (b *Builder) BuildWeekly(now time.Time, loc *time.Location) (Report, error) {
	if loc == nil {
		loc = time.UTC
	}
	now = now.UTC()
	start := now.Add(-7 * 24 * time.Hour)
	rep := Report{
		Kind: KindWeekly,
		Title: fmt.Sprintf("CoreView weekly summary %s to %s",
			start.In(loc).Format("2006-01-02"), now.In(loc).Format("2006-01-02")),
		PeriodStart: start, PeriodEnd: now, GeneratedAt: now,
	}
	states, names, err := b.states(now)
	if err != nil {
		return rep, err
	}
	expected, _ := b.expected()

	byName := append([]store.DerivedState{}, states...)
	sort.Slice(byName, func(i, j int) bool { return byName[i].Device.Name < byName[j].Device.Name })
	var avail []string
	for _, st := range byName {
		if st.ContactState == store.ContactRetired {
			avail = append(avail, fmt.Sprintf("- %s: retired", st.Device.Name))
			continue
		}
		buckets, err := b.availabilityBuckets(st.Device.ID, start, now, expected)
		if err != nil {
			return rep, err
		}
		avail = append(avail, fmt.Sprintf("- %s: down %s, unknown %s, suspended %s, maintenance %s, online %s",
			st.Device.Name,
			buckets["down"].Round(time.Minute), buckets["unknown"].Round(time.Minute),
			buckets["suspended"].Round(time.Minute), buckets["maintenance"].Round(time.Minute),
			buckets["online"].Round(time.Minute)))
	}
	if len(avail) == 0 {
		avail = []string{"- No devices."}
	}
	rep.Sections = append(rep.Sections, Section{Heading: "Availability (last 7 days)", Lines: avail})

	period, err := b.Store.IncidentsOverlappingWindow(start, now)
	if err != nil {
		return rep, err
	}
	type doneInc struct {
		inc store.Incident
		dur time.Duration
	}
	var resolved []doneInc
	for _, inc := range period {
		if inc.ResolvedAt != nil && !inc.ResolvedAt.Before(start) && inc.ResolvedAt.Before(now) &&
			!b.maintenanceExcluded(inc, now) {
			resolved = append(resolved, doneInc{inc, inc.ResolvedAt.Sub(inc.FirstSeenAt)})
		}
	}
	sort.Slice(resolved, func(i, j int) bool { return resolved[i].dur > resolved[j].dur })
	var longest []string
	for i, d := range resolved {
		if i >= 5 {
			break
		}
		longest = append(longest, fmt.Sprintf("- %s on %s: %s (resolved %s)",
			d.inc.RuleName, names[d.inc.DeviceID], d.dur.Round(time.Minute),
			d.inc.ResolvedAt.UTC().Format(time.RFC3339)))
	}
	if len(longest) == 0 {
		longest = []string{"- None."}
	}
	rep.Sections = append(rep.Sections, Section{Heading: "Longest resolved incidents", Lines: longest})

	var firing []string
	current, err := b.Store.ListIncidents(store.IncidentFiring, "", 500, 0)
	if err != nil {
		return rep, err
	}
	for _, inc := range current {
		if b.maintenanceExcluded(inc, now) {
			continue
		}
		firing = append(firing, incidentLine(inc, names))
	}
	if len(firing) == 0 {
		firing = []string{"- None."}
	}
	rep.Sections = append(rep.Sections, Section{Heading: "Firing now", Lines: firing})
	return rep, nil
}
