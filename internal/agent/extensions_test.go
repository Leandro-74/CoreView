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

	if runtime.GOOS != "windows" {
		// Symlinked manifest.json must be rejected.
		symDir := filepath.Join(root, "sym-manifest")
		if err := os.MkdirAll(symDir, 0o755); err != nil {
			t.Fatal(err)
		}
		target := filepath.Join(t.TempDir(), "real.json")
		if err := os.WriteFile(target, []byte(`{"schema_version":1,"id":"sym-manifest","name":"S","exec":"./run.sh","metrics":[{"key":"x","label":"X"}],"widget":{"blocks":[{"type":"stat","metric":"x"}]}}`), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, filepath.Join(symDir, "manifest.json")); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(symDir, "run.sh"), []byte("#!/bin/sh\necho '{}'"), 0o755); err != nil {
			t.Fatal(err)
		}
		mgr2, err := LoadExtensions(root, nil)
		if err != nil {
			t.Fatal(err)
		}
		if len(mgr2.Manifests()) != 0 {
			t.Fatalf("symlinked manifest loaded: %+v", mgr2.Manifests())
		}

		// World-writable extensions root directory skips all extensions.
		wwRoot := t.TempDir()
		if err := os.Chmod(wwRoot, 0o777); err != nil {
			t.Fatal(err)
		}
		goodInBadRoot := filepath.Join(wwRoot, "ok-ext")
		writeExtManifest(t, goodInBadRoot, "ok-ext", "oneshot", "./run.sh")
		if err := os.WriteFile(filepath.Join(goodInBadRoot, "run.sh"), []byte("#!/bin/sh\necho '{}'"), 0o755); err != nil {
			t.Fatal(err)
		}
		mgr3, err := LoadExtensions(wwRoot, nil)
		if err != nil {
			t.Fatal(err)
		}
		if len(mgr3.Manifests()) != 0 {
			t.Fatalf("extensions loaded from world-writable root: %+v", mgr3.Manifests())
		}
	}
}

func TestExtensionSanitizedEnvAndOversizedPersistentLine(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell script test")
	}
	t.Setenv("COREVIEW_ENROLL_CODE", "super-secret-do-not-leak")
	root := t.TempDir()

	// 1) Oneshot verifying COREVIEW_* env var is scrubbed.
	envDir := filepath.Join(root, "env-check")
	writeExtManifest(t, envDir, "env-check", "oneshot", "./env.sh")
	envScript := "#!/bin/sh\nprintf '{\"values\":{\"temp_c\":1,\"note\":\"%s\"}}\\n' \"${COREVIEW_ENROLL_CODE:-clean}\"\n"
	if err := os.WriteFile(filepath.Join(envDir, "env.sh"), []byte(envScript), 0o755); err != nil {
		t.Fatal(err)
	}

	// 2) Persistent emitting oversized line (>16 KiB) must fail cleanly without OOM.
	bigDir := filepath.Join(root, "big-pers")
	writeExtManifest(t, bigDir, "big-pers", "persistent", "./big.sh")
	bigScript := "#!/bin/sh\nwhile IFS= read -r line; do\n  head -c 24576 /dev/zero | tr '\\0' 'a'\n  echo ''\ndone\n"
	if err := os.WriteFile(filepath.Join(bigDir, "big.sh"), []byte(bigScript), 0o755); err != nil {
		t.Fatal(err)
	}

	mgr, err := LoadExtensions(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	mgr.Start(ctx)

	deadline := time.Now().Add(4 * time.Second)
	for {
		_, samples := mgr.Snapshot()
		sEnv, okEnv := samples["env-check"]
		sBig, okBig := samples["big-pers"]
		if okEnv && okBig && sEnv.Values["note"] == "clean" && sBig.Error != "" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("unexpected env/oversized samples: %+v", samples)
		}
		time.Sleep(50 * time.Millisecond)
	}
	cancel()
	mgr.Wait()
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
