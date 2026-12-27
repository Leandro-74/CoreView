// Package protocol defines the wire format between agent and server.
//
// Security notes:
//   - Enrollment codes are shown to the operator once; only their
//     SHA-256 hash is stored server-side.
//   - Ingest requests are authenticated with an Ed25519 signature made
//     by the device private key, which never leaves the device.
//   - The server uses its own ingest timestamp for last-seen/alerting;
//     device clocks in payloads are diagnostics only.
package protocol

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
)

// Header names for signed ingest requests.
const (
	HeaderDeviceID    = "X-CoreView-Device-Id"
	HeaderTimestamp   = "X-CoreView-Timestamp-Unix-Nano"
	HeaderSignature   = "X-CoreView-Signature-Hex"
	HeaderFingerprint = "X-CoreView-Fingerprint"
)

// Bounds enforced by ValidateReport / ValidateSettings.
const (
	MaxIDLength           = 128
	MaxDeviceNameLength   = 128
	MinIntervalSeconds    = 1
	MaxIntervalSeconds    = 3600
	DefaultIntervalSecond = 1
	// MaxClockSkewSeconds is the accepted window around a signed
	// request timestamp. Outside it the request is rejected.
	MaxClockSkew = 5 * time.Minute
)

var (
	ErrInvalidReport   = errors.New("invalid report")
	ErrInvalidSettings = errors.New("invalid settings")
	ErrBadSignature    = errors.New("bad signature")
	ErrStaleTimestamp  = errors.New("stale timestamp")
)

// GPUStats holds health telemetry for a single GPU adapter.
type GPUStats struct {
	Index          int      `json:"index"`
	Name           string   `json:"name,omitempty"`
	Vendor         string   `json:"vendor,omitempty"`
	UtilPercent    *float64 `json:"util_percent,omitempty"`
	PowerW         *float64 `json:"power_w,omitempty"`
	FreqMHz        *float64 `json:"freq_mhz,omitempty"`
	VRAMUsedBytes  *uint64  `json:"vram_used_bytes,omitempty"`
	VRAMTotalBytes *uint64  `json:"vram_total_bytes,omitempty"`
	VRAMPercent    *float64 `json:"vram_percent,omitempty"`
	TempC          *float64 `json:"temp_c,omitempty"`
}

// Report is one telemetry batch from an agent. Pointer fields are
// metrics that may not exist on every device; absent is not zero.
type Report struct {
	BootID       string    `json:"boot_id"`
	AgentStartID string    `json:"agent_start_id"`
	Seq          uint64    `json:"seq"`
	CollectedAt  time.Time `json:"collected_at"`
	UptimeSecs   uint64    `json:"uptime_seconds"`

	CPUPercent        *float64   `json:"cpu_percent,omitempty"`
	CPUPerCorePercent []float64  `json:"cpu_per_core_percent,omitempty"`
	CPUTempC          *float64   `json:"cpu_temp_c,omitempty"`
	CPUPowerW         *float64   `json:"cpu_power_w,omitempty"`
	CPUFreqMHz        *float64   `json:"cpu_freq_mhz,omitempty"`
	MemoryPercent     *float64   `json:"memory_percent,omitempty"`
	DiskPercent       *float64   `json:"disk_percent,omitempty"`
	DiskTotalBytes    *uint64    `json:"disk_total_bytes,omitempty"`
	DiskUsedBytes     *uint64    `json:"disk_used_bytes,omitempty"`
	NetworkRxBytes    *uint64    `json:"network_rx_bytes,omitempty"`
	NetworkTxBytes    *uint64    `json:"network_tx_bytes,omitempty"`
	BatteryPercent    *float64                   `json:"battery_percent,omitempty"`
	LoadAvg1          *float64                   `json:"load_avg_1,omitempty"`
	GPUs              []GPUStats                 `json:"gpus,omitempty"`
	Extensions        map[string]ExtensionSample `json:"extensions,omitempty"`
	ExtensionsHash    string                     `json:"extensions_hash,omitempty"`
}

func validControlFree(s string) bool {
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

func validHexString(s string) bool {
	if len(s)%2 != 0 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}

func validFloatRange(p *float64, min, max float64) bool {
	if p == nil {
		return true
	}
	return !math.IsNaN(*p) && !math.IsInf(*p, 0) && *p >= min && *p <= max
}

func ValidateReport(r Report) error {
	if r.BootID == "" || len(r.BootID) > MaxIDLength || !validControlFree(r.BootID) {
		return fmt.Errorf("%w: boot_id", ErrInvalidReport)
	}
	if r.AgentStartID == "" || len(r.AgentStartID) > MaxIDLength || !validControlFree(r.AgentStartID) {
		return fmt.Errorf("%w: agent_start_id", ErrInvalidReport)
	}
	if r.Seq == 0 {
		return fmt.Errorf("%w: seq must be > 0", ErrInvalidReport)
	}
	for name, p := range map[string]*float64{
		"cpu_percent": r.CPUPercent, "memory_percent": r.MemoryPercent,
		"disk_percent": r.DiskPercent, "battery_percent": r.BatteryPercent,
		"load_avg_1": r.LoadAvg1,
	} {
		if p == nil {
			continue
		}
		if *p < 0 || math.IsNaN(*p) || math.IsInf(*p, 0) {
			return fmt.Errorf("%w: %s out of range", ErrInvalidReport, name)
		}
		if name != "load_avg_1" && *p > 100 {
			return fmt.Errorf("%w: %s out of range", ErrInvalidReport, name)
		}
	}
	if len(r.CPUPerCorePercent) > 512 {
		return fmt.Errorf("%w: cpu_per_core_percent too many entries", ErrInvalidReport)
	}
	for i, v := range r.CPUPerCorePercent {
		if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 || v > 100 {
			return fmt.Errorf("%w: cpu_per_core_percent[%d] out of range", ErrInvalidReport, i)
		}
	}
	if !validFloatRange(r.CPUTempC, -100, 200) {
		return fmt.Errorf("%w: cpu_temp_c out of range", ErrInvalidReport)
	}
	if !validFloatRange(r.CPUPowerW, 0, 10000) {
		return fmt.Errorf("%w: cpu_power_w out of range", ErrInvalidReport)
	}
	if !validFloatRange(r.CPUFreqMHz, 0, 50000) {
		return fmt.Errorf("%w: cpu_freq_mhz out of range", ErrInvalidReport)
	}
	if r.DiskTotalBytes != nil && r.DiskUsedBytes != nil && *r.DiskUsedBytes > *r.DiskTotalBytes {
		return fmt.Errorf("%w: disk_used_bytes > disk_total_bytes", ErrInvalidReport)
	}
	if len(r.GPUs) > 16 {
		return fmt.Errorf("%w: gpus too many entries", ErrInvalidReport)
	}
	for i, g := range r.GPUs {
		if g.Index < 0 {
			return fmt.Errorf("%w: gpus[%d].index out of range", ErrInvalidReport, i)
		}
		if len(g.Name) > MaxDeviceNameLength || len(g.Vendor) > 64 || !validControlFree(g.Name) || !validControlFree(g.Vendor) {
			return fmt.Errorf("%w: gpus[%d] metadata invalid", ErrInvalidReport, i)
		}
		if !validFloatRange(g.UtilPercent, 0, 100) ||
			!validFloatRange(g.VRAMPercent, 0, 100) ||
			!validFloatRange(g.PowerW, 0, 10000) ||
			!validFloatRange(g.FreqMHz, 0, 50000) ||
			!validFloatRange(g.TempC, -100, 200) {
			return fmt.Errorf("%w: gpus[%d] metric out of range", ErrInvalidReport, i)
		}
		if g.VRAMTotalBytes != nil && g.VRAMUsedBytes != nil && *g.VRAMUsedBytes > *g.VRAMTotalBytes {
			return fmt.Errorf("%w: gpus[%d] vram_used_bytes > vram_total_bytes", ErrInvalidReport, i)
		}
	}
	if len(r.ExtensionsHash) > 128 || (r.ExtensionsHash != "" && !validHexString(r.ExtensionsHash)) {
		return fmt.Errorf("%w: extensions_hash invalid", ErrInvalidReport)
	}
	if err := validateExtensionSamples(r.Extensions); err != nil {
		return err
	}
	return nil
}

// Ack is the server response to an accepted ingest. The interval tells
// the agent how often to report next; it is the server-side setting.
type Ack struct {
	Accepted        bool      `json:"accepted"`
	Duplicate       bool      `json:"duplicate,omitempty"`
	IntervalSeconds int       `json:"interval_seconds"`
	ServerTime      time.Time `json:"server_time"`
	SyncExtensions  bool      `json:"sync_extensions,omitempty"`
}

// EnrollRequest is sent by an agent holding a one-time pairing code.
// Signature is Ed25519 over CanonicalEnrollMessage with the new device
// key, proving possession of the private key being registered.
type EnrollRequest struct {
	Code         string `json:"code"`
	DeviceName   string `json:"device_name"`
	PublicKeyB64 string `json:"public_key_b64"`
	SignatureB64 string `json:"signature_b64"`
	DeviceClass  string `json:"device_class,omitempty"`
}

type EnrollResponse struct {
	DeviceID        string `json:"device_id"`
	Fingerprint     string `json:"fingerprint"`
	IntervalSeconds int    `json:"interval_seconds"`
	DeviceClass     string `json:"device_class,omitempty"`
}

func CanonicalEnrollMessage(code, deviceName, publicKeyB64 string) []byte {
	return []byte("coreview-enroll-v1\n" + code + "\n" + deviceName + "\n" + publicKeyB64)
}

func CanonicalIngestMessage(deviceID string, timestampUnixNano int64, body []byte) []byte {
	sum := sha256.Sum256(body)
	return []byte(fmt.Sprintf("coreview-ingest-v1\n%s\n%d\n%s",
		deviceID, timestampUnixNano, hex.EncodeToString(sum[:])))
}

// SignEnroll returns the base64 signature for an enrollment request.
func SignEnroll(priv ed25519.PrivateKey, code, deviceName, publicKeyB64 string) string {
	sig := ed25519.Sign(priv, CanonicalEnrollMessage(code, deviceName, publicKeyB64))
	return base64.StdEncoding.EncodeToString(sig)
}

// SignIngest returns the hex signature for an ingest body.
func SignIngest(priv ed25519.PrivateKey, deviceID string, timestampUnixNano int64, body []byte) string {
	sig := ed25519.Sign(priv, CanonicalIngestMessage(deviceID, timestampUnixNano, body))
	return hex.EncodeToString(sig)
}

// VerifyIngest checks timestamp freshness (against now) and signature.
func VerifyIngest(pub ed25519.PublicKey, deviceID string, timestampUnixNano int64, body []byte, signatureHex string, now time.Time) error {
	if len(pub) != ed25519.PublicKeySize {
		return ErrBadSignature
	}
	ts := time.Unix(0, timestampUnixNano)
	if now.Sub(ts) > MaxClockSkew || ts.Sub(now) > MaxClockSkew {
		return ErrStaleTimestamp
	}
	sig, err := hex.DecodeString(signatureHex)
	if err != nil || !ed25519.Verify(pub, CanonicalIngestMessage(deviceID, timestampUnixNano, body), sig) {
		return ErrBadSignature
	}
	return nil
}

// Fingerprint returns the stable public identifier of a device key.
func Fingerprint(pub ed25519.PublicKey) string {
	sum := sha256.Sum256(pub)
	return hex.EncodeToString(sum[:])
}

// HashSecret returns the at-rest representation of a pairing code.
func HashSecret(secret string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(secret)))
	return hex.EncodeToString(sum[:])
}

// Settings is the server-side configuration agents must honor.
type Settings struct {
	ReportIntervalSeconds int `json:"report_interval_seconds"`
}

func ValidateSettings(s Settings) error {
	if s.ReportIntervalSeconds < MinIntervalSeconds || s.ReportIntervalSeconds > MaxIntervalSeconds {
		return fmt.Errorf("%w: interval must be %d..%d seconds",
			ErrInvalidSettings, MinIntervalSeconds, MaxIntervalSeconds)
	}
	return nil
}

// EncodePublicKey renders a public key for storage/wire (base64).
func EncodePublicKey(pub ed25519.PublicKey) string {
	return base64.StdEncoding.EncodeToString(pub)
}

// DecodePublicKey parses and validates a stored/wire public key.
func DecodePublicKey(s string) (ed25519.PublicKey, error) {
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return nil, err
	}
	if len(b) != ed25519.PublicKeySize {
		return nil, fmt.Errorf("public key must be %d bytes", ed25519.PublicKeySize)
	}
	return ed25519.PublicKey(b), nil
}
