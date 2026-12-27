package agent

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRenderSystemdUnit(t *testing.T) {
	sysUnit := renderSystemdUnit("/usr/local/bin/coreview-agent", "/var/lib/coreview-agent", 0, false)
	for _, frag := range []string{
		"ExecStart=/usr/local/bin/coreview-agent run -data-dir /var/lib/coreview-agent",
		"Restart=on-failure",
		"ProtectSystem=strict",
		"ReadWritePaths=/var/lib/coreview-agent",
		"ProtectHome=true",
		"WantedBy=multi-user.target",
	} {
		if !strings.Contains(sysUnit, frag) {
			t.Fatalf("system unit missing %q:\n%s", frag, sysUnit)
		}
	}
	if strings.Contains(sysUnit, "-interval-seconds") {
		t.Fatalf("system unit must not pin interval when 0:\n%s", sysUnit)
	}

	usrUnit := renderSystemdUnit("/opt/my agent/coreview-agent", "/home/u/.config/coreview-agent", 30, true)
	for _, frag := range []string{
		`ExecStart="/opt/my agent/coreview-agent" run -data-dir /home/u/.config/coreview-agent -interval-seconds 30`,
		"WantedBy=default.target",
	} {
		if !strings.Contains(usrUnit, frag) {
			t.Fatalf("user unit missing %q:\n%s", frag, usrUnit)
		}
	}
	if strings.Contains(usrUnit, "ProtectHome=true") {
		t.Fatalf("user unit must not enable ProtectHome (data dir lives under home):\n%s", usrUnit)
	}

	quoted := quoteSystemdArg("/tmp/a\nb%n$HOME")
	if strings.ContainsAny(quoted, "\r\n") || !strings.Contains(quoted, "%%n") || !strings.Contains(quoted, "$$HOME") {
		t.Fatalf("quoteSystemdArg failed to neutralize newline/specifiers: %q", quoted)
	}
}

type systemctlRecorder struct {
	calls [][]string
	err   error
}

func (r *systemctlRecorder) run(ctx context.Context, args ...string) (string, error) {
	r.calls = append(r.calls, append([]string(nil), args...))
	if r.err != nil {
		return "stub systemctl failure", r.err
	}
	for _, a := range args {
		if a == "is-active" {
			return "active\n", nil
		}
		if a == "is-enabled" {
			return "enabled\n", nil
		}
	}
	return "", nil
}

func withStubbedSystemctl(t *testing.T, rec *systemctlRecorder) {
	t.Helper()
	orig := runSystemctl
	runSystemctl = rec.run
	t.Cleanup(func() { runSystemctl = orig })
}

func writeEnrolled(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "device.json"), []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestInstallUninstallStatusUserService(t *testing.T) {
	xdg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", xdg)
	dataDir := filepath.Join(t.TempDir(), "agent-data")
	writeEnrolled(t, dataDir)

	rec := &systemctlRecorder{}
	withStubbedSystemctl(t, rec)

	ctx := context.Background()
	opts := ServiceInstallOptions{DataDir: dataDir, ExePath: "/usr/local/bin/coreview-agent", UserMode: true}
	if err := InstallService(ctx, opts); err != nil {
		t.Fatalf("InstallService: %v", err)
	}
	unitPath := filepath.Join(xdg, "systemd", "user", systemdUnitName)
	content, err := os.ReadFile(unitPath)
	if err != nil {
		t.Fatalf("unit file not written: %v", err)
	}
	if !strings.Contains(string(content), "ExecStart=/usr/local/bin/coreview-agent run -data-dir "+dataDir) {
		t.Fatalf("unexpected unit content:\n%s", content)
	}
	wantCalls := []string{
		"--user daemon-reload",
		"--user enable coreview-agent.service",
		"--user restart coreview-agent.service",
	}
	if len(rec.calls) != len(wantCalls) {
		t.Fatalf("systemctl calls = %v, want %v", rec.calls, wantCalls)
	}
	for i, want := range wantCalls {
		if got := strings.Join(rec.calls[i], " "); got != want {
			t.Fatalf("systemctl call %d = %q, want %q", i, got, want)
		}
	}

	// Idempotent reinstall rewrites the unit and restarts the service
	// so updated options take effect immediately.
	rec.calls = nil
	if err := InstallService(ctx, opts); err != nil {
		t.Fatalf("second InstallService: %v", err)
	}
	if len(rec.calls) != len(wantCalls) {
		t.Fatalf("second install systemctl calls = %v, want %v", rec.calls, wantCalls)
	}
	for i, want := range wantCalls {
		if got := strings.Join(rec.calls[i], " "); got != want {
			t.Fatalf("second install systemctl call %d = %q, want %q", i, got, want)
		}
	}

	status, err := ServiceStatus(ctx, true)
	if err != nil {
		t.Fatalf("ServiceStatus: %v", err)
	}
	if status != "active (enabled)" {
		t.Fatalf("status = %q, want %q", status, "active (enabled)")
	}

	rec.calls = nil
	if err := UninstallService(ctx, true); err != nil {
		t.Fatalf("UninstallService: %v", err)
	}
	if _, err := os.Stat(unitPath); !os.IsNotExist(err) {
		t.Fatalf("unit file still present after uninstall (stat err=%v)", err)
	}
	joined := ""
	for _, c := range rec.calls {
		joined += strings.Join(c, " ") + ";"
	}
	if !strings.Contains(joined, "--user disable --now coreview-agent.service") {
		t.Fatalf("uninstall calls = %v, want disable --now", rec.calls)
	}

	// Second uninstall is a no-op success; status reports not installed.
	if err := UninstallService(ctx, true); err != nil {
		t.Fatalf("second UninstallService: %v", err)
	}
	status, err = ServiceStatus(ctx, true)
	if err != nil || status != "not installed" {
		t.Fatalf("status after uninstall = %q, %v; want not installed", status, err)
	}
}

func TestInstallServiceRequiresEnrollmentAndRoot(t *testing.T) {
	rec := &systemctlRecorder{}
	withStubbedSystemctl(t, rec)

	dataDir := t.TempDir() // no device.json
	err := InstallService(context.Background(), ServiceInstallOptions{DataDir: dataDir, UserMode: true})
	if err == nil || !strings.Contains(err.Error(), "not enrolled") {
		t.Fatalf("install without enrollment err = %v, want not enrolled", err)
	}
	if os.Geteuid() != 0 {
		err := InstallService(context.Background(), ServiceInstallOptions{DataDir: dataDir, UserMode: false})
		if err == nil || !strings.Contains(err.Error(), "requires root") {
			t.Fatalf("system install as non-root err = %v, want requires root", err)
		}
	}
	if len(rec.calls) != 0 {
		t.Fatalf("systemctl must not run when validation fails, calls=%v", rec.calls)
	}
}
