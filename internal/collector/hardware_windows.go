//go:build windows

package collector

import (
	"bytes"
	"context"
	"encoding/csv"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
	"unsafe"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/yusufpapurcu/wmi"
	"golang.org/x/sys/windows"

	"coreview/internal/protocol"
)

type hardwareState struct {
	nvmlChecked    bool
	nvmlReady      bool
	nvidiaDisabled bool
}

var (
	modPowrprof                = windows.NewLazySystemDLL("powrprof.dll")
	procCallNtPowerInformation = modPowrprof.NewProc("CallNtPowerInformation")

	modNvml                     = windows.NewLazySystemDLL("nvml.dll")
	procNvmlInitV2              = modNvml.NewProc("nvmlInit_v2")
	procNvmlShutdown            = modNvml.NewProc("nvmlShutdown")
	procNvmlDeviceGetCountV2    = modNvml.NewProc("nvmlDeviceGetCount_v2")
	procNvmlDeviceGetHandleIdx  = modNvml.NewProc("nvmlDeviceGetHandleByIndex_v2")
	procNvmlDeviceGetName       = modNvml.NewProc("nvmlDeviceGetName")
	procNvmlDeviceGetUtil       = modNvml.NewProc("nvmlDeviceGetUtilizationRates")
	procNvmlDeviceGetMemInfo    = modNvml.NewProc("nvmlDeviceGetMemoryInfo")
	procNvmlDeviceGetPowerUsage = modNvml.NewProc("nvmlDeviceGetPowerUsage")
	procNvmlDeviceGetClockInfo  = modNvml.NewProc("nvmlDeviceGetClockInfo")
	procNvmlDeviceGetTemp       = modNvml.NewProc("nvmlDeviceGetTemperature")
)

const (
	processorInformationLevel = 11
	nvmlClockGraphics         = 0
	nvmlTemperatureGPU        = 0
)

type processorPowerInformation struct {
	Number           uint32
	MaxMhz           uint32
	CurrentMhz       uint32
	MhzLimit         uint32
	MaxIdleState     uint32
	CurrentIdleState uint32
}

type nvmlUtilization struct {
	GPU    uint32
	Memory uint32
}

type nvmlMemory struct {
	Total uint64
	Free  uint64
	Used  uint64
}

type hardwareMonitorSensor struct {
	Name       string
	SensorType string
	Value      float32
	Parent     string
}

type msAcpiThermalZone struct {
	CurrentTemperature uint32
}

type win32VideoController struct {
	Name       string
	AdapterRAM uint32
}

func (c *Collector) collectHardware(rep *protocol.Report) {
	rep.CPUFreqMHz = readWindowsCPUFreqMHz()

	// Read-only WMI probe for LibreHardwareMonitor / OpenHardwareMonitor when present.
	lhmSensors := queryHardwareMonitorSensors()
	if len(lhmSensors) > 0 {
		rep.CPUTempC, rep.CPUPowerW = extractLHMCPUMetrics(lhmSensors)
	}
	if rep.CPUTempC == nil {
		rep.CPUTempC = readAcpiThermalTempC()
	}

	var gpus []protocol.GPUStats
	if nv := queryWindowsNvidia(&c.hw); len(nv) > 0 {
		gpus = append(gpus, nv...)
	}
	if len(gpus) == 0 && len(lhmSensors) > 0 {
		gpus = append(gpus, extractLHMGPUStats(lhmSensors)...)
	}
	if len(gpus) == 0 {
		gpus = append(gpus, queryWin32VideoControllers()...)
	}
	if len(gpus) > 16 {
		gpus = gpus[:16]
	}
	for i := range gpus {
		gpus[i].Index = i
	}
	rep.GPUs = gpus
}

func readWindowsCPUFreqMHz() *float64 {
	if err := procCallNtPowerInformation.Find(); err == nil {
		n := runtime.NumCPU()
		if n < 1 {
			n = 1
		}
		infos := make([]processorPowerInformation, n)
		bufLen := uintptr(n) * unsafe.Sizeof(infos[0])
		r0, _, _ := procCallNtPowerInformation.Call(
			processorInformationLevel,
			0,
			0,
			uintptr(unsafe.Pointer(&infos[0])),
			bufLen,
		)
		if r0 == 0 {
			var sum float64
			var count int
			for _, info := range infos {
				if info.CurrentMhz > 0 {
					sum += float64(info.CurrentMhz)
					count++
				}
			}
			if count > 0 {
				return sanitizeNonNeg(sum / float64(count))
			}
		}
	}
	if ci, err := cpu.Info(); err == nil && len(ci) > 0 && ci[0].Mhz > 0 {
		return sanitizeNonNeg(ci[0].Mhz)
	}
	return nil
}

func queryHardwareMonitorSensors() []hardwareMonitorSensor {
	for _, ns := range []string{`root\LibreHardwareMonitor`, `root\OpenHardwareMonitor`} {
		var rows []hardwareMonitorSensor
		if err := wmi.QueryNamespace("SELECT Name, SensorType, Value, Parent FROM Sensor", &rows, ns); err == nil && len(rows) > 0 {
			return rows
		}
	}
	return nil
}

func extractLHMCPUMetrics(sensors []hardwareMonitorSensor) (*float64, *float64) {
	var tempPkg, tempFallback, powerPkg *float64
	for _, s := range sensors {
		parent := strings.ToLower(s.Parent)
		name := strings.ToLower(s.Name)
		if !strings.Contains(parent, "cpu") {
			continue
		}
		v := float64(s.Value)
		switch s.SensorType {
		case "Temperature":
			if v < -100 || v > 200 {
				continue
			}
			if strings.Contains(name, "package") || strings.Contains(name, "tctl") || strings.Contains(name, "tdie") {
				val := v
				tempPkg = &val
			} else if tempFallback == nil {
				val := v
				tempFallback = &val
			}
		case "Power":
			if v < 0 || v > 10000 {
				continue
			}
			if strings.Contains(name, "package") {
				val := v
				powerPkg = &val
			} else if powerPkg == nil {
				val := v
				powerPkg = &val
			}
		}
	}
	if tempPkg == nil {
		tempPkg = tempFallback
	}
	return tempPkg, powerPkg
}

func extractLHMGPUStats(sensors []hardwareMonitorSensor) []protocol.GPUStats {
	byParent := make(map[string]*protocol.GPUStats)
	var order []string
	for _, s := range sensors {
		parent := strings.ToLower(s.Parent)
		if !strings.Contains(parent, "gpu") {
			continue
		}
		g, ok := byParent[s.Parent]
		if !ok {
			vendor := ""
			switch {
			case strings.Contains(parent, "nvidia"):
				vendor = "nvidia"
			case strings.Contains(parent, "amd") || strings.Contains(parent, "ati"):
				vendor = "amd"
			case strings.Contains(parent, "intel"):
				vendor = "intel"
			}
			g = &protocol.GPUStats{Name: "GPU", Vendor: vendor}
			byParent[s.Parent] = g
			order = append(order, s.Parent)
		}
		name := strings.ToLower(s.Name)
		v := float64(s.Value)
		switch s.SensorType {
		case "Load":
			if strings.Contains(name, "core") && g.UtilPercent == nil {
				g.UtilPercent = sanitizePercent(v)
			} else if strings.Contains(name, "memory") && g.VRAMPercent == nil {
				g.VRAMPercent = sanitizePercent(v)
			}
		case "Temperature":
			if g.TempC == nil && v >= -100 && v <= 200 {
				val := v
				g.TempC = &val
			}
		case "Power":
			if g.PowerW == nil && v >= 0 && v <= 10000 {
				val := v
				g.PowerW = &val
			}
		case "Clock":
			if strings.Contains(name, "core") && g.FreqMHz == nil && v >= 0 && v <= 50000 {
				val := v
				g.FreqMHz = &val
			}
		case "SmallData":
			if math.IsNaN(v) || math.IsInf(v, 0) {
				continue
			}
			if strings.Contains(name, "memory used") && v >= 0 {
				b := uint64(v * 1024 * 1024)
				g.VRAMUsedBytes = &b
			} else if strings.Contains(name, "memory total") && v > 0 {
				b := uint64(v * 1024 * 1024)
				g.VRAMTotalBytes = &b
			}
		}
	}
	var out []protocol.GPUStats
	for _, k := range order {
		g := *byParent[k]
		if g.VRAMTotalBytes != nil && g.VRAMUsedBytes != nil {
			if *g.VRAMUsedBytes > *g.VRAMTotalBytes {
				v := *g.VRAMTotalBytes
				g.VRAMUsedBytes = &v
			}
			if g.VRAMPercent == nil && *g.VRAMTotalBytes > 0 {
				pct := (float64(*g.VRAMUsedBytes) / float64(*g.VRAMTotalBytes)) * 100.0
				g.VRAMPercent = sanitizePercent(pct)
			}
		}
		out = append(out, g)
	}
	return out
}

func readAcpiThermalTempC() *float64 {
	var zones []msAcpiThermalZone
	if err := wmi.QueryNamespace("SELECT CurrentTemperature FROM MSAcpi_ThermalZoneTemperature", &zones, `root\WMI`); err != nil || len(zones) == 0 {
		return nil
	}
	for _, z := range zones {
		c := (float64(z.CurrentTemperature) - 2732.0) / 10.0
		if c > -50 && c < 150 {
			return &c
		}
	}
	return nil
}

func queryWin32VideoControllers() []protocol.GPUStats {
	var rows []win32VideoController
	if err := wmi.Query("SELECT Name, AdapterRAM FROM Win32_VideoController", &rows); err != nil {
		return nil
	}
	var out []protocol.GPUStats
	for _, r := range rows {
		name := strings.TrimSpace(r.Name)
		if name == "" || strings.Contains(strings.ToLower(name), "microsoft basic display") {
			continue
		}
		low := strings.ToLower(name)
		vendor := ""
		switch {
		case strings.Contains(low, "nvidia"):
			vendor = "nvidia"
		case strings.Contains(low, "amd") || strings.Contains(low, "radeon"):
			vendor = "amd"
		case strings.Contains(low, "intel"):
			vendor = "intel"
		}
		g := protocol.GPUStats{Name: trimLen(name, protocol.MaxDeviceNameLength), Vendor: vendor}
		if r.AdapterRAM > 0 {
			b := uint64(r.AdapterRAM)
			g.VRAMTotalBytes = &b
		}
		out = append(out, g)
	}
	return out
}

func findTrustedNvidiaSmiWindows() string {
	var candidates []string
	if sysRoot := os.Getenv("SystemRoot"); sysRoot != "" {
		candidates = append(candidates, filepath.Join(sysRoot, "System32", "nvidia-smi.exe"))
	}
	if pf := os.Getenv("ProgramFiles"); pf != "" {
		candidates = append(candidates, filepath.Join(pf, "NVIDIA Corporation", "NVSMI", "nvidia-smi.exe"))
	}
	for _, p := range candidates {
		if info, err := os.Lstat(p); err == nil && info.Mode()&os.ModeSymlink == 0 && info.Mode().IsRegular() {
			return p
		}
	}
	return ""
}

func nvmlProcsReady() bool {
	for _, p := range []*windows.LazyProc{
		procNvmlInitV2,
		procNvmlDeviceGetCountV2,
		procNvmlDeviceGetHandleIdx,
		procNvmlDeviceGetName,
		procNvmlDeviceGetUtil,
		procNvmlDeviceGetMemInfo,
		procNvmlDeviceGetPowerUsage,
		procNvmlDeviceGetClockInfo,
		procNvmlDeviceGetTemp,
	} {
		if err := p.Find(); err != nil {
			return false
		}
	}
	return true
}

func queryWindowsNvidia(hw *hardwareState) []protocol.GPUStats {
	if !hw.nvmlChecked {
		hw.nvmlChecked = true
		if nvmlProcsReady() {
			r0, _, _ := procNvmlInitV2.Call()
			if r0 == 0 {
				hw.nvmlReady = true
			}
		}
	}
	if hw.nvmlReady {
		if gpus := queryNVMLDevices(); len(gpus) > 0 {
			return gpus
		}
	}
	if !hw.nvidiaDisabled {
		bin := findTrustedNvidiaSmiWindows()
		if bin == "" {
			hw.nvidiaDisabled = true
			return nil
		}
		ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
		defer cancel()
		cmd := exec.CommandContext(ctx, bin,
			"--query-gpu=index,name,utilization.gpu,power.draw,clocks.current.graphics,memory.used,memory.total,temperature.gpu",
			"--format=csv,noheader,nounits")
		var buf bytes.Buffer
		cmd.Stdout = &cappedBytesWriter{buf: &buf, max: 64 * 1024}
		if err := cmd.Run(); err != nil {
			return nil
		}
		return parseNvidiaSmiCSV(buf.Bytes())
	}
	return nil
}

type cappedBytesWriter struct {
	buf *bytes.Buffer
	max int
}

func (w *cappedBytesWriter) Write(p []byte) (int, error) {
	if w.buf.Len() < w.max {
		rem := w.max - w.buf.Len()
		if len(p) > rem {
			w.buf.Write(p[:rem])
		} else {
			w.buf.Write(p)
		}
	}
	return len(p), nil
}

func queryNVMLDevices() []protocol.GPUStats {
	var count uint32
	if r0, _, _ := procNvmlDeviceGetCountV2.Call(uintptr(unsafe.Pointer(&count))); r0 != 0 || count == 0 {
		return nil
	}
	if count > 16 {
		count = 16
	}
	var out []protocol.GPUStats
	for i := uint32(0); i < count; i++ {
		var handle uintptr
		if r0, _, _ := procNvmlDeviceGetHandleIdx.Call(uintptr(i), uintptr(unsafe.Pointer(&handle))); r0 != 0 || handle == 0 {
			continue
		}
		g := protocol.GPUStats{Index: int(i), Vendor: "nvidia", Name: "NVIDIA GPU"}
		var nameBuf [96]byte
		if r0, _, _ := procNvmlDeviceGetName.Call(handle, uintptr(unsafe.Pointer(&nameBuf[0])), uintptr(len(nameBuf))); r0 == 0 {
			if n := strings.TrimRight(string(nameBuf[:]), "\x00 "); n != "" {
				g.Name = trimLen(n, protocol.MaxDeviceNameLength)
			}
		}
		var util nvmlUtilization
		if r0, _, _ := procNvmlDeviceGetUtil.Call(handle, uintptr(unsafe.Pointer(&util))); r0 == 0 {
			g.UtilPercent = sanitizePercent(float64(util.GPU))
		}
		var mem nvmlMemory
		if r0, _, _ := procNvmlDeviceGetMemInfo.Call(handle, uintptr(unsafe.Pointer(&mem))); r0 == 0 && mem.Total > 0 {
			total := mem.Total
			used := mem.Used
			if used > total {
				used = total
			}
			g.VRAMTotalBytes = &total
			g.VRAMUsedBytes = &used
			pct := (float64(used) / float64(total)) * 100.0
			g.VRAMPercent = sanitizePercent(pct)
		}
		var powerMW uint32
		if r0, _, _ := procNvmlDeviceGetPowerUsage.Call(handle, uintptr(unsafe.Pointer(&powerMW))); r0 == 0 {
			w := float64(powerMW) / 1000.0
			if w >= 0 && w <= 10000 {
				g.PowerW = &w
			}
		}
		var clockMHz uint32
		if r0, _, _ := procNvmlDeviceGetClockInfo.Call(handle, nvmlClockGraphics, uintptr(unsafe.Pointer(&clockMHz))); r0 == 0 {
			f := float64(clockMHz)
			if f >= 0 && f <= 50000 {
				g.FreqMHz = &f
			}
		}
		var temp uint32
		if r0, _, _ := procNvmlDeviceGetTemp.Call(handle, nvmlTemperatureGPU, uintptr(unsafe.Pointer(&temp))); r0 == 0 {
			tc := float64(temp)
			if tc >= -100 && tc <= 200 {
				g.TempC = &tc
			}
		}
		out = append(out, g)
	}
	return out
}

func parseNvidiaSmiCSV(raw []byte) []protocol.GPUStats {
	r := csv.NewReader(bytes.NewReader(raw))
	r.FieldsPerRecord = -1
	var gpus []protocol.GPUStats
	for {
		rec, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil || len(rec) < 8 {
			continue
		}
		idx, err := strconv.Atoi(strings.TrimSpace(rec[0]))
		if err != nil || idx < 0 {
			idx = len(gpus)
		}
		g := protocol.GPUStats{
			Index:  idx,
			Name:   trimLen(strings.TrimSpace(rec[1]), protocol.MaxDeviceNameLength),
			Vendor: "nvidia",
		}
		if v, ok := parseNvidiaFloat(rec[2]); ok {
			g.UtilPercent = sanitizePercent(v)
		}
		if v, ok := parseNvidiaFloat(rec[3]); ok && v >= 0 && v <= 10000 {
			g.PowerW = &v
		}
		if v, ok := parseNvidiaFloat(rec[4]); ok && v >= 0 && v <= 50000 {
			g.FreqMHz = &v
		}
		usedMiB, okUsed := parseNvidiaFloat(rec[5])
		totalMiB, okTotal := parseNvidiaFloat(rec[6])
		if okTotal && totalMiB > 0 {
			totalBytes := uint64(totalMiB * 1024 * 1024)
			g.VRAMTotalBytes = &totalBytes
			if okUsed && usedMiB >= 0 {
				usedBytes := uint64(usedMiB * 1024 * 1024)
				if usedBytes > totalBytes {
					usedBytes = totalBytes
				}
				g.VRAMUsedBytes = &usedBytes
				pct := (float64(usedBytes) / float64(totalBytes)) * 100.0
				g.VRAMPercent = sanitizePercent(pct)
			}
		}
		if v, ok := parseNvidiaFloat(rec[7]); ok && v >= -100 && v <= 200 {
			g.TempC = &v
		}
		gpus = append(gpus, g)
	}
	return gpus
}

func parseNvidiaFloat(s string) (float64, bool) {
	s = strings.TrimSpace(s)
	if s == "" || strings.EqualFold(s, "n/a") || strings.Contains(s, "Not Supported") {
		return 0, false
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, false
	}
	return v, true
}

func trimLen(s string, maxBytes int) string {
	var b strings.Builder
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			continue
		}
		if b.Len()+utf8.RuneLen(r) > maxBytes {
			break
		}
		b.WriteRune(r)
	}
	return b.String()
}
