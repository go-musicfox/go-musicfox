package ui

import (
	"fmt"

	"github.com/anhoder/foxful-cli/model"

	ne "github.com/go-musicfox/go-musicfox/internal/netease"
	"github.com/go-musicfox/go-musicfox/internal/structs"
	"github.com/go-musicfox/go-musicfox/utils/menux"
	_struct "github.com/go-musicfox/go-musicfox/utils/struct"
)

// StyleDetailMenu exposes the song, playlist and artist lists of one style.
type StyleDetailMenu struct {
	baseMenu
	tagID  int64
	menus  []model.MenuItem
	detail structs.StyleDetail
	loaded bool
}

func NewStyleDetailMenu(base baseMenu, tagID int64) *StyleDetailMenu {
	return &StyleDetailMenu{
		baseMenu: base,
		tagID:    tagID,
		menus: []model.MenuItem{
			{Title: model.T(MsgStyleSongs)},
			{Title: model.T(MsgStylePlaylists)},
			{Title: model.T(MsgStyleArtists)},
		},
	}
}

func (m *StyleDetailMenu) GetMenuKey() string {
	return fmt.Sprintf("style_detail_%d", m.tagID)
}

func (m *StyleDetailMenu) MenuViews() []model.MenuItem {
	return m.menus
}

func (m *StyleDetailMenu) SubMenu(_ *model.App, index int) model.Menu {
	switch index {
	case 0:
		return NewStyleSongMenu(m.baseMenu, m.tagID)
	case 1:
		return NewStylePlaylistMenu(m.baseMenu, m.tagID)
	case 2:
		return NewStyleArtistMenu(m.baseMenu, m.tagID)
	}
	return nil
}

func (m *StyleDetailMenu) BeforeEnterMenuHook() model.Hook {
	return func(main *model.Main) (bool, model.Page) {
		if m.loaded {
			return true, nil
		}
		detail, code := ne.FetchStyleDetail(m.tagID)
		if code == _struct.NeedLogin {
			return false, styleLoginPage(m.netease, main)
		}
		if code == _struct.Success && detail.Id != 0 {
			m.detail = detail
			m.applyDetail()
		}
		m.loaded = true
		return true, nil
	}
}

func (m *StyleDetailMenu) applyDetail() {
	if m.detail.SongNum != "" {
		m.menus[0].Subtitle = m.detail.SongNum
	}
	if m.detail.ArtistNum != "" {
		m.menus[2].Subtitle = m.detail.ArtistNum
	}
}

// StyleSongMenu lists and plays songs of one style.
type StyleSongMenu struct {
	baseMenu
	tagID   int64
	menus   []model.MenuItem
	songs   []structs.Song
	cursor  int64
	hasMore bool
	loading bool
	seen    map[int64]struct{}
}

func NewStyleSongMenu(base baseMenu, tagID int64) *StyleSongMenu {
	return &StyleSongMenu{
		baseMenu: base,
		tagID:    tagID,
		seen:     make(map[int64]struct{}),
	}
}

func (m *StyleSongMenu) IsSearchable() bool {
	return true
}

func (m *StyleSongMenu) IsPlayable() bool {
	return true
}

func (m *StyleSongMenu) GetMenuKey() string {
	return fmt.Sprintf("style_songs_%d", m.tagID)
}

func (m *StyleSongMenu) MenuViews() []model.MenuItem {
	return m.menus
}

func (m *StyleSongMenu) Songs() []structs.Song {
	return m.songs
}

func (m *StyleSongMenu) BeforeEnterMenuHook() model.Hook {
	return func(main *model.Main) (bool, model.Page) {
		if len(m.songs) > 0 {
			return true, nil
		}
		return m.load(main, 0)
	}
}

func (m *StyleSongMenu) BottomOutHook() model.Hook {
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

func (m *StyleSongMenu) load(main *model.Main, cursor int64) (bool, model.Page) {
	if m.loading {
		return false, nil
	}
	m.loading = true
	defer func() { m.loading = false }()

	page, code := ne.FetchStyleSongs(m.tagID, cursor)
	if code == _struct.NeedLogin {
		return false, styleLoginPage(m.netease, main)
	}
	if code != _struct.Success {
		notifyStyleLoadFailed()
		return false, nil
	}

	if cursor == 0 {
		m.songs = nil
		m.menus = nil
		m.seen = make(map[int64]struct{})
	}

	newSongs := make([]structs.Song, 0, len(page.Items))
	for _, song := range page.Items {
		if _, ok := m.seen[song.Id]; ok {
			continue
		}
		m.seen[song.Id] = struct{}{}
		newSongs = append(newSongs, song)
	}
	if len(newSongs) > 0 {
		m.songs = append(m.songs, newSongs...)
		m.menus = append(m.menus, menux.GetViewFromSongs(newSongs)...)
	}

	m.cursor = page.NextCursor
	m.hasMore = page.More
	if len(newSongs) == 0 && len(page.Items) > 0 {
		m.hasMore = false
	}
	if len(m.songs) == 0 {
		notifyStyleEmpty()
	}
	return true, nil
}
