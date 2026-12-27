package store

import (
	"testing"
	"time"

	"coreview/internal/protocol"
)

func TestExtensionSyncRollupsAndAlertValidation(t *testing.T) {
	s := openTemp(t)
	dev := enrollTestDevice(t, s, "code-ext", "ext-host")
	now := time.Date(2026, 12, 27, 11, 0, 0, 0, time.UTC)

	ext := protocol.ExtensionManifest{
		SchemaVersion: 1,
		ID:            "custom-fan",
		Name:          "Fan & Power",
		Metrics: []protocol.ExtensionMetricSpec{
			{Key: "rpm", Label: "RPM", Unit: "RPM", Kind: "gauge"},
			{Key: "ticks", Label: "Ticks", Kind: "counter"},
			{Key: "mode", Label: "Mode", Kind: "string"},
		},
		Widget: protocol.ExtensionWidgetSpec{
			Blocks: []protocol.ExtensionBlockSpec{
				{Type: "stat", Metric: "rpm"},
				{Type: "key_value", Metrics: []string{"mode"}},
			},
		},
	}
	hash, err := protocol.ComputeExtensionsHash([]protocol.ExtensionManifest{ext})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SyncDeviceExtensions(dev.ID, hash, []protocol.ExtensionManifest{ext}, now); err != nil {
		t.Fatal(err)
	}
	gotHash, err := s.GetDeviceExtensionsHash(dev.ID)
	if err != nil || gotHash != hash {
		t.Fatalf("hash = %q, want %q (err=%v)", gotHash, hash, err)
	}
	list, err := s.ListDeviceExtensions(dev.ID, true)
	if err != nil || len(list) != 1 || list[0].ExtID != "custom-fan" {
		t.Fatalf("list = %+v, err=%v", list, err)
	}

	// Insert reports with gauge, counter, string, and unregistered values.
	for i, rpm := range []float64{1200, 1800} {
		rep := protocol.Report{
			BootID: "b1", AgentStartID: "a1", Seq: uint64(i + 1),
			CollectedAt: now.Add(time.Duration(i*10) * time.Second),
			Extensions: map[string]protocol.ExtensionSample{
				"custom-fan": {
					Values: map[string]any{
						"rpm":          rpm,
						"ticks":        float64((i + 1) * 10),
						"mode":         "auto",
						"unregistered": 999.0,
					},
				},
				"unregistered-ext": {
					Values: map[string]any{"x": 1.0},
				},
			},
		}
		if _, err := s.InsertReport(dev.ID, rep, now.Add(time.Duration(i*10)*time.Second)); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.RollupRange(now, now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	rows, err := s.Rollups(dev.ID, bucket5mSeconds, now, now.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	rpmRollup := findRollup(t, rows, now, "ext.custom-fan.rpm")
	if rpmRollup.SampleCount != 2 || rpmRollup.MinValue != 1200 || rpmRollup.MaxValue != 1800 || *rpmRollup.SumValue != 3000 {
		t.Fatalf("ext gauge rollup = %+v", rpmRollup)
	}
	ticksRollup := findRollup(t, rows, now, "ext.custom-fan.ticks")
	if ticksRollup.SampleCount != 2 || ticksRollup.SumValue != nil {
		t.Fatalf("ext counter rollup = %+v (sum must be nil)", ticksRollup)
	}
	for _, r := range rows {
		if r.Metric == "ext.custom-fan.mode" || r.Metric == "ext.custom-fan.unregistered" || r.Metric == "ext.unregistered-ext.x" {
			t.Fatalf("metric %q unexpectedly rolled up: %+v", r.Metric, r)
		}
	}

	if !ValidAlertMetric("ext.custom-fan.rpm") || ValidAlertMetric("ext.bad!.rpm") {
		t.Fatal("ValidAlertMetric mismatch for extension metric")
	}
}
