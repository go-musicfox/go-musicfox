package playback

import (
	"math"
	"testing"
)

func TestSpectralTrailMergesBandsAndKeepsHistory(t *testing.T) {
	var trail SpectralTrail
	levels := make([]float64, 64)
	levels[0], levels[1] = 0.2, 0.8
	levels[2] = 0.5
	trail.Push(levels)
	if got := trail.Level(0, 0); math.Abs(got-0.8) > 1e-6 {
		t.Fatalf("band 0 = %v, want merged peak 0.8", got)
	}
	if got := trail.Level(0, 1); math.Abs(got-0.5) > 1e-6 {
		t.Fatalf("band 1 = %v, want 0.5", got)
	}
	if trail.Filled() != 1 {
		t.Fatalf("filled = %d, want 1", trail.Filled())
	}
	levels[0], levels[1], levels[2] = 0, 0, 0
	trail.Push(levels)
	if got := trail.Level(0, 0); got != 0 {
		t.Fatalf("newest band 0 = %v, want 0", got)
	}
	if got := trail.Level(1, 0); math.Abs(got-0.8) > 1e-6 {
		t.Fatalf("previous band 0 = %v, want 0.8", got)
	}
}

func TestSpectralTrailDropsOldestFrame(t *testing.T) {
	var trail SpectralTrail
	levels := make([]float64, 64)
	for i := range SpectralTrailDepth + 1 {
		levels[0] = float64(i+1) / 100
		trail.Push(levels)
	}
	if got := trail.Level(0, 0); math.Abs(got-0.09) > 1e-6 {
		t.Fatalf("newest = %v, want 0.09", got)
	}
	if got := trail.Level(SpectralTrailDepth-1, 0); math.Abs(got-0.02) > 1e-6 {
		t.Fatalf("oldest kept = %v, want 0.02", got)
	}
	if trail.Filled() != SpectralTrailDepth {
		t.Fatalf("filled = %d, want %d", trail.Filled(), SpectralTrailDepth)
	}
	if got := trail.Level(SpectralTrailDepth, 0); got != 0 {
		t.Fatalf("out-of-range age = %v, want 0", got)
	}
}

func TestSpectralTrailResetsOnSongChange(t *testing.T) {
	var trail SpectralTrail
	levels := make([]float64, 64)
	levels[0] = 0.7
	trail.EnsureSong(1)
	trail.Push(levels)
	if trail.Filled() != 1 {
		t.Fatal("history was not recorded")
	}
	trail.EnsureSong(2)
	if trail.Filled() != 0 {
		t.Fatal("song change kept previous history")
	}
	if got := trail.Level(0, 0); got != 0 {
		t.Fatalf("song change kept level %v", got)
	}
}

func TestSpectralTrailSanitizesInvalidLevels(t *testing.T) {
	var trail SpectralTrail
	levels := make([]float64, 64)
	levels[0] = math.NaN()
	levels[2] = math.Inf(1)
	levels[4] = -1
	levels[6] = 2
	trail.Push(levels)
	for band, want := range []float64{0, 0, 0, 1} {
		if got := trail.Level(0, band); math.Abs(got-want) > 1e-6 {
			t.Fatalf("band %d = %v, want %v", band, got, want)
		}
	}
	for _, args := range [][2]int{{-1, 0}, {0, -1}, {0, SpectralTrailBands}} {
		if got := trail.Level(args[0], args[1]); got != 0 {
			t.Fatalf("out-of-range level(%d,%d) = %v, want 0", args[0], args[1], got)
		}
	}
	trail.Reset()
	if trail.Filled() != 0 {
		t.Fatal("reset kept history")
	}
}

func TestSpectralTrailSeparatesStereoChannels(t *testing.T) {
	var trail SpectralTrail
	left := make([]float64, 64)
	right := make([]float64, 64)
	left[0], left[1] = 0.9, 0.1
	right[0], right[1] = 0.2, 0.2
	trail.PushStereo(left, right)
	if !trail.Stereo() {
		t.Fatal("stereo push was not recorded")
	}
	if got := trail.LevelSide(0, 0, 0); math.Abs(got-0.9) > 1e-6 {
		t.Fatalf("left band = %v, want 0.9", got)
	}
	if got := trail.LevelSide(0, 0, 1); math.Abs(got-0.2) > 1e-6 {
		t.Fatalf("right band = %v, want 0.2", got)
	}
	if got := trail.Level(0, 0); math.Abs(got-0.55) > 1e-6 {
		t.Fatalf("combined band = %v, want 0.55", got)
	}
	trail.Push(left)
	if trail.Stereo() {
		t.Fatal("combined push kept stereo history")
	}
	for _, args := range [][3]int{{0, 0, -1}, {0, 0, 2}, {0, -1, 0}, {0, SpectralTrailBands, 0}} {
		if got := trail.LevelSide(args[0], args[1], args[2]); got != 0 {
			t.Fatalf("out-of-range levelSide(%v) = %v, want 0", args, got)
		}
	}
	trail.PushStereo(left, right)
	trail.EnsureSong(2)
	if trail.Stereo() || trail.Filled() != 0 {
		t.Fatal("song change kept stereo history")
	}
}
