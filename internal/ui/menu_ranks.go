package ui

import (
	"fmt"

	"github.com/anhoder/foxful-cli/model"

	"github.com/go-musicfox/go-musicfox/internal/netease"
	"github.com/go-musicfox/go-musicfox/internal/structs"
	"github.com/go-musicfox/go-musicfox/utils/notify"
	_struct "github.com/go-musicfox/go-musicfox/utils/struct"
)

type RanksMenu struct {
	baseMenu
	menus []model.MenuItem
	ranks []structs.Rank
}

func NewRanksMenu(base baseMenu) *RanksMenu {
	return &RanksMenu{
		baseMenu: base,
	}
}

func (m *RanksMenu) IsSearchable() bool {
	return true
}

func (m *RanksMenu) GetMenuKey() string {
	return "ranks"
}

func (m *RanksMenu) MenuViews() []model.MenuItem {
	return m.menus
}

func (m *RanksMenu) SubMenu(_ *model.App, index int) model.Menu {
	if index < 0 || index >= len(m.ranks) {
		return nil
	}

	return NewRankDetailMenu(m.baseMenu, m.ranks[index].Id)
}

func (m *RanksMenu) BeforeEnterMenuHook() model.Hook {
	return func(main *model.Main) (bool, model.Page) {
		if len(m.menus) > 0 && len(m.ranks) > 0 {
			return true, nil
		}

		ranks, code := netease.FetchRanks()
		if code == _struct.NeedLogin {
			page, _ := m.netease.ToLoginPage(EnterMenuCallback(main))
			return false, page
		}
		if code != _struct.Success {
			notifyRankLoadFailed()
			return false, nil
		}

		var menus []model.MenuItem
		m.ranks = ranks
		for _, rank := range m.ranks {
			var frequency string
			if rank.Frequency != "" {
				frequency = fmt.Sprintf("[%s]", rank.Frequency)
			}
			menus = append(menus, model.MenuItem{Title: _struct.ReplaceSpecialStr(rank.Name), Subtitle: frequency})
		}
		m.menus = menus
		if len(m.ranks) == 0 {
			notify.Notify(notify.NotifyContent{Title: model.T(MsgRankEmpty), Level: notify.ToastWarning})
		}

		return true, nil
	}
}

func notifyRankLoadFailed() {
	notify.Notify(notify.NotifyContent{Title: model.T(MsgRankLoadFailed), Level: notify.ToastError})
}
