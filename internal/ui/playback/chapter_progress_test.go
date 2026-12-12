package playback

import (
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"github.com/anhoder/foxful-cli/model"
	"github.com/charmbracelet/x/ansi"

	"github.com/go-musicfox/go-musicfox/internal/configs"
	"github.com/go-musicfox/go-musicfox/internal/structs"
	"github.com/go-musicfox/go-musicfox/internal/symbol"
	"github.com/go-musicfox/go-musicfox/internal/types"
)

func TestPlaybackChapterProgressUpdatesWithoutClockAdvance(t *testing.T) {
	a, p, state := newPlaybackPageTest(t)
	setPlaybackTestProgress()
	state.status = types.Paused
	var chapters []structs.PodcastChapter
	reads := 0
	p.deps.Chapters = func(song structs.Song) []structs.PodcastChapter {
		reads++
		if song.Id != state.song.Id {
			t.Fatalf("chapters requested for stale song %d", song.Id)
		}
		return chapters
	}
	before := p.View(a)
	region := p.progressBar
	cached := p.progress.text
	chapters = []structs.PodcastChapter{{Title: "官方开场", Start: 0}, {Title: "第二章", Start: time.Minute}}
	if got := p.View(a); got != before {
		t.Fatal("chapter separators must stay hidden until the pointer hovers the bar")
	}
	p.progressHover = region.x
	after := p.View(a)
	lines := assertPlaybackPageDimensions(t, after, a.WindowWidth(), a.WindowHeight())
	marker := symbol.Get(symbol.Vertical)
	if got := ansi.Cut(lines[region.y], region.x, region.x+1); got != marker {
		t.Fatalf("newly loaded chapter did not appear on cached progress: %q", got)
	}
	if reads != 3 || p.progress.text != cached || p.progressBar != region {
		t.Fatalf("chapter render changed cached base or geometry: reads=%d region=%+v", reads, p.progressBar)
	}
	chapters = nil
	if got := p.View(a); got != before {
		t.Fatal("removing chapter data retained stale markers")
	}
	if state.passed != 17*time.Second {
		t.Fatal("rendering chapter data advanced playback")
	}
}

func TestPlaybackChapterHoverMovesAndLeavesWhilePaused(t *testing.T) {
	a, p, state := newPlaybackPageTest(t)
	a.Update(tea.WindowSizeMsg{Width: 100, Height: 24})
	setPlaybackTestProgress()
	state.status = types.Paused
	p.deps.Chapters = func(structs.Song) []structs.PodcastChapter {
		return []structs.PodcastChapter{{Title: "开场", Start: 0}, {Title: "中段讨论", Start: time.Minute}, {Title: "尾声总结", Start: 2 * time.Minute}}
	}
	base := assertPlaybackPageDimensions(t, p.View(a), 100, 24)
	region, controls, controlsY := p.progressBar, p.controlButtons, p.buttonY
	p.Update(tea.MouseMotionMsg{X: region.x + region.width/2, Y: region.y}, a)
	lines := assertPlaybackPageDimensions(t, p.View(a), 100, 24)
	for _, want := range []string{"中段讨论", "01:00", "02:00", "01:30"} {
		if !strings.Contains(lines[region.y-1], want) {
			t.Fatalf("hover preview missing %q: %q", want, lines[region.y-1])
		}
	}
	if !strings.Contains(ansi.Strip(lines[region.y]), symbol.Get(symbol.Vertical)) {
		t.Fatalf("hover must reveal chapter separators: %q", ansi.Strip(lines[region.y]))
	}
	if p.progressBar != region || p.controlButtons != controls || p.buttonY != controlsY || lines[controlsY] != base[controlsY] {
		t.Fatal("preview shifted footer, controls, or progress hit areas")
	}
	p.Update(tea.MouseMotionMsg{X: region.x + region.width*3/4, Y: region.y}, a)
	moved := assertPlaybackPageDimensions(t, p.View(a), 100, 24)
	if !strings.Contains(moved[region.y-1], "尾声总结") || moved[region.y-1] == lines[region.y-1] {
		t.Fatal("paused hover failed to move with an unchanged pointer style")
	}
	if p.tickPending {
		t.Fatal("hovering paused playback started animation")
	}
	p.Update(tea.MouseMotionMsg{X: region.x - 1, Y: region.y}, a)
	left := assertPlaybackPageDimensions(t, p.View(a), 100, 24)
	if p.progressHover != -1 || left[region.y-1] != base[region.y-1] || left[region.y] != base[region.y] {
		t.Fatal("leaving progress retained the chapter preview or separators")
	}
}

func TestPlaybackChapterPreviewFollowsPointerPosition(t *testing.T) {
	a, p, state := newPlaybackPageTest(t)
	a.Update(tea.WindowSizeMsg{Width: 140, Height: 24})
	setPlaybackTestProgress()
	state.status = types.Paused
	p.deps.Chapters = func(structs.Song) []structs.PodcastChapter {
		return []structs.PodcastChapter{{Title: "章节", Start: 0}}
	}
	p.View(a)
	region := p.progressBar
	previousLeft := -1
	for _, offset := range []int{0, region.width / 2, region.width - 1} {
		mouseX := region.x + offset
		p.Update(tea.MouseMotionMsg{X: mouseX, Y: region.y}, a)
		lines := assertPlaybackPageDimensions(t, p.View(a), 140, 24)
		row := lines[region.y-1]
		text := strings.TrimSpace(row)
		left := ansi.StringWidth(row) - ansi.StringWidth(strings.TrimLeft(row, " "))
		wantLeft := min(mouseX, 140-ansi.StringWidth(text))
		if text == "" || left != wantLeft {
			t.Fatalf("pointer x=%d preview x=%d, want %d: %q", mouseX, left, wantLeft, row)
		}
		if previousLeft >= 0 && left <= previousLeft {
			t.Fatalf("preview did not move right: %d -> %d", previousLeft, left)
		}
		previousLeft = left
		t.Logf("pointer x=%d preview x=%d: %s", mouseX, left, row)
	}
	a.Update(tea.WindowSizeMsg{Width: 100, Height: 24})
	p.Update(tea.WindowSizeMsg{Width: 100, Height: 24}, a)
	p.View(a)
	region = p.progressBar
	p.Update(tea.MouseMotionMsg{X: region.x + region.width - 1, Y: region.y}, a)
	lines := assertPlaybackPageDimensions(t, p.View(a), 100, 24)
	row := lines[region.y-1]
	if end := ansi.StringWidth(strings.TrimRight(row, " ")); end != 100 {
		t.Fatalf("right-edge preview ends at %d, want 100: %q", end, row)
	}
	t.Logf("right-edge preview: %s", row)
}

func TestPlaybackChapterMarkerSeeksExactStartAndResumes(t *testing.T) {
	a, p, state := newPlaybackPageTest(t)
	setPlaybackTestProgress()
	state.status = types.Paused
	start := time.Minute + 123*time.Millisecond
	p.deps.Chapters = func(structs.Song) []structs.PodcastChapter {
		return []structs.PodcastChapter{{Title: "精确起点", Start: start}}
	}
	var ordinary [][2]int
	var exact []time.Duration
	p.deps.Seek = func(offset, width int) bool {
		ordinary = append(ordinary, [2]int{offset, width})
		return false
	}
	p.deps.SeekChapter = func(target time.Duration) bool {
		exact = append(exact, target)
		state.status = types.Playing
		return true
	}
	p.View(a)
	region := p.progressBar
	offset := int(float64(start) / float64(state.song.Duration) * float64(region.width))
	_, cmd := p.Update(tea.MouseClickMsg{X: region.x + offset, Y: region.y, Button: tea.MouseLeft}, a)
	if len(exact) != 1 || exact[0] != start || len(ordinary) != 0 || cmd == nil || !p.tickPending || state.status != types.Playing {
		t.Fatalf("marker did not seek exact timestamp and restart: exact=%v ordinary=%v", exact, ordinary)
	}
	p.Update(tea.MouseClickMsg{X: region.x + offset + 1, Y: region.y, Button: tea.MouseLeft}, a)
	if len(ordinary) != 1 || ordinary[0] != [2]int{offset + 1, region.width} || len(exact) != 1 {
		t.Fatalf("ordinary cell did not preserve precise position seek: %v", ordinary)
	}
	p.deps.SeekChapter = nil
	p.Update(tea.MouseClickMsg{X: region.x + offset, Y: region.y, Button: tea.MouseLeft}, a)
	if len(ordinary) != 1 {
		t.Fatal("missing chapter callback approximated an exact marker with ordinary seek")
	}
	p.deps.SeekChapter = func(time.Duration) bool { return false }
	p.Update(tea.MouseClickMsg{X: region.x + offset, Y: region.y, Button: tea.MouseLeft}, a)
	if len(ordinary) != 1 {
		t.Fatal("rejected chapter seek fell back to an approximate seek")
	}
}

func TestPlaybackChapterLockedPreviewIsReadOnlyAndPopupSuppressesIt(t *testing.T) {
	a, p, state := newPlaybackPageTest(t)
	a.Update(tea.WindowSizeMsg{Width: 100, Height: 24})
	state.status = types.Paused
	p.deps.Chapters = func(structs.Song) []structs.PodcastChapter {
		return []structs.PodcastChapter{{Title: "房间里的章节", Start: 0}}
	}
	p.deps.PlaybackLocked = func() bool { return true }
	seeks := 0
	p.deps.Seek = func(int, int) bool { seeks++; return true }
	p.deps.SeekChapter = func(time.Duration) bool { seeks++; return true }
	p.View(a)
	region := p.progressBar
	p.Update(tea.MouseMotionMsg{X: region.x, Y: region.y}, a)
	lines := assertPlaybackPageDimensions(t, p.View(a), 100, 24)
	if !strings.Contains(lines[region.y-1], "只读") || !strings.Contains(lines[region.y-1], "房间里的章节") {
		t.Fatalf("locked progress lost explanatory preview: %q", lines[region.y-1])
	}
	for _, offset := range []int{0, region.width / 2} {
		p.Update(tea.MouseClickMsg{X: region.x + offset, Y: region.y, Button: tea.MouseLeft}, a)
	}
	if seeks != 0 {
		t.Fatal("locked chapter progress sought playback")
	}
	popup, err := model.NewPopup(model.PopupSpec{Content: "已有弹窗"})
	if err != nil {
		t.Fatal(err)
	}
	a.ShowPopup(popup)
	if view := ansi.Strip(p.View(a)); strings.Contains(view, "房间里的章节") || strings.Contains(view, "只读") {
		t.Fatal("chapter tooltip appeared underneath a modal")
	}
}

func TestPlaybackChapterProgressInvalidatesStaleHoverAndClicks(t *testing.T) {
	for _, scenario := range []string{"song before render", "duration before render", "size before render", "resize message", "song render", "duration render", "geometry render", "hidden", "tiny", "unknown", "negative", "subsecond", "zero window", "collapse"} {
		t.Run(scenario, func(t *testing.T) {
			a, p, state := newPlaybackPageTest(t)
			setPlaybackTestProgress()
			state.status = types.Paused
			reads, seeks := 0, 0
			p.deps.Chapters = func(structs.Song) []structs.PodcastChapter {
				reads++
				return []structs.PodcastChapter{{Title: "旧章节标题", Start: 0}}
			}
			p.deps.Seek = func(int, int) bool { seeks++; return true }
			p.deps.SeekChapter = func(time.Duration) bool { seeks++; return true }
			p.View(a)
			region := p.progressBar
			p.Update(tea.MouseMotionMsg{X: region.x, Y: region.y}, a)
			render := true
			visible := true
			switch scenario {
			case "song before render":
				state.song.Id++
				render = false
			case "duration before render":
				state.song.Duration += time.Minute
				render = false
			case "size before render":
				a.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
				render = false
			case "resize message":
				p.Update(tea.WindowSizeMsg{Width: 120, Height: 30}, a)
				render = false
			case "song render":
				state.song.Id++
			case "duration render":
				state.song.Duration += time.Minute
			case "geometry render":
				a.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
			case "hidden":
				configs.AppConfig.Main.PlaybackPage.ShowProgress = false
				visible = false
			case "tiny":
				a.Update(tea.WindowSizeMsg{Width: 12, Height: 8})
				visible = false
			case "unknown":
				state.song.Duration = 0
				visible = false
			case "negative":
				state.song.Duration = -time.Second
				visible = false
			case "subsecond":
				state.song.Duration = time.Second - 1
				visible = false
			case "zero window":
				a.Update(tea.WindowSizeMsg{})
				visible = false
			case "collapse":
				p.Update(tea.KeyPressMsg{Code: tea.KeyEscape}, a)
				render = false
			}
			if render {
				view := p.View(a)
				if strings.Contains(ansi.Strip(view), "旧章节标题") || p.progressHover != -1 {
					t.Fatal("changed progress retained its old hover preview")
				}
				if !visible && reads != 1 {
					t.Fatalf("unavailable progress fetched chapters %d times", reads-1)
				}
			}
			// A freshly rendered bar is valid again; only stale or absent bars reject clicks.
			if !render || !visible {
				p.Update(tea.MouseMotionMsg{X: region.x, Y: region.y}, a)
				p.Update(tea.MouseClickMsg{X: region.x, Y: region.y, Button: tea.MouseLeft}, a)
				if seeks != 0 || p.progressHover != -1 {
					t.Fatalf("stale progress remained interactive: seeks=%d hover=%d", seeks, p.progressHover)
				}
			}
		})
	}
}

func TestPlaybackChapterEmptyInvalidAndCollidingCues(t *testing.T) {
	for _, scenario := range []string{"empty", "invalid", "collision"} {
		t.Run(scenario, func(t *testing.T) {
			a, p, state := newPlaybackPageTest(t)
			setPlaybackTestProgress()
			state.status = types.Paused
			plain := p.View(a)
			var chapters []structs.PodcastChapter
			switch scenario {
			case "invalid":
				chapters = []structs.PodcastChapter{{Title: "负数章节", Start: -time.Second}, {Title: "结束章节", Start: state.song.Duration}, {Title: "过期章节", Start: state.song.Duration + time.Second}}
			case "collision":
				chapters = []structs.PodcastChapter{{Title: "较早章节", Start: time.Minute + 100*time.Millisecond}, {Title: "最后章节", Start: time.Minute + 200*time.Millisecond}}
			}
			p.deps.Chapters = func(structs.Song) []structs.PodcastChapter { return chapters }
			var exact []time.Duration
			ordinary := 0
			p.deps.SeekChapter = func(start time.Duration) bool { exact = append(exact, start); return true }
			p.deps.Seek = func(int, int) bool { ordinary++; return false }
			view := p.View(a)
			region := p.progressBar
			offset := 0
			if scenario == "collision" {
				offset = int(float64(chapters[0].Start) / float64(state.song.Duration) * float64(region.width))
			} else if view != plain {
				t.Fatal("empty or invalid cues changed ordinary progress")
			}
			p.Update(tea.MouseMotionMsg{X: region.x + offset, Y: region.y}, a)
			hovered := ansi.Strip(p.View(a))
			p.Update(tea.MouseClickMsg{X: region.x + offset, Y: region.y, Button: tea.MouseLeft}, a)
			if scenario == "collision" {
				if len(exact) != 1 || exact[0] != chapters[1].Start || ordinary != 0 || !strings.Contains(hovered, "最后章节") {
					t.Fatalf("colliding marker did not select the last chapter: exact=%v ordinary=%d", exact, ordinary)
				}
			} else if len(exact) != 0 || ordinary != 1 || strings.Contains(hovered, "章节") {
				t.Fatalf("empty/invalid chapters affected ordinary seeking: exact=%v ordinary=%d", exact, ordinary)
			}
		})
	}
}

func TestPlaybackChapterTitlesStaySingleLineAcrossPresetsAndNarrowSizes(t *testing.T) {
	previous := symbol.Current()
	t.Cleanup(func() { symbol.Activate(previous) })
	for _, preset := range []symbol.Preset{symbol.NerdFont, symbol.Unicode, symbol.ASCII} {
		for _, width := range []int{100, 40, 20, 18, 12} {
			t.Run(fmt.Sprintf("%s/%d", preset, width), func(t *testing.T) {
				a, p, state := newPlaybackPageTest(t)
				symbol.SetPreset(preset)
				a.Update(tea.WindowSizeMsg{Width: width, Height: 12})
				setPlaybackTestProgress()
				state.status = types.Paused
				p.deps.Chapters = func(structs.Song) []structs.PodcastChapter {
					return []structs.PodcastChapter{{Title: "\x1b[31m章节\x1b[0m\n标题\t尾\r\x07\x7f\u0085" + strings.Repeat("很长的名字", 10), Start: 0}}
				}
				assertPlaybackPageDimensions(t, p.View(a), width, 12)
				region, controlsY := p.progressBar, p.buttonY
				if region.width <= 0 || region.y < 0 {
					return
				}
				p.Update(tea.MouseMotionMsg{X: region.x, Y: region.y}, a)
				lines := assertPlaybackPageDimensions(t, p.View(a), width, 12)
				if p.progressBar != region || p.buttonY != controlsY {
					t.Fatal("narrow chapter preview moved the footer")
				}
				for _, r := range lines[region.y-1] {
					if unicode.IsControl(r) {
						t.Fatalf("chapter title leaked control character %U", r)
					}
				}
				if width == 100 && !strings.Contains(lines[region.y-1], "章节 标题 尾") {
					t.Fatalf("sanitized chapter title missing: %q", lines[region.y-1])
				}
			})
		}
	}
}

func TestPlaybackChapterHoverExpiresWithoutMotion(t *testing.T) {
	a, p, state := newPlaybackPageTest(t)
	a.Update(tea.WindowSizeMsg{Width: 100, Height: 24})
	setPlaybackTestProgress()
	state.status = types.Paused
	p.deps.Chapters = func(structs.Song) []structs.PodcastChapter {
		return []structs.PodcastChapter{{Title: "会自动消失的章节", Start: 0}}
	}
	p.View(a)
	region := p.progressBar
	p.Update(tea.MouseMotionMsg{X: region.x + region.width/2, Y: region.y}, a)
	if p.progressHover < 0 {
		t.Fatal("motion did not set a progress hover")
	}
	if p.progressHoverExpireCmd() == nil {
		t.Fatal("hover did not schedule an expiry")
	}
	generation := p.progressGeneration
	if _, cmd := p.Update(playbackProgressHoverExpiredMsg{page: p, generation: generation}, a); cmd != nil {
		t.Fatal("expiry should only clear state")
	}
	if p.progressHover != -1 {
		t.Fatalf("expired hover offset = %d, want -1", p.progressHover)
	}
	if strings.Contains(ansi.Strip(p.View(a)), "会自动消失的章节") {
		t.Fatal("expired hover preview remained visible")
	}
}

func TestPlaybackChapterHoverExpiryRejectsStaleGeneration(t *testing.T) {
	a, p, _ := newPlaybackPageTest(t)
	p.progressHover = 5
	p.progressGeneration = 7
	p.Update(playbackProgressHoverExpiredMsg{page: p, generation: 6}, a)
	if p.progressHover != 5 {
		t.Fatal("stale expiry cleared the current hover")
	}
	p.Update(playbackProgressHoverExpiredMsg{page: p, generation: 7}, a)
	if p.progressHover != -1 {
		t.Fatal("current expiry did not clear the hover")
	}
}
