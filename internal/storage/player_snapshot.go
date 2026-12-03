// Package storage persists application state in BoltDB.
package storage

import (
	"time"

	"github.com/go-musicfox/go-musicfox/internal/structs"
	"github.com/go-musicfox/go-musicfox/internal/types"
)

type PlayerSnapshot struct {
	CurSongIndex     int            `json:"cur_song_index"`
	Playlist         []structs.Song `json:"playlist"`
	PlaylistUpdateAt time.Time      `json:"playlist_update_at"`
}

// NewPlayerSnapshot builds a snapshot that omits songs depending on a
// transient direct URL (live radio, DIFM tracks). Those URLs expire and are not
// persisted, so restoring such entries would leave an unplayable playlist.
func NewPlayerSnapshot(curSongIndex int, playlist []structs.Song, updateAt time.Time) PlayerSnapshot {
	filtered := make([]structs.Song, 0, len(playlist))
	curIndex := 0
	for i, song := range playlist {
		if song.DirectURL != "" {
			continue
		}
		if i == curSongIndex {
			curIndex = len(filtered)
		}
		filtered = append(filtered, song)
	}
	if len(filtered) == 0 {
		curIndex = 0
	}
	return PlayerSnapshot{
		CurSongIndex:     curIndex,
		Playlist:         filtered,
		PlaylistUpdateAt: updateAt,
	}
}

//nolint:staticcheck // storage Model interface uses GetDbName
func (p PlayerSnapshot) GetDbName() string {
	return types.AppDBName
}

func (p PlayerSnapshot) GetTableName() string {
	return "default_bucket"
}

func (p PlayerSnapshot) GetKey() string {
	return "playlist_snapshot"
}
