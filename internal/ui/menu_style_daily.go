package ui

import (
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/anhoder/foxful-cli/model"

	ne "github.com/go-musicfox/go-musicfox/internal/netease"
	"github.com/go-musicfox/go-musicfox/internal/structs"
	"github.com/go-musicfox/go-musicfox/internal/symbol"
	"github.com/go-musicfox/go-musicfox/utils/menux"
	"github.com/go-musicfox/go-musicfox/utils/notify"
	_struct "github.com/go-musicfox/go-musicfox/utils/struct"
	"github.com/go-musicfox/go-musicfox/utils/timex"
)

// DailyStyleRecommendMenu lists the account's daily style recommendation.
type DailyStyleRecommendMenu struct {
	baseMenu
	menus     []model.MenuItem
	songs     []structs.Song
	fetchTime time.Time
}

func NewDailyStyleRecommendMenu(base baseMenu) *DailyStyleRecommendMenu {
	return &DailyStyleRecommendMenu{baseMenu: base}
}

func (m *DailyStyleRecommendMenu) IsSearchable() bool {
	return true
}

func (m *DailyStyleRecommendMenu) IsPlayable() bool {
	return true
}

func (m *DailyStyleRecommendMenu) GetMenuKey() string {
	return "daily_style_songs"
}

func (m *DailyStyleRecommendMenu) MenuViews() []model.MenuItem {
	return m.menus
}

// FormatMenuItem is called for the selected main-menu item when entering this
// menu, so the hint appears on the entered menu title rather than the main list.
func (m *DailyStyleRecommendMenu) FormatMenuItem(item *model.MenuItem) {
	item.Subtitle = model.T(MsgStyleRecommendHint)
}

func (m *DailyStyleRecommendMenu) Songs() []structs.Song {
	return m.songs
}

func (m *DailyStyleRecommendMenu) BeforeEnterMenuHook() model.Hook {
	return func(main *model.Main) (bool, model.Page) {
		if _struct.CheckUserInfo(m.netease.user) == _struct.NeedLogin {
			return false, styleLoginPage(m.netease, main)
		}

		now := time.Now()
		if len(m.menus) > 0 && len(m.songs) > 0 && timex.IsSameDate(m.fetchTime, now) {
			return true, nil
		}

		songs, code := ne.FetchStyleRecommendSongs()
		if code == _struct.NeedLogin {
			return false, styleLoginPage(m.netease, main)
		}
		if code != _struct.Success {
			notifyStyleLoadFailed()
			return false, nil
		}
		if len(songs) == 0 {
			notify.Notify(notify.NotifyContent{
				Title: model.T(MsgStyleDailyEmpty),
				Level: notify.ToastWarning,
			})
			return false, nil
		}

		m.songs = songs
		m.menus = menux.GetViewFromSongs(songs)
		m.fetchTime = now
		return true, nil
	}
}

func (m *DailyStyleRecommendMenu) ContextMenuItems(a *model.App, index int) []model.ContextMenuItem {
	items := m.baseMenu.ContextMenuItems(a, index)
	if _struct.CheckUserInfo(m.netease.user) != _struct.Success {
		return items
	}
	preference := model.ContextMenuItem{
		ID:       "style:daily_config",
		Label:    actionIconPrefix(symbol.Controls) + model.T(MsgStylePreference),
		Navigate: true,
	}
	return append([]model.ContextMenuItem{preference, {Separator: true}}, items...)
}

func (m *DailyStyleRecommendMenu) ContextMenuAction(a *model.App, index int, item model.ContextMenuItem) (model.Page, tea.Cmd) {
	if item.ID == "style:daily_config" {
		return openStylePreferencePage(m.netease, m), nil
	}
	return m.baseMenu.ContextMenuAction(a, index, item)
}

func (m *DailyStyleRecommendMenu) reset() {
	m.songs = nil
	m.menus = nil
	m.fetchTime = time.Time{}
}

// openStylePreferencePage loads the style config first, then shows the custom
// preference page. Browsing/editing the config requires a valid login.
func openStylePreferencePage(n *Netease, origin *DailyStyleRecommendMenu) model.Page {
	login := func() model.Page {
		page, _ := n.ToLoginPage(func() model.Page {
			return openStylePreferencePage(n, origin)
		})
		return page
	}
	if _struct.CheckUserInfo(n.user) == _struct.NeedLogin {
		return login()
	}

	coreLogic := func(n *Netease) model.Page {
		cfg, code := ne.FetchStyleRecommendConfig()
		if code == _struct.NeedLogin {
			return login()
		}
		if code != _struct.Success {
			notifyStyleLoadFailed()
			return nil
		}
		if len(cfg.Categories) == 0 {
			notifyStyleEmpty()
			return nil
		}
		page := NewStylePreferencePage(n, origin, cfg)
		n.coverRenderer.ClearDisplayed()
		return page
	}
	return NewOperation(n, coreLogic).ShowLoading().Execute()
}
