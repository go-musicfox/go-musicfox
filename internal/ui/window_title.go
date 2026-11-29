package ui

import (
	"context"
	"os"
	"strings"
	"sync"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"github.com/anhoder/foxful-cli/model"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/term"

	"github.com/go-musicfox/go-musicfox/internal/configs"
	"github.com/go-musicfox/go-musicfox/internal/structs"
	"github.com/go-musicfox/go-musicfox/internal/types"
)

const (
	windowTitleTickInterval = 200 * time.Millisecond
	windowTitleMarqueeGap   = 4
	windowTitleMaxRunes     = 200
	windowTitleSongSep      = " - "
)

// windowTitleController keeps the terminal window title (OSC 2) in sync with
// the startup page and the current song. Updates are routed through the
// bubbletea program as tea.RawMsg so they share the render loop's output
// queue instead of writing to stdout concurrently.
type windowTitleController struct {
	netease *Netease
	enabled bool
	idle    string

	mu      sync.Mutex
	program *tea.Program
	cancel  context.CancelFunc
	done    chan struct{}

	appliedMu sync.Mutex
	applied   string

	step int
}

func newWindowTitleController(n *Netease) *windowTitleController {
	var cfg configs.WindowTitleConfig
	if configs.AppConfig != nil {
		cfg = configs.AppConfig.Main.WindowTitle
	}
	idle := sanitizeWindowTitle(cfg.Idle)
	if idle == "" {
		idle = types.AppName
	}
	return &windowTitleController{
		netease: n,
		enabled: cfg.Enable,
		idle:    idle,
	}
}

// programOption captures the tea.Program created by foxful-cli so title
// updates can be queued from the controller goroutine.
func (w *windowTitleController) programOption() tea.ProgramOption {
	return func(p *tea.Program) {
		w.mu.Lock()
		w.program = p
		w.mu.Unlock()
	}
}

func (w *windowTitleController) start() {
	if w == nil || !w.enabled || !term.IsTerminal(os.Stdout.Fd()) {
		return
	}

	w.mu.Lock()
	if w.cancel != nil {
		w.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	w.cancel = cancel
	w.done = make(chan struct{})
	w.mu.Unlock()

	go func() {
		defer close(w.done)
		ticker := time.NewTicker(windowTitleTickInterval)
		defer ticker.Stop()
		for {
			w.apply(w.desiredTitle())
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
}

// cancel stops title updates. It never waits for the goroutine: callers may
// run inside the bubbletea event loop while the goroutine is blocked in Send.
func (w *windowTitleController) cancelUpdates() {
	if w == nil {
		return
	}
	w.mu.Lock()
	cancel := w.cancel
	w.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// close stops title updates after the program exited and restores an empty
// title so the song name does not outlive the player.
func (w *windowTitleController) close() {
	if w == nil {
		return
	}
	w.mu.Lock()
	cancel, done := w.cancel, w.done
	w.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if done != nil {
		<-done
	}

	w.appliedMu.Lock()
	applied := w.applied
	w.applied = ""
	w.appliedMu.Unlock()
	if applied != "" && term.IsTerminal(os.Stdout.Fd()) {
		_, _ = os.Stdout.WriteString(ansi.SetWindowTitle(""))
	}
}

func (w *windowTitleController) desiredTitle() string {
	if w.netease == nil || w.netease.App == nil {
		return w.idle
	}

	page := w.netease.CurPage()
	if page != nil && page.Type() == model.PtStartup {
		title := marqueeWindowTitle(w.idle, w.step)
		w.step++
		return title
	}
	w.step = 0

	if w.netease.player == nil {
		return w.idle
	}
	song, err := w.netease.player.playlistManager.GetCurrentSong()
	if err != nil {
		return w.idle
	}
	return songWindowTitle(song, w.idle)
}

func (w *windowTitleController) apply(title string) {
	title = sanitizeWindowTitle(title)
	if title == "" {
		return
	}

	w.mu.Lock()
	program := w.program
	w.mu.Unlock()
	if program == nil {
		return
	}

	w.appliedMu.Lock()
	if w.applied == title {
		w.appliedMu.Unlock()
		return
	}
	w.applied = title
	w.appliedMu.Unlock()

	program.Send(tea.RawMsg{Msg: ansi.SetWindowTitle(title)})
}

// songWindowTitle returns "song - artist", falling back to idle when there is
// no current song or the title is entirely control characters.
func songWindowTitle(song structs.Song, idle string) string {
	if song.Id == 0 {
		return idle
	}
	name := sanitizeWindowTitle(song.Name)
	if name == "" {
		return idle
	}
	artist := sanitizeWindowTitle(song.ArtistName())
	if artist == "" {
		return name
	}
	title := sanitizeWindowTitle(name + windowTitleSongSep + artist)
	if title == "" {
		return idle
	}
	return title
}

// sanitizeWindowTitle removes control characters that could terminate or
// corrupt the OSC sequence, and bounds the title length.
func sanitizeWindowTitle(title string) string {
	var b strings.Builder
	count := 0
	for _, r := range title {
		if unicode.IsControl(r) {
			continue
		}
		if count >= windowTitleMaxRunes {
			break
		}
		b.WriteRune(r)
		count++
	}
	return strings.TrimSpace(b.String())
}

// marqueeWindowTitle rotates the title left by step runes, leaving a gap
// between the end and the start so short titles still animate visibly.
func marqueeWindowTitle(title string, step int) string {
	runes := []rune(sanitizeWindowTitle(title))
	if len(runes) == 0 {
		return ""
	}
	cycle := make([]rune, 0, len(runes)+windowTitleMarqueeGap)
	cycle = append(cycle, runes...)
	cycle = append(cycle, []rune(strings.Repeat(" ", windowTitleMarqueeGap))...)

	step %= len(cycle)
	if step < 0 {
		step += len(cycle)
	}
	out := make([]rune, 0, len(cycle))
	out = append(out, cycle[step:]...)
	out = append(out, cycle[:step]...)
	return string(out)
}
