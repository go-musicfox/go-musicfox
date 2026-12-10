package structs

import (
	"encoding/json"
	"time"
)

// SongChorus is the provider-defined chorus interval of a regular song.
type SongChorus struct {
	Start time.Duration
	End   time.Duration
}

// Valid reports whether the interval can be used as a playback cue.
func (c SongChorus) Valid() bool {
	return c.Start >= 0 && c.End > c.Start
}

// ParseSongChorus reads the chorus interval from /api/song/chorus.
// Missing or malformed intervals produce the zero value.
func ParseSongChorus(response []byte) (SongChorus, error) {
	var payload struct {
		Chorus []songChorusInterval `json:"chorus"`
		Data   []songChorusInterval `json:"data"`
	}
	if err := json.Unmarshal(response, &payload); err != nil {
		return SongChorus{}, err
	}
	intervals := payload.Chorus
	if len(intervals) == 0 {
		intervals = payload.Data
	}
	for _, interval := range intervals {
		chorus := SongChorus{
			Start: time.Duration(interval.StartTime) * time.Millisecond,
			End:   time.Duration(interval.EndTime) * time.Millisecond,
		}
		if chorus.Valid() {
			return chorus, nil
		}
	}
	return SongChorus{}, nil
}

type songChorusInterval struct {
	StartTime int64 `json:"startTime"`
	EndTime   int64 `json:"endTime"`
}
