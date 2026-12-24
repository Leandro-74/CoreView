//go:build linux

package collector

import (
	"os"
	"strconv"
	"strings"

	"github.com/shirou/gopsutil/v4/host"
)

func bootID() string {
	if b, err := os.ReadFile("/proc/sys/kernel/random/boot_id"); err == nil {
		if s := strings.TrimSpace(string(b)); s != "" {
			return s
		}
	}
	if bt, err := host.BootTime(); err == nil && bt != 0 {
		return "boottime-" + strconv.FormatUint(bt, 10)
	}
	return "boot-unknown"
}
