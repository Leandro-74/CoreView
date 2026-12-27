//go:build linux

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
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"coreview/internal/protocol"
)

type hardwareState struct {
	prevRAPL       *raplSample
	nvidiaDisabled bool
}

type raplSample struct {
	energyUJ uint64
	at       time.Time
}

type linuxSysfs struct {
	sysRoot  string
	procRoot string
}

func defaultLinuxSysfs() linuxSysfs {
	return linuxSysfs{sysRoot: "/sys", procRoot: "/proc"}
}

func (c *Collector) collectHardware(rep *protocol.Report) {
	sys := defaultLinuxSysfs()
	if f := sys.readCPUFreqMHz(); f != nil {
		rep.CPUFreqMHz = f
	}
	if t := sys.readCPUTempC(); t != nil {
		rep.CPUTempC = t
	}
	if p := sys.readCPUPowerW(&c.hw, time.Now()); p != nil {
		rep.CPUPowerW = p
	}
	rep.GPUs = sys.readGPUs(&c.hw)
}

func readTrimmed(path string) (string, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", false
	}
	return strings.TrimSpace(string(b)), true
}

func readFloatFile(path string) (float64, bool) {
	s, ok := readTrimmed(path)
	if !ok || s == "" {
		return 0, false
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0, false
	}
	return v, true
}

func readUintFile(path string) (uint64, bool) {
	s, ok := readTrimmed(path)
	if !ok || s == "" {
		return 0, false
	}
	v, err := strconv.ParseUint(s, 10, 64)
	if err != nil {
		return 0, false
	}
	return v, true
}

func (s linuxSysfs) readCPUFreqMHz() *float64 {
	cpuGlob := filepath.Join(s.sysRoot, "devices/system/cpu/cpu[0-9]*/cpufreq/scaling_cur_freq")
	matches, _ := filepath.Glob(cpuGlob)
	var sum float64
	var count int
	for _, p := range matches {
		cpuDir := filepath.Dir(filepath.Dir(p))
		if online, ok := readTrimmed(filepath.Join(cpuDir, "online")); ok && online == "0" {
			continue
		}
		if khz, ok := readFloatFile(p); ok && khz > 0 {
			sum += khz / 1000.0
			count++
		}
	}
	if count > 0 {
		return sanitizeNonNeg(sum / float64(count))
	}
	// Fallback: /proc/cpuinfo "cpu MHz" lines.
	raw, ok := readTrimmed(filepath.Join(s.procRoot, "cpuinfo"))
	if !ok {
		return nil
	}
	for _, line := range strings.Split(raw, "\n") {
		if !strings.HasPrefix(line, "cpu MHz") {
			continue
		}
		parts := strings.SplitN(line, ":", 2)
		if len(parts) != 2 {
			continue
		}
		if mhz, err := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64); err == nil && mhz > 0 {
			sum += mhz
			count++
		}
	}
	if count > 0 {
		return sanitizeNonNeg(sum / float64(count))
	}
	return nil
}

func (s linuxSysfs) readCPUTempC() *float64 {
	priority := map[string]int{
		"coretemp":     1,
		"k10temp":      1,
		"zenpower":     1,
		"zenpower3":    1,
		"cpu_thermal":  2,
		"x86_pkg_temp": 3,
		"acpitz":       4,
	}
	hwmons, _ := filepath.Glob(filepath.Join(s.sysRoot, "class/hwmon/hwmon*"))
	sort.Strings(hwmons)

	bestRank := 99
	var bestTemp *float64

	for _, dir := range hwmons {
		name, ok := readTrimmed(filepath.Join(dir, "name"))
		if !ok {
			continue
		}
		rank, known := priority[name]
		if !known {
			continue
		}
		temp := pickHWMonCPUTemp(dir)
		if temp == nil {
			continue
		}
		if rank < bestRank {
			bestRank = rank
			bestTemp = temp
			if rank == 1 {
				break
			}
		}
	}
	return bestTemp
}

func pickHWMonCPUTemp(dir string) *float64 {
	inputs, _ := filepath.Glob(filepath.Join(dir, "temp*_input"))
	sort.Strings(inputs)
	preferredLabels := []string{"tctl", "tdie", "package id 0", "cpu"}
	var fallback *float64
	for _, inPath := range inputs {
		millideg, ok := readFloatFile(inPath)
		if !ok {
			continue
		}
		c := millideg / 1000.0
		if c < -100 || c > 200 {
			continue
		}
		base := strings.TrimSuffix(inPath, "_input")
		label, hasLabel := readTrimmed(base + "_label")
		if hasLabel {
			low := strings.ToLower(label)
			for _, want := range preferredLabels {
				if strings.Contains(low, want) {
					v := c
					return &v
				}
			}
		}
		if fallback == nil {
			v := c
			fallback = &v
		}
	}
	return fallback
}

func (s linuxSysfs) readCPUPowerW(hw *hardwareState, now time.Time) *float64 {
	raplDir := filepath.Join(s.sysRoot, "class/powercap/intel-rapl:0")
	if energy, ok := readUintFile(filepath.Join(raplDir, "energy_uj")); ok {
		if hw.prevRAPL != nil {
			dt := now.Sub(hw.prevRAPL.at).Seconds()
			if dt > 0.05 {
				var deltaUJ uint64
				if energy >= hw.prevRAPL.energyUJ {
					deltaUJ = energy - hw.prevRAPL.energyUJ
				} else if maxE, okMax := readUintFile(filepath.Join(raplDir, "max_energy_range_uj")); okMax && maxE > hw.prevRAPL.energyUJ {
					deltaUJ = (maxE - hw.prevRAPL.energyUJ) + energy
				}
				if deltaUJ > 0 {
					w := (float64(deltaUJ) / 1e6) / dt
					hw.prevRAPL = &raplSample{energyUJ: energy, at: now}
					if w >= 0 && w <= 10000 {
						return &w
					}
				}
			}
		}
		hw.prevRAPL = &raplSample{energyUJ: energy, at: now}
		return nil
	}

	// Fallback: hwmon CPU power sensors (AMD amd_energy/zenergy/zenpower).
	hwmons, _ := filepath.Glob(filepath.Join(s.sysRoot, "class/hwmon/hwmon*"))
	sort.Strings(hwmons)
	for _, dir := range hwmons {
		name, ok := readTrimmed(filepath.Join(dir, "name"))
		if !ok {
			continue
		}
		switch name {
		case "amd_energy", "zenergy", "zenpower", "zenpower3", "coretemp":
		default:
			continue
		}
		if w := readHWMonPowerW(dir); w != nil {
			return w
		}
	}
	return nil
}

func readHWMonPowerW(dir string) *float64 {
	for _, suffix := range []string{"power1_average", "power1_input"} {
		if uw, ok := readFloatFile(filepath.Join(dir, suffix)); ok && uw >= 0 {
			w := uw / 1e6
			if w <= 10000 {
				return &w
			}
		}
	}
	return nil
}

func readHWMonGPUFreqMHz(dir string) *float64 {
	if hz, ok := readFloatFile(filepath.Join(dir, "freq1_input")); ok && hz > 0 {
		mhz := hz / 1e6
		if mhz <= 50000 {
			return &mhz
		}
	}
	return nil
}

func readHWMonGPUTempC(dir string) *float64 {
	if mdeg, ok := readFloatFile(filepath.Join(dir, "temp1_input")); ok {
		c := mdeg / 1000.0
		if c >= -100 && c <= 200 {
			return &c
		}
	}
	return nil
}

func (s linuxSysfs) readGPUs(hw *hardwareState) []protocol.GPUStats {
	var out []protocol.GPUStats
	if !hw.nvidiaDisabled {
		if nv, err := queryNvidiaSmi(); err == nil {
			out = append(out, nv...)
		} else {
			// If nvidia-smi binary is missing, skip spawning on subsequent ticks.
			if strings.Contains(err.Error(), "executable file not found") {
				hw.nvidiaDisabled = true
			}
		}
	}

	cards, _ := filepath.Glob(filepath.Join(s.sysRoot, "class/drm/card[0-9]*/device"))
	sort.Strings(cards)
	seenPCI := make(map[string]bool)
	for _, devDir := range cards {
		vendorRaw, ok := readTrimmed(filepath.Join(devDir, "vendor"))
		if !ok {
			continue
		}
		vendor := strings.ToLower(vendorRaw)
		if vendor == "0x10de" {
			// Handled by NVIDIA query above to avoid duplicate entries.
			continue
		}
		pciSlot := readPCISlot(devDir)
		if pciSlot != "" {
			if seenPCI[pciSlot] {
				continue
			}
			seenPCI[pciSlot] = true
		}

		var g protocol.GPUStats
		switch vendor {
		case "0x1002":
			g = readAMDGPU(devDir)
		case "0x8086":
			g = readIntelGPU(devDir)
		default:
			continue
		}
		if g.Name == "" && g.UtilPercent == nil && g.FreqMHz == nil && g.VRAMTotalBytes == nil && g.TempC == nil && g.PowerW == nil {
			continue
		}
		out = append(out, g)
	}
	if len(out) > 16 {
		out = out[:16]
	}
	for i := range out {
		out[i].Index = i
	}
	return out
}

func readPCISlot(devDir string) string {
	uevent, ok := readTrimmed(filepath.Join(devDir, "uevent"))
	if ok {
		for _, line := range strings.Split(uevent, "\n") {
			if strings.HasPrefix(line, "PCI_SLOT_NAME=") {
				return strings.TrimPrefix(line, "PCI_SLOT_NAME=")
			}
		}
	}
	if resolved, err := filepath.EvalSymlinks(devDir); err == nil {
		return filepath.Base(resolved)
	}
	return ""
}

func firstHWMonDir(devDir string) string {
	matches, _ := filepath.Glob(filepath.Join(devDir, "hwmon/hwmon*"))
	sort.Strings(matches)
	if len(matches) == 0 {
		return ""
	}
	return matches[0]
}

func readAMDGPU(devDir string) protocol.GPUStats {
	g := protocol.GPUStats{Vendor: "amd"}
	if name, ok := readTrimmed(filepath.Join(devDir, "product_name")); ok && name != "" {
		g.Name = trimLen(name, protocol.MaxDeviceNameLength)
	} else {
		g.Name = "AMD GPU"
	}
	if util, ok := readFloatFile(filepath.Join(devDir, "gpu_busy_percent")); ok {
		g.UtilPercent = sanitizePercent(util)
	}
	total, okTotal := readUintFile(filepath.Join(devDir, "mem_info_vram_total"))
	used, okUsed := readUintFile(filepath.Join(devDir, "mem_info_vram_used"))
	if okTotal && total > 0 {
		g.VRAMTotalBytes = &total
		if okUsed {
			if used > total {
				used = total
			}
			g.VRAMUsedBytes = &used
			pct := (float64(used) / float64(total)) * 100.0
			g.VRAMPercent = sanitizePercent(pct)
		}
	}
	if hm := firstHWMonDir(devDir); hm != "" {
		g.TempC = readHWMonGPUTempC(hm)
		g.PowerW = readHWMonPowerW(hm)
		g.FreqMHz = readHWMonGPUFreqMHz(hm)
	}
	if g.FreqMHz == nil {
		if dpm, ok := readTrimmed(filepath.Join(devDir, "pp_dpm_sclk")); ok {
			g.FreqMHz = parseActiveDPMFreqMHz(dpm)
		}
	}
	return g
}

func parseActiveDPMFreqMHz(content string) *float64 {
	for _, line := range strings.Split(content, "\n") {
		if !strings.Contains(line, "*") {
			continue
		}
		for _, tok := range strings.Fields(line) {
			low := strings.ToLower(tok)
			if strings.HasSuffix(low, "mhz") {
				num := strings.TrimSuffix(low, "mhz")
				if v, err := strconv.ParseFloat(num, 64); err == nil && v >= 0 && v <= 50000 {
					return &v
				}
			}
		}
	}
	return nil
}

func readIntelGPU(devDir string) protocol.GPUStats {
	g := protocol.GPUStats{Vendor: "intel", Name: "Intel GPU"}
	for _, p := range []string{
		filepath.Join(devDir, "gt_cur_freq_mhz"),
		filepath.Join(devDir, "tile0/gt0/freq0/cur_freq"),
	} {
		if mhz, ok := readFloatFile(p); ok && mhz >= 0 && mhz <= 50000 {
			g.FreqMHz = &mhz
			break
		}
	}
	total, okTotal := readUintFile(filepath.Join(devDir, "mem_info_vram_total"))
	used, okUsed := readUintFile(filepath.Join(devDir, "mem_info_vram_used"))
	if okTotal && total > 0 {
		g.VRAMTotalBytes = &total
		if okUsed {
			if used > total {
				used = total
			}
			g.VRAMUsedBytes = &used
			pct := (float64(used) / float64(total)) * 100.0
			g.VRAMPercent = sanitizePercent(pct)
		}
	}
	if hm := firstHWMonDir(devDir); hm != "" {
		g.TempC = readHWMonGPUTempC(hm)
		g.PowerW = readHWMonPowerW(hm)
	}
	return g
}

func findTrustedNvidiaSmiLinux() string {
	for _, p := range []string{"/usr/bin/nvidia-smi", "/usr/local/bin/nvidia-smi"} {
		info, err := os.Lstat(p)
		if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
			continue
		}
		if info.Mode().Perm()&0o022 != 0 || info.Mode().Perm()&0o111 == 0 {
			continue
		}
		return p
	}
	return ""
}

func queryNvidiaSmi() ([]protocol.GPUStats, error) {
	bin := findTrustedNvidiaSmiLinux()
	if bin == "" {
		return nil, os.ErrNotExist
	}
	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin,
		"--query-gpu=index,name,utilization.gpu,power.draw,clocks.current.graphics,memory.used,memory.total,temperature.gpu",
		"--format=csv,noheader,nounits")
	var buf bytes.Buffer
	cmd.Stdout = &cappedBytesWriter{buf: &buf, max: 64 * 1024}
	if err := cmd.Run(); err != nil {
		return nil, err
	}
	return parseNvidiaSmiCSV(buf.Bytes()), nil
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
