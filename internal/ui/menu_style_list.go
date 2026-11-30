package ui

import (
	"fmt"

	"github.com/anhoder/foxful-cli/model"

	ne "github.com/go-musicfox/go-musicfox/internal/netease"
	"github.com/go-musicfox/go-musicfox/internal/structs"
	"github.com/go-musicfox/go-musicfox/utils/notify"
	_struct "github.com/go-musicfox/go-musicfox/utils/struct"
)

func notifyStyleLoadFailed() {
	notify.Notify(notify.NotifyContent{
		Title: model.T(MsgStyleLoadFailed),
		Level: notify.ToastError,
	})
}

func notifyStyleEmpty() {
	notify.Notify(notify.NotifyContent{
		Title: model.T(MsgStyleEmpty),
		Level: notify.ToastWarning,
	})
}

func styleLoginPage(n *Netease, main *model.Main) model.Page {
	page, _ := n.ToLoginPage(EnterMenuCallback(main))
	return page
}

func styleTagMenuItem(tag structs.StyleTag) model.MenuItem {
	return model.MenuItem{
		Title:    _struct.ReplaceSpecialStr(tag.Name),
		Subtitle: _struct.ReplaceSpecialStr(tag.EnName),
	}
}

// StyleListMenu lists the top-level style tags.
type StyleListMenu struct {
	baseMenu
	menus  []model.MenuItem
	tags   []structs.StyleTag
	loaded bool
}

func NewStyleListMenu(base baseMenu) *StyleListMenu {
	return &StyleListMenu{baseMenu: base}
}

func (m *StyleListMenu) IsSearchable() bool {
	return true
}

func (m *StyleListMenu) GetMenuKey() string {
	return "style_list"
}

func (m *StyleListMenu) MenuViews() []model.MenuItem {
	return m.menus
}

func (m *StyleListMenu) SubMenu(_ *model.App, index int) model.Menu {
	if index < 0 || index >= len(m.tags) {
		return nil
	}
	tag := m.tags[index]
	if len(tag.Children) > 0 {
		return NewStyleSubListMenu(m.baseMenu, tag)
	}
	return NewStyleDetailMenu(m.baseMenu, tag.Id)
}

func (m *StyleListMenu) BeforeEnterMenuHook() model.Hook {
	return func(main *model.Main) (bool, model.Page) {
		if m.loaded {
			return true, nil
		}
		tags, code := ne.FetchStyleList()
		if code == _struct.NeedLogin {
			return false, styleLoginPage(m.netease, main)
		}
		if code != _struct.Success {
			notifyStyleLoadFailed()
			return false, nil
		}
		m.tags = tags
		m.buildMenus()
		m.loaded = true
		return true, nil
	}
}

func (m *StyleListMenu) buildMenus() {
	m.menus = make([]model.MenuItem, 0, len(m.tags))
	for _, tag := range m.tags {
		m.menus = append(m.menus, styleTagMenuItem(tag))
	}
}

// StyleSubListMenu lists a parent style's children plus an entry for the
// parent itself.
type StyleSubListMenu struct {
	baseMenu
	parent structs.StyleTag
	menus  []model.MenuItem
}

func NewStyleSubListMenu(base baseMenu, parent structs.StyleTag) *StyleSubListMenu {
	menu := &StyleSubListMenu{
		baseMenu: base,
		parent:   parent,
		menus: []model.MenuItem{{
			Title: fmt.Sprintf(model.T(MsgStyleAll), _struct.ReplaceSpecialStr(parent.Name)),
		}},
	}
	for _, child := range parent.Children {
		menu.menus = append(menu.menus, styleTagMenuItem(child))
	}
	return menu
}

func (m *StyleSubListMenu) IsSearchable() bool {
	return true
}

func (m *StyleSubListMenu) GetMenuKey() string {
	return fmt.Sprintf("style_sub_list_%d", m.parent.Id)
}

func (m *StyleSubListMenu) MenuViews() []model.MenuItem {
	return m.menus
}

func (m *StyleSubListMenu) SubMenu(_ *model.App, index int) model.Menu {
	if index == 0 {
		return NewStyleDetailMenu(m.baseMenu, m.parent.Id)
	}
	childIndex := index - 1
	if childIndex < 0 || childIndex >= len(m.parent.Children) {
		return nil
	}
	child := m.parent.Children[childIndex]
	return NewStyleDetailMenu(m.baseMenu, child.Id)
}
