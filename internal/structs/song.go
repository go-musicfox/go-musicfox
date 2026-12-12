//nolint:staticcheck // legacy Netease JSON naming (Id/Json) is kept for API compatibility
package structs

import (
	"strings"
	"time"

	"github.com/buger/jsonparser"
	"github.com/pkg/errors"
)

type Song struct {
	Id               int64         `json:"id"`
	Name             string        `json:"name"`
	Alg              string        `json:"alg"` // 每日推荐，私人FM回传使用
	Duration         time.Duration `json:"duration"`
	Artists          []Artist      `json:"artists"`
	Album            `json:"album"`
	DjRadioEpisodeId int64   `json:"djRadioEpisodeId"`      // 若为播客，则非 0
	DjRadio          DjRadio `json:"djRadio"`               // 播客，电台使用
	PublishTime      int64   `json:"publishTime,omitempty"` // Podcast publication time in milliseconds.
	UnMatched        bool    `json:"unMatched"`             // 云盘内资源匹配状态
	// DirectURL 是 API 直接给出的媒体地址（直播流、音乐电台曲目）。
	// 非空时跳过歌曲 URL 接口；不持久化，避免保存会过期的地址。
	DirectURL string `json:"-"`
	// RSS 标识自定义 RSS/Atom 播客单集。enclosure 地址可能带签名并过期，
	// 因此只持久化 feed URL 与 GUID，播放时重新解析。
	RSS *RSSRef `json:"rss,omitempty"`
}

// RSSRef identifies a podcast episode in a RSS/Atom feed.
type RSSRef struct {
	FeedURL string `json:"feedUrl"`
	GUID    string `json:"guid"`
	// PageURL is the episode web page, used for notifications and links.
	PageURL string `json:"pageUrl,omitempty"`
	// Format is the enclosure audio format detected at feed refresh time.
	Format string `json:"format,omitempty"`
	// Transcripts and chapters are optional Podcasting 2.0 metadata.
	Transcripts    []RSSTranscript `json:"transcripts,omitempty"`
	ChaptersURL    string          `json:"chaptersUrl,omitempty"`
	ChaptersType   string          `json:"chaptersType,omitempty"`
	SimpleChapters []RSSChapter    `json:"simpleChapters,omitempty"`
}

// RSSTranscript describes one optional transcript or captions file.
type RSSTranscript struct {
	URL      string `json:"url"`
	Type     string `json:"type,omitempty"`
	Language string `json:"language,omitempty"`
	Rel      string `json:"rel,omitempty"`
}

// RSSChapter is one inline chapter marker from a feed.
type RSSChapter struct {
	StartTime float64 `json:"startTime"`
	Title     string  `json:"title,omitempty"`
	URL       string  `json:"url,omitempty"`
	Image     string  `json:"image,omitempty"`
}

// IsRSS reports whether the song belongs to a custom RSS/Atom feed.
func (s Song) IsRSS() bool {
	return s.RSS != nil
}

// CanLike reports whether the track supports the song favorites playlist.
// Podcast resource likes are separate from song favorites.
func (s Song) CanLike() bool {
	return s.Id > 0 && s.DjRadioEpisodeId == 0
}

func (s Song) ArtistName() string {
	var artistNames []string
	for _, artist := range s.Artists {
		artistNames = append(artistNames, artist.Name)
	}
	return strings.Join(artistNames, ",")
}

// NewSongFromShortNameSongsJson 从歌单获取数据
func NewSongFromShortNameSongsJson(json []byte) (Song, error) {
	var song Song
	if len(json) == 0 {
		return song, errors.New("json is empty")
	}

	id, err := jsonparser.GetInt(json, "id")
	if err != nil {
		return song, err
	}
	song.Id = id

	if name, err := jsonparser.GetString(json, "name"); err == nil {
		song.Name = name
	}
	if alg, err := jsonparser.GetString(json, "alg"); err == nil {
		song.Alg = alg
	}
	if duration, err := jsonparser.GetInt(json, "dt"); err == nil {
		song.Duration = time.Millisecond * time.Duration(duration)
	}

	if album, err := NewAlbumFromJson(json, "al"); err == nil {
		song.Album = album
	}

	_, _ = jsonparser.ArrayEach(json, func(value []byte, dataType jsonparser.ValueType, offset int, _ error) {
		artist, err := NewArtist(value)
		if err == nil {
			song.Artists = append(song.Artists, artist)
		}
	}, "ar")

	return song, nil
}

// NewSongFromCommonJson 从私人FM获取数据
func NewSongFromCommonJson(json []byte) (Song, error) {
	var song Song
	if len(json) == 0 {
		return song, errors.New("json is empty")
	}

	id, err := jsonparser.GetInt(json, "id")
	if err != nil {
		return song, err
	}
	song.Id = id

	if name, err := jsonparser.GetString(json, "name"); err == nil {
		song.Name = name
	}
	if alg, err := jsonparser.GetString(json, "alg"); err == nil {
		song.Alg = alg
	}
	if duration, err := jsonparser.GetInt(json, "duration"); err == nil {
		song.Duration = time.Millisecond * time.Duration(duration)
	}
	if album, err := NewAlbumFromJson(json, "album"); err == nil {
		song.Album = album
	}

	_, _ = jsonparser.ArrayEach(json, func(value []byte, dataType jsonparser.ValueType, offset int, _ error) {
		artist, err := NewArtist(value)

		if err == nil {
			song.Artists = append(song.Artists, artist)
		}
	}, "artists")

	return song, nil
}

// NewSongFromIntelligenceJson 心动模式获取数据
func NewSongFromIntelligenceJson(json []byte) (Song, error) {
	var song Song
	if len(json) == 0 {
		return song, errors.New("json is empty")
	}

	id, err := jsonparser.GetInt(json, "songInfo", "id")
	if err != nil {
		return song, err
	}
	song.Id = id

	if name, err := jsonparser.GetString(json, "songInfo", "name"); err == nil {
		song.Name = name
	}
	if duration, err := jsonparser.GetInt(json, "songInfo", "dt"); err == nil {
		song.Duration = time.Millisecond * time.Duration(duration)
	}
	if album, err := NewAlbumFromJson(json, "songInfo", "al"); err == nil {
		song.Album = album
	}

	_, _ = jsonparser.ArrayEach(json, func(value []byte, dataType jsonparser.ValueType, offset int, _ error) {
		artist, err := NewArtist(value)

		if err == nil {
			song.Artists = append(song.Artists, artist)
		}
	}, "songInfo", "ar")

	return song, nil
}

// NewSongFromAlbumSongsJson 从专辑获取数据
func NewSongFromAlbumSongsJson(json []byte) (Song, error) {
	return NewSongFromShortNameSongsJson(json)
}

// NewSongFromArtistSongsJson 从歌手获取数据
func NewSongFromArtistSongsJson(json []byte) (Song, error) {
	return NewSongFromShortNameSongsJson(json)
}

// NewSongFromDjRadioProgramJson 从DjRadio节目中获取数据
func NewSongFromDjRadioProgramJson(json []byte, keys ...string) (Song, error) {
	var song Song
	if len(json) == 0 {
		return song, errors.New("json is empty")
	}

	targetData := json
	if len(keys) > 0 {
		extractedData, _, _, err := jsonparser.Get(json, keys...)
		if err != nil {
			return song, err
		}
		targetData = extractedData
	}

	id, err := jsonparser.GetInt(targetData, "mainSong", "id")
	if err != nil {
		return song, err
	}
	song.Id = id

	if name, err := jsonparser.GetString(targetData, "mainSong", "name"); err == nil {
		song.Name = name
	}
	if duration, err := jsonparser.GetInt(targetData, "mainSong", "duration"); err == nil {
		song.Duration = time.Millisecond * time.Duration(duration)
	}
	if album, err := NewAlbumFromJson(targetData, "mainSong", "album"); err == nil {
		song.Album = album
	}

	if episodeId, err := jsonparser.GetInt(targetData, "id"); err == nil {
		song.DjRadioEpisodeId = episodeId
	}

	if radio, err := NewDjRadioFromJson(targetData, "radio"); err == nil {
		song.DjRadio = radio
	}
	if dj, err := NewUserFromJson(targetData, "dj"); err == nil {
		song.DjRadio.Dj = dj
	}
	if published, err := jsonparser.GetInt(targetData, "createTime"); err == nil {
		song.PublishTime = published
	}
	if cover, _ := jsonparser.GetString(targetData, "coverUrl"); cover != "" {
		song.Album.PicUrl = cover
	} else if song.DjRadio.PicUrl != "" {
		song.Album.PicUrl = song.DjRadio.PicUrl
	} else if song.Album.PicUrl == "" {
		song.Album.PicUrl, _ = jsonparser.GetString(targetData, "mainSong", "album", "blurPicUrl")
	}

	var artist Artist
	// artist.Id = song.Dj.UserId
	artist.Name = song.DjRadio.Dj.Nickname
	song.Artists = append(song.Artists, artist)

	return song, nil
}

// NewSongFromDjRankProgramJson 从DjRadio节目中获取数据
func NewSongFromDjRankProgramJson(json []byte) (Song, error) {
	return NewSongFromDjRadioProgramJson(json, "program")
}

// NewSongFromCloudJson 从云盘中获取数据
func NewSongFromCloudJson(json []byte) (Song, error) {
	var song Song
	if len(json) == 0 {
		return song, errors.New("json is empty")
	}

	id, err := jsonparser.GetInt(json, "songId")
	if err != nil {
		return song, err
	}
	song.Id = id

	if name, err := jsonparser.GetString(json, "songName"); err == nil {
		song.Name = name
	}
	if duration, err := jsonparser.GetInt(json, "simpleSong", "dt"); err == nil {
		song.Duration = time.Millisecond * time.Duration(duration)
	}
	if album, err := NewAlbumFromJson(json, "simpleSong", "al"); err == nil {
		song.Album = album
	}

	if matchType, err := jsonparser.GetString(json, "matchType"); err == nil {
		song.UnMatched = (matchType == "unmatched")
	}

	_, _ = jsonparser.ArrayEach(json, func(value []byte, dataType jsonparser.ValueType, offset int, _ error) {
		artist, err := NewArtist(value)

		if err == nil {
			song.Artists = append(song.Artists, artist)
		}
	}, "simpleSong", "ar")

	return song, nil
}
