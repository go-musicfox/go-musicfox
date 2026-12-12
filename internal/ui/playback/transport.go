package playback

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/anhoder/foxful-cli/model"
	"github.com/anhoder/foxful-cli/style"
	"github.com/charmbracelet/x/ansi"

	"github.com/go-musicfox/go-musicfox/internal/configs"
	"github.com/go-musicfox/go-musicfox/internal/keybindings"
	"github.com/go-musicfox/go-musicfox/internal/symbol"
	"github.com/go-musicfox/go-musicfox/internal/types"
)

type playbackControlButton struct{ x, width int }

const controlButtonGap = 5

const (
	controlLike = iota
	controlPrevious
	controlSeekBackward
	controlToggle
	controlSeekForward
	controlNext
	controlClose
)

func (p *Page) controlKey(msg tea.KeyPressMsg) (bool, tea.Cmd) {
	if p.controlKeys == nil {
		p.controlKeys = keybindings.BuildKeyToOperateTypeMap(configs.EffectiveKeybindings)
	}
	op, ok := p.controlKeys[msg.String()]
	if !ok {
		return false, nil
	}
	switch op {
	case keybindings.OpLikePlayingSong:
		if !p.likeVisible() {
			return true, nil
		}
		return true, p.toggleLike()
	case keybindings.OpPlayOrToggle, keybindings.OpToggle,
		keybindings.OpPrevious, keybindings.OpNext,
		keybindings.OpSeekBackward5s, keybindings.OpSeekBackward1s, keybindings.OpSeekBackward10s,
		keybindings.OpSeekForward5s, keybindings.OpSeekForward10s,
		keybindings.OpVolumeDown, keybindings.OpVolumeUp, keybindings.OpSwitchPlayMode:
		p.performPlaybackControl(op)
		return true, nil
	}
	return false, nil
}

// flashControl gives every business operation the same transient feedback.
func (p *Page) flashControl(index int) tea.Cmd {
	if index < 0 || index >= len(p.controlButtons) {
		return nil
	}
	p.controlFlashes[index] = true
	p.flashTokens[index]++
	token := p.flashTokens[index]
	return tea.Tick(playbackControlFlashDuration, func(time.Time) tea.Msg {
		return playbackControlFlashMsg{page: p, index: index, token: token}
	})
}

func (p *Page) syncControlActivity() tea.Cmd {
	sequence := p.activitySeen
	if p.deps.Activity != nil {
		sequence = p.deps.Activity.Snapshot()
	}
	var cmds []tea.Cmd
	if p.state != nil {
		state, song := p.state.State(), p.state.CurSong().Id
		if song == p.observedSong && state != p.observedState &&
			(state == types.Playing || state == types.Paused) && sequence[controlToggle] == p.activitySeen[controlToggle] {
			// Backends can receive controls outside the application's methods.
			cmds = append(cmds, p.flashControl(controlToggle))
		}
		p.observedState, p.observedSong = state, song
	}
	for index, count := range sequence {
		if count != p.activitySeen[index] {
			cmds = append(cmds, p.flashControl(index))
		}
	}
	p.activitySeen = sequence
	return tea.Batch(cmds...)
}

func (p *Page) performPlaybackControl(op keybindings.OperateType) {
	if p.deps.Control != nil {
		p.deps.Control(op)
	}
}

func (p *Page) activateControl(index int, a *model.App) (model.Page, tea.Cmd) {
	switch index {
	case controlClose:
		return p.collapse(a)
	case controlLike:
		return p, tea.Batch(p.nextTick(), p.syncPalette(), p.toggleLike())
	}
	var op keybindings.OperateType
	switch index {
	case controlSeekBackward, controlSeekForward:
		if !p.seekVisible() {
			return p, nil
		}
	}
	switch index {
	case controlSeekBackward:
		op = keybindings.OpSeekBackward5s
		if p.shiftHeld {
			op = keybindings.OpSeekBackward10s
		}
	case controlPrevious:
		op = keybindings.OpPrevious
	case controlToggle:
		op = keybindings.OpToggle
	case controlSeekForward:
		op = keybindings.OpSeekForward5s
		if p.shiftHeld {
			op = keybindings.OpSeekForward10s
		}
	case controlNext:
		op = keybindings.OpNext
	default:
		return p, nil
	}
	p.performPlaybackControl(op)
	return p, tea.Batch(p.nextTick(), p.syncPalette())
}

// toggleLike runs the host's like request and refreshes the page afterwards, so
// a paused page still repaints its heart once the request settles.
func (p *Page) toggleLike() tea.Cmd {
	if !p.likeVisible() {
		return nil
	}
	song := p.state.CurSong()
	if song.Id <= 0 {
		return nil
	}
	request := p.deps.ToggleLike(song.Id)
	return func() tea.Msg {
		if request != nil {
			request()
		}
		return playbackRefreshMsg{page: p}
	}
}

// likeVisible reports whether the current song can be favorited by this page.
func (p *Page) likeVisible() bool {
	return p.state != nil && p.state.CurSong().CanLike() &&
		p.deps.Liked != nil && p.deps.ToggleLike != nil
}

func (p *Page) liked() bool {
	if !p.likeVisible() {
		return false
	}
	return p.deps.Liked(p.state.CurSong().Id)
}

func (p *Page) controlAt(x, y int) int {
	if y != p.buttonY {
		return -1
	}
	for i, b := range p.controlButtons {
		if b.width > 0 && x >= b.x && x < b.x+b.width {
			return i
		}
	}
	return -1
}

func (p *Page) playbackLocked() bool {
	return p.deps.PlaybackLocked != nil && p.deps.PlaybackLocked()
}

// seekVisible reports whether the current song has a seekable timeline. Live
// streams and songs without a known duration have no target to move to.
func (p *Page) seekVisible() bool {
	if p.state == nil {
		return false
	}
	song := p.state.CurSong()
	return song.Id != 0 && song.Duration >= time.Second
}

func (p *Page) progressAt(x, y int) bool {
	b := p.progressBar
	if p.state == nil || !configs.AppConfig.Main.PlaybackPage.ShowProgress || b.width <= 0 || b.y < 0 || y != b.y || x < b.x || x >= b.x+b.width {
		return false
	}
	if p.deps.WindowSize != nil {
		if width, height := p.deps.WindowSize(); width != p.progressWidth || height != p.progressHeight {
			return false
		}
	}
	song := p.state.CurSong()
	return song.Id != 0 && song.Id == p.progressSongID && song.Duration >= time.Second && song.Duration == p.progressDuration
}

func (p *Page) controlsView(width int) string {
	p.controlButtons = [7]playbackControlButton{}
	icons := [7]symbol.Key{symbol.Favorite, symbol.Previous, symbol.SeekBackward, symbol.Pause, symbol.SeekForward, symbol.Next, symbol.Close}
	if p.state != nil && p.state.State() != types.Playing {
		icons[controlToggle] = symbol.Play
	}
	if p.shiftHeld {
		icons[controlSeekBackward] = symbol.SeekBackwardLong
		icons[controlSeekForward] = symbol.SeekForwardLong
	}
	liked := p.liked()
	buttons := [7]string{}
	for i, key := range icons {
		if i == controlLike && !p.likeVisible() {
			continue
		}
		if (i == controlSeekBackward || i == controlSeekForward) && !p.seekVisible() {
			continue
		}
		label := symbol.Get(key)
		if label == "" {
			continue
		}
		highlight := p.controlHover == i || p.controlFlashes[i]
		switch {
		case i == controlLike:
			buttons[i] = likeButton(label, liked, p.buttonFocused && p.controlFocus == i, highlight)
		case highlight:
			buttons[i] = themeButtonHoverView(label, i == controlClose)
		default:
			buttons[i] = pageButton(label, p.buttonFocused && p.controlFocus == i)
		}
		if i != controlLike && i != controlClose && p.deps.PlaybackLocked != nil && p.deps.PlaybackLocked() {
			buttons[i] = style.CurrentStyleSet().Muted.Render(label)
		}
	}
	text := joinControlIcons(buttons)
	if ansi.StringWidth(text) > width {
		p.controlFocus = controlClose
		text = ansi.Truncate(buttons[controlClose], width, "")
		p.buttonWidth = ansi.StringWidth(text)
		p.buttonX = (width - p.buttonWidth) / 2
		p.controlButtons[controlClose] = playbackControlButton{p.buttonX, p.buttonWidth}
		return text
	}
	start := (width - ansi.StringWidth(text)) / 2
	for i, button := range buttons {
		if button == "" {
			continue
		}
		p.controlButtons[i] = playbackControlButton{start, ansi.StringWidth(button)}
		start += ansi.StringWidth(button) + controlButtonGap
	}
	p.buttonX, p.buttonWidth = p.controlButtons[controlClose].x, p.controlButtons[controlClose].width
	return text
}

func (p *Page) statusLine() string {
	ss := style.CurrentStyleSet()
	colors := configs.GetCurrentAppColors()
	stateColor := configs.SafeGetForeground(colors.PlaybarPlaying, configs.PlaybarPlayingColor)
	if p.state.State() != types.Playing {
		stateColor = configs.SafeGetForeground(colors.PlaybarPaused, configs.PlaybarPausedColor)
	}
	modeColor := configs.SafeGetForeground(colors.PlaybarMode, configs.PlaybarModeColor)
	if p.deps.PlaybackLocked != nil && p.deps.PlaybackLocked() {
		stateColor, modeColor = ss.Muted.GetForeground(), ss.Muted.GetForeground()
	}
	state := lipgloss.NewStyle().Foreground(stateColor).Render(playbarStateText(p.state.State()))
	mode := lipgloss.NewStyle().Foreground(modeColor).Render(p.state.Mode().Name())
	volume := lipgloss.NewStyle().Foreground(configs.SafeGetForeground(colors.PlaybarVolume, configs.PlaybarVolumeColor)).Render(fmt.Sprintf("音量 %d%%", p.state.Volume()))
	return state + mode + lipgloss.NewStyle().Foreground(configs.SafeGetForeground(colors.PlaybarArtist, configs.PlaybarArtistColor)).Render(" · ") + volume
}

func joinControlIcons(buttons [7]string) string {
	var builder strings.Builder
	for _, button := range buttons {
		if button == "" {
			continue
		}
		if builder.Len() > 0 {
			builder.WriteString(strings.Repeat(" ", controlButtonGap))
		}
		builder.WriteString(button)
	}
	return builder.String()
}
