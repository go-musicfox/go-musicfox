package ui

import (
	"fmt"
	"log/slog"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/anhoder/foxful-cli/model"
	"github.com/anhoder/foxful-cli/style"
	"github.com/anhoder/foxful-cli/symbol"
	"github.com/anhoder/foxful-cli/util"
	"github.com/go-musicfox/netease-music/service"
	"github.com/skratchdot/open-golang/open"

	"github.com/go-musicfox/go-musicfox/internal/configs"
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
	logoColor := configs.SafeGetForegroundColor(configs.GetCurrentAppColors().StatusBarLogo, util.GetPrimaryColor())
	return statusTextStyle.Foreground(logoColor).Render(musicfoxStatusBarLabel) +
		statusTextStyle.Render(" "+symbol.Get(symbol.Separator)+" "+position+" "+symbol.Get(symbol.Separator)+" "+qualityName)
}

type queueQualityStatusBarComponent struct {
	player  *Player
	openURL func(string) error
}

func (c *queueQualityStatusBarComponent) View(*model.App, *model.Main) string {
	return formatQueueAndQuality(c.player)
}

func (c *queueQualityStatusBarComponent) HandleMouse(mouse tea.Mouse, x, _ int) (bool, tea.Cmd) {
	if mouse.Button != tea.MouseLeft || !c.IsMouseOver(x, 0) {
		return false, nil
	}
	return true, func() tea.Msg {
		if err := c.openURL(types.AppGithubUrl); err != nil {
			slog.Error("Failed to open musicfox GitHub repository", "url", types.AppGithubUrl, "err", err)
		}
		return nil
	}
}

func (c *queueQualityStatusBarComponent) IsMouseOver(x, _ int) bool {
	return x >= 0 && x < len(musicfoxStatusBarLabel)
}

// togetherStatusBarComponent shows the active Listen Together room and opens
// its detail page on click.
type togetherStatusBarComponent struct {
	netease *Netease
}

func (c *togetherStatusBarComponent) text() string {
	if c.netease == nil || c.netease.together == nil {
		return ""
	}
	snapshot, ok := c.netease.together.Snapshot()
	if !ok {
		return ""
	}
	names := make([]string, 0, len(snapshot.Members))
	for _, user := range snapshot.Members {
		if user.Nickname != "" {
			names = append(names, user.Nickname)
		}
	}
	text := fmt.Sprintf(model.T(MsgTogetherStatusBar), snapshot.OnlineCount)
	if len(names) > 0 {
		text += " " + strings.Join(names, "、")
	}
	return text
}

func (c *togetherStatusBarComponent) View(*model.App, *model.Main) string {
	text := c.text()
	if text == "" {
		return ""
	}
	return style.CurrentStyleSet().StatusBarText.Render(text)
}

func (c *togetherStatusBarComponent) IsMouseOver(x, _ int) bool {
	return x >= 0 && x < lipgloss.Width(c.text())
}

func (c *togetherStatusBarComponent) HandleMouse(mouse tea.Mouse, x, y int) (bool, tea.Cmd) {
	if mouse.Button != tea.MouseLeft || !c.IsMouseOver(x, y) || c.netease == nil {
		return false, nil
	}
	main := c.netease.MustMain()
	main.EnterMenu(NewTogetherRoomMenu(newBaseMenu(c.netease)), &model.MenuItem{Title: model.T(MsgTogetherTitle)})
	return true, c.netease.RerenderCmd(true)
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
