package ui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/anhoder/foxful-cli/style"
	"github.com/charmbracelet/x/ansi"

	"github.com/go-musicfox/go-musicfox/internal/player"
	"github.com/go-musicfox/go-musicfox/internal/playlist"
	"github.com/go-musicfox/go-musicfox/internal/structs"
	"github.com/go-musicfox/go-musicfox/internal/symbol"
	"github.com/go-musicfox/go-musicfox/internal/types"
)

func mainLyricScrollFixture(yrc bool) structs.LRCData {
	var lrc, y strings.Builder
	for i := range 30 {
		fmt.Fprintf(&lrc, "[00:%02d.00]歌词%02d\n", i, i)
		fmt.Fprintf(&y, "[%d,1000](%d,1000,0)歌词%02d\n", i*1000, i*1000, i)
	}
	data := structs.LRCData{Original: lrc.String()}
	if yrc {
		data.Yrc = y.String()
	}
	return data
}

func newMainLyricScrollTest(t *testing.T, yrc bool) (*LyricRenderer, *EventHandler, *playbackHostFixture, *playbackPageTestState) {
	t.Helper()
	a, f, state := newPlaybackPageTest(t)
	state.passed = 15 * time.Second
	loadPlaybackLyrics(t, f, mainLyricScrollFixture(yrc))

	n := f.netease
	n.lyricService = f.lyrics
	engine := &playbackTransportAudio{
		status: types.Playing,
		passed: state.passed,
		music:  player.URLMusic{Song: structs.Song{Id: state.song.Id, Duration: state.song.Duration}},
	}
	n.player = &Player{Player: engine, playlistManager: playlist.NewPlaylistManager(), stateHandler: &playbackTransportRemote{}}
	if err := n.player.playlistManager.Initialize(0, []structs.Song{state.song}); err != nil {
		t.Fatal(err)
	}
	r := NewLyricRenderer(n, f.lyrics, true)
	n.lyricRenderer = r
	r.Update(tea.WindowSizeMsg{Width: 80, Height: 24}, a)
	return r, &EventHandler{netease: n}, f, state
}

func TestMainLyricWheelBrowsesWithoutSeeking(t *testing.T) {
	for _, yrc := range []bool{false, true} {
		t.Run(fmt.Sprintf("yrc=%t", yrc), func(t *testing.T) {
			r, h, f, state := newMainLyricScrollTest(t, yrc)
			a := f.app
			start, lines := r.GetLyricPosition()
			if lines == 0 {
				t.Fatal("lyric area is not visible")
			}
			handled, _, cmd := h.MouseMsgHandle(tea.MouseWheelMsg{X: 2, Y: start, Button: tea.MouseWheelDown}, a)
			if !handled || cmd == nil {
				t.Fatal("wheel over lyrics was not handled")
			}
			if !r.browsing() || r.scroll.anchor != 16 {
				t.Fatalf("scroll anchor = %d browsing=%t, want 16", r.scroll.anchor, r.browsing())
			}
			if state.passed != 15*time.Second {
				t.Fatalf("playback position changed to %s", state.passed)
			}

			r.prepareLyricLines(f.lyrics.State())
			rows := renderMainLyricRows(r, a.MustMain(), false)
			if got := strings.TrimSpace(ansi.Strip(rows[(r.lyricLines-1)/2])); got != "歌词16" {
				t.Fatalf("browsed center = %q, want 歌词16", got)
			}
			for row, line := range rows {
				if row != (r.lyricLines-1)/2 && strings.Contains(ansi.Strip(line), "歌词16") {
					t.Fatalf("playing line was duplicated on row %d", row)
				}
			}
			if got := strings.TrimSpace(ansi.Strip(rows[0])); got != "歌词14" {
				t.Fatalf("browsed previous line = %q", got)
			}
		})
	}
}

func TestMainLyricScrollResumesThreeSecondsAfterLatestWheel(t *testing.T) {
	r, _, f, _ := newMainLyricScrollTest(t, false)
	a := f.app
	now := time.Now()
	r.ScrollLyrics(-1, now)
	oldDeadline := r.scroll.until
	cmd := r.ScrollLyrics(-1, now.Add(time.Second))
	deadline := r.scroll.until
	if deadline.Sub(now.Add(time.Second)) != 3*time.Second {
		t.Fatalf("resume delay = %v", deadline.Sub(now.Add(time.Second)))
	}

	r.Update(lyricScrollResumeMsg{renderer: r, deadline: oldDeadline}, a)
	if !r.browsing() || r.scroll.anchor != 13 {
		t.Fatalf("stale timer resumed newer browsing: anchor=%d browsing=%t", r.scroll.anchor, r.browsing())
	}

	r.Update(lyricScrollResumeMsg{renderer: &LyricRenderer{}, deadline: deadline}, a)
	if !r.browsing() {
		t.Fatal("another renderer's timer resumed browsing")
	}

	r.Update(cmd(), a)
	if r.browsing() {
		t.Fatal("resume timer did not return to the playing line")
	}
	r.prepareLyricLines(f.lyrics.State())
	rows := renderMainLyricRows(r, a.MustMain(), false)
	if got := strings.TrimSpace(ansi.Strip(rows[(r.lyricLines-1)/2])); got != "歌词15" {
		t.Fatalf("resumed center = %q, want 歌词15", got)
	}
}

func TestMainLyricScrollBoundsAndSongChange(t *testing.T) {
	r, _, f, state := newMainLyricScrollTest(t, false)
	a := f.app
	now := time.Now()

	r.ScrollLyrics(-100, now)
	r.prepareLyricLines(f.lyrics.State())
	rows := renderMainLyricRows(r, a.MustMain(), false)
	if got := strings.TrimSpace(ansi.Strip(rows[(r.lyricLines-1)/2])); got != "歌词00" {
		t.Fatalf("scroll before first lyric = %q", got)
	}

	r.ScrollLyrics(100, now)
	r.prepareLyricLines(f.lyrics.State())
	rows = renderMainLyricRows(r, a.MustMain(), false)
	if got := strings.TrimSpace(ansi.Strip(rows[(r.lyricLines-1)/2])); got != "歌词29" {
		t.Fatalf("scroll past final lyric = %q", got)
	}

	state.song.Id++
	state.passed = time.Second
	if engine, ok := r.netease.player.Player.(*playbackTransportAudio); ok {
		engine.passed = state.passed
	}
	if err := r.netease.player.playlistManager.Initialize(0, []structs.Song{state.song}); err != nil {
		t.Fatal(err)
	}
	loadPlaybackLyrics(t, f, structs.LRCData{Original: "[00:00.00]新歌首句\n[00:03.00]新歌后句"})
	r.View(a, a.MustMain())
	if r.browsing() {
		t.Fatal("song change retained browsing")
	}
	if got := strings.TrimSpace(ansi.Strip(r.lyrics[(r.lyricLines-1)/2])); got != "新歌首句" {
		t.Fatalf("song change center = %q, want 新歌首句", got)
	}
}

func TestMainLyricHoverPlayButtonSeeksAndResumes(t *testing.T) {
	for _, centered := range []bool{false, true} {
		for _, yrc := range []bool{false, true} {
			t.Run(fmt.Sprintf("centered=%t/yrc=%t", centered, yrc), func(t *testing.T) {
				r, h, f, state := newMainLyricScrollTest(t, yrc)
				a := f.app
				a.Options().CenterEverything = centered
				engine := r.netease.player.Player.(*playbackTransportAudio)
				engine.status = types.Paused

				r.ScrollLyrics(1, time.Now())
				row := (r.lyricLines - 1) / 2
				start, _ := r.GetLyricPosition()
				r.View(a, a.MustMain())
				hoverX := r.textSpans[row].x + r.textSpans[row].width/2
				handled, cmd := h.handleLyricMotion(tea.MouseMotionMsg{X: hoverX, Y: start + row}, a, a.MustMain())
				if !handled || cmd == nil || r.hoverRow != row {
					t.Fatalf("hover row = %d handled=%t, want %d", r.hoverRow, handled, row)
				}

				r.View(a, a.MustMain())
				if !r.playButton.visible {
					t.Fatal("hovered lyric row did not show a play button")
				}
				if r.playButton.y != start+row || r.playButton.target != 16*time.Second {
					t.Fatalf("button y=%d target=%s, want y=%d target=16s", r.playButton.y, r.playButton.target, start+row)
				}

				icon := symbol.Get(symbol.Play)
				if icon == "" {
					t.Fatal("play symbol is empty")
				}
				rows := renderMainLyricRows(r, a.MustMain(), centered)
				if !strings.Contains(ansi.Strip(rows[row]), icon) {
					t.Fatalf("hover row lacks play button: %q", ansi.Strip(rows[row]))
				}
				for i, line := range rows {
					if i != row && strings.Contains(ansi.Strip(line), icon) {
						t.Fatalf("play button appeared on non-hover row %d", i)
					}
				}

				ss := style.CurrentStyleSet()
				idle := " " + ss.ButtonBlurred.Render(icon)
				hover := " " + ss.Button.Render(icon)
				if idle == hover {
					t.Fatal("test theme renders idle and hover buttons identically")
				}
				if !strings.Contains(rows[row], idle) || strings.Contains(rows[row], hover) {
					t.Fatal("lyric button did not start in its idle style")
				}

				handled, cmd = h.handleLyricMotion(tea.MouseMotionMsg{
					X: r.playButton.x + r.playButton.width/2, Y: r.playButton.y,
				}, a, a.MustMain())
				if !handled || cmd == nil || !r.playButtonHovered {
					t.Fatal("pointer over the button did not request a hover render")
				}
				r.View(a, a.MustMain())
				rows = renderMainLyricRows(r, a.MustMain(), centered)
				if !strings.Contains(rows[row], hover) || strings.Contains(rows[row], idle) {
					t.Fatal("lyric button did not switch to its hover style")
				}

				handled, cmd = h.handleLyricMotion(tea.MouseMotionMsg{X: hoverX, Y: r.playButton.y}, a, a.MustMain())
				if !handled || cmd == nil || r.playButtonHovered {
					t.Fatal("leaving the button did not restore the idle render")
				}
				r.View(a, a.MustMain())
				rows = renderMainLyricRows(r, a.MustMain(), centered)
				if !strings.Contains(rows[row], idle) || strings.Contains(rows[row], hover) {
					t.Fatal("lyric button kept its hover style after the pointer left")
				}

				handled, _, cmd = h.MouseMsgHandle(tea.MouseClickMsg{
					X: r.playButton.x + r.playButton.width - 1, Y: r.playButton.y, Button: tea.MouseLeft,
				}, a)
				if !handled || cmd == nil {
					t.Fatal("play button click was not handled")
				}
				if engine.seekCalls != 1 || engine.passed != 16*time.Second {
					t.Fatalf("seek calls=%d passed=%s, want one seek to 16s", engine.seekCalls, engine.passed)
				}
				if engine.status != types.Playing {
					t.Fatalf("state = %v, want playing", engine.status)
				}
				if state.passed != 15*time.Second {
					t.Fatalf("test state changed unexpectedly: %s", state.passed)
				}
				if r.browsing() {
					t.Fatal("seek did not return to following playback")
				}
			})
		}
	}
}

func TestMainLyricPlayButtonHiddenWithoutSeekableTimeline(t *testing.T) {
	r, h, f, state := newMainLyricScrollTest(t, false)
	a := f.app
	state.song.Duration = 0
	if err := r.netease.player.playlistManager.Initialize(0, []structs.Song{state.song}); err != nil {
		t.Fatal(err)
	}
	r.ScrollLyrics(1, time.Now())
	row := (r.lyricLines - 1) / 2
	start, _ := r.GetLyricPosition()
	r.View(a, a.MustMain())
	h.handleLyricMotion(tea.MouseMotionMsg{X: r.textSpans[row].x + 1, Y: start + row}, a, a.MustMain())
	r.View(a, a.MustMain())
	if r.playButton.visible {
		t.Fatal("unseekable song showed a play button")
	}
	if got := ansi.Strip(r.cachedView); strings.Contains(got, symbol.Get(symbol.Play)) {
		t.Fatalf("unseekable song rendered a play button: %q", got)
	}
	if handled, _ := h.handleLyricClick(tea.MouseClickMsg{X: 1, Y: start + row, Button: tea.MouseLeft}, a, a.MustMain()); handled {
		t.Fatal("click without a play button was handled")
	}
}

func TestMainLyricPlayButtonClickOutsideButtonDoesNotSeek(t *testing.T) {
	r, h, f, _ := newMainLyricScrollTest(t, false)
	a := f.app
	r.ScrollLyrics(1, time.Now())
	row := (r.lyricLines - 1) / 2
	start, _ := r.GetLyricPosition()
	r.View(a, a.MustMain())
	h.handleLyricMotion(tea.MouseMotionMsg{X: r.textSpans[row].x + 1, Y: start + row}, a, a.MustMain())
	r.View(a, a.MustMain())
	engine := r.netease.player.Player.(*playbackTransportAudio)
	if handled, _ := h.handleLyricClick(tea.MouseClickMsg{X: r.playButton.x - 2, Y: r.playButton.y, Button: tea.MouseLeft}, a, a.MustMain()); handled {
		t.Fatal("click left of the play button was handled")
	}
	if engine.seekCalls != 0 {
		t.Fatal("click outside the play button sought playback")
	}
}

func TestMainLyricHoverClearsWhenPointerLeaves(t *testing.T) {
	r, h, f, _ := newMainLyricScrollTest(t, false)
	a := f.app
	r.ScrollLyrics(1, time.Now())
	row := (r.lyricLines - 1) / 2
	start, _ := r.GetLyricPosition()
	r.View(a, a.MustMain())
	h.handleLyricMotion(tea.MouseMotionMsg{X: r.textSpans[row].x + 1, Y: start + row}, a, a.MustMain())
	handled, _ := h.handleLyricMotion(tea.MouseMotionMsg{X: 1, Y: a.MustMain().MenuStartRow()}, a, a.MustMain())
	if !handled || r.hoverRow != -1 {
		t.Fatalf("hover row = %d handled=%t, want cleared", r.hoverRow, handled)
	}
	r.View(a, a.MustMain())
	if r.playButton.visible {
		t.Fatal("play button remained after the pointer left the lyrics")
	}
}

func TestMainLyricScrollIgnoresHiddenAndEmptyLyrics(t *testing.T) {
	r, _, f, _ := newMainLyricScrollTest(t, false)
	if cmd := r.ScrollLyrics(1, time.Now()); cmd == nil {
		t.Fatal("visible lyrics did not start browsing")
	}
	r.scroll = lyricScrollState{}
	r.isVisible = false
	if cmd := r.ScrollLyrics(1, time.Now()); cmd != nil {
		t.Fatal("hidden lyrics started browsing")
	}
	r.isVisible = true
	loadPlaybackLyrics(t, f, structs.LRCData{})
	if cmd := r.ScrollLyrics(1, time.Now()); cmd != nil {
		t.Fatal("empty lyrics started browsing")
	}
}

func TestMainLyricHoverRequiresLyricText(t *testing.T) {
	r, h, f, _ := newMainLyricScrollTest(t, false)
	a := f.app
	r.ScrollLyrics(100, time.Now())
	row := (r.lyricLines - 1) / 2
	start, _ := r.GetLyricPosition()
	r.View(a, a.MustMain())
	span := r.textSpans[row]
	if span.width == 0 {
		t.Fatal("center lyric row has no text")
	}

	// Blank padding to the right of the text must not show the button.
	if handled, _ := h.handleLyricMotion(tea.MouseMotionMsg{X: span.x + span.width, Y: start + row}, a, a.MustMain()); handled {
		t.Fatal("motion over the blank area beside the text was handled")
	}
	r.View(a, a.MustMain())
	if r.playButton.visible || r.hoverRow != -1 {
		t.Fatalf("blank area showed a play button: hover=%d visible=%t", r.hoverRow, r.playButton.visible)
	}

	// Blank rows must not show it either.
	blank := -1
	for i, s := range r.textSpans {
		if s.width == 0 {
			blank = i
			break
		}
	}
	if blank < 0 {
		t.Fatal("fixture has no blank lyric row")
	}
	h.handleLyricMotion(tea.MouseMotionMsg{X: 1, Y: start + blank}, a, a.MustMain())
	if r.hoverRow != -1 {
		t.Fatalf("blank lyric row hovered: %d", r.hoverRow)
	}

	// Hovering the text shows it; moving past the button clears it.
	textX := span.x + span.width/2
	h.handleLyricMotion(tea.MouseMotionMsg{X: textX, Y: start + row}, a, a.MustMain())
	r.View(a, a.MustMain())
	if !r.playButton.visible {
		t.Fatal("text hover did not show the play button")
	}
	h.handleLyricMotion(tea.MouseMotionMsg{X: r.playButton.x + r.playButton.width + 2, Y: start + row}, a, a.MustMain())
	if r.hoverRow != -1 {
		t.Fatalf("blank area after the button kept hover row %d", r.hoverRow)
	}
	r.View(a, a.MustMain())
	if r.playButton.visible {
		t.Fatal("play button remained after leaving the text")
	}

	// Left padding is also blank.
	if span.x > 0 {
		h.handleLyricMotion(tea.MouseMotionMsg{X: span.x - 1, Y: start + row}, a, a.MustMain())
		if r.hoverRow != -1 {
			t.Fatalf("left padding hovered row %d", r.hoverRow)
		}
	}
}
