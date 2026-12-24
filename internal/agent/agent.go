// Package agent implements the device-side CoreView agent: identity
// management, one-time-code enrollment with proof of possession, and
// the signed reporting loop with a bounded offline spool.
//
// The agent never listens on a network port and never executes
// commands received from the server. Its private key never leaves
// the device; the key file is written with owner-only permissions
// (0600) where the operating system supports them.
package agent

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"coreview/internal/protocol"
)

const (
	keyFileName    = "identity.key"
	deviceFileName = "device.json"
	spoolFileName  = "spool.jsonl"
	maxSpoolBytes  = 10 * 1024 * 1024
	requestTimeout = 10 * time.Second
)

type deviceInfo struct {
	DeviceID    string `json:"device_id"`
	Fingerprint string `json:"fingerprint"`
	ServerURL   string `json:"server_url"`
}

// Client is a thin signed HTTP client for the CoreView API.
type Client struct {
	BaseURL string
	HTTP    *http.Client
}

func NewClient(baseURL string) *Client {
	return &Client{
		BaseURL: strings.TrimRight(baseURL, "/"),
		HTTP:    &http.Client{Timeout: requestTimeout},
	}
}

func ensureDir(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if runtime.GOOS != "windows" {
		// Best effort: tighten an existing directory too.
		_ = os.Chmod(dir, 0o700)
	}
	return nil
}

func writeSecretFile(path string, data []byte) error {
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return err
	}
	if runtime.GOOS != "windows" {
		if err := os.Chmod(path, 0o600); err != nil {
			return err
		}
	}
	return nil
}

// loadOrCreateKey returns the device keypair, generating and storing
// it (owner-only) on first use.
func loadOrCreateKey(dir string) (ed25519.PublicKey, ed25519.PrivateKey, error) {
	path := filepath.Join(dir, keyFileName)
	if b, err := os.ReadFile(path); err == nil {
		raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(b)))
		if err != nil {
			return nil, nil, fmt.Errorf("parse key file: %w", err)
		}
		if len(raw) != ed25519.PrivateKeySize {
			return nil, nil, fmt.Errorf("key file has invalid size")
		}
		priv := ed25519.PrivateKey(raw)
		pub, ok := priv.Public().(ed25519.PublicKey)
		if !ok {
			return nil, nil, fmt.Errorf("derive public key")
		}
		return pub, priv, nil
	}
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		return nil, nil, err
	}
	encoded := base64.StdEncoding.EncodeToString(priv)
	if err := writeSecretFile(path, []byte(encoded)); err != nil {
		return nil, nil, err
	}
	return pub, priv, nil
}

func loadDeviceInfo(dir string) (deviceInfo, error) {
	b, err := os.ReadFile(filepath.Join(dir, deviceFileName))
	if err != nil {
		return deviceInfo{}, err
	}
	var info deviceInfo
	if err := json.Unmarshal(b, &info); err != nil {
		return deviceInfo{}, err
	}
	return info, nil
}

// Enroll registers this device with the server using a one-time
// pairing code. The device keypair is generated locally; only the
// public key (and a proof-of-possession signature) leaves the device.
func (c *Client) Enroll(ctx context.Context, dir, code, deviceName string) (deviceInfo, error) {
	if _, err := loadDeviceInfo(dir); err == nil {
		return deviceInfo{}, fmt.Errorf("already enrolled; remove %s to re-enroll", filepath.Join(dir, deviceFileName))
	}
	if err := ensureDir(dir); err != nil {
		return deviceInfo{}, err
	}
	pub, priv, err := loadOrCreateKey(dir)
	if err != nil {
		return deviceInfo{}, err
	}
	pubB64 := protocol.EncodePublicKey(pub)
	body, _ := json.Marshal(protocol.EnrollRequest{
		Code:         code,
		DeviceName:   deviceName,
		PublicKeyB64: pubB64,
		SignatureB64: protocol.SignEnroll(priv, code, deviceName, pubB64),
	})
	req, err := http.NewRequestWithContext(ctx, "POST", c.BaseURL+"/api/v1/enroll", bytes.NewReader(body))
	if err != nil {
		return deviceInfo{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return deviceInfo{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		return deviceInfo{}, fmt.Errorf("enroll rejected: status %d", resp.StatusCode)
	}
	var out protocol.EnrollResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return deviceInfo{}, err
	}
	info := deviceInfo{DeviceID: out.DeviceID, Fingerprint: out.Fingerprint, ServerURL: c.BaseURL}
	data, _ := json.MarshalIndent(info, "", "  ")
	if err := writeSecretFile(filepath.Join(dir, deviceFileName), data); err != nil {
		return deviceInfo{}, err
	}
	return info, nil
}

// Ingest sends one signed report and returns the server ack
// (which carries the current report interval).
func (c *Client) Ingest(ctx context.Context, priv ed25519.PrivateKey, deviceID string, rep protocol.Report) (protocol.Ack, error) {
	body, err := json.Marshal(rep)
	if err != nil {
		return protocol.Ack{}, err
	}
	tsNano := time.Now().UnixNano()
	req, err := http.NewRequestWithContext(ctx, "POST", c.BaseURL+"/api/v1/ingest", bytes.NewReader(body))
	if err != nil {
		return protocol.Ack{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(protocol.HeaderDeviceID, deviceID)
	req.Header.Set(protocol.HeaderTimestamp, fmt.Sprint(tsNano))
	req.Header.Set(protocol.HeaderSignature, protocol.SignIngest(priv, deviceID, tsNano, body))
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return protocol.Ack{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 512))
		return protocol.Ack{}, fmt.Errorf("ingest rejected: status %d", resp.StatusCode)
	}
	var ack protocol.Ack
	if err := json.NewDecoder(resp.Body).Decode(&ack); err != nil {
		return protocol.Ack{}, err
	}
	return ack, nil
}

// Collector abstracts metric collection (see internal/collector).
type Collector interface {
	Collect() protocol.Report
}

// Run is the reporting loop. intervalOverride > 0 pins the interval
// locally (tests); otherwise the server-provided interval from each
// ack is honored, defaulting to protocol.DefaultIntervalSecond.
func Run(ctx context.Context, client *Client, dir string, col Collector, intervalOverride int, logger *slog.Logger) error {
	if logger == nil {
		logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	info, err := loadDeviceInfo(dir)
	if err != nil {
		return fmt.Errorf("not enrolled (missing %s): %w", deviceFileName, err)
	}
	_, priv, err := loadOrCreateKey(dir)
	if err != nil {
		return err
	}
	if client.BaseURL == "" {
		client.BaseURL = info.ServerURL
	}
	spoolPath := filepath.Join(dir, spoolFileName)
	interval := protocol.DefaultIntervalSecond
	if intervalOverride > 0 {
		interval = intervalOverride
	}
	logger.Info("agent reporting loop started", "device_id", info.DeviceID,
		"fingerprint", info.Fingerprint, "interval_seconds", interval)

	var seq uint64
	for {
		// 1) Flush the offline spool, oldest first.
		if ack, flushed, ferr := flushSpool(ctx, client, priv, info.DeviceID, spoolPath); ferr == nil && flushed {
			if intervalOverride <= 0 && ack.IntervalSeconds > 0 {
				interval = ack.IntervalSeconds
			}
		}

		// 2) Collect and send the current report.
		seq++
		rep := col.Collect()
		rep.Seq = seq
		ack, ierr := client.Ingest(ctx, priv, info.DeviceID, rep)
		if ierr != nil {
			if ctx.Err() != nil {
				return nil
			}
			logger.Warn("ingest failed, spooling report", "err", ierr)
			if serr := appendSpool(spoolPath, rep); serr != nil {
				logger.Error("spool append failed", "err", serr)
			}
		} else if intervalOverride <= 0 && ack.IntervalSeconds > 0 && ack.IntervalSeconds != interval {
			interval = ack.IntervalSeconds
			logger.Info("report interval updated by server", "interval_seconds", interval)
		}

		select {
		case <-ctx.Done():
			return nil
		case <-time.After(time.Duration(interval) * time.Second):
		}
	}
}

func flushSpool(ctx context.Context, client *Client, priv ed25519.PrivateKey, deviceID, spoolPath string) (protocol.Ack, bool, error) {
	data, err := os.ReadFile(spoolPath)
	if err != nil {
		if os.IsNotExist(err) {
			return protocol.Ack{}, false, nil
		}
		return protocol.Ack{}, false, err
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	var ack protocol.Ack
	sent := 0
	for i, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var rep protocol.Report
		if err := json.Unmarshal([]byte(line), &rep); err != nil {
			continue // corrupt line: drop it rather than poison the spool
		}
		a, err := client.Ingest(ctx, priv, deviceID, rep)
		if err != nil {
			if err := rewriteSpool(spoolPath, lines[i:]); err != nil {
				return ack, sent > 0, err
			}
			return ack, sent > 0, nil
		}
		ack = a
		sent++
	}
	_ = os.Remove(spoolPath)
	return ack, sent > 0, nil
}

func appendSpool(path string, rep protocol.Report) error {
	line, err := json.Marshal(rep)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(append(line, '\n')); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	// Enforce the size cap by dropping the oldest lines.
	if st, err := os.Stat(path); err == nil && st.Size() > maxSpoolBytes {
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		lines := strings.Split(strings.TrimSpace(string(data)), "\n")
		for len(lines) > 0 && totalBytes(lines) > maxSpoolBytes {
			lines = lines[1:]
		}
		return os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600)
	}
	return nil
}

func rewriteSpool(path string, lines []string) error {
	if len(lines) == 0 {
		return os.Remove(path)
	}
	return os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600)
}

func totalBytes(lines []string) int {
	n := 0
	for _, l := range lines {
		n += len(l) + 1
	}
	return n
}
