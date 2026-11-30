package remote_control

import (
	"time"

	"github.com/go-musicfox/go-musicfox/internal/types"
)

type PlayingInfo struct {
	TotalDuration  time.Duration
	PassedDuration time.Duration
	State          types.State
	Volume         int
	TrackID        int64
	QueueIndex     int // zero-based position in the playback queue
	QueueCount     int
	Liked          bool
	PicUrl         string
	Name           string
	Artist         string
	Album          string
	AlbumArtist    string
	LRCText        string
	LoopStatus     string // "None", "Track", "Playlist"
	Shuffle        bool
}
