// Package collector gathers basic, data-minimal host metrics.
//
// Only aggregate health metrics are collected by default: CPU,
// memory, disk usage of the system root, network counters, uptime,
// and load average. No process lists, command lines, locations, or
// per-connection flows.
package collector

import (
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
}

// New returns a Collector for the running OS (Linux or Windows).
func New() *Collector {
	root := "/"
	if runtime.GOOS == "windows" {
		root = `C:\`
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
	if vm, err := mem.VirtualMemory(); err == nil && vm != nil {
		v := vm.UsedPercent
		rep.MemoryPercent = &v
	}
	if du, err := disk.Usage(c.rootPath); err == nil && du != nil {
		rep.DiskPercent = &du.UsedPercent
		total, used := du.Total, du.Used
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
		v := avg.Load1
		rep.LoadAvg1 = &v
	}
	return rep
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
	totalDelta := cur.Total() - prev.Total()
	if totalDelta <= 0 {
		return nil
	}
	idleDelta := (cur.Idle + cur.Iowait) - (prev.Idle + prev.Iowait)
	pct := 100 * (1 - idleDelta/totalDelta)
	if pct < 0 {
		pct = 0
	}
	if pct > 100 {
		pct = 100
	}
	return &pct
}
