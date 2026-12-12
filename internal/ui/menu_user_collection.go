package ui

import "github.com/anhoder/foxful-cli/model"

type UserCollectionMenu struct {
	baseMenu
	menus    []model.MenuItem
	menuList []Menu
}

func NewUserCollectionMenu(base baseMenu) *UserCollectionMenu {
	menu := &UserCollectionMenu{
		baseMenu: base,
		menus: []model.MenuItem{
			{Title: "我的专辑收藏"},
			{Title: "我的歌手收藏"},
			{Title: "我的播客收藏"},
			{Title: "我的广播收藏"},
			{Title: "RSS 播客"},
		},
		menuList: []Menu{
			NewAlbumSubscribeListMenu(base),
			NewArtistsSubscribeListMenu(base),
			NewDjSubListMenu(base),
			NewBroadcastCollectedMenu(base),
			NewRSSPodcastCollectionMenu(base),
		},
	}

	return menu
}

func (m *UserCollectionMenu) GetMenuKey() string {
	return "user_collect"
}

func (m *UserCollectionMenu) MenuViews() []model.MenuItem {
	return m.menus
}

func (m *UserCollectionMenu) SubMenu(_ *model.App, index int) model.Menu {
	if index >= len(m.menuList) {
		return nil
	}

	return m.menuList[index]
}
