// Package collector gathers basic, data-minimal host metrics.
//
// Only aggregate health metrics are collected by default: CPU,
// memory, disk usage of the system root, network counters, uptime,
// and load average. No process lists, command lines, locations, or
// per-connection flows.
package collector

import (
	"math"
	"os"
	"runtime"
	"time"

	"github.com/google/uuid"
	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/host"
	"github.com/shirou/gopsutil/v4/load"
	"github.com/shirou/gopsutil/v4/mem"
	"github.com/shirou/gopsutil/v4/net"

	"coreview/internal/protocol"
)

type Collector struct {
	rootPath     string
	bootID       string
	agentStartID string
	prevTimes    *cpu.TimesStat
	prevPerCore  []cpu.TimesStat
	hw           hardwareState
}

// New returns a Collector for the running OS (Linux or Windows).
func New() *Collector {
	root := "/"
	if runtime.GOOS == "windows" {
		drive := os.Getenv("SystemDrive")
		if drive == "" {
			drive = "C:"
		}
		root = drive + `\`
	}
	return &Collector{
		rootPath:     root,
		bootID:       bootID(),
		agentStartID: uuid.NewString(),
	}
}

// BootID returns the stable per-boot identifier of this device boot.
func (c *Collector) BootID() string { return c.bootID }

// AgentStartID identifies this particular agent process run.
func (c *Collector) AgentStartID() string { return c.agentStartID }

func (c *Collector) Collect() protocol.Report {
	rep := protocol.Report{
		BootID:       c.bootID,
		AgentStartID: c.agentStartID,
		CollectedAt:  time.Now(),
	}
	if uptime, err := host.Uptime(); err == nil {
		rep.UptimeSecs = uptime
	}
	rep.CPUPercent = c.cpuPercent()
	rep.CPUPerCorePercent = c.cpuPerCorePercent()
	if vm, err := mem.VirtualMemory(); err == nil && vm != nil {
		rep.MemoryPercent = sanitizePercent(vm.UsedPercent)
	}
	if du, err := disk.Usage(c.rootPath); err == nil && du != nil {
		rep.DiskPercent = sanitizePercent(du.UsedPercent)
		total, used := du.Total, du.Used
		if used > total {
			used = total
		}
		rep.DiskTotalBytes = &total
		rep.DiskUsedBytes = &used
	}
	if counters, err := net.IOCounters(true); err == nil {
		var rx, tx uint64
		for _, n := range counters {
			rx += n.BytesRecv
			tx += n.BytesSent
		}
		rep.NetworkRxBytes = &rx
		rep.NetworkTxBytes = &tx
	}
	if avg, err := load.Avg(); err == nil && avg != nil {
		rep.LoadAvg1 = sanitizeNonNeg(avg.Load1)
	}
	c.collectHardware(&rep)
	return rep
}

func sanitizePercent(v float64) *float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
		return nil
	}
	if v > 100 {
		v = 100
	}
	return &v
}

func sanitizeNonNeg(v float64) *float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
		return nil
	}
	return &v
}

func totalCPUTime(t cpu.TimesStat) float64 {
	if runtime.GOOS == "linux" {
		// Linux /proc/stat already includes guest/guest_nice in user/nice;
		// gopsutil's TimesStat.Total() adds them a second time.
		return t.User + t.Nice + t.System + t.Idle + t.Iowait + t.Irq + t.Softirq + t.Steal
	}
	return t.Total()
}

// cpuPercent computes utilization since the previous Collect call from
// cumulative CPU times. The first call only primes the baseline.
func (c *Collector) cpuPercent() *float64 {
	times, err := cpu.Times(false)
	if err != nil || len(times) == 0 {
		return nil
	}
	cur := times[0]
	if c.prevTimes == nil {
		c.prevTimes = &cur
		return nil
	}
	prev := c.prevTimes
	c.prevTimes = &cur
	return cpuBusyPercent(cur, *prev)
}

func cpuBusyPercent(cur, prev cpu.TimesStat) *float64 {
	totalDelta := totalCPUTime(cur) - totalCPUTime(prev)
	if totalDelta <= 0 {
		return nil
	}
	idleDelta := (cur.Idle + cur.Iowait) - (prev.Idle + prev.Iowait)
	pct := 100 * (1 - idleDelta/totalDelta)
	return sanitizePercent(pct)
}

func (c *Collector) cpuPerCorePercent() []float64 {
	times, err := cpu.Times(true)
	if err != nil || len(times) == 0 {
		return nil
	}
	if len(times) > 512 {
		times = times[:512]
	}
	if len(c.prevPerCore) != len(times) {
		c.prevPerCore = make([]cpu.TimesStat, len(times))
		copy(c.prevPerCore, times)
		return nil
	}
	out := make([]float64, len(times))
	valid := 0
	for i := range times {
		if p := cpuBusyPercent(times[i], c.prevPerCore[i]); p != nil {
			out[i] = *p
			valid++
		}
	}
	copy(c.prevPerCore, times)
	if valid == 0 {
		return nil
	}
	return out
}
