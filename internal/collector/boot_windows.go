//go:build windows

package collector

import (
	"strconv"

	"github.com/shirou/gopsutil/v4/host"
)

func bootID() string {
	if bt, err := host.BootTime(); err == nil && bt != 0 {
		return "boottime-" + strconv.FormatUint(bt, 10)
	}
	return "boot-unknown"
}
