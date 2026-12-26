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
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"
)

var specialBlockedPrefixes = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"),   // RFC 6598 CGNAT / Tailscale / cloud metadata
	netip.MustParsePrefix("192.0.0.0/24"),    // IETF protocol assignments
	netip.MustParsePrefix("198.18.0.0/15"),   // benchmarking
	netip.MustParsePrefix("240.0.0.0/4"),     // reserved
	netip.MustParsePrefix("255.255.255.255/32"),
	netip.MustParsePrefix("64:ff9b::/96"),    // NAT64
	netip.MustParsePrefix("100::/64"),        // discard-only
}

// Webhook POSTs each notification as JSON with an HMAC-SHA256
// signature (X-CoreView-Signature: sha256=<hex>) and a stable
// idempotent event ID (the outbox row ID). SSRF guard: non-global
// targets are rejected unless AllowPrivate is explicitly set for
// trusted LAN receivers. When using the default HTTP client, DNS is
// resolved, validated, and dialed directly to prevent rebinding, and
// redirects are refused.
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
	host := u.Hostname()
	if strings.EqualFold(host, "localhost") {
		return errors.New("webhook target localhost blocked (set allow_private for trusted LAN receivers)")
	}
	if ip := net.ParseIP(host); ip != nil && isBlockedIP(ip) {
		return fmt.Errorf("webhook target %s is a blocked non-public address", host)
	}
	return nil
}

func (w *Webhook) parseURL() (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(w.URL))
	if err != nil {
		return nil, redactURLError("webhook", err)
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
	addr, ok := netip.AddrFromSlice(ip)
	if !ok {
		return true
	}
	addr = addr.Unmap()
	if !addr.IsGlobalUnicast() || addr.IsPrivate() || addr.IsLoopback() ||
		addr.IsLinkLocalUnicast() || addr.IsLinkLocalMulticast() ||
		addr.IsMulticast() || addr.IsUnspecified() {
		return true
	}
	for _, pfx := range specialBlockedPrefixes {
		if pfx.Contains(addr) {
			return true
		}
	}
	return false
}

func (w *Webhook) resolveCheckedIPs(ctx context.Context, host string) ([]net.IP, error) {
	if strings.EqualFold(host, "localhost") {
		return nil, errors.New("webhook target localhost blocked")
	}
	if ip := net.ParseIP(host); ip != nil {
		if isBlockedIP(ip) {
			return nil, fmt.Errorf("webhook target %s is a blocked non-public address", host)
		}
		return []net.IP{ip}, nil
	}
	resolver := w.Resolver
	if resolver == nil {
		resolver = net.DefaultResolver
	}
	ips, err := resolver.LookupIP(ctx, "ip", host)
	if err != nil {
		return nil, fmt.Errorf("webhook host lookup failed: %w", err)
	}
	if len(ips) == 0 {
		return nil, errors.New("webhook host lookup returned no addresses")
	}
	for _, ip := range ips {
		if isBlockedIP(ip) {
			return nil, fmt.Errorf("webhook host %s resolves to blocked address %s", host, ip)
		}
	}
	return ips, nil
}

func (w *Webhook) checkTarget(ctx context.Context, u *url.URL) error {
	if w.AllowPrivate {
		return nil
	}
	_, err := w.resolveCheckedIPs(ctx, u.Hostname())
	return err
}

func (w *Webhook) pinnedHTTPClient() *http.Client {
	dialer := &net.Dialer{Timeout: 10 * time.Second}
	tr := &http.Transport{
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			if w.AllowPrivate {
				return dialer.DialContext(ctx, network, addr)
			}
			ips, err := w.resolveCheckedIPs(ctx, host)
			if err != nil {
				return nil, err
			}
			var lastErr error
			for _, ip := range ips {
				conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
				if err == nil {
					return conn, nil
				}
				lastErr = err
			}
			return nil, lastErr
		},
	}
	return &http.Client{
		Transport: tr,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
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
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), bytes.NewReader(payload))
	if err != nil {
		return redactURLError("webhook", err)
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
		pc := w.pinnedHTTPClient()
		defer pc.CloseIdleConnections()
		client = pc
	}
	resp, err := client.Do(req)
	if err != nil {
		return redactURLError("webhook", err)
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("webhook HTTP %d", resp.StatusCode)
	}
	return nil
}
