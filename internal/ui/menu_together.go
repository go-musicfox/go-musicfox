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

func togetherJoinFailure(code _struct.ResCode) string {
	switch code {
	case togetherpkg.CheckTokenUnavailable:
		return togetherpkg.ErrCheckToken.Error()
	case togetherpkg.RoomUnavailable:
		return model.T(MsgTogetherRoomUnavailable)
	default:
		return model.T(MsgTogetherJoinFailed)
	}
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

func (n *Netease) togetherSkipCmd() tea.Cmd {
	snapshot, ok := n.together.RoomSummary()
	if !ok || snapshot.Kind != togetherpkg.KindMulti {
		return nil
	}
	return func() tea.Msg {
		current, ok := n.together.RoomSummary()
		if ok && current.RoomID == snapshot.RoomID && current.SongBizID == snapshot.SongBizID && current.SongID == snapshot.SongID {
			n.requestTogetherSkip()
		}
		return nil
	}
}

func (n *Netease) requestTogetherSkip() {
	message, code := n.together.RequestSkip()
	content := notify.NotifyContent{Timeout: 3 * time.Second}
	if code == _struct.Success {
		content.Title = model.T(MsgTogetherSkipOK)
		content.Level = notify.ToastSuccess
		content.SkipDesktop = true
	} else {
		if message == "" {
			message = model.T(MsgTogetherSkipFailed)
		}
		content.Title = commentFlat(message)
		content.Level = notify.ToastError
	}
	notify.Notify(content)
}

func (n *Netease) recommendTogetherSong(songID int64) {
	notifyTogetherRecommendation(n.together.RecommendSong(songID))
}

func notifyTogetherRecommendation(message string, code _struct.ResCode) {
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

func (m *TogetherMenu) SubMenu(_ *model.App, index int) model.Menu {
	if index >= 0 && index == len(m.menus)-1 {
		return &togetherHistoryMenu{baseMenu: m.baseMenu, parent: m}
	}
	return nil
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
			{Title: model.T(MsgTogetherMatchDouble), Subtitle: model.T(MsgTogetherCurrentSong)},
			{Title: model.T(MsgTogetherMatchMulti), Subtitle: model.T(MsgTogetherCurrentSong)},
			{Title: model.T(MsgTogetherHistory)},
		}
		return
	}
	users := make([]string, 0, len(m.status.Room.Users))
	for _, user := range m.status.Room.Users {
		if user.Nickname != "" {
			users = append(users, roomText(user.Nickname))
		}
	}
	kind := model.T(MsgTogetherKindDouble)
	if m.status.Room.Kind == togetherpkg.KindMulti {
		kind = model.T(MsgTogetherKindMulti)
	}
	m.menus = []model.MenuItem{
		{
			Title:    fmt.Sprintf(model.T(MsgTogetherRoom), roomText(m.status.Room.RoomID)),
			Subtitle: fmt.Sprintf("%s · %s", kind, fmt.Sprintf(model.T(MsgTogetherMembers), strings.Join(users, "、"))),
		},
		{Title: model.T(MsgTogetherCopyLink)},
		{Title: model.T(MsgTogetherLeave)},
		{Title: model.T(MsgTogetherHistory)},
	}
}

func (m *TogetherMenu) Action(a *model.App, index int) (model.Page, tea.Cmd) {
	main := m.netease.MustMain()
	if !m.status.InRoom {
		switch index {
		case 0:
			return m.createRoom(main, togetherpkg.KindDouble)
		case 1:
			return m.createRoom(main, togetherpkg.KindMulti)
		case 2:
			if page := m.requireLogin(main); page != nil {
				return page, nil
			}
			return NewTogetherJoinPage(m.netease), nil
		case 3:
			if page := m.requireLogin(main); page != nil {
				return page, nil
			}
			return m.joinFromClipboard()
		case 4:
			return m.netease.startTogetherMatch(m.netease.player.CurSong(), togetherpkg.KindDouble), a.Tick(time.Nanosecond)
		case 5:
			return m.netease.startTogetherMatch(m.netease.player.CurSong(), togetherpkg.KindMulti), a.Tick(time.Nanosecond)
		}
		return nil, nil
	}

	switch index {
	case 0:
		return m.netease.openTogetherRoom()
	case 1:
		m.netease.copyTogetherLink()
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

func (n *Netease) copyTogetherLink() {
	link := n.together.ShareLink()
	if link == "" || clipboard.Write(link) != nil {
		notifyTogether(MsgTogetherCopyFailed, notify.ToastError)
		return
	}
	notifyTogether(MsgTogetherCopyOK, notify.ToastSuccess)
}

func (m *TogetherMenu) requireLogin(main *model.Main) model.Page {
	if _struct.CheckUserInfo(m.netease.user) != _struct.NeedLogin {
		return nil
	}
	notifyTogether(MsgTogetherNeedLogin, notify.ToastWarning)
	page, _ := m.netease.ToLoginPage(EnterMenuCallback(main))
	return page
}

func (m *TogetherMenu) createRoom(main *model.Main, kind togetherpkg.RoomKind) (model.Page, tea.Cmd) {
	if page := m.requireLogin(main); page != nil {
		return page, nil
	}
	_, code := m.netease.together.Create(m.netease.userID(), kind)
	if code != _struct.Success {
		notifyTogether(MsgTogetherCreateFailed, notify.ToastError)
		return nil, nil
	}
	link := m.netease.together.ShareLink()
	notify.Notify(notify.NotifyContent{
		Title:       model.T(MsgTogetherCreateOK),
		Text:        link,
		ActionLabel: model.T(MsgTogetherCopyLink),
		CopyText:    link,
		Level:       notify.ToastSuccess,
	})
	return m.netease.openTogetherRoom()
}

func (m *TogetherMenu) joinFromClipboard() (model.Page, tea.Cmd) {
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
		level := notify.ToastError
		if code == togetherpkg.RoomUnavailable {
			level = notify.ToastWarning
		}
		notify.Notify(notify.NotifyContent{Title: togetherJoinFailure(code), Level: level})
		return nil, nil
	}
	notifyTogether(MsgTogetherJoinOK, notify.ToastSuccess)
	return m.netease.openTogetherRoom()
}
