//go:build windows

package agent

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const untrustedWriteMask = windows.FILE_WRITE_DATA |
	windows.FILE_APPEND_DATA |
	windows.FILE_WRITE_EA |
	windows.FILE_WRITE_ATTRIBUTES |
	windows.WRITE_DAC |
	windows.WRITE_OWNER |
	windows.GENERIC_WRITE |
	windows.GENERIC_ALL

func checkSafeWindowsPath(path string, wantDir bool) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("%s must not be a symlink", path)
	}
	ptr, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	attrs, err := windows.GetFileAttributes(ptr)
	if err != nil {
		return err
	}
	if attrs&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		return fmt.Errorf("%s must not be a reparse point", path)
	}
	if wantDir && !info.IsDir() {
		return fmt.Errorf("%s is not a directory", path)
	}
	if !wantDir && !info.Mode().IsRegular() {
		return fmt.Errorf("%s is not a regular file", path)
	}

	sd, err := windows.GetNamedSecurityInfo(
		path,
		windows.SE_FILE_OBJECT,
		windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION,
	)
	if err != nil {
		return fmt.Errorf("read ACL for %s: %w", path, err)
	}
	owner, _, err := sd.Owner()
	if err != nil || owner == nil {
		return fmt.Errorf("read owner for %s: %w", path, err)
	}
	if !isTrustedWindowsOwner(owner) {
		return fmt.Errorf("%s has untrusted owner %s", path, owner.String())
	}

	dacl, _, err := sd.DACL()
	if err != nil {
		return fmt.Errorf("read DACL for %s: %w", path, err)
	}
	if dacl == nil {
		return fmt.Errorf("%s has nil DACL (world accessible)", path)
	}
	for i := uint32(0); i < uint32(dacl.AceCount); i++ {
		var ace *windows.ACCESS_ALLOWED_ACE
		if err := windows.GetAce(dacl, i, &ace); err != nil {
			return fmt.Errorf("inspect ACL for %s: %w", path, err)
		}
		if ace.Header.AceType != windows.ACCESS_ALLOWED_ACE_TYPE {
			continue
		}
		sid := (*windows.SID)(unsafe.Pointer(&ace.SidStart))
		sidStr := sid.String()
		switch sidStr {
		case "S-1-1-0", "S-1-5-32-545", "S-1-5-11": // Everyone, Users, Authenticated Users
			if ace.Mask&untrustedWriteMask != 0 {
				return fmt.Errorf("%s grants write access to %s", path, sidStr)
			}
		}
	}
	return nil
}

func isTrustedWindowsOwner(owner *windows.SID) bool {
	s := owner.String()
	if s == "S-1-5-18" || s == "S-1-5-32-544" {
		return true
	}
	tok := windows.GetCurrentProcessToken()
	if !tok.IsElevated() {
		if user, err := tok.GetTokenUser(); err == nil && user != nil && user.User.Sid != nil {
			if user.User.Sid.String() == s {
				return true
			}
		}
	}
	return false
}

func checkExtensionRoot(rootDir string) error {
	return checkSafeWindowsPath(rootDir, true)
}

func checkExtensionPermissions(extDir, manifestPath, execPath string) error {
	if err := checkSafeWindowsPath(extDir, true); err != nil {
		return err
	}
	if err := checkSafeWindowsPath(manifestPath, false); err != nil {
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
			if err := checkSafeWindowsPath(cur, true); err != nil {
				return err
			}
		}
	}
	return checkSafeWindowsPath(execPath, false)
}

func sanitizedExtensionEnv() []string {
	var env []string
	for _, key := range []string{"SystemRoot", "SYSTEMROOT", "WINDIR", "ComSpec"} {
		if v := os.Getenv(key); v != "" {
			env = append(env, key+"="+v)
		}
	}
	sysRoot := os.Getenv("SystemRoot")
	if sysRoot == "" {
		sysRoot = `C:\Windows`
	}
	env = append(env, `PATH=`+sysRoot+`\System32;`+sysRoot)
	return env
}

func configureExtensionProc(cmd *exec.Cmd) {
	cmd.WaitDelay = 2 * time.Second
}
