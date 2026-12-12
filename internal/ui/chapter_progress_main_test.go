package ui

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/anhoder/foxful-cli/model"
	"github.com/charmbracelet/x/ansi"

	"github.com/go-musicfox/go-musicfox/internal/structs"
	"github.com/go-musicfox/go-musicfox/internal/symbol"
	"github.com/go-musicfox/go-musicfox/internal/types"
	"github.com/go-musicfox/go-musicfox/internal/ui/chapterbar"
)

func mainChapterProgressFixture(t *testing.T) (*model.App, *Netease, *ProgressRenderer, *chapterTestAudio) {
	t.Helper()
	a, p, engine, _ := newChapterTestPage(t)
	n := p.netease
	n.chapterProgress.episode = p.song.DjRadioEpisodeId
	n.chapterProgress.songID = p.song.Id
	n.chapterProgress.chapters = p.chapters
	r := NewProgressRenderer(n, n.player)
	n.progressRenderer = r
	r.View(a, a.MustMain())
	return a, n, r, engine
}

func mainChapterFrame(a *model.App) string {
	return strings.TrimSuffix(strings.Repeat(strings.Repeat(" ", a.WindowWidth())+"\n", a.WindowHeight()), "\n")
}

func TestMainChapterMarkersRefreshCachedProgress(t *testing.T) {
	a, n, r, _ := mainChapterProgressFixture(t)
	main := a.MustMain()
	n.chapterProgress.chapters = nil
	ordinary, _ := r.View(a, main)
	n.chapterProgress.chapters = []structs.PodcastChapter{{Title: "异步章节", Start: 35 * time.Second}}
	hidden, _ := r.View(a, main)
	if hidden != ordinary {
		t.Fatal("chapter separators must stay hidden until the pointer hovers the bar")
	}
	x := int(float64(35*time.Second) / float64(n.player.CurSong().Duration) * float64(r.renderedWidth))
	r.updateHover(x, main.EffectiveWindowHeight(a)-1, a, main)
	marked, _ := r.View(a, main)
	if got := ansi.Cut(ansi.Strip(marked), x, x+1); got != symbol.Get(symbol.Vertical) {
		t.Fatalf("chapter boundary = %q, want %q", got, symbol.Get(symbol.Vertical))
	}
	if marked == ordinary || r.cachedView != ordinary {
		t.Fatal("chapter arrival must change the frame without replacing the base progress cache")
	}
	if ansi.StringWidth(marked) != a.WindowWidth() {
		t.Fatalf("chapter progress width = %d", ansi.StringWidth(marked))
	}
}

func TestMainChapterHoverMovesWhilePausedAndClears(t *testing.T) {
	a, n, r, engine := mainChapterProgressFixture(t)
	engine.state = types.Paused
	h := &EventHandler{netease: n}
	main := a.MustMain()
	frame := mainChapterFrame(a)
	y := main.EffectiveWindowHeight(a) - 1
	var previous string
	for _, x := range []int{5, 6} {
		handled, cmd := h.handlePlaybarMotion(tea.MouseMotionMsg{X: x, Y: y}, a, main)
		preview := r.Overlay(frame, a, main)
		if !handled || cmd == nil || preview == frame || preview == previous || engine.seeks != 0 || engine.state != types.Paused {
			t.Fatal("paused pointer movement must redraw the preview without seeking or resuming")
		}
		if !strings.Contains(ansi.Strip(preview), "开场") || !strings.Contains(ansi.Strip(preview), "00:35") {
			t.Fatalf("preview lacks chapter title/range: %q", ansi.Strip(preview))
		}
		previous = preview
	}
	handled, cmd := h.handlePlaybarMotion(tea.MouseMotionMsg{X: 6, Y: y - 1}, a, main)
	if !handled || cmd == nil || r.Overlay(frame, a, main) != frame {
		t.Fatal("leaving the progress bar must remove the preview immediately")
	}
}

func TestMainChapterClickUsesExactCueAndOrdinarySeek(t *testing.T) {
	for _, paused := range []bool{false, true} {
		a, n, r, engine := mainChapterProgressFixture(t)
		if paused {
			engine.state = types.Paused
		}
		start := 35*time.Second + 750*time.Millisecond
		n.chapterProgress.chapters = []structs.PodcastChapter{{Title: "精确章节", Start: start}}
		h := &EventHandler{netease: n}
		main := a.MustMain()
		x := int(float64(start) / float64(engine.music.Duration) * float64(r.renderedWidth))
		click := func(offset int) {
			t.Helper()
			handled, _, cmd := h.handleProgressBarSeek(tea.MouseClickMsg{X: offset, Y: main.EffectiveWindowHeight(a) - 1, Button: tea.MouseLeft}, a, main)
			if !handled || cmd == nil {
				t.Fatal("progress click was not handled")
			}
		}
		click(x)
		if engine.passed != start || engine.state != types.Playing || (engine.resumes == 1) != paused {
			t.Fatalf("exact chapter seek/resume failed: %+v", engine)
		}
		click(x + 1)
		want := time.Duration(float64(x+1)*engine.music.Duration.Seconds()/float64(r.renderedWidth)) * time.Second
		if engine.passed != want || engine.seeks != 2 {
			t.Fatalf("ordinary cell seek = %s, want %s", engine.passed, want)
		}
	}
}

func TestMainChapterHoverRejectsStaleTrackResizeAndPopup(t *testing.T) {
	a, n, r, engine := mainChapterProgressFixture(t)
	main := a.MustMain()
	frame := mainChapterFrame(a)
	r.updateHover(5, main.EffectiveWindowHeight(a)-1, a, main)
	engine.music.Id++
	// Both queue identity and loaded identity must change for renderer state.
	q := n.player.playlistManager.(chapterTestQueue)
	q.song.Id++
	n.player.playlistManager = q
	if r.Overlay(frame, a, main) != frame {
		t.Fatal("old song tooltip survived a track change")
	}
	n.chapterProgress.episode = q.song.DjRadioEpisodeId
	r.View(a, main)
	if r.hoveredOffset != -1 {
		t.Fatal("song switch reused the previous mouse offset")
	}
	r.updateHover(5, main.EffectiveWindowHeight(a)-1, a, main)
	a.Update(tea.WindowSizeMsg{Width: 90, Height: 25})
	h := &EventHandler{netease: n}
	h.handleProgressBarSeek(tea.MouseClickMsg{X: 5, Y: main.EffectiveWindowHeight(a) - 1, Button: tea.MouseLeft}, a, main)
	if engine.seeks != 0 || r.Overlay(frame, a, main) != frame {
		t.Fatal("stale resize geometry sought playback or kept the tooltip")
	}
	r.View(a, main)
	r.updateHover(5, main.EffectiveWindowHeight(a)-1, a, main)
	popup, err := model.NewPopup(model.PopupSpec{Content: "modal"})
	if err != nil {
		t.Fatal(err)
	}
	a.ShowPopup(popup)
	if r.Overlay(frame, a, main) != frame {
		t.Fatal("main chapter preview must be hidden by a modal")
	}
}

func TestMainChapterProgressNarrowDimensions(t *testing.T) {
	a, _, r, _ := mainChapterProgressFixture(t)
	for _, size := range []tea.WindowSizeMsg{{Width: 1, Height: 1}, {Width: 8, Height: 4}, {Width: 14, Height: 3}, {Width: 32, Height: 12}} {
		a.Update(size)
		view, _ := r.View(a, a.MustMain())
		if ansi.StringWidth(view) > size.Width {
			t.Fatalf("%dx%d progress overflows: %q", size.Width, size.Height, ansi.Strip(view))
		}
		r.updateHover(0, a.MustMain().EffectiveWindowHeight(a)-1, a, a.MustMain())
		frame := r.Overlay(mainChapterFrame(a), a, a.MustMain())
		lines := strings.Split(frame, "\n")
		if len(lines) != size.Height {
			t.Fatalf("tooltip changed frame height to %d, want %d", len(lines), size.Height)
		}
		for _, line := range lines {
			if ansi.StringWidth(line) > size.Width {
				t.Fatalf("tooltip overflows width %d: %q", size.Width, ansi.Strip(line))
			}
		}
	}
}

func TestMainChapterLockedPreviewDoesNotSeek(t *testing.T) {
	a, n, r, engine := mainChapterProgressFixture(t)
	_, locked, _ := newMultiroomControlTestApp(t)
	n.together = locked.together
	main := a.MustMain()
	r.View(a, main)
	h := &EventHandler{netease: n}
	x := 5
	h.handlePlaybarMotion(tea.MouseMotionMsg{X: x, Y: main.EffectiveWindowHeight(a) - 1}, a, main)
	preview := r.Overlay(mainChapterFrame(a), a, main)
	if !strings.Contains(ansi.Strip(preview), "只读") {
		t.Fatal("locked progress must retain a read-only chapter preview")
	}
	h.handleProgressBarSeek(tea.MouseClickMsg{X: x, Y: main.EffectiveWindowHeight(a) - 1, Button: tea.MouseLeft}, a, main)
	if engine.seeks != 0 || engine.resumes != 0 {
		t.Fatal("locked progress sought or resumed playback")
	}
	if _, ok := chapterbar.Target(-1, r.renderedWidth, engine.music.Duration, n.chapterProgress.chapters); ok {
		t.Fatal("negative mouse offset resolved a chapter")
	}
}

func TestMainChapterHoverExpiresWithoutMotion(t *testing.T) {
	a, n, r, _ := mainChapterProgressFixture(t)
	main := a.MustMain()
	frame := mainChapterFrame(a)
	y := main.EffectiveWindowHeight(a) - 1
	r.updateHover(5, y, a, main)
	if r.Overlay(frame, a, main) == frame {
		t.Fatal("hover preview missing before expiry")
	}
	cmd := r.hoverExpireCmd()
	if cmd == nil {
		t.Fatal("hover did not schedule an expiry")
	}
	msg, ok := cmd().(progressHoverExpiredMsg)
	if !ok {
		t.Fatalf("expiry command returned %T", msg)
	}
	if !n.progressRenderer.expireHover(msg.generation) {
		t.Fatal("current expiry was rejected")
	}
	if r.Overlay(frame, a, main) != frame {
		t.Fatal("expired hover preview remained visible")
	}
}

func TestMainChapterHoverExpiryRejectsStaleGeneration(t *testing.T) {
	a, n, r, _ := mainChapterProgressFixture(t)
	main := a.MustMain()
	y := main.EffectiveWindowHeight(a) - 1
	r.updateHover(5, y, a, main)
	stale := r.hoverGeneration
	r.updateHover(6, y, a, main)
	if r.expireHover(stale) {
		t.Fatal("stale expiry cleared the newer hover")
	}
	if r.hoveredOffset != 6 {
		t.Fatalf("newer hover offset = %d, want 6", r.hoveredOffset)
	}
	if _, cmd := n.PlaybackPageMsgHandle(progressHoverExpiredMsg{generation: r.hoverGeneration}, a); cmd == nil {
		t.Fatal("expiry handler did not request a rerender")
	}
	if r.hoveredOffset != -1 {
		t.Fatal("expiry handler did not clear the preview")
	}
}
