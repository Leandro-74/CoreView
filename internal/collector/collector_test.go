package collector

import (
	"math"
	"runtime"
	"testing"

	"github.com/shirou/gopsutil/v4/cpu"

	"coreview/internal/protocol"
)

func TestCollectBasic(t *testing.T) {
	c := New()
	rep := c.Collect()
	if rep.BootID == "" || rep.AgentStartID == "" {
		t.Fatalf("missing ids: %+v", rep)
	}
	rep.Seq = 1 // the agent assigns sequence numbers
	if err := protocol.ValidateReport(rep); err != nil {
		t.Fatalf("collected report invalid: %v (%+v)", err, rep)
	}
	if rep.UptimeSecs == 0 {
		t.Fatal("uptime should be > 0 on a running test machine")
	}
	// Second call may produce a CPU percentage from the delta, but must
	// never produce an invalid report either way.
	rep2 := c.Collect()
	rep2.Seq = 2
	if err := protocol.ValidateReport(rep2); err != nil {
		t.Fatalf("second report invalid: %v", err)
	}
}

func TestMetricSanitizationAndLinuxGuestMath(t *testing.T) {
	if sanitizePercent(math.NaN()) != nil || sanitizePercent(-1) != nil || sanitizePercent(math.Inf(1)) != nil {
		t.Fatal("invalid percent not rejected")
	}
	if p := sanitizePercent(102); p == nil || *p != 100 {
		t.Fatalf("clamp >100 = %v, want 100", p)
	}
	if sanitizeNonNeg(math.Inf(1)) != nil || sanitizeNonNeg(-0.1) != nil {
		t.Fatal("invalid load average not rejected")
	}
	if runtime.GOOS == "linux" {
		ts := cpu.TimesStat{User: 10, Nice: 2, System: 3, Idle: 85, Guest: 5, GuestNice: 1}
		if got := totalCPUTime(ts); got != 100 {
			t.Fatalf("Linux totalCPUTime = %v, want 100 (must not double-count Guest/GuestNice)", got)
		}
	}
}
