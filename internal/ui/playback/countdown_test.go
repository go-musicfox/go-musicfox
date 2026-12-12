package playback

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/go-musicfox/go-musicfox/internal/configs"
	"github.com/go-musicfox/go-musicfox/internal/structs"
	"github.com/go-musicfox/go-musicfox/internal/symbol"
)

func TestPlaybackCountdownDotsKeepLyricCentered(t *testing.T) {
	previous := symbol.Current()
	t.Cleanup(func() { symbol.Activate(previous) })
	for _, preset := range []symbol.Preset{symbol.NerdFont, symbol.Unicode, symbol.ASCII} {
		for _, withCover := range []bool{false, true} {
			a, p, state, _ := newPlaybackCoverTest(t)
			symbol.SetPreset(preset)
			configs.AppConfig.Main.PlaybackPage.LyricStage = true
			configs.AppConfig.Main.PlaybackPage.ShowCover = withCover
			loadPlaybackLyrics(t, p, structs.LRCData{Original: "[00:10.00]即将开唱", Translated: "[00:10.00]Ready to sing"})
			for _, size := range [][2]int{{100, 30}, {80, 24}, {76, 16}, {40, 12}} {
				a.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
				lyricColumn, lyricRow := -1, -1
				for _, ms := range []int{1000, 4000, 5000, 5001, 6000, 7000, 8000, 9000, 10000} {
					state.passed = time.Duration(ms) * time.Millisecond
					lines := assertPlaybackPageDimensions(t, p.View(a), size[0], size[1])
					found := false
					for row, line := range lines {
						index := strings.Index(line, "即将开唱")
						if index < 0 {
							continue
						}
						found = true
						column := ansi.StringWidth(line[:index])
						if lyricColumn >= 0 && (column != lyricColumn || row != lyricRow) {
							t.Fatalf("%s cover=%t size=%v: lyric moved from %d,%d to %d,%d", preset, withCover, size, lyricColumn, lyricRow, column, row)
						}
						lyricColumn, lyricRow = column, row
						cue := strings.TrimSpace(line[:index])
						want := ""
						if ms < 10000 {
							want = strings.Repeat(symbol.Get(symbol.Dot), min(5, (10000-ms+999)/1000))
						}
						if cue != want {
							t.Fatalf("%s time=%d cue=%q, want %q", preset, ms, cue, want)
						}
						if row+1 >= len(lines) || strings.TrimSpace(lines[row+1]) != "[Ready to sing]" {
							t.Fatal("countdown separated translation from upcoming lyric")
						}
					}
					if !found {
						t.Fatal("upcoming lyric disappeared")
					}
				}
			}
		}
	}
}

func TestPlaybackCountdownNarrowAndLongLyrics(t *testing.T) {
	a, p, state, _ := newPlaybackCoverTest(t)
	configs.AppConfig.Main.PlaybackPage.LyricStage = true
	loadPlaybackLyrics(t, p, structs.LRCData{Original: "[00:05.00]" + strings.Repeat("超长歌词", 50)})
	state.passed = 2 * time.Second
	for _, size := range [][2]int{{100, 30}, {76, 16}, {40, 12}, {8, 5}, {1, 1}} {
		a.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		assertPlaybackPageDimensions(t, p.View(a), size[0], size[1])
	}
	p.stageLyricLines(3)
	if p.lyrics.countdown == "" {
		t.Fatal("prelude did not produce a cue")
	}
	p.scrollLyrics(1, time.Now())
	p.stageLyricLines(3)
	if p.lyrics.countdown != "" {
		t.Fatal("manual browsing retained the countdown")
	}
}
