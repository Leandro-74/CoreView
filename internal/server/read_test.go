package server

import (
	"bytes"
	"crypto/ed25519"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"coreview/internal/protocol"
	"coreview/internal/store"
)

func setupWithClock(t *testing.T, nowFn func() time.Time) (*Server, *httptest.Server, *store.Store) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	srv, err := New(Config{Store: st, AdminToken: testAdminToken, Now: nowFn})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return srv, ts, st
}

func getJSON(t *testing.T, ts *httptest.Server, path string, out any) int {
	t.Helper()
	resp := adminDo(t, ts, http.MethodGet, path, nil)
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusOK {
		if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
			t.Fatal(err)
		}
	}
	return resp.StatusCode
}

func TestReadAPIStateReportsTimeline(t *testing.T) {
	now := time.Now().UTC()
	_, ts, _ := setupWithClock(t, func() time.Time { return now })
	code := createCode(t, ts)
	deviceID, priv, _ := enrollAgent(t, ts, code, "laptop")

	cpu := 42.0
	cpuTemp := 61.5
	cpuPower := 34.2
	cpuFreq := 3800.0
	gpuUtil := 50.0
	rep := protocol.Report{
		BootID: "boot-1", AgentStartID: "start-1", Seq: 1,
		CollectedAt: now, UptimeSecs: 100, CPUPercent: &cpu,
		CPUPerCorePercent: []float64{40, 44}, CPUTempC: &cpuTemp,
		CPUPowerW: &cpuPower, CPUFreqMHz: &cpuFreq,
		GPUs: []protocol.GPUStats{{Index: 0, Name: "RX 7800 XT", Vendor: "amd", UtilPercent: &gpuUtil}},
	}
	resp := ingest(t, ts, deviceID, priv, rep)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("ingest status = %d", resp.StatusCode)
	}
	resp.Body.Close()

	var list []deviceStateView
	if status := getJSON(t, ts, "/api/v1/devices", &list); status != http.StatusOK {
		t.Fatalf("list status = %d", status)
	}
	if len(list) != 1 || list[0].ContactState != store.ContactOnline ||
		list[0].DeviceClass != store.DeviceClassNotebookDesktop ||
		list[0].LastSeenAt == nil || list[0].Thresholds.LateAfterSeconds != 60 {
		t.Fatalf("list = %+v", list)
	}

	var detail deviceStateView
	if status := getJSON(t, ts, "/api/v1/devices/"+deviceID, &detail); status != http.StatusOK {
		t.Fatalf("detail status = %d", status)
	}
	if detail.LatestReport == nil || detail.LatestReport.Seq != 1 ||
		detail.LatestReport.CPUPercent == nil || *detail.LatestReport.CPUPercent != 42 ||
		len(detail.LatestReport.CPUPerCorePercent) != 2 ||
		detail.LatestReport.CPUTempC == nil || *detail.LatestReport.CPUTempC != 61.5 ||
		len(detail.LatestReport.GPUs) != 1 || detail.LatestReport.GPUs[0].Name != "RX 7800 XT" {
		t.Fatalf("detail latest = %+v", detail.LatestReport)
	}

	var reports []reportView
	if status := getJSON(t, ts, "/api/v1/devices/"+deviceID+"/reports?order=asc&limit=10", &reports); status != http.StatusOK {
		t.Fatalf("reports status = %d", status)
	}
	if len(reports) != 1 || reports[0].Seq != 1 || reports[0].IngestedAt.IsZero() {
		t.Fatalf("reports = %+v", reports)
	}

	var timeline []eventView
	if status := getJSON(t, ts, "/api/v1/devices/"+deviceID+"/timeline", &timeline); status != http.StatusOK {
		t.Fatalf("timeline status = %d", status)
	}
	if len(timeline) == 0 || timeline[0].Type != "device_seen" {
		t.Fatalf("timeline = %+v", timeline)
	}

	// Advance the clock past the notebook unresponsive floor (3 min).
	now = now.Add(10 * time.Minute)
	if status := getJSON(t, ts, "/api/v1/devices/"+deviceID, &detail); status != http.StatusOK {
		t.Fatalf("detail after advance status = %d", status)
	}
	if detail.ContactState != store.ContactUnresponsive || detail.Cause != store.CauseUnknown {
		t.Fatalf("advanced detail = %+v", detail)
	}
	list = nil
	getJSON(t, ts, "/api/v1/devices?state=unresponsive", &list)
	if len(list) != 1 {
		t.Fatalf("state filter unresponsive = %+v", list)
	}
	list = nil
	getJSON(t, ts, "/api/v1/devices?state=online", &list)
	if len(list) != 0 {
		t.Fatalf("state filter online = %+v", list)
	}
	if status := getJSON(t, ts, "/api/v1/devices?state=bogus", &list); status != http.StatusBadRequest {
		t.Fatalf("bogus state status = %d, want 400", status)
	}
	if status := getJSON(t, ts, "/api/v1/devices/nope", &detail); status != http.StatusNotFound {
		t.Fatalf("unknown device status = %d, want 404", status)
	}
	if status := getJSON(t, ts, "/api/v1/devices/"+deviceID+"/reports?since=banana", &reports); status != http.StatusBadRequest {
		t.Fatalf("bad since status = %d, want 400", status)
	}
}

func TestIngestDuplicateAndRejectedEvents(t *testing.T) {
	now := time.Now().UTC()
	_, ts, _ := setupWithClock(t, func() time.Time { return now })
	code := createCode(t, ts)
	deviceID, priv, _ := enrollAgent(t, ts, code, "laptop")
	rep := protocol.Report{BootID: "boot-1", AgentStartID: "start-1", Seq: 1,
		CollectedAt: now, UptimeSecs: 100}

	resp := ingest(t, ts, deviceID, priv, rep)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("first ingest = %d", resp.StatusCode)
	}
	resp.Body.Close()
	resp = ingest(t, ts, deviceID, priv, rep) // duplicate tuple
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("duplicate ingest = %d", resp.StatusCode)
	}
	resp.Body.Close()

	// Bad signature from a different key.
	_, otherPriv, _ := ed25519.GenerateKey(nil)
	body, _ := json.Marshal(protocol.Report{BootID: "boot-1", AgentStartID: "start-1",
		Seq: 2, CollectedAt: now, UptimeSecs: 200})
	tsNano := now.UnixNano()
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/ingest", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(protocol.HeaderDeviceID, deviceID)
	req.Header.Set(protocol.HeaderTimestamp, itoa(tsNano))
	req.Header.Set(protocol.HeaderSignature, protocol.SignIngest(otherPriv, deviceID, tsNano, body))
	badResp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	badResp.Body.Close()
	if badResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("bad signature status = %d, want 401", badResp.StatusCode)
	}

	// Revoked device: ingest must fail and be recorded.
	revResp := adminDo(t, ts, http.MethodPost, "/api/v1/admin/devices/"+deviceID+"/revoke", nil)
	revResp.Body.Close()
	if revResp.StatusCode != http.StatusOK {
		t.Fatalf("revoke status = %d", revResp.StatusCode)
	}
	resp = ingest(t, ts, deviceID, priv, rep)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("revoked ingest = %d, want 401", resp.StatusCode)
	}
	resp.Body.Close()

	var timeline []eventView
	if status := getJSON(t, ts, "/api/v1/devices/"+deviceID+"/timeline", &timeline); status != http.StatusOK {
		t.Fatalf("timeline status = %d", status)
	}
	types := map[string]bool{}
	reasons := map[string]bool{}
	for _, ev := range timeline {
		types[ev.Type] = true
		if ev.Type == "ingest_rejected" {
			if r, ok := ev.Data["reason"].(string); ok {
				reasons[r] = true
			}
		}
	}
	for _, want := range []string{"device_seen", "report_duplicate", "device_revoked"} {
		if !types[want] {
			t.Fatalf("timeline missing %s in %v", want, types)
		}
	}
	for _, want := range []string{"bad_signature", "device_revoked"} {
		if !reasons[want] {
			t.Fatalf("timeline missing rejected reason %s (got %v)", want, reasons)
		}
	}
}
