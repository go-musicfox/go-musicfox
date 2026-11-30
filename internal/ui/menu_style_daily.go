package ui

import (
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/anhoder/foxful-cli/model"

	ne "github.com/go-musicfox/go-musicfox/internal/netease"
	"github.com/go-musicfox/go-musicfox/internal/structs"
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

func (m *DailyStyleRecommendMenu) FormatMenuItem(item *model.MenuItem) {
	item.Subtitle = model.T(MsgStyleRecommendHint)
}

func (m *DailyStyleRecommendMenu) MenuViews() []model.MenuItem {
	return m.menus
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
		ID:    "style:daily_config",
		Label: iconTune + model.T(MsgStylePreference),
	}
	return append([]model.ContextMenuItem{preference, {Separator: true}}, items...)
}

func (m *DailyStyleRecommendMenu) ContextMenuAction(a *model.App, index int, item model.ContextMenuItem) (model.Page, tea.Cmd) {
	if item.ID == "style:daily_config" {
		if page := a.MustMain().EnterMenu(NewStyleDailyConfigMenu(m.baseMenu, m), &model.MenuItem{Title: model.T(MsgStylePreference)}); page != nil {
			return page, a.RerenderCmd(true)
		}
		return nil, a.RerenderCmd(true)
	}
	return m.baseMenu.ContextMenuAction(a, index, item)
}

func (m *DailyStyleRecommendMenu) reset() {
	m.songs = nil
	m.menus = nil
	m.fetchTime = time.Time{}
}

// StyleDailyConfigMenu toggles and saves the daily style preference.
type StyleDailyConfigMenu struct {
	baseMenu
	origin     *DailyStyleRecommendMenu
	menus      []model.MenuItem
	tags       []ne.StyleRecommendTag
	selected   map[int64]bool
	categoryID int64
	loaded     bool
}

func NewStyleDailyConfigMenu(base baseMenu, origin *DailyStyleRecommendMenu) *StyleDailyConfigMenu {
	return &StyleDailyConfigMenu{
		baseMenu: base,
		origin:   origin,
		selected: make(map[int64]bool),
		menus:    []model.MenuItem{{Title: model.T(MsgStylePreferenceSave)}},
	}
}

func (m *StyleDailyConfigMenu) GetMenuKey() string {
	return "style_daily_config"
}

func (m *StyleDailyConfigMenu) MenuViews() []model.MenuItem {
	return m.menus
}

func (m *StyleDailyConfigMenu) BeforeEnterMenuHook() model.Hook {
	return func(main *model.Main) (bool, model.Page) {
		if _struct.CheckUserInfo(m.netease.user) == _struct.NeedLogin {
			return false, styleLoginPage(m.netease, main)
		}
		if m.loaded {
			return true, nil
		}

		cfg, code := ne.FetchStyleRecommendConfig()
		if code == _struct.NeedLogin {
			return false, styleLoginPage(m.netease, main)
		}
		if code != _struct.Success {
			notifyStyleLoadFailed()
			return false, nil
		}
		for _, category := range cfg.Categories {
			m.tags = append(m.tags, category.Tags...)
		}
		m.categoryID = cfg.CategoryID
		for _, id := range cfg.SelectedTagIDs {
			m.selected[id] = true
		}

		m.buildMenus()
		m.loaded = true
		return true, nil
	}
}

func (m *StyleDailyConfigMenu) Action(app *model.App, index int) (model.Page, tea.Cmd) {
	if index == 0 {
		m.save(app)
		return nil, nil
	}
	tagIndex := index - 1
	if tagIndex < 0 || tagIndex >= len(m.tags) {
		return nil, nil
	}
	tag := m.tags[tagIndex]
	if m.selected[tag.TagID] {
		delete(m.selected, tag.TagID)
		if len(m.selected) == 0 {
			m.categoryID = 0
		}
	} else {
		if m.categoryID != 0 && m.categoryID != tag.CategoryID {
			m.selected = make(map[int64]bool)
		}
		m.selected[tag.TagID] = true
		m.categoryID = tag.CategoryID
	}
	m.buildMenus()
	app.MustMain().RefreshMenuList()
	return nil, app.RerenderCmd(true)
}

func (m *StyleDailyConfigMenu) buildMenus() {
	menus := make([]model.MenuItem, 0, len(m.tags)+1)
	menus = append(menus, model.MenuItem{Title: model.T(MsgStylePreferenceSave)})
	for _, tag := range m.tags {
		mark := "[ ] "
		if m.selected[tag.TagID] {
			mark = "[x] "
		}
		menus = append(menus, model.MenuItem{
			Title:    mark + _struct.ReplaceSpecialStr(tag.Name),
			Subtitle: _struct.ReplaceSpecialStr(tag.CategoryName),
		})
	}
	m.menus = menus
}

func (m *StyleDailyConfigMenu) save(app *model.App) {
	tagIDs := make([]int64, 0, len(m.selected))
	for _, tag := range m.tags {
		if m.selected[tag.TagID] {
			tagIDs = append(tagIDs, tag.TagID)
		}
	}

	code, message := ne.SaveStyleRecommend(tagIDs, m.categoryID)
	if code == _struct.NeedLogin {
		notify.Notify(notify.NotifyContent{
			Title: model.T(MsgStylePreferenceNeedLogin),
			Level: notify.ToastError,
		})
		return
	}
	if code != _struct.Success {
		if message == "" {
			message = model.T(MsgStylePreferenceFailed)
		}
		notify.Notify(notify.NotifyContent{
			Title: message,
			Level: notify.ToastError,
		})
		return
	}

	notify.Notify(notify.NotifyContent{
		Title: model.T(MsgStylePreferenceSaved),
		Level: notify.ToastSuccess,
	})
	if m.origin != nil {
		m.origin.reset()
	}
	main := app.MustMain()
	main.BackMenu()
	main.RefreshMenuWithLoading()
}
