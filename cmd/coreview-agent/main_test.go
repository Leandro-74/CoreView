package main

import (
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
