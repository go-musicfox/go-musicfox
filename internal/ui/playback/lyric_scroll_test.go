package playback

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"github.com/go-musicfox/go-musicfox/internal/configs"
	"github.com/go-musicfox/go-musicfox/internal/structs"
)

func playbackScrollLyricsFixture() structs.LRCData {
	var lrc, yrc strings.Builder
	for i := range 30 {
		fmt.Fprintf(&lrc, "[00:%02d.00]歌词%02d\n", i, i)
		fmt.Fprintf(&yrc, "[%d,1000](%d,1000,0)歌词%02d\n", i*1000, i*1000, i)
	}
	return structs.LRCData{Original: lrc.String(), Yrc: yrc.String()}
}

func TestPlaybackLyricsExpandWithWindow(t *testing.T) {
	a, p, state := newPlaybackPageTest(t)
	state.passed = 15 * time.Second
	loadPlaybackLyrics(t, p, playbackScrollLyricsFixture())
	p.deps.Spectrum = playbackPageSpectrumProvider{}
	for _, size := range [][3]int{{80, 24, 7}, {100, 30, 9}, {120, 48, 15}, {40, 12, 3}} {
		a.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		lines := assertPlaybackPageDimensions(t, p.View(a), size[0], size[1])
		count := 0
		for _, line := range lines {
			if strings.Contains(line, "歌词") {
				count++
			}
		}
		if count != size[2] {
			t.Fatalf("%dx%d shows %d lyric lines, want %d", size[0], size[1], count, size[2])
		}
	}
}

func TestPlaybackLyricWheelBrowsesWithoutSeeking(t *testing.T) {
	for _, stage := range []bool{false, true} {
		for _, yrc := range []bool{false, true} {
			a, p, state := newPlaybackPageTest(t)
			configs.AppConfig.Main.PlaybackPage.LyricStage = stage
			state.passed = 15 * time.Second
			data := playbackScrollLyricsFixture()
			if !yrc {
				data.Yrc = ""
			}
			loadPlaybackLyrics(t, p, data)
			p.lyrics.lyricService.SetOffset(time.Second)
			p.View(a)
			for _, event := range []struct {
				button tea.MouseButton
				want   string
			}{{tea.MouseWheelUp, "歌词15"}, {tea.MouseWheelDown, "歌词16"}, {tea.MouseWheelDown, "歌词17"}} {
				next, _ := p.Update(tea.MouseWheelMsg{Button: event.button}, a)
				lines := p.lyricLines(7)
				if next != p || ansi.Strip(lines[3]) != event.want || state.passed != 15*time.Second {
					t.Fatalf("stage=%t yrc=%t: wheel changed page/time or centered wrong lyric: %q", stage, yrc, ansi.Strip(lines[3]))
				}
			}
			lines := p.lyricLines(7)
			active := formStyledScreen(lines[2]).CellAt(0, 0)
			if yrc {
				assertCellForeground(t, active, p.lyricReadingColor(0))
			} else {
				assertCellForeground(t, active, p.accentColor())
			}
			if stage && (active.Style.Attrs&uv.AttrBold == 0 || formStyledScreen(lines[3]).CellAt(0, 0).Style.Attrs&uv.AttrBold != 0) {
				t.Fatal("browsing highlighted the centered lyric instead of the playing lyric")
			}
			state.passed = 20 * time.Second
			if got := ansi.Strip(p.lyricLines(7)[3]); got != "歌词17" {
				t.Fatalf("browsing moved with playback: %q", got)
			}
		}
	}
}

func TestPlaybackLyricScrollResumesThreeSecondsAfterLatestWheel(t *testing.T) {
	a, p, state := newPlaybackPageTest(t)
	loadPlaybackLyrics(t, p, playbackScrollLyricsFixture())
	p.View(a)
	now := time.Now()
	p.scrollLyrics(-1, now)
	oldDeadline := p.lyricScroll.until
	cmd := p.scrollLyrics(-1, now.Add(time.Second))
	deadline := p.lyricScroll.until
	if deadline.Sub(now.Add(time.Second)) != 3*time.Second {
		t.Fatalf("resume delay = %v", deadline.Sub(now.Add(time.Second)))
	}
	p.Update(playbackLyricResumeMsg{page: p, deadline: oldDeadline}, a)
	state.passed = 22 * time.Second
	if got := ansi.Strip(p.lyricLines(7)[3]); got != "歌词15" {
		t.Fatalf("old timer resumed newer browsing: %q", got)
	}
	p.Update(playbackLyricResumeMsg{page: &Page{}, deadline: deadline}, a)
	if p.lyricScroll.until.IsZero() {
		t.Fatal("another page's timer resumed browsing")
	}
	start := time.Now()
	p.Update(cmd(), a)
	if time.Since(start) < 2900*time.Millisecond {
		t.Fatal("resume timer fired before three seconds")
	}
	if got := ansi.Strip(p.lyricLines(7)[3]); got != "歌词22" {
		t.Fatalf("timeout did not return to latest playback position: %q", got)
	}
}

func TestPlaybackLyricScrollBoundsAndSongChange(t *testing.T) {
	a, p, state := newPlaybackPageTest(t)
	configs.AppConfig.Main.PlaybackPage.LyricStage = true
	loadPlaybackLyrics(t, p, playbackScrollLyricsFixture())
	p.View(a)
	p.scrollLyrics(-100, time.Now())
	if got := ansi.Strip(p.lyricLines(7)[3]); got != "歌词00" {
		t.Fatalf("scroll before first lyric = %q", got)
	}
	p.scrollLyrics(100, time.Now())
	if got := ansi.Strip(p.lyricLines(7)[3]); got != "歌词29" {
		t.Fatalf("scroll past final lyric = %q", got)
	}
	state.song.Id++
	state.passed = time.Second
	loadPlaybackLyrics(t, p, structs.LRCData{Original: "[00:00.00]新歌首句\n[00:03.00]新歌后句"})
	p.View(a)
	if got := ansi.Strip(p.lyricLines(7)[3]); got != "新歌首句" || !p.lyricScroll.until.IsZero() {
		t.Fatalf("song change retained browsing: %q", got)
	}
	p.scrollLyrics(1, time.Now())
	p.collapse(a)
	if !p.lyricScroll.until.IsZero() {
		t.Fatal("collapse retained browsing state")
	}
}

func TestPlaybackLyricScrollIgnoresHiddenAndEmptyLyrics(t *testing.T) {
	a, p, _ := newPlaybackPageTest(t)
	p.View(a)
	if cmd := p.scrollLyrics(1, time.Now()); cmd != nil {
		t.Fatal("missing lyrics started browsing")
	}
	loadPlaybackLyrics(t, p, structs.LRCData{})
	if cmd := p.scrollLyrics(1, time.Now()); cmd != nil {
		t.Fatal("empty lyrics started browsing")
	}
	loadPlaybackLyrics(t, p, playbackScrollLyricsFixture())
	configs.AppConfig.Main.PlaybackPage.ShowLyrics = false
	if cmd := p.scrollLyrics(1, time.Now()); cmd != nil {
		t.Fatal("hidden lyrics started browsing")
	}
}

func TestPlaybackTranslationsUseSeparateRowsAndScrollTogether(t *testing.T) {
	for _, stage := range []bool{false, true} {
		for _, yrc := range []bool{false, true} {
			a, p, state := newPlaybackPageTest(t)
			configs.AppConfig.Main.PlaybackPage.LyricStage = stage
			state.passed = 15 * time.Second
			data := playbackScrollLyricsFixture()
			data.Translated = "[00:14.00]前句译文\n[00:15.00]当前译文\n[00:16.00]后句译文"
			if !yrc {
				data.Yrc = ""
			}
			loadPlaybackLyrics(t, p, data)
			for _, size := range [][2]int{{80, 24}, {40, 12}, {8, 5}, {1, 1}} {
				a.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
				assertPlaybackPageDimensions(t, p.View(a), size[0], size[1])
			}
			lines := p.lyricLines(7)
			if ansi.Strip(lines[2]) != "歌词15" || ansi.Strip(lines[3]) != "[当前译文]" {
				t.Fatalf("translation did not follow original: %q", lines)
			}
			p.Update(tea.MouseWheelMsg{Button: tea.MouseWheelDown}, a)
			lines = p.lyricLines(7)
			if ansi.Strip(lines[2]) != "歌词16" || ansi.Strip(lines[3]) != "[后句译文]" {
				t.Fatalf("scroll split the lyric pair: %q", lines)
			}
			p.lyrics.lyricService.EnableTranslation(false)
			lines = p.lyricLines(7)
			if ansi.Strip(lines[3]) != "歌词16" || strings.Contains(strings.Join(lines, ""), "译文") {
				t.Fatalf("disabled translation retained extra rows: %q", lines)
			}
		}
	}
}
