// Package notify delivers persisted outbox notifications (#10)
// through modular channels: Telegram, SMTP relay, and webhook.
//
// Policy (what fires, when repeats are due, what is suppressed)
// lives in the alert engine; this package only transports.
// Channel secrets come from the environment at startup and are
// never stored in the database or logged.
package notify

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"coreview/internal/store"
)

// Channel type names, also used as health/delivery keys.
const (
	ChannelTelegram = "telegram"
	ChannelSMTP     = "smtp"
	ChannelWebhook  = "webhook"
)

// Message is the transport-neutral unit a Channel sends. ID is the
// stable outbox row ID and doubles as the idempotent event ID
// receivers (webhooks especially) can dedupe on.
type Message struct {
	ID          string
	IncidentID  string
	DeviceID    string
	Kind        string
	Fingerprint string
	Severity    string
	Title       string
	Body        string
	HTML        string // optional alternative part (reports)
	CreatedAt   time.Time
}

// Text renders the plain-text form used by chat/mail channels.
func (m Message) Text() string {
	if m.Body == "" {
		return m.Title
	}
	return m.Title + "\n" + m.Body
}

func MessageFromNotification(n store.Notification) Message {
	return Message{
		ID: n.ID, IncidentID: n.IncidentID, DeviceID: n.DeviceID,
		Kind: n.Kind, Fingerprint: n.Fingerprint, Severity: n.Severity,
		Title: n.Title, Body: n.Body, HTML: n.HTML, CreatedAt: n.CreatedAt,
	}
}

// Channel is one delivery transport. Test sends a real probe
// message so operators can verify credentials end-to-end (G4).
type Channel interface {
	Type() string
	Validate() error
	Test(ctx context.Context) error
	Send(ctx context.Context, msg Message) error
}

// RateLimitedError carries a provider retry-after hint (Telegram
// 429) so the dispatcher can schedule at least that delay.
type RateLimitedError struct {
	RetryAfter time.Duration
	Err        error
}

func (e *RateLimitedError) Error() string { return e.Err.Error() }
func (e *RateLimitedError) Unwrap() error { return e.Err }

// Registry is the set of configured channels indexed by type.
type Registry struct {
	channels map[string]Channel
	order    []string
}

func NewRegistry(channels ...Channel) *Registry {
	r := &Registry{channels: map[string]Channel{}}
	for _, ch := range channels {
		if ch == nil {
			continue
		}
		if _, dup := r.channels[ch.Type()]; dup {
			continue
		}
		r.channels[ch.Type()] = ch
		r.order = append(r.order, ch.Type())
	}
	return r
}

func (r *Registry) Get(typ string) (Channel, bool) {
	if r == nil {
		return nil, false
	}
	ch, ok := r.channels[typ]
	return ch, ok
}

func (r *Registry) Types() []string {
	if r == nil {
		return nil
	}
	out := make([]string, len(r.order))
	copy(out, r.order)
	return out
}

func (r *Registry) List() []Channel {
	if r == nil {
		return nil
	}
	out := make([]Channel, 0, len(r.order))
	for _, typ := range r.order {
		out = append(out, r.channels[typ])
	}
	return out
}

func (r *Registry) Validate() error {
	if r == nil {
		return nil
	}
	for _, ch := range r.List() {
		if err := ch.Validate(); err != nil {
			return fmt.Errorf("channel %s: %w", ch.Type(), err)
		}
	}
	return nil
}

var errNoChannels = errors.New("notify: no channels configured")

// backoffForPass computes the retry delay after a failed pass:
// exponential from base, capped, honoring provider retry-after,
// with ±20% jitter. attempts is the pass count before this failure.
func backoffForPass(attempts int, retryAfter, base, max time.Duration) time.Duration {
	d := base
	for i := 0; i < attempts && i < 16; i++ {
		d *= 2
		if d >= max {
			d = max
			break
		}
	}
	if retryAfter > d {
		d = retryAfter
	}
	if d > max && retryAfter <= max {
		d = max
	}
	if d > time.Hour {
		d = time.Hour
	}
	jitter := time.Duration(float64(d) * (0.8 + 0.4*randFloat()))
	if jitter < time.Second {
		jitter = time.Second
	}
	if retryAfter > jitter {
		jitter = retryAfter
	}
	if jitter > time.Hour && retryAfter <= time.Hour {
		jitter = time.Hour
	}
	return jitter
}

func joinErrors(parts []string) string {
	return strings.Join(parts, "; ")
}
