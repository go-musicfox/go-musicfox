package playback

import (
	"charm.land/lipgloss/v2"
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/anhoder/foxful-cli/model"
	"github.com/anhoder/foxful-cli/style"
	"github.com/anhoder/foxful-cli/symbol"
	"github.com/charmbracelet/x/ansi"
	"github.com/go-musicfox/go-musicfox/internal/configs"
	"github.com/go-musicfox/go-musicfox/internal/keybindings"
	"github.com/go-musicfox/go-musicfox/internal/types"
)

type playbackControlButton struct{ x, width int }

func (p *Page) controlKey(msg tea.KeyPressMsg) bool {
	if p.controlKeys == nil {
		p.controlKeys = keybindings.BuildKeyToOperateTypeMap(configs.EffectiveKeybindings)
	}
	op, ok := p.controlKeys[msg.String()]
	if !ok {
		return false
	}
	switch op {
	case keybindings.OpPlayOrToggle, keybindings.OpToggle,
		keybindings.OpPrevious, keybindings.OpNext,
		keybindings.OpSeekBackward5s, keybindings.OpSeekBackward1s,
		keybindings.OpSeekForward5s, keybindings.OpSeekForward10s,
		keybindings.OpVolumeDown, keybindings.OpVolumeUp, keybindings.OpSwitchPlayMode:
		p.performPlaybackControl(op)
		return true
	}
	return false
}

func (p *Page) performPlaybackControl(op keybindings.OperateType) {
	if p.deps.Control != nil {
		p.deps.Control(op)
	}
}

func (p *Page) activateControl(index int, a *model.App) (model.Page, tea.Cmd) {
	if index == 3 {
		return p.collapse(a)
	}
	ops := [3]keybindings.OperateType{keybindings.OpPrevious, keybindings.OpToggle, keybindings.OpNext}
	p.performPlaybackControl(ops[index])
	return p, tea.Batch(p.nextTick(), p.syncPalette())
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

func (p *Page) controlsView(width int) string {
	p.controlButtons = [4]playbackControlButton{}
	icons := [4]symbol.Key{symbol.Previous, symbol.Pause, symbol.Next, symbol.Close}
	if p.state != nil && p.state.State() != types.Playing {
		icons[1] = symbol.Play
	}
	buttons := [4]string{}
	for i, key := range icons {
		label := symbol.Get(key)
		if label == "" {
			continue
		}
		if i == p.controlHover {
			buttons[i] = themeButtonHoverView(label, i == 3)
		} else {
			buttons[i] = pageButton(label, p.buttonFocused && p.controlFocus == i)
		}
		if i < 3 && p.deps.PlaybackLocked != nil && p.deps.PlaybackLocked() {
			buttons[i] = style.CurrentStyleSet().Muted.Render("[ " + label + " ]")
		}
	}
	text := joinControlIcons(buttons)
	if ansi.StringWidth(text) > width {
		p.controlFocus = 3
		text = ansi.Truncate(buttons[3], width, "")
		p.buttonWidth = ansi.StringWidth(text)
		p.buttonX = (width - p.buttonWidth) / 2
		p.controlButtons[3] = playbackControlButton{p.buttonX, p.buttonWidth}
		return text
	}
	start := (width - ansi.StringWidth(text)) / 2
	for i, button := range buttons {
		if button == "" {
			continue
		}
		p.controlButtons[i] = playbackControlButton{start, ansi.StringWidth(button)}
		start += ansi.StringWidth(button) + 1
	}
	p.buttonX, p.buttonWidth = p.controlButtons[3].x, p.controlButtons[3].width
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

func joinControlIcons(buttons [4]string) string {
	var builder strings.Builder
	for _, button := range buttons {
		if button == "" {
			continue
		}
		if builder.Len() > 0 {
			builder.WriteByte(' ')
		}
		builder.WriteString(button)
	}
	return builder.String()
}
