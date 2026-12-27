package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"coreview/internal/protocol"
	"coreview/internal/store"
)

func TestDeviceWidgetsLayoutAndCatalog(t *testing.T) {
	now := time.Now().UTC()
	st, err := store.Open(filepath.Join(t.TempDir(), "widgets.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	srv, err := New(Config{Store: st, AdminToken: testAdminToken, Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	// Create user + viewer bearer token.
	sResp := authDo(t, ts, http.MethodPost, "/api/v1/auth/setup",
		setupPayload("operator", "CoreView-Pass1!"), nil, nil)
	if sResp.StatusCode != http.StatusCreated {
		t.Fatalf("setup = %d", sResp.StatusCode)
	}
	sResp.Body.Close()

	lResp := authDo(t, ts, http.MethodPost, "/api/v1/auth/login",
		[]byte(`{"username":"operator","password":"CoreView-Pass1!","scope":"viewer"}`), nil, nil)
	if lResp.StatusCode != http.StatusOK {
		t.Fatalf("viewer login = %d", lResp.StatusCode)
	}
	var viewerBody struct {
		Token string `json:"token"`
	}
	if err := json.NewDecoder(lResp.Body).Decode(&viewerBody); err != nil {
		t.Fatal(err)
	}
	lResp.Body.Close()
	viewerTok := viewerBody.Token

	deviceID, priv, _ := enrollAgent(t, ts, createCode(t, ts), "gpu-box")

	// Before reports: default preset omits gpu/battery/load.
	var view deviceWidgetsView
	if status := getJSON(t, ts, "/api/v1/devices/"+deviceID+"/widgets", &view); status != http.StatusOK {
		t.Fatalf("get widgets status = %d", status)
	}
	if view.Customized || len(view.Layout) != 5 {
		t.Fatalf("initial default layout = %+v (customized=%v)", view.Layout, view.Customized)
	}

	// Report with GPU + CPU temp + sync extension.
	cpuTemp := 60.0
	gpuUtil := 45.0
	rep := protocol.Report{
		BootID: "b1", AgentStartID: "a1", Seq: 1, CollectedAt: now, UptimeSecs: 10,
		CPUTempC: &cpuTemp,
		GPUs:     []protocol.GPUStats{{Index: 0, Name: "RX 7800 XT", UtilPercent: &gpuUtil}},
	}
	resp := ingest(t, ts, deviceID, priv, rep)
	resp.Body.Close()

	ext := protocol.ExtensionManifest{
		SchemaVersion: 1,
		ID:            "room-sensor",
		Name:          "Room Sensor",
		Metrics:       []protocol.ExtensionMetricSpec{{Key: "temp", Label: "Temp", Unit: "°C", Kind: "gauge"}},
		Widget: protocol.ExtensionWidgetSpec{
			Title:        "Room",
			DefaultWidth: 1,
			Blocks:       []protocol.ExtensionBlockSpec{{Type: "stat", Metric: "temp"}},
		},
	}
	if err := st.SyncDeviceExtensions(deviceID, "h1", []protocol.ExtensionManifest{ext}, now); err != nil {
		t.Fatal(err)
	}

	if status := getJSON(t, ts, "/api/v1/devices/"+deviceID+"/widgets", &view); status != http.StatusOK {
		t.Fatalf("get widgets after report status = %d", status)
	}
	hasGPU := false
	for _, w := range view.Layout {
		if w.ID == "builtin:gpu" {
			hasGPU = true
		}
		if w.ID == "ext:room-sensor" {
			t.Fatal("extension unexpectedly auto-inserted into layout")
		}
	}
	if !hasGPU {
		t.Fatalf("expected builtin:gpu in default layout: %+v", view.Layout)
	}
	hasExtCatalog := false
	for _, c := range view.Catalog {
		if c.ID == "ext:room-sensor" && c.Available && c.Extension != nil {
			hasExtCatalog = true
		}
	}
	if !hasExtCatalog {
		t.Fatalf("extension missing in catalog: %+v", view.Catalog)
	}

	// Viewer can GET, receives 403 on PUT/DELETE.
	vReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/devices/"+deviceID+"/widgets", nil)
	vReq.Header.Set("Authorization", "Bearer "+viewerTok)
	vResp, err := http.DefaultClient.Do(vReq)
	if err != nil {
		t.Fatal(err)
	}
	vResp.Body.Close()
	if vResp.StatusCode != http.StatusOK {
		t.Fatalf("viewer GET widgets = %d, want 200", vResp.StatusCode)
	}

	putBody := []byte(`{"layout":[{"id":"builtin:cpu","width":2},{"id":"ext:room-sensor","width":1}]}`)
	vPut, _ := http.NewRequest(http.MethodPut, ts.URL+"/api/v1/admin/devices/"+deviceID+"/widgets", bytes.NewReader(putBody))
	vPut.Header.Set("Content-Type", "application/json")
	vPut.Header.Set("Authorization", "Bearer "+viewerTok)
	vPutResp, err := http.DefaultClient.Do(vPut)
	if err != nil {
		t.Fatal(err)
	}
	vPutResp.Body.Close()
	if vPutResp.StatusCode != http.StatusForbidden {
		t.Fatalf("viewer PUT widgets = %d, want 403", vPutResp.StatusCode)
	}

	// Admin saves custom layout, then resets it.
	aPut := adminDo(t, ts, http.MethodPut, "/api/v1/admin/devices/"+deviceID+"/widgets", putBody)
	if aPut.StatusCode != http.StatusOK {
		t.Fatalf("admin PUT widgets = %d", aPut.StatusCode)
	}
	if err := json.NewDecoder(aPut.Body).Decode(&view); err != nil {
		t.Fatal(err)
	}
	aPut.Body.Close()
	if !view.Customized || len(view.Layout) != 2 || view.Layout[1].ID != "ext:room-sensor" {
		t.Fatalf("saved layout mismatch: %+v", view)
	}

	// Duplicate/invalid widget rejected with 400.
	badPut := adminDo(t, ts, http.MethodPut, "/api/v1/admin/devices/"+deviceID+"/widgets",
		[]byte(`{"layout":[{"id":"builtin:cpu","width":1},{"id":"builtin:cpu","width":2}]}`))
	badPut.Body.Close()
	if badPut.StatusCode != http.StatusBadRequest {
		t.Fatalf("duplicate layout status = %d, want 400", badPut.StatusCode)
	}

	// Admin DELETE resets back to default preset.
	aDel := adminDo(t, ts, http.MethodDelete, "/api/v1/admin/devices/"+deviceID+"/widgets", nil)
	if aDel.StatusCode != http.StatusOK {
		t.Fatalf("admin DELETE widgets = %d", aDel.StatusCode)
	}
	if err := json.NewDecoder(aDel.Body).Decode(&view); err != nil {
		t.Fatal(err)
	}
	aDel.Body.Close()
	if view.Customized {
		t.Fatal("expected Customized=false after DELETE")
	}
}

func TestExtensionSyncRejectsReplay(t *testing.T) {
	now := time.Now().UTC()
	st, err := store.Open(filepath.Join(t.TempDir(), "extsync.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	srv, err := New(Config{Store: st, AdminToken: testAdminToken, Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	deviceID, priv, _ := enrollAgent(t, ts, createCode(t, ts), "ext-box")
	body, _ := json.Marshal(protocol.ExtensionSyncRequest{Extensions: nil})

	send := func(tsNano int64) int {
		req, _ := http.NewRequest(http.MethodPut, ts.URL+"/api/v1/agent/extensions", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set(protocol.HeaderDeviceID, deviceID)
		req.Header.Set(protocol.HeaderTimestamp, strconv.FormatInt(tsNano, 10))
		req.Header.Set(protocol.HeaderSignature, protocol.SignExtensionSync(priv, deviceID, tsNano, body))
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}

	ts1 := now.UnixNano()
	if st := send(ts1); st != http.StatusOK {
		t.Fatalf("initial sync = %d, want 200", st)
	}
	if st := send(ts1); st != http.StatusUnauthorized {
		t.Fatalf("replayed sync = %d, want 401", st)
	}
	if st := send(ts1 + 1); st != http.StatusOK {
		t.Fatalf("monotonic follow-up sync = %d, want 200", st)
	}
}
