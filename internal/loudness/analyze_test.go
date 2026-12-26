package loudness

import (
	"context"
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func writeStereoWAV(t *testing.T, path string, sampleRate int, samples [][2]float64) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()

	const (
		channels      = 2
		bitsPerSample = 16
	)
	dataSize := uint32(len(samples) * channels * (bitsPerSample / 8))
	byteRate := uint32(sampleRate * channels * (bitsPerSample / 8))
	blockAlign := uint16(channels * (bitsPerSample / 8))

	// RIFF header
	_, _ = f.Write([]byte("RIFF"))
	_ = binary.Write(f, binary.LittleEndian, uint32(36)+dataSize)
	_, _ = f.Write([]byte("WAVE"))

	// fmt chunk
	_, _ = f.Write([]byte("fmt "))
	_ = binary.Write(f, binary.LittleEndian, uint32(16))
	_ = binary.Write(f, binary.LittleEndian, uint16(1)) // PCM
	_ = binary.Write(f, binary.LittleEndian, uint16(channels))
	_ = binary.Write(f, binary.LittleEndian, uint32(sampleRate))
	_ = binary.Write(f, binary.LittleEndian, byteRate)
	_ = binary.Write(f, binary.LittleEndian, blockAlign)
	_ = binary.Write(f, binary.LittleEndian, uint16(bitsPerSample))

	// data chunk
	_, _ = f.Write([]byte("data"))
	_ = binary.Write(f, binary.LittleEndian, dataSize)
	pcm := make([]int16, len(samples)*2)
	for i, s := range samples {
		pcm[i*2] = int16(math.Round(s[0] * 32767.0))
		pcm[i*2+1] = int16(math.Round(s[1] * 32767.0))
	}
	if err := binary.Write(f, binary.LittleEndian, pcm); err != nil {
		t.Fatal(err)
	}
}

func TestAnalyzeFileWAVAndFormatSniffing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tone.mp3") // Intentionally mislabeled extension.
	samples := stereoSine(44100, 1000, 0.25, 1.5)
	writeStereoWAV(t, path, 44100, samples)

	m, detected, err := AnalyzeFile(context.Background(), path, "mp3")
	if err != nil {
		t.Fatalf("AnalyzeFile() error = %v", err)
	}
	if detected != "wav" {
		t.Fatalf("detected format = %q, want %q", detected, "wav")
	}
	if !m.Valid {
		t.Fatal("expected valid measurement")
	}
	wantLUFS := 20.0 * math.Log10(0.25)
	if !almostEqual(m.IntegratedLUFS, wantLUFS, 0.15) {
		t.Fatalf("IntegratedLUFS = %.3f, want %.3f (±0.15)", m.IntegratedLUFS, wantLUFS)
	}
}

func TestAnalyzeFileMP3Fixture(t *testing.T) {
	fixture := filepath.Join("..", "..", "testdata", "a.mp3")
	if _, err := os.Stat(fixture); err != nil {
		t.Skip("testdata/a.mp3 not present")
	}

	m, detected, err := AnalyzeFile(context.Background(), fixture, "mp3")
	if err != nil {
		t.Fatalf("AnalyzeFile(testdata/a.mp3) error = %v", err)
	}
	if detected != "mp3" {
		t.Fatalf("detected format = %q, want %q", detected, "mp3")
	}
	if !m.Valid {
		t.Fatalf("expected valid measurement for fixture, got %+v", m)
	}
	if m.IntegratedLUFS < -70 || m.IntegratedLUFS > 0 {
		t.Fatalf("unexpected LUFS for fixture: %.2f", m.IntegratedLUFS)
	}
	gain := LinearGain(m, DefaultTargetLUFS)
	if gain <= 0 || math.IsNaN(gain) || math.IsInf(gain, 0) {
		t.Fatalf("unexpected linear gain: %v", gain)
	}
}

func TestAnalyzeFileRespectsContextCancellation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tone.wav")
	writeStereoWAV(t, path, 44100, stereoSine(44100, 1000, 0.25, 1.0))

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if _, _, err := AnalyzeFile(ctx, path, "wav"); err == nil {
		t.Fatal("expected error for canceled context")
	}
}

func TestAnalyzeFileTruncatedWAVDoesNotSpin(t *testing.T) {
	path := filepath.Join(t.TempDir(), "truncated.wav")
	writeStereoWAV(t, path, 44100, stereoSine(44100, 1000, 0.25, 1.0))
	// Truncate PCM data to half of what the WAV data header declares.
	if err := os.Truncate(path, 44+22050*4); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	m, detected, err := AnalyzeFile(ctx, path, "wav")
	if err != nil {
		t.Fatalf("AnalyzeFile(truncated wav) error = %v", err)
	}
	if detected != "wav" || !m.Valid {
		t.Fatalf("got detected=%q measurement=%+v, want valid wav measurement", detected, m)
	}
}

func TestCacheStoresAndEvictsFIFO(t *testing.T) {
	c := NewCache(2)
	m1 := Measurement{IntegratedLUFS: -12, Peak: 0.9, Valid: true}
	m2 := Measurement{IntegratedLUFS: -16, Peak: 0.7, Valid: true}
	m3 := Measurement{IntegratedLUFS: -18, Peak: 0.5, Valid: true}

	c.Set(1, m1)
	c.Set(2, m2)
	if got, ok := c.Get(1); !ok || got != m1 {
		t.Fatalf("Get(1) = %+v, %v; want %+v, true", got, ok, m1)
	}

	// Evicts oldest (1).
	c.Set(3, m3)
	if _, ok := c.Get(1); ok {
		t.Fatal("song 1 should have been evicted")
	}
	if got, ok := c.Get(2); !ok || got != m2 {
		t.Fatalf("Get(2) = %+v, %v; want %+v, true", got, ok, m2)
	}
	if got, ok := c.Get(3); !ok || got != m3 {
		t.Fatalf("Get(3) = %+v, %v; want %+v, true", got, ok, m3)
	}

	// Invalid measurements are ignored.
	c.Set(4, Measurement{Valid: false})
	if _, ok := c.Get(4); ok {
		t.Fatal("invalid measurement should not be cached")
	}
}
