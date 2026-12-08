package ui

import (
	"testing"

	"github.com/go-musicfox/go-musicfox/internal/playlist"
	"github.com/go-musicfox/go-musicfox/internal/structs"
	"github.com/go-musicfox/go-musicfox/internal/types"
)

func TestPeekGaplessSongDeterministicModes(t *testing.T) {
	p := &Player{playlistManager: playlist.NewPlaylistManager()}
	songs := []structs.Song{{Id: 1}, {Id: 2}, {Id: 3}}
	if err := p.playlistManager.Initialize(1, songs); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		mode types.Mode
		want int64
		ok   bool
	}{
		{types.PmOrdered, 3, true},
		{types.PmListLoop, 3, true},
		{types.PmSingleLoop, 2, true},
		{types.PmListRandom, 0, false},
		{types.PmInfRandom, 0, false},
		{types.PmIntelligent, 0, false},
	}
	for _, test := range tests {
		if err := p.playlistManager.SetPlayMode(test.mode); err != nil {
			t.Fatal(err)
		}
		got, ok := p.peekGaplessSong()
		if ok != test.ok || got.Id != test.want {
			t.Errorf("mode %v: got id=%d ok=%v, want id=%d ok=%v", test.mode, got.Id, ok, test.want, test.ok)
		}
	}
}

func TestPeekGaplessSongWrapsListLoop(t *testing.T) {
	p := &Player{playlistManager: playlist.NewPlaylistManager()}
	if err := p.playlistManager.Initialize(1, []structs.Song{{Id: 1}, {Id: 2}}); err != nil {
		t.Fatal(err)
	}
	if err := p.playlistManager.SetPlayMode(types.PmListLoop); err != nil {
		t.Fatal(err)
	}
	got, ok := p.peekGaplessSong()
	if !ok || got.Id != 1 {
		t.Fatalf("got id=%d ok=%v, want id=1 ok=true", got.Id, ok)
	}
}

func TestPlayerCurSongDoesNotCopyPlaylist(t *testing.T) {
	manager := playlist.NewPlaylistManager()
	songs := make([]structs.Song, 1000)
	for i := range songs {
		songs[i] = structs.Song{Id: int64(i), Name: "song"}
	}
	if err := manager.Initialize(500, songs); err != nil {
		t.Fatal(err)
	}
	p := &Player{playlistManager: manager}
	if song := p.CurSong(); song.Id != 500 {
		t.Fatalf("current song = %d, want 500", song.Id)
	}
	if allocs := testing.AllocsPerRun(100, func() { _ = p.CurSong() }); allocs != 0 {
		t.Fatalf("CurSong allocated %.1f objects per call", allocs)
	}
	empty := &Player{playlistManager: playlist.NewPlaylistManager()}
	if song := empty.CurSong(); song.Id != 0 {
		t.Fatalf("empty playlist returned %+v", song)
	}
}
