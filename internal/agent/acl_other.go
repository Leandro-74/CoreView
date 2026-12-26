//go:build !windows

package agent

import "os"

func restrictDirPermissions(path string) error {
	return os.Chmod(path, 0o700)
}

func restrictFilePermissions(path string) error {
	return os.Chmod(path, 0o600)
}
