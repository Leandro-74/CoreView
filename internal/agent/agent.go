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
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"coreview/internal/protocol"
)

const (
	keyFileName          = "identity.key"
	deviceFileName       = "device.json"
	spoolFileName        = "spool.jsonl"
	maxSpoolBytes        = 10 * 1024 * 1024
	trimSpoolBytes       = 8 * 1024 * 1024
	maxSpoolFlushPerTick = 50
	maxResponseBytes     = 64 * 1024
	requestTimeout       = 10 * time.Second
)

type httpStatusError struct {
	op     string
	status int
}

func (e *httpStatusError) Error() string {
	return fmt.Sprintf("%s rejected: status %d", e.op, e.status)
}

type deviceInfo struct {
	DeviceID    string `json:"device_id"`
	Fingerprint string `json:"fingerprint"`
	ServerURL   string `json:"server_url"`
}

// Client is a thin signed HTTP client for the CoreView API.
type Client struct {
	BaseURL            string
	HTTP               *http.Client
	AllowPlaintextHTTP bool
}

func NewClient(baseURL string) *Client {
	return &Client{
		BaseURL: strings.TrimRight(baseURL, "/"),
		HTTP: &http.Client{
			Timeout: requestTimeout,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
		AllowPlaintextHTTP: os.Getenv("COREVIEW_ALLOW_PLAINTEXT_HTTP") == "1",
	}
}

func (c *Client) validateServerURL() error {
	u, err := url.Parse(c.BaseURL)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return fmt.Errorf("invalid server URL %q", c.BaseURL)
	}
	if u.User != nil {
		return errors.New("server URL must not contain embedded credentials")
	}
	if u.RawQuery != "" || u.Fragment != "" {
		return errors.New("server URL must not contain query or fragment")
	}
	switch u.Scheme {
	case "https":
		return nil
	case "http":
		if c.AllowPlaintextHTTP || isLoopbackHost(u.Hostname()) {
			return nil
		}
		return fmt.Errorf("refusing plaintext HTTP to non-loopback %q (use HTTPS or set COREVIEW_ALLOW_PLAINTEXT_HTTP=1)", u.Host)
	default:
		return fmt.Errorf("unsupported server URL scheme %q", u.Scheme)
	}
}

func isLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func ensureDir(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	return restrictDirPermissions(dir)
}

func writeSecretFile(path string, data []byte) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	if runtime.GOOS != "windows" {
		if err := tmp.Chmod(0o600); err != nil {
			tmp.Close()
			return err
		}
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return err
	}
	cleanup = false
	if err := restrictFilePermissions(path); err != nil {
		return err
	}
	return nil
}

// loadKey reads an existing device keypair strictly without creating
// or modifying files on error.
func loadKey(dir string) (ed25519.PublicKey, ed25519.PrivateKey, error) {
	path := filepath.Join(dir, keyFileName)
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, err
	}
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

// loadOrCreateKey returns the device keypair, generating and storing
// it (owner-only) only when the key file does not yet exist.
func loadOrCreateKey(dir string) (ed25519.PublicKey, ed25519.PrivateKey, error) {
	pub, priv, err := loadKey(dir)
	if err == nil {
		return pub, priv, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, nil, err
	}
	pub, priv, err = ed25519.GenerateKey(nil)
	if err != nil {
		return nil, nil, err
	}
	encoded := base64.StdEncoding.EncodeToString(priv)
	if err := writeSecretFile(filepath.Join(dir, keyFileName), []byte(encoded)); err != nil {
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
	if err := c.validateServerURL(); err != nil {
		return deviceInfo{}, err
	}
	code = strings.TrimSpace(code)
	deviceName = strings.TrimSpace(deviceName)
	if code == "" || deviceName == "" {
		return deviceInfo{}, errors.New("enrollment code and device name must not be empty")
	}
	if _, err := loadDeviceInfo(dir); err == nil {
		return deviceInfo{}, fmt.Errorf("already enrolled; remove %s to re-enroll", filepath.Join(dir, deviceFileName))
	} else if !errors.Is(err, os.ErrNotExist) {
		return deviceInfo{}, fmt.Errorf("read %s: %w", deviceFileName, err)
	}
	if err := ensureDir(dir); err != nil {
		return deviceInfo{}, err
	}
	pub, priv, err := loadOrCreateKey(dir)
	if err != nil {
		return deviceInfo{}, err
	}
	pubB64 := protocol.EncodePublicKey(pub)
	body, err := json.Marshal(protocol.EnrollRequest{
		Code:         code,
		DeviceName:   deviceName,
		PublicKeyB64: pubB64,
		SignatureB64: protocol.SignEnroll(priv, code, deviceName, pubB64),
	})
	if err != nil {
		return deviceInfo{}, err
	}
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
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 512))
		return deviceInfo{}, &httpStatusError{op: "enroll", status: resp.StatusCode}
	}
	var out protocol.EnrollResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxResponseBytes)).Decode(&out); err != nil {
		return deviceInfo{}, err
	}
	info := deviceInfo{DeviceID: out.DeviceID, Fingerprint: out.Fingerprint, ServerURL: c.BaseURL}
	data, err := json.MarshalIndent(info, "", "  ")
	if err != nil {
		return deviceInfo{}, err
	}
	if err := writeSecretFile(filepath.Join(dir, deviceFileName), data); err != nil {
		return deviceInfo{}, err
	}
	return info, nil
}

// Ingest sends one signed report and returns the server ack
// (which carries the current report interval).
func (c *Client) Ingest(ctx context.Context, priv ed25519.PrivateKey, deviceID string, rep protocol.Report) (protocol.Ack, error) {
	if err := c.validateServerURL(); err != nil {
		return protocol.Ack{}, err
	}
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
		return protocol.Ack{}, &httpStatusError{op: "ingest", status: resp.StatusCode}
	}
	var ack protocol.Ack
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxResponseBytes)).Decode(&ack); err != nil {
		return protocol.Ack{}, err
	}
	return ack, nil
}

// SyncExtensions uploads the device's active extension manifests to the server.
func (c *Client) SyncExtensions(ctx context.Context, priv ed25519.PrivateKey, deviceID string, reqPayload protocol.ExtensionSyncRequest) (protocol.ExtensionSyncResponse, error) {
	if err := c.validateServerURL(); err != nil {
		return protocol.ExtensionSyncResponse{}, err
	}
	body, err := json.Marshal(reqPayload)
	if err != nil {
		return protocol.ExtensionSyncResponse{}, err
	}
	tsNano := time.Now().UnixNano()
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, c.BaseURL+"/api/v1/agent/extensions", bytes.NewReader(body))
	if err != nil {
		return protocol.ExtensionSyncResponse{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(protocol.HeaderDeviceID, deviceID)
	req.Header.Set(protocol.HeaderTimestamp, fmt.Sprint(tsNano))
	req.Header.Set(protocol.HeaderSignature, protocol.SignExtensionSync(priv, deviceID, tsNano, body))
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return protocol.ExtensionSyncResponse{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 512))
		return protocol.ExtensionSyncResponse{}, &httpStatusError{op: "sync_extensions", status: resp.StatusCode}
	}
	var out protocol.ExtensionSyncResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxResponseBytes)).Decode(&out); err != nil {
		return protocol.ExtensionSyncResponse{}, err
	}
	return out, nil
}

// Collector abstracts metric collection (see internal/collector).
type Collector interface {
	Collect() protocol.Report
}

// RunOptions configures optional local agent features such as extensions.
type RunOptions struct {
	ExtensionsDir string
}

// Run is the reporting loop. intervalOverride > 0 pins the interval
// locally (tests); otherwise the server-provided interval from each
// ack is honored, defaulting to protocol.DefaultIntervalSecond.
func Run(ctx context.Context, client *Client, dir string, col Collector, intervalOverride int, logger *slog.Logger) error {
	return RunWithOptions(ctx, client, dir, col, intervalOverride, RunOptions{
		ExtensionsDir: filepath.Join(dir, "extensions.d"),
	}, logger)
}

// RunWithOptions runs the agent reporting loop with explicit RunOptions.
func RunWithOptions(ctx context.Context, client *Client, dir string, col Collector, intervalOverride int, opts RunOptions, logger *slog.Logger) error {
	if logger == nil {
		logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	info, err := loadDeviceInfo(dir)
	if err != nil {
		return fmt.Errorf("not enrolled (missing %s): %w", deviceFileName, err)
	}
	_, priv, err := loadKey(dir)
	if err != nil {
		return fmt.Errorf("load identity key: %w", err)
	}
	if client.BaseURL == "" {
		client.BaseURL = strings.TrimRight(info.ServerURL, "/")
	}
	if err := client.validateServerURL(); err != nil {
		return err
	}
	extMgr, err := LoadExtensions(opts.ExtensionsDir, logger)
	if err != nil {
		logger.Warn("load extensions failed, continuing without extensions", "err", err)
		extMgr = &ExtensionManager{logger: logger, samples: map[string]protocol.ExtensionSample{}}
	}
	extCtx, extCancel := context.WithCancel(ctx)
	defer func() {
		extCancel()
		extMgr.Wait()
	}()
	extMgr.Start(extCtx)

	var lastExtSyncAttempt time.Time
	syncExts := func() {
		if time.Since(lastExtSyncAttempt) < 10*time.Second {
			return
		}
		lastExtSyncAttempt = time.Now()
		_, err := client.SyncExtensions(ctx, priv, info.DeviceID, protocol.ExtensionSyncRequest{
			ManifestHash: extMgr.Hash(),
			Extensions:   extMgr.Manifests(),
		})
		if err != nil && ctx.Err() == nil {
			logger.Warn("sync extensions failed", "err", err)
		}
	}
	if extMgr.Hash() != "" {
		syncExts()
	}

	spoolPath := filepath.Join(dir, spoolFileName)
	interval := protocol.DefaultIntervalSecond
	if intervalOverride > 0 {
		interval = intervalOverride
	}
	logger.Info("agent reporting loop started", "device_id", info.DeviceID,
		"fingerprint", info.Fingerprint, "interval_seconds", interval,
		"extensions", len(extMgr.Manifests()))

	var seq uint64
	for {
		// 1) Collect current report before attempting network I/O.
		seq++
		rep := col.Collect()
		rep.Seq = seq
		if hash, samples := extMgr.Snapshot(); hash != "" || len(samples) > 0 {
			rep.ExtensionsHash = hash
			rep.Extensions = samples
		}

		// 2) Flush the offline spool, oldest first (capped per tick).
		ack, flushed, moreSpool, ferr := flushSpool(ctx, client, priv, info.DeviceID, spoolPath)
		if ferr != nil {
			if ctx.Err() != nil {
				return nil
			}
			logger.Warn("spool flush failed, spooling live report", "err", ferr)
			if serr := appendSpool(spoolPath, rep); serr != nil {
				logger.Error("spool append failed", "err", serr)
			}
		} else {
			if flushed && ack.SyncExtensions {
				syncExts()
			}
			if flushed && intervalOverride <= 0 {
				if next := clampInterval(ack.IntervalSeconds); next > 0 && next != interval {
					interval = next
					logger.Info("report interval updated by server", "interval_seconds", interval)
				}
			}
			if moreSpool {
				// Preserve chronological FIFO order across bounded flush ticks.
				if serr := appendSpool(spoolPath, rep); serr != nil {
					logger.Error("spool append failed", "err", serr)
				}
			} else {
				// 3) Send live report directly when spool is empty.
				liveAck, ierr := client.Ingest(ctx, priv, info.DeviceID, rep)
				if ierr != nil {
					if ctx.Err() != nil {
						return nil
					}
					logger.Warn("ingest failed, spooling report", "err", ierr)
					if serr := appendSpool(spoolPath, rep); serr != nil {
						logger.Error("spool append failed", "err", serr)
					}
				} else {
					if liveAck.SyncExtensions {
						syncExts()
					}
					if intervalOverride <= 0 {
						if next := clampInterval(liveAck.IntervalSeconds); next > 0 && next != interval {
							interval = next
							logger.Info("report interval updated by server", "interval_seconds", interval)
						}
					}
				}
			}
		}

		select {
		case <-ctx.Done():
			return nil
		case <-time.After(time.Duration(interval) * time.Second):
		}
	}
}

func clampInterval(sec int) int {
	if sec < protocol.MinIntervalSeconds {
		return 0
	}
	if sec > protocol.MaxIntervalSeconds {
		return protocol.MaxIntervalSeconds
	}
	return sec
}

func flushSpool(ctx context.Context, client *Client, priv ed25519.PrivateKey, deviceID, spoolPath string) (protocol.Ack, bool, bool, error) {
	f, err := os.Open(spoolPath)
	if err != nil {
		if os.IsNotExist(err) {
			return protocol.Ack{}, false, false, nil
		}
		return protocol.Ack{}, false, false, err
	}
	data, err := io.ReadAll(io.LimitReader(f, maxSpoolBytes+64*1024))
	_ = f.Close()
	if err != nil {
		return protocol.Ack{}, false, false, err
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	var ack protocol.Ack
	sent := 0
	var remaining []string
	for i, line := range lines {
		if ctx.Err() != nil {
			remaining = append(remaining, lines[i:]...)
			_ = rewriteSpool(spoolPath, remaining)
			return ack, sent > 0, len(remaining) > 0, ctx.Err()
		}
		if strings.TrimSpace(line) == "" {
			continue
		}
		if sent >= maxSpoolFlushPerTick {
			remaining = append(remaining, lines[i:]...)
			if err := rewriteSpool(spoolPath, remaining); err != nil {
				return ack, sent > 0, true, err
			}
			return ack, sent > 0, true, nil
		}
		var rep protocol.Report
		if err := json.Unmarshal([]byte(line), &rep); err != nil {
			continue // corrupt line: drop it rather than poison the spool
		}
		a, err := client.Ingest(ctx, priv, deviceID, rep)
		if err != nil {
			var stErr *httpStatusError
			if errors.As(err, &stErr) && stErr.status == http.StatusBadRequest {
				continue // drop permanent 400 poison pill so later reports flush
			}
			remaining = append(remaining, lines[i:]...)
			if rerr := rewriteSpool(spoolPath, remaining); rerr != nil {
				return ack, sent > 0, true, rerr
			}
			return ack, sent > 0, true, err
		}
		ack = a
		sent++
	}
	_ = os.Remove(spoolPath)
	return ack, sent > 0, false, nil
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
	// Enforce the size cap with low-water trim so each subsequent append does not rewrite the full spool.
	if st, err := os.Stat(path); err == nil && st.Size() > maxSpoolBytes {
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		lines := strings.Split(strings.TrimSpace(string(data)), "\n")
		for len(lines) > 0 && totalBytes(lines) > trimSpoolBytes {
			lines = lines[1:]
		}
		return rewriteSpool(path, lines)
	}
	return nil
}

func rewriteSpool(path string, lines []string) error {
	if len(lines) == 0 {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	return writeSecretFile(path, []byte(strings.Join(lines, "\n")+"\n"))
}

func totalBytes(lines []string) int {
	n := 0
	for _, l := range lines {
		n += len(l) + 1
	}
	return n
}
