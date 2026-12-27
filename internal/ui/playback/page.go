package playback

import (
	"fmt"
	"image/color"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/anhoder/foxful-cli/model"
	"github.com/anhoder/foxful-cli/style"
	"github.com/anhoder/foxful-cli/util"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/go-musicfox/go-musicfox/internal/configs"
	"github.com/go-musicfox/go-musicfox/internal/keybindings"
	"github.com/go-musicfox/go-musicfox/internal/lyric"
	playback "github.com/go-musicfox/go-musicfox/internal/playback"
	"github.com/go-musicfox/go-musicfox/internal/player"
	"github.com/go-musicfox/go-musicfox/internal/structs"
	"github.com/go-musicfox/go-musicfox/internal/symbol"
	"github.com/go-musicfox/go-musicfox/internal/together"
	"github.com/go-musicfox/go-musicfox/internal/types"
	"github.com/go-musicfox/go-musicfox/internal/ui/chapterbar"
)

const PageType model.PageType = "playback"

var playbackLineReplacer = strings.NewReplacer("\n", " ", "\r", " ", "\t", " ")

type playbackRefreshMsg struct{ page *Page }
type playbackCoverResizeMsg struct{ cover Cover }
type playbackTickMsg struct {
	page       *Page
	generation uint64
}
type playbackControlFlashMsg struct {
	page  *Page
	index int
	token uint64
}

const (
	playbackControlFlashDuration = 150 * time.Millisecond
	playbackProgressHoverTTL     = 2 * time.Second
)

// playbackProgressHoverExpiredMsg clears the progress preview when the
// pointer leaves the terminal and no further motion event arrives.
type playbackProgressHoverExpiredMsg struct {
	page       *Page
	generation uint64
}

// Page displays live player state independently of the menu layout.
type Page struct {
	back               model.Page
	state              State
	lyrics             *lyricRenderState
	cover              Cover
	coverResize        *playbackCoverResizeMsg
	tickPending        bool
	generation         uint64
	deps               Dependencies
	buttonFocused      bool
	buttonHovered      bool
	ctrlHeld           bool
	buttonX            int
	buttonY            int
	buttonWidth        int
	palette            playbackPalette
	energy             playback.Energy
	trail              playback.SpectralTrail
	pulses             playback.PulseState
	frame              player.SpectrumFrame
	frameValid         bool
	room               playbackRoom
	controlButtons     [controlCount]playbackControlButton
	controlKeys        map[string]keybindings.OperateType
	controlFocus       int
	controlHover       int
	controlHint        string
	controlFlashes     [controlCount]bool
	flashTokens        [controlCount]uint64
	activitySeen       [controlCount]uint64
	observedState      types.State
	observedSong       int64
	lyricScroll        playbackLyricScroll
	lyricHoverRow      int
	lyricButtonHovered bool
	lyricHoverSong     int64
	lyricTargets       []time.Duration
	lyricRows          []playbackLyricRow

	// Per-frame memoization: PassedTime crosses cgo on the osx engine and is
	// read several times per render.
	framePassed        time.Duration
	framePassedValid   bool
	rendering          bool
	frameSize          int
	progress           ProgressLine
	progressBar        playbackProgressRegion
	progressHover      int
	progressGeneration uint64
	progressSongID     int64
	progressDuration   time.Duration
	progressWidth      int
	progressHeight     int
	progressChapters   []structs.PodcastChapter
}

// playbackLyricRow records the last rendered hit region of one lyric row.
// The button span is only present while the row shows its play affordance.
type playbackLyricRow struct {
	row         int
	y           int
	textX       int
	textWidth   int
	buttonX     int
	buttonWidth int
	target      time.Duration
}

// ProgressLine caches a themed progress bar until its visible inputs change.
type ProgressLine struct {
	mutedDots bool
	text      string
	songID    int64
	duration  time.Duration
	second    int64
	filled    int
	width     int
	styleGen  uint64
	accent    color.RGBA
	valid     bool
}

type playbackProgressRegion struct{ x, y, width int }

type State interface {
	CurSong() structs.Song
	CurSongIndex() int
	PassedTime() time.Duration
	State() types.State
	Volume() int
	Mode() types.Mode
	Playlist() []structs.Song
}

type Cover interface {
	Available() bool
	InvalidatePlacement()
	ClearDisplayed()
	HideIfVisible()
	ViewAt(a *model.App, col, row, cols, rows int)
}

type Visualizer interface {
	SetPalette(start, end color.Color)
	RenderSpectrum(frame player.SpectrumFrame, width, height int) string
	RenderSpectrogram(frame player.SpectrumFrame, width, height int, now time.Time, interval time.Duration, paused bool) string
	Ramp(width int) []color.Color
}

type Dependencies struct {
	State          State
	Lyrics         *lyric.Service
	Spectrum       player.SpectrumProvider
	Cover          Cover
	Visualizer     Visualizer
	RenderLyrics   func(count int, passedMs int64) ([]string, []time.Duration)
	Control        func(keybindings.OperateType)
	Seek           func(offset, width int) bool
	SeekLyric      func(time.Duration) bool
	Chapters       func(structs.Song) []structs.PodcastChapter
	SeekChapter    func(time.Duration) bool
	Liked          func(songID int64) bool
	ToggleLike     func(songID int64) tea.Cmd
	Activity       *ControlActivity
	PlaybackLocked func() bool
	Room           func() (together.RoomSnapshot, bool)
	OpenRoom       func() model.Page
	OpenChat       func() model.Page
	RequestSkip    func() tea.Cmd
	OnCollapse     func()
	CellSize       func() (int, int)
	SetCellSize    func(int, int)
	WindowSize     func() (int, int)
}

type lyricRenderState struct {
	lyricService  *lyric.Service
	lyrics        []string
	lyricLines    int
	currentTimeMs int64
	countdown     string
	countdownRow  int
	scrollRows    [2]int
	scrollNowMs   int64
	scrollStartMs int64
	scrollEndMs   int64
}

func New(deps Dependencies, back model.Page) *Page {
	p := &Page{
		back:          back,
		progress:      ProgressLine{mutedDots: true},
		state:         deps.State,
		lyrics:        &lyricRenderState{lyricService: deps.Lyrics},
		cover:         deps.Cover,
		deps:          deps,
		controlFocus:  controlClose,
		controlHover:  -1,
		progressHover: -1,
		lyricHoverRow: -1,
	}
	if deps.Activity != nil {
		p.activitySeen = deps.Activity.Snapshot()
	}
	if deps.State != nil {
		p.observedState = deps.State.State()
		p.observedSong = deps.State.CurSong().Id
	}
	return p
}

// Close cancels palette work belonging to this page visit.
func (p *Page) Close() { p.cancelPalette() }

func (*Page) Type() model.PageType { return PageType }

func (p *Page) Msg() tea.Msg { return playbackRefreshMsg{page: p} }

// passedTime returns the playback position for the current render. The osx
// engine resolves it through an Objective-C invocation, so a frame must not
// pay for it once per lyric/progress/effect consumer.
func (p *Page) passedTime() time.Duration {
	if !p.rendering {
		return p.state.PassedTime()
	}
	if !p.framePassedValid {
		p.framePassed = p.state.PassedTime()
		p.framePassedValid = true
	}
	return p.framePassed
}

func (p *Page) Init(_ *model.App) tea.Cmd {
	return tea.Batch(p.nextTick(), p.syncPalette(), tea.Raw(ansi.WindowOp(16)))
}

func (*Page) IgnoreQuitKeyMsg(tea.KeyMsg) bool { return false }

func (p *Page) Update(msg tea.Msg, a *model.App) (page model.Page, cmd tea.Cmd) {
	if tick, ok := msg.(playbackTickMsg); ok && (tick.page != p || tick.generation != p.generation) {
		return p, nil
	}
	defer func() { cmd = tea.Batch(cmd, p.syncControlActivity()) }()
	switch msg := msg.(type) {
	case playbackPaletteMsg:
		p.applyPalette(msg)
	case tea.KeyPressMsg:
		p.ctrlHeld = msg.Mod.Contains(tea.ModCtrl) || msg.Code == tea.KeyLeftCtrl || msg.Code == tea.KeyRightCtrl
		key := msg.String()
		if key != "esc" && key != "q" && key != "Q" && key != "ctrl+c" {
			if handled, cmd := p.controlKey(msg); handled {
				return p, tea.Batch(p.nextTick(), p.syncPalette(), cmd)
			}
		}
		switch msg.String() {
		case "ctrl+c":
			return p, tea.Quit
		case "esc":
			return p.collapse(a)
		case "tab", "shift+tab":
			if p.buttonFocused || p.controlButtons[p.controlFocus].width == 0 {
				delta := 1
				if msg.String() == "shift+tab" {
					delta = len(p.controlButtons) - 1
				}
				for range len(p.controlButtons) {
					p.controlFocus = (p.controlFocus + delta) % len(p.controlButtons)
					if p.controlButtons[p.controlFocus].width > 0 {
						break
					}
				}
			}
			p.buttonFocused = true
		case "enter":
			if p.buttonFocused && p.controlButtons[p.controlFocus].width > 0 {
				return p.activateControl(p.controlFocus, a)
			}
		}
	case tea.KeyReleaseMsg:
		if msg.Code == tea.KeyLeftCtrl || msg.Code == tea.KeyRightCtrl {
			p.ctrlHeld = false
		}
	case tea.BlurMsg:
		p.controlHover, p.progressHover = -1, -1
		p.buttonHovered, p.ctrlHeld = false, false
		p.clearLyricHover()
		return p, a.SetMousePointer("default")
	case tea.MouseMotionMsg:
		previousControl, previousCtrl := p.controlHover, p.ctrlHeld
		p.ctrlHeld = msg.Mod.Contains(tea.ModCtrl)
		p.controlHover = p.controlAt(msg.X, msg.Y)
		p.buttonHovered = p.controlHover == controlClose
		row, onButton := p.lyricHoverAt(msg.X, msg.Y)
		lyricChanged := row != p.lyricHoverRow || onButton != p.lyricButtonHovered
		p.lyricHoverRow, p.lyricButtonHovered = row, onButton
		previousProgressHover := p.progressHover
		p.progressHover = -1
		if p.progressAt(msg.X, msg.Y) {
			p.progressHover = msg.X - p.progressBar.x
		}
		if p.progressHover >= 0 || previousProgressHover >= 0 {
			p.progressGeneration++
		}
		pointer := "default"
		if p.controlHover >= 0 || p.lyricHoverRow >= 0 ||
			p.progressHover >= 0 && !p.playbackLocked() && (p.deps.Seek != nil || p.deps.SeekChapter != nil) {
			pointer = "pointer"
		}
		cmds := []tea.Cmd{a.SetMousePointer(pointer)}
		if lyricChanged || previousControl != p.controlHover || previousCtrl != p.ctrlHeld {
			cmds = append(cmds, a.RerenderCmd(true))
		}
		if expire := p.progressHoverExpireCmd(); expire != nil {
			cmds = append(cmds, expire)
		}
		if len(cmds) == 1 {
			return p, cmds[0]
		}
		return p, tea.Batch(cmds...)
	case tea.MouseWheelMsg:
		delta := 0
		switch msg.Button {
		case tea.MouseWheelUp:
			delta = -1
		case tea.MouseWheelDown:
			delta = 1
		}
		if delta != 0 {
			p.clearLyricHover()
			return p, tea.Batch(p.scrollLyrics(delta, time.Now()), p.nextTick(), p.syncPalette())
		}
	case playbackLyricResumeMsg:
		if msg.page == p && msg.deadline.Equal(p.lyricScroll.until) {
			p.lyricScroll = playbackLyricScroll{}
			p.clearLyricHover()
		}
	case tea.MouseClickMsg:
		p.ctrlHeld = msg.Mod.Contains(tea.ModCtrl)
		if index := p.controlAt(msg.X, msg.Y); msg.Button == tea.MouseLeft && index >= 0 {
			return p.activateControl(index, a)
		}
		if msg.Button == tea.MouseLeft {
			if target, ok := p.lyricButtonTargetAt(msg.X, msg.Y); ok {
				if p.deps.SeekLyric != nil && !p.playbackLocked() && p.deps.SeekLyric(target) {
					p.lyricScroll = playbackLyricScroll{}
					return p, tea.Batch(p.nextTick(), p.syncPalette())
				}
				return p, nil
			}
		}
		if msg.Button == tea.MouseLeft && p.progressAt(msg.X, msg.Y) && !p.playbackLocked() {
			offset := msg.X - p.progressBar.x
			if start, marker := chapterbar.Target(offset, p.progressBar.width, p.progressDuration, p.progressChapters); marker {
				if p.deps.SeekChapter != nil && p.deps.SeekChapter(start) {
					return p, tea.Batch(p.nextTick(), p.syncPalette())
				}
			} else if p.deps.Seek != nil && p.deps.Seek(offset, p.progressBar.width) {
				return p, tea.Batch(p.nextTick(), p.syncPalette())
			}
		}
	case playbackProgressHoverExpiredMsg:
		if msg.page == p {
			p.expireProgressHover(msg.generation)
		}
		return p, nil
	case tea.WindowSizeMsg:
		p.buttonWidth = 0
		p.buttonHovered = false
		p.clearLyricHover()
		p.controlButtons = [controlCount]playbackControlButton{}
		p.controlHover = -1
		p.progressBar = playbackProgressRegion{y: -1}
		p.progressHover = -1
		p.progressChapters = nil
		// Kitty graphics bypass the text renderer. Queue placement after
		// the resize frame, even when playback is paused and ticks stop.
		var redraw tea.Cmd
		if configs.AppConfig.Main.PlaybackPage.ShowCover && p.cover != nil && p.cover.Available() {
			resize := &playbackCoverResizeMsg{cover: p.cover}
			p.coverResize = resize
			redraw = func() tea.Msg { return resize }
		}
		return p, tea.Batch(p.nextTick(), tea.Raw(ansi.WindowOp(16)), redraw)
	case *playbackCoverResizeMsg:
		if msg != p.coverResize {
			return p, nil
		}
		p.coverResize = nil
		msg.cover.InvalidatePlacement()
	case uv.CellSizeEvent:
		if msg.Width > 0 && msg.Height > 0 {
			p.deps.SetCellSize(msg.Width, msg.Height)
		}
	case playbackTickMsg:
		p.tickPending = false
	case playbackControlFlashMsg:
		if msg.page == p && msg.index >= 0 && msg.index < len(p.flashTokens) && msg.token == p.flashTokens[msg.index] {
			p.controlFlashes[msg.index] = false
		}
	case playbackRefreshMsg:
		if msg.page != p {
			return p, nil
		}
	}
	if p.state == nil || p.state.State() == types.Interrupted {
		return p.collapse(a)
	}
	return p, tea.Batch(p.nextTick(), p.syncPalette())
}

func (p *Page) nextTick() tea.Cmd {
	// Paused playback renders a static frame: progress, lyrics, ripples and
	// spectrum are all frozen, so self-ticking would only rebuild identical
	// content. The pause/resume state messages restart the tick on resume.
	if p.tickPending || !p.animating() {
		return nil
	}
	p.tickPending = true
	generation := p.generation
	return tea.Tick(p.refreshInterval(), func(time.Time) tea.Msg {
		return playbackTickMsg{page: p, generation: generation}
	})
}

func (p *Page) hasSpectrum() bool {
	_, ok := player.HasSpectrum(p.deps.Spectrum)
	return ok
}

func (p *Page) breathingVisible() bool {
	cfg := configs.AppConfig.Main.PlaybackPage
	width, height := p.deps.WindowSize()
	return cfg.ShowCover && cfg.EnergyBreathing && p.hasSpectrum() &&
		p.cover != nil && p.cover.Available() && p.state != nil &&
		width >= 76 && height >= 16 &&
		p.state.CurSong().PicUrl != ""
}

// animating reports whether the page has time-driven content to redraw.
// A paused player freezes progress, lyrics, spectrum and ripples, so the page
// stops self-ticking until a pause/resume message restarts it.
func (p *Page) animating() bool {
	return p.state == nil || p.state.State() != types.Paused
}

func (p *Page) refreshInterval() time.Duration {
	return configs.AppConfig.Main.FrameRate.Interval()
}

// progressHoverExpireCmd resets the preview timer after every pointer motion
// over the bar. Terminals stop reporting motion when the pointer leaves, so a
// silent expiry is the only portable way to remove a stale preview.
func (p *Page) progressHoverExpireCmd() tea.Cmd {
	if p.progressHover < 0 {
		return nil
	}
	generation := p.progressGeneration
	return tea.Tick(playbackProgressHoverTTL, func(time.Time) tea.Msg {
		return playbackProgressHoverExpiredMsg{page: p, generation: generation}
	})
}

func (p *Page) expireProgressHover(generation uint64) bool {
	if generation != p.progressGeneration || p.progressHover < 0 {
		return false
	}
	p.progressHover = -1
	p.progressGeneration++
	return true
}

func (p *Page) collapse(a *model.App) (model.Page, tea.Cmd) {
	if p.deps.OnCollapse != nil {
		p.deps.OnCollapse()
	}
	back := p.back
	if back == nil {
		back = a.MustMain()
	}
	return p.leave(a, back)
}

func (p *Page) leave(a *model.App, next model.Page) (model.Page, tea.Cmd) {
	p.generation++
	p.coverResize = nil
	p.tickPending = false
	p.cancelPalette()
	p.lyricScroll = playbackLyricScroll{}
	p.progressHover = -1
	p.progressBar = playbackProgressRegion{y: -1}
	p.progressChapters = nil
	p.controlButtons = [controlCount]playbackControlButton{}
	p.buttonWidth = 0
	p.controlHover, p.buttonHovered = -1, false
	p.clearLyricHover()
	if p.cover != nil {
		p.cover.ClearDisplayed()
	}
	a.ClearAppBackgroundExclusion()
	// Return messages to Bubble Tea instead of synchronously calling program.Send.
	// Replaying the size also refreshes a main page whose menu layout was hidden.
	return next, tea.Sequence(
		tea.ClearScreen,
		func() tea.Msg { return tea.WindowSizeMsg{Width: a.WindowWidth(), Height: a.WindowHeight()} },
		next.Msg,
		a.SetMousePointer("default"),
	)
}

func (p *Page) View(a *model.App) string {
	width, height := a.WindowWidth(), a.WindowHeight()
	p.rendering = true
	p.framePassedValid = false
	defer func() {
		p.rendering = false
		p.framePassedValid = false
	}()
	p.buttonWidth = 0
	p.controlButtons = [controlCount]playbackControlButton{}
	previousProgress := p.progressBar
	p.progressChapters = nil
	p.progressBar = playbackProgressRegion{y: -1}
	if p.state != nil && p.lyricScroll.songID != p.state.CurSong().Id {
		p.lyricScroll = playbackLyricScroll{}
	}
	if p.state != nil && p.lyricHoverSong != p.state.CurSong().Id {
		p.lyricHoverSong = p.state.CurSong().Id
		p.clearLyricHover()
	}
	if width <= 0 || height <= 0 {
		p.progressHover = -1
		if p.cover != nil {
			p.cover.HideIfVisible()
		}
		return ""
	}
	ss := style.CurrentStyleSet()
	cfg := configs.AppConfig.Main.PlaybackPage
	showLyrics := cfg.ShowLyrics && (!cfg.LyricStage || playbackHasLyricContent(p.lyrics.lyricService))
	p.frameValid = false
	p.updateVisualEffects()
	contentHeight := height
	contentWidth := min(width, 100)
	groupLeft := (width - contentWidth) / 2
	bodyEnd, bodyContentEnd, stageEnd := 0, 0, 0
	lines := make([]string, 0, height)
	countdownLine := -1
	lyricStart := -1
	controlsLine := -1
	progressLine := -1
	p.room = p.currentRoom()
	if p.room.locked {
		p.clearLyricHover()
	}
	controlBar := p.controlsView(contentWidth)
	progressRows := 0
	if cfg.ShowProgress && contentHeight >= 2 {
		progressRows = 1
	}
	footerHeight := playbackFooterHeight(controlBar != "", progressRows)
	minBody := 1
	if p.room.active && cfg.ShowPlaybackStatus {
		minBody = 2
		if cfg.ShowSongInfo {
			minBody++
		}
	}
	for progressRows > 0 && contentHeight < footerHeight+minBody {
		progressRows = 0
		footerHeight = playbackFooterHeight(controlBar != "", progressRows)
	}
	breathing := p.breathingVisible()
	coverCols, coverRows := 0, 0
	if cfg.ShowCover && p.cover != nil && p.cover.Available() && p.state != nil &&
		width >= 76 && height >= 16 && p.state.CurSong().PicUrl != "" {
		coverCols, coverRows = p.coverLayout(width, max(0, contentHeight-footerHeight), breathing)
	}
	effect := cfg.EnergyEffectStyle()
	if breathing && p.state.State() == types.Playing {
		songID := p.state.CurSong().Id
		now := time.Now()
		frame := p.spectrumFrame()
		if frame.Stereo {
			p.energy.AdvanceStereo(frame.Levels[:], frame.LevelsL[:], frame.LevelsR[:], now, songID, configs.AppConfig.Main.FrameRate.Interval())
		} else {
			p.energy.Advance(frame.Levels[:], now, songID, configs.AppConfig.Main.FrameRate.Interval())
		}
		if effect == configs.PlaybackEnergyEffectSpectrum {
			p.trail.EnsureSong(songID)
			if frame.Stereo && cfg.EnergyStereo {
				p.trail.PushStereo(frame.LevelsL[:], frame.LevelsR[:])
			} else {
				p.trail.Push(frame.Levels[:])
			}
		} else {
			p.trail.Reset()
		}
		if effect == configs.PlaybackEnergyEffectPulse {
			p.pulses.EnsureSong(songID)
			if p.energy.Onset {
				p.pulses.Spawn(p.energy.Elapsed, p.energy.OnsetStrength)
			}
		} else {
			p.pulses.Reset()
		}
	} else if breathing {
		p.energy.Last = time.Now()
		switch effect {
		case configs.PlaybackEnergyEffectSpectrum:
			p.trail.EnsureSong(p.state.CurSong().Id)
		case configs.PlaybackEnergyEffectPulse:
			p.pulses.EnsureSong(p.state.CurSong().Id)
		}
	} else {
		p.energy = playback.Energy{}
		p.trail.Reset()
		p.pulses.Reset()
	}
	if coverRows == 0 && p.cover != nil {
		p.cover.HideIfVisible()
	}
	lyricRegionWidth := contentWidth
	if coverCols > 0 {
		lyricRegionWidth -= coverCols + 4
	}
	if p.state == nil {
		if contentHeight-footerHeight > 0 {
			lines = append(lines, ss.Muted.Render("暂无播放中的歌曲"))
		}
		if controlBar != "" {
			controlsLine = len(lines)
			lines = append(lines, controlBar)
		}
		bodyEnd, bodyContentEnd, stageEnd = len(lines), len(lines), len(lines)
	} else {
		song := p.state.CurSong()
		if cfg.ShowPlaybackStatus {
			if p.room.active {
				lines = p.appendRoomStatus(lines, lyricRegionWidth, contentHeight-footerHeight)
			} else if height >= 10 {
				lines = append(lines, p.statusLine())
			}
		}
		if cfg.ShowSongInfo && contentHeight > len(lines)+footerHeight {
			if len(lines) > 0 && contentHeight > len(lines)+footerHeight+1 {
				lines = append(lines, "")
			}
			title := playbackText(song.Name)
			if title == "" {
				title = "未知歌曲"
			}
			artist := playbackText(song.ArtistName())
			if artist == "" {
				artist = "未知歌手"
			}
			album := playbackText(song.Album.Name)
			if album == "" {
				album = "未知专辑"
			}
			lines = append(lines, SongLine(title, artist, album))
		}

		remaining := max(0, contentHeight-len(lines)-footerHeight)
		if remaining >= 3 {
			lines = append(lines, "")
			remaining--
		}
		spectrumHeight := 0
		if cfg.ShowSpectrum && p.hasSpectrum() && remaining >= 3 {
			lyricReserve := 0
			if showLyrics {
				lyricReserve = 3
			}
			spectrumHeight = max(0, min(4, remaining-max(lyricReserve, coverRows-len(lines))))
			if maxHeight := configs.AppConfig.Main.Visualizer.MaxBarHeight(); maxHeight > 0 {
				spectrumHeight = min(spectrumHeight, maxHeight)
			}
		}
		lyricCount := min(15, max(7, contentHeight/3), remaining-spectrumHeight)
		if showLyrics && lyricCount > 0 {
			if lyricCount%2 == 0 {
				lyricCount--
			}
			lyricLines := p.lyricLines(lyricCount)
			lyricStart = len(lines)
			if p.lyrics.countdown != "" {
				countdownLine = len(lines) + p.lyrics.countdownRow
			}
			lines = append(lines, lyricLines...)
			remaining -= len(lyricLines)
		}
		bodyContentEnd = len(lines)
		for len(lines) < coverRows && remaining > spectrumHeight {
			lines = append(lines, "")
			remaining--
		}
		bodyEnd = len(lines)
		if spectrumHeight > 0 {
			if remaining > spectrumHeight {
				lines = append(lines, "")
				remaining--
			}
			lines = append(lines, p.spectrumLines(contentWidth, spectrumHeight)...)
			remaining -= spectrumHeight
		} else if cfg.ShowSpectrum && !p.hasSpectrum() && remaining > 0 {
			lines = append(lines, ss.Muted.Render("当前播放源不支持频谱"))
			remaining--
		}
		stageEnd = len(lines)
		if remaining > 0 && (controlBar != "" || progressRows > 0) {
			lines = append(lines, "")
		}
		if controlBar != "" {
			controlsLine = len(lines)
			lines = append(lines, controlBar)
		}
		if progressRows > 0 {
			if controlBar != "" {
				lines = append(lines, "")
			}
			progressLine = len(lines)
			lines = append(lines, p.progressLine(contentWidth))
		}
	}

	// Clip ANSI-aware so long Chinese titles and word-highlighted lyrics retain
	// their colors without wrapping into another terminal row.
	background := frameBackgroundPrefix()
	var frame strings.Builder
	grow := width*height + height*8
	if p.frameSize > grow {
		grow = p.frameSize + 64
	}
	frame.Grow(grow)
	if background != "" {
		frame.WriteString(background)
	}
	footerRows := len(lines) - stageEnd
	footerTop := height - footerRows
	// Sit just below true center: keep slightly less than half of the spare rows
	// below the stage so it clears the top without hugging the buttons.
	spareRows := max(0, footerTop-stageEnd)
	bodyGap := min(spareRows, max(1, spareRows*9/20))
	bodyTop := spareRows - bodyGap
	bodyTextOffset := max(0, (bodyEnd-bodyContentEnd)/2)
	// Lift only the room heading into available space. Lyrics, artwork and
	// the footer keep the same coordinates when entering a room.
	roomHeading := -1
	if p.state != nil && p.room.active && cfg.ShowPlaybackStatus && bodyContentEnd >= 2 {
		roomHeading = bodyTop + bodyTextOffset - 1
	}
	coverTop := bodyTop + (bodyEnd-coverRows)/2
	// Use a spare footer row without moving the buttons or the progress bar.
	hintRow, hintText, hintCenter := -1, "", 0
	if (p.controlHint != "" || p.lyricButtonHovered) && !a.HasPopup() {
		if controlsLine >= 0 {
			buttonRow := height - (len(lines) - controlsLine)
			hintRow = buttonRow - 1
			if buttonRow <= bodyTop+stageEnd && progressLine > controlsLine+1 {
				hintRow = buttonRow + 1
			}
		}
		if p.controlHint != "" {
			button := p.controlButtons[p.controlHover]
			hintText = p.controlHint
			hintCenter = (width-ansi.StringWidth(controlBar))/2 + button.x + button.width/2
		}
	}
	p.buttonY = -1
	p.lyricRows = p.lyricRows[:0]
	if lyricStart < 0 {
		p.clearLyricHover()
	}
	for row := range height {
		line := ""
		i := -1
		if row >= bodyTop && row < bodyTop+bodyEnd {
			if index := row - bodyTop - bodyTextOffset; index >= 0 && index < bodyContentEnd {
				i = index
			}
		} else if row >= bodyTop+bodyEnd && row < bodyTop+stageEnd {
			i = row - bodyTop
		} else if row >= footerTop && row < height {
			i = stageEnd + row - footerTop
		}
		if roomHeading >= 0 {
			if row == roomHeading {
				i = 0
			} else if i == 0 {
				i = -1
			}
		}
		lyricRow := -1
		lineTarget := time.Duration(-1)
		buttonWidth := 0
		if i >= 0 && i < len(lines) {
			lineWidth := contentWidth
			if i < bodyEnd && coverCols > 0 {
				lineWidth = lyricRegionWidth
			}
			if countdownLine >= 0 && i == countdownLine && lineWidth > 2*(ansi.StringWidth(p.lyrics.countdown)+1)+2 {
				lineWidth -= 2 * (ansi.StringWidth(p.lyrics.countdown) + 1)
			}
			line = playbackLineReplacer.Replace(lines[i])
			lyricRow = i - lyricStart
			if lyricStart >= 0 && lyricRow >= 0 && lyricRow < len(p.lyricTargets) && lyricRow < p.lyrics.lyricLines {
				lineTarget = p.lyricTargets[lyricRow]
			}
			buttonText := ""
			if lineTarget >= 0 && lyricRow == p.lyricHoverRow && strings.TrimSpace(ansi.Strip(line)) != "" {
				if icon := symbol.Get(symbol.Play); icon != "" {
					buttonText = " " + p.lyricPlayButtonView(icon)
					buttonWidth = ansi.StringWidth(buttonText)
					if buttonWidth >= lineWidth {
						buttonText, buttonWidth = "", 0
					}
				}
			}
			renderWidth := lineWidth - buttonWidth
			if lyricStart >= 0 && lyricRow >= 0 && (lyricRow == p.lyrics.scrollRows[0] || lyricRow == p.lyrics.scrollRows[1]) {
				line = lyric.ScrollLine(line, renderWidth, p.lyrics.scrollNowMs, p.lyrics.scrollStartMs, p.lyrics.scrollEndMs)
			} else {
				line = ansi.Truncate(line, renderWidth, "")
			}
			if buttonWidth > 0 && ansi.StringWidth(ansi.Strip(line)) == 0 {
				buttonText, buttonWidth = "", 0
			}
			line += buttonText
		}
		lineWidth := ansi.StringWidth(line)
		textCells := lineWidth - buttonWidth
		left := max(0, (width-textCells)/2)
		if (row == roomHeading || row >= bodyTop && row < bodyTop+bodyEnd) && coverCols > 0 {
			left = groupLeft + coverCols + 4 + (lyricRegionWidth-textCells)/2
		}
		lyricLeft := 0
		if coverCols > 0 {
			lyricLeft = groupLeft + coverCols + 4
		}
		prefixWidth := 0
		if countdownLine >= 0 && i == countdownLine && left-lyricLeft >= ansi.StringWidth(p.lyrics.countdown)+1 {
			prefix := p.lyrics.countdown + " "
			prefixWidth = ansi.StringWidth(prefix)
			left -= prefixWidth
			line = prefix + line
			lineWidth += prefixWidth
		}
		if lineTarget >= 0 && lyricRow >= 0 && textCells > 0 && strings.TrimSpace(ansi.Strip(line)) != "" {
			if buttonWidth > 0 && p.lyricButtonHovered && !a.HasPopup() {
				const hint = "从这句播放"
				if width-left-lineWidth > ansi.StringWidth(hint) {
					line += " " + ss.Muted.Render(hint)
					lineWidth += 1 + ansi.StringWidth(hint)
				} else if row != hintRow {
					hintText, hintCenter = hint, left+lineWidth-buttonWidth/2
				}
			}
			p.lyricRows = append(p.lyricRows, playbackLyricRow{
				row:         lyricRow,
				y:           row,
				textX:       left + prefixWidth,
				textWidth:   textCells,
				buttonX:     left + prefixWidth + textCells,
				buttonWidth: buttonWidth,
				target:      lineTarget,
			})
		}
		if i == controlsLine && controlsLine >= 0 {
			p.buttonY = row
			for j, button := range p.controlButtons {
				if button.width > 0 {
					p.controlButtons[j].x += left
				}
			}
			close := p.controlButtons[controlClose]
			p.buttonX, p.buttonWidth = close.x, close.width
		}
		if i == progressLine && progressLine >= 0 && p.progressBar.width > 0 {
			p.progressBar.x, p.progressBar.y = left, row
			song := p.state.CurSong()
			if previousProgress != p.progressBar || p.progressSongID != song.Id || p.progressDuration != song.Duration || p.progressWidth != width || p.progressHeight != height {
				p.progressHover = -1
			}
			p.progressSongID, p.progressDuration = song.Id, song.Duration
			p.progressWidth, p.progressHeight = width, height
			if song.Id != 0 && song.Duration >= time.Second && p.deps.Chapters != nil {
				p.progressChapters = p.deps.Chapters(song)
				line = chapterbar.Markers(line, p.progressBar.width, song.Duration, p.progressChapters, p.progressHover, p.playbackLocked())
			}
		}
		if row == hintRow && hintText != "" {
			start := 0
			if row >= coverTop && row < coverTop+coverRows {
				start = lyricLeft
			}
			line = ss.Muted.Render(ansi.Truncate(hintText, width-start, ""))
			lineWidth = ansi.StringWidth(line)
			left = max(start, min(hintCenter-lineWidth/2, width-lineWidth))
		}
		if breathing && row >= coverTop && row < coverTop+coverRows {
			writeSpaces(&frame, groupLeft)
			writeBackgrounded(&frame, p.breathingLine(row-coverTop, coverCols, coverRows), background)
			writeSpaces(&frame, max(0, left-groupLeft-coverCols))
		} else {
			writeSpaces(&frame, left)
		}
		writeBackgrounded(&frame, line, background)
		writeSpaces(&frame, max(0, width-left-lineWidth))
		if row+1 < height {
			frame.WriteByte('\n')
			if background != "" {
				frame.WriteString(background)
			}
		}
	}
	if background != "" {
		frame.WriteString(backgroundReset)
	}
	p.frameSize = frame.Len()
	view := frame.String()
	if p.progressBar.y < 0 || p.progressDuration < time.Second || p.progressSongID == 0 {
		p.progressHover = -1
	}
	if p.progressHover >= 0 && !a.HasPopup() {
		preview := chapterbar.Preview(p.progressBar.width, p.progressDuration, p.progressChapters, p.progressHover, p.playbackLocked(), symbol.Get(symbol.Dot))
		view = chapterbar.Overlay(view, preview, p.progressBar.x+p.progressHover, p.progressBar.y-1, width, height)
	}
	if coverCols > 0 && p.coverResize == nil {
		col, row := groupLeft+1, coverTop+1
		cols, rows := coverCols, coverRows
		if breathing {
			col, row, cols, rows = col+4, row+2, cols-8, rows-4
		}
		p.cover.ViewAt(a, col, row, cols, rows)
	}
	return view
}

// playbackFooterHeight reports the rows owned by the controls and progress
// block: controls, a blank separator and the progress line.
func playbackFooterHeight(controls bool, progressRows int) int {
	rows := 0
	if controls {
		rows++
	}
	if progressRows > 0 {
		rows += 2
	}
	return rows
}

func playbackText(text string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if r == '\n' || r == '\r' || r == '\t' {
			return ' '
		}
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, ansi.Strip(text)))
}

func playbackSeparator() string {
	return style.CurrentStyleSet().Muted.Render(" " + symbol.Get(symbol.Dot) + " ")
}

// SongLine renders the available, single-line track metadata in playback colors.
func SongLine(title, artist, album string) string {
	colors := configs.GetCurrentAppColors()
	ss := style.CurrentStyleSet()
	separator := playbackSeparator()
	line := lipgloss.NewStyle().Foreground(configs.SafeGetForegroundColor(colors.PlaybarSong, util.GetPrimaryColor())).Bold(true).Render(playbackMetadataText(symbol.Song, title))
	if artist != "" {
		line += separator + lipgloss.NewStyle().Foreground(configs.SafeGetForeground(colors.PlaybarArtist, configs.PlaybarArtistColor)).Render(playbackMetadataText(symbol.Artist, artist))
	}
	if album != "" {
		line += separator + ss.Muted.Render(playbackMetadataText(symbol.Album, album))
	}
	return line
}

func playbackMetadataText(key symbol.Key, text string) string {
	if icon := symbol.Get(key); icon != "" {
		return icon + " " + text
	}
	return text
}

// clearLyricHover forgets the current lyric row so a stale highlight or
// button cannot survive scrolling, resizing, or a song change.
func (p *Page) clearLyricHover() {
	p.lyricHoverRow = -1
	p.lyricButtonHovered = false
	p.lyricRows = p.lyricRows[:0]
}

// lyricHoverAt reports the lyric row under the pointer and whether the
// pointer is on that row's play button. Only rendered text participates, so
// padding and blank lines never reveal the affordance.
func (p *Page) lyricHoverAt(x, y int) (int, bool) {
	for _, row := range p.lyricRows {
		if row.y != y || row.target < 0 || row.textWidth <= 0 {
			continue
		}
		if row.buttonWidth > 0 && x >= row.buttonX && x < row.buttonX+row.buttonWidth {
			return row.row, true
		}
		if x >= row.textX && x < row.textX+row.textWidth {
			return row.row, false
		}
	}
	return -1, false
}

// lyricButtonTargetAt resolves a click on the play affordance of the last
// rendered frame.
func (p *Page) lyricButtonTargetAt(x, y int) (time.Duration, bool) {
	for _, row := range p.lyricRows {
		if row.y == y && row.buttonWidth > 0 && x >= row.buttonX && x < row.buttonX+row.buttonWidth {
			return row.target, true
		}
	}
	return 0, false
}

func (p *Page) lyricLines(count int) []string {
	r := p.lyrics
	r.lyricLines = count
	r.countdown = ""
	r.scrollRows = [2]int{-1, -1}
	if r.lyricService == nil {
		if configs.AppConfig.Main.PlaybackPage.LyricStage || p.hasCoverPalette() || !p.lyricScroll.until.IsZero() {
			return p.stageLyricLines(count)
		}
		return p.renderLegacyLyrics(count)
	}
	state := r.lyricService.State()
	if state.ShowTranslation || configs.AppConfig.Main.PlaybackPage.LyricStage || p.hasCoverPalette() || !p.lyricScroll.until.IsZero() {
		return p.stageLyricLinesWithState(count, state)
	}
	index, _ := playbackLyricIndex(state, p.passedTime().Milliseconds())
	yrc := state.YRCEnabled && len(state.YRCLines) > 0
	serviceIndex := state.CurrentIndex
	if yrc {
		serviceIndex = state.YRCLineIndex
	}
	// The legacy renderer reads service indices, which must also follow seeks.
	if serviceIndex != index {
		r.lyricService.UpdatePosition(p.passedTime())
	}
	if state.IsRunning && index >= 0 {
		p.setLyricScrollTiming(state, index, yrc)
		r.scrollRows[0] = (count - 1) / 2
	}
	return p.renderLegacyLyrics(count)
}

// renderLegacyLyrics adopts the shared renderer rows and their seek targets.
func (p *Page) renderLegacyLyrics(count int) []string {
	lines, targets := p.deps.RenderLyrics(count, p.passedTime().Milliseconds())
	if !p.seekVisible() {
		p.lyricTargets = p.lyricTargets[:0]
		return lines
	}
	p.resizeLyricTargets(len(targets))
	copy(p.lyricTargets, targets)
	return lines
}

// resizeLyricTargets prepares one seek target per viewport row. -1 means the
// row is not a seekable lyric line.
func (p *Page) resizeLyricTargets(count int) []time.Duration {
	if count <= 0 {
		p.lyricTargets = p.lyricTargets[:0]
		return p.lyricTargets
	}
	if cap(p.lyricTargets) < count {
		p.lyricTargets = make([]time.Duration, count)
	} else {
		p.lyricTargets = p.lyricTargets[:count]
	}
	for i := range p.lyricTargets {
		p.lyricTargets[i] = -1
	}
	return p.lyricTargets
}

func (p *Page) setLyricTarget(row int, startMs, offsetMs int64) {
	if row < 0 || row >= len(p.lyricTargets) || !p.seekVisible() {
		return
	}
	target := startMs - offsetMs
	if target < 0 {
		target = 0
	}
	p.lyricTargets[row] = time.Duration(target) * time.Millisecond
}

func (p *Page) setLyricScrollTiming(state lyric.State, index int, yrc bool) {
	r := p.lyrics
	r.scrollNowMs = p.passedTime().Milliseconds() + state.OffsetMs
	r.scrollStartMs, r.scrollEndMs = state.LineTimeRange(index, yrc, p.state.CurSong().Duration.Milliseconds()+state.OffsetMs)
}

func (p *Page) spectrumLines(width, height int) []string {
	var view string
	frame := p.spectrumFrame()
	if !configs.AppConfig.Main.Visualizer.IsSpectrogram() {
		view = p.deps.Visualizer.RenderSpectrum(frame, width, height)
	} else {
		paused := p.state != nil && p.state.State() == types.Paused
		view = p.deps.Visualizer.RenderSpectrogram(frame, width, height, time.Now(), configs.AppConfig.Main.FrameRate.Interval(), paused)
	}
	return strings.Split(strings.TrimSuffix(view, "\n"), "\n")
}

func (p *Page) progressLine(width int) string {
	song := p.state.CurSong()
	line, barWidth := p.progress.Render(width, song.Id, p.passedTime(), song.Duration, p.accentStyle(), p.deps.Visualizer.Ramp)
	p.progressBar.width = barWidth
	return line
}

// Render returns the formatted line and the width of the seekable track alone.
func (p *ProgressLine) Render(width int, songID int64, passed, duration time.Duration, accent lipgloss.Style, ramp func(int) []color.Color) (string, int) {
	passed = max(time.Duration(0), passed)
	clock := func(d time.Duration) string {
		seconds := int64(d / time.Second)
		return fmt.Sprintf("%02d:%02d", seconds/60, seconds%60)
	}
	if duration <= 0 {
		return accent.Render(clock(passed) + " / 直播"), 0
	}
	passed = min(passed, duration)
	times := clock(passed) + " / " + clock(duration)
	barWidth := width - ansi.StringWidth(times) - 1
	if barWidth < 4 {
		return accent.Render(times), 0
	}
	filled := int(float64(barWidth) * float64(passed) / float64(duration))
	cache := ProgressLine{
		mutedDots: p.mutedDots, songID: songID, duration: duration, second: int64(passed / time.Second), filled: filled,
		width: width, styleGen: style.StyleGeneration(), accent: playback.RGBA(accent.GetForeground()),
	}
	if p.valid && p.songID == cache.songID && p.duration == cache.duration &&
		p.second == cache.second && p.filled == cache.filled && p.width == cache.width &&
		p.styleGen == cache.styleGen && p.accent == cache.accent {
		return p.text, barWidth
	}
	options := configs.AppConfig.Theme.Progress.ToModel()
	bar := model.Progress(&options, barWidth, filled, ramp(barWidth))
	if p.mutedDots && strings.ContainsAny(bar, "·•") {
		bar = muteProgressDots(bar)
	}
	cache.text = bar + " " + accent.Render(times)
	cache.valid = true
	*p = cache
	return cache.text, barWidth
}

// Group adjacent track dots so a long empty bar needs only one color span.
func muteProgressDots(bar string) string {
	ss := style.CurrentStyleSet()
	dot := symbol.Get(symbol.Dot)
	var out strings.Builder
	out.Grow(len(bar))
	for {
		start := strings.IndexAny(bar, "·•")
		if start < 0 {
			out.WriteString(bar)
			return out.String()
		}
		out.WriteString(bar[:start])
		track := bar[start:]
		bar = strings.TrimLeft(track, "·•")
		dots := strings.ReplaceAll(track[:len(track)-len(bar)], "·", dot)
		out.WriteString(ss.Muted.Render(dots))
		// A custom edge glyph can follow the dots in the same empty-track span.
		if end := strings.IndexAny(bar, "·•\x1b"); end > 0 {
			out.WriteString(ss.ProgressEmpty.Render(bar[:end]))
			bar = bar[end:]
		}
	}
}
