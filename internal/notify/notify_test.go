package notify

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"coreview/internal/store"
)

type fakeChannel struct {
	typ       string
	sends     []Message
	failFirst int
	err       error
}

func (f *fakeChannel) Type() string    { return f.typ }
func (f *fakeChannel) Validate() error { return nil }
func (f *fakeChannel) Test(ctx context.Context) error {
	return f.Send(ctx, Message{ID: "test", Title: "test"})
}
func (f *fakeChannel) Send(ctx context.Context, msg Message) error {
	f.sends = append(f.sends, msg)
	if len(f.sends) <= f.failFirst {
		if f.err != nil {
			return f.err
		}
		return errors.New("temporary failure")
	}
	return nil
}

func openTestStore(t *testing.T) *store.Store {
	t.Helper()
	s, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func enqueueTest(t *testing.T, s *store.Store, at time.Time) store.Notification {
	t.Helper()
	n := store.Notification{Kind: store.NotifyFired, Fingerprint: "fp|dev|contact",
		Severity: store.SeverityCritical, Title: "[CRITICAL] x firing on srv",
		Body: "silent", CreatedAt: at}
	if _, err := s.EnqueueNotification(n); err != nil {
		t.Fatal(err)
	}
	pending, err := s.ListPendingNotifications(at, 10)
	if err != nil || len(pending) != 1 {
		t.Fatalf("pending = %+v, %v", pending, err)
	}
	return pending[0]
}

func TestDispatcherPartialFailureAndRestartRecovery(t *testing.T) {
	s := openTestStore(t)
	base := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)
	row := enqueueTest(t, s, base)
	now := base
	ok := &fakeChannel{typ: ChannelTelegram}
	flaky := &fakeChannel{typ: ChannelWebhook, failFirst: 1}
	d := &Dispatcher{Store: s, Channels: []Channel{ok, flaky},
		Now: func() time.Time { return now }}

	sent, err := d.RunOnce(context.Background())
	if err != nil || sent != 0 {
		t.Fatalf("first pass sent=%d err=%v, want partial 0", sent, err)
	}
	if len(ok.sends) != 1 || len(flaky.sends) != 1 {
		t.Fatalf("sends ok=%d flaky=%d", len(ok.sends), len(flaky.sends))
	}
	got, _ := s.GetNotification(row.ID)
	if got.Status != store.OutboxPending {
		t.Fatalf("row status after partial = %q, want pending", got.Status)
	}

	// Restart: a fresh dispatcher over the same store must not
	// re-send to telegram, only retry webhook past its backoff.
	now = base.Add(10 * time.Minute)
	d2 := &Dispatcher{Store: s, Channels: []Channel{ok, flaky},
		Now: func() time.Time { return now }}
	sent, err = d2.RunOnce(context.Background())
	if err != nil || sent != 1 {
		t.Fatalf("restart pass sent=%d err=%v, want 1", sent, err)
	}
	if len(ok.sends) != 1 {
		t.Fatalf("telegram re-sent after restart: sends=%d, want 1", len(ok.sends))
	}
	if len(flaky.sends) != 2 {
		t.Fatalf("webhook sends=%d, want retry to 2", len(flaky.sends))
	}
	got, _ = s.GetNotification(row.ID)
	if got.Status != store.OutboxSent || got.SentAt == nil {
		t.Fatalf("row after recovery = %+v", got)
	}
	health, _ := s.ListChannelHealth()
	if len(health) != 2 {
		t.Fatalf("health = %+v, want both channels recorded", health)
	}
}

func TestDispatcherBackoffGatesRetry(t *testing.T) {
	s := openTestStore(t)
	base := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)
	row := enqueueTest(t, s, base)
	now := base
	always := &fakeChannel{typ: ChannelTelegram, failFirst: 100}
	d := &Dispatcher{Store: s, Channels: []Channel{always},
		Now: func() time.Time { return now }}
	if _, err := d.RunOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	got, _ := s.GetNotification(row.ID)
	if got.Attempts != 1 || got.NextAttemptAt == nil {
		t.Fatalf("after failure = %+v", got)
	}
	delay := got.NextAttemptAt.Sub(base)
	if delay < 20*time.Second || delay > 40*time.Second {
		t.Fatalf("first backoff = %v, want ~30s (±20%% jitter)", delay)
	}
	// Not yet due: no new attempt.
	if _, err := d.RunOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(always.sends) != 1 {
		t.Fatalf("retry before due happened: sends=%d", len(always.sends))
	}
	now = base.Add(10 * time.Minute)
	if _, err := d.RunOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	got, _ = s.GetNotification(row.ID)
	if got.Attempts != 2 || len(always.sends) != 2 {
		t.Fatalf("after due retry attempts=%d sends=%d", got.Attempts, len(always.sends))
	}
}

func TestDispatcherRetryAfterFloorMaxAttemptsAndCancel(t *testing.T) {
	// RetryAfter floor must hold even under -20% jitter.
	for i := 0; i < 50; i++ {
		if d := backoffForPass(0, 45*time.Second, 5*time.Second, 15*time.Minute); d < 45*time.Second {
			t.Fatalf("backoff = %v, dropped below RetryAfter 45s", d)
		}
	}

	s := openTestStore(t)
	base := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)
	row := enqueueTest(t, s, base)
	now := base

	// Shutdown cancellation must not increment attempts or record failure.
	cancelCh := &fakeChannel{typ: ChannelTelegram, failFirst: 100}
	d := &Dispatcher{
		Store: s, Channels: []Channel{cancelCh}, Now: func() time.Time { return now },
		BaseBackoff: time.Second, MaxAttempts: 2,
	}
	cctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := d.RunOnce(cctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled RunOnce err = %v, want Canceled", err)
	}
	got, _ := s.GetNotification(row.ID)
	if got.Attempts != 0 || got.Status != store.OutboxPending {
		t.Fatalf("cancelled RunOnce mutated row: %+v", got)
	}

	// Exhaust MaxAttempts=2 -> permanently failed, stops retrying.
	if _, err := d.RunOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	now = now.Add(time.Minute)
	if _, err := d.RunOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	got, _ = s.GetNotification(row.ID)
	if got.Status != store.OutboxFailed || got.Attempts != 2 || got.NextAttemptAt != nil {
		t.Fatalf("max attempts row = %+v, want OutboxFailed", got)
	}
}
