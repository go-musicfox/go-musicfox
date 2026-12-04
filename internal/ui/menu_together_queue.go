package ui

import (
	tea "charm.land/bubbletea/v2"
	"fmt"
	"github.com/anhoder/foxful-cli/model"

	togetherpkg "github.com/go-musicfox/go-musicfox/internal/together"
	"github.com/go-musicfox/go-musicfox/utils/notify"
	_struct "github.com/go-musicfox/go-musicfox/utils/struct"
)

type togetherQueueSource interface {
	RoomInfo() (togetherpkg.Room, bool)
	WaitingSongs(string) (togetherpkg.RoomQueuePage, _struct.ResCode)
	UpvoteSong(int64, string) (string, _struct.ResCode)
	RemoveRecommendedSong(int64, string) (string, _struct.ResCode)
}

// TogetherQueueMenu displays room recommendations without local playback actions.
type TogetherQueueMenu struct {
	baseMenu
	source  togetherQueueSource
	menus   []model.MenuItem
	entries []togetherpkg.RoomQueueEntry
	seen    map[string]struct{}
	roomID  string
	cursor  string
	hasMore bool
	loaded  bool
}

func NewTogetherQueueMenu(base baseMenu) *TogetherQueueMenu {
	m := &TogetherQueueMenu{baseMenu: base}
	m.clear("暂无待播歌曲")
	return m
}

func (m *TogetherQueueMenu) GetMenuKey() string {
	return "together_queue"
}

func (m *TogetherQueueMenu) IsPlayable() bool {
	return false
}

func (m *TogetherQueueMenu) IsLocatable() bool {
	return false
}

func (m *TogetherQueueMenu) MenuViews() []model.MenuItem {
	return m.menus
}

func (m *TogetherQueueMenu) BeforeEnterMenuHook() model.Hook {
	return func(_ *model.Main) (bool, model.Page) {
		m.load(true)
		// Keep refresh accessible even when the first request fails.
		return true, nil
	}
}

func (m *TogetherQueueMenu) BottomOutHook() model.Hook {
	if !m.hasMore {
		return nil
	}
	return func(_ *model.Main) (bool, model.Page) {
		if !m.hasMore {
			return true, nil
		}
		return m.load(false), nil
	}
}

func (m *TogetherQueueMenu) Action(a *model.App, index int) (model.Page, tea.Cmd) {
	if index != 0 {
		entry, ok := m.entryAt(index)
		if !ok {
			return nil, nil
		}
		actions := []model.PopupAction{{ID: "cancel", Label: "取消", IsCancel: true}}
		if !entry.Uped {
			actions = append(actions, model.PopupAction{ID: "up", Label: "顶歌"})
		}
		if entry.UserID > 0 && entry.UserID == m.netease.userID() {
			actions = append(actions, model.PopupAction{ID: "remove", Label: "删除我的推荐"})
		}
		roomID := m.roomID
		popup, err := model.NewPopup(model.PopupSpec{
			Title: "待播歌曲操作", Content: commentFlat(entry.Song.Name), Actions: actions,
			OnResult: func(result model.PopupResult) {
				m.queueAction(a, roomID, entry, result.ActionID)
			},
		})
		if err == nil {
			a.ShowPopup(popup)
		}
		return nil, nil
	}
	m.load(true)
	a.MustMain().RefreshMenuList()
	return nil, a.RerenderCmd(true)
}

func (m *TogetherQueueMenu) entryAt(index int) (togetherpkg.RoomQueueEntry, bool) {
	if index < 1 || index > len(m.entries) {
		return togetherpkg.RoomQueueEntry{}, false
	}
	return m.entries[index-1], true
}

func (m *TogetherQueueMenu) ContextMenuItems(_ *model.App, index int) []model.ContextMenuItem {
	entry, ok := m.entryAt(index)
	if !ok {
		return nil
	}
	label := "顶歌"
	if entry.Uped {
		label = "已顶歌"
	}
	items := []model.ContextMenuItem{{ID: "queue:up:" + entry.BizID, Label: label, Disabled: entry.Uped}}
	if entry.UserID > 0 && entry.UserID == m.netease.userID() {
		items = append(items, model.ContextMenuItem{ID: "queue:remove:" + entry.BizID, Label: "删除我的推荐"})
	}
	return items
}

func (m *TogetherQueueMenu) ContextMenuAction(a *model.App, index int, item model.ContextMenuItem) (model.Page, tea.Cmd) {
	entry, ok := m.entryAt(index)
	if !ok {
		return nil, nil
	}
	if item.ID == "queue:up:"+entry.BizID {
		m.queueAction(a, m.roomID, entry, "up")
	} else if item.ID == "queue:remove:"+entry.BizID {
		m.queueAction(a, m.roomID, entry, "remove")
	}
	return nil, a.RerenderCmd(true)
}

func (m *TogetherQueueMenu) queueAction(a *model.App, roomID string, entry togetherpkg.RoomQueueEntry, operation string) {
	if operation == "remove" {
		if entry.UserID <= 0 || entry.UserID != m.netease.userID() {
			return
		}
		showConfirmPopup(a, "删除我的推荐", "确定从房间待播列表删除「"+commentFlat(entry.Song.Name)+"」这条推荐吗？", func() {
			m.mutate(a, roomID, entry, true)
		})
	} else if operation == "up" && !entry.Uped {
		m.mutate(a, roomID, entry, false)
	}
}

func (m *TogetherQueueMenu) mutate(a *model.App, roomID string, entry togetherpkg.RoomQueueEntry, remove bool) {
	source := m.source
	if source == nil {
		source = m.netease.together
	}
	room, ok := m.currentRoom(source)
	if !ok || room.RoomID != roomID || m.roomID != roomID {
		return
	}
	var message string
	var code _struct.ResCode
	if remove {
		message, code = source.RemoveRecommendedSong(entry.Song.Id, entry.BizID)
	} else {
		message, code = source.UpvoteSong(entry.Song.Id, entry.BizID)
	}
	if code != _struct.Success {
		if message == "" {
			message = "顶歌失败"
			if remove {
				message = "删除推荐失败"
			}
		}
		notify.Notify(notify.NotifyContent{Title: commentFlat(message), Level: notify.ToastError})
		return
	}
	title := "已顶歌"
	if remove {
		title = "已删除我的推荐"
	}
	notify.Notify(notify.NotifyContent{Title: title, Level: notify.ToastSuccess})
	m.load(true)
	a.MustMain().RefreshMenuList()
	a.MustMain().SetSelectedIndex(min(a.MustMain().SelectedIndex(), len(m.menus)-1))
	a.Rerender(false)
}

func (m *TogetherQueueMenu) clear(title string) {
	m.menus = []model.MenuItem{{Title: "刷新待播列表"}, {Title: title}}
	m.seen = nil
	m.entries = nil
	m.roomID = ""
	m.cursor = ""
	m.hasMore = false
	m.loaded = false
}

func (m *TogetherQueueMenu) currentRoom(source togetherQueueSource) (togetherpkg.Room, bool) {
	if m.netease == nil || _struct.CheckUserInfo(m.netease.user) == _struct.NeedLogin {
		m.clear("请先登录后查看房间待播歌曲")
		notify.Notify(notify.NotifyContent{Title: "请先登录后查看房间待播歌曲", Level: notify.ToastWarning})
		return togetherpkg.Room{}, false
	}
	if source != nil {
		if room, ok := source.RoomInfo(); ok && room.Kind == togetherpkg.KindMulti {
			return room, true
		}
	}
	m.clear("当前不在多人一起听房间")
	notify.Notify(notify.NotifyContent{Title: "当前不在多人一起听房间", Level: notify.ToastWarning})
	return togetherpkg.Room{}, false
}

func (m *TogetherQueueMenu) load(refresh bool) bool {
	source := m.source
	if source == nil && m.netease != nil && m.netease.together != nil {
		source = m.netease.together
	}
	room, ok := m.currentRoom(source)
	if !ok {
		return false
	}
	if room.RoomID != m.roomID {
		m.clear("暂无待播歌曲")
		if !refresh {
			m.menus[1].Title = "房间已变更，请刷新待播列表"
			notify.Notify(notify.NotifyContent{Title: "房间已变更，请刷新待播列表", Level: notify.ToastWarning})
			return false
		}
		m.roomID = room.RoomID
	}
	cursor := m.cursor
	if refresh {
		cursor = ""
	}
	page, code := source.WaitingSongs(cursor)
	// Discard responses from a room that was left or replaced during the request.
	current, ok := m.currentRoom(source)
	if !ok {
		return false
	}
	if current.RoomID != room.RoomID {
		m.clear("房间已变更，请刷新待播列表")
		notify.Notify(notify.NotifyContent{Title: "房间已变更，请刷新待播列表", Level: notify.ToastWarning})
		return false
	}
	if code != _struct.Success {
		notify.Notify(notify.NotifyContent{Title: "待播列表加载失败，请刷新或重试", Level: notify.ToastError})
		if !m.loaded {
			m.menus[1].Title = "待播列表加载失败，请刷新重试"
		}
		return false
	}
	if refresh {
		m.seen = make(map[string]struct{}, len(page.Entries))
		m.entries = nil
		m.menus = []model.MenuItem{{Title: "刷新待播列表"}}
	} else if len(m.seen) == 0 {
		m.menus = m.menus[:1]
	}
	for _, entry := range page.Entries {
		if _, exists := m.seen[entry.BizID]; exists {
			continue
		}
		m.seen[entry.BizID] = struct{}{}
		m.entries = append(m.entries, entry)
		recommender := commentFlat(entry.Recommender)
		if recommender == "" {
			recommender = "未知用户"
		}
		subtitle := "推荐者：" + recommender
		if artists := commentFlat(entry.Song.ArtistName()); artists != "" {
			subtitle = artists + " · " + subtitle
		}
		state := fmt.Sprintf("顶歌 %d", entry.UpCount)
		if entry.Uped {
			state += " · 已顶"
		}
		m.menus = append(m.menus, model.MenuItem{Title: commentFlat(entry.Song.Name), Subtitle: subtitle + " · " + state})
	}
	if len(m.seen) == 0 {
		m.menus = append(m.menus, model.MenuItem{Title: "暂无待播歌曲"})
	}
	m.cursor = page.Cursor
	m.hasMore = page.HasMore
	m.loaded = true
	return true
}
