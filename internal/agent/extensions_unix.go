//go:build !windows

package agent

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

func checkSafeDirUnix(dir string) error {
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("directory %s must not be a symlink", dir)
	}
	if !info.IsDir() {
		return fmt.Errorf("%s is not a directory", dir)
	}
	if info.Mode().Perm()&0o022 != 0 {
		return fmt.Errorf("directory %s is group/world writable (%o)", dir, info.Mode().Perm())
	}
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		euid := uint32(os.Geteuid())
		if st.Uid != euid && st.Uid != 0 {
			return fmt.Errorf("directory %s has untrusted owner uid %d", dir, st.Uid)
		}
	}
	return nil
}

func checkSafeFileUnix(path string, requireExec bool) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("file %s must not be a symlink", path)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%s is not a regular file", path)
	}
	if info.Mode().Perm()&0o022 != 0 {
		return fmt.Errorf("file %s is group/world writable (%o)", path, info.Mode().Perm())
	}
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		euid := uint32(os.Geteuid())
		if st.Uid != euid && st.Uid != 0 {
			return fmt.Errorf("file %s has untrusted owner uid %d", path, st.Uid)
		}
	}
	if requireExec && info.Mode().Perm()&0o111 == 0 {
		return fmt.Errorf("executable %s is not executable", path)
	}
	return nil
}

func checkExtensionRoot(rootDir string) error {
	return checkSafeDirUnix(rootDir)
}

func checkExtensionPermissions(extDir, manifestPath, execPath string) error {
	if err := checkSafeDirUnix(extDir); err != nil {
		return err
	}
	if err := checkSafeFileUnix(manifestPath, false); err != nil {
		return err
	}
	rel, err := filepath.Rel(extDir, filepath.Dir(execPath))
	if err != nil || strings.HasPrefix(rel, "..") {
		return fmt.Errorf("exec %s outside extension directory", execPath)
	}
	if rel != "." {
		cur := extDir
		for _, part := range strings.Split(rel, string(filepath.Separator)) {
			if part == "" || part == "." {
				continue
			}
			cur = filepath.Join(cur, part)
			if err := checkSafeDirUnix(cur); err != nil {
				return err
			}
		}
	}
	return checkSafeFileUnix(execPath, true)
}

func sanitizedExtensionEnv() []string {
	return []string{
		"PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin",
		"LC_ALL=C",
		"LANG=C",
	}
}

func configureExtensionProc(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.WaitDelay = 2 * time.Second
	cmd.Cancel = func() error {
		if cmd.Process != nil && cmd.Process.Pid > 0 {
			return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		}
		return nil
	}
}
