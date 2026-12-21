//go:build linux && (amd64 || arm64 || loong64 || ppc64le || riscv64)

package libmpv

import (
	"testing"
	"time"
)

func TestLinuxLibMpvProbeAndInstanceLifecycle(t *testing.T) {
	probe := Probe()
	if !probe.Ready {
		t.Skipf("libmpv unavailable in this Linux environment: %s", probe.Summary())
	}

	inst, err := NewInstance(80)
	if err != nil {
		t.Fatalf("NewInstance() error = %v", err)
	}
	defer inst.Close()

	if err := inst.SetPropertyDouble("volume", 50); err != nil {
		t.Fatalf("SetPropertyDouble(volume) error = %v", err)
	}
	if vol, err := inst.GetPropertyDouble("volume"); err != nil || vol < 49 || vol > 51 {
		t.Fatalf("GetPropertyDouble(volume) = (%v, %v), want ~50", vol, err)
	}

	inst.Wakeup()
	_ = inst.WaitEvent(10 * time.Millisecond)

	// Close must be idempotent.
	inst.Close()
	inst.Close()
}
