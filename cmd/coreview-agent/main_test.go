package main

import (
	"os"
	"path/filepath"
	"testing"

	"coreview/internal/agent"
)

func TestResolveServiceInstallDataDir(t *testing.T) {
	explicit := "/custom/agent-data"
	if got := resolveServiceInstallDataDir(explicit, false); got != explicit {
		t.Fatalf("explicit system mode = %q, want %q", got, explicit)
	}
	if got := resolveServiceInstallDataDir(explicit, true); got != explicit {
		t.Fatalf("explicit user mode = %q, want %q", got, explicit)
	}

	if got := resolveServiceInstallDataDir("", false); got != agent.DefaultServiceDataDir() {
		t.Fatalf("empty system mode = %q, want %q", got, agent.DefaultServiceDataDir())
	}

	xdg := t.TempDir()
	t.Setenv("COREVIEW_AGENT_DATA_DIR", "")
	t.Setenv("XDG_CONFIG_HOME", xdg)
	t.Setenv("AppData", xdg)
	wantUser := filepath.Join(xdg, "coreview-agent")
	if got := resolveServiceInstallDataDir("", true); got != wantUser {
		t.Fatalf("empty user mode = %q, want %q", got, wantUser)
	}

	envDir := "/env/coreview-agent"
	t.Setenv("COREVIEW_AGENT_DATA_DIR", envDir)
	if got := resolveServiceInstallDataDir("", true); got != envDir {
		t.Fatalf("env user mode = %q, want %q", got, envDir)
	}
}

func TestReadEnrollmentCode(t *testing.T) {
	t.Setenv("COREVIEW_ENROLL_CODE", "env-secret")

	if got, err := readEnrollmentCode(" flag-secret ", ""); err != nil || got != "flag-secret" {
		t.Fatalf("flag code = %q, %v", got, err)
	}

	dir := t.TempDir()
	codePath := filepath.Join(dir, "code.txt")
	if err := os.WriteFile(codePath, []byte("  file-secret-123 \n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := readEnrollmentCode("", codePath); err != nil || got != "file-secret-123" {
		t.Fatalf("file code = %q, %v", got, err)
	}

	if _, err := readEnrollmentCode("", filepath.Join(dir, "missing.txt")); err == nil {
		t.Fatal("missing code file should fail")
	}

	if got, err := readEnrollmentCode("", ""); err != nil || got != "env-secret" {
		t.Fatalf("env code = %q, %v", got, err)
	}
}
