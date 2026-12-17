package ui

import (
	"fmt"
	"log/slog"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/anhoder/foxful-cli/model"
	"github.com/anhoder/foxful-cli/style"
	"github.com/anhoder/foxful-cli/util"
	"github.com/go-musicfox/netease-music/service"
	"github.com/skratchdot/open-golang/open"

	"github.com/go-musicfox/go-musicfox/internal/configs"
	"github.com/go-musicfox/go-musicfox/internal/symbol"
	togetherpkg "github.com/go-musicfox/go-musicfox/internal/together"
	"github.com/go-musicfox/go-musicfox/internal/types"
)

const musicfoxStatusBarLabel = "musicfox"

// qualityDisplayName 返回音质的中文显示名称。
func qualityDisplayName(level service.SongQualityLevel) string {
	switch level {
	case service.Standard:
		return "标准"
	case service.Higher:
		return "较高"
	case service.Exhigh:
		return "极高"
	case service.Lossless:
		return "无损"
	case service.Hires:
		return "Hi-Res"
	case service.JYEffect:
		return "高清环绕"
	case service.Sky:
		return "沉浸环绕"
	case service.JYMaster:
		return "超清母带"
	default:
		return string(level)
	}
}

// formatQueueAndQuality 格式化状态栏中间文本。
// 格式：musicfox · [当前索引/总数] · 音质
// 若无播放歌曲或播放列表为空，返回空字符串。
func formatQueueAndQuality(player *Player) string {
	return renderQueueAndQuality(player, false, false)
}

func renderQueueAndQuality(player *Player, logoHovered, queueHovered bool) string {
	song := player.CurSong()
	if song.Id == 0 {
		return ""
	}

	playlist := player.Playlist()
	if len(playlist) == 0 {
		return ""
	}

	// 队列位置（1-indexed 显示）
	curIndex := player.CurSongIndex() + 1
	total := len(playlist)
	position := fmt.Sprintf("[%d/%d]", curIndex, total)

	// 音质
	quality := configs.AppConfig.Player.SongLevel
	qualityName := qualityDisplayName(quality)

	statusTextStyle := style.CurrentStyleSet().StatusBarText
	logoStyle := statusTextStyle.Foreground(configs.SafeGetForegroundColor(configs.GetCurrentAppColors().StatusBarLogo, util.GetPrimaryColor()))
	positionStyle := statusTextStyle
	if logoHovered {
		logoStyle = statusBarHoverStyle()
	}
	if queueHovered {
		positionStyle = statusBarHoverStyle()
	}
	return logoStyle.Render(musicfoxStatusBarLabel) +
		statusTextStyle.Render(" "+symbol.Get(symbol.Separator)+" ") + positionStyle.Render(position) +
		statusTextStyle.Render(" "+symbol.Get(symbol.Separator)+" "+qualityName)
}

type queueQualityStatusBarComponent struct {
	player       *Player
	openURL      func(string) error
	logoHovered  bool
	queueHovered bool
}

func statusBarHoverStyle() lipgloss.Style {
	ss := style.CurrentStyleSet()
	return ss.StatusBarText.Foreground(ss.MenuItemHover.GetForeground()).Underline(true)
}

func (c *queueQualityStatusBarComponent) View(*model.App, *model.Main) string {
	return renderQueueAndQuality(c.player, c.logoHovered, c.queueHovered)
}

func (c *queueQualityStatusBarComponent) HandleMouse(mouse tea.Mouse, x, _ int) (bool, tea.Cmd) {
	if mouse.Button != tea.MouseLeft || !c.IsMouseOver(x, 0) {
		return false, nil
	}
	if x >= len(musicfoxStatusBarLabel) {
		n := c.player.netease
		main := n.MustMain()
		if _, ok := main.CurMenu().(*CurPlaylist); !ok {
			main.EnterMenu(NewCurPlaylist(newBaseMenu(n), c.player.Playlist()), &model.MenuItem{Title: model.T(MsgMenuCurrentPlaylist)})
		}
		c.player.LocatePlayingSong()
		return true, n.RerenderCmd(true)
	}
	return true, func() tea.Msg {
		if err := c.openURL(types.AppGithubUrl); err != nil {
			slog.Error("Failed to open musicfox GitHub repository", "url", types.AppGithubUrl, "err", err)
		}
		return nil
	}
}

func (c *queueQualityStatusBarComponent) IsMouseOver(x, _ int) bool {
	if x >= 0 && x < len(musicfoxStatusBarLabel) {
		return true
	}
	start, end := c.queueBounds()
	return x >= start && x < end
}

func (c *queueQualityStatusBarComponent) queueBounds() (int, int) {
	if c.player == nil || c.player.netease == nil || c.player.CurSong().Id == 0 {
		return 0, 0
	}
	start := len(musicfoxStatusBarLabel) + lipgloss.Width(" "+symbol.Get(symbol.Separator)+" ")
	return start, start + lipgloss.Width(fmt.Sprintf("[%d/%d]", c.player.CurSongIndex()+1, len(c.player.Playlist())))
}

func (c *queueQualityStatusBarComponent) UpdateHover(x, y int) bool {
	logo := y == 0 && x >= 0 && x < len(musicfoxStatusBarLabel)
	start, end := c.queueBounds()
	queue := y == 0 && x >= start && x < end
	changed := logo != c.logoHovered || queue != c.queueHovered
	c.logoHovered, c.queueHovered = logo, queue
	return changed
}

// togetherStatusBarComponent shows the active Listen Together room and opens
// its detail page on click.
type togetherStatusBarComponent struct {
	netease *Netease
	hovered bool
}

func (c *togetherStatusBarComponent) text() string {
	if c.netease == nil || c.netease.together == nil {
		return ""
	}
	snapshot, ok := c.netease.together.RoomSummary()
	if !ok {
		return ""
	}
	key := symbol.TogetherDouble
	if snapshot.Kind == togetherpkg.KindMulti {
		key = symbol.TogetherMulti
	}
	icon := symbol.Get(key)
	if icon == "" {
		return fmt.Sprintf("%d人", snapshot.OnlineCount)
	}
	return fmt.Sprintf("%s  %d人", icon, snapshot.OnlineCount)
}

func (c *togetherStatusBarComponent) View(*model.App, *model.Main) string {
	text := c.text()
	if text == "" {
		return ""
	}
	if c.hovered {
		return statusBarHoverStyle().Render(text)
	}
	return style.CurrentStyleSet().StatusBarText.Render(text)
}

func (c *togetherStatusBarComponent) IsMouseOver(x, _ int) bool {
	return x >= 0 && x < lipgloss.Width(c.text())
}

func (c *togetherStatusBarComponent) UpdateHover(x, y int) bool {
	hovered := y == 0 && c.IsMouseOver(x, y)
	changed := hovered != c.hovered
	c.hovered = hovered
	return changed
}

func (c *togetherStatusBarComponent) HandleMouse(mouse tea.Mouse, x, y int) (bool, tea.Cmd) {
	if mouse.Button != tea.MouseLeft || !c.IsMouseOver(x, y) || c.netease == nil {
		return false, nil
	}
	n := c.netease
	if _, opened := n.CurPage().(*TogetherRoomPage); opened {
		return true, nil
	}
	n.MustMain().DeferWithLoading(func(*model.Main) (bool, model.Page) {
		page, _ := n.openTogetherRoom()
		return false, page
	})
	return true, n.RerenderCmd(false)
}

// NewQueueQualityStatusBar 创建带队列位置与音质中间文本的 DefaultStatusBar。
// netease 非空时额外注入一起听房间状态组件。
func NewQueueQualityStatusBar(player *Player, netease ...*Netease) *model.DefaultStatusBar {
	bar := newQueueQualityStatusBar(player, open.Start)
	if len(netease) > 0 && netease[0] != nil {
		bar.Components = append(bar.Components, &togetherStatusBarComponent{netease: netease[0]})
	}
	return bar
}

func newQueueQualityStatusBar(player *Player, openURL func(string) error) *model.DefaultStatusBar {
	return &model.DefaultStatusBar{
		Components: []model.StatusBarComponent{
			&queueQualityStatusBarComponent{player: player, openURL: openURL},
		},
	}
}
