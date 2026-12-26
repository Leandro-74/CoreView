package agent

import (
	"context"
	"errors"
	"os"
	"path/filepath"
)

const (
	windowsServiceName        = "CoreViewAgent"
	windowsDisplayName        = "CoreView Agent"
	windowsServiceDescription = "CoreView Agent - host metrics reporting"
)

var errWindowsServiceNotImplemented = errors.New("windows service support is not implemented in this build")

// DefaultServiceDataDir returns the data directory used by the
// Windows service.
func DefaultServiceDataDir() string {
	if programData := os.Getenv("ProgramData"); programData != "" {
		return filepath.Join(programData, "CoreView", "Agent")
	}
	return filepath.Join(`C:\ProgramData`, "CoreView", "Agent")
}

// MaybeRunService is replaced by the SCM-aware implementation in
// service_windows_scm.go; the console path always returns false.
func MaybeRunService(dataDir string, intervalSeconds int) (bool, error) {
	return false, nil
}

// InstallService is implemented in service_windows_scm.go.
func InstallService(ctx context.Context, opts ServiceInstallOptions) error {
	return errWindowsServiceNotImplemented
}

// UninstallService is implemented in service_windows_scm.go.
func UninstallService(ctx context.Context, userMode bool) error {
	return errWindowsServiceNotImplemented
}

// ServiceStatus is implemented in service_windows_scm.go.
func ServiceStatus(ctx context.Context, userMode bool) (string, error) {
	return "", errWindowsServiceNotImplemented
}
