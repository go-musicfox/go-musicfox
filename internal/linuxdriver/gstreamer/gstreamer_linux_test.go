//go:build linux && (amd64 || arm64 || loong64 || ppc64le || riscv64)

package gstreamer

import (
	"testing"
	"time"
)

func TestLinuxGStreamerProbeAndPipelineLifecycle(t *testing.T) {
	probe := Probe()
	if !probe.Ready {
		t.Skipf("gstreamer unavailable in this Linux environment: %s", probe.Summary())
	}

	p, err := NewPipeline(PipelineOptions{
		AudioSink:      "auto",
		EnableSpectrum: true,
	})
	if err != nil {
		t.Fatalf("NewPipeline() error = %v", err)
	}
	defer p.Close()

	if err := p.SetVolume(0.5); err != nil {
		t.Fatalf("SetVolume() error = %v", err)
	}
	if err := p.SetState(StateReady); err != nil {
		t.Fatalf("SetState(READY) error = %v", err)
	}
	p.FlushBus()
	if _, ok := p.PollBus(10 * time.Millisecond); ok {
		t.Log("drained post-READY bus event")
	}

	// Close must be idempotent.
	p.Close()
	p.Close()
}

func TestLinuxGStreamerRepeatedTrackSwitchSoak(t *testing.T) {
	probe := Probe()
	if !probe.Ready {
		t.Skipf("gstreamer unavailable in this Linux environment: %s", probe.Summary())
	}

	p, err := NewPipeline(PipelineOptions{
		AudioSink:      "auto",
		EnableSpectrum: true,
	})
	if err != nil {
		t.Fatalf("NewPipeline() error = %v", err)
	}
	defer p.Close()

	// Exercise 50 consecutive track URI/state transitions to verify bus flushing,
	// ref-counting, and purego callback stability under repeated switches.
	for i := range 50 {
		if err := p.SetState(StateReady); err != nil {
			t.Fatalf("switch %d: SetState(READY) error = %v", i, err)
		}
		p.FlushBus()
		if err := p.SetURI("file:///nonexistent-soak-check.flac"); err != nil {
			t.Fatalf("switch %d: SetURI() error = %v", i, err)
		}
	}
	if err := p.SetState(StateNull); err != nil {
		t.Fatalf("final SetState(NULL) error = %v", err)
	}
}
