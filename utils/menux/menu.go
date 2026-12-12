// Package menux builds menu items from API models.
package menux

import (
	"fmt"
	"strings"
	"time"

	"github.com/anhoder/foxful-cli/model"

	ds "github.com/go-musicfox/go-musicfox/internal/structs"
	_struct "github.com/go-musicfox/go-musicfox/utils/struct"
)

// GetViewFromSongs 从歌曲列表获取View
func GetViewFromSongs(songs []ds.Song) []model.MenuItem {
	var menus []model.MenuItem
	for _, song := range songs {
		subtitle := ""
		if (song.DjRadioEpisodeId != 0 || song.RSS != nil) && song.PublishTime > 0 {
			subtitle = time.UnixMilli(song.PublishTime).In(time.Local).Format("2006-01-02")
		} else {
			subtitle = song.ArtistName()
		}
		menus = append(menus, model.MenuItem{Title: _struct.ReplaceSpecialStr(song.Name), Subtitle: _struct.ReplaceSpecialStr(subtitle)})
	}

	return menus
}

// GetViewFromAlbums 从歌曲列表获取View
func GetViewFromAlbums(albums []ds.Album) []model.MenuItem {
	var menus []model.MenuItem
	for _, album := range albums {
		var artists []string
		for _, artist := range album.Artists {
			artists = append(artists, artist.Name)
		}
		artistsStr := fmt.Sprintf("[%s]", strings.Join(artists, ","))
		menus = append(menus, model.MenuItem{Title: _struct.ReplaceSpecialStr(album.Name), Subtitle: _struct.ReplaceSpecialStr(artistsStr)})
	}

	return menus
}

// GetViewFromPlaylists 从歌单列表获取View
func GetViewFromPlaylists(playlists []ds.Playlist) []model.MenuItem {
	var menus []model.MenuItem
	for _, playlist := range playlists {
		menus = append(menus, model.MenuItem{Title: _struct.ReplaceSpecialStr(playlist.Name)})
	}

	return menus
}

// GetViewFromArtists 从歌手列表获取View
func GetViewFromArtists(artists []ds.Artist) []model.MenuItem {
	var menus []model.MenuItem
	for _, artist := range artists {
		menus = append(menus, model.MenuItem{Title: _struct.ReplaceSpecialStr(artist.Name)})
	}

	return menus
}

// GetViewFromUsers 用户列表获取View
func GetViewFromUsers(users []ds.User) []model.MenuItem {
	var menus []model.MenuItem
	for _, user := range users {
		menus = append(menus, model.MenuItem{Title: _struct.ReplaceSpecialStr(user.Nickname)})
	}

	return menus
}

// GetViewFromDjRadios DjRadio列表获取View
func GetViewFromDjRadios(radios []ds.DjRadio) []model.MenuItem {
	var menus []model.MenuItem
	for _, radio := range radios {
		var dj string
		if radio.Dj.Nickname != "" {
			dj = fmt.Sprintf("[%s]", radio.Dj.Nickname)
		}
		menus = append(menus, model.MenuItem{Title: _struct.ReplaceSpecialStr(radio.Name), Subtitle: _struct.ReplaceSpecialStr(dj)})
	}

	return menus
}

// GetViewFromDjCate 分类列表获取View
func GetViewFromDjCate(categories []ds.DjCategory) []model.MenuItem {
	var menus []model.MenuItem
	for _, category := range categories {
		menus = append(menus, model.MenuItem{Title: _struct.ReplaceSpecialStr(category.Name)})
	}

	return menus
}

// GetViewFromBroadcastChannels 广播频道列表获取View
func GetViewFromBroadcastChannels(channels []ds.BroadcastChannel) []model.MenuItem {
	menus := make([]model.MenuItem, 0, len(channels))
	for _, channel := range channels {
		menus = append(menus, model.MenuItem{
			Title:    _struct.ReplaceSpecialStr(channel.Name),
			Subtitle: _struct.ReplaceSpecialStr(channel.RegionName),
		})
	}
	return menus
}

// GetViewFromDifmChannels 音乐电台频道列表获取View
func GetViewFromDifmChannels(channels []ds.DifmChannel) []model.MenuItem {
	menus := make([]model.MenuItem, 0, len(channels))
	for _, channel := range channels {
		subtitle := channel.StyleChineseName
		if subtitle == "" {
			subtitle = channel.StyleName
		}
		menus = append(menus, model.MenuItem{
			Title:    _struct.ReplaceSpecialStr(channel.Name),
			Subtitle: _struct.ReplaceSpecialStr(subtitle),
		})
	}
	return menus
}

// GetViewFromVoicelists 播客列表获取View
func GetViewFromVoicelists(voicelists []ds.Voicelist) []model.MenuItem {
	menus := make([]model.MenuItem, 0, len(voicelists))
	for _, voicelist := range voicelists {
		subtitle := voicelist.Creator
		if subtitle == "" {
			subtitle = voicelist.Category
		}
		menus = append(menus, model.MenuItem{
			Title:    _struct.ReplaceSpecialStr(voicelist.Name),
			Subtitle: _struct.ReplaceSpecialStr(subtitle),
		})
	}
	return menus
}
