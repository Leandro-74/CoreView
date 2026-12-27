package protocol

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"
	"time"
)

const (
	MaxExtensionsPerDevice     = 16
	MaxMetricsPerExtension     = 32
	MaxBlocksPerWidget         = 12
	MaxExtensionNameLen        = 64
	MaxExtensionVersionLen     = 32
	MaxExtensionDescLen        = 240
	MaxExtensionUnitLen        = 16
	MaxExtensionStringValueLen = 128
	MaxExtensionErrorLen       = 200
)

var (
	ErrInvalidExtension = errors.New("invalid extension")
	extIdentifierRE     = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,47}$`)
)

// ValidExtensionID reports whether s is a valid extension ID or metric key.
func ValidExtensionID(s string) bool {
	return extIdentifierRE.MatchString(s)
}

// ExtensionMetricSpec describes one metric emitted by an extension.
type ExtensionMetricSpec struct {
	Key   string   `json:"key"`
	Label string   `json:"label"`
	Unit  string   `json:"unit,omitempty"`
	Kind  string   `json:"kind,omitempty"`
	Min   *float64 `json:"min,omitempty"`
	Max   *float64 `json:"max,omitempty"`
}

// ExtensionBlockSpec describes one declarative UI block inside an extension widget.
type ExtensionBlockSpec struct {
	Type      string   `json:"type"`
	Title     string   `json:"title,omitempty"`
	Metric    string   `json:"metric,omitempty"`
	Metrics   []string `json:"metrics,omitempty"`
	MaxMetric string   `json:"max_metric,omitempty"`
	Unit      string   `json:"unit,omitempty"`
}

// ExtensionWidgetSpec defines the single declarative widget for an extension.
type ExtensionWidgetSpec struct {
	Title        string               `json:"title,omitempty"`
	DefaultWidth int                  `json:"default_width,omitempty"`
	Blocks       []ExtensionBlockSpec `json:"blocks"`
}

// ExtensionManifest is the server-synced metadata and declarative widget
// definition for one extension (local executable paths are excluded).
type ExtensionManifest struct {
	SchemaVersion   int                   `json:"schema_version"`
	ID              string                `json:"id"`
	Name            string                `json:"name"`
	Version         string                `json:"version,omitempty"`
	Description     string                `json:"description,omitempty"`
	Mode            string                `json:"mode,omitempty"`
	IntervalSeconds int                   `json:"interval_seconds,omitempty"`
	TimeoutSeconds  int                   `json:"timeout_seconds,omitempty"`
	Metrics         []ExtensionMetricSpec `json:"metrics"`
	Widget          ExtensionWidgetSpec   `json:"widget"`
}

// LocalExtensionManifest is the on-disk agent manifest including local exec details.
type LocalExtensionManifest struct {
	ExtensionManifest
	Exec string   `json:"exec"`
	Args []string `json:"args,omitempty"`
}

// ExtensionSample is the latest reading for one extension inside Report.
type ExtensionSample struct {
	CollectedAt *time.Time     `json:"collected_at,omitempty"`
	Values      map[string]any `json:"values,omitempty"`
	Error       string         `json:"error,omitempty"`
}

// ExtensionSyncRequest is sent to PUT /api/v1/agent/extensions.
type ExtensionSyncRequest struct {
	ManifestHash string              `json:"manifest_hash"`
	Extensions   []ExtensionManifest `json:"extensions"`
}

// ExtensionSyncResponse acknowledges a manifest sync.
type ExtensionSyncResponse struct {
	Accepted     bool   `json:"accepted"`
	ManifestHash string `json:"manifest_hash"`
	Count        int    `json:"count"`
}

// NormalizeExtensionManifest applies defaults to optional manifest fields.
func NormalizeExtensionManifest(m ExtensionManifest) ExtensionManifest {
	if m.Mode == "" {
		m.Mode = "oneshot"
	}
	if m.IntervalSeconds == 0 {
		m.IntervalSeconds = 5
	}
	if m.TimeoutSeconds == 0 {
		m.TimeoutSeconds = 3
	}
	if m.Widget.DefaultWidth == 0 {
		m.Widget.DefaultWidth = 1
	}
	for i := range m.Metrics {
		if m.Metrics[i].Kind == "" {
			m.Metrics[i].Kind = "gauge"
		}
	}
	return m
}

// ValidateExtensionManifest validates one sanitized extension manifest.
func ValidateExtensionManifest(m ExtensionManifest) error {
	m = NormalizeExtensionManifest(m)
	if m.SchemaVersion != 1 {
		return fmt.Errorf("%w: schema_version must be 1", ErrInvalidExtension)
	}
	if !ValidExtensionID(m.ID) {
		return fmt.Errorf("%w: invalid id %q", ErrInvalidExtension, m.ID)
	}
	if strings.TrimSpace(m.Name) == "" || len(m.Name) > MaxExtensionNameLen || !validControlFree(m.Name) {
		return fmt.Errorf("%w: invalid name", ErrInvalidExtension)
	}
	if len(m.Version) > MaxExtensionVersionLen || len(m.Description) > MaxExtensionDescLen ||
		!validControlFree(m.Version) || !validControlFree(m.Description) {
		return fmt.Errorf("%w: metadata invalid", ErrInvalidExtension)
	}
	if m.Mode != "oneshot" && m.Mode != "persistent" {
		return fmt.Errorf("%w: invalid mode %q", ErrInvalidExtension, m.Mode)
	}
	if m.IntervalSeconds < 1 || m.IntervalSeconds > MaxIntervalSeconds {
		return fmt.Errorf("%w: interval_seconds out of range", ErrInvalidExtension)
	}
	if m.TimeoutSeconds < 1 || m.TimeoutSeconds > 30 {
		return fmt.Errorf("%w: timeout_seconds out of range", ErrInvalidExtension)
	}
	if len(m.Metrics) == 0 || len(m.Metrics) > MaxMetricsPerExtension {
		return fmt.Errorf("%w: metrics count must be 1..%d", ErrInvalidExtension, MaxMetricsPerExtension)
	}
	metricKinds := make(map[string]string, len(m.Metrics))
	for _, met := range m.Metrics {
		if !ValidExtensionID(met.Key) {
			return fmt.Errorf("%w: invalid metric key %q", ErrInvalidExtension, met.Key)
		}
		if _, dup := metricKinds[met.Key]; dup {
			return fmt.Errorf("%w: duplicate metric key %q", ErrInvalidExtension, met.Key)
		}
		if strings.TrimSpace(met.Label) == "" || len(met.Label) > MaxExtensionNameLen || !validControlFree(met.Label) {
			return fmt.Errorf("%w: invalid metric label for %q", ErrInvalidExtension, met.Key)
		}
		if len(met.Unit) > MaxExtensionUnitLen || !validControlFree(met.Unit) {
			return fmt.Errorf("%w: invalid metric unit for %q", ErrInvalidExtension, met.Key)
		}
		if met.Kind != "gauge" && met.Kind != "counter" && met.Kind != "string" {
			return fmt.Errorf("%w: invalid metric kind %q", ErrInvalidExtension, met.Kind)
		}
		if met.Min != nil && (math.IsNaN(*met.Min) || math.IsInf(*met.Min, 0)) {
			return fmt.Errorf("%w: invalid min for %q", ErrInvalidExtension, met.Key)
		}
		if met.Max != nil && (math.IsNaN(*met.Max) || math.IsInf(*met.Max, 0)) {
			return fmt.Errorf("%w: invalid max for %q", ErrInvalidExtension, met.Key)
		}
		if met.Min != nil && met.Max != nil && *met.Min > *met.Max {
			return fmt.Errorf("%w: min > max for %q", ErrInvalidExtension, met.Key)
		}
		metricKinds[met.Key] = met.Kind
	}
	if len(m.Widget.Title) > MaxExtensionNameLen || !validControlFree(m.Widget.Title) {
		return fmt.Errorf("%w: invalid widget title", ErrInvalidExtension)
	}
	if m.Widget.DefaultWidth != 1 && m.Widget.DefaultWidth != 2 {
		return fmt.Errorf("%w: widget default_width must be 1 or 2", ErrInvalidExtension)
	}
	if len(m.Widget.Blocks) == 0 || len(m.Widget.Blocks) > MaxBlocksPerWidget {
		return fmt.Errorf("%w: widget blocks count must be 1..%d", ErrInvalidExtension, MaxBlocksPerWidget)
	}
	for i, blk := range m.Widget.Blocks {
		if len(blk.Title) > MaxExtensionNameLen || len(blk.Unit) > MaxExtensionUnitLen ||
			!validControlFree(blk.Title) || !validControlFree(blk.Unit) {
			return fmt.Errorf("%w: block[%d] metadata invalid", ErrInvalidExtension, i)
		}
		switch blk.Type {
		case "stat":
			if !ValidExtensionID(blk.Metric) || metricKinds[blk.Metric] == "" {
				return fmt.Errorf("%w: block[%d] stat unknown metric %q", ErrInvalidExtension, i, blk.Metric)
			}
		case "progress":
			kind, ok := metricKinds[blk.Metric]
			if !ok || kind == "string" {
				return fmt.Errorf("%w: block[%d] progress requires numeric metric %q", ErrInvalidExtension, i, blk.Metric)
			}
			if blk.MaxMetric != "" {
				mk, ok := metricKinds[blk.MaxMetric]
				if !ok || mk == "string" {
					return fmt.Errorf("%w: block[%d] progress max_metric %q invalid", ErrInvalidExtension, i, blk.MaxMetric)
				}
			}
		case "timeseries", "bar_grid":
			if len(blk.Metrics) == 0 || len(blk.Metrics) > MaxMetricsPerExtension {
				return fmt.Errorf("%w: block[%d] requires metrics list", ErrInvalidExtension, i)
			}
			for _, k := range blk.Metrics {
				if kind, ok := metricKinds[k]; !ok || kind == "string" {
					return fmt.Errorf("%w: block[%d] requires numeric metric %q", ErrInvalidExtension, i, k)
				}
			}
		case "key_value":
			if len(blk.Metrics) == 0 || len(blk.Metrics) > MaxMetricsPerExtension {
				return fmt.Errorf("%w: block[%d] key_value requires metrics list", ErrInvalidExtension, i)
			}
			for _, k := range blk.Metrics {
				if metricKinds[k] == "" {
					return fmt.Errorf("%w: block[%d] unknown metric %q", ErrInvalidExtension, i, k)
				}
			}
		default:
			return fmt.Errorf("%w: block[%d] unknown type %q", ErrInvalidExtension, i, blk.Type)
		}
	}
	return nil
}

// ComputeExtensionsHash returns the canonical SHA-256 hex digest over
// normalized manifests sorted by ID. Empty slice returns "".
func ComputeExtensionsHash(exts []ExtensionManifest) (string, error) {
	if len(exts) == 0 {
		return "", nil
	}
	norm := make([]ExtensionManifest, len(exts))
	for i, e := range exts {
		norm[i] = NormalizeExtensionManifest(e)
	}
	sort.Slice(norm, func(i, j int) bool { return norm[i].ID < norm[j].ID })
	b, err := json.Marshal(norm)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:]), nil
}

// ValidateExtensionSync checks a full ExtensionSyncRequest payload.
func ValidateExtensionSync(req ExtensionSyncRequest) error {
	if len(req.Extensions) > MaxExtensionsPerDevice {
		return fmt.Errorf("%w: too many extensions", ErrInvalidExtension)
	}
	seen := make(map[string]bool, len(req.Extensions))
	for _, e := range req.Extensions {
		if seen[e.ID] {
			return fmt.Errorf("%w: duplicate extension id %q", ErrInvalidExtension, e.ID)
		}
		seen[e.ID] = true
		if err := ValidateExtensionManifest(e); err != nil {
			return err
		}
	}
	expectedHash, err := ComputeExtensionsHash(req.Extensions)
	if err != nil {
		return err
	}
	if len(req.ManifestHash) > 128 || (req.ManifestHash != "" && !validHexString(req.ManifestHash)) {
		return fmt.Errorf("%w: manifest_hash invalid", ErrInvalidExtension)
	}
	if req.ManifestHash != "" && req.ManifestHash != expectedHash {
		return fmt.Errorf("%w: manifest_hash mismatch", ErrInvalidExtension)
	}
	return nil
}

func validateExtensionSamples(samples map[string]ExtensionSample) error {
	if len(samples) > MaxExtensionsPerDevice {
		return fmt.Errorf("%w: too many extensions in report", ErrInvalidReport)
	}
	for extID, sample := range samples {
		if !ValidExtensionID(extID) {
			return fmt.Errorf("%w: invalid extension id %q", ErrInvalidReport, extID)
		}
		if len(sample.Error) > MaxExtensionErrorLen || !validControlFree(sample.Error) {
			return fmt.Errorf("%w: extension %q error invalid", ErrInvalidReport, extID)
		}
		if len(sample.Values) > MaxMetricsPerExtension {
			return fmt.Errorf("%w: extension %q too many values", ErrInvalidReport, extID)
		}
		for k, v := range sample.Values {
			if !ValidExtensionID(k) {
				return fmt.Errorf("%w: extension %q invalid metric key %q", ErrInvalidReport, extID, k)
			}
			switch val := v.(type) {
			case float64:
				if math.IsNaN(val) || math.IsInf(val, 0) {
					return fmt.Errorf("%w: extension %q metric %q not finite", ErrInvalidReport, extID, k)
				}
			case int:
			case int64:
			case string:
				if len(val) > MaxExtensionStringValueLen || !validControlFree(val) {
					return fmt.Errorf("%w: extension %q metric %q string invalid", ErrInvalidReport, extID, k)
				}
			case nil:
			default:
				return fmt.Errorf("%w: extension %q metric %q unsupported value type", ErrInvalidReport, extID, k)
			}
		}
	}
	return nil
}

func CanonicalExtensionSyncMessage(deviceID string, timestampUnixNano int64, body []byte) []byte {
	sum := sha256.Sum256(body)
	return []byte(fmt.Sprintf("coreview-ext-sync-v1\n%s\n%d\n%s",
		deviceID, timestampUnixNano, hex.EncodeToString(sum[:])))
}

func SignExtensionSync(priv ed25519.PrivateKey, deviceID string, timestampUnixNano int64, body []byte) string {
	sig := ed25519.Sign(priv, CanonicalExtensionSyncMessage(deviceID, timestampUnixNano, body))
	return hex.EncodeToString(sig)
}

func VerifyExtensionSync(pub ed25519.PublicKey, deviceID string, timestampUnixNano int64, body []byte, signatureHex string, now time.Time) error {
	if len(pub) != ed25519.PublicKeySize {
		return ErrBadSignature
	}
	ts := time.Unix(0, timestampUnixNano)
	if now.Sub(ts) > MaxClockSkew || ts.Sub(now) > MaxClockSkew {
		return ErrStaleTimestamp
	}
	sig, err := hex.DecodeString(signatureHex)
	if err != nil || !ed25519.Verify(pub, CanonicalExtensionSyncMessage(deviceID, timestampUnixNano, body), sig) {
		return ErrBadSignature
	}
	return nil
}
