package notify

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Webhook POSTs each notification as JSON with an HMAC-SHA256
// signature (X-CoreView-Signature: sha256=<hex>) and a stable
// idempotent event ID (the outbox row ID). SSRF guard: private,
// loopback, link-local (incl. cloud metadata), and unspecified
// targets are rejected unless AllowPrivate is explicitly set for
// trusted LAN receivers. DNS names are re-checked at send time;
// IP-pinning against rebinding races is out of scope for v1.
type Webhook struct {
	URL          string
	Secret       string
	AllowPrivate bool
	HTTPClient   interface {
		Do(*http.Request) (*http.Response, error)
	}
	// Resolver is injectable for tests; nil means net.DefaultResolver.
	Resolver interface {
		LookupIP(ctx context.Context, network, host string) ([]net.IP, error)
	}
}

func (w *Webhook) Type() string { return ChannelWebhook }

func (w *Webhook) Validate() error {
	u, err := w.parseURL()
	if err != nil {
		return err
	}
	if strings.TrimSpace(w.Secret) == "" {
		return errors.New("webhook secret is empty (HMAC signing required)")
	}
	if w.AllowPrivate {
		return nil
	}
	// Literal targets are decidable without DNS; names are
	// re-checked at send time (see Send).
	host := u.Hostname()
	if strings.EqualFold(host, "localhost") {
		return errors.New("webhook target localhost blocked (set allow_private for trusted LAN receivers)")
	}
	if ip := net.ParseIP(host); ip != nil && isBlockedIP(ip) {
		return fmt.Errorf("webhook target %s is a blocked private/link-local address", host)
	}
	return nil
}

func (w *Webhook) parseURL() (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(w.URL))
	if err != nil {
		return nil, err
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, errors.New("webhook url must use http or https")
	}
	if u.Hostname() == "" {
		return nil, errors.New("webhook url has no host")
	}
	if u.User != nil {
		return nil, errors.New("webhook url must not contain credentials")
	}
	return u, nil
}

func isBlockedIP(ip net.IP) bool {
	return ip.IsPrivate() || ip.IsLoopback() ||
		ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsUnspecified()
}

func (w *Webhook) checkTarget(ctx context.Context, u *url.URL) error {
	if w.AllowPrivate {
		return nil
	}
	host := u.Hostname()
	if strings.EqualFold(host, "localhost") {
		return errors.New("webhook target localhost blocked")
	}
	if ip := net.ParseIP(host); ip != nil {
		if isBlockedIP(ip) {
			return fmt.Errorf("webhook target %s is a blocked private/link-local address", host)
		}
		return nil
	}
	resolver := w.Resolver
	if resolver == nil {
		resolver = net.DefaultResolver
	}
	ips, err := resolver.LookupIP(ctx, "ip", host)
	if err != nil {
		return fmt.Errorf("webhook host lookup failed: %w", err)
	}
	for _, ip := range ips {
		if isBlockedIP(ip) {
			return fmt.Errorf("webhook host %s resolves to blocked address %s", host, ip)
		}
	}
	return nil
}

type webhookPayload struct {
	ID          string    `json:"id"`
	EventID     string    `json:"event_id"`
	Kind        string    `json:"kind"`
	Severity    string    `json:"severity"`
	Fingerprint string    `json:"fingerprint"`
	IncidentID  string    `json:"incident_id"`
	DeviceID    string    `json:"device_id"`
	Title       string    `json:"title"`
	Body        string    `json:"body"`
	HTML        string    `json:"html,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
}

func (w *Webhook) Test(ctx context.Context) error {
	return w.Send(ctx, Message{ID: "test", Title: "CoreView test notification", Body: "Webhook delivery from CoreView works.", CreatedAt: time.Now().UTC()})
}

func (w *Webhook) Send(ctx context.Context, msg Message) error {
	if err := w.Validate(); err != nil {
		return err
	}
	u, err := w.parseURL()
	if err != nil {
		return err
	}
	if err := w.checkTarget(ctx, u); err != nil {
		return err
	}
	payload, err := json.Marshal(webhookPayload{
		ID: msg.ID, EventID: msg.ID, Kind: msg.Kind, Severity: msg.Severity,
		Fingerprint: msg.Fingerprint, IncidentID: msg.IncidentID,
		DeviceID: msg.DeviceID, Title: msg.Title, Body: msg.Body, HTML: msg.HTML,
		CreatedAt: msg.CreatedAt,
	})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, w.URL, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-CoreView-Event-Id", msg.ID)
	if w.Secret != "" {
		mac := hmac.New(sha256.New, []byte(w.Secret))
		mac.Write(payload)
		req.Header.Set("X-CoreView-Signature", "sha256="+hex.EncodeToString(mac.Sum(nil)))
	}
	client := w.HTTPClient
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("webhook HTTP %d", resp.StatusCode)
	}
	return nil
}
