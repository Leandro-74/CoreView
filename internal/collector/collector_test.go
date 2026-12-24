package collector

import (
	"testing"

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
