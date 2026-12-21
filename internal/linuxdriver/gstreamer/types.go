package gstreamer

import (
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
)

// ErrUnavailable is returned when GStreamer runtime libraries or required
// plugins are missing on the current system.
var ErrUnavailable = errors.New("gstreamer runtime or required plugins unavailable")

// ErrUnsupported is returned on non-Linux or unsupported 32-bit platforms.
var ErrUnsupported = errors.New("gstreamer purego backend is only supported on 64-bit Linux")

// ErrAppSrcUnavailable is returned when appsrc streaming is requested but
// libgstapp-1.0 or the appsrc element factory is unavailable.
var ErrAppSrcUnavailable = errors.New("gstreamer appsrc support unavailable")

// State mirrors GStreamer's GstState enumeration (gst/gstelement.h).
type State int32

const (
	StateVoidPending State = 0
	StateNull        State = 1
	StateReady       State = 2
	StatePaused      State = 3
	StatePlaying     State = 4
)

func (s State) String() string {
	switch s {
	case StateVoidPending:
		return "VOID_PENDING"
	case StateNull:
		return "NULL"
	case StateReady:
		return "READY"
	case StatePaused:
		return "PAUSED"
	case StatePlaying:
		return "PLAYING"
	default:
		return fmt.Sprintf("UNKNOWN(%d)", int(s))
	}
}

// BusEventKind identifies the type of message popped from a GstBus.
type BusEventKind int

const (
	BusEventNone BusEventKind = iota
	BusEventEOS
	BusEventError
	BusEventStateChanged
	BusEventBuffering
	BusEventStreamStart
)

// BusEvent represents a decoded GStreamer bus message relevant to playback.
type BusEvent struct {
	Kind BusEventKind

	// Error details (populated for BusEventError).
	ErrMessage string
	DebugInfo  string

	// State change details (populated for BusEventStateChanged when the
	// message source is the pipeline itself).
	OldState     State
	NewState     State
	PendingState State
	FromPipeline bool

	// Buffering percent [0, 100] (populated for BusEventBuffering).
	BufferingPercent int
}

// PCMHandler receives deinterleaved stereo float32 PCM frames extracted from
// the audio pipeline along with the stream's current sample rate in Hz.
type PCMHandler func(sampleRate float64, samplesL, samplesR []float32)

// StreamSource provides byte-stream data to GStreamer via appsrc.
type StreamSource interface {
	io.ReadSeekCloser
	// Size returns total byte length, or -1 if unknown.
	Size() int64
	// Seekable reports whether random-access Seek is supported.
	Seekable() bool
}

// Version holds a GStreamer runtime version tuple.
type Version struct {
	Major uint32
	Minor uint32
	Micro uint32
	Nano  uint32
}

func (v Version) String() string {
	return fmt.Sprintf("%d.%d.%d", v.Major, v.Minor, v.Micro)
}

// ProbeResult describes runtime GStreamer library and plugin availability.
type ProbeResult struct {
	Ready          bool
	HTTPReady      bool
	AppSrcReady    bool
	SpectrumReady  bool
	Version        Version
	PlaybinFactory string
	AudioSink      string
	Missing        []string
	Err            error
}

// Summary returns a human-readable explanation of GStreamer availability.
func (r ProbeResult) Summary() string {
	if r.Ready {
		return fmt.Sprintf("gstreamer %s ready (playbin=%s, sink=%s, http=%v, appsrc=%v, spectrum=%v)",
			r.Version, r.PlaybinFactory, r.AudioSink, r.HTTPReady, r.AppSrcReady, r.SpectrumReady)
	}
	var parts []string
	if r.Err != nil {
		parts = append(parts, r.Err.Error())
	}
	if len(r.Missing) > 0 {
		parts = append(parts, "missing elements: "+strings.Join(r.Missing, ", "))
	}
	if len(parts) == 0 {
		return ErrUnavailable.Error()
	}
	return strings.Join(parts, "; ")
}

// PipelineOptions configures a new GStreamer playback pipeline.
type PipelineOptions struct {
	// AudioSink selects the GStreamer audio sink factory ("auto",
	// "pipewiresink", "pulsesink", "alsasink", etc.). Empty or "auto" uses
	// autoaudiosink.
	AudioSink string
	// BufferDuration controls playbin's network buffer-duration property.
	// Non-positive values keep GStreamer's default.
	BufferDuration time.Duration
	// EnableSpectrum attaches a leaky tee+pad-probe PCM tap branch for
	// real-time spectrum/waveform visualization.
	EnableSpectrum bool
}

// Pipeline abstracts a single playbin3/playbin playback pipeline so the player
// layer can be unit-tested across platforms without loading libgstreamer.
type Pipeline interface {
	SetURI(uri string) error
	SetAppSrc(src StreamSource) error
	SetState(state State) error
	SetVolume(linear float64) error
	QueryPosition() (time.Duration, bool)
	Seek(position time.Duration) bool
	PollBus(timeout time.Duration) (BusEvent, bool)
	FlushBus()
	Wakeup()
	SetAboutToFinish(fn func())
	SetPCMHandler(fn PCMHandler)
	SpectrumAvailable() bool
	AppSrcAvailable() bool
	HTTPURIAvailable() bool
	Close()
}
