//go:build windows

package agent

import (
	"fmt"

	"golang.org/x/sys/windows"
)

func buildRestrictedSDDL(inherit bool) string {
	aceFlags := ""
	if inherit {
		aceFlags = "OICI"
	}
	sddl := fmt.Sprintf("D:P(A;%s;FA;;;SY)(A;%s;FA;;;BA)", aceFlags, aceFlags)
	if user, err := windows.GetCurrentProcessToken().GetTokenUser(); err == nil && user != nil && user.User.Sid != nil {
		sidStr := user.User.Sid.String()
		if sidStr != "" && sidStr != "S-1-5-18" {
			sddl += fmt.Sprintf("(A;%s;FA;;;%s)", aceFlags, sidStr)
		}
	}
	return sddl
}

func applyProtectedSDDL(path string, inherit bool) error {
	sd, err := windows.SecurityDescriptorFromString(buildRestrictedSDDL(inherit))
	if err != nil {
		return err
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		return err
	}
	return windows.SetNamedSecurityInfo(
		path,
		windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION,
		nil,
		nil,
		dacl,
		nil,
	)
}

func restrictDirPermissions(path string) error {
	return applyProtectedSDDL(path, true)
}

func restrictFilePermissions(path string) error {
	return applyProtectedSDDL(path, false)
}
