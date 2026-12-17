package playback

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/go-musicfox/go-musicfox/internal/configs"
	"github.com/go-musicfox/go-musicfox/internal/structs"
	"github.com/go-musicfox/go-musicfox/internal/symbol"
	"github.com/go-musicfox/go-musicfox/internal/types"
)

const lyricButtonTarget = 15 * time.Second

func lyricRowAtTarget(t *testing.T, p *Page, target time.Duration) playbackLyricRow {
	t.Helper()
	for _, row := range p.lyricRows {
		if row.target == target {
			return row
		}
	}
	t.Fatalf("no lyric row for target %v: %+v", target, p.lyricRows)
	return playbackLyricRow{}
}

func TestPlaybackLyricPlayButtonFollowsTextHover(t *testing.T) {
	for _, stage := range []bool{false, true} {
		t.Run(fmt.Sprintf("stage=%v", stage), func(t *testing.T) {
			a, p, _ := newPlaybackPageTest(t)
			configs.AppConfig.Main.PlaybackPage.LyricStage = stage
			loadPlaybackLyrics(t, p, structs.LRCData{Original: "[00:15.00]这一句"})
			p.View(a)

			icon := symbol.Get(symbol.Play)
			if icon == "" {
				t.Fatal("play symbol is hidden")
			}
			idle := " " + pageButton(icon, false)
			hover := " " + themeButtonHoverView(icon, false)

			row := lyricRowAtTarget(t, p, lyricButtonTarget)
			if row.textX <= 0 || row.textWidth == 0 || row.buttonWidth != 0 {
				t.Fatalf("unexpected idle geometry: %+v", row)
			}

			// Padding beside the text must not reveal the affordance.
			p.Update(tea.MouseMotionMsg{X: row.textX - 1, Y: row.y}, a)
			if p.lyricHoverRow != -1 || p.lyricButtonHovered {
				t.Fatalf("padding hovered a lyric row: %+v", p.lyricRows)
			}
			if view := p.View(a); strings.Contains(view, idle) || strings.Contains(view, hover) {
				t.Fatal("button rendered before the text was hovered")
			}

			// Hovering the text shows the idle button to the right of the text.
			p.Update(tea.MouseMotionMsg{X: row.textX + row.textWidth/2, Y: row.y}, a)
			if p.lyricHoverRow != row.row || p.lyricButtonHovered {
				t.Fatalf("text hover did not select its row: row=%d button=%v", p.lyricHoverRow, p.lyricButtonHovered)
			}
			view := p.View(a)
			row = lyricRowAtTarget(t, p, lyricButtonTarget)
			if row.buttonWidth == 0 || row.buttonX != row.textX+row.textWidth {
				t.Fatalf("button not anchored after the text: %+v", row)
			}
			if !strings.Contains(view, idle) {
				t.Fatalf("idle button style missing: %q", ansi.Strip(view))
			}
			if strings.Contains(view, hover) || strings.Contains(view, "从这句播放") {
				t.Fatal("idle lyric button showed a hover style or hint")
			}

			// Hovering the button itself switches only the button style.
			p.Update(tea.MouseMotionMsg{X: row.buttonX + row.buttonWidth/2, Y: row.y}, a)
			if !p.lyricButtonHovered || p.lyricHoverRow != row.row {
				t.Fatalf("button hover lost its row: row=%d button=%v", p.lyricHoverRow, p.lyricButtonHovered)
			}
			view = p.View(a)
			if !strings.Contains(view, hover) || strings.Contains(view, idle) || !strings.Contains(view, "从这句播放") {
				t.Fatal("lyric hover style or hint was not applied")
			}
			if after := lyricRowAtTarget(t, p, lyricButtonTarget); after != row {
				t.Fatal("lyric hint displaced the play button")
			}

			// A blank row below the single lyric line must stay inert.
			row = lyricRowAtTarget(t, p, lyricButtonTarget)
			p.Update(tea.MouseMotionMsg{X: row.textX + 1, Y: row.y + 1}, a)
			if p.lyricHoverRow != -1 {
				t.Fatalf("blank row hovered: %+v", p.lyricRows)
			}
			if view := p.View(a); strings.Contains(view, idle) || strings.Contains(view, hover) || strings.Contains(view, "从这句播放") {
				t.Fatal("button or hint survived on a blank row")
			}
		})
	}
}

func TestPlaybackLyricPlayButtonSeeksAndResumes(t *testing.T) {
	for _, stage := range []bool{false, true} {
		t.Run(fmt.Sprintf("stage=%v", stage), func(t *testing.T) {
			a, p, _ := newPlaybackPageTest(t)
			configs.AppConfig.Main.PlaybackPage.LyricStage = stage
			loadPlaybackLyrics(t, p, structs.LRCData{Original: "[00:15.00]这一句\n[00:20.00]下一句"})
			var seeked time.Duration
			p.deps.SeekLyric = func(target time.Duration) bool {
				seeked = target
				return true
			}
			p.View(a)
			row := lyricRowAtTarget(t, p, lyricButtonTarget)
			p.Update(tea.MouseMotionMsg{X: row.textX + row.textWidth/2, Y: row.y}, a)
			p.View(a)
			row = lyricRowAtTarget(t, p, lyricButtonTarget)

			// Clicking the text is not a seek; only the button is.
			p.Update(tea.MouseClickMsg{X: row.textX + 1, Y: row.y, Button: tea.MouseLeft}, a)
			if seeked != 0 {
				t.Fatalf("text click seeked to %v", seeked)
			}
			p.lyricScroll = playbackLyricScroll{songID: 1, until: time.Now().Add(time.Second)}
			p.Update(tea.MouseClickMsg{X: row.buttonX + 1, Y: row.y, Button: tea.MouseLeft}, a)
			if seeked != lyricButtonTarget {
				t.Fatalf("button seeked to %v, want %v", seeked, lyricButtonTarget)
			}
			if !p.lyricScroll.until.IsZero() {
				t.Fatal("button seek did not resume following")
			}

			seeked = 0
			p.deps.PlaybackLocked = func() bool { return true }
			p.Update(tea.MouseClickMsg{X: row.buttonX + 1, Y: row.y, Button: tea.MouseLeft}, a)
			if seeked != 0 {
				t.Fatalf("locked playback seeked to %v", seeked)
			}
		})
	}
}

func TestPlaybackLyricPlayButtonRequiresSeekableSong(t *testing.T) {
	a, p, state := newPlaybackPageTest(t)
	state.song.Duration = 0
	state.status = types.Playing
	loadPlaybackLyrics(t, p, structs.LRCData{Original: "[00:15.00]这一句"})
	p.View(a)
	if len(p.lyricRows) != 0 {
		t.Fatalf("unseekable lyric rows exposed buttons: %+v", p.lyricRows)
	}
	for y := range a.WindowHeight() {
		p.Update(tea.MouseMotionMsg{X: a.WindowWidth() / 2, Y: y}, a)
		if p.lyricHoverRow != -1 {
			t.Fatalf("unseekable row %d accepted hover", y)
		}
	}
}
