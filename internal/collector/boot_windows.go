//go:build windows

package collector

import (
	"encoding/binary"
	"strconv"
	"unsafe"

	"github.com/shirou/gopsutil/v4/host"
	"golang.org/x/sys/windows"
)

const systemTimeOfDayInformation = 3

var (
	modNtdll              = windows.NewLazySystemDLL("ntdll.dll")
	procNtQuerySystemInfo = modNtdll.NewProc("NtQuerySystemInformation")
)

func windowsKernelBootFiletime() (uint64, bool) {
	if err := procNtQuerySystemInfo.Find(); err != nil {
		return 0, false
	}
	var buf [48]byte
	r0, _, _ := procNtQuerySystemInfo.Call(
		systemTimeOfDayInformation,
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(len(buf)),
		0,
	)
	if int32(r0) < 0 {
		return 0, false
	}
	ft := binary.LittleEndian.Uint64(buf[0:8])
	return ft, ft > 0
}

func bootID() string {
	if ft, ok := windowsKernelBootFiletime(); ok {
		return "winboot-" + strconv.FormatUint(ft, 10)
	}
	if bt, err := host.BootTime(); err == nil && bt != 0 {
		return "boottime-" + strconv.FormatUint(bt, 10)
	}
	return "boot-unknown"
}
