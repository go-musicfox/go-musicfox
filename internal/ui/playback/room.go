package playback

import (
	"fmt"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/anhoder/foxful-cli/model"
	"github.com/anhoder/foxful-cli/style"
	"github.com/charmbracelet/x/ansi"

	"github.com/go-musicfox/go-musicfox/internal/configs"
	"github.com/go-musicfox/go-musicfox/internal/symbol"
	"github.com/go-musicfox/go-musicfox/internal/together"
	"github.com/go-musicfox/go-musicfox/internal/types"
)

// Keep one view of the room per frame, including the recommendation that the
// user saw. A different recommendation can have the same song ID.
type playbackRoom struct {
	active, locked bool
	id, bizID      string
	songID         int64
	online         int
	chatAvailable  bool
	chatUnread     int
}

func (p *Page) currentRoom() playbackRoom {
	if p.deps.Room != nil {
		if snapshot, ok := p.deps.Room(); ok {
			return playbackRoom{
				active: true, locked: snapshot.Kind == together.KindMulti,
				id: snapshot.RoomID, bizID: snapshot.SongBizID, songID: snapshot.SongID,
				online:        snapshot.OnlineCount,
				chatAvailable: snapshot.Kind == together.KindMulti && snapshot.ChatAvailable,
				chatUnread:    snapshot.ChatUnread,
			}
		}
	}
	return playbackRoom{locked: p.deps.PlaybackLocked != nil && p.deps.PlaybackLocked()}
}

func (p *Page) playbackLocked() bool {
	if p.rendering {
		return p.room.locked
	}
	return p.currentRoom().locked
}

func (p *Page) roomSwitchingSong() bool {
	return p.room.songID > 0 && (p.state == nil || p.room.songID != p.state.CurSong().Id)
}

func (p *Page) activateRoomControl(index int, a *model.App) (model.Page, tea.Cmd) {
	room := p.currentRoom()
	if !room.active || room.id != p.room.id || room.locked != p.room.locked {
		return p, nil
	}
	var open func() model.Page
	switch index {
	case controlRoom:
		open = p.deps.OpenRoom
	case controlChat:
		if room.chatAvailable && p.room.chatAvailable {
			open = p.deps.OpenChat
		}
	case controlSkip:
		if room.locked && p.deps.RequestSkip != nil && room.songID == p.room.songID &&
			room.bizID == p.room.bizID && !p.roomSwitchingSong() {
			return p, p.deps.RequestSkip()
		}
	}
	if open != nil {
		if next := open(); next != nil {
			return p.leave(a, next)
		}
	}
	return p, nil
}

func (r playbackRoom) icon() symbol.Key {
	if r.locked {
		return symbol.TogetherMulti
	}
	return symbol.TogetherDouble
}

func (p *Page) appendRoomStatus(lines []string, width, rows int) []string {
	if rows <= 0 {
		return lines
	}
	kind := "双人房"
	if p.room.locked {
		kind = "多人房"
	}
	online := fmt.Sprintf("%d 人在线", p.room.online)
	primary := themePrimaryStyle()
	gap := playbackSeparator()
	label := "一起听"
	available := width - ansi.StringWidth(kind) - ansi.StringWidth(online)
	gaps := 2 * ansi.StringWidth(gap)
	var name string
	switch {
	case rows == 1 && p.room.locked:
		name = primary.Render(kind + " 只读")
	case ansi.StringWidth(label)+gaps <= available:
		if withIcon := playbackMetadataText(p.room.icon(), label); ansi.StringWidth(withIcon)+gaps <= available {
			label = withIcon
		}
		name = primary.Render(label) + gap + primary.Render(kind)
	case ansi.StringWidth(label)+2 <= available:
		name, gap = primary.Render(label+" "+kind), " "
	default:
		name, gap = primary.Render(kind), " "
	}
	if ansi.StringWidth(name)+ansi.StringWidth(gap)+ansi.StringWidth(online) > width {
		online = fmt.Sprintf("%d人", p.room.online)
	}
	lines = append(lines, name+gap+style.CurrentStyleSet().Muted.Render(online))
	if rows == 1 {
		return lines
	}
	state := p.state.State()
	if p.roomSwitchingSong() {
		state = types.Stopped
	}
	return append(lines, roomStatusLine(p.state, state, p.room.locked, width))
}

// roomStatusLine combines the room's playback state with local audio controls.
func roomStatusLine(player State, state types.State, locked bool, width int) string {
	sep := playbackSeparator()
	colors := configs.GetCurrentAppColors()
	status, stateColor := "切歌中 ", configs.SafeGetForeground(colors.PlaybarPaused, configs.PlaybarPausedColor)
	if state == types.Playing || state == types.Paused {
		status = playbarStateText(state)
		if state == types.Playing {
			stateColor = configs.SafeGetForeground(colors.PlaybarPlaying, configs.PlaybarPlayingColor)
		}
	}
	modeStyle := lipgloss.NewStyle().Foreground(configs.SafeGetForeground(colors.PlaybarMode, configs.PlaybarModeColor))
	var line string
	if locked {
		line = modeStyle.Render("只读")
		if ansi.StringWidth(status)+ansi.StringWidth("房间同步只读")+1 <= width {
			line = modeStyle.Render("房间同步") + style.CurrentStyleSet().Muted.Render(symbol.Get(symbol.Dot)) + line
		}
	} else {
		line = modeStyle.Render("共享播放")
	}
	remaining := width - ansi.StringWidth(line)
	if need := ansi.StringWidth(status); need > 0 && need <= remaining {
		line = lipgloss.NewStyle().Foreground(stateColor).Render(status) + line
		remaining -= need
	}
	volume := fmt.Sprintf("音量 %d%%", player.Volume())
	if remaining -= 3 + ansi.StringWidth(volume); remaining >= 0 {
		if !locked {
			if mode := player.Mode().Name(); ansi.StringWidth(mode)+3 <= remaining {
				line += sep + modeStyle.Render(mode)
			}
		}
		line += sep + lipgloss.NewStyle().Foreground(configs.SafeGetForeground(colors.PlaybarVolume, configs.PlaybarVolumeColor)).Render(volume)
	}
	return line
}
