package protocol

import (
	"crypto/ed25519"
	"encoding/base64"
	"math"
	"testing"
	"time"
)

func f64(v float64) *float64 { return &v }

func u64(v uint64) *uint64 { return &v }

func TestReportValidation(t *testing.T) {
	good := Report{
		BootID: "b1", AgentStartID: "a1", Seq: 1,
		CPUPercent: f64(12.5), CPUPerCorePercent: []float64{10, 15},
		CPUTempC: f64(54.2), CPUPowerW: f64(28.5), CPUFreqMHz: f64(3600),
		GPUs: []GPUStats{{
			Index: 0, Name: "RTX 4070", Vendor: "nvidia",
			UtilPercent: f64(35), PowerW: f64(90), FreqMHz: f64(1950),
			VRAMUsedBytes: u64(2 << 30), VRAMTotalBytes: u64(12 << 30),
			VRAMPercent: f64(16.7), TempC: f64(52),
		}},
	}
	if err := ValidateReport(good); err != nil {
		t.Fatalf("valid report rejected: %v", err)
	}
	bad := good
	bad.Seq = 0
	if err := ValidateReport(bad); err == nil {
		t.Fatal("seq=0 accepted")
	}
	bad = good
	bad.CPUPercent = f64(150)
	if err := ValidateReport(bad); err == nil {
		t.Fatal("cpu>100 accepted")
	}
	bad = good
	bad.CPUPercent = f64(math.NaN())
	if err := ValidateReport(bad); err == nil {
		t.Fatal("cpu NaN accepted")
	}
	bad = good
	bad.LoadAvg1 = f64(math.Inf(1))
	if err := ValidateReport(bad); err == nil {
		t.Fatal("load_avg_1 +Inf accepted")
	}
	bad = good
	bad.CPUPercent = f64(math.Inf(-1))
	if err := ValidateReport(bad); err == nil {
		t.Fatal("cpu -Inf accepted")
	}
	bad = good
	bad.CPUPerCorePercent = []float64{10, 101}
	if err := ValidateReport(bad); err == nil {
		t.Fatal("per-core > 100 accepted")
	}
	bad = good
	bad.CPUTempC = f64(250)
	if err := ValidateReport(bad); err == nil {
		t.Fatal("cpu_temp_c > 200 accepted")
	}
	bad = good
	bad.CPUPowerW = f64(-1)
	if err := ValidateReport(bad); err == nil {
		t.Fatal("cpu_power_w < 0 accepted")
	}
	bad = good
	bad.CPUFreqMHz = f64(60000)
	if err := ValidateReport(bad); err == nil {
		t.Fatal("cpu_freq_mhz > 50000 accepted")
	}
	bad = good
	bad.GPUs = []GPUStats{{Index: -1}}
	if err := ValidateReport(bad); err == nil {
		t.Fatal("negative gpu index accepted")
	}
	bad = good
	bad.GPUs = []GPUStats{{Index: 0, VRAMUsedBytes: u64(100), VRAMTotalBytes: u64(50)}}
	if err := ValidateReport(bad); err == nil {
		t.Fatal("vram_used > vram_total accepted")
	}
}

func TestIngestSignVerify(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	body := []byte(`{"seq":1}`)
	now := time.Now()
	ts := now.UnixNano()
	sig := SignIngest(priv, "dev-1", ts, body)
	if err := VerifyIngest(pub, "dev-1", ts, body, sig, now); err != nil {
		t.Fatalf("valid signature rejected: %v", err)
	}
	if err := VerifyIngest(pub, "dev-1", ts, []byte(`{"seq":2}`), sig, now); err == nil {
		t.Fatal("tampered body accepted")
	}
	if err := VerifyIngest(pub, "dev-2", ts, body, sig, now); err == nil {
		t.Fatal("signature for another device accepted")
	}
	if err := VerifyIngest(ed25519.PublicKey([]byte("short")), "dev-1", ts, body, sig, now); err != ErrBadSignature {
		t.Fatalf("short key err = %v, want ErrBadSignature", err)
	}
	old := now.Add(-time.Hour)
	if err := VerifyIngest(pub, "dev-1", old.UnixNano(), body, sig, now); err != ErrStaleTimestamp {
		t.Fatalf("stale timestamp: got %v, want %v", err, ErrStaleTimestamp)
	}
}

func TestEnrollSignAndFingerprint(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	pubB64 := EncodePublicKey(pub)
	sigB64 := SignEnroll(priv, "code-123", "laptop", pubB64)
	gotPub, err := DecodePublicKey(pubB64)
	if err != nil {
		t.Fatal(err)
	}
	// Signature must verify against the canonical message.
	sig, err := base64.StdEncoding.DecodeString(sigB64)
	if err != nil {
		t.Fatal(err)
	}
	if !ed25519.Verify(gotPub, CanonicalEnrollMessage("code-123", "laptop", pubB64), sig) {
		t.Fatal("enroll signature does not verify")
	}
	if Fingerprint(pub) == "" || Fingerprint(pub) == Fingerprint(ed25519.PublicKey(make([]byte, 32))) {
		t.Fatal("fingerprint should be key-dependent and non-empty")
	}
	if _, err := DecodePublicKey("aGVsbG8="); err == nil {
		t.Fatal("short public key accepted")
	}
}

func TestSettingsBounds(t *testing.T) {
	if err := ValidateSettings(Settings{ReportIntervalSeconds: DefaultIntervalSecond}); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []int{0, -1, 3601} {
		if err := ValidateSettings(Settings{ReportIntervalSeconds: bad}); err == nil {
			t.Fatalf("interval %d accepted", bad)
		}
	}
}
