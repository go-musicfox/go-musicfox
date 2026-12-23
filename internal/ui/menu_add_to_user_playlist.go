package ui

import (
	"fmt"
	"strconv"

	tea "charm.land/bubbletea/v2"
	"github.com/anhoder/foxful-cli/model"
	"github.com/buger/jsonparser"
	"github.com/go-musicfox/netease-music/service"

	"github.com/go-musicfox/go-musicfox/internal/structs"
	_struct "github.com/go-musicfox/go-musicfox/utils/struct"
)

type AddToUserPlaylistMenu struct {
	baseMenu
	menus     []model.MenuItem
	playlists []structs.Playlist
	song      structs.Song
	userId    int64
	offset    int
	limit     int
	hasMore   bool
	action    bool // true for add, false for del
	room      *TogetherRoomPage
}

func NewAddToUserPlaylistMenu(base baseMenu, userId int64, song structs.Song, action bool) *AddToUserPlaylistMenu {
	return &AddToUserPlaylistMenu{
		baseMenu: base,
		userId:   userId,
		offset:   0,
		limit:    100,
		action:   action,
		song:     song,
	}
}

func (m *AddToUserPlaylistMenu) enter(main *model.Main) model.Page {
	subtitle := "将「" + m.song.Name + "」加入歌单"
	if !m.action {
		subtitle = "将「" + m.song.Name + "」从歌单中删除"
	}
	return main.EnterMenu(m, &model.MenuItem{Title: model.T(MsgMenuMyPlaylists), Subtitle: subtitle})
}

func (m *AddToUserPlaylistMenu) Action(a *model.App, index int) (model.Page, tea.Cmd) {
	if m.room == nil {
		return m.baseMenu.Action(a, index)
	}
	main := a.MustMain()
	if search, ok := main.CurMenu().(*LocalSearchMenu); ok && search.Menu == m {
		main.BackMenu() // Return from filtered results to the original picker.
	}
	if main.CurMenu() != m || index < 0 || index >= len(m.playlists) {
		return nil, nil
	}
	main.SetSelectedIndex(index)
	if page := addSongToUserPlaylist(m.netease, true); page != nil {
		return page, page.Msg
	}
	return main, main.Msg
}

func (m *AddToUserPlaylistMenu) BeforeBackMenuHook() model.Hook {
	if m.room == nil {
		return nil
	}
	return func(main *model.Main) (bool, model.Page) {
		if main.CurMenu() != m {
			return true, nil
		}
		return true, m.room.returnPage()
	}
}

func (m *AddToUserPlaylistMenu) IsSearchable() bool {
	return true
}

func (m *AddToUserPlaylistMenu) GetMenuKey() string {
	return fmt.Sprintf("add_to_user_playlist_%d", m.userId)
}

func (m *AddToUserPlaylistMenu) MenuViews() []model.MenuItem {
	return m.menus
}

func (m *AddToUserPlaylistMenu) Playlists() []structs.Playlist {
	return m.playlists
}

func (m *AddToUserPlaylistMenu) SubMenu(_ *model.App, _ int) model.Menu {
	return nil
}

func (m *AddToUserPlaylistMenu) BeforeEnterMenuHook() model.Hook {
	return func(main *model.Main) (bool, model.Page) {
		// 等于0，获取当前用户歌单
		if m.userId == CurUser && _struct.CheckUserInfo(m.netease.user) == _struct.NeedLogin {
			page, _ := m.netease.ToLoginPage(EnterMenuCallback(main))
			return false, page
		}

		userId := m.userId
		if m.userId == CurUser {
			// 等于0，获取当前用户歌单
			userId = m.netease.user.UserId
		}

		userPlaylists := service.UserPlaylistService{
			Uid:    strconv.FormatInt(userId, 10),
			Limit:  strconv.Itoa(m.limit),
			Offset: strconv.Itoa(m.offset),
		}
		code, response := userPlaylists.UserPlaylist()
		codeType := _struct.CheckCode(code)
		if codeType == _struct.NeedLogin {
			callback := EnterMenuCallback(main)
			if m.room != nil {
				callback = m.room.returnPage
			}
			page, _ := m.netease.ToLoginPage(callback)
			return false, page
		} else if codeType != _struct.Success {
			return false, nil
		}

		var menus []model.MenuItem
		m.playlists = _struct.GetPlaylists(response)
		for _, playlist := range m.playlists {
			menus = append(menus, model.MenuItem{Title: _struct.ReplaceSpecialStr(playlist.Name)})
		}
		m.menus = menus

		// 是否有更多
		if hasMore, err := jsonparser.GetBoolean(response, "more"); err == nil {
			m.hasMore = hasMore
		}

		return true, nil
	}
}

func (m *AddToUserPlaylistMenu) BottomOutHook() model.Hook {
	if !m.hasMore {
		return nil
	}
	return func(main *model.Main) (bool, model.Page) {
		userId := m.userId
		if m.userId == CurUser {
			// 等于0，获取当前用户歌单
			userId = m.netease.user.UserId
		}

		m.offset = m.offset + len(m.menus)
		userPlaylists := service.UserPlaylistService{
			Uid:    strconv.FormatInt(userId, 10),
			Limit:  strconv.Itoa(m.limit),
			Offset: strconv.Itoa(m.offset),
		}
		code, response := userPlaylists.UserPlaylist()
		codeType := _struct.CheckCode(code)
		if codeType == _struct.NeedLogin {
			page, _ := m.netease.ToLoginPage(nil)
			return false, page
		} else if codeType != _struct.Success {
			return false, nil
		}

		list := _struct.GetPlaylists(response)
		for _, playlist := range list {
			m.menus = append(m.menus, model.MenuItem{Title: _struct.ReplaceSpecialStr(playlist.Name)})
		}

		m.playlists = append(m.playlists, list...)

		// 是否有更多
		if hasMore, err := jsonparser.GetBoolean(response, "more"); err == nil {
			m.hasMore = hasMore
		}

		return true, nil
	}
}
