package ui

import (
	"fmt"

	"github.com/anhoder/foxful-cli/model"

	ne "github.com/go-musicfox/go-musicfox/internal/netease"
	"github.com/go-musicfox/go-musicfox/internal/structs"
	"github.com/go-musicfox/go-musicfox/utils/menux"
	_struct "github.com/go-musicfox/go-musicfox/utils/struct"
)

// StyleArtistMenu lists artists belonging to one style.
type StyleArtistMenu struct {
	baseMenu
	tagID   int64
	menus   []model.MenuItem
	artists []structs.Artist
	cursor  int64
	hasMore bool
	loading bool
	seen    map[int64]struct{}
}

func NewStyleArtistMenu(base baseMenu, tagID int64) *StyleArtistMenu {
	return &StyleArtistMenu{
		baseMenu: base,
		tagID:    tagID,
		seen:     make(map[int64]struct{}),
	}
}

func (m *StyleArtistMenu) IsSearchable() bool {
	return true
}

func (m *StyleArtistMenu) GetMenuKey() string {
	return fmt.Sprintf("style_artists_%d", m.tagID)
}

func (m *StyleArtistMenu) MenuViews() []model.MenuItem {
	return m.menus
}

func (m *StyleArtistMenu) Artists() []structs.Artist {
	return m.artists
}

func (m *StyleArtistMenu) SubMenu(_ *model.App, index int) model.Menu {
	if index < 0 || index >= len(m.artists) {
		return nil
	}
	artist := m.artists[index]
	return NewArtistDetailMenu(m.baseMenu, artist.Id, artist.Name)
}

func (m *StyleArtistMenu) BeforeEnterMenuHook() model.Hook {
	return func(main *model.Main) (bool, model.Page) {
		if len(m.artists) > 0 {
			return true, nil
		}
		return m.load(main, 0)
	}
}

func (m *StyleArtistMenu) BottomOutHook() model.Hook {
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

func (m *StyleArtistMenu) load(main *model.Main, cursor int64) (bool, model.Page) {
	if m.loading {
		return false, nil
	}
	m.loading = true
	defer func() { m.loading = false }()

	page, code := ne.FetchStyleArtists(m.tagID, cursor)
	if code == _struct.NeedLogin {
		return false, styleLoginPage(m.netease, main)
	}
	if code != _struct.Success {
		notifyStyleLoadFailed()
		return false, nil
	}

	if cursor == 0 {
		m.artists = nil
		m.menus = nil
		m.seen = make(map[int64]struct{})
	}

	newArtists := make([]structs.Artist, 0, len(page.Items))
	for _, artist := range page.Items {
		if _, ok := m.seen[artist.Id]; ok {
			continue
		}
		m.seen[artist.Id] = struct{}{}
		newArtists = append(newArtists, artist)
	}
	if len(newArtists) > 0 {
		m.artists = append(m.artists, newArtists...)
		m.menus = append(m.menus, menux.GetViewFromArtists(newArtists)...)
	}

	m.cursor = page.NextCursor
	m.hasMore = page.More
	if len(newArtists) == 0 && len(page.Items) > 0 {
		m.hasMore = false
	}
	if cursor == 0 && len(m.artists) == 0 {
		notifyStyleEmpty()
	}
	return true, nil
}
