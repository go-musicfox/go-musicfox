package playback

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/anhoder/foxful-cli/model"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/go-musicfox/go-musicfox/internal/configs"
	"github.com/go-musicfox/go-musicfox/internal/structs"
	"github.com/go-musicfox/go-musicfox/internal/types"
)

const horizontalLyricText = "ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"

func newHorizontalLyricPage(t *testing.T, stage bool, width int) (*model.App, *Page, *playbackPageTestState) {
	t.Helper()
	a, p, state := newPlaybackPageTest(t)
	configs.AppConfig.Main.PlaybackPage = configs.PlaybackPageConfig{ShowLyrics: true, LyricStage: stage}
	a.Update(tea.WindowSizeMsg{Width: width, Height: 24})
	state.passed = 0
	return a, p, state
}

func horizontalLyricRows(t *testing.T, p *Page, a *model.App) []string {
	t.Helper()
	lines := assertPlaybackPageDimensions(t, p.View(a), a.WindowWidth(), a.WindowHeight())
	for i := range lines {
		lines[i] = strings.TrimSpace(lines[i])
	}
	return lines
}

func requireHorizontalLyricRow(t *testing.T, rows []string, want string) {
	t.Helper()
	for _, row := range rows {
		if row == want {
			return
		}
	}
	t.Fatalf("missing lyric viewport %q in %q", want, rows)
}

func TestPlaybackHorizontalLyricsFollowDurationPauseAndSeek(t *testing.T) {
	for _, stage := range []bool{false, true} {
		t.Run(fmt.Sprintf("stage=%v", stage), func(t *testing.T) {
			a, p, state := newHorizontalLyricPage(t, stage, 12)
			loadPlaybackLyrics(t, p, structs.LRCData{Original: "[00:00.00]" + horizontalLyricText + "\n[00:04.00]later"})
			p.lyrics.lyricService.EnableTranslation(false)
			state.passed = 2 * time.Second
			fast := horizontalLyricRows(t, p, a)
			requireHorizontalLyricRow(t, fast, "MNOPQRSTUVWX")
			state.passed = 3500 * time.Millisecond
			requireHorizontalLyricRow(t, horizontalLyricRows(t, p, a), "YZ0123456789")
			state.status = types.Paused
			paused := p.View(a)
			if again := p.View(a); again != paused {
				t.Fatal("paused lyric viewport changed without playback movement")
			}
			state.passed = 0
			requireHorizontalLyricRow(t, horizontalLyricRows(t, p, a), "ABCDEFGHIJKL")
			loadPlaybackLyrics(t, p, structs.LRCData{Original: "[00:00.00]" + horizontalLyricText + "\n[00:20.00]later"})
			p.lyrics.lyricService.EnableTranslation(false)
			state.passed = 2 * time.Second
			slow := horizontalLyricRows(t, p, a)
			requireHorizontalLyricRow(t, slow, "BCDEFGHIJKLM")
			state.passed = 19500 * time.Millisecond
			requireHorizontalLyricRow(t, horizontalLyricRows(t, p, a), "YZ0123456789")
		})
	}
}

func TestPlaybackHorizontalLyricsTranslateAndBrowseActualCurrentLine(t *testing.T) {
	for _, stage := range []bool{false, true} {
		for _, yrc := range []bool{false, true} {
			t.Run(fmt.Sprintf("stage=%v/yrc=%v", stage, yrc), func(t *testing.T) {
				a, p, state := newHorizontalLyricPage(t, stage, 12)
				data := structs.LRCData{
					Original:   "[00:00.00]" + horizontalLyricText + "\n[00:10.00]" + horizontalLyricText,
					Translated: "[00:00.00]abcdefghijklmnopqrstuvwxyz0123456789\n[00:10.00]next translation",
				}
				if yrc {
					data.Yrc = "[0,10000](0,10000,0)" + horizontalLyricText + "\n[10000,10000](10000,10000,0)" + horizontalLyricText
				}
				state.passed = 9500 * time.Millisecond
				loadPlaybackLyrics(t, p, data)
				rows := horizontalLyricRows(t, p, a)
				requireHorizontalLyricRow(t, rows, "YZ0123456789")
				requireHorizontalLyricRow(t, rows, "z0123456789]")
				requireHorizontalLyricRow(t, rows, "ABCDEFGHIJKL")
				p.Update(tea.MouseWheelMsg{Button: tea.MouseWheelDown}, a)
				rows = horizontalLyricRows(t, p, a)
				requireHorizontalLyricRow(t, rows, "YZ0123456789")
				requireHorizontalLyricRow(t, rows, "z0123456789]")
				requireHorizontalLyricRow(t, rows, "ABCDEFGHIJKL")
				if p.lyrics.scrollRows[0] == (p.lyrics.lyricLines-1)/2 {
					t.Fatal("wheel browsing did not move the actual current lyric off center")
				}
			})
		}
	}
}

func TestPlaybackHorizontalLyricsKeepYRCWordStyles(t *testing.T) {
	a, p, state := newHorizontalLyricPage(t, true, 18)
	state.passed = 4500 * time.Millisecond
	loadPlaybackLyrics(t, p, structs.LRCData{
		Original: "[00:00.00]" + horizontalLyricText,
		Yrc:      "[0,9000](0,3000,0)ABCDEFGHIJKL(3000,3000,0)MNOPQRSTUVWX(6000,3000,0)YZ0123456789",
	})
	view := p.View(a)
	rows := assertPlaybackPageDimensions(t, view, 18, 24)
	for row, text := range rows {
		if text != "JKLMNOPQRSTUVWXYZ0" {
			continue
		}
		screen := formStyledScreen(view)
		completed, active, pending := screen.CellAt(0, row), screen.CellAt(3, row), screen.CellAt(15, row)
		for _, cell := range []*uv.Cell{completed, active, pending} {
			if cell.Style.Attrs&uv.AttrBold == 0 {
				t.Fatal("horizontal clipping dropped current-line bold")
			}
		}
		assertCellForeground(t, completed, p.accentColor())
		if colorsEqual(completed.Style.Fg, active.Style.Fg) || colorsEqual(active.Style.Fg, pending.Style.Fg) {
			t.Fatal("horizontal clipping flattened YRC word colors")
		}
		return
	}
	t.Fatalf("missing clipped YRC words in %q", rows)
}

func TestPlaybackHorizontalLyricsFallbackRendererAndSeek(t *testing.T) {
	for _, yrc := range []bool{false, true} {
		t.Run(fmt.Sprintf("yrc=%v", yrc), func(t *testing.T) {
			a, p, state := newHorizontalLyricPage(t, false, 12)
			data := structs.LRCData{Original: "[00:00.00]" + horizontalLyricText + "\n[00:04.00]second"}
			if yrc {
				data.Yrc = "[0,4000](0,4000,0)" + horizontalLyricText + "\n[4000,4000](4000,4000,0)second"
			}
			loadPlaybackLyrics(t, p, data)
			p.lyrics.lyricService.EnableTranslation(false)
			calls := 0
			p.deps.RenderLyrics = func(count int, _ int64) ([]string, []time.Duration) {
				calls++
				snapshot := p.lyrics.lyricService.State()
				index := snapshot.CurrentIndex
				if yrc {
					index = snapshot.YRCLineIndex
				}
				text := horizontalLyricText
				if index != 0 {
					text = "second"
				}
				lines := make([]string, count)
				lines[(count-1)/2] = "\x1b[1;31m" + text + "\x1b[0m"
				return lines, nil
			}
			state.passed = 3500 * time.Millisecond
			requireHorizontalLyricRow(t, horizontalLyricRows(t, p, a), "YZ0123456789")
			state.passed = 5 * time.Second
			requireHorizontalLyricRow(t, horizontalLyricRows(t, p, a), "second")
			state.passed = 0
			rows := horizontalLyricRows(t, p, a)
			requireHorizontalLyricRow(t, rows, "ABCDEFGHIJKL")
			if calls != 3 {
				t.Fatalf("no-palette fallback renderer calls = %d, want 3", calls)
			}
			view := p.View(a)
			screen := formStyledScreen(view)
			for row, text := range strings.Split(ansi.Strip(view), "\n") {
				if text == "ABCDEFGHIJKL" && screen.CellAt(0, row).Style.Attrs&uv.AttrBold == 0 {
					t.Fatal("fallback clipping removed ANSI bold")
				}
			}
		})
	}
}

func TestPlaybackHorizontalLyricsOffsetFinalDurationAndResize(t *testing.T) {
	a, p, state := newHorizontalLyricPage(t, true, 12)
	state.song.Duration = 12 * time.Second
	loadPlaybackLyrics(t, p, structs.LRCData{Original: "[00:02.00]" + horizontalLyricText})
	p.lyrics.lyricService.SetOffset(2 * time.Second)
	state.passed = 10 * time.Second
	for _, row := range horizontalLyricRows(t, p, a) {
		if row == "YZ0123456789" {
			t.Fatal("last line reached its tail before offset-adjusted song duration")
		}
	}
	state.passed = 11500 * time.Millisecond
	requireHorizontalLyricRow(t, horizontalLyricRows(t, p, a), "YZ0123456789")
	for _, width := range []int{1, 2, 7, 18, 40, 12} {
		a.Update(tea.WindowSizeMsg{Width: width, Height: 24})
		rows := horizontalLyricRows(t, p, a)
		if width < len(horizontalLyricText) {
			requireHorizontalLyricRow(t, rows, horizontalLyricText[len(horizontalLyricText)-width:])
		} else {
			requireHorizontalLyricRow(t, rows, horizontalLyricText)
		}
	}
}

func TestPlaybackHorizontalLyricsUseFinalCoverWidth(t *testing.T) {
	a, p, state := newHorizontalLyricPage(t, true, 80)
	configs.AppConfig.Main.PlaybackPage.ShowCover = true
	state.song.PicUrl = "https://example.invalid/cover.jpg"
	p.cover = &playbackTestCover{available: true}
	text := strings.Repeat("a", 100) + "TAIL"
	loadPlaybackLyrics(t, p, structs.LRCData{Original: "[00:00.00]" + text + "\n[00:10.00]later"})
	state.passed = 9500 * time.Millisecond
	cols, _ := p.coverLayout(80, 21, false)
	visible := 80 - cols - 4
	requireHorizontalLyricRow(t, horizontalLyricRows(t, p, a), text[len(text)-visible:])
	configs.AppConfig.Main.PlaybackPage.ShowCover = false
	requireHorizontalLyricRow(t, horizontalLyricRows(t, p, a), text[len(text)-80:])
}

func TestPlaybackHorizontalLyricsWithoutServiceOnlyClip(t *testing.T) {
	a, p, state := newHorizontalLyricPage(t, false, 12)
	p.deps.RenderLyrics = func(count int, _ int64) ([]string, []time.Duration) {
		lines := make([]string, count)
		lines[(count-1)/2] = horizontalLyricText
		return lines, nil
	}
	for _, passed := range []time.Duration{0, time.Second, time.Minute} {
		state.passed = passed
		requireHorizontalLyricRow(t, horizontalLyricRows(t, p, a), "ABCDEFGHIJKL")
	}
}

func TestPlaybackHorizontalLyricsYRCUsesDeclaredEnd(t *testing.T) {
	for _, stage := range []bool{false, true} {
		t.Run(fmt.Sprintf("stage=%v", stage), func(t *testing.T) {
			a, p, state := newHorizontalLyricPage(t, stage, 12)
			state.passed = 3500 * time.Millisecond
			loadPlaybackLyrics(t, p, structs.LRCData{
				Original: "[00:00.00]" + horizontalLyricText + "\n[00:20.00]later",
				Yrc:      "[0,4000](0,4000,0)" + horizontalLyricText + "\n[20000,1000](20000,1000,0)later",
			})
			requireHorizontalLyricRow(t, horizontalLyricRows(t, p, a), "YZ0123456789")
		})
	}
}

func TestPlaybackHorizontalLyricsUnicodeResize(t *testing.T) {
	a, p, state := newHorizontalLyricPage(t, true, 20)
	state.passed = 9500 * time.Millisecond
	loadPlaybackLyrics(t, p, structs.LRCData{
		Original: "[00:00.00]" + strings.Repeat("中文👩‍👩‍👧‍👦e\u0301", 12) + "尾字\n[00:10.00]later",
	})
	for _, width := range []int{1, 3, 4, 7, 20, 80, 4} {
		a.Update(tea.WindowSizeMsg{Width: width, Height: 24})
		rows := horizontalLyricRows(t, p, a)
		if width >= 4 {
			found := false
			for _, row := range rows {
				if strings.HasSuffix(row, "尾字") {
					found = true
				}
			}
			if !found {
				t.Fatalf("Unicode lyric tail disappeared at width %d: %q", width, rows)
			}
		}
	}
}
