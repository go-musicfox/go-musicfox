package wasapi

import (
	"math"
	"testing"
)

func TestVolumeCompensationGain(t *testing.T) {
	tests := []struct {
		vol  int
		want float32
	}{
		{-10, 0},
		{0, 0},
		{1, MaxCompensationGain},
		{5, MaxCompensationGain},
		{10, 10.0},
		{20, 5.0},
		{50, 2.0},
		{100, 1.0},
		{150, 1.0},
	}

	for _, tc := range tests {
		got := VolumeCompensationGain(tc.vol)
		if math.Abs(float64(got-tc.want)) > 1e-6 {
			t.Errorf("VolumeCompensationGain(%d) = %v, want %v", tc.vol, got, tc.want)
		}
	}
}

func TestDeinterleaveFloat32StereoUnityGain(t *testing.T) {
	interleaved := []float32{0.1, -0.2, 0.3, -0.4, 0.5, -0.6}
	dstL := make([]float32, 0, 8)
	dstR := make([]float32, 0, 8)

	outL, outR := DeinterleaveFloat32Stereo(interleaved, 3, 1.0, dstL, dstR)
	wantL := []float32{0.1, 0.3, 0.5}
	wantR := []float32{-0.2, -0.4, -0.6}

	if len(outL) != 3 || len(outR) != 3 {
		t.Fatalf("len(outL)=%d len(outR)=%d, want 3, 3", len(outL), len(outR))
	}
	if cap(outL) != 8 || cap(outR) != 8 {
		t.Fatalf("expected buffer reuse, got caps %d, %d", cap(outL), cap(outR))
	}
	for i := range 3 {
		if outL[i] != wantL[i] || outR[i] != wantR[i] {
			t.Fatalf("frame %d = (%v, %v), want (%v, %v)", i, outL[i], outR[i], wantL[i], wantR[i])
		}
	}
}

func TestDeinterleaveFloat32StereoGainAndClamp(t *testing.T) {
	interleaved := []float32{0.2, -0.2, 0.8, -0.9}
	outL, outR := DeinterleaveFloat32Stereo(interleaved, 2, 2.0, nil, nil)

	wantL := []float32{0.4, 1.0}
	wantR := []float32{-0.4, -1.0}
	for i := range 2 {
		if math.Abs(float64(outL[i]-wantL[i])) > 1e-6 || math.Abs(float64(outR[i]-wantR[i])) > 1e-6 {
			t.Fatalf("frame %d = (%v, %v), want (%v, %v)", i, outL[i], outR[i], wantL[i], wantR[i])
		}
	}
}

func TestDeinterleaveFloat32StereoZeroGainAndShortInput(t *testing.T) {
	interleaved := []float32{0.5, -0.5, 0.25, -0.25}
	outL, outR := DeinterleaveFloat32Stereo(interleaved, 2, 0, []float32{1, 1}, []float32{1, 1})
	for i := range 2 {
		if outL[i] != 0 || outR[i] != 0 {
			t.Fatalf("zero gain frame %d = (%v, %v), want (0, 0)", i, outL[i], outR[i])
		}
	}

	emptyL, emptyR := DeinterleaveFloat32Stereo(interleaved, 3, 1.0, outL, outR)
	if len(emptyL) != 0 || len(emptyR) != 0 {
		t.Fatalf("short input returned len (%d, %d), want (0, 0)", len(emptyL), len(emptyR))
	}
}

func TestFillSilenceReusesCapacity(t *testing.T) {
	dstL := []float32{0.5, 0.5, 0.5, 0.5}
	dstR := []float32{-0.5, -0.5, -0.5, -0.5}
	outL, outR := FillSilence(3, dstL, dstR)
	if len(outL) != 3 || len(outR) != 3 {
		t.Fatalf("len = (%d, %d), want (3, 3)", len(outL), len(outR))
	}
	if cap(outL) != 4 || cap(outR) != 4 {
		t.Fatalf("expected buffer reuse, got caps %d, %d", cap(outL), cap(outR))
	}
	for i := range 3 {
		if outL[i] != 0 || outR[i] != 0 {
			t.Fatalf("frame %d = (%v, %v), want (0, 0)", i, outL[i], outR[i])
		}
	}
}
