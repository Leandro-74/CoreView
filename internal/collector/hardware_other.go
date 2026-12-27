//go:build !linux && !windows

package collector

import "coreview/internal/protocol"

type hardwareState struct{}

func (c *Collector) collectHardware(rep *protocol.Report) {}
