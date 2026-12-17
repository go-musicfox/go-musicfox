package ui

import (
	"fmt"
	"image/color"
	"math"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/anhoder/foxful-cli/model"
	"github.com/anhoder/foxful-cli/style"
	"github.com/anhoder/foxful-cli/util"
	"github.com/charmbracelet/x/ansi"
	"github.com/mattn/go-runewidth"

	"github.com/go-musicfox/go-musicfox/internal/configs"
	"github.com/go-musicfox/go-musicfox/internal/structs"
	"github.com/go-musicfox/go-musicfox/internal/symbol"
	"github.com/go-musicfox/go-musicfox/internal/ui/chapterbar"
)

const progressHoverTTL = 2 * time.Second

// progressHoverExpiredMsg clears a preview whose pointer left the terminal
// without a final motion event.
type progressHoverExpiredMsg struct{ generation uint64 }

// ProgressRenderer is a dedicated UI component for rendering the playback progress bar.
type ProgressRenderer struct {
	netease *Netease
	state   playerRendererState

	progressLastWidth float64
	progressRamp      []color.Color
	progressRampGen   uint64

	cachedView      string
	cachedBar       string
	cachedTail      string
	cachedLines     int
	cachedPassedSec int // rounded to seconds
	cachedDuration  int // total seconds
	cachedWidth     int
	cachedStyleGen  uint64
	cachedSymbolGen uint64
	cachedSong      int64
	cachedEpisode   int64
	cachedLocked    bool

	rendered         bool
	renderedSong     int64
	renderedEpisode  int64
	renderedDuration time.Duration
	renderedWidth    int
	renderedHeight   int
	hoveredOffset    int
	hoverGeneration  uint64
}

// NewProgressRenderer creates a new progress bar renderer component.
func NewProgressRenderer(netease *Netease, state playerRendererState) *ProgressRenderer {
	return &ProgressRenderer{
		netease:       netease,
		state:         state,
		hoveredOffset: -1,
	}
}

// Update handles UI messages.
func (r *ProgressRenderer) Update(msg tea.Msg, a *model.App) {}

func (r *ProgressRenderer) getRenderMode() progressRenderMode {
	if configs.AppConfig.Theme.Progress.RenderMode != "" {
		switch configs.AppConfig.Theme.Progress.RenderMode {
		case "smooth":
			return progressRenderModeSmooth
		case "wave":
			return progressRenderModeWave
		case "glow":
			return progressRenderModeGlow
		}
	}

	return progressRenderModeSmooth
}

// View renders the progress bar component.
func (r *ProgressRenderer) View(a *model.App, main *model.Main) (view string, lines int) {
	song := r.state.CurSong()
	width := max(0, a.WindowWidth()-ProgressTimeDisplayWidth)
	height := main.EffectiveWindowHeight(a)
	if !r.sameGeometry(song, width, height) {
		r.hoveredOffset = -1
	}
	r.rendered = true
	r.renderedSong, r.renderedEpisode = song.Id, song.DjRadioEpisodeId
	r.renderedDuration, r.renderedWidth, r.renderedHeight = song.Duration, width, height
	allDuration := int(song.Duration.Seconds())
	if allDuration <= 0 {
		r.progressRamp = nil
		return "", 1
	}

	passedDuration := int(r.state.PassedTime().Seconds())
	displayDuration := passedDuration
	if displayDuration > allDuration {
		displayDuration = allDuration
	}

	var progressPct int
	if passedDuration > allDuration {
		progressPct = 100
	} else {
		progressPct = passedDuration * 100 / allDuration
	}
	progress := float64(progressPct) / 100.0

	// Output caching: skip rebuild when progress has not ticked to the next second.
	// styleGen guards against replaying stale-colored output after a theme switch.
	styleGen := style.StyleGeneration()
	locked := r.netease.localPlaybackLocked()
	if passedDuration == r.cachedPassedSec && allDuration == r.cachedDuration &&
		song.Id == r.cachedSong && song.DjRadioEpisodeId == r.cachedEpisode &&
		width == r.cachedWidth && styleGen == r.cachedStyleGen && r.cachedSymbolGen == symbol.Generation() && locked == r.cachedLocked {
		return r.chapterView(a, main, song, locked), r.cachedLines
	}

	fullSize := int(math.Round(float64(width) * progress))

	progressOptions := configs.AppConfig.Theme.Progress.ToModel()
	mode := r.getRenderMode()
	animationTime := r.state.PassedTime().Seconds()

	var progressView string
	switch {
	case locked:
		if width != len(r.progressRamp) || styleGen != r.progressRampGen || !r.cachedLocked {
			if cap(r.progressRamp) < width {
				r.progressRamp = make([]color.Color, width)
			} else {
				r.progressRamp = r.progressRamp[:width]
			}
			for i := range r.progressRamp {
				r.progressRamp[i] = style.CurrentStyleSet().Muted.GetForeground()
			}
			r.progressRampGen = styleGen
		}
		progressView = model.Progress(&progressOptions, width, fullSize, r.progressRamp)
	case mode == progressRenderModeWave || mode == progressRenderModeGlow:
		ramp := progressRampForMode(width, fullSize, animationTime, mode)
		progressView = model.Progress(&progressOptions, width, fullSize, ramp)
	default:
		if float64(width) != r.progressLastWidth || styleGen != r.progressRampGen || len(r.progressRamp) == 0 || r.cachedLocked {
			ramp := progressSmoothRamp(width)
			if ramp == nil {
				// No theme progress colors: keep the legacy random ramp.
				start, end := model.GetProgressColor()
				ramp = util.MakeRamp(start, end, float64(width))
			}
			r.progressRamp = ramp
			r.progressLastWidth = float64(width)
			r.progressRampGen = styleGen
		}
		progressView = model.Progress(&progressOptions, width, fullSize, r.progressRamp)
	}

	var times string
	if allDuration/60 >= ProgressLongDurationThreshold {
		times = fmt.Sprintf("%03d:%02d/%03d:%02d", displayDuration/60, displayDuration%60, allDuration/60, allDuration%60)
	} else {
		times = fmt.Sprintf("%02d:%02d/%02d:%02d", displayDuration/60, displayDuration%60, allDuration/60, allDuration%60)
	}
	// Paint the time text glyphs and every filler cell with the app background
	// resolved from the SAME (global) StyleSet that model.Progress uses for the
	// bar cells; mixing an app-scoped StyleSet here would leave the separator and
	// trailing fill transparent whenever the two stylesets diverge.
	appBg := style.CurrentStyleSet().AppBackground
	timesBg := configs.ResolveBackground(nil)
	timeColor := configs.SafeGetForegroundColor(configs.GetCurrentAppColors().PlaybarTime, util.GetPrimaryColor())
	var styledTimes string
	if timesBg != nil {
		styledTimes = util.SetFgBgStyle(times, timeColor, timesBg)
	} else {
		styledTimes = util.SetFgStyle(times, timeColor)
	}

	view = progressView + appBg.Render(" ") + styledTimes
	if allDuration/60 < ProgressLongDurationThreshold {
		view += appBg.Render(" ")
	}
	viewWidth := runewidth.StringWidth(stripAnsiCodes(view))
	windowWidth := r.netease.WindowWidth()
	remainingWidth := windowWidth - viewWidth
	if remainingWidth > 0 {
		view += appBg.Render(strings.Repeat(" ", remainingWidth))
	}
	r.cachedBar = progressView
	r.cachedTail = view[len(progressView):]
	view = ansi.Truncate(view, max(0, a.WindowWidth()), "")

	// Store output cache
	r.cachedView = view
	r.cachedLines = 1
	r.cachedPassedSec = passedDuration
	r.cachedDuration = allDuration
	r.cachedWidth = width
	r.cachedStyleGen = styleGen
	r.cachedSymbolGen = symbol.Generation()
	r.cachedLocked = locked
	r.cachedSong = song.Id
	r.cachedEpisode = song.DjRadioEpisodeId

	return r.chapterView(a, main, song, locked), r.cachedLines
}

func (r *ProgressRenderer) sameGeometry(song structs.Song, width, height int) bool {
	return r.rendered && r.renderedSong == song.Id && r.renderedEpisode == song.DjRadioEpisodeId &&
		r.renderedDuration == song.Duration && r.renderedWidth == width && r.renderedHeight == height
}

func (r *ProgressRenderer) validGeometry(a *model.App, main *model.Main) bool {
	return r != nil && a.CurPage() == main && !a.HasPopup() && a.WindowWidth() > 0 &&
		main.EffectiveWindowHeight(a) > 0 && r.sameGeometry(r.state.CurSong(),
		max(0, a.WindowWidth()-ProgressTimeDisplayWidth), main.EffectiveWindowHeight(a))
}

func (r *ProgressRenderer) hoverOffset(a *model.App, main *model.Main) int {
	if !r.validGeometry(a, main) {
		return -1
	}
	return r.hoveredOffset
}

// updateHover keeps preview movement independent of the playback tick and base cache.
func (r *ProgressRenderer) updateHover(x, y int, a *model.App, main *model.Main) bool {
	if r == nil {
		return false
	}
	offset := -1
	if r.validGeometry(a, main) && r.renderedDuration >= time.Second &&
		x >= 0 && x < r.renderedWidth && y == r.renderedHeight-1 {
		offset = x
	}
	if offset >= 0 || r.hoveredOffset >= 0 {
		r.hoverGeneration++
	}
	if offset == r.hoveredOffset {
		return false
	}
	r.hoveredOffset = offset
	return true
}

// hoverExpireCmd schedules clearing of the preview unless another motion
// arrives first. Terminals stop reporting motion when the pointer leaves, so
// without this a preview can remain visible indefinitely.
func (r *ProgressRenderer) hoverExpireCmd() tea.Cmd {
	if r == nil || r.hoveredOffset < 0 {
		return nil
	}
	generation := r.hoverGeneration
	return tea.Tick(progressHoverTTL, func(time.Time) tea.Msg {
		return progressHoverExpiredMsg{generation: generation}
	})
}

func (r *ProgressRenderer) expireHover(generation uint64) bool {
	if r == nil || generation != r.hoverGeneration || r.hoveredOffset < 0 {
		return false
	}
	r.hoveredOffset = -1
	r.hoverGeneration++
	return true
}

func (r *ProgressRenderer) chapterView(a *model.App, main *model.Main, song structs.Song, locked bool) string {
	chapters := r.netease.progressChapters(song)
	if len(chapters) == 0 || r.cachedWidth <= 0 {
		return r.cachedView
	}
	return ansi.Truncate(chapterbar.Markers(r.cachedBar, r.cachedWidth, song.Duration, chapters, r.hoverOffset(a, main), locked)+r.cachedTail, max(0, a.WindowWidth()), "")
}

// Overlay paints the preview after the app background and outside component flow.
func (r *ProgressRenderer) Overlay(view string, a *model.App, main *model.Main) string {
	offset := r.hoverOffset(a, main)
	if offset < 0 {
		return view
	}
	song := r.state.CurSong()
	preview := chapterbar.Preview(r.renderedWidth, song.Duration, r.netease.progressChapters(song), offset, r.netease.localPlaybackLocked(), "·")
	return chapterbar.Overlay(view, preview, offset, r.renderedHeight-2, a.WindowWidth(), a.WindowHeight())
}
