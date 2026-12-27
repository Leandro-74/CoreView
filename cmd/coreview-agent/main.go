// Command coreview-agent is the lightweight device agent.
//
// Usage:
//
//	coreview-agent enroll -server http://host:port -code <one-time-code> [-name my-laptop]
//	coreview-agent run [-server http://host:port] [-interval-seconds 0]
//	coreview-agent service install|uninstall|status [-data-dir DIR] [-user]
//
// The one-time code should be passed via COREVIEW_ENROLL_CODE when
// possible so it does not land in shell history or process listings.
// The agent never opens a listening port.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"coreview/internal/agent"
	"coreview/internal/collector"
	"coreview/internal/protocol"
)

var version = "dev"

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "coreview-agent:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: coreview-agent <enroll|run|service|version>")
	}
	switch args[0] {
	case "version":
		fmt.Println("coreview-agent", version)
		return nil
	case "enroll":
		return enroll(args[1:])
	case "run":
		return runAgent(args[1:])
	case "service":
		return serviceCmd(args[1:])
	default:
		return fmt.Errorf("unknown command %q", args[0])
	}
}

func defaultDataDir() string {
	if v := os.Getenv("COREVIEW_AGENT_DATA_DIR"); v != "" {
		return v
	}
	if base, err := os.UserConfigDir(); err == nil && base != "" {
		return filepath.Join(base, "coreview-agent")
	}
	return "coreview-agent-data"
}

func readEnrollmentCode(flagCode, codeFile string) (string, error) {
	if s := strings.TrimSpace(flagCode); s != "" {
		return s, nil
	}
	if codeFile != "" {
		f, err := os.Open(codeFile)
		if err != nil {
			return "", fmt.Errorf("read code file: %w", err)
		}
		defer f.Close()
		b, err := io.ReadAll(io.LimitReader(f, 4*1024+1))
		if err != nil {
			return "", fmt.Errorf("read code file: %w", err)
		}
		if len(b) > 4*1024 {
			return "", errors.New("read code file: file exceeds 4 KiB")
		}
		return strings.TrimSpace(string(b)), nil
	}
	return strings.TrimSpace(os.Getenv("COREVIEW_ENROLL_CODE")), nil
}

func enroll(args []string) error {
	fs := flag.NewFlagSet("enroll", flag.ExitOnError)
	serverURL := fs.String("server", "", "server base URL, e.g. http://127.0.0.1:8080")
	code := fs.String("code", "", "one-time pairing code (or env COREVIEW_ENROLL_CODE)")
	codeFile := fs.String("code-file", "", "file containing the one-time pairing code")
	name := fs.String("name", "", "device name (default: hostname)")
	dataDir := fs.String("data-dir", defaultDataDir(), "agent state directory (key, device info, spool)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	resolvedCode, err := readEnrollmentCode(*code, *codeFile)
	if err != nil {
		return err
	}
	if *serverURL == "" {
		return errors.New("-server is required")
	}
	if resolvedCode == "" {
		return errors.New("-code, -code-file, or COREVIEW_ENROLL_CODE is required")
	}
	if *name == "" {
		hostname, err := os.Hostname()
		if err != nil {
			return err
		}
		*name = hostname
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	client := agent.NewClient(*serverURL)
	info, err := client.Enroll(ctx, *dataDir, resolvedCode, *name)
	if err != nil {
		return err
	}
	fmt.Printf("enrolled device_id=%s fingerprint=%s\n", info.DeviceID, info.Fingerprint)
	return nil
}

func runAgent(args []string) error {
	fs := flag.NewFlagSet("run", flag.ExitOnError)
	serverURL := fs.String("server", "", "server base URL override (default: stored at enrollment)")
	dataDir := fs.String("data-dir", defaultDataDir(), "agent state directory")
	extensionsDir := fs.String("extensions-dir", "", "local extensions directory (default: <data-dir>/extensions.d)")
	interval := fs.Int("interval-seconds", 0, "pin local interval; 0 = follow server setting (default 1s)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *interval != 0 {
		if err := protocol.ValidateSettings(protocol.Settings{ReportIntervalSeconds: *interval}); err != nil {
			return err
		}
	}
	// Windows: when the SCM launches us as a service, hand off to the
	// service handler instead of the interactive console loop.
	if handled, err := agent.MaybeRunService(*dataDir, *interval); handled {
		return err
	}
	extDir := *extensionsDir
	if extDir == "" {
		extDir = filepath.Join(*dataDir, "extensions.d")
	}
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	client := agent.NewClient(*serverURL)
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	return agent.RunWithOptions(ctx, client, *dataDir, collector.New(), *interval, agent.RunOptions{ExtensionsDir: extDir}, logger)
}

func resolveServiceInstallDataDir(flagValue string, userMode bool) string {
	if flagValue != "" {
		return flagValue
	}
	if userMode {
		return defaultDataDir()
	}
	return agent.DefaultServiceDataDir()
}

func serviceCmd(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: coreview-agent service <install|uninstall|status>")
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()

	switch args[0] {
	case "install":
		fs := flag.NewFlagSet("service install", flag.ExitOnError)
		dataDir := fs.String("data-dir", "", "agent state directory the service will use (default: user config dir with -user, otherwise platform service dir)")
		userMode := fs.Bool("user", false, "install a per-user systemd service (Linux only; ignored on Windows)")
		interval := fs.Int("interval-seconds", 0, "pin local interval in the service definition; 0 = follow server setting")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if *interval != 0 {
			if err := protocol.ValidateSettings(protocol.Settings{ReportIntervalSeconds: *interval}); err != nil {
				return err
			}
		}
		opts := agent.ServiceInstallOptions{
			DataDir:         resolveServiceInstallDataDir(*dataDir, *userMode),
			IntervalSeconds: *interval,
			UserMode:        *userMode,
		}
		if err := agent.InstallService(ctx, opts); err != nil {
			return err
		}
		fmt.Printf("installed and started CoreView Agent service (data-dir=%s)\n", opts.DataDir)
		return nil
	case "uninstall":
		fs := flag.NewFlagSet("service uninstall", flag.ExitOnError)
		userMode := fs.Bool("user", false, "remove the per-user systemd service (Linux only; ignored on Windows)")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if err := agent.UninstallService(ctx, *userMode); err != nil {
			return err
		}
		fmt.Println("uninstalled CoreView Agent service")
		return nil
	case "status":
		fs := flag.NewFlagSet("service status", flag.ExitOnError)
		userMode := fs.Bool("user", false, "report the per-user systemd service (Linux only; ignored on Windows)")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		status, err := agent.ServiceStatus(ctx, *userMode)
		if err != nil {
			return err
		}
		fmt.Println("coreview-agent service:", status)
		return nil
	default:
		return fmt.Errorf("unknown service command %q", args[0])
	}
}
