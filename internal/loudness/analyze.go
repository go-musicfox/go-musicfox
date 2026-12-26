package loudness

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"sync"

	"github.com/gopxl/beep"
	"github.com/gopxl/beep/mp3"
	"github.com/gopxl/beep/vorbis"
	"github.com/gopxl/beep/wav"
	"github.com/mewkiz/flac"

	"github.com/go-musicfox/go-musicfox/internal/audioformat"
	"github.com/go-musicfox/go-musicfox/utils/filex"
)

const (
	analyzeChunkFrames = 4096
	defaultCacheCap    = 1024
)

// ErrUnsupportedFormat is returned when a file cannot be decoded by the pure-Go
// loudness analyzer.
var ErrUnsupportedFormat = errors.New("loudness: unsupported audio format")

// SupportsFormat reports whether the pure-Go analyzer can decode the given
// audio format name.
func SupportsFormat(format string) bool {
	switch audioformat.Normalize(format) {
	case audioformat.MP3, audioformat.FLAC, audioformat.OGG, audioformat.WAV:
		return true
	default:
		return false
	}
}

// AnalyzeFile decodes a complete local audio file and measures its EBU R128
// integrated loudness and sample peak, returning the detected format alongside
// the measurement.
func AnalyzeFile(ctx context.Context, path, declaredFormat string) (Measurement, string, error) {
	if err := ctx.Err(); err != nil {
		return Measurement{}, "", err
	}

	f, err := os.Open(path)
	if err != nil {
		return Measurement{}, "", err
	}

	format := audioformat.Normalize(declaredFormat)
	if sniffed, ok := filex.SniffAudioFormat(f); ok {
		format = sniffed
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		_ = f.Close()
		return Measurement{}, format, err
	}

	if format == audioformat.FLAC {
		defer func() { _ = f.Close() }()
		m, err := analyzeFLAC(ctx, f)
		return m, format, err
	}

	streamer, audioFmt, err := decodeForAnalysis(format, f)
	if err != nil {
		_ = f.Close()
		return Measurement{}, format, err
	}
	defer func() { _ = streamer.Close() }()

	meter, err := NewMeter(int(audioFmt.SampleRate))
	if err != nil {
		return Measurement{}, format, err
	}

	// gopxl/beep/wav divides signed 16-bit and 24-bit PCM by (2^N - 1) instead
	// of 2^(N-1), producing half-scale [-0.5, 0.5] samples. Compensate here so
	// WAV loudness and peak match true digital full scale.
	wavScale := 1.0
	if format == audioformat.WAV && audioFmt.Precision >= 2 {
		wavScale = 2.0
	}

	buf := make([][2]float64, analyzeChunkFrames)
	for {
		if err := ctx.Err(); err != nil {
			return Measurement{}, format, err
		}
		n, ok := streamer.Stream(buf)
		if n > 0 {
			if wavScale != 1.0 {
				for i := 0; i < n; i++ {
					buf[i][0] *= wavScale
					buf[i][1] *= wavScale
				}
			}
			meter.Process(buf[:n])
		}
		if !ok || n == 0 {
			if streamErr := streamer.Err(); streamErr != nil {
				return Measurement{}, format, streamErr
			}
			break
		}
	}

	return meter.Finish(), format, nil
}

func analyzeFLAC(ctx context.Context, r io.Reader) (Measurement, error) {
	stream, err := flac.New(r)
	if err != nil {
		return Measurement{}, err
	}
	if stream.Info == nil || stream.Info.NChannels == 0 || stream.Info.BitsPerSample == 0 {
		return Measurement{}, errors.New("loudness: invalid flac stream info")
	}
	meter, err := NewMeter(int(stream.Info.SampleRate))
	if err != nil {
		return Measurement{}, err
	}
	scale := 1.0 / math.Ldexp(1.0, int(stream.Info.BitsPerSample)-1)
	var buf [][2]float64
	for {
		if err := ctx.Err(); err != nil {
			return Measurement{}, err
		}
		frame, err := stream.ParseNext()
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return Measurement{}, err
		}
		if len(frame.Subframes) == 0 {
			continue
		}
		n := len(frame.Subframes[0].Samples)
		if cap(buf) < n {
			buf = make([][2]float64, n)
		} else {
			buf = buf[:n]
		}
		ch0 := frame.Subframes[0].Samples
		if len(frame.Subframes) == 1 {
			for i := 0; i < n; i++ {
				v := float64(ch0[i]) * scale
				buf[i] = [2]float64{v, v}
			}
		} else {
			ch1 := frame.Subframes[1].Samples
			for i := 0; i < n; i++ {
				buf[i] = [2]float64{float64(ch0[i]) * scale, float64(ch1[i]) * scale}
			}
		}
		meter.Process(buf)
	}
	return meter.Finish(), nil
}

func decodeForAnalysis(format string, r io.ReadSeekCloser) (beep.StreamSeekCloser, beep.Format, error) {
	switch format {
	case audioformat.MP3:
		return mp3.Decode(r)
	case audioformat.OGG:
		return vorbis.Decode(r)
	case audioformat.WAV:
		return wav.Decode(r)
	default:
		return nil, beep.Format{}, fmt.Errorf("%w: %q", ErrUnsupportedFormat, format)
	}
}

// Cache stores measured track loudness keyed by song ID with bounded FIFO eviction.
type Cache struct {
	mu      sync.RWMutex
	maxSize int
	entries map[int64]Measurement
	order   []int64
}

// NewCache creates a bounded in-memory loudness measurement cache.
func NewCache(maxSize int) *Cache {
	if maxSize <= 0 {
		maxSize = defaultCacheCap
	}
	return &Cache{
		maxSize: maxSize,
		entries: make(map[int64]Measurement),
		order:   make([]int64, 0, maxSize),
	}
}

// Get returns a cached measurement for songID.
func (c *Cache) Get(songID int64) (Measurement, bool) {
	if c == nil || songID <= 0 {
		return Measurement{}, false
	}
	c.mu.RLock()
	m, ok := c.entries[songID]
	c.mu.RUnlock()
	return m, ok
}

// Set stores a measurement for songID, evicting the oldest entry if full.
func (c *Cache) Set(songID int64, m Measurement) {
	if c == nil || songID <= 0 || !m.Valid {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, exists := c.entries[songID]; exists {
		c.entries[songID] = m
		return
	}
	if len(c.order) >= c.maxSize {
		oldest := c.order[0]
		c.order = c.order[1:]
		delete(c.entries, oldest)
	}
	c.entries[songID] = m
	c.order = append(c.order, songID)
}
