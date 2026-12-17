package playback

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/go-musicfox/go-musicfox/internal/configs"
	"github.com/go-musicfox/go-musicfox/internal/types"
)

func playbackRenderedProgress(t *testing.T, view string) playbackProgressRegion {
	t.Helper()
	for y, line := range strings.Split(ansi.Strip(view), "\n") {
		if first := strings.Index(line, "~"); first >= 0 {
			last := strings.LastIndex(line, "~")
			return playbackProgressRegion{x: ansi.StringWidth(line[:first]), y: y, width: last - first + 1}
		}
	}
	t.Fatal("rendered progress bar missing")
	return playbackProgressRegion{}
}

func setPlaybackTestProgress() {
	configs.AppConfig.Theme.Progress = configs.ProgressConfig{
		FullChar: "~", FullCharWhenFirst: "~", FullCharWhenLast: "~", LastFullChar: "~",
		EmptyChar: "~", EmptyCharWhenFirst: "~", EmptyCharWhenLast: "~", FirstEmptyChar: "~",
	}
}

func TestPlaybackProgressMutedDotsPreserveEdgesAndSongText(t *testing.T) {
	app, p, state := newPlaybackPageTest(t)
	activatePageTestSymbols(t, nil)
	state.song.Name = "A·B"
	configs.AppConfig.Theme.Progress.EmptyCharWhenLast = "]"
	for _, passed := range []time.Duration{0, time.Minute} {
		state.passed = passed
		view := p.View(app)
		line := strings.Split(view, "\n")[p.progressBar.y]
		if !strings.Contains(ansi.Strip(view), "A·B") || !strings.Contains(ansi.Strip(line), "•••]") {
			t.Fatalf("unexpected song text or progress track:\n%s", view)
		}
		assertMutedPlaybackDots(t, line)
	}
}

func TestPlaybackProgressClickUsesRenderedCoordinates(t *testing.T) {
	a, p, _ := newPlaybackPageTest(t)
	setPlaybackTestProgress()
	var calls [][2]int
	p.deps.Seek = func(offset, width int) bool {
		calls = append(calls, [2]int{offset, width})
		return true
	}
	for _, size := range [][2]int{{80, 24}, {140, 30}, {30, 8}, {80, 24}} {
		a.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		view := p.View(a)
		region := playbackRenderedProgress(t, view)
		if p.progressBar != region {
			t.Fatalf("size %v: hitbox %+v differs from rendered bar %+v", size, p.progressBar, region)
		}
		for _, offset := range []int{0, region.width / 2, region.width - 1} {
			before := len(calls)
			next, _ := p.Update(tea.MouseClickMsg{X: region.x + offset, Y: region.y, Button: tea.MouseLeft}, a)
			if next != p || len(calls) != before+1 || calls[len(calls)-1] != [2]int{offset, region.width} {
				t.Fatalf("click at %d did not seek relative to rendered bar: %v", offset, calls)
			}
		}
		before := len(calls)
		for _, click := range []tea.MouseClickMsg{
			{X: region.x - 1, Y: region.y, Button: tea.MouseLeft},
			{X: region.x + region.width, Y: region.y, Button: tea.MouseLeft},
			{X: region.x + region.width/2, Y: region.y - 1, Button: tea.MouseLeft},
			{X: region.x, Y: region.y, Button: tea.MouseRight},
		} {
			p.Update(click, a)
		}
		if len(calls) != before {
			t.Fatalf("click outside the bar reached seek: %v", calls[before:])
		}
	}
}

func TestPlaybackProgressRejectsUnavailableAndStaleRegions(t *testing.T) {
	for _, scenario := range []string{"locked", "no song", "no state", "unknown duration", "negative duration", "subsecond duration", "hidden", "narrow", "resize before render", "zero window"} {
		t.Run(scenario, func(t *testing.T) {
			a, p, state := newPlaybackPageTest(t)
			setPlaybackTestProgress()
			calls := 0
			p.deps.Seek = func(int, int) bool { calls++; return true }
			region := playbackRenderedProgress(t, p.View(a))
			switch scenario {
			case "locked":
				p.deps.PlaybackLocked = func() bool { return true }
			case "no song":
				state.song.Id = 0
			case "no state":
				p.state = nil
			case "unknown duration":
				state.song.Duration = 0
			case "negative duration":
				state.song.Duration = -time.Second
			case "subsecond duration":
				state.song.Duration = time.Second - 1
			case "hidden":
				configs.AppConfig.Main.PlaybackPage.ShowProgress = false
			case "narrow":
				a.Update(tea.WindowSizeMsg{Width: 12, Height: 8})
			case "resize before render":
				p.Update(tea.WindowSizeMsg{Width: 140, Height: 30}, a)
			case "zero window":
				a.Update(tea.WindowSizeMsg{})
			}
			if scenario != "resize before render" {
				p.View(a)
			}
			p.Update(tea.MouseClickMsg{X: region.x, Y: region.y, Button: tea.MouseLeft}, a)
			if calls != 0 {
				t.Fatalf("unavailable progress bar sought %d times", calls)
			}
		})
	}
}

func TestPlaybackProgressSeekRestartsPausedTick(t *testing.T) {
	a, p, state := newPlaybackPageTest(t)
	setPlaybackTestProgress()
	state.status = types.Paused
	p.deps.Seek = func(int, int) bool { state.status = types.Playing; return true }
	region := playbackRenderedProgress(t, p.View(a))
	_, cmd := p.Update(tea.MouseClickMsg{X: region.x, Y: region.y, Button: tea.MouseLeft}, a)
	if state.status != types.Playing || !p.tickPending || cmd == nil {
		t.Fatal("successful paused seek did not restart page animation")
	}
}
