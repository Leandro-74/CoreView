package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWindowsServiceBinaryPath(t *testing.T) {
	got := windowsServiceBinaryPath(`C:\CoreView\coreview-agent.exe`, `C:\ProgramData\CoreView\Agent`, 0)
	want := `C:\CoreView\coreview-agent.exe run -data-dir C:\ProgramData\CoreView\Agent`
	if got != want {
		t.Fatalf("binary path = %q, want %q", got, want)
	}

	got = windowsServiceBinaryPath(`C:\Program Files\CoreView\coreview-agent.exe`, `C:\ProgramData\CoreView\Agent`, 5)
	for _, frag := range []string{`"C:\Program Files\CoreView\coreview-agent.exe"`, "run", "-data-dir", `C:\ProgramData\CoreView\Agent`, "-interval-seconds 5"} {
		if !strings.Contains(got, frag) {
			t.Fatalf("binary path %q missing %q", got, frag)
		}
	}
	if strings.Count(got, `"`) != 2 {
		t.Fatalf("binary path %q: space-free args must stay unquoted", got)
	}
}

func TestRequireEnrolled(t *testing.T) {
	dir := t.TempDir()
	if err := requireEnrolled(dir); err == nil {
		t.Fatal("requireEnrolled without device.json must fail")
	}
	if err := os.WriteFile(filepath.Join(dir, "device.json"), []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := requireEnrolled(dir); err != nil {
		t.Fatalf("requireEnrolled with device.json: %v", err)
	}
}
