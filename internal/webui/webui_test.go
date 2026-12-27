package webui

import (
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHandlerRoutesAndHeaders(t *testing.T) {
	h := Handler()

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET / status = %d, want 200", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "text/html") {
		t.Fatalf("GET / Content-Type = %q", ct)
	}
	if csp := rec.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "script-src 'self'") {
		t.Fatalf("GET / CSP = %q", csp)
	}
	if !strings.Contains(rec.Body.String(), "CoreView") {
		t.Fatal("GET / body missing CoreView")
	}

	req = httptest.NewRequest(http.MethodGet, "/styles/tokens.css", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Header().Get("Content-Type"), "text/css") {
		t.Fatalf("GET /styles/tokens.css status=%d ct=%q", rec.Code, rec.Header().Get("Content-Type"))
	}

	req = httptest.NewRequest(http.MethodGet, "/favicon.png", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Header().Get("Content-Type"), "image/png") {
		t.Fatalf("GET /favicon.png status=%d ct=%q, want 200 image/png", rec.Code, rec.Header().Get("Content-Type"))
	}

	req = httptest.NewRequest(http.MethodGet, "/js/main.js", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /js/main.js status=%d", rec.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "/js/components/widgets.js", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /js/components/widgets.js status=%d", rec.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "/api/v1/does-not-exist", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("GET /api/v1/does-not-exist status=%d, want 404", rec.Code)
	}
	if !strings.Contains(rec.Header().Get("Content-Type"), "application/json") {
		t.Fatalf("unknown /api/ Content-Type = %q", rec.Header().Get("Content-Type"))
	}
	if csp := rec.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "script-src 'self'") {
		t.Fatalf("unknown /api/ CSP = %q", csp)
	}
}

func TestHandlerRejectsDirectoryListings(t *testing.T) {
	h := Handler()
	for _, p := range []string{"/js/", "/styles/", "/js", "/styles/components"} {
		req := httptest.NewRequest(http.MethodGet, p, nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		// /js and /styles (no trailing slash) may 404 directly; directory
		// paths must never return a listing.
		if rec.Code != http.StatusNotFound {
			t.Fatalf("GET %s = %d, want 404 (no directory listing)", p, rec.Code)
		}
		if strings.Contains(rec.Body.String(), "main.js") || strings.Contains(rec.Body.String(), "tokens.css") {
			t.Fatalf("GET %s leaked a directory listing", p)
		}
	}
}

func TestHandlerCSPOnMethodNotAllowedAndStyle(t *testing.T) {
	h := Handler()

	req := httptest.NewRequest(http.MethodPost, "/", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST / = %d, want 405", rec.Code)
	}
	if csp := rec.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "script-src 'self'") {
		t.Fatalf("405 CSP = %q", csp)
	}

	req = httptest.NewRequest(http.MethodGet, "/", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	csp := rec.Header().Get("Content-Security-Policy")
	if !strings.Contains(csp, "style-src-attr 'unsafe-inline'") {
		t.Fatalf("CSP missing style-src-attr: %q", csp)
	}
	if strings.Contains(csp, "style-src 'self' 'unsafe-inline'") {
		t.Fatalf("CSP style-src still allows injected style elements: %q", csp)
	}
}

// The QR encoder once wrote format bits LSB-first and skipped
// alignment patterns centered on timing lines, producing codes no
// scanner could read. Pin the two corrected constructs; the encoder
// output itself was verified decodable with zbarimg.
func TestQREncoderFormatAndAlignment(t *testing.T) {
	raw, err := fs.ReadFile(staticFS, "static/js/qr.js")
	if err != nil {
		t.Fatalf("read qr.js: %v", err)
	}
	src := string(raw)
	if !strings.Contains(src, "(bits >> (14 - i)) & 1") {
		t.Fatal("qr.js format bits must be written MSB-first (14 - i)")
	}
	if strings.Contains(src, "if (fn[r0][c0]) continue") {
		t.Fatal("qr.js must not skip alignment patterns centered on timing lines")
	}
	if !strings.Contains(src, "lastCenter") {
		t.Fatal("qr.js alignment skip must be limited to finder corners")
	}
}
