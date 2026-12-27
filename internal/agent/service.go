package agent

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ServiceInstallOptions describes a service installation. DataDir is
// the agent state directory holding device.json/identity.key/spool;
// when empty the platform service default is used. IntervalSeconds,
// when > 0, pins the reporting interval in the service definition;
// 0 means "follow the server setting". UserMode selects a per-user
// service (systemd --user on Linux; ignored on Windows). ExePath
// defaults to the running executable.
type ServiceInstallOptions struct {
	DataDir         string
	ExePath         string
	IntervalSeconds int
	UserMode        bool
}

// windowsServiceArgs returns the argument list the service binary
// is launched with. CreateService joins exepath+args itself (it
// ignores Config.BinaryPathName), while UpdateConfig uses the full
// BinaryPathName built below, so both must agree.
func windowsServiceArgs(dataDir string, intervalSeconds int) []string {
	args := []string{"run", "-data-dir", dataDir}
	if intervalSeconds > 0 {
		args = append(args, "-interval-seconds", fmt.Sprint(intervalSeconds))
	}
	return args
}

// windowsServiceBinaryPath builds the command line registered with
// the Windows Service Control Manager. Shared (not Windows-tagged)
// so the quoting logic is testable on any platform.
func windowsServiceBinaryPath(exePath, dataDir string, intervalSeconds int) string {
	parts := []string{quoteWindowsArg(exePath)}
	// "run" and "-data-dir" never need quoting; the flag values do
	// when they contain spaces.
	for _, a := range windowsServiceArgs(dataDir, intervalSeconds) {
		parts = append(parts, quoteWindowsArg(a))
	}
	return strings.Join(parts, " ")
}

func quoteWindowsArg(s string) string {
	if s != "" && !strings.ContainsAny(s, " \t\"") {
		return s
	}
	var b strings.Builder
	b.WriteByte('"')
	bs := 0
	for _, r := range s {
		switch r {
		case '\\':
			bs++
		case '"':
			for i := 0; i < bs*2+1; i++ {
				b.WriteByte('\\')
			}
			b.WriteByte('"')
			bs = 0
		default:
			for i := 0; i < bs; i++ {
				b.WriteByte('\\')
			}
			bs = 0
			b.WriteRune(r)
		}
	}
	for i := 0; i < bs*2; i++ {
		b.WriteByte('\\')
	}
	b.WriteByte('"')
	return b.String()
}

// requireEnrolled verifies the agent state directory already holds an
// enrollment; services are only installed for enrolled agents.
func requireEnrolled(dataDir string) error {
	deviceFile := filepath.Join(dataDir, "device.json")
	if _, err := os.Stat(deviceFile); err != nil {
		if os.IsNotExist(err) {
			return fmt.Errorf("not enrolled: %s not found (run 'coreview-agent enroll -data-dir %s' first)", deviceFile, dataDir)
		}
		return fmt.Errorf("check enrollment in %s: %w", dataDir, err)
	}
	return nil
}

func resolveServiceExePath(explicit string) (string, error) {
	p := explicit
	if p == "" {
		exe, err := os.Executable()
		if err != nil {
			return "", fmt.Errorf("locate agent executable: %w", err)
		}
		p = exe
	}
	if resolved, err := filepath.EvalSymlinks(p); err == nil {
		p = resolved
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", fmt.Errorf("resolve agent executable path: %w", err)
	}
	return abs, nil
}

func absoluteDataDir(dir string) (string, error) {
	if dir == "" {
		dir = DefaultServiceDataDir()
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", fmt.Errorf("resolve data directory: %w", err)
	}
	return abs, nil
}
