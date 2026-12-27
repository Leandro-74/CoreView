package agent

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func writeExtManifest(t *testing.T, extDir, id, mode, execRel string) {
	t.Helper()
	if err := os.MkdirAll(extDir, 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := map[string]any{
		"schema_version":   1,
		"id":               id,
		"name":             "Test Ext",
		"mode":             mode,
		"exec":             execRel,
		"interval_seconds": 1,
		"timeout_seconds":  1,
		"metrics": []map[string]any{
			{"key": "temp_c", "label": "Temp", "unit": "°C", "kind": "gauge"},
			{"key": "note", "label": "Note", "kind": "string"},
		},
		"widget": map[string]any{
			"title":         "Test Widget",
			"default_width": 1,
			"blocks": []map[string]any{
				{"type": "stat", "metric": "temp_c"},
				{"type": "key_value", "metrics": []string{"note"}},
			},
		},
	}
	b, _ := json.Marshal(manifest)
	if err := os.WriteFile(filepath.Join(extDir, "manifest.json"), b, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestExtensionLoadSecurityChecks(t *testing.T) {
	root := t.TempDir()

	// Traversal outside extension dir must be skipped.
	writeExtManifest(t, filepath.Join(root, "bad-escape"), "bad-escape", "oneshot", "../outside.sh")
	if err := os.WriteFile(filepath.Join(root, "outside.sh"), []byte("#!/bin/sh\necho '{}'"), 0o755); err != nil {
		t.Fatal(err)
	}

	if runtime.GOOS != "windows" {
		// World-writable directory must be skipped on Unix.
		wwDir := filepath.Join(root, "world-write")
		writeExtManifest(t, wwDir, "world-write", "oneshot", "./run.sh")
		if err := os.WriteFile(filepath.Join(wwDir, "run.sh"), []byte("#!/bin/sh\necho '{}'"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(wwDir, 0o777); err != nil {
			t.Fatal(err)
		}
	}

	mgr, err := LoadExtensions(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(mgr.Manifests()) != 0 {
		t.Fatalf("unsafe extensions loaded: %+v", mgr.Manifests())
	}
}

func TestExtensionOneshotAndPersistentRunners(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell script test")
	}
	root := t.TempDir()

	// 1) Oneshot extension
	oneDir := filepath.Join(root, "one-ext")
	writeExtManifest(t, oneDir, "one-ext", "oneshot", "./collect.sh")
	oneScript := "#!/bin/sh\necho '{\"values\":{\"temp_c\":41.5,\"note\":\"ok\"}}'\n"
	if err := os.WriteFile(filepath.Join(oneDir, "collect.sh"), []byte(oneScript), 0o755); err != nil {
		t.Fatal(err)
	}

	// 2) Persistent NDJSON extension
	persDir := filepath.Join(root, "pers-ext")
	writeExtManifest(t, persDir, "pers-ext", "persistent", "./daemon.sh")
	persScript := "#!/bin/sh\nwhile IFS= read -r line; do\n  echo '{\"values\":{\"temp_c\":55.0,\"note\":\"live\"}}'\ndone\n"
	if err := os.WriteFile(filepath.Join(persDir, "daemon.sh"), []byte(persScript), 0o755); err != nil {
		t.Fatal(err)
	}

	mgr, err := LoadExtensions(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(mgr.Manifests()) != 2 || mgr.Hash() == "" {
		t.Fatalf("loaded=%d hash=%q", len(mgr.Manifests()), mgr.Hash())
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	mgr.Start(ctx)

	deadline := time.Now().Add(4 * time.Second)
	for {
		_, samples := mgr.Snapshot()
		s1, ok1 := samples["one-ext"]
		s2, ok2 := samples["pers-ext"]
		if ok1 && ok2 && s1.Error == "" && s2.Error == "" &&
			s1.Values["temp_c"] == 41.5 && s2.Values["temp_c"] == 55.0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("extensions did not produce expected samples: %+v", samples)
		}
		time.Sleep(50 * time.Millisecond)
	}
	cancel()
	mgr.Wait()
}
