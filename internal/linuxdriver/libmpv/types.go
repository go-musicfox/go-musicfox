package libmpv

import (
	"errors"
	"fmt"
	"time"
)

// ErrUnavailable is returned when libmpv shared libraries cannot be loaded.
var ErrUnavailable = errors.New("libmpv shared library unavailable")

// ErrUnsupported is returned on non-Linux or unsupported 32-bit platforms.
var ErrUnsupported = errors.New("libmpv purego backend is only supported on 64-bit Linux")

// EventID mirrors mpv_event_id from mpv/client.h.
type EventID int32

const (
	EventNone            EventID = 0
	EventShutdown        EventID = 1
	EventStartFile       EventID = 6
	EventEndFile         EventID = 7
	EventFileLoaded      EventID = 8
	EventSeek            EventID = 20
	EventPlaybackRestart EventID = 21
)

// EndFileReason mirrors mpv_end_file_reason from mpv/client.h.
type EndFileReason int32

const (
	EndFileReasonEOF      EndFileReason = 0
	EndFileReasonStop     EndFileReason = 2
	EndFileReasonQuit     EndFileReason = 3
	EndFileReasonError    EndFileReason = 4
	EndFileReasonRedirect EndFileReason = 5
)

// Event represents a decoded libmpv event.
type Event struct {
	ID             EventID
	Error          int32
	EndReason      EndFileReason
	EndError       int32
	EndErrorString string
}

// ProbeResult describes runtime libmpv library availability.
type ProbeResult struct {
	Ready   bool
	Library string
	Err     error
}

// Summary returns a human-readable probe status.
func (r ProbeResult) Summary() string {
	if r.Ready {
		return fmt.Sprintf("libmpv ready (%s)", r.Library)
	}
	if r.Err != nil {
		return r.Err.Error()
	}
	return ErrUnavailable.Error()
}

// Instance abstracts an in-process libmpv handle for cross-platform testing.
type Instance interface {
	Command(args ...string) error
	SetPropertyFlag(name string, value bool) error
	SetPropertyDouble(name string, value float64) error
	GetPropertyDouble(name string) (float64, error)
	WaitEvent(timeout time.Duration) Event
	Wakeup()
	Close()
}
