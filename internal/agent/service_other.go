//go:build !linux && !windows

package agent

import (
	"context"
	"errors"
)

var errServiceUnsupportedOS = errors.New("agent service install is not supported on this operating system")

// DefaultServiceDataDir is unused on unsupported platforms.
func DefaultServiceDataDir() string { return "" }

// MaybeRunService is a no-op on unsupported platforms.
func MaybeRunService(dataDir string, intervalSeconds int) (bool, error) {
	return false, nil
}

// InstallService is unsupported on this platform.
func InstallService(ctx context.Context, opts ServiceInstallOptions) error {
	return errServiceUnsupportedOS
}

// UninstallService is unsupported on this platform.
func UninstallService(ctx context.Context, userMode bool) error {
	return errServiceUnsupportedOS
}

// ServiceStatus is unsupported on this platform.
func ServiceStatus(ctx context.Context, userMode bool) (string, error) {
	return "", errServiceUnsupportedOS
}
