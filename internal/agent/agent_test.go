package agent

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"coreview/internal/collector"
	"coreview/internal/protocol"
	"coreview/internal/server"
	"coreview/internal/store"
)

func TestEnrollAndReportLoop(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "srv.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	srv, err := server.New(server.Config{Store: st, AdminToken: "test-admin-token-0123456789"})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	code := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	if _, _, err := st.CreateEnrollment(protocol.HashSecret(code), time.Minute); err != nil {
		t.Fatal(err)
	}

	dir := filepath.Join(t.TempDir(), "agent")
	client := NewClient(ts.URL)
	info, err := client.Enroll(context.Background(), dir, code, "test-device")
	if err != nil {
		t.Fatal(err)
	}
	if info.DeviceID == "" {
		t.Fatal("empty device id after enroll")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2500*time.Millisecond)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- Run(ctx, client, dir, collector.New(), 1, nil)
	}()

	// Poll the store until the agent has delivered at least 2 reports.
	deadline := time.Now().Add(6 * time.Second)
	for {
		latest, err := st.LatestReport(info.DeviceID)
		if err == nil && latest.Report.Seq >= 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("agent did not deliver >=2 reports (latest err=%v)", err)
		}
		time.Sleep(50 * time.Millisecond)
	}
	if err := <-done; err != nil {
		t.Fatalf("run returned error: %v", err)
	}
}

type staticCollector struct{}

func (staticCollector) Collect() protocol.Report {
	return protocol.Report{BootID: "b1", AgentStartID: "s1", CollectedAt: time.Now()}
}

func TestAgentKeySafetyHTTPGuardsAndSpoolHardening(t *testing.T) {
	// 1) Run without identity.key must fail and never mint a rogue key.
	dir := filepath.Join(t.TempDir(), "agent-nokey")
	if err := ensureDir(dir); err != nil {
		t.Fatal(err)
	}
	infoBytes, _ := json.Marshal(deviceInfo{DeviceID: "d1", Fingerprint: "fp", ServerURL: "http://127.0.0.1:8080"})
	if err := writeSecretFile(filepath.Join(dir, deviceFileName), infoBytes); err != nil {
		t.Fatal(err)
	}
	if err := Run(context.Background(), NewClient("http://127.0.0.1:8080"), dir, staticCollector{}, 1, nil); err == nil {
		t.Fatal("Run succeeded without identity.key")
	}
	if _, err := os.Stat(filepath.Join(dir, keyFileName)); !os.IsNotExist(err) {
		t.Fatalf("Run created rogue identity.key (err=%v)", err)
	}

	// Corrupt/unparseable identity.key must fail loadOrCreateKey without overwriting it.
	badKeyDir := filepath.Join(t.TempDir(), "agent-badkey")
	if err := ensureDir(badKeyDir); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(badKeyDir, keyFileName), []byte("corrupt-key-data"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := loadOrCreateKey(badKeyDir); err == nil {
		t.Fatal("loadOrCreateKey overwrote corrupt key file")
	}
	raw, _ := os.ReadFile(filepath.Join(badKeyDir, keyFileName))
	if string(raw) != "corrupt-key-data" {
		t.Fatalf("corrupt key file modified: %q", string(raw))
	}

	// 2) Off-loopback plaintext HTTP rejected unless AllowPlaintextHTTP=true.
	offClient := NewClient("http://example.com:8080")
	if err := offClient.validateServerURL(); err == nil {
		t.Fatal("off-loopback plaintext HTTP allowed by default")
	}
	offClient.AllowPlaintextHTTP = true
	if err := offClient.validateServerURL(); err != nil {
		t.Fatalf("explicit plaintext HTTP failed: %v", err)
	}

	// 3) Redirect refusal and trimmed Enroll + poison-pill 400 drop in flushSpool.
	var seqSeen []uint64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/redirect":
			http.Redirect(w, r, "http://127.0.0.1/target", http.StatusFound)
		case "/api/v1/enroll":
			var req protocol.EnrollRequest
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			if req.Code != "trimmed-code" || req.DeviceName != "trimmed-name" {
				t.Fatalf("untrimmed enroll request: %+v", req)
			}
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(protocol.EnrollResponse{DeviceID: "dev-1", Fingerprint: "fp-1", IntervalSeconds: 1})
		case "/api/v1/ingest":
			var rep protocol.Report
			if err := json.NewDecoder(r.Body).Decode(&rep); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			if rep.Seq == 1 {
				w.WriteHeader(http.StatusBadRequest) // poison pill
				return
			}
			seqSeen = append(seqSeen, rep.Seq)
			_ = json.NewEncoder(w).Encode(protocol.Ack{Accepted: true, IntervalSeconds: 2})
		}
	}))
	defer srv.Close()

	redirClient := NewClient(srv.URL)
	if _, err := redirClient.HTTP.Get(srv.URL + "/redirect"); err != nil {
		t.Fatal(err)
	} else {
		// CheckRedirect returns ErrUseLastResponse so status stays 302 rather than following redirect.
		resp, _ := redirClient.HTTP.Get(srv.URL + "/redirect")
		if resp != nil {
			resp.Body.Close()
			if resp.StatusCode != http.StatusFound {
				t.Fatalf("redirect status = %d, want 302", resp.StatusCode)
			}
		}
	}

	enrollDir := filepath.Join(t.TempDir(), "enroll-trim")
	if _, err := redirClient.Enroll(context.Background(), enrollDir, "  trimmed-code \n", " trimmed-name "); err != nil {
		t.Fatalf("trimmed enroll failed: %v", err)
	}
	_, priv, err := loadKey(enrollDir)
	if err != nil {
		t.Fatal(err)
	}

	spoolPath := filepath.Join(enrollDir, spoolFileName)
	for _, s := range []uint64{1, 2, 3} {
		if err := appendSpool(spoolPath, protocol.Report{BootID: "b", AgentStartID: "s", Seq: s, CollectedAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	ack, flushed, more, ferr := flushSpool(context.Background(), redirClient, priv, "dev-1", spoolPath)
	if ferr != nil || !flushed || more || ack.IntervalSeconds != 2 {
		t.Fatalf("flushSpool = (ack=%+v flushed=%v more=%v ferr=%v)", ack, flushed, more, ferr)
	}
	if !strings.EqualFold(strings.Join([]string{string(rune('0' + seqSeen[0])), string(rune('0' + seqSeen[1]))}, ","), "2,3") || len(seqSeen) != 2 {
		t.Fatalf("seqSeen after poison drop = %v, want [2 3]", seqSeen)
	}
	if _, err := os.Stat(spoolPath); !os.IsNotExist(err) {
		t.Fatalf("spool file still present after full drain: err=%v", err)
	}
	if clampInterval(999999) != protocol.MaxIntervalSeconds || clampInterval(0) != 0 {
		t.Fatalf("clampInterval broken")
	}
	_ = ed25519.PrivateKeySize
}
