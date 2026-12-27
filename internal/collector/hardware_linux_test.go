//go:build linux

package collector

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func writeFixture(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestLinuxSysfsCPUAndGPUParsing(t *testing.T) {
	tmp := t.TempDir()
	sys := linuxSysfs{
		sysRoot:  filepath.Join(tmp, "sys"),
		procRoot: filepath.Join(tmp, "proc"),
	}

	// CPU freq: cpu0 online (3200 MHz), cpu1 offline (1000 MHz ignored)
	writeFixture(t, filepath.Join(sys.sysRoot, "devices/system/cpu/cpu0/online"), "1\n")
	writeFixture(t, filepath.Join(sys.sysRoot, "devices/system/cpu/cpu0/cpufreq/scaling_cur_freq"), "3200000\n")
	writeFixture(t, filepath.Join(sys.sysRoot, "devices/system/cpu/cpu1/online"), "0\n")
	writeFixture(t, filepath.Join(sys.sysRoot, "devices/system/cpu/cpu1/cpufreq/scaling_cur_freq"), "1000000\n")

	if freq := sys.readCPUFreqMHz(); freq == nil || *freq != 3200 {
		t.Fatalf("readCPUFreqMHz = %v, want 3200", freq)
	}

	// CPU temp: prefer k10temp Tctl over acpitz
	writeFixture(t, filepath.Join(sys.sysRoot, "class/hwmon/hwmon0/name"), "acpitz\n")
	writeFixture(t, filepath.Join(sys.sysRoot, "class/hwmon/hwmon0/temp1_input"), "40000\n")
	writeFixture(t, filepath.Join(sys.sysRoot, "class/hwmon/hwmon1/name"), "k10temp\n")
	writeFixture(t, filepath.Join(sys.sysRoot, "class/hwmon/hwmon1/temp1_label"), "Tctl\n")
	writeFixture(t, filepath.Join(sys.sysRoot, "class/hwmon/hwmon1/temp1_input"), "62500\n")

	if temp := sys.readCPUTempC(); temp == nil || *temp != 62.5 {
		t.Fatalf("readCPUTempC = %v, want 62.5", temp)
	}

	// CPU power via RAPL wrap-safe delta
	raplPath := filepath.Join(sys.sysRoot, "class/powercap/intel-rapl:0/energy_uj")
	writeFixture(t, filepath.Join(sys.sysRoot, "class/powercap/intel-rapl:0/max_energy_range_uj"), "100000000\n")
	writeFixture(t, raplPath, "10000000\n")
	var hw hardwareState
	hw.nvidiaDisabled = true
	t0 := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	if w := sys.readCPUPowerW(&hw, t0); w != nil {
		t.Fatalf("first RAPL sample should prime baseline, got %v", *w)
	}
	writeFixture(t, raplPath, "35000000\n")
	if w := sys.readCPUPowerW(&hw, t0.Add(time.Second)); w == nil || *w != 25 {
		t.Fatalf("RAPL power = %v, want 25 W", w)
	}

	// AMD GPU sysfs fixture
	amdDev := filepath.Join(sys.sysRoot, "class/drm/card0/device")
	writeFixture(t, filepath.Join(amdDev, "vendor"), "0x1002\n")
	writeFixture(t, filepath.Join(amdDev, "uevent"), "PCI_SLOT_NAME=0000:03:00.0\n")
	writeFixture(t, filepath.Join(amdDev, "product_name"), "Radeon RX 7800 XT\n")
	writeFixture(t, filepath.Join(amdDev, "gpu_busy_percent"), "42\n")
	writeFixture(t, filepath.Join(amdDev, "mem_info_vram_total"), "17179869184\n")
	writeFixture(t, filepath.Join(amdDev, "mem_info_vram_used"), "4294967296\n")
	writeFixture(t, filepath.Join(amdDev, "hwmon/hwmon2/temp1_input"), "58000\n")
	writeFixture(t, filepath.Join(amdDev, "hwmon/hwmon2/power1_average"), "115000000\n")
	writeFixture(t, filepath.Join(amdDev, "pp_dpm_sclk"), "0: 500Mhz\n1: 2100Mhz *\n")

	gpus := sys.readGPUs(&hw)
	if len(gpus) != 1 {
		t.Fatalf("len(gpus) = %d, want 1", len(gpus))
	}
	g := gpus[0]
	if g.Vendor != "amd" || g.Name != "Radeon RX 7800 XT" ||
		g.UtilPercent == nil || *g.UtilPercent != 42 ||
		g.PowerW == nil || *g.PowerW != 115 ||
		g.FreqMHz == nil || *g.FreqMHz != 2100 ||
		g.TempC == nil || *g.TempC != 58 ||
		g.VRAMPercent == nil || *g.VRAMPercent != 25 {
		t.Fatalf("unexpected AMD GPU stats: %+v", g)
	}
}

func TestParseNvidiaSmiCSV(t *testing.T) {
	raw := []byte("0, NVIDIA GeForce RTX 4070, 55, 112.5, 2475, 4096, 12288, 61\n1, NVIDIA T4, N/A, [Not Supported], 585, 1024, 16384, 48\n")
	gpus := parseNvidiaSmiCSV(raw)
	if len(gpus) != 2 {
		t.Fatalf("len = %d, want 2", len(gpus))
	}
	if gpus[0].Name != "NVIDIA GeForce RTX 4070" || *gpus[0].UtilPercent != 55 || *gpus[0].PowerW != 112.5 || *gpus[0].FreqMHz != 2475 || *gpus[0].TempC != 61 {
		t.Fatalf("gpu 0 mismatch: %+v", gpus[0])
	}
	if gpus[1].UtilPercent != nil || gpus[1].PowerW != nil || *gpus[1].TempC != 48 {
		t.Fatalf("gpu 1 mismatch: %+v", gpus[1])
	}
}
