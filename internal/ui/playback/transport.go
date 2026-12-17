package playback

import (
	"fmt"
	"strconv"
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
	controlRoom
	controlChat
	controlSkip
	controlClose
	controlCount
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
	if index < 0 || index >= len(p.controlButtons) || (p.room.locked && index != controlLike) {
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
	if op != keybindings.OpVolumeDown && op != keybindings.OpVolumeUp && p.playbackLocked() {
		return
	}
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
	case controlRoom, controlChat, controlSkip:
		return p.activateRoomControl(index, a)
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
		if p.ctrlHeld {
			op = keybindings.OpSeekBackward10s
		}
	case controlPrevious:
		op = keybindings.OpPrevious
	case controlToggle:
		op = keybindings.OpToggle
	case controlSeekForward:
		op = keybindings.OpSeekForward5s
		if p.ctrlHeld {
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

// seekVisible reports whether the current song has a seekable timeline. Live
// streams and songs without a known duration have no target to move to.
func (p *Page) seekVisible() bool {
	if p.state == nil || p.playbackLocked() {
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
	p.controlHint = ""
	playing := p.state == nil || p.state.State() == types.Playing
	var labels [controlCount]string
	if p.likeVisible() {
		labels[controlLike] = symbol.Get(symbol.Favorite)
	}
	if !p.room.locked {
		labels[controlPrevious] = symbol.Get(symbol.Previous)
		labels[controlNext] = symbol.Get(symbol.Next)
		labels[controlToggle] = symbol.Get(symbol.Pause)
		if !playing {
			labels[controlToggle] = symbol.Get(symbol.Play)
		}
		if p.seekVisible() {
			backward, forward := symbol.SeekBackward, symbol.SeekForward
			if p.ctrlHeld {
				backward, forward = symbol.SeekBackwardLong, symbol.SeekForwardLong
			}
			labels[controlSeekBackward], labels[controlSeekForward] = symbol.Get(backward), symbol.Get(forward)
		}
	}
	if p.room.active && p.deps.OpenRoom != nil {
		labels[controlRoom] = symbol.Get(p.room.icon())
	}
	if p.room.chatAvailable && p.deps.OpenChat != nil {
		labels[controlChat] = symbol.Get(symbol.RoomChat)
	}
	if p.room.active && p.room.locked && p.deps.RequestSkip != nil && !p.roomSwitchingSong() {
		labels[controlSkip] = symbol.Get(symbol.TogetherSkip)
	}
	labels[controlClose] = symbol.Get(symbol.Close)
	gap := strings.Repeat(" ", p.fitControls(&labels, width))
	if labels[p.controlFocus] == "" {
		p.buttonFocused, p.controlFocus = false, controlClose
	}
	if p.controlHover >= 0 && labels[p.controlHover] == "" {
		p.controlHover = -1
	}
	liked := labels[controlLike] != "" && p.deps.Liked(p.state.CurSong().Id)
	if p.controlHover >= 0 {
		p.controlHint = controlHint(p.controlHover, playing, liked, p.ctrlHeld)
		if p.controlHover == controlChat && p.room.chatUnread > 0 {
			suffix := " 未读 " + strconv.Itoa(p.room.chatUnread)
			if ansi.StringWidth(p.controlHint)+ansi.StringWidth(suffix) <= width {
				p.controlHint += suffix
			}
		}
	}
	var bar strings.Builder
	x := 0
	for i, label := range labels {
		if label == "" {
			continue
		}
		if x > 0 {
			bar.WriteString(gap)
			x += len(gap)
		}
		focused := p.buttonFocused && p.controlFocus == i
		highlight := p.controlHover == i || p.controlFlashes[i]
		switch {
		case i == controlLike:
			bar.WriteString(likeButton(label, liked, focused, highlight))
		case highlight:
			bar.WriteString(themeButtonHoverView(label, i == controlClose || i == controlRoom || i == controlChat))
		default:
			bar.WriteString(pageButton(label, focused))
		}
		p.controlButtons[i] = playbackControlButton{x, ansi.StringWidth(label)}
		x += p.controlButtons[i].width
	}
	return bar.String()
}

func controlHint(index int, playing, liked, ctrl bool) string {
	switch index {
	case controlLike:
		if liked {
			return "取消喜欢"
		}
		return "喜欢"
	case controlPrevious:
		return "上一曲"
	case controlSeekBackward:
		if ctrl {
			return "快退 10 秒"
		}
		return "快退 5 秒"
	case controlToggle:
		if playing {
			return "暂停"
		}
		return "继续播放"
	case controlSeekForward:
		if ctrl {
			return "快进 10 秒"
		}
		return "快进 5 秒"
	case controlNext:
		return "下一曲"
	case controlRoom:
		return "房间详情"
	case controlChat:
		return "房间聊天"
	case controlSkip:
		return "想切歌"
	case controlClose:
		return "收起播放页"
	}
	return ""
}

// fitControls keeps the room actions usable before falling back to close alone.
func (p *Page) fitControls(labels *[controlCount]string, width int) int {
	used, count := 0, 0
	for _, label := range labels {
		if label != "" {
			used += ansi.StringWidth(label)
			count++
		}
	}
	if !p.room.active && used+(count-1)*controlButtonGap <= width {
		return controlButtonGap
	}
	if p.room.active {
		for _, group := range [][]int{{controlSeekBackward, controlSeekForward}, {controlPrevious, controlNext}, {controlLike}, {controlChat}, {controlSkip}, {controlToggle}, {controlRoom}} {
			if used+count-1 <= width {
				break
			}
			for _, i := range group {
				if labels[i] != "" {
					used -= ansi.StringWidth(labels[i])
					labels[i] = ""
					count--
				}
			}
		}
		// Keep the room buttons ahead of the unread count on narrow screens.
		if labels[controlChat] != "" && p.room.chatUnread > 0 {
			badge := "99+"
			if p.room.chatUnread <= 99 {
				badge = strconv.Itoa(p.room.chatUnread)
			}
			if used+1+len(badge)+count-1 <= width {
				labels[controlChat] += " " + badge
				used += 1 + len(badge)
			}
		}
		if used <= width {
			return min(controlButtonGap, (width-used)/max(1, count-1))
		}
	}
	*labels = [controlCount]string{controlClose: ansi.Truncate(labels[controlClose], width, "")}
	return 0
}

func (p *Page) statusLine() string {
	ss := style.CurrentStyleSet()
	colors := configs.GetCurrentAppColors()
	stateColor := configs.SafeGetForeground(colors.PlaybarPlaying, configs.PlaybarPlayingColor)
	if p.state.State() != types.Playing {
		stateColor = configs.SafeGetForeground(colors.PlaybarPaused, configs.PlaybarPausedColor)
	}
	modeColor := configs.SafeGetForeground(colors.PlaybarMode, configs.PlaybarModeColor)
	mode := "房间同步"
	if p.playbackLocked() {
		stateColor, modeColor = ss.Muted.GetForeground(), ss.Muted.GetForeground()
	} else {
		mode = p.state.Mode().Name()
	}
	state := lipgloss.NewStyle().Foreground(stateColor).Render(playbarStateText(p.state.State()))
	mode = lipgloss.NewStyle().Foreground(modeColor).Render(mode)
	volume := lipgloss.NewStyle().Foreground(configs.SafeGetForeground(colors.PlaybarVolume, configs.PlaybarVolumeColor)).Render(fmt.Sprintf("音量 %d%%", p.state.Volume()))
	return state + mode + playbackSeparator() + volume
}
