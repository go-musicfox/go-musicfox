package ui

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/anhoder/foxful-cli/model"

	togetherpkg "github.com/go-musicfox/go-musicfox/internal/together"
	"github.com/go-musicfox/go-musicfox/utils/clipboard"
	"github.com/go-musicfox/go-musicfox/utils/notify"
	_struct "github.com/go-musicfox/go-musicfox/utils/struct"
)

func notifyTogetherJoinFailure(code _struct.ResCode) {
	if code == togetherpkg.RoomUnavailable {
		notifyTogether(MsgTogetherRoomUnavailable, notify.ToastWarning)
		return
	}
	notifyTogether(MsgTogetherJoinFailed, notify.ToastError)
}

func notifyTogether(title model.MessageID, level notify.ToastLevel) {
	notify.Notify(notify.NotifyContent{Title: model.T(title), Level: level})
}

func (n *Netease) localPlaybackLocked() bool {
	if n == nil || n.together == nil {
		return false
	}
	room, ok := n.together.RoomInfo()
	return ok && room.Kind == togetherpkg.KindMulti
}

func (n *Netease) blockLocalPlayback() bool {
	if !n.localPlaybackLocked() {
		return false
	}
	notifyTogether(MsgTogetherPlaybackLocked, notify.ToastInfo)
	return true
}

func (n *Netease) requestTogetherSkip() {
	message, code := n.together.RequestSkip()
	if code != _struct.Success {
		if message == "" {
			message = model.T(MsgTogetherSkipFailed)
		}
		notify.Notify(notify.NotifyContent{Title: commentFlat(message), Level: notify.ToastError})
		return
	}
	notifyTogether(MsgTogetherSkipOK, notify.ToastSuccess)
}

func (n *Netease) recommendTogetherSong(songID int64) {
	message, code := n.together.RecommendSong(songID)
	if code != _struct.Success {
		if message == "" {
			message = model.T(MsgTogetherRecommendFailed)
		}
		notify.Notify(notify.NotifyContent{Title: commentFlat(message), Level: notify.ToastError})
		return
	}
	notifyTogether(MsgTogetherRecommendOK, notify.ToastSuccess)
}

// TogetherMenu creates, joins or leaves a Listen Together room.
type TogetherMenu struct {
	baseMenu
	menus  []model.MenuItem
	status togetherpkg.Status
}

func NewTogetherMenu(base baseMenu) *TogetherMenu {
	return &TogetherMenu{baseMenu: base}
}

func (m *TogetherMenu) GetMenuKey() string {
	return "together"
}

func (m *TogetherMenu) MenuViews() []model.MenuItem {
	return m.menus
}

func (m *TogetherMenu) BeforeEnterMenuHook() model.Hook {
	return func(main *model.Main) (bool, model.Page) {
		if _struct.CheckUserInfo(m.netease.user) == _struct.NeedLogin {
			m.status = togetherpkg.Status{}
			m.buildMenus()
			return true, nil
		}
		if !m.netease.together.Active() {
			if room, ok := m.netease.together.Resume(m.netease.userID()); ok {
				m.status = togetherpkg.Status{InRoom: true, Room: room, State: "CONNECTED"}
			}
		}
		if m.netease.together.Active() {
			if snapshot, ok := m.netease.together.Snapshot(); ok {
				m.status = togetherpkg.Status{
					InRoom: true,
					Room: togetherpkg.Room{
						RoomID: snapshot.RoomID,
						Kind:   snapshot.Kind,
						Users:  snapshot.Members,
					},
					State: "CONNECTED",
				}
			}
		} else {
			status, code := togetherpkg.FetchStatus()
			if code == _struct.Success {
				m.status = status
			}
		}
		m.buildMenus()
		return true, nil
	}
}

func (m *TogetherMenu) buildMenus() {
	if !m.status.InRoom {
		m.menus = []model.MenuItem{
			{Title: model.T(MsgTogetherCreateDouble)},
			{Title: model.T(MsgTogetherCreateMulti)},
			{Title: model.T(MsgTogetherJoin)},
			{Title: model.T(MsgTogetherJoinClipboard)},
		}
		return
	}
	users := make([]string, 0, len(m.status.Room.Users))
	for _, user := range m.status.Room.Users {
		if user.Nickname != "" {
			users = append(users, user.Nickname)
		}
	}
	kind := model.T(MsgTogetherKindDouble)
	if m.status.Room.Kind == togetherpkg.KindMulti {
		kind = model.T(MsgTogetherKindMulti)
	}
	m.menus = []model.MenuItem{
		{
			Title:    fmt.Sprintf(model.T(MsgTogetherRoom), m.status.Room.RoomID),
			Subtitle: fmt.Sprintf("%s · %s", kind, fmt.Sprintf(model.T(MsgTogetherMembers), strings.Join(users, "、"))),
		},
		{Title: model.T(MsgTogetherCopyLink)},
		{Title: model.T(MsgTogetherLeave)},
	}
}

func (m *TogetherMenu) Action(a *model.App, index int) (model.Page, tea.Cmd) {
	main := m.netease.MustMain()
	if !m.status.InRoom {
		switch index {
		case 0:
			return m.createRoom(a, main, togetherpkg.KindDouble)
		case 1:
			return m.createRoom(a, main, togetherpkg.KindMulti)
		case 2:
			if page := m.requireLogin(main); page != nil {
				return page, nil
			}
			return NewTogetherJoinPage(m.netease), nil
		case 3:
			if page := m.requireLogin(main); page != nil {
				return page, nil
			}
			return m.joinFromClipboard(a, main)
		}
		return nil, nil
	}

	switch index {
	case 0:
		main.EnterMenu(NewTogetherRoomMenu(newBaseMenu(m.netease)), &model.MenuItem{Title: model.T(MsgTogetherTitle)})
		return main, a.RerenderCmd(true)
	case 1:
		link := m.netease.together.ShareLink()
		if link == "" || clipboard.Write(link) != nil {
			notifyTogether(MsgTogetherCopyFailed, notify.ToastError)
			return nil, nil
		}
		notifyTogether(MsgTogetherCopyOK, notify.ToastSuccess)
		return nil, nil
	case 2:
		code := m.netease.together.Leave()
		if code != _struct.Success {
			notifyTogether(MsgTogetherLeaveFailed, notify.ToastError)
			return nil, nil
		}
		m.status = togetherpkg.Status{}
		m.buildMenus()
		main.RefreshMenuList()
		notifyTogether(MsgTogetherLeaveOK, notify.ToastSuccess)
		return nil, a.RerenderCmd(true)
	}
	return nil, nil
}

func (m *TogetherMenu) requireLogin(main *model.Main) model.Page {
	if _struct.CheckUserInfo(m.netease.user) != _struct.NeedLogin {
		return nil
	}
	notifyTogether(MsgTogetherNeedLogin, notify.ToastWarning)
	page, _ := m.netease.ToLoginPage(EnterMenuCallback(main))
	return page
}

func (m *TogetherMenu) createRoom(a *model.App, main *model.Main, kind togetherpkg.RoomKind) (model.Page, tea.Cmd) {
	if page := m.requireLogin(main); page != nil {
		return page, nil
	}
	room, code := m.netease.together.Create(m.netease.userID(), kind)
	if code != _struct.Success {
		notifyTogether(MsgTogetherCreateFailed, notify.ToastError)
		return nil, nil
	}
	m.status = togetherpkg.Status{InRoom: true, Room: room, State: "CONNECTED"}
	m.buildMenus()
	main.RefreshMenuList()
	link := m.netease.together.ShareLink()
	notify.Notify(notify.NotifyContent{
		Title:       model.T(MsgTogetherCreateOK),
		Text:        link,
		ActionLabel: model.T(MsgTogetherCopyLink),
		CopyText:    link,
		Level:       notify.ToastSuccess,
	})
	return nil, a.RerenderCmd(true)
}

func (m *TogetherMenu) joinFromClipboard(a *model.App, main *model.Main) (model.Page, tea.Cmd) {
	value, err := clipboard.Read()
	if err != nil || strings.TrimSpace(value) == "" {
		notifyTogether(MsgTogetherClipboardEmpty, notify.ToastWarning)
		return nil, nil
	}
	invite, ok := togetherpkg.ParseInvite(value)
	if ok && invite.Short {
		invite, ok = togetherpkg.ResolveShortInvite(invite.URL)
	}
	if !ok {
		notifyTogether(MsgTogetherInvalidInput, notify.ToastWarning)
		return nil, nil
	}
	if code := m.netease.together.Join(invite, m.netease.userID()); code != _struct.Success {
		notifyTogetherJoinFailure(code)
		return nil, nil
	}
	notifyTogether(MsgTogetherJoinOK, notify.ToastSuccess)
	main.EnterMenu(NewTogetherRoomMenu(newBaseMenu(m.netease)), &model.MenuItem{Title: model.T(MsgTogetherTitle)})
	return main, m.netease.Tick(time.Nanosecond)
}

// TogetherRoomMenu is the full room detail page.
type TogetherRoomMenu struct {
	baseMenu
	menus []model.MenuItem
}

func NewTogetherRoomMenu(base baseMenu) *TogetherRoomMenu {
	return &TogetherRoomMenu{baseMenu: base}
}

func (m *TogetherRoomMenu) GetMenuKey() string {
	return "together_room"
}

func (m *TogetherRoomMenu) MenuViews() []model.MenuItem {
	return m.menus
}

func (m *TogetherRoomMenu) BeforeEnterMenuHook() model.Hook {
	return func(main *model.Main) (bool, model.Page) {
		m.netease.together.RefreshSnapshot()
		m.buildMenus()
		return true, nil
	}
}

func (m *TogetherRoomMenu) buildMenus() {
	snapshot, ok := m.netease.together.Snapshot()
	if !ok {
		m.menus = []model.MenuItem{{Title: model.T(MsgTogetherNoRoom)}}
		return
	}
	names := make([]string, 0, len(snapshot.Members))
	for _, user := range snapshot.Members {
		if user.Nickname != "" {
			names = append(names, user.Nickname)
		}
	}
	kind := model.T(MsgTogetherKindDouble)
	if snapshot.Kind == togetherpkg.KindMulti {
		kind = model.T(MsgTogetherKindMulti)
	}
	progress := snapshot.Progress.Truncate(time.Second)
	playState := model.T(MsgTogetherPaused)
	if snapshot.Playing {
		playState = model.T(MsgTogetherPlaying)
	}
	roomTitle := fmt.Sprintf(model.T(MsgTogetherRoom), snapshot.RoomID)
	memberTitle := fmt.Sprintf(model.T(MsgTogetherMembers), strings.Join(names, "、"))
	songTitle := model.T(MsgTogetherCurrentSong)
	if snapshot.SongName != "" {
		songTitle = snapshot.SongName
		if snapshot.Artists != "" {
			songTitle += " - " + snapshot.Artists
		}
	}
	m.menus = []model.MenuItem{
		{Title: roomTitle, Subtitle: kind},
		{Title: memberTitle, Subtitle: fmt.Sprintf(model.T(MsgTogetherOnline), snapshot.OnlineCount)},
		{Title: songTitle, Subtitle: fmt.Sprintf("%s · %s", playState, progress)},
		{Title: model.T(MsgTogetherCopyLink)},
		{Title: model.T(MsgTogetherRefresh)},
		{Title: model.T(MsgTogetherLeave)},
	}
	if snapshot.Kind == togetherpkg.KindMulti {
		m.menus = append(m.menus,
			model.MenuItem{Title: model.T(MsgTogetherSkip), Subtitle: model.T(MsgTogetherSkipHint)},
			model.MenuItem{Title: model.T(MsgTogetherQueue)},
			model.MenuItem{Title: model.T(MsgTogetherRecommend), Subtitle: model.T(MsgTogetherRecommendHint)},
		)
	}
}

func (m *TogetherRoomMenu) Action(a *model.App, index int) (model.Page, tea.Cmd) {
	main := m.netease.MustMain()
	switch index {
	case 6:
		if m.netease.localPlaybackLocked() {
			m.netease.requestTogetherSkip()
			return main, a.RerenderCmd(true)
		}
	case 7:
		if m.netease.localPlaybackLocked() {
			main.EnterMenu(NewTogetherQueueMenu(newBaseMenu(m.netease)), &model.MenuItem{Title: model.T(MsgTogetherQueue)})
			return main, a.RerenderCmd(true)
		}
	case 8:
		if m.netease.localPlaybackLocked() {
			page := NewSearchPage(m.netease)
			page.searchType = StSingleSong
			return page, nil
		}
	case 3:
		link := m.netease.together.ShareLink()
		if link == "" || clipboard.Write(link) != nil {
			notifyTogether(MsgTogetherCopyFailed, notify.ToastError)
			return nil, nil
		}
		notifyTogether(MsgTogetherCopyOK, notify.ToastSuccess)
		return nil, nil
	case 4:
		m.netease.together.RefreshSnapshot()
		m.buildMenus()
		return nil, a.RerenderCmd(true)
	case 5:
		code := m.netease.together.Leave()
		if code != _struct.Success {
			notifyTogether(MsgTogetherLeaveFailed, notify.ToastError)
			return nil, nil
		}
		notifyTogether(MsgTogetherLeaveOK, notify.ToastSuccess)
		return main.EnterMenu(nil, nil), m.netease.Tick(time.Nanosecond)
	}
	return nil, nil
}
