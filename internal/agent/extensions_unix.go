//go:build !windows

package agent

import (
	"fmt"
	"os"
)

func checkExtensionPermissions(extDir, execPath string) error {
	dirInfo, err := os.Stat(extDir)
	if err != nil {
		return err
	}
	if !dirInfo.IsDir() {
		return fmt.Errorf("%s is not a directory", extDir)
	}
	if dirInfo.Mode().Perm()&0o022 != 0 {
		return fmt.Errorf("directory %s is group/world writable (%o)", extDir, dirInfo.Mode().Perm())
	}
	execInfo, err := os.Stat(execPath)
	if err != nil {
		return err
	}
	if !execInfo.Mode().IsRegular() {
		return fmt.Errorf("executable %s is not a regular file", execPath)
	}
	if execInfo.Mode().Perm()&0o022 != 0 {
		return fmt.Errorf("executable %s is group/world writable (%o)", execPath, execInfo.Mode().Perm())
	}
	if execInfo.Mode().Perm()&0o111 == 0 {
		return fmt.Errorf("executable %s is not executable", execPath)
	}
	return nil
}
