package protocol

import (
	"crypto/ed25519"
	"math"
	"strings"
	"testing"
	"time"
)

func validSampleManifest() ExtensionManifest {
	return ExtensionManifest{
		SchemaVersion: 1,
		ID:            "nvme-smart",
		Name:          "NVMe Health",
		Version:       "1.0.0",
		Description:   "NVMe SMART metrics",
		Metrics: []ExtensionMetricSpec{
			{Key: "temp_c", Label: "Temperature", Unit: "°C", Kind: "gauge"},
			{Key: "wear_pct", Label: "Wear", Unit: "%", Kind: "gauge"},
			{Key: "model", Label: "Model", Kind: "string"},
		},
		Widget: ExtensionWidgetSpec{
			Title:        "NVMe SMART",
			DefaultWidth: 1,
			Blocks: []ExtensionBlockSpec{
				{Type: "stat", Title: "Temp", Metric: "temp_c"},
				{Type: "progress", Title: "Wear", Metric: "wear_pct"},
				{Type: "timeseries", Title: "History", Metrics: []string{"temp_c"}},
				{Type: "key_value", Title: "Info", Metrics: []string{"model"}},
			},
		},
	}
}

func TestExtensionManifestAndSyncValidation(t *testing.T) {
	m := validSampleManifest()
	if err := ValidateExtensionManifest(m); err != nil {
		t.Fatalf("valid manifest rejected: %v", err)
	}
	hash, err := ComputeExtensionsHash([]ExtensionManifest{m})
	if err != nil || hash == "" {
		t.Fatalf("hash error = %v, hash = %q", err, hash)
	}
	if err := ValidateExtensionSync(ExtensionSyncRequest{ManifestHash: hash, Extensions: []ExtensionManifest{m}}); err != nil {
		t.Fatalf("valid sync rejected: %v", err)
	}
	if err := ValidateExtensionSync(ExtensionSyncRequest{ManifestHash: "wrong", Extensions: []ExtensionManifest{m}}); err == nil {
		t.Fatal("mismatched manifest_hash accepted")
	}

	bad := m
	bad.Widget.Blocks = []ExtensionBlockSpec{{Type: "timeseries", Metrics: []string{"model"}}}
	if err := ValidateExtensionManifest(bad); err == nil {
		t.Fatal("string metric in timeseries accepted")
	}
	bad = m
	bad.ID = "Invalid ID!"
	if err := ValidateExtensionManifest(bad); err == nil {
		t.Fatal("invalid extension id accepted")
	}
}

func TestExtensionReportValidationAndSigning(t *testing.T) {
	rep := Report{
		BootID: "b1", AgentStartID: "a1", Seq: 1,
		ExtensionsHash: "abc123",
		Extensions: map[string]ExtensionSample{
			"nvme-smart": {Values: map[string]any{"temp_c": 42.5, "model": "WD Black"}},
		},
	}
	if err := ValidateReport(rep); err != nil {
		t.Fatalf("valid extension report rejected: %v", err)
	}
	rep.Extensions["nvme-smart"].Values["temp_c"] = math.NaN()
	if err := ValidateReport(rep); err == nil {
		t.Fatal("NaN extension value accepted")
	}
	rep.Extensions["nvme-smart"].Values["temp_c"] = strings.Repeat("x", MaxExtensionStringValueLen+1)
	if err := ValidateReport(rep); err == nil {
		t.Fatal("oversized string extension value accepted")
	}
	rep.Extensions["nvme-smart"].Values["temp_c"] = "ok\nline"
	if err := ValidateReport(rep); err == nil {
		t.Fatal("control char in string extension value accepted")
	}
	rep.Extensions["nvme-smart"].Values["temp_c"] = 42.5
	rep.ExtensionsHash = "not-hex!"
	if err := ValidateReport(rep); err == nil {
		t.Fatal("non-hex extensions_hash accepted")
	}

	pub, priv, _ := ed25519.GenerateKey(nil)
	now := time.Now()
	body := []byte(`{"extensions":[]}`)
	sig := SignExtensionSync(priv, "dev-1", now.UnixNano(), body)
	if err := VerifyExtensionSync(pub, "dev-1", now.UnixNano(), body, sig, now); err != nil {
		t.Fatalf("valid ext sync sig rejected: %v", err)
	}
	if err := VerifyExtensionSync(pub, "dev-2", now.UnixNano(), body, sig, now); err == nil {
		t.Fatal("wrong device accepted")
	}
}
