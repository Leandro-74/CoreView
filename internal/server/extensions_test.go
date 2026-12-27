package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"coreview/internal/protocol"
	"coreview/internal/store"
)

func TestExtensionSyncIngestMismatchAndAlerts(t *testing.T) {
	now := time.Now().UTC()
	srv, ts, st := setupWithClock(t, func() time.Time { return now })
	deviceID, priv, _ := enrollAgent(t, ts, createCode(t, ts), "ext-node")

	ext := protocol.ExtensionManifest{
		SchemaVersion: 1,
		ID:            "ups",
		Name:          "UPS Monitor",
		Metrics: []protocol.ExtensionMetricSpec{
			{Key: "load_pct", Label: "UPS Load", Unit: "%", Kind: "gauge"},
		},
		Widget: protocol.ExtensionWidgetSpec{
			Blocks: []protocol.ExtensionBlockSpec{{Type: "stat", Metric: "load_pct"}},
		},
	}
	hash, err := protocol.ComputeExtensionsHash([]protocol.ExtensionManifest{ext})
	if err != nil {
		t.Fatal(err)
	}

	// 1) Ingest before sync reports ExtensionsHash != "" -> Ack.SyncExtensions=true.
	rep1 := protocol.Report{
		BootID: "b1", AgentStartID: "a1", Seq: 1, CollectedAt: now, UptimeSecs: 10,
		ExtensionsHash: hash,
		Extensions: map[string]protocol.ExtensionSample{
			"ups": {Values: map[string]any{"load_pct": 85.0}},
		},
	}
	resp := ingest(t, ts, deviceID, priv, rep1)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("ingest status = %d", resp.StatusCode)
	}
	var ack protocol.Ack
	if err := json.NewDecoder(resp.Body).Decode(&ack); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if !ack.SyncExtensions {
		t.Fatal("expected SyncExtensions=true on hash mismatch")
	}

	// 2) Signed PUT /api/v1/agent/extensions syncs manifests.
	syncReq := protocol.ExtensionSyncRequest{
		ManifestHash: hash,
		Extensions:   []protocol.ExtensionManifest{ext},
	}
	body, _ := json.Marshal(syncReq)
	tsNano := now.UnixNano()
	req, _ := http.NewRequest(http.MethodPut, ts.URL+"/api/v1/agent/extensions", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(protocol.HeaderDeviceID, deviceID)
	req.Header.Set(protocol.HeaderTimestamp, itoa(tsNano))
	req.Header.Set(protocol.HeaderSignature, protocol.SignExtensionSync(priv, deviceID, tsNano, body))
	syncResp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	syncResp.Body.Close()
	if syncResp.StatusCode != http.StatusOK {
		t.Fatalf("sync extensions status = %d", syncResp.StatusCode)
	}

	// 3) Subsequent ingest with matching hash -> SyncExtensions=false.
	rep2 := rep1
	rep2.Seq = 2
	resp = ingest(t, ts, deviceID, priv, rep2)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("second ingest status = %d", resp.StatusCode)
	}
	var ack2 protocol.Ack
	if err := json.NewDecoder(resp.Body).Decode(&ack2); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if ack2.SyncExtensions {
		t.Fatal("expected SyncExtensions=false after sync")
	}

	// 4) GET /api/v1/devices/{id}/extensions returns synced manifest.
	var list []deviceExtensionView
	if status := getJSON(t, ts, "/api/v1/devices/"+deviceID+"/extensions", &list); status != http.StatusOK {
		t.Fatalf("list extensions status = %d", status)
	}
	if len(list) != 1 || list[0].ID != "ups" || list[0].Manifest.Name != "UPS Monitor" {
		t.Fatalf("unexpected extensions list: %+v", list)
	}

	// 5) Alert rule on ext.ups.load_pct fires when threshold breached.
	rule, err := st.CreateRule(store.Rule{
		Name: "ups-overload", DeviceID: deviceID, Type: store.RuleTypeMetricThreshold,
		Metric: "ext.ups.load_pct", Operator: "gte", Threshold: 80,
		Severity: store.SeverityWarning, ForSeconds: 0,
		RepeatIntervalSeconds: 3600, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.EvaluateAlerts(now); err != nil {
		t.Fatal(err)
	}
	if _, found, _ := st.GetActiveIncident(incidentFingerprint(rule, deviceID, "ext.ups.load_pct")); !found {
		t.Fatal("extension alert rule did not fire")
	}
}
