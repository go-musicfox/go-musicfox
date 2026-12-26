package loudness

import (
	"math"
	"testing"
)

func almostEqual(a, b, tol float64) bool {
	return math.Abs(a-b) <= tol
}

func TestInitKWeighting48kHzMatchesITUBS1770(t *testing.T) {
	pre, rlb := initKWeighting(48000)

	// Reference coefficients from ITU-R BS.1770-4 Tables 1 & 2 (48 kHz).
	wantPre := biquad{
		b0: 1.53512485958697,
		b1: -2.69169618940638,
		b2: 1.19839281085285,
		a1: -1.69065929318241,
		a2: 0.73248077421585,
	}
	wantRLB := biquad{
		b0: 1.0,
		b1: -2.0,
		b2: 1.0,
		a1: -1.99004745483398,
		a2: 0.99007225036621,
	}

	const tol = 1e-6
	if !almostEqual(pre.b0, wantPre.b0, tol) ||
		!almostEqual(pre.b1, wantPre.b1, tol) ||
		!almostEqual(pre.b2, wantPre.b2, tol) ||
		!almostEqual(pre.a1, wantPre.a1, tol) ||
		!almostEqual(pre.a2, wantPre.a2, tol) {
		t.Fatalf("pre filter = %+v, want %+v", pre, wantPre)
	}
	if !almostEqual(rlb.b0, wantRLB.b0, tol) ||
		!almostEqual(rlb.b1, wantRLB.b1, tol) ||
		!almostEqual(rlb.b2, wantRLB.b2, tol) ||
		!almostEqual(rlb.a1, wantRLB.a1, tol) ||
		!almostEqual(rlb.a2, wantRLB.a2, tol) {
		t.Fatalf("rlb filter = %+v, want %+v", rlb, wantRLB)
	}
}

func stereoSine(sampleRate int, freqHz, amplitude float64, seconds float64) [][2]float64 {
	n := int(math.Round(float64(sampleRate) * seconds))
	out := make([][2]float64, n)
	omega := 2.0 * math.Pi * freqHz / float64(sampleRate)
	for i := range out {
		v := amplitude * math.Sin(omega*float64(i))
		out[i] = [2]float64{v, v}
	}
	return out
}

func TestMeterStereo1kHzCalibrationAcrossSampleRates(t *testing.T) {
	// A stereo 1 kHz sine with peak amplitude A has RMS = A/sqrt(2) per channel
	// (raw stereo energy = A^2). The K-weighting shelf adds +0.691 dB at 1 kHz,
	// cancelling the -0.691 ITU-R BS.1770 offset so integrated loudness equals
	// 20*log10(A) LUFS. With A = 0.1 (-20 dBFS peak), expected loudness is -20.0 LUFS.
	const amplitude = 0.1
	wantLUFS := 20.0 * math.Log10(amplitude)

	for _, sr := range []int{44100, 48000, 96000} {
		meter, err := NewMeter(sr)
		if err != nil {
			t.Fatalf("NewMeter(%d) error = %v", sr, err)
		}
		meter.Process(stereoSine(sr, 1000, amplitude, 2.0))
		m := meter.Finish()
		if !m.Valid {
			t.Fatalf("sr=%d: expected valid measurement", sr)
		}
		if !almostEqual(m.IntegratedLUFS, wantLUFS, 0.1) {
			t.Fatalf("sr=%d: IntegratedLUFS = %.3f, want %.3f (±0.1)", sr, m.IntegratedLUFS, wantLUFS)
		}
		if !almostEqual(m.Peak, amplitude, 1e-4) {
			t.Fatalf("sr=%d: Peak = %.6f, want %.6f", sr, m.Peak, amplitude)
		}
	}
}

func TestMeterKWeightingFrequencyResponse(t *testing.T) {
	const sr = 48000
	measure := func(freq float64) float64 {
		meter, err := NewMeter(sr)
		if err != nil {
			t.Fatal(err)
		}
		meter.Process(stereoSine(sr, freq, 0.25, 2.0))
		return meter.Finish().IntegratedLUFS
	}

	l1k := measure(1000)
	l4k := measure(4000)
	l40 := measure(40)

	// High-shelf boosts 4 kHz by ~3.5-4.0 dB relative to 1 kHz.
	if diff := l4k - l1k; diff < 3.0 || diff > 4.2 {
		t.Fatalf("4kHz - 1kHz = %.2f LU, want ~+3.5..+4.0 LU", diff)
	}
	// RLB high-pass attenuates 40 Hz noticeably relative to 1 kHz.
	if diff := l40 - l1k; diff > -2.5 {
		t.Fatalf("40Hz - 1kHz = %.2f LU, want < -2.5 LU", diff)
	}
}

func TestMeterGatingIgnoresSilenceAndQuietPassages(t *testing.T) {
	const sr = 48000
	meter, err := NewMeter(sr)
	if err != nil {
		t.Fatal(err)
	}

	// 4 seconds of silence + 4 seconds of quiet (-36 LUFS) tone + 8 seconds of
	// -20 LUFS tone + 4 seconds of silence. Absolute gating drops silence and
	// relative gating (-10 LU) drops the -36 LUFS passage; without gating the
	// 20-second clip would measure ~-24 LUFS.
	silence := make([][2]float64, sr*4)
	quiet := stereoSine(sr, 1000, 0.0158, 4.0) // ~ -36 LUFS
	tone := stereoSine(sr, 1000, 0.1, 8.0)     // ~ -20 LUFS

	meter.Process(silence)
	meter.Process(quiet)
	meter.Process(tone)
	meter.Process(silence)

	m := meter.Finish()
	if !m.Valid {
		t.Fatal("expected valid measurement")
	}
	wantLUFS := 20.0 * math.Log10(0.1)
	if !almostEqual(m.IntegratedLUFS, wantLUFS, 0.2) {
		t.Fatalf("gated IntegratedLUFS = %.3f, want %.3f (±0.2)", m.IntegratedLUFS, wantLUFS)
	}
}

func TestMeterHandlesSilenceAndShortClips(t *testing.T) {
	meter, err := NewMeter(44100)
	if err != nil {
		t.Fatal(err)
	}
	meter.Process(make([][2]float64, 44100))
	if m := meter.Finish(); m.Valid {
		t.Fatalf("silent track returned valid measurement: %+v", m)
	}

	shortMeter, err := NewMeter(44100)
	if err != nil {
		t.Fatal(err)
	}
	shortMeter.Process(stereoSine(44100, 1000, 0.2, 0.2))
	if m := shortMeter.Finish(); !m.Valid {
		t.Fatal("200ms non-silent clip should still return valid measurement")
	}
}

func TestLinearGainAttenuatesBoostsAndPreventsClipping(t *testing.T) {
	// Hot pop track at -8 LUFS, peak 1.0, target -14 LUFS -> -6 dB (~0.501).
	hot := Measurement{IntegratedLUFS: -8.0, Peak: 1.0, Valid: true}
	if g := LinearGain(hot, -14.0); !almostEqual(g, math.Pow(10, -6.0/20.0), 1e-6) {
		t.Fatalf("hot track gain = %.6f, want %.6f", g, math.Pow(10, -6.0/20.0))
	}

	// Quiet track with ample headroom: -20 LUFS, peak 0.2, target -14 LUFS -> +6 dB (~1.995).
	quietHeadroom := Measurement{IntegratedLUFS: -20.0, Peak: 0.2, Valid: true}
	if g := LinearGain(quietHeadroom, -14.0); !almostEqual(g, math.Pow(10, 6.0/20.0), 1e-6) {
		t.Fatalf("quiet headroom gain = %.6f, want %.6f", g, math.Pow(10, 6.0/20.0))
	}

	// Dynamic classical track: -22 LUFS, peak 0.8, target -14 LUFS (+8 dB would push peak to ~2.0).
	// Peak ceiling (-1 dBFS ≈ 0.8913) clamps gain to DefaultPeakCeiling / 0.8.
	dynamic := Measurement{IntegratedLUFS: -22.0, Peak: 0.8, Valid: true}
	wantClamped := DefaultPeakCeiling / 0.8
	if g := LinearGain(dynamic, -14.0); !almostEqual(g, wantClamped, 1e-6) {
		t.Fatalf("peak-limited gain = %.6f, want %.6f", g, wantClamped)
	}

	// Ultra-quiet noise floor: -50 LUFS, peak 0.001 -> capped at MaxBoostDB (+12 dB).
	ultraQuiet := Measurement{IntegratedLUFS: -50.0, Peak: 0.001, Valid: true}
	if g := LinearGain(ultraQuiet, -14.0); !almostEqual(g, math.Pow(10, MaxBoostDB/20.0), 1e-6) {
		t.Fatalf("ultra-quiet gain = %.6f, want %.6f", g, math.Pow(10, MaxBoostDB/20.0))
	}

	// Invalid measurement -> unity gain 1.0.
	if g := LinearGain(Measurement{}, -14.0); g != 1.0 {
		t.Fatalf("invalid measurement gain = %.6f, want 1.0", g)
	}
}
