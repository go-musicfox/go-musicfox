package ui

import (
	"fmt"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/anhoder/foxful-cli/model"
	"github.com/skratchdot/open-golang/open"

	"github.com/go-musicfox/go-musicfox/internal/together"
	"github.com/go-musicfox/go-musicfox/utils/notify"
	_struct "github.com/go-musicfox/go-musicfox/utils/struct"
)

type roomHeardActionMsg struct {
	page    *TogetherRoomPage
	action  string
	entry   together.RoomQueueEntry
	message string
	code    _struct.ResCode
}

func (p *TogetherRoomPage) hasHeardEntry(entry together.RoomQueueEntry) bool {
	if !p.heardOpen || p.chatOpen || p.snapshot.Kind != together.KindMulti || p.userID == 0 || !p.active() {
		return false
	}
	for i := range p.queue.Entries {
		current := &p.queue.Entries[i]
		if current.BizID == entry.BizID && current.Song.Id == entry.Song.Id {
			return !current.Playing && current.BizID != p.snapshot.SongBizID
		}
	}
	return false
}

func (p *TogetherRoomPage) heardActions(a *model.App, entry together.RoomQueueEntry) tea.Cmd {
	if p.busy || !entry.Song.CanLike() || !p.hasHeardEntry(entry) {
		return nil
	}
	entry.Song.Name = roomText(entry.Song.Name)
	if entry.Song.Name == "" {
		entry.Song.Name = fmt.Sprintf("歌曲 %d", entry.Song.Id)
	}
	artist := roomText(entry.Song.ArtistName())
	if artist == "" {
		artist = "未知歌手"
	}
	ended := "未知"
	if !entry.PlayEnd.IsZero() {
		ended = entry.PlayEnd.Local().Format(time.DateTime)
	}
	likes := fmt.Sprintf("房间点赞：%d", entry.LikeCount)
	if entry.Liked {
		likes += " · 已点赞"
	}
	popup, err := model.NewPopup(model.PopupSpec{
		Title: "歌曲详情",
		Content: fmt.Sprintf("歌名：%s\n歌手：%s\n推荐者：%s\n播放结束：%s\n%s\n歌曲 ID：%d",
			entry.Song.Name, artist, p.queueRecommender(entry), ended, likes, entry.Song.Id),
		Actions: []model.PopupAction{
			{ID: "cancel", Label: "取消", IsCancel: true},
			{ID: "favorite", Label: "收藏到我喜欢的音乐"},
			{ID: "playlist", Label: "添加到歌单", Navigate: true},
			{ID: "recommend", Label: "再次推荐"},
			{ID: "web", Label: "在浏览器打开", Navigate: true},
		},
		OnResult: func(result model.PopupResult) {
			if result.ActionID == "" || result.ActionID == "cancel" || p.busy || !p.hasHeardEntry(entry) {
				return
			}
			if result.ActionID == "web" {
				if open.Start(songWebURL(entry.Song)) != nil {
					p.tips = "无法打开歌曲"
				}
				return
			}
			// Popup callbacks can't navigate. Let the room update handle page changes.
			p.busy, p.changingQueue = true, true
			p.queueCmd = func() tea.Msg {
				msg := roomHeardActionMsg{page: p, action: result.ActionID, entry: entry}
				if msg.action == "recommend" {
					msg.message, msg.code = p.n.together.RecommendSongInSession(entry.Song.Id, p.multiSession)
				}
				return msg
			}
			a.Rerender(false)
		},
	})
	if err == nil {
		a.ShowPopup(popup)
	}
	return nil
}

func (p *TogetherRoomPage) runHeardAction(a *model.App, msg roomHeardActionMsg) (model.Page, tea.Cmd) {
	p.busy, p.changingQueue = false, false
	if msg.action == "recommend" {
		notifyTogetherRecommendation(msg.message, msg.code)
		return p, nil
	}
	if !p.hasHeardEntry(msg.entry) {
		return p, nil
	}
	page := NewOperation(p.n, func(n *Netease) model.Page {
		switch msg.action {
		case "favorite":
			setSongLiked(n, msg.entry.Song, true, p)
		case "playlist":
			main := a.MustMain()
			menu := NewAddToUserPlaylistMenu(newBaseMenu(n), p.userID, msg.entry.Song, true)
			menu.room = p
			if target := menu.enter(main); target != nil {
				return target
			}
			if main.CurMenu() == menu {
				return main
			}
			notify.Notify(notify.NotifyContent{Title: "歌单加载失败，请重试", Level: notify.ToastError})
		}
		return nil
	}).NeedsAuth().Execute()
	if page != nil {
		return page, page.Msg
	}
	return p, nil
}
