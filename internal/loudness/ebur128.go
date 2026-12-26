// Package loudness implements per-track linear loudness measurement and gain
// calculation following ITU-R BS.1770-4 / EBU R128 (matching libebur128).
package loudness

import (
	"errors"
	"math"
)

const (
	// DefaultTargetLUFS is the standard streaming integrated loudness target.
	DefaultTargetLUFS = -14.0
	// DefaultPeakCeilingDB leaves 1 dB headroom below digital full scale to
	// prevent clipping and inter-sample overs.
	DefaultPeakCeilingDB = -1.0
	// MaxBoostDB limits upward linear amplification on unusually quiet tracks.
	MaxBoostDB = 12.0
	// MinGainDB limits downward attenuation on extreme outlier files.
	MinGainDB = -24.0

	absoluteGateLUFS     = -70.0
	relativeGateOffsetLU = -10.0
	loudnessOffset       = -0.691
)

var (
	// DefaultPeakCeiling is the linear amplitude corresponding to DefaultPeakCeilingDB.
	DefaultPeakCeiling = math.Pow(10.0, DefaultPeakCeilingDB/20.0)

	// absGateEnergy is the linear mean-square energy corresponding to -70 LUFS.
	absGateEnergy = math.Pow(10.0, (absoluteGateLUFS-loudnessOffset)/10.0)
	// relGateRatio is 10^(-10/10) = 0.1 for the -10 LU relative gate.
	relGateRatio = math.Pow(10.0, relativeGateOffsetLU/10.0)

	// ErrInvalidSampleRate is returned when a non-positive or unsupported sample rate is provided.
	ErrInvalidSampleRate = errors.New("loudness: invalid sample rate")
)

// Measurement holds the integrated loudness and linear sample peak of a track.
type Measurement struct {
	// IntegratedLUFS is the EBU R128 / ITU-R BS.1770-4 gated integrated loudness in LUFS.
	IntegratedLUFS float64
	// Peak is the maximum absolute linear sample amplitude across all channels.
	Peak float64
	// Valid is false when the track is silent or contains no usable audio.
	Valid bool
}

// biquad implements a Direct Form II Transposed second-order IIR filter.
type biquad struct {
	b0, b1, b2 float64
	a1, a2     float64
	z1, z2     float64
}

func (b *biquad) process(x float64) float64 {
	y := b.b0*x + b.z1
	b.z1 = b.b1*x - b.a1*y + b.z2
	b.z2 = b.b2*x - b.a2*y
	return y
}

// initKWeighting computes ITU-R BS.1770-4 K-weighting biquad coefficients for
// an arbitrary sample rate using the exact bilinear-transform design from libebur128.
func initKWeighting(sampleRate int) (pre, rlb biquad) {
	fs := float64(sampleRate)

	// Stage 1: High-shelf pre-filter (acoustic head effect).
	const (
		shelfF0 = 1681.974450955533
		shelfG  = 3.999843853973347
		shelfQ  = 0.7071752369554196
	)
	k1 := math.Tan(math.Pi * shelfF0 / fs)
	vh := math.Pow(10.0, shelfG/20.0)
	vb := math.Pow(vh, 0.4996667741545416)
	a0 := 1.0 + k1/shelfQ + k1*k1
	pre = biquad{
		b0: (vh + vb*k1/shelfQ + k1*k1) / a0,
		b1: 2.0 * (k1*k1 - vh) / a0,
		b2: (vh - vb*k1/shelfQ + k1*k1) / a0,
		a1: 2.0 * (k1*k1 - 1.0) / a0,
		a2: (1.0 - k1/shelfQ + k1*k1) / a0,
	}

	// Stage 2: RLB high-pass filter. Note that rb = [1, -2, 1] is intentionally
	// not divided by a0 to match ITU-R BS.1770-4 Table 2 and libebur128.
	const (
		hpF0 = 38.13547087602444
		hpQ  = 0.5003270373238773
	)
	k2 := math.Tan(math.Pi * hpF0 / fs)
	hpDenom := 1.0 + k2/hpQ + k2*k2
	rlb = biquad{
		b0: 1.0,
		b1: -2.0,
		b2: 1.0,
		a1: 2.0 * (k2*k2 - 1.0) / hpDenom,
		a2: (1.0 - k2/hpQ + k2*k2) / hpDenom,
	}

	return pre, rlb
}

// Meter streams stereo PCM frames to compute ITU-R BS.1770-4 integrated
// loudness and linear sample peak in constant memory per 100 ms hop.
type Meter struct {
	sampleRate int
	hopFrames  int

	preL, rlbL biquad
	preR, rlbR biquad

	curSum    float64
	curFrames int

	// Ring buffer of the last four 100 ms sub-blocks forming a 400 ms window
	// with 75% overlap.
	subSums   [4]float64
	subCounts [4]int
	subIdx    int
	subCount  int

	blockEnergies []float64

	totalSum    float64
	totalFrames int
	peak        float64
}

// NewMeter constructs a stereo EBU R128 loudness meter for sampleRate Hz.
func NewMeter(sampleRate int) (*Meter, error) {
	if sampleRate < 4000 || sampleRate > 768000 {
		return nil, ErrInvalidSampleRate
	}
	hop := int(math.Round(float64(sampleRate) * 0.1))
	if hop < 1 {
		hop = 1
	}
	pre, rlb := initKWeighting(sampleRate)
	return &Meter{
		sampleRate: sampleRate,
		hopFrames:  hop,
		preL:       pre,
		rlbL:       rlb,
		preR:       pre,
		rlbR:       rlb,
	}, nil
}

// Process feeds stereo floating-point PCM frames into the meter.
func (m *Meter) Process(samples [][2]float64) {
	for i := range samples {
		l := samples[i][0]
		r := samples[i][1]

		if al := math.Abs(l); al > m.peak {
			m.peak = al
		}
		if ar := math.Abs(r); ar > m.peak {
			m.peak = ar
		}

		fl := m.rlbL.process(m.preL.process(l))
		fr := m.rlbR.process(m.preR.process(r))

		energy := fl*fl + fr*fr
		m.curSum += energy
		m.curFrames++
		m.totalSum += energy
		m.totalFrames++

		if m.curFrames == m.hopFrames {
			m.pushSubBlock()
		}
	}
}

func (m *Meter) pushSubBlock() {
	m.subSums[m.subIdx] = m.curSum
	m.subCounts[m.subIdx] = m.curFrames
	m.subIdx = (m.subIdx + 1) % 4
	m.subCount++
	m.curSum = 0
	m.curFrames = 0

	if m.subCount >= 4 {
		sum := m.subSums[0] + m.subSums[1] + m.subSums[2] + m.subSums[3]
		frames := m.subCounts[0] + m.subCounts[1] + m.subCounts[2] + m.subCounts[3]
		if frames > 0 {
			m.blockEnergies = append(m.blockEnergies, sum/float64(frames))
		}
	}
}

// Finish evaluates the two-stage ITU-R BS.1770-4 gated integrated loudness and
// returns the final Measurement.
func (m *Meter) Finish() Measurement {
	if m.totalFrames == 0 || m.peak == 0 {
		return Measurement{}
	}

	// Stage 1: absolute gate at -70 LUFS.
	var absSum float64
	var absCount int
	for _, z := range m.blockEnergies {
		if z > absGateEnergy {
			absSum += z
			absCount++
		}
	}

	if absCount == 0 {
		// Short clips (< 400 ms) have no full gating block; fall back to
		// whole-clip mean square energy when above the absolute threshold.
		if len(m.blockEnergies) == 0 {
			z := m.totalSum / float64(m.totalFrames)
			if z > absGateEnergy {
				return Measurement{
					IntegratedLUFS: loudnessOffset + 10.0*math.Log10(z),
					Peak:           m.peak,
					Valid:          true,
				}
			}
		}
		return Measurement{Peak: m.peak}
	}

	// Stage 2: relative gate at ungated loudness - 10 LU.
	relThreshold := (absSum / float64(absCount)) * relGateRatio
	var relSum float64
	var relCount int
	for _, z := range m.blockEnergies {
		if z > absGateEnergy && z > relThreshold {
			relSum += z
			relCount++
		}
	}
	if relCount == 0 {
		return Measurement{Peak: m.peak}
	}

	return Measurement{
		IntegratedLUFS: loudnessOffset + 10.0*math.Log10(relSum/float64(relCount)),
		Peak:           m.peak,
		Valid:          true,
	}
}

// LinearGain calculates a constant per-track linear amplitude multiplier to
// align m to targetLUFS while clamping boost/attenuation and preventing clipping
// above DefaultPeakCeiling (-1.0 dBFS).
func LinearGain(m Measurement, targetLUFS float64) float64 {
	if !m.Valid || math.IsNaN(m.IntegratedLUFS) || math.IsInf(m.IntegratedLUFS, 0) {
		return 1.0
	}
	if math.IsNaN(targetLUFS) || math.IsInf(targetLUFS, 0) {
		targetLUFS = DefaultTargetLUFS
	}

	gainDB := targetLUFS - m.IntegratedLUFS
	if gainDB > MaxBoostDB {
		gainDB = MaxBoostDB
	}
	if gainDB < MinGainDB {
		gainDB = MinGainDB
	}

	gain := math.Pow(10.0, gainDB/20.0)
	if m.Peak > 0 && gain*m.Peak > DefaultPeakCeiling {
		gain = DefaultPeakCeiling / m.Peak
	}
	if gain <= 0 || math.IsNaN(gain) || math.IsInf(gain, 0) {
		return 1.0
	}
	return gain
}
