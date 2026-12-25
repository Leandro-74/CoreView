package notify

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type fakeResolver struct{ ip net.IP }

func (f fakeResolver) LookupIP(ctx context.Context, network, host string) ([]net.IP, error) {
	return []net.IP{f.ip}, nil
}

func TestWebhookHMACAndEventID(t *testing.T) {
	var gotBody []byte
	var gotSig, gotEvent string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotBody, _ = io.ReadAll(r.Body)
		gotSig = r.Header.Get("X-CoreView-Signature")
		gotEvent = r.Header.Get("X-CoreView-Event-Id")
		w.WriteHeader(http.StatusAccepted)
	}))
	defer ts.Close()
	wh := &Webhook{URL: ts.URL, Secret: "s3cr3t", AllowPrivate: true}
	msg := Message{ID: "evt-42", Kind: "fired", Severity: "critical",
		Title: "T", Body: "B", CreatedAt: time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)}
	if err := wh.Send(context.Background(), msg); err != nil {
		t.Fatal(err)
	}
	mac := hmac.New(sha256.New, []byte("s3cr3t"))
	mac.Write(gotBody)
	want := "sha256=" + hex.EncodeToString(mac.Sum(nil))
	if gotSig != want {
		t.Fatalf("signature = %q, want %q", gotSig, want)
	}
	if gotEvent != "evt-42" || !strings.Contains(string(gotBody), `"event_id":"evt-42"`) {
		t.Fatalf("event id header=%q body=%s", gotEvent, gotBody)
	}
}

func TestWebhookSSRFRejection(t *testing.T) {
	metadata := &Webhook{URL: "http://169.254.169.254/latest/meta-data", Secret: "s"}
	if err := metadata.Validate(); err == nil {
		t.Fatal("link-local metadata target validated")
	}
	loopback := &Webhook{URL: "http://127.0.0.1:8080/hook", Secret: "s"}
	if err := loopback.Validate(); err == nil {
		t.Fatal("loopback target validated")
	}
	evil := &Webhook{
		URL: "https://evil.example/hook", Secret: "s",
		Resolver: fakeResolver{ip: net.ParseIP("10.1.2.3")},
	}
	if err := evil.Validate(); err != nil {
		t.Fatalf("public hostname rejected at validate (DNS check is send-time): %v", err)
	}
	if err := evil.Send(context.Background(), Message{ID: "x", Title: "t"}); err == nil ||
		!strings.Contains(err.Error(), "blocked") {
		t.Fatalf("dns-private send err = %v, want blocked", err)
	}
	// Explicit opt-in admits the same literal target.
	trusted := &Webhook{URL: "http://127.0.0.1:9/hook", Secret: "s", AllowPrivate: true}
	if err := trusted.Validate(); err != nil {
		t.Fatalf("allow_private target rejected: %v", err)
	}
	noSecret := &Webhook{URL: "https://hooks.example.com/x"}
	if err := noSecret.Validate(); err == nil {
		t.Fatal("unsigned webhook validated")
	}
}

func TestWebhookPayloadIncludesHTML(t *testing.T) {
	var decoded webhookPayload
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, &decoded)
		w.WriteHeader(http.StatusOK)
	}))
	defer ts.Close()
	wh := &Webhook{URL: ts.URL, Secret: "s3cr3t", AllowPrivate: true}
	msg := Message{ID: "evt-html", Kind: "report", Severity: "info",
		Title: "digest", Body: "plain", HTML: "<p>html</p>",
		CreatedAt: time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)}
	if err := wh.Send(context.Background(), msg); err != nil {
		t.Fatal(err)
	}
	if decoded.HTML != "<p>html</p>" || decoded.Body != "plain" || decoded.Kind != "report" {
		t.Fatalf("payload = %+v", decoded)
	}
}
