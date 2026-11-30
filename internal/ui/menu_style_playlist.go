package ui

import (
	"fmt"

	"github.com/anhoder/foxful-cli/model"

	ne "github.com/go-musicfox/go-musicfox/internal/netease"
	"github.com/go-musicfox/go-musicfox/internal/structs"
	"github.com/go-musicfox/go-musicfox/utils/menux"
	_struct "github.com/go-musicfox/go-musicfox/utils/struct"
)

// StylePlaylistMenu lists playlists belonging to one style.
type StylePlaylistMenu struct {
	baseMenu
	tagID     int64
	menus     []model.MenuItem
	playlists []structs.Playlist
	cursor    int64
	hasMore   bool
	loading   bool
	seen      map[int64]struct{}
}

func NewStylePlaylistMenu(base baseMenu, tagID int64) *StylePlaylistMenu {
	return &StylePlaylistMenu{
		baseMenu: base,
		tagID:    tagID,
		seen:     make(map[int64]struct{}),
	}
}

func (m *StylePlaylistMenu) IsSearchable() bool {
	return true
}

func (m *StylePlaylistMenu) GetMenuKey() string {
	return fmt.Sprintf("style_playlists_%d", m.tagID)
}

func (m *StylePlaylistMenu) MenuViews() []model.MenuItem {
	return m.menus
}

func (m *StylePlaylistMenu) Playlists() []structs.Playlist {
	return m.playlists
}

func (m *StylePlaylistMenu) SubMenu(_ *model.App, index int) model.Menu {
	if index < 0 || index >= len(m.playlists) {
		return nil
	}
	return NewPlaylistDetailMenu(m.baseMenu, m.playlists[index].Id)
}

func (m *StylePlaylistMenu) BeforeEnterMenuHook() model.Hook {
	return func(main *model.Main) (bool, model.Page) {
		if len(m.playlists) > 0 {
			return true, nil
		}
		return m.load(main, 0)
	}
}

func (m *StylePlaylistMenu) BottomOutHook() model.Hook {
	if !m.hasMore {
		return nil
	}
	return func(main *model.Main) (bool, model.Page) {
		if m.loading {
			return false, nil
		}
		return m.load(main, m.cursor)
	}
}

func (m *StylePlaylistMenu) load(main *model.Main, cursor int64) (bool, model.Page) {
	if m.loading {
		return false, nil
	}
	m.loading = true
	defer func() { m.loading = false }()

	page, code := ne.FetchStylePlaylists(m.tagID, cursor)
	if code == _struct.NeedLogin {
		return false, styleLoginPage(m.netease, main)
	}
	if code != _struct.Success {
		notifyStyleLoadFailed()
		return false, nil
	}

	if cursor == 0 {
		m.playlists = nil
		m.menus = nil
		m.seen = make(map[int64]struct{})
	}

	newPlaylists := make([]structs.Playlist, 0, len(page.Items))
	for _, playlist := range page.Items {
		if _, ok := m.seen[playlist.Id]; ok {
			continue
		}
		m.seen[playlist.Id] = struct{}{}
		newPlaylists = append(newPlaylists, playlist)
	}
	if len(newPlaylists) > 0 {
		m.playlists = append(m.playlists, newPlaylists...)
		m.menus = append(m.menus, menux.GetViewFromPlaylists(newPlaylists)...)
	}

	m.cursor = page.NextCursor
	m.hasMore = page.More
	if len(newPlaylists) == 0 && len(page.Items) > 0 {
		m.hasMore = false
	}
	if cursor == 0 && len(m.playlists) == 0 {
		notifyStyleEmpty()
	}
	return true, nil
}
