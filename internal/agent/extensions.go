package agent

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"coreview/internal/protocol"
)

const maxExtensionOutputBytes = 16 * 1024

type loadedExtension struct {
	manifest protocol.LocalExtensionManifest
	dir      string
	execPath string
	kinds    map[string]string
}

type extensionOutput struct {
	Values map[string]any `json:"values"`
	Error  string         `json:"error,omitempty"`
}

// ExtensionManager discovers and runs local extensions under extensions.d/.
type ExtensionManager struct {
	exts    []loadedExtension
	synced  []protocol.ExtensionManifest
	hash    string
	logger  *slog.Logger
	mu      sync.RWMutex
	samples map[string]protocol.ExtensionSample
	wg      sync.WaitGroup
}

// LoadExtensions reads and validates extensions from rootDir.
// Missing rootDir is not an error and returns an empty manager.
func LoadExtensions(rootDir string, logger *slog.Logger) (*ExtensionManager, error) {
	if logger == nil {
		logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	mgr := &ExtensionManager{
		logger:  logger,
		samples: make(map[string]protocol.ExtensionSample),
	}
	if rootDir == "" {
		return mgr, nil
	}
	entries, err := os.ReadDir(rootDir)
	if err != nil {
		if os.IsNotExist(err) {
			return mgr, nil
		}
		return nil, err
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
	seen := make(map[string]bool)
	for _, ent := range entries {
		if !ent.IsDir() {
			continue
		}
		if len(mgr.exts) >= protocol.MaxExtensionsPerDevice {
			logger.Warn("extension limit reached, ignoring remaining directories", "max", protocol.MaxExtensionsPerDevice)
			break
		}
		extDir := filepath.Join(rootDir, ent.Name())
		loaded, err := loadOneExtension(extDir, ent.Name())
		if err != nil {
			logger.Warn("skipping invalid extension", "dir", ent.Name(), "err", err)
			continue
		}
		if seen[loaded.manifest.ID] {
			logger.Warn("skipping duplicate extension id", "id", loaded.manifest.ID, "dir", ent.Name())
			continue
		}
		seen[loaded.manifest.ID] = true
		mgr.exts = append(mgr.exts, loaded)
		mgr.synced = append(mgr.synced, loaded.manifest.ExtensionManifest)
	}
	hash, err := protocol.ComputeExtensionsHash(mgr.synced)
	if err != nil {
		return nil, err
	}
	mgr.hash = hash
	return mgr, nil
}

func loadOneExtension(extDir, dirName string) (loadedExtension, error) {
	manifestPath := filepath.Join(extDir, "manifest.json")
	raw, err := os.ReadFile(manifestPath)
	if err != nil {
		return loadedExtension{}, err
	}
	var local protocol.LocalExtensionManifest
	if err := json.Unmarshal(raw, &local); err != nil {
		return loadedExtension{}, fmt.Errorf("parse manifest.json: %w", err)
	}
	local.ExtensionManifest = protocol.NormalizeExtensionManifest(local.ExtensionManifest)
	if err := protocol.ValidateExtensionManifest(local.ExtensionManifest); err != nil {
		return loadedExtension{}, err
	}
	if local.ID != dirName {
		return loadedExtension{}, fmt.Errorf("manifest id %q must match directory %q", local.ID, dirName)
	}
	execRel := strings.TrimSpace(local.Exec)
	if execRel == "" || filepath.IsAbs(execRel) {
		return loadedExtension{}, errors.New("exec must be a non-empty relative path")
	}
	realExtDir, err := filepath.EvalSymlinks(extDir)
	if err != nil {
		return loadedExtension{}, fmt.Errorf("resolve extension dir: %w", err)
	}
	candidate := filepath.Join(realExtDir, execRel)
	realExec, err := filepath.EvalSymlinks(candidate)
	if err != nil {
		return loadedExtension{}, fmt.Errorf("resolve exec %q: %w", execRel, err)
	}
	rel, err := filepath.Rel(realExtDir, realExec)
	if err != nil || rel == "." || strings.HasPrefix(rel, "..") {
		return loadedExtension{}, errors.New("exec escapes extension directory")
	}
	if err := checkExtensionPermissions(realExtDir, realExec); err != nil {
		return loadedExtension{}, err
	}
	kinds := make(map[string]string, len(local.Metrics))
	for _, m := range local.Metrics {
		kinds[m.Key] = m.Kind
	}
	return loadedExtension{
		manifest: local,
		dir:      realExtDir,
		execPath: realExec,
		kinds:    kinds,
	}, nil
}

func (m *ExtensionManager) Hash() string { return m.hash }

func (m *ExtensionManager) Manifests() []protocol.ExtensionManifest {
	out := make([]protocol.ExtensionManifest, len(m.synced))
	copy(out, m.synced)
	return out
}

func (m *ExtensionManager) Start(ctx context.Context) {
	for _, ext := range m.exts {
		ext := ext
		m.wg.Add(1)
		go func() {
			defer m.wg.Done()
			if ext.manifest.Mode == "persistent" {
				m.runPersistent(ctx, ext)
			} else {
				m.runOneshot(ctx, ext)
			}
		}()
	}
}

func (m *ExtensionManager) Wait() {
	m.wg.Wait()
}

func (m *ExtensionManager) Snapshot() (string, map[string]protocol.ExtensionSample) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.hash == "" && len(m.samples) == 0 {
		return "", nil
	}
	out := make(map[string]protocol.ExtensionSample, len(m.samples))
	for id, s := range m.samples {
		cp := protocol.ExtensionSample{
			Error: s.Error,
		}
		if s.CollectedAt != nil {
			t := *s.CollectedAt
			cp.CollectedAt = &t
		}
		if len(s.Values) > 0 {
			cp.Values = make(map[string]any, len(s.Values))
			for k, v := range s.Values {
				cp.Values[k] = v
			}
		}
		out[id] = cp
	}
	return m.hash, out
}

func (m *ExtensionManager) setSample(id string, sample protocol.ExtensionSample) {
	m.mu.Lock()
	m.samples[id] = sample
	m.mu.Unlock()
}

func (m *ExtensionManager) setError(id string, errMsg string) {
	now := time.Now().UTC()
	if len(errMsg) > protocol.MaxExtensionErrorLen {
		errMsg = errMsg[:protocol.MaxExtensionErrorLen]
	}
	m.mu.Lock()
	prev := m.samples[id]
	m.samples[id] = protocol.ExtensionSample{
		CollectedAt: &now,
		Values:      prev.Values,
		Error:       errMsg,
	}
	m.mu.Unlock()
}

func (m *ExtensionManager) runOneshot(ctx context.Context, ext loadedExtension) {
	interval := time.Duration(ext.manifest.IntervalSeconds) * time.Second
	for {
		sample, err := collectOneshot(ctx, ext)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			m.setError(ext.manifest.ID, err.Error())
		} else {
			m.setSample(ext.manifest.ID, sample)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(interval):
		}
	}
}

func collectOneshot(parent context.Context, ext loadedExtension) (protocol.ExtensionSample, error) {
	timeout := time.Duration(ext.manifest.TimeoutSeconds) * time.Second
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, ext.execPath, ext.manifest.Args...)
	cmd.Dir = ext.dir
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	cmd.Stdout = &limitedBuffer{buf: &stdout, max: maxExtensionOutputBytes + 1}
	cmd.Stderr = &limitedBuffer{buf: &stderr, max: 512}
	if err := cmd.Run(); err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return protocol.ExtensionSample{}, errors.New("collection timed out")
		}
		msg := strings.TrimSpace(stderr.String())
		if msg != "" {
			return protocol.ExtensionSample{}, fmt.Errorf("%v: %s", err, msg)
		}
		return protocol.ExtensionSample{}, err
	}
	if stdout.Len() > maxExtensionOutputBytes {
		return protocol.ExtensionSample{}, errors.New("stdout exceeded 16 KiB limit")
	}
	return parseExtensionPayload(stdout.Bytes(), ext.kinds)
}

func (m *ExtensionManager) runPersistent(ctx context.Context, ext loadedExtension) {
	interval := time.Duration(ext.manifest.IntervalSeconds) * time.Second
	timeout := time.Duration(ext.manifest.TimeoutSeconds) * time.Second
	backoff := time.Second

	for {
		if ctx.Err() != nil {
			return
		}
		err := m.runPersistentSession(ctx, ext, interval, timeout)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			m.setError(ext.manifest.ID, err.Error())
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
		backoff *= 2
		if backoff > 30*time.Second {
			backoff = 30 * time.Second
		}
	}
}

func (m *ExtensionManager) runPersistentSession(ctx context.Context, ext loadedExtension, interval, timeout time.Duration) error {
	cmd := exec.CommandContext(ctx, ext.execPath, ext.manifest.Args...)
	cmd.Dir = ext.dir
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}

	lineCh := make(chan string, 1)
	errCh := make(chan error, 1)
	go func() {
		reader := bufio.NewReaderSize(stdout, maxExtensionOutputBytes+1024)
		for {
			line, rerr := reader.ReadString('\n')
			if len(line) > maxExtensionOutputBytes {
				errCh <- errors.New("stdout line exceeded 16 KiB limit")
				return
			}
			if rerr != nil {
				if trimmed := strings.TrimSpace(line); trimmed != "" && rerr == io.EOF {
					lineCh <- trimmed
				}
				errCh <- rerr
				return
			}
			trimmed := strings.TrimSpace(line)
			if trimmed == "" {
				continue
			}
			select {
			case lineCh <- trimmed:
			case <-ctx.Done():
				return
			}
		}
	}()

	cleanup := func() {
		_ = stdin.Close()
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		_ = cmd.Wait()
	}

	for {
		if _, werr := io.WriteString(stdin, "{\"cmd\":\"collect\"}\n"); werr != nil {
			cleanup()
			return werr
		}
		timer := time.NewTimer(timeout)
		select {
		case <-ctx.Done():
			timer.Stop()
			cleanup()
			return ctx.Err()
		case rerr := <-errCh:
			timer.Stop()
			cleanup()
			return fmt.Errorf("persistent process exited: %w", rerr)
		case <-timer.C:
			cleanup()
			return errors.New("persistent collection timed out")
		case line := <-lineCh:
			timer.Stop()
			sample, perr := parseExtensionPayload([]byte(line), ext.kinds)
			if perr != nil {
				m.setError(ext.manifest.ID, perr.Error())
			} else {
				m.setSample(ext.manifest.ID, sample)
			}
		}
		select {
		case <-ctx.Done():
			cleanup()
			return ctx.Err()
		case <-time.After(interval):
		}
	}
}

func parseExtensionPayload(raw []byte, kinds map[string]string) (protocol.ExtensionSample, error) {
	var out extensionOutput
	if err := json.Unmarshal(bytes.TrimSpace(raw), &out); err != nil {
		return protocol.ExtensionSample{}, fmt.Errorf("invalid extension JSON: %w", err)
	}
	now := time.Now().UTC()
	values := make(map[string]any, len(out.Values))
	for k, v := range out.Values {
		kind, known := kinds[k]
		if !known {
			continue
		}
		switch kind {
		case "string":
			if s, ok := v.(string); ok {
				if len(s) > protocol.MaxExtensionStringValueLen {
					s = s[:protocol.MaxExtensionStringValueLen]
				}
				values[k] = s
			}
		default: // gauge or counter
			if f, ok := v.(float64); ok && !math.IsNaN(f) && !math.IsInf(f, 0) {
				values[k] = f
			}
		}
	}
	errStr := strings.TrimSpace(out.Error)
	if len(errStr) > protocol.MaxExtensionErrorLen {
		errStr = errStr[:protocol.MaxExtensionErrorLen]
	}
	return protocol.ExtensionSample{
		CollectedAt: &now,
		Values:      values,
		Error:       errStr,
	}, nil
}

type limitedBuffer struct {
	buf *bytes.Buffer
	max int
}

func (l *limitedBuffer) Write(p []byte) (int, error) {
	if l.buf.Len() < l.max {
		remain := l.max - l.buf.Len()
		if len(p) > remain {
			l.buf.Write(p[:remain])
		} else {
			l.buf.Write(p)
		}
	}
	return len(p), nil
}
