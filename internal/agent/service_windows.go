package agent

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"

	"coreview/internal/collector"
)

const (
	windowsServiceName        = "CoreViewAgent"
	windowsDisplayName        = "CoreView Agent"
	windowsServiceDescription = "CoreView Agent - host metrics reporting"
)

// DefaultServiceDataDir returns the data directory used by the
// Windows service (all users readable via ProgramData ACLs).
func DefaultServiceDataDir() string {
	if programData := os.Getenv("ProgramData"); programData != "" {
		return filepath.Join(programData, "CoreView", "Agent")
	}
	return filepath.Join(`C:\ProgramData`, "CoreView", "Agent")
}

func isServiceNotExist(err error) bool {
	return errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST)
}

func connectServiceManager() (*mgr.Mgr, error) {
	m, err := mgr.Connect()
	if err != nil {
		return nil, fmt.Errorf("open service manager (run from an elevated prompt): %w", err)
	}
	return m, nil
}

func windowsServiceConfig(exePath, dataDir string, intervalSeconds int) mgr.Config {
	return mgr.Config{
		ServiceType:      windows.SERVICE_WIN32_OWN_PROCESS,
		StartType:        mgr.StartAutomatic,
		ErrorControl:     mgr.ErrorNormal,
		BinaryPathName:   windowsServiceBinaryPath(exePath, dataDir, intervalSeconds),
		DisplayName:      windowsDisplayName,
		Description:      windowsServiceDescription,
		DelayedAutoStart: true,
	}
}

func stopServiceAndWait(s *mgr.Service, timeout time.Duration) error {
	st, qerr := s.Query()
	if qerr != nil || st.State == svc.Stopped {
		return nil
	}
	if _, cerr := s.Control(svc.Stop); cerr != nil && !errors.Is(cerr, windows.ERROR_SERVICE_NOT_ACTIVE) {
		return fmt.Errorf("stop service %s: %w", windowsServiceName, cerr)
	}
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		st, qerr := s.Query()
		if qerr != nil || st.State == svc.Stopped {
			return nil
		}
		time.Sleep(250 * time.Millisecond)
	}
	return nil
}

// InstallService creates (or updates) the Windows service and starts
// it. Idempotent: an existing service gets its config refreshed and
// is restarted if already running. Requires an elevated prompt.
func InstallService(ctx context.Context, opts ServiceInstallOptions) error {
	dataDir, err := absoluteDataDir(opts.DataDir)
	if err != nil {
		return err
	}
	if err := requireEnrolled(dataDir); err != nil {
		return err
	}
	exePath, err := resolveServiceExePath(opts.ExePath)
	if err != nil {
		return err
	}
	m, err := connectServiceManager()
	if err != nil {
		return err
	}
	defer m.Disconnect()

	cfg := windowsServiceConfig(exePath, dataDir, opts.IntervalSeconds)
	updatedExisting := false
	s, err := m.OpenService(windowsServiceName)
	if err != nil {
		if !isServiceNotExist(err) {
			return fmt.Errorf("open existing service %s: %w", windowsServiceName, err)
		}
		s, err = m.CreateService(windowsServiceName, exePath, cfg, windowsServiceArgs(dataDir, opts.IntervalSeconds)...)
		if err != nil {
			return fmt.Errorf("create service %s: %w", windowsServiceName, err)
		}
	} else {
		if err := s.UpdateConfig(cfg); err != nil {
			s.Close()
			return fmt.Errorf("update service %s: %w", windowsServiceName, err)
		}
		updatedExisting = true
	}
	defer s.Close()

	if st, qerr := s.Query(); qerr == nil && st.State == svc.Running {
		if !updatedExisting {
			return nil
		}
		if err := stopServiceAndWait(s, 15*time.Second); err != nil {
			return err
		}
	}
	if err := s.Start(); err != nil && !errors.Is(err, windows.ERROR_SERVICE_ALREADY_RUNNING) {
		return fmt.Errorf("start service %s: %w", windowsServiceName, err)
	}
	return nil
}

// UninstallService stops (if running) and deletes the Windows
// service. Idempotent: a missing service is not an error.
func UninstallService(ctx context.Context, userMode bool) error {
	m, err := connectServiceManager()
	if err != nil {
		return err
	}
	defer m.Disconnect()

	s, err := m.OpenService(windowsServiceName)
	if err != nil {
		if isServiceNotExist(err) {
			return nil
		}
		return fmt.Errorf("open service %s: %w", windowsServiceName, err)
	}
	defer s.Close()

	if err := stopServiceAndWait(s, 15*time.Second); err != nil {
		return err
	}
	if err := s.Delete(); err != nil {
		return fmt.Errorf("delete service %s: %w", windowsServiceName, err)
	}
	return nil
}

func windowsServiceStateString(state svc.State) string {
	switch state {
	case svc.Stopped:
		return "stopped"
	case svc.StartPending:
		return "start pending"
	case svc.StopPending:
		return "stop pending"
	case svc.Running:
		return "running"
	case svc.ContinuePending:
		return "continue pending"
	case svc.PausePending:
		return "pause pending"
	case svc.Paused:
		return "paused"
	default:
		return fmt.Sprintf("unknown (%d)", uint32(state))
	}
}

// ServiceStatus reports the SCM state or "not installed" using
// read-only SCM permissions so non-elevated callers can query status.
func ServiceStatus(ctx context.Context, userMode bool) (string, error) {
	scm, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if err != nil {
		return "", fmt.Errorf("open service manager: %w", err)
	}
	defer windows.CloseServiceHandle(scm)

	namePtr, err := windows.UTF16PtrFromString(windowsServiceName)
	if err != nil {
		return "", err
	}
	h, err := windows.OpenService(scm, namePtr, windows.SERVICE_QUERY_STATUS)
	if err != nil {
		if isServiceNotExist(err) {
			return "not installed", nil
		}
		return "", fmt.Errorf("open service %s: %w", windowsServiceName, err)
	}
	defer windows.CloseServiceHandle(h)

	var st windows.SERVICE_STATUS
	if err := windows.QueryServiceStatus(h, &st); err != nil {
		return "", fmt.Errorf("query service %s: %w", windowsServiceName, err)
	}
	return windowsServiceStateString(svc.State(st.CurrentState)), nil
}

type windowsServiceHandler struct {
	dataDir         string
	intervalSeconds int
	logger          *slog.Logger
}

func (h *windowsServiceHandler) Execute(args []string, r <-chan svc.ChangeRequest, changes chan<- svc.Status) (bool, uint32) {
	changes <- svc.Status{State: svc.StartPending, WaitHint: 30000}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- Run(ctx, NewClient(""), h.dataDir, collector.New(), h.intervalSeconds, h.logger)
	}()
	changes <- svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown}
	for {
		select {
		case c := <-r:
			switch c.Cmd {
			case svc.Interrogate:
				changes <- c.CurrentStatus
			case svc.Stop, svc.Shutdown:
				changes <- svc.Status{State: svc.StopPending}
				cancel()
				if err := <-done; err != nil {
					return false, 1
				}
				return false, 0
			}
		case err := <-done:
			if err != nil {
				return false, 1
			}
			return false, 0
		}
	}
}

// MaybeRunService hands the process to the Service Control Manager
// when launched as a Windows service; logs go to <data-dir>/agent.log
// because services have no console. Returns handled=false in a
// normal interactive session.
func MaybeRunService(dataDir string, intervalSeconds int) (bool, error) {
	isService, err := svc.IsWindowsService()
	if err != nil {
		return false, fmt.Errorf("detect windows service context: %w", err)
	}
	if !isService {
		return false, nil
	}
	if err := ensureDir(dataDir); err != nil {
		return true, err
	}
	for _, secretName := range []string{keyFileName, deviceFileName} {
		p := filepath.Join(dataDir, secretName)
		if info, statErr := os.Lstat(p); statErr == nil && info.Mode().IsRegular() {
			if aclErr := restrictFilePermissions(p); aclErr != nil {
				return true, fmt.Errorf("restrict permissions on %s: %w", p, aclErr)
			}
		}
	}
	logWriter, err := newRotatingFileWriter(filepath.Join(dataDir, "agent.log"), defaultLogMaxBytes)
	if err != nil {
		return true, fmt.Errorf("open service log file: %w", err)
	}
	defer logWriter.Close()
	logger := slog.New(slog.NewTextHandler(logWriter, nil))
	handler := &windowsServiceHandler{dataDir: dataDir, intervalSeconds: intervalSeconds, logger: logger}
	return true, svc.Run(windowsServiceName, handler)
}
