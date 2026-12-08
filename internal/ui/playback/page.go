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
	"github.com/anhoder/foxful-cli/symbol"
	"github.com/anhoder/foxful-cli/util"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/go-musicfox/go-musicfox/internal/configs"
	"github.com/go-musicfox/go-musicfox/internal/keybindings"
	"github.com/go-musicfox/go-musicfox/internal/lyric"
	playback "github.com/go-musicfox/go-musicfox/internal/playback"
	"github.com/go-musicfox/go-musicfox/internal/player"
	"github.com/go-musicfox/go-musicfox/internal/structs"
	"github.com/go-musicfox/go-musicfox/internal/types"
)

const PageType model.PageType = "playback"

var playbackLineReplacer = strings.NewReplacer("\n", " ", "\r", " ", "\t", " ")

type playbackRefreshMsg struct{ page *Page }
type playbackTickMsg struct {
	page       *Page
	generation uint64
}

// Page displays live player state independently of the menu layout.
type Page struct {
	back           model.Page
	state          State
	lyrics         *lyricRenderState
	cover          Cover
	tickPending    bool
	generation     uint64
	deps           Dependencies
	buttonFocused  bool
	buttonHovered  bool
	buttonX        int
	buttonY        int
	buttonWidth    int
	palette        playbackPalette
	energy         playback.Energy
	frame          player.SpectrumFrame
	frameValid     bool
	controlButtons [4]playbackControlButton
	controlKeys    map[string]keybindings.OperateType
	controlFocus   int
	controlHover   int
	lyricScroll    playbackLyricScroll

	// Per-frame memoization: PassedTime crosses cgo on the osx engine and is
	// read several times per render.
	framePassed      time.Duration
	framePassedValid bool
	rendering        bool
	frameSize        int
	progress         playbackProgressCache
}

// playbackProgressCache keeps the rendered progress bar until its visible
// inputs change; rebuilding the gradient bar every frame is pure waste.
type playbackProgressCache struct {
	text     string
	songID   int64
	second   int64
	filled   int
	width    int
	styleGen uint64
	accent   color.RGBA
	valid    bool
}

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
	RenderLyrics   func(count int, passedMs int64) []string
	Control        func(keybindings.OperateType)
	PlaybackLocked func() bool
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
}

func New(deps Dependencies, back model.Page) *Page {
	return &Page{
		back:         back,
		state:        deps.State,
		lyrics:       &lyricRenderState{lyricService: deps.Lyrics},
		cover:        deps.Cover,
		deps:         deps,
		controlFocus: 3,
		controlHover: -1,
	}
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

func (*Page) IgnoreQuitKeyMsg(msg tea.KeyMsg) bool {
	return msg.String() == "q" || msg.String() == "Q"
}

func (p *Page) Update(msg tea.Msg, a *model.App) (model.Page, tea.Cmd) {
	switch msg := msg.(type) {
	case playbackPaletteMsg:
		p.applyPalette(msg)
	case tea.KeyPressMsg:
		key := msg.String()
		if key != "esc" && key != "q" && key != "Q" && key != "ctrl+c" && p.controlKey(msg) {
			return p, tea.Batch(p.nextTick(), p.syncPalette())
		}
		switch msg.String() {
		case "ctrl+c":
			return p, tea.Quit
		case "esc", "q", "Q":
			return p.collapse(a)
		case "tab", "shift+tab":
			if p.buttonFocused {
				delta := 1
				if msg.String() == "shift+tab" {
					delta = 3
				}
				for range 4 {
					p.controlFocus = (p.controlFocus + delta) % 4
					if p.controlButtons[p.controlFocus].width > 0 {
						break
					}
				}
			}
			p.buttonFocused = true
		case "enter":
			if p.buttonFocused {
				return p.activateControl(p.controlFocus, a)
			}
		}
	case tea.MouseMotionMsg:
		p.controlHover = p.controlAt(msg.X, msg.Y)
		p.buttonHovered = p.controlHover == 3
		pointer := "default"
		if p.controlHover >= 0 {
			pointer = "pointer"
		}
		return p, a.SetMousePointer(pointer)
	case tea.MouseWheelMsg:
		delta := 0
		switch msg.Button {
		case tea.MouseWheelUp:
			delta = -1
		case tea.MouseWheelDown:
			delta = 1
		}
		if delta != 0 {
			return p, tea.Batch(p.scrollLyrics(delta, time.Now()), p.nextTick(), p.syncPalette())
		}
	case playbackLyricResumeMsg:
		if msg.page == p && msg.deadline.Equal(p.lyricScroll.until) {
			p.lyricScroll = playbackLyricScroll{}
		}
	case tea.MouseClickMsg:
		if index := p.controlAt(msg.X, msg.Y); msg.Button == tea.MouseLeft && index >= 0 {
			return p.activateControl(index, a)
		}
	case tea.WindowSizeMsg:
		p.buttonWidth = 0
		p.buttonHovered = false
		p.controlButtons = [4]playbackControlButton{}
		p.controlHover = -1
		return p, tea.Batch(p.nextTick(), tea.Raw(ansi.WindowOp(16)))
	case uv.CellSizeEvent:
		if msg.Width > 0 && msg.Height > 0 {
			p.deps.SetCellSize(msg.Width, msg.Height)
		}
	case playbackTickMsg:
		if msg.page != p || msg.generation != p.generation {
			return p, nil
		}
		p.tickPending = false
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

func (p *Page) breathingVisible() bool {
	cfg := configs.AppConfig.Main.PlaybackPage
	width, height := p.deps.WindowSize()
	return cfg.ShowCover && cfg.EnergyBreathing && p.deps.Spectrum != nil &&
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

func (p *Page) collapse(a *model.App) (model.Page, tea.Cmd) {
	p.generation++
	p.tickPending = false
	p.cancelPalette()
	p.lyricScroll = playbackLyricScroll{}
	if p.deps.OnCollapse != nil {
		p.deps.OnCollapse()
	}
	if p.cover != nil {
		p.cover.ClearDisplayed()
	}
	back := p.back
	if back == nil {
		back = a.MustMain()
	}
	// Return messages to Bubble Tea instead of synchronously calling program.Send.
	// Replaying the size also refreshes a main page whose menu layout was hidden.
	return back, tea.Sequence(
		tea.ClearScreen,
		func() tea.Msg { return tea.WindowSizeMsg{Width: a.WindowWidth(), Height: a.WindowHeight()} },
		func() tea.Msg { return back.Msg() },
		a.SetMousePointer("default"),
	)
}

func (p *Page) buttonHit(x, y int) bool {
	return p.buttonWidth > 0 && y == p.buttonY && x >= p.buttonX && x < p.buttonX+p.buttonWidth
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
	p.controlButtons = [4]playbackControlButton{}
	if p.state != nil && p.lyricScroll.songID != p.state.CurSong().Id {
		p.lyricScroll = playbackLyricScroll{}
	}
	if width <= 0 || height <= 0 {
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
	contentHeight := max(0, height-1) // The collapse control remains reachable at every size.
	contentWidth := min(width, 100)
	coverCols, coverRows := 0, 0
	if cfg.ShowCover && p.cover != nil && p.cover.Available() && p.state != nil &&
		width >= 76 && height >= 16 && p.state.CurSong().PicUrl != "" {
		coverCols, coverRows = p.coverLayout(width, contentHeight, p.breathingVisible())
	}
	breathing := p.breathingVisible()
	if breathing && p.state.State() == types.Playing {
		frame := p.spectrumFrame()
		p.energy.Advance(frame.Levels[:], time.Now(), p.state.CurSong().Id, configs.AppConfig.Main.FrameRate.Interval())
	} else if breathing {
		p.energy.Last = time.Now()
	} else {
		p.energy = playback.Energy{}
	}
	if coverRows == 0 && p.cover != nil {
		p.cover.HideIfVisible()
	}
	bodyEnd, bodyContentEnd, stageEnd := 0, 0, 0
	lines := make([]string, 0, height)
	countdownLine := -1
	if p.state == nil {
		lines = append(lines, ss.Muted.Render("暂无播放中的歌曲"))
		bodyEnd, bodyContentEnd, stageEnd = len(lines), len(lines), len(lines)
	} else {
		song := p.state.CurSong()
		colors := configs.GetCurrentAppColors()
		if cfg.ShowPlaybackStatus && height >= 10 {
			lines = append(lines, p.statusLine(), "")
		}
		if cfg.ShowSongInfo && contentHeight > 0 {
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
			separator := " "
			if dot := symbol.Get(symbol.Dot); dot != "" {
				separator = ss.Muted.Render(" " + dot + " ")
			}
			lines = append(lines,
				lipgloss.NewStyle().Foreground(configs.SafeGetForegroundColor(colors.PlaybarSong, util.GetPrimaryColor())).Bold(true).Render(playbackMetadataText(symbol.Song, title))+separator+
					lipgloss.NewStyle().Foreground(configs.SafeGetForeground(colors.PlaybarArtist, configs.PlaybarArtistColor)).Render(playbackMetadataText(symbol.Artist, artist))+separator+
					ss.Muted.Render(playbackMetadataText(symbol.Album, album)))
		}

		progressRows := 0
		if cfg.ShowProgress && contentHeight >= 2 {
			progressRows = 1
		}
		remaining := max(0, contentHeight-len(lines)-progressRows)
		if remaining >= 3 {
			lines = append(lines, "")
			remaining--
		}
		spectrumHeight := 0
		if cfg.ShowSpectrum && p.deps.Spectrum != nil && remaining >= 3 {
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
		} else if cfg.ShowSpectrum && p.deps.Spectrum == nil && remaining > 0 {
			lines = append(lines, ss.Muted.Render("当前播放源不支持频谱"))
			remaining--
		}
		stageEnd = len(lines)
		if remaining > 0 && progressRows > 0 {
			lines = append(lines, "")
		}
		if progressRows > 0 {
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
	groupLeft := (width - contentWidth) / 2
	textWidth := contentWidth
	if coverCols > 0 {
		textWidth -= coverCols + 4
	}
	footerRows := len(lines) - stageEnd
	footerTop := height - 1 - footerRows
	bodyTop := max(0, (footerTop-stageEnd)/2)
	bodyTextOffset := max(0, (bodyEnd-bodyContentEnd)/2)
	coverTop := bodyTop + (bodyEnd-coverRows)/2
	p.buttonY = height - 1
	button := p.controlsView(width)
	controlsWidth := ansi.StringWidth(button)
	controlsX := (width - controlsWidth) / 2
	for row := range height {
		line := ""
		i := -1
		if row >= bodyTop && row < bodyTop+bodyEnd {
			if index := row - bodyTop - bodyTextOffset; index >= 0 && index < bodyContentEnd {
				i = index
			}
		} else if row >= bodyTop+bodyEnd && row < bodyTop+stageEnd {
			i = row - bodyTop
		} else if row >= footerTop && row < height-1 {
			i = stageEnd + row - footerTop
		}
		if i >= 0 && i < len(lines) {
			lineWidth := contentWidth
			if i < bodyEnd && coverCols > 0 {
				lineWidth = textWidth
			}
			if countdownLine >= 0 && i == countdownLine && lineWidth > 2*(ansi.StringWidth(p.lyrics.countdown)+1)+2 {
				lineWidth -= 2 * (ansi.StringWidth(p.lyrics.countdown) + 1)
			}
			line = ansi.Truncate(playbackLineReplacer.Replace(lines[i]), lineWidth, "")
		}
		lineWidth := ansi.StringWidth(line)
		left := max(0, (width-lineWidth)/2)
		if row >= bodyTop && row < bodyTop+bodyEnd && coverCols > 0 {
			left = groupLeft + coverCols + 4 + (textWidth-lineWidth)/2
		}
		lyricLeft := 0
		if coverCols > 0 {
			lyricLeft = groupLeft + coverCols + 4
		}
		if countdownLine >= 0 && i == countdownLine && left-lyricLeft >= ansi.StringWidth(p.lyrics.countdown)+1 {
			prefix := p.lyrics.countdown + " "
			prefixWidth := ansi.StringWidth(prefix)
			left -= prefixWidth
			line = prefix + line
			lineWidth += prefixWidth
		}
		if row == p.buttonY {
			line, left = button, controlsX
			lineWidth = controlsWidth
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
	if coverCols > 0 {
		col, row := groupLeft+1, coverTop+1
		cols, rows := coverCols, coverRows
		if breathing {
			col, row, cols, rows = col+4, row+2, cols-8, rows-4
		}
		p.cover.ViewAt(a, col, row, cols, rows)
	}
	return view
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

func playbackMetadataText(key symbol.Key, text string) string {
	if icon := symbol.Get(key); icon != "" {
		return icon + " " + text
	}
	return text
}

func (p *Page) lyricLines(count int) []string {
	p.lyrics.lyricLines = count
	p.lyrics.countdown = ""
	if p.lyrics.lyricService != nil && p.lyrics.lyricService.State().ShowTranslation {
		return p.stageLyricLines(count)
	}
	if configs.AppConfig.Main.PlaybackPage.LyricStage || p.hasCoverPalette() || !p.lyricScroll.until.IsZero() {
		return p.stageLyricLines(count)
	}
	return p.deps.RenderLyrics(count, p.passedTime().Milliseconds())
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
	passed := max(time.Duration(0), p.passedTime())
	song := p.state.CurSong()
	duration := song.Duration
	clock := func(d time.Duration) string {
		seconds := int64(d / time.Second)
		return fmt.Sprintf("%02d:%02d", seconds/60, seconds%60)
	}
	if duration <= 0 {
		return p.accentStyle().Render(clock(passed) + " / 直播")
	}
	passed = min(passed, duration)
	times := clock(passed) + " / " + clock(duration)
	barWidth := width - ansi.StringWidth(times) - 1
	if barWidth < 4 {
		return p.accentStyle().Render(times)
	}
	filled := int(float64(barWidth) * float64(passed) / float64(duration))
	cache := playbackProgressCache{
		songID: song.Id, second: int64(passed / time.Second), filled: filled,
		width: width, styleGen: style.StyleGeneration(), accent: playback.RGBA(p.accentColor()),
	}
	if p.progress.valid && p.progress.songID == cache.songID && p.progress.second == cache.second &&
		p.progress.filled == cache.filled && p.progress.width == cache.width &&
		p.progress.styleGen == cache.styleGen && p.progress.accent == cache.accent {
		return p.progress.text
	}
	options := configs.AppConfig.Theme.Progress.ToModel()
	cache.text = model.Progress(&options, barWidth, filled, p.deps.Visualizer.Ramp(barWidth)) + " " + p.accentStyle().Render(times)
	cache.valid = true
	p.progress = cache
	return cache.text
}
