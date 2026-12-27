package agent

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const (
	systemdUnitName = "coreview-agent.service"
	systemdDataDir  = "/var/lib/coreview-agent"
)

// systemUnitDirPath is a var so tests can redirect system units.
var systemUnitDirPath = "/etc/systemd/system"

// runSystemctl executes systemctl from a trusted system location and returns its combined output.
// Replaced by tests to avoid touching the real service manager.
var runSystemctl = func(ctx context.Context, args ...string) (string, error) {
	bin := "systemctl"
	for _, cand := range []string{"/usr/bin/systemctl", "/bin/systemctl"} {
		if info, err := os.Lstat(cand); err == nil && info.Mode().IsRegular() {
			bin = cand
			break
		}
	}
	out, err := exec.CommandContext(ctx, bin, args...).CombinedOutput()
	return string(out), err
}

// DefaultServiceDataDir returns the data directory used by the
// system service on Linux.
func DefaultServiceDataDir() string { return systemdDataDir }

// MaybeRunService is a no-op on Linux: systemd starts the agent via
// the normal CLI path.
func MaybeRunService(dataDir string, intervalSeconds int) (bool, error) {
	return false, nil
}

func systemdScopeArgs(userMode bool) []string {
	if userMode {
		return []string{"--user"}
	}
	return nil
}

func systemdUnitDir(userMode bool) (string, error) {
	if !userMode {
		return systemUnitDirPath, nil
	}
	configDir, err := os.UserConfigDir()
	if err != nil || configDir == "" {
		return "", fmt.Errorf("locate per-user systemd directory: %w", err)
	}
	return filepath.Join(configDir, "systemd", "user"), nil
}

func requireServiceRoot(userMode bool) error {
	if !userMode && os.Geteuid() != 0 {
		return fmt.Errorf("system service install requires root (re-run with sudo, or use -user for a per-user service)")
	}
	return nil
}

// quoteSystemdArg quotes one ExecStart argument using systemd's
// double-quote rules when it contains whitespace, quotes, or specifiers.
func quoteSystemdArg(s string) string {
	s = strings.NewReplacer("\r", "", "\n", "", "\x00", "").Replace(s)
	escaped := strings.NewReplacer(`\`, `\\`, `"`, `\"`, `%`, `%%`, `$`, `$$`).Replace(s)
	if escaped != "" && !strings.ContainsAny(s, " \t\"'\\") && escaped == s {
		return s
	}
	return `"` + escaped + `"`
}

func renderSystemdUnit(exePath, dataDir string, intervalSeconds int, userMode bool) string {
	execStart := quoteSystemdArg(exePath) + " run -data-dir " + quoteSystemdArg(dataDir)
	if intervalSeconds > 0 {
		execStart += fmt.Sprintf(" -interval-seconds %d", intervalSeconds)
	}
	protectHome := ""
	if !userMode {
		protectHome = "\nProtectHome=true"
	}
	wantedBy := "multi-user.target"
	if userMode {
		wantedBy = "default.target"
	}
	return fmt.Sprintf(`[Unit]
Description=CoreView Agent
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
ExecStart=%s
Restart=on-failure
RestartSec=2
ProtectSystem=strict
ReadWritePaths=%s%s
PrivateTmp=true
NoNewPrivileges=true

[Install]
WantedBy=%s
`, execStart, quoteSystemdArg(dataDir), protectHome, wantedBy)
}

func systemctlError(action string, out string, err error) error {
	out = strings.TrimSpace(out)
	if out != "" {
		return fmt.Errorf("%s: %s (%v)", action, out, err)
	}
	return fmt.Errorf("%s: %v", action, err)
}

// InstallService writes the systemd unit and enables+starts it.
// Idempotent: re-installing rewrites the unit and re-applies it.
func InstallService(ctx context.Context, opts ServiceInstallOptions) error {
	if err := requireServiceRoot(opts.UserMode); err != nil {
		return err
	}
	dataDir, err := absoluteDataDir(opts.DataDir)
	if err != nil {
		return err
	}
	if strings.ContainsAny(dataDir, "\r\n\x00") {
		return fmt.Errorf("invalid data directory path")
	}
	if err := requireEnrolled(dataDir); err != nil {
		return err
	}
	exePath, err := resolveServiceExePath(opts.ExePath)
	if err != nil {
		return err
	}
	if strings.ContainsAny(exePath, "\r\n\x00") {
		return fmt.Errorf("invalid executable path")
	}
	if !opts.UserMode {
		if info, err := os.Lstat(exePath); err == nil && info.Mode().Perm()&0o022 != 0 {
			return fmt.Errorf("refusing to register group/world-writable executable %s as root service", exePath)
		}
	}
	unitDir, err := systemdUnitDir(opts.UserMode)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(unitDir, 0o755); err != nil {
		return fmt.Errorf("create systemd unit directory: %w", err)
	}
	content := renderSystemdUnit(exePath, dataDir, opts.IntervalSeconds, opts.UserMode)
	unitPath := filepath.Join(unitDir, systemdUnitName)
	if err := os.WriteFile(unitPath, []byte(content), 0o644); err != nil {
		return fmt.Errorf("write systemd unit: %w", err)
	}
	scope := systemdScopeArgs(opts.UserMode)
	if out, err := runSystemctl(ctx, append(scope, "daemon-reload")...); err != nil {
		return systemctlError("systemctl daemon-reload", out, err)
	}
	if out, err := runSystemctl(ctx, append(scope, "enable", systemdUnitName)...); err != nil {
		return systemctlError("systemctl enable", out, err)
	}
	if out, err := runSystemctl(ctx, append(scope, "restart", systemdUnitName)...); err != nil {
		return systemctlError("systemctl restart", out, err)
	}
	return nil
}

// UninstallService disables the unit and removes its file.
// Idempotent: a missing unit is not an error.
func UninstallService(ctx context.Context, userMode bool) error {
	if err := requireServiceRoot(userMode); err != nil {
		return err
	}
	unitDir, err := systemdUnitDir(userMode)
	if err != nil {
		return err
	}
	scope := systemdScopeArgs(userMode)
	// Best effort: the unit may not be loaded at all.
	_, _ = runSystemctl(ctx, append(scope, "disable", "--now", systemdUnitName)...)
	unitPath := filepath.Join(unitDir, systemdUnitName)
	if err := os.Remove(unitPath); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("remove systemd unit: %w", err)
	}
	if out, err := runSystemctl(ctx, append(scope, "daemon-reload")...); err != nil {
		return systemctlError("systemctl daemon-reload", out, err)
	}
	return nil
}

// ServiceStatus reports "<active-state> (<enabled-state>)" or
// "not installed" when the unit file does not exist.
func ServiceStatus(ctx context.Context, userMode bool) (string, error) {
	unitDir, err := systemdUnitDir(userMode)
	if err != nil {
		return "", err
	}
	if _, err := os.Stat(filepath.Join(unitDir, systemdUnitName)); os.IsNotExist(err) {
		return "not installed", nil
	} else if err != nil {
		return "", fmt.Errorf("check systemd unit: %w", err)
	}
	scope := systemdScopeArgs(userMode)
	activeOut, _ := runSystemctl(ctx, append(scope, "is-active", systemdUnitName)...)
	enabledOut, _ := runSystemctl(ctx, append(scope, "is-enabled", systemdUnitName)...)
	active := strings.TrimSpace(activeOut)
	if active == "" {
		active = "unknown"
	}
	enabled := strings.TrimSpace(enabledOut)
	if enabled == "" {
		enabled = "unknown"
	}
	return fmt.Sprintf("%s (%s)", active, enabled), nil
}
