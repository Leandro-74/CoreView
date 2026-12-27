//go:build windows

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
	execInfo, err := os.Stat(execPath)
	if err != nil {
		return err
	}
	if !execInfo.Mode().IsRegular() {
		return fmt.Errorf("executable %s is not a regular file", execPath)
	}
	return nil
}
