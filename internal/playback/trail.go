package playback

import "math"

const (
	// SpectralTrailDepth is the number of rendered frames kept around the cover.
	SpectralTrailDepth = 8
	// SpectralTrailBands merges adjacent analyzer bands so the narrow ring stays readable.
	SpectralTrailBands = 32
)

// SpectralTrail stores recent spectrum frames for the radial spectrum effect.
// Each push merges pairs of analyzer bands and keeps the newest frame at index
// zero; rendering walks outward into older frames. Left and right channels are
// kept separately so the effect can split the ring when the source is stereo.
type SpectralTrail struct {
	frames [2][SpectralTrailDepth][SpectralTrailBands]float32
	head   int
	filled int
	songID int64
	stereo bool
}

// EnsureSong discards history when the playing song changes.
func (t *SpectralTrail) EnsureSong(songID int64) {
	if t.songID != songID {
		*t = SpectralTrail{songID: songID}
	}
}

// Push appends combined levels and clears any previous stereo association.
func (t *SpectralTrail) Push(levels []float64) {
	t.push(levels, levels)
	t.stereo = false
}

// PushStereo appends separate channel levels. Once the source has produced a
// right channel, the split is retained until the song changes.
func (t *SpectralTrail) PushStereo(levelsL, levelsR []float64) {
	t.push(levelsL, levelsR)
	t.stereo = true
}

func (t *SpectralTrail) push(levelsL, levelsR []float64) {
	t.head = (t.head + 1) % SpectralTrailDepth
	for band := range t.frames[0][t.head] {
		t.frames[0][t.head][band] = mergedBand(levelsL, band)
		t.frames[1][t.head][band] = mergedBand(levelsR, band)
	}
	if t.filled < SpectralTrailDepth {
		t.filled++
	}
}

func mergedBand(levels []float64, band int) float32 {
	index := band * 2
	var level float64
	if index < len(levels) {
		level = levels[index]
	}
	if index+1 < len(levels) {
		level = max(level, levels[index+1])
	}
	if math.IsNaN(level) || math.IsInf(level, 0) {
		level = 0
	}
	return float32(Clamp(level, 0, 1))
}

// Level returns the combined band level at the given age, where zero is newest.
func (t *SpectralTrail) Level(age, band int) float64 {
	return (t.LevelSide(age, band, 0) + t.LevelSide(age, band, 1)) / 2
}

// LevelSide returns one channel's level; side 0 is left and 1 is right.
func (t *SpectralTrail) LevelSide(age, band, side int) float64 {
	if age < 0 || age >= t.filled || band < 0 || band >= SpectralTrailBands || side < 0 || side > 1 {
		return 0
	}
	index := (t.head - age + SpectralTrailDepth) % SpectralTrailDepth
	return float64(t.frames[side][index][band])
}

// Stereo reports whether the current history was built from separate channels.
func (t *SpectralTrail) Stereo() bool { return t.stereo }

// Filled reports how many history frames have been recorded.
func (t *SpectralTrail) Filled() int { return t.filled }

// Reset drops all history while keeping no song association.
func (t *SpectralTrail) Reset() { *t = SpectralTrail{} }
