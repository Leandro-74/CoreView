package report

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"coreview/internal/store"
)

// Setting keys for the report schedule and scheduler bookkeeping.
const (
	keyEnabled       = "reports_enabled"
	keyTimezone      = "report_timezone"
	keyDailyHour     = "report_daily_hour"
	keyWeeklyWeekday = "report_weekly_weekday"
	keyWeeklyHour    = "report_weekly_hour"
	keyDailyLastDate = "report_daily_last_date"
	keyWeeklyLastKey = "report_weekly_last_key"
	keyDeadmanLast   = "deadman_last_ping_at"
)

// Schedule is the operator-configured report timing. Weekday uses
// ISO numbering: 1=Monday .. 7=Sunday.
type Schedule struct {
	Enabled       bool
	Timezone      string
	DailyHour     int
	WeeklyWeekday int
	WeeklyHour    int
}

func DefaultSchedule() Schedule {
	return Schedule{Enabled: false, Timezone: "UTC", DailyHour: 8, WeeklyWeekday: 1, WeeklyHour: 9}
}

func (sch Schedule) Validate() error {
	tz := strings.TrimSpace(sch.Timezone)
	if tz == "" || tz == "Local" {
		return fmt.Errorf("invalid report timezone %q", sch.Timezone)
	}
	if _, err := time.LoadLocation(tz); err != nil {
		return fmt.Errorf("invalid report timezone %q", sch.Timezone)
	}
	if sch.DailyHour < 0 || sch.DailyHour > 23 {
		return fmt.Errorf("daily hour %d out of range 0-23", sch.DailyHour)
	}
	if sch.WeeklyHour < 0 || sch.WeeklyHour > 23 {
		return fmt.Errorf("weekly hour %d out of range 0-23", sch.WeeklyHour)
	}
	if sch.WeeklyWeekday < 1 || sch.WeeklyWeekday > 7 {
		return fmt.Errorf("weekly weekday %d out of range 1-7", sch.WeeklyWeekday)
	}
	return nil
}

func (sch Schedule) Location() (*time.Location, error) {
	return time.LoadLocation(sch.Timezone)
}

// LoadSchedule reads the schedule from store settings, falling
// back to defaults for unset keys.
func LoadSchedule(s *store.Store) (Schedule, error) {
	sch := DefaultSchedule()
	get := func(key string) (string, bool, error) { return s.GetSetting(key) }
	if v, ok, err := get(keyEnabled); err != nil {
		return sch, err
	} else if ok {
		sch.Enabled = v == "1"
	}
	if v, ok, err := get(keyTimezone); err != nil {
		return sch, err
	} else if ok && v != "" {
		sch.Timezone = v
	}
	parseInt := func(key string, dst *int) error {
		v, ok, err := get(key)
		if err != nil || !ok {
			return err
		}
		n, perr := strconv.Atoi(v)
		if perr != nil {
			return fmt.Errorf("setting %s: %w", key, perr)
		}
		*dst = n
		return nil
	}
	if err := parseInt(keyDailyHour, &sch.DailyHour); err != nil {
		return sch, err
	}
	if err := parseInt(keyWeeklyWeekday, &sch.WeeklyWeekday); err != nil {
		return sch, err
	}
	if err := parseInt(keyWeeklyHour, &sch.WeeklyHour); err != nil {
		return sch, err
	}
	return sch, nil
}

// SaveSchedule validates and persists the schedule settings.
func SaveSchedule(s *store.Store, sch Schedule) error {
	if err := sch.Validate(); err != nil {
		return err
	}
	enabled := "0"
	if sch.Enabled {
		enabled = "1"
	}
	for k, v := range map[string]string{
		keyEnabled: enabled, keyTimezone: sch.Timezone,
		keyDailyHour:     strconv.Itoa(sch.DailyHour),
		keyWeeklyWeekday: strconv.Itoa(sch.WeeklyWeekday),
		keyWeeklyHour:    strconv.Itoa(sch.WeeklyHour),
	} {
		if err := s.SetSetting(k, v); err != nil {
			return err
		}
	}
	return nil
}

func WeekKey(t time.Time) string {
	y, w := t.ISOWeek()
	return fmt.Sprintf("%d-W%02d", y, w)
}

// DailyDue reports whether today's digest is due at now under the
// schedule timezone and has not been sent for this local date.
func DailyDue(now time.Time, sch Schedule, lastDate string) bool {
	loc, err := sch.Location()
	if err != nil {
		return false
	}
	local := now.In(loc)
	return local.Hour() >= sch.DailyHour && lastDate < local.Format("2006-01-02")
}

// WeeklyDue reports whether this ISO week's summary is due,
// with same-week catch-up when the slot was missed.
func WeeklyDue(now time.Time, sch Schedule, lastKey string) bool {
	loc, err := sch.Location()
	if err != nil {
		return false
	}
	local := now.In(loc)
	wd := int(local.Weekday()) // Sunday=0
	if wd == 0 {
		wd = 7
	}
	target := sch.WeeklyWeekday - 1 // days since Monday: Mon=0
	sinceMonday := wd - 1
	if sinceMonday < target {
		return false
	}
	if sinceMonday == target && local.Hour() < sch.WeeklyHour {
		return false
	}
	return lastKey < WeekKey(local)
}

// LoadDeadmanConfig reads the external watchdog env config. The
// URL contains a secret path token and must only live in the
// operator environment (never the database or logs).
func LoadDeadmanConfig(getenv func(string) string) (rawURL string, intervalMinutes int, err error) {
	rawURL = strings.TrimSpace(getenv("COREVIEW_DEADMAN_URL"))
	if rawURL != "" {
		u, perr := url.Parse(rawURL)
		if perr != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return "", 0, fmt.Errorf("COREVIEW_DEADMAN_URL must be a valid http/https URL")
		}
	}
	intervalMinutes = 60
	if raw := strings.TrimSpace(getenv("COREVIEW_DEADMAN_INTERVAL_MINUTES")); raw != "" {
		n, perr := strconv.Atoi(raw)
		if perr != nil {
			return "", 0, fmt.Errorf("COREVIEW_DEADMAN_INTERVAL_MINUTES: %w", perr)
		}
		if n <= 0 {
			return "", 0, fmt.Errorf("COREVIEW_DEADMAN_INTERVAL_MINUTES must be positive")
		}
		intervalMinutes = n
	}
	return rawURL, intervalMinutes, nil
}
