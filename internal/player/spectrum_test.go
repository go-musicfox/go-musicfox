package player

import (
	"math"
	"testing"
	"time"

	"github.com/charmbracelet/harmonica"
)

func TestPCMAnalyzerDetectsSineWave(t *testing.T) {
	analyzer := NewPCMAnalyzer(100 * time.Millisecond)
	defer analyzer.Close()

	const (
		sampleRate = 44100.0
		frequency  = 440.0
	)
	samples := make([]float32, spectrumFFTSize)
	for index := range samples {
		samples[index] = float32(math.Sin(2 * math.Pi * frequency * float64(index) / sampleRate))
	}
	analyzer.NewConsumer()(sampleRate, samples, nil)

	expectedBand := int(math.Log(frequency/60) / math.Log(16000.0/60) * SpectrumBandCount)
	deadline := time.After(time.Second)
	for {
		frame := analyzer.Spectrum()
		peakBand, peakLevel := 0, 0.0
		for index, level := range frame.Levels {
			if level > peakLevel {
				peakBand, peakLevel = index, level
			}
		}
		if peakLevel > 0 {
			if distance := abs(peakBand - expectedBand); distance > 2 {
				t.Fatalf("peak band = %d, want near %d", peakBand, expectedBand)
			}
			if frame.Stereo {
				t.Fatal("mono source reported a separate right channel")
			}
			return
		}
		select {
		case <-deadline:
			t.Fatal("analyzer did not publish a spectrum frame")
		case <-time.After(10 * time.Millisecond):
		}
	}
}

func TestPCMAnalyzerClearsFrameForNewConsumer(t *testing.T) {
	analyzer := NewPCMAnalyzer(100 * time.Millisecond)
	defer analyzer.Close()

	consumer := analyzer.NewConsumer()
	consumer(44100, []float32{1, 1, 1, 1}, nil)
	consumer = analyzer.NewConsumer()
	consumer(44100, nil, nil)

	frame := analyzer.Spectrum()
	for _, level := range frame.Levels {
		if level != 0 {
			t.Fatalf("new consumer left stale level %f", level)
		}
	}
}

func TestPCMAnalyzerSpringApproachesWithoutOvershoot(t *testing.T) {
	analyzer := NewPCMAnalyzer(100 * time.Millisecond)
	defer analyzer.Close()

	target := SpectrumFrame{}
	target.LevelsL[0] = 1
	previous := 0.0
	for frame := 0; frame < 10; frame++ {
		level := analyzer.springFrame(target).LevelsL[0]
		if level < previous || level > target.LevelsL[0] {
			t.Fatalf("frame %d level = %f, previous = %f, target = %f", frame, level, previous, target.LevelsL[0])
		}
		previous = level
	}
	if previous <= 0 || previous >= target.LevelsL[0] {
		t.Fatalf("level = %f, want a fractional value between 0 and %f", previous, target.LevelsL[0])
	}
}

func TestPCMAnalyzerAdvancesSpringWithoutNewPCM(t *testing.T) {
	analyzer := NewPCMAnalyzer(time.Hour)
	defer analyzer.Close()
	analyzer.springL = harmonica.NewSpring(harmonica.FPS(60), 9, 1)

	// Seed spring with an initial position and feed a high target.
	target := SpectrumFrame{}
	target.LevelsL[0] = 1
	first := analyzer.springFrame(target).LevelsL[0]
	second := analyzer.springFrame(target).LevelsL[0]
	if first <= 0 || second <= first || second >= 1 {
		t.Fatalf("spring levels = %f, %f, want increasing fractional values", first, second)
	}
}

func abs(value int) int {
	if value < 0 {
		return -value
	}
	return value
}

func TestPCMAnalyzerStereoSeparatesChannels(t *testing.T) {
	analyzer := NewPCMAnalyzer(100 * time.Millisecond)
	defer analyzer.Close()

	const sampleRate = 44100.0

	// Left: 440 Hz sine, Right: 1000 Hz sine
	samplesL := make([]float32, spectrumFFTSize)
	samplesR := make([]float32, spectrumFFTSize)
	for i := range samplesL {
		samplesL[i] = float32(math.Sin(2 * math.Pi * 440 * float64(i) / sampleRate))
		samplesR[i] = float32(math.Sin(2 * math.Pi * 1000 * float64(i) / sampleRate))
	}
	analyzer.NewConsumer()(sampleRate, samplesL, samplesR)

	expectedL := int(math.Log(440.0/60) / math.Log(16000.0/60) * SpectrumBandCount)
	expectedR := int(math.Log(1000.0/60) / math.Log(16000.0/60) * SpectrumBandCount)

	deadline := time.After(time.Second)
	for {
		frame := analyzer.Spectrum()

		peakL, peakR := findPeakBand(frame.LevelsL), findPeakBand(frame.LevelsR)
		if frame.LevelsL[peakL] > 0 && frame.LevelsR[peakR] > 0 {
			if abs(peakL-expectedL) > 2 {
				t.Fatalf("L peak band = %d, want near %d", peakL, expectedL)
			}
			if abs(peakR-expectedR) > 2 {
				t.Fatalf("R peak band = %d, want near %d", peakR, expectedR)
			}
			if !frame.Stereo {
				t.Fatal("separate left and right channels did not set the stereo flag")
			}
			return
		}
		select {
		case <-deadline:
			t.Fatal("stereo analyzer did not produce separate L/R levels")
		case <-time.After(10 * time.Millisecond):
		}
	}
}

func findPeakBand(levels [SpectrumBandCount]float64) int {
	peakBand, peakLevel := 0, 0.0
	for band, level := range levels {
		if level > peakLevel {
			peakBand, peakLevel = band, level
		}
	}
	return peakBand
}

// TestPCMAnalyzerRawRingConcurrentReadWriteNoRace exercises the raw PCM ring
// buffer from both sides at once: the audio callback (consume) writes while the
// render side (RawSamples) reads. Regression test for the data race between the
// two; run with -race.
func TestPCMAnalyzerRawRingConcurrentReadWriteNoRace(t *testing.T) {
	analyzer := NewPCMAnalyzer(time.Hour) // long interval: keep analyze loop idle
	defer analyzer.Close()
	consumer := analyzer.NewConsumer()

	samples := make([]float32, 64)
	for i := range samples {
		samples[i] = float32(i) / 64
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 2000; i++ {
			consumer(44100, samples, nil)
		}
	}()

	var frame RawSampleFrame
	for i := 0; i < 2000; i++ {
		frame = analyzer.RawSamples(frame)
		if frame.Count > len(frame.SamplesL) {
			t.Fatalf("RawSamples returned count %d > buffer %d", frame.Count, len(frame.SamplesL))
		}
	}
	<-done
}

// TestPCMAnalyzerRawRingResetConcurrent ensures NewConsumer's ring reset does
// not race with RawSamples reads either.
func TestPCMAnalyzerRawRingResetConcurrent(t *testing.T) {
	analyzer := NewPCMAnalyzer(time.Hour)
	defer analyzer.Close()

	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 200; i++ {
			consumer := analyzer.NewConsumer()
			consumer(44100, []float32{0.1, 0.2, 0.3}, nil)
		}
	}()
	var frame RawSampleFrame
	for i := 0; i < 200; i++ {
		frame = analyzer.RawSamples(frame)
	}
	<-done
}

// TestPCMAnalyzerStateResetConcurrentNoRace runs the analyze loop at a short
// interval (so avgLevels/target are actively read and written in the run
// goroutine) while NewConsumer resets the analyzer state concurrently — the
// song-switch pattern. Regression test for the avgLevelsL/R + target data
// races, which the idle-loop tests below cannot trigger.
func TestPCMAnalyzerStateResetConcurrentNoRace(t *testing.T) {
	analyzer := NewPCMAnalyzer(time.Millisecond)
	defer analyzer.Close()

	samples := make([]float32, 256)
	for i := range samples {
		samples[i] = float32(i%17) / 17
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 300; i++ {
			consumer := analyzer.NewConsumer()
			for j := 0; j < 20; j++ {
				consumer(44100, samples, nil)
				time.Sleep(200 * time.Microsecond)
			}
		}
	}()
	for i := 0; i < 300; i++ {
		_ = analyzer.Spectrum()
		time.Sleep(200 * time.Microsecond)
	}
	<-done
}

type staticSpectrumStub struct{}

func (staticSpectrumStub) Spectrum() SpectrumFrame                  { return SpectrumFrame{} }
func (staticSpectrumStub) RawSamples(RawSampleFrame) RawSampleFrame { return RawSampleFrame{} }

type dynamicSpectrumStub struct {
	staticSpectrumStub
	available bool
}

func (d dynamicSpectrumStub) SpectrumAvailable() bool { return d.available }

func TestHasSpectrum(t *testing.T) {
	if sp, ok := HasSpectrum(nil); ok || sp != nil {
		t.Fatalf("HasSpectrum(nil) = (%v, %v), want (nil, false)", sp, ok)
	}
	if sp, ok := HasSpectrum("not-a-provider"); ok || sp != nil {
		t.Fatalf("HasSpectrum(string) = (%v, %v), want (nil, false)", sp, ok)
	}
	if sp, ok := HasSpectrum(staticSpectrumStub{}); !ok || sp == nil {
		t.Fatalf("HasSpectrum(staticSpectrumStub) = (%v, %v), want (non-nil, true)", sp, ok)
	}
	if sp, ok := HasSpectrum(dynamicSpectrumStub{available: false}); ok || sp != nil {
		t.Fatalf("HasSpectrum(unavailable) = (%v, %v), want (nil, false)", sp, ok)
	}
	if sp, ok := HasSpectrum(dynamicSpectrumStub{available: true}); !ok || sp == nil {
		t.Fatalf("HasSpectrum(available) = (%v, %v), want (non-nil, true)", sp, ok)
	}
}
