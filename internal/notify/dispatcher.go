package notify

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"time"

	"coreview/internal/store"
)

func randFloat() float64 { return rand.Float64() }

const (
	defaultBatchSize    = 50
	defaultSendTimeout  = 10 * time.Second
	defaultBaseBackoff  = 30 * time.Second
	defaultMaxBackoff   = 15 * time.Minute
	defaultRunInterval  = 15 * time.Second
	defaultMaxAttempts  = 12
)

// Dispatcher fans pending outbox rows out to every configured
// channel. Per-channel outcomes persist in outbox_deliveries, so
// a restart (or a partially failing pass) never re-sends to a
// channel that already succeeded for that row.
type Dispatcher struct {
	Store       *store.Store
	Channels    []Channel
	Logger      *slog.Logger
	Now         func() time.Time
	BatchSize   int
	SendTimeout time.Duration
	BaseBackoff time.Duration
	MaxBackoff  time.Duration
	MaxAttempts int
}

func (d *Dispatcher) now() time.Time {
	if d.Now != nil {
		return d.Now().UTC()
	}
	return time.Now().UTC()
}

func (d *Dispatcher) logger() *slog.Logger {
	if d.Logger != nil {
		return d.Logger
	}
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

// RunOnce processes one batch of due pending rows and returns how
// many rows became fully delivered (all channels succeeded, or
// no channels are configured — those stay pending untouched).
func (d *Dispatcher) RunOnce(ctx context.Context) (int, error) {
	if len(d.Channels) == 0 {
		return 0, nil
	}
	batch := d.BatchSize
	if batch <= 0 {
		batch = defaultBatchSize
	}
	timeout := d.SendTimeout
	if timeout <= 0 {
		timeout = defaultSendTimeout
	}
	base := d.BaseBackoff
	if base <= 0 {
		base = defaultBaseBackoff
	}
	maxBackoff := d.MaxBackoff
	if maxBackoff <= 0 {
		maxBackoff = defaultMaxBackoff
	}
	maxAttempts := d.MaxAttempts
	if maxAttempts <= 0 {
		maxAttempts = defaultMaxAttempts
	}
	now := d.now()
	rows, err := d.Store.ListPendingNotifications(now, batch)
	if err != nil {
		return 0, err
	}
	sent := 0
	for _, row := range rows {
		if ctx.Err() != nil {
			return sent, ctx.Err()
		}
		msg := MessageFromNotification(row)
		deliveries, err := d.Store.ListDeliveries(row.ID)
		if err != nil {
			return sent, err
		}
		done := map[string]bool{}
		for _, del := range deliveries {
			if del.Status == store.DeliverySent {
				done[del.Channel] = true
			}
		}
		allOK := true
		var failParts []string
		var retryAfter time.Duration
		for _, ch := range d.Channels {
			typ := ch.Type()
			if done[typ] {
				continue
			}
			sendCtx, cancel := context.WithTimeout(ctx, timeout)
			sendErr := ch.Send(sendCtx, msg)
			cancel()
			if sendErr != nil && ctx.Err() != nil {
				return sent, ctx.Err()
			}
			at := d.now()
			if sendErr == nil {
				if err := d.Store.RecordDeliverySuccess(row.ID, typ, at); err != nil {
					return sent, err
				}
				if err := d.Store.RecordChannelSuccess(typ, at); err != nil {
					return sent, err
				}
				continue
			}
			allOK = false
			failParts = append(failParts, fmt.Sprintf("%s: %v", typ, sendErr))
			var rl *RateLimitedError
			if errors.As(sendErr, &rl) && rl.RetryAfter > retryAfter {
				retryAfter = rl.RetryAfter
			}
			if err := d.Store.RecordDeliveryFailure(row.ID, typ, sendErr.Error(), at); err != nil {
				return sent, err
			}
			if err := d.Store.RecordChannelError(typ, sendErr.Error(), at); err != nil {
				return sent, err
			}
		}
		if allOK {
			if err := d.Store.MarkNotificationSent(row.ID, d.now()); err != nil {
				return sent, err
			}
			sent++
			continue
		}
		if row.Attempts+1 >= maxAttempts {
			if err := d.Store.MarkNotificationPermanentFailure(row.ID, joinErrors(failParts), d.now()); err != nil {
				return sent, err
			}
			continue
		}
		next := d.now().Add(backoffForPass(row.Attempts, retryAfter, base, maxBackoff))
		if err := d.Store.MarkNotificationFailed(row.ID, joinErrors(failParts), next); err != nil {
			return sent, err
		}
	}
	return sent, nil
}

// Run consumes the outbox until ctx is done: one pass immediately,
// then one per interval. Errors are logged, never fatal.
func (d *Dispatcher) Run(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		interval = defaultRunInterval
	}
	run := func() {
		if _, err := d.RunOnce(ctx); err != nil && ctx.Err() == nil {
			d.logger().Error("notify dispatch failed", "error", err)
		}
	}
	run()
	ticker := time.NewTicker(interval)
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
