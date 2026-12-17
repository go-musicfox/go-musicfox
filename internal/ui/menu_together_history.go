package ui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/anhoder/foxful-cli/model"

	"github.com/go-musicfox/go-musicfox/internal/together"
	"github.com/go-musicfox/go-musicfox/utils/notify"
)

type togetherHistoryMenu struct {
	baseMenu
	parent  *TogetherMenu
	menus   []model.MenuItem
	records []together.RoomRecord
	userID  int64
	cursor  int64
}

func (*togetherHistoryMenu) GetMenuKey() string { return "together_history" }

func (m *togetherHistoryMenu) MenuViews() []model.MenuItem { return m.menus }

func (m *togetherHistoryMenu) Action(a *model.App, index int) (model.Page, tea.Cmd) {
	if index < 0 || index >= len(m.records) || m.userID == 0 || m.userID != m.netease.userID() {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	m.showHistoryDetail(a, together.FetchRoomHistoryDetail(ctx, m.records[index], m.userID))
	return nil, a.RerenderCmd(false)
}

func (m *togetherHistoryMenu) BeforeEnterMenuHook() model.Hook {
	return func(main *model.Main) (bool, model.Page) {
		return m.load(main, 0)
	}
}

func (m *togetherHistoryMenu) BottomOutHook() model.Hook {
	if m.cursor == 0 {
		return nil
	}
	return func(main *model.Main) (bool, model.Page) {
		return m.load(main, m.cursor)
	}
}

func (m *togetherHistoryMenu) load(main *model.Main, cursor int64) (bool, model.Page) {
	userID := m.netease.userID()
	if main.CurMenu() == m && userID != m.userID {
		cursor = 0
		m.menus, m.records, m.cursor = nil, nil, 0
		main.RefreshMenuList()
		main.MoveTop()
		main.SetSelectedIndex(0)
	}
	var page together.RoomHistoryPage
	var err error
	if userID != 0 {
		page, err = together.FetchRoomHistory(context.Background(), cursor)
	}
	if userID == 0 || errors.Is(err, together.ErrMatchLogin) {
		callback := EnterMenuCallback(main)
		if main.CurMenu() == m {
			callback = func() model.Page {
				if ok, next := m.load(main, 0); !ok {
					return next
				}
				main.RefreshMenuList()
				return main
			}
		}
		login, _ := m.netease.ToLoginPage(callback)
		return false, login
	}
	if err != nil {
		notifyTogether(MsgTogetherHistoryFailed, notify.ToastError)
		return false, nil
	}
	if cursor == 0 || m.menus == nil {
		m.menus = make([]model.MenuItem, 0, len(page.Records))
		m.records = page.Records
		if main.CurMenu() == m {
			main.MoveTop()
			main.SetSelectedIndex(0)
		}
	} else {
		m.records = append(m.records, page.Records...)
	}
	m.userID, m.cursor = userID, page.NextCursor
	for _, record := range page.Records {
		m.menus = append(m.menus, historyRoomItem(record))
	}
	if page.Limited {
		m.menus = append(m.menus, model.MenuItem{Title: model.T(MsgTogetherHistoryLimited)})
	} else if len(m.menus) == 0 && m.cursor == 0 {
		m.menus = append(m.menus, model.MenuItem{Title: model.T(MsgTogetherHistoryEmpty)})
	}
	return true, nil
}

func (m *togetherHistoryMenu) BeforeBackMenuHook() model.Hook {
	return func(main *model.Main) (bool, model.Page) {
		// The status bar can open or close a room while its parent menu is stacked.
		room, active := m.netease.together.RoomInfo()
		if active != m.parent.status.InRoom || room.RoomID != m.parent.status.Room.RoomID {
			main.DeferWithLoading(func(*model.Main) (bool, model.Page) {
				m.netease.syncTogetherMenu()
				return true, nil
			})
		}
		return true, nil
	}
}

func historyRoomTitle(record together.RoomRecord) string {
	kind := model.T(MsgTogetherKindDouble)
	if record.Kind == together.KindMulti {
		kind = model.T(MsgTogetherKindMulti)
		if record.MemberCount > 0 {
			kind = fmt.Sprintf("%s %d人", kind, record.MemberCount)
		}
	}
	var names strings.Builder
	for _, member := range record.Members {
		if name := roomText(member.Nickname); name != "" {
			if names.Len() > 0 {
				names.WriteString("、")
			}
			names.WriteString(name)
		}
	}
	if names.Len() == 0 && record.Kind == together.KindDouble {
		names.WriteString("匿名用户")
	}
	if names.Len() > 0 {
		return kind + "  " + names.String()
	}
	return kind
}

func historyRoomItem(record together.RoomRecord) model.MenuItem {
	details := []string{record.Started.Format("2006-01-02 15:04")}
	if record.Duration > 0 {
		minutes := int(record.Duration / time.Minute)
		switch {
		case minutes == 0:
			details = append(details, "不足1分钟")
		case minutes < 60:
			details = append(details, fmt.Sprintf("%d分钟", minutes))
		default:
			details = append(details, fmt.Sprintf("%d小时%d分钟", minutes/60, minutes%60))
		}
	}
	if record.Songs > 0 {
		details = append(details, fmt.Sprintf("%d首歌", record.Songs))
	}
	return model.MenuItem{Title: historyRoomTitle(record), Subtitle: strings.Join(details, " · ")}
}
