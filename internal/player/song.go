package player

import "github.com/go-musicfox/go-musicfox/internal/structs"

// SongType 歌曲类型
type SongType uint8

const (
	Mp3 SongType = iota
	Wav
	Ogg
	Flac
	Other
)

var SongTypeMapping = map[string]SongType{
	"mp3":  Mp3,
	"wav":  Wav,
	"ogg":  Ogg,
	"flac": Flac,
}

// Unmapped containers such as M4A and HLS must not be cached as MP3.
func SongTypeForFormat(format string) SongType {
	if t, ok := SongTypeMapping[format]; ok {
		return t
	}
	return Other
}

type URLMusic struct {
	URL string
	structs.Song
	Type SongType
	// LoudnessGain is the per-track linear amplitude multiplier (<= 0 or 1.0 means unity).
	LoudnessGain float64
}
