package report

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"time"

	"coreview/internal/store"
)

var defaultDeadmanClient = &http.Client{
	Timeout: 10 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	},
}

// Scheduler generates due reports into the notification outbox
// and pings the external dead-man watchdog. Clock is injected
// (RunOnce takes now explicitly) so generation is fully testable
// with a fake clock.
type Scheduler struct {
	Store      *store.Store
	BootTime   time.Time
	Now        func() time.Time
	Logger     *slog.Logger
	HTTPClient interface {
		Do(*http.Request) (*http.Response, error)
	}
	DeadmanURL      string
	DeadmanInterval time.Duration
}

func (s *Scheduler) logger() *slog.Logger {
	if s.Logger != nil {
		return s.Logger
	}
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func (s *Scheduler) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

// Ping performs one dead-man watchdog GET. Errors are sanitized:
// transport errors from http.Client embed the full URL (secret
// token included) and must never reach logs or callers verbatim.
func (s *Scheduler) Ping(ctx context.Context, rawURL string) error {
	parsed, err := url.Parse(rawURL)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" || parsed.User != nil {
		return errors.New("dead-man ping url invalid")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, parsed.String(), nil)
	if err != nil {
		return errors.New("dead-man ping request invalid")
	}
	client := s.HTTPClient
	if client == nil {
		client = defaultDeadmanClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return errors.New("dead-man ping request failed")
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("dead-man ping HTTP %d", resp.StatusCode)
	}
	return nil
}

func (s *Scheduler) deadmanDue(now time.Time) (bool, error) {
	if s.DeadmanURL == "" {
		return false, nil
	}
	interval := s.DeadmanInterval
	if interval <= 0 {
		interval = time.Hour
	}
	raw, ok, err := s.Store.GetSetting(keyDeadmanLast)
	if err != nil {
		return false, err
	}
	if !ok {
		return true, nil
	}
	last, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		return true, nil
	}
	return !now.Before(last.Add(interval)), nil
}

// RunOnce processes dead-man ping (when due) and any due reports
// at now. A dead-man failure is returned as err (sanitized) but
// never blocks report generation.
func (s *Scheduler) RunOnce(ctx context.Context, now time.Time) (reportsSent int, pinged bool, err error) {
	now = now.UTC()
	var firstErr error

	due, derr := s.deadmanDue(now)
	if derr != nil {
		firstErr = derr
	} else if due {
		if perr := s.Ping(ctx, s.DeadmanURL); perr != nil {
			s.logger().Error("dead-man ping failed", "error", perr)
			firstErr = perr
		} else {
			if serr := s.Store.SetSetting(keyDeadmanLast, now.Format(time.RFC3339Nano)); serr != nil && firstErr == nil {
				firstErr = serr
			}
			pinged = true
		}
	}

	sch, lerr := LoadSchedule(s.Store)
	if lerr != nil {
		return reportsSent, pinged, firstErrOr(firstErr, lerr)
	}
	if !sch.Enabled {
		return reportsSent, pinged, firstErr
	}
	loc, lerr := sch.Location()
	if lerr != nil {
		return reportsSent, pinged, firstErrOr(firstErr, lerr)
	}
	builder := &Builder{Store: s.Store, BootTime: s.BootTime}
	local := now.In(loc)

	dailyLast, _, gerr := s.Store.GetSetting(keyDailyLastDate)
	if gerr != nil {
		return reportsSent, pinged, firstErrOr(firstErr, gerr)
	}
	if DailyDue(now, sch, dailyLast) {
		rep, berr := builder.BuildDaily(now, loc)
		if berr != nil {
			return reportsSent, pinged, firstErrOr(firstErr, berr)
		}
		if eerr := s.enqueue(rep, "report:"+KindDaily+":"+local.Format("2006-01-02"), now); eerr != nil {
			return reportsSent, pinged, firstErrOr(firstErr, eerr)
		}
		if serr := s.Store.SetSetting(keyDailyLastDate, local.Format("2006-01-02")); serr != nil {
			return reportsSent, pinged, firstErrOr(firstErr, serr)
		}
		reportsSent++
	}

	weeklyLast, _, gerr := s.Store.GetSetting(keyWeeklyLastKey)
	if gerr != nil {
		return reportsSent, pinged, firstErrOr(firstErr, gerr)
	}
	if WeeklyDue(now, sch, weeklyLast) {
		rep, berr := builder.BuildWeekly(now, loc)
		if berr != nil {
			return reportsSent, pinged, firstErrOr(firstErr, berr)
		}
		if eerr := s.enqueue(rep, "report:"+KindWeekly+":"+WeekKey(local), now); eerr != nil {
			return reportsSent, pinged, firstErrOr(firstErr, eerr)
		}
		if serr := s.Store.SetSetting(keyWeeklyLastKey, WeekKey(local)); serr != nil {
			return reportsSent, pinged, firstErrOr(firstErr, serr)
		}
		reportsSent++
	}
	return reportsSent, pinged, firstErr
}

func firstErrOr(a, b error) error {
	if a != nil {
		return a
	}
	return b
}

func (s *Scheduler) enqueue(rep Report, fingerprint string, now time.Time) error {
	_, err := s.Store.EnqueueNotification(store.Notification{
		ID: fingerprint, Kind: store.NotifyReport, Fingerprint: fingerprint,
		Severity: store.SeverityInfo, Title: rep.Title,
		Body: RenderText(rep), HTML: RenderHTML(rep), CreatedAt: now,
	})
	return err
}

// Run consumes due work until ctx is done: one pass immediately,
// then one per minute. Failures are logged (sanitized), never fatal.
func (s *Scheduler) Run(ctx context.Context) {
	run := func() {
		if _, _, err := s.RunOnce(ctx, s.now()); err != nil && ctx.Err() == nil {
			s.logger().Error("report scheduler pass failed", "error", err)
		}
	}
	run()
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			run()
		}
	}
}
