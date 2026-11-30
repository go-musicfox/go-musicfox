package netease

import (
	"encoding/json"
	"strconv"
	"strings"

	"github.com/buger/jsonparser"
	"github.com/go-musicfox/netease-music/service"
	"github.com/go-musicfox/netease-music/util"

	"github.com/go-musicfox/go-musicfox/internal/structs"
	_struct "github.com/go-musicfox/go-musicfox/utils/struct"
)

const stylePageSize = 50

// StylePage is one page of a style-scoped resource list.
type StylePage[T any] struct {
	Items      []T
	Cursor     int64
	NextCursor int64
	Total      int64
	More       bool
}

// StyleRecommendTag is one selectable daily recommendation tag.
type StyleRecommendTag struct {
	CategoryID   int64
	CategoryName string
	TagID        int64
	Name         string
}

// StyleRecommendCategory groups selectable daily recommendation tags.
type StyleRecommendCategory struct {
	ID   int64
	Name string
	Tags []StyleRecommendTag
}

// StyleRecommendConfig is the account's daily style recommendation config.
type StyleRecommendConfig struct {
	Categories     []StyleRecommendCategory
	SelectedTagIDs []int64
	CategoryID     int64
}

// FetchStyleList returns the top-level style tags.
func FetchStyleList() ([]structs.StyleTag, _struct.ResCode) {
	svc := service.StyleListService{}
	rawCode, response := svc.StyleList()
	if code := resolveResponseCode(rawCode, response); code != _struct.Success {
		return nil, code
	}
	return structs.ParseStyleTags(response), _struct.Success
}

// FetchStyleDetail returns a style's metadata.
func FetchStyleDetail(tagID int64) (structs.StyleDetail, _struct.ResCode) {
	svc := service.StyleDetailService{TagId: strconv.FormatInt(tagID, 10)}
	rawCode, response := svc.StyleDetail()
	if code := resolveResponseCode(rawCode, response); code != _struct.Success {
		return structs.StyleDetail{}, code
	}
	detail, err := structs.NewStyleDetail(response)
	if err != nil {
		return structs.StyleDetail{}, _struct.UnknownError
	}
	return detail, _struct.Success
}

// FetchStyleSongs returns one page of songs for a style.
func FetchStyleSongs(tagID, cursor int64) (StylePage[structs.Song], _struct.ResCode) {
	svc := service.StyleSongService{
		TagId:  strconv.FormatInt(tagID, 10),
		Cursor: strconv.FormatInt(cursor, 10),
		Size:   strconv.Itoa(stylePageSize),
		Sort:   "0",
	}
	rawCode, response := svc.StyleSong()
	if code := resolveResponseCode(rawCode, response); code != _struct.Success {
		return StylePage[structs.Song]{}, code
	}
	return parseStyleSongPage(response, cursor), _struct.Success
}

// FetchStylePlaylists returns one page of playlists for a style.
func FetchStylePlaylists(tagID, cursor int64) (StylePage[structs.Playlist], _struct.ResCode) {
	svc := service.StylePlaylistService{
		TagId:  strconv.FormatInt(tagID, 10),
		Cursor: strconv.FormatInt(cursor, 10),
		Size:   strconv.Itoa(stylePageSize),
	}
	rawCode, response := svc.StylePlaylist()
	if code := resolveResponseCode(rawCode, response); code != _struct.Success {
		return StylePage[structs.Playlist]{}, code
	}
	return parseStylePlaylistPage(response, cursor), _struct.Success
}

// FetchStyleArtists returns one page of artists for a style.
func FetchStyleArtists(tagID, cursor int64) (StylePage[structs.Artist], _struct.ResCode) {
	svc := service.StyleArtistService{
		TagId:  strconv.FormatInt(tagID, 10),
		Cursor: strconv.FormatInt(cursor, 10),
		Size:   strconv.Itoa(stylePageSize),
	}
	rawCode, response := svc.StyleArtist()
	if code := resolveResponseCode(rawCode, response); code != _struct.Success {
		return StylePage[structs.Artist]{}, code
	}
	return parseStyleArtistPage(response, cursor), _struct.Success
}

// FetchStyleRecommendSongs returns the account's daily style recommendation.
func FetchStyleRecommendSongs() ([]structs.Song, _struct.ResCode) {
	rawCode, response := createStyleRecommendRequest("/homepage/category/daily/song/list", nil)
	if code := resolveStyleRecommendCode(rawCode, response); code != _struct.Success {
		return nil, code
	}
	return parseStyleRecommendSongs(response), _struct.Success
}

// FetchStyleRecommendConfig returns the account's daily style config and the
// currently selected tags (reported by the daily style song response).
func FetchStyleRecommendConfig() (StyleRecommendConfig, _struct.ResCode) {
	rawCode, response := createStyleRecommendRequest("/homepage/daily/song/config/get", nil)
	if code := resolveStyleRecommendCode(rawCode, response); code != _struct.Success {
		return StyleRecommendConfig{}, code
	}
	cfg := parseStyleRecommendConfig(response)

	selCode, selResponse := createStyleRecommendRequest("/homepage/category/daily/song/list", nil)
	if resolveStyleRecommendCode(selCode, selResponse) == _struct.Success {
		cfg.SelectedTagIDs, cfg.CategoryID = parseStyleRecommendSelection(selResponse)
	}
	return cfg, _struct.Success
}

// SaveStyleRecommend persists the daily style config.
func SaveStyleRecommend(tagIDs []int64, categoryID int64) (_struct.ResCode, string) {
	tags := make([]int64, 0, len(tagIDs))
	tags = append(tags, tagIDs...)
	payload, _ := json.Marshal(map[string]any{
		"tagIds":     tags,
		"categoryId": categoryID,
	})
	rawCode, response := createStyleRecommendRequest("/homepage/daily/song/tag/save", map[string]string{
		"tags": string(payload),
	})
	return resolveStyleRecommendCode(rawCode, response), responseMessage(response)
}

// createStyleRecommendRequest uses weapi: the recommend-category endpoints
// return 301 "系统错误" under xeapi but work under weapi.
func createStyleRecommendRequest(path string, data map[string]string) (float64, []byte) {
	if data == nil {
		data = make(map[string]string)
	}
	code, response, _ := util.CreateRequest("POST", "https://music.163.com/weapi"+path, data, &util.Options{Crypto: "weapi"})
	return code, response
}

// resolveStyleRecommendCode avoids treating xeapi-style 301 "系统错误" as an
// expired login. Only messages that explicitly mention login redirect to auth.
func resolveStyleRecommendCode(rawCode float64, response []byte) _struct.ResCode {
	code := resolveResponseCode(rawCode, response)
	if code == _struct.NeedLogin {
		message, _ := jsonparser.GetString(response, "message")
		if !strings.Contains(message, "登录") {
			return _struct.UnknownError
		}
	}
	return code
}

func parseStyleSongPage(response []byte, cursor int64) StylePage[structs.Song] {
	page := StylePage[structs.Song]{Cursor: cursor}
	_, _ = jsonparser.ArrayEach(response, func(value []byte, _ jsonparser.ValueType, _ int, _ error) {
		if song, err := structs.NewSongFromShortNameSongsJson(value); err == nil {
			page.Items = append(page.Items, song)
		}
	}, "data", "songs")
	page.NextCursor, page.Total, page.More = parseStylePageMeta(response, cursor, len(page.Items))
	return page
}

func parseStylePlaylistPage(response []byte, cursor int64) StylePage[structs.Playlist] {
	page := StylePage[structs.Playlist]{Cursor: cursor}
	_, _ = jsonparser.ArrayEach(response, func(value []byte, _ jsonparser.ValueType, _ int, _ error) {
		if playlist, err := structs.NewPlaylistFromJson(value); err == nil {
			page.Items = append(page.Items, playlist)
		}
	}, "data", "playlist")
	page.NextCursor, page.Total, page.More = parseStylePageMeta(response, cursor, len(page.Items))
	return page
}

func parseStyleArtistPage(response []byte, cursor int64) StylePage[structs.Artist] {
	page := StylePage[structs.Artist]{Cursor: cursor}
	_, _ = jsonparser.ArrayEach(response, func(value []byte, _ jsonparser.ValueType, _ int, _ error) {
		if artist, err := structs.NewArtist(value); err == nil {
			page.Items = append(page.Items, artist)
		}
	}, "data", "artists")
	page.NextCursor, page.Total, page.More = parseStylePageMeta(response, cursor, len(page.Items))
	return page
}

func parseStylePageMeta(response []byte, cursor int64, count int) (nextCursor, total int64, more bool) {
	nextCursor = cursor + int64(count)
	total, _ = jsonparser.GetInt(response, "data", "page", "total")
	if value, err := jsonparser.GetBoolean(response, "data", "page", "more"); err == nil {
		more = value
	} else {
		more = total > nextCursor
	}
	if more && count == 0 {
		more = false
	}
	return nextCursor, total, more
}

func parseStyleRecommendSongs(response []byte) []structs.Song {
	var songs []structs.Song
	for _, path := range [][]string{
		{"data", "dailySongs"},
		{"data", "songs"},
	} {
		_, _ = jsonparser.ArrayEach(response, func(value []byte, _ jsonparser.ValueType, _ int, _ error) {
			if song, err := structs.NewSongFromShortNameSongsJson(value); err == nil {
				songs = append(songs, song)
			}
		}, path...)
		if len(songs) > 0 {
			return songs
		}
	}
	_, _ = jsonparser.ArrayEach(response, func(value []byte, _ jsonparser.ValueType, _ int, _ error) {
		if song, err := structs.NewSongFromShortNameSongsJson(value); err == nil {
			songs = append(songs, song)
		}
	}, "data")
	return songs
}

func parseStyleRecommendConfig(response []byte) StyleRecommendConfig {
	var cfg StyleRecommendConfig

	parseCategories := func(path ...string) {
		_, _ = jsonparser.ArrayEach(response, func(value []byte, _ jsonparser.ValueType, _ int, _ error) {
			categoryID, _ := jsonparser.GetInt(value, "categoryId")
			categoryName, _ := jsonparser.GetString(value, "categoryName")
			category := StyleRecommendCategory{ID: categoryID, Name: categoryName}
			_, _ = jsonparser.ArrayEach(value, func(tagValue []byte, _ jsonparser.ValueType, _ int, _ error) {
				tagID, err := jsonparser.GetInt(tagValue, "tagId")
				if err != nil || tagID <= 0 {
					return
				}
				tagCategoryID, _ := jsonparser.GetInt(tagValue, "categoryId")
				if tagCategoryID == 0 {
					tagCategoryID = categoryID
				}
				tagName, _ := jsonparser.GetString(tagValue, "tagName")
				category.Tags = append(category.Tags, StyleRecommendTag{
					CategoryID:   tagCategoryID,
					CategoryName: categoryName,
					TagID:        tagID,
					Name:         tagName,
				})
			}, "tagVOList")
			if category.ID > 0 {
				cfg.Categories = append(cfg.Categories, category)
			}
		}, path...)
	}
	parseCategories("data", "categorys")
	if len(cfg.Categories) == 0 {
		parseCategories("data", "categories")
	}

	seen := make(map[int64]struct{})
	_, _ = jsonparser.ArrayEach(response, func(value []byte, valueType jsonparser.ValueType, _ int, _ error) {
		if valueType != jsonparser.Object {
			return
		}
		tagID, err := jsonparser.GetInt(value, "tagId")
		if err != nil || tagID <= 0 {
			return
		}
		if _, ok := seen[tagID]; ok {
			return
		}
		seen[tagID] = struct{}{}
		cfg.SelectedTagIDs = append(cfg.SelectedTagIDs, tagID)
		categoryID, _ := jsonparser.GetInt(value, "categoryId")
		if cfg.CategoryID == 0 && categoryID > 0 {
			cfg.CategoryID = categoryID
		}
	}, "data", "tags")

	return cfg
}

// parseStyleRecommendSelection reads data.tags from the daily style song
// response: each category carries a tagVOList of the selected tags.
func parseStyleRecommendSelection(response []byte) ([]int64, int64) {
	var (
		tagIDs     []int64
		categoryID int64
		seen       = make(map[int64]struct{})
	)
	parseCategory := func(value []byte) {
		currentCategoryID, _ := jsonparser.GetInt(value, "categoryId")
		_, _ = jsonparser.ArrayEach(value, func(tagValue []byte, _ jsonparser.ValueType, _ int, _ error) {
			tagID, err := jsonparser.GetInt(tagValue, "tagId")
			if err != nil || tagID <= 0 {
				return
			}
			if _, ok := seen[tagID]; ok {
				return
			}
			seen[tagID] = struct{}{}
			tagIDs = append(tagIDs, tagID)
			if categoryID == 0 && currentCategoryID > 0 {
				categoryID = currentCategoryID
			}
		}, "tagVOList")
		// Also tolerate a flat tag object.
		if tagID, err := jsonparser.GetInt(value, "tagId"); err == nil && tagID > 0 {
			if _, ok := seen[tagID]; !ok {
				seen[tagID] = struct{}{}
				tagIDs = append(tagIDs, tagID)
				if categoryID == 0 && currentCategoryID > 0 {
					categoryID = currentCategoryID
				}
			}
		}
	}

	_, _ = jsonparser.ArrayEach(response, func(value []byte, _ jsonparser.ValueType, _ int, _ error) {
		parseCategory(value)
	}, "data", "tags")
	if len(tagIDs) == 0 {
		if value, valueType, _, err := jsonparser.Get(response, "data", "tags"); err == nil && valueType != jsonparser.Null {
			parseCategory(value)
		}
	}
	return tagIDs, categoryID
}
