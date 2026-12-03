// Package structs contains the data models parsed from Netease APIs.
package structs

import (
	"time"

	"github.com/buger/jsonparser"
	"github.com/pkg/errors"
)

// BroadcastChannel is one live radio channel from the broadcast channel list.
type BroadcastChannel struct {
	ID         int64
	Name       string
	CoverURL   string
	RegionName string
	Source     string
	Score      int64
	RoomID     int64
	Subed      bool
}

// NewBroadcastChannelFromJSON parses a broadcast channel object. keys may point
// to a nested object (e.g. collected responses wrap the channel).
func NewBroadcastChannelFromJSON(json []byte, keys ...string) (BroadcastChannel, error) {
	var channel BroadcastChannel
	if len(json) == 0 {
		return channel, errors.New("json is empty")
	}

	targetData := json
	if len(keys) > 0 {
		extractedData, _, _, err := jsonparser.Get(json, keys...)
		if err != nil {
			return channel, err
		}
		targetData = extractedData
	}

	id, err := jsonparser.GetInt(targetData, "id")
	if err != nil {
		return channel, err
	}
	channel.ID = id

	channel.Name, _ = jsonparser.GetString(targetData, "name")
	channel.CoverURL, _ = jsonparser.GetString(targetData, "coverUrl")
	if channel.CoverURL == "" {
		channel.CoverURL, _ = jsonparser.GetString(targetData, "cover")
	}
	channel.RegionName, _ = jsonparser.GetString(targetData, "regionName")
	channel.Source, _ = jsonparser.GetString(targetData, "source")
	channel.Score, _ = jsonparser.GetInt(targetData, "score")
	channel.RoomID, _ = jsonparser.GetInt(targetData, "roomId")
	channel.Subed, _ = jsonparser.GetBoolean(targetData, "subed")

	return channel, nil
}

// BroadcastChannelInfo is the current state of a live broadcast channel.
type BroadcastChannelInfo struct {
	ID          int64
	ChannelName string
	CoverURL    string
	RegionName  string
	PlayURL     string
	ProgramID   int64
	ProgramName string
	Broadcaster string
	Duration    int64
	StartTime   int64
	EndTime     int64
}

// NewBroadcastChannelInfoFromJSON parses a channel currentinfo object.
func NewBroadcastChannelInfoFromJSON(json []byte) (BroadcastChannelInfo, error) {
	var info BroadcastChannelInfo
	if len(json) == 0 {
		return info, errors.New("json is empty")
	}

	id, err := jsonparser.GetInt(json, "id")
	if err != nil {
		return info, err
	}
	info.ID = id

	info.ChannelName, _ = jsonparser.GetString(json, "channelName")
	info.CoverURL, _ = jsonparser.GetString(json, "channelCoverUrl")
	info.RegionName, _ = jsonparser.GetString(json, "regionName")
	info.PlayURL, _ = jsonparser.GetString(json, "playUrl")
	info.ProgramID, _ = jsonparser.GetInt(json, "programId")
	info.ProgramName, _ = jsonparser.GetString(json, "programName")
	info.Broadcaster, _ = jsonparser.GetString(json, "broadcaster", "name")
	info.Duration, _ = jsonparser.GetInt(json, "duration")
	info.StartTime, _ = jsonparser.GetInt(json, "startTime")
	info.EndTime, _ = jsonparser.GetInt(json, "endTime")

	return info, nil
}

// BroadcastCategory is a broadcast channel category.
type BroadcastCategory struct {
	ID   int64
	Name string
}

// NewBroadcastCategoryFromJSON parses one category object.
func NewBroadcastCategoryFromJSON(json []byte) (BroadcastCategory, error) {
	var category BroadcastCategory
	if len(json) == 0 {
		return category, errors.New("json is empty")
	}

	id, err := jsonparser.GetInt(json, "id")
	if err != nil {
		return category, err
	}
	category.ID = id
	category.Name, _ = jsonparser.GetString(json, "name")
	return category, nil
}

// BroadcastRegion is a broadcast channel region.
type BroadcastRegion struct {
	ID   int64
	Name string
}

// NewBroadcastRegionFromJSON parses one region object.
func NewBroadcastRegionFromJSON(json []byte) (BroadcastRegion, error) {
	var region BroadcastRegion
	if len(json) == 0 {
		return region, errors.New("json is empty")
	}

	id, err := jsonparser.GetInt(json, "id")
	if err != nil {
		return region, err
	}
	region.ID = id
	region.Name, _ = jsonparser.GetString(json, "name")
	return region, nil
}

// DifmChannel is one music radio channel from the DIFM style channel list.
type DifmChannel struct {
	ID               int64
	Name             string
	ChineseName      string
	Cover            string
	BlurCover        string
	Description      string
	Source           int64
	StyleName        string
	StyleChineseName string
}

// NewDifmChannelFromJSON parses one DIFM channel object. The caller attaches
// the style metadata because it lives on the parent object.
func NewDifmChannelFromJSON(json []byte) (DifmChannel, error) {
	var channel DifmChannel
	if len(json) == 0 {
		return channel, errors.New("json is empty")
	}

	id, err := jsonparser.GetInt(json, "id")
	if err != nil {
		return channel, err
	}
	channel.ID = id

	channel.Name, _ = jsonparser.GetString(json, "name")
	channel.ChineseName, _ = jsonparser.GetString(json, "chineseName")
	channel.Cover, _ = jsonparser.GetString(json, "cover")
	channel.BlurCover, _ = jsonparser.GetString(json, "blurCover")
	channel.Description, _ = jsonparser.GetString(json, "description")
	channel.Source, _ = jsonparser.GetInt(json, "source")
	return channel, nil
}

// DifmTrack is one track returned for a DIFM channel. Audio is a direct media
// URL; these tracks cannot be resolved through the regular song URL API.
type DifmTrack struct {
	ID        int64
	Name      string
	Artist    string
	Cover     string
	Audio     string
	Duration  time.Duration
	ChannelID int64
}

// NewDifmTrackFromJSON parses one DIFM track object.
func NewDifmTrackFromJSON(json []byte) (DifmTrack, error) {
	var track DifmTrack
	if len(json) == 0 {
		return track, errors.New("json is empty")
	}

	id, err := jsonparser.GetInt(json, "id")
	if err != nil {
		return track, err
	}
	track.ID = id

	track.Name, _ = jsonparser.GetString(json, "name")
	track.Artist, _ = jsonparser.GetString(json, "artist")
	track.Cover, _ = jsonparser.GetString(json, "cover")
	track.Audio, _ = jsonparser.GetString(json, "audio")
	if seconds, err := jsonparser.GetInt(json, "duration"); err == nil {
		track.Duration = time.Duration(seconds) * time.Second
	}
	track.ChannelID, _ = jsonparser.GetInt(json, "channelId")
	return track, nil
}

// Song converts a DIFM track to a playable song. The direct audio URL is
// attached so the track manager can skip the song URL API.
func (t DifmTrack) Song(channelName string) Song {
	return Song{
		Id:       t.ID,
		Name:     t.Name,
		Duration: t.Duration,
		Artists:  []Artist{{Name: t.Artist}},
		Album: Album{
			Name:   channelName,
			PicUrl: t.Cover,
		},
		DirectURL: t.Audio,
	}
}

// Voicelist is a podcast show returned by the voicelist search.
type Voicelist struct {
	ID           int64
	Name         string
	CoverURL     string
	Description  string
	Category     string
	Creator      string
	ProgramCount int64
	SubCount     int64
	Subed        bool
}

// NewVoicelistFromJSON parses a voicelist object. keys may point at the
// baseInfo field of a search resource.
func NewVoicelistFromJSON(json []byte, keys ...string) (Voicelist, error) {
	var voicelist Voicelist
	if len(json) == 0 {
		return voicelist, errors.New("json is empty")
	}

	targetData := json
	if len(keys) > 0 {
		extractedData, _, _, err := jsonparser.Get(json, keys...)
		if err != nil {
			return voicelist, err
		}
		targetData = extractedData
	}

	id, err := jsonparser.GetInt(targetData, "id")
	if err != nil {
		return voicelist, err
	}
	voicelist.ID = id

	voicelist.Name, _ = jsonparser.GetString(targetData, "name")
	voicelist.CoverURL, _ = jsonparser.GetString(targetData, "picUrl")
	if voicelist.CoverURL == "" {
		voicelist.CoverURL, _ = jsonparser.GetString(targetData, "intervenePicUrl")
	}
	voicelist.Description, _ = jsonparser.GetString(targetData, "desc")
	voicelist.Category, _ = jsonparser.GetString(targetData, "category")
	voicelist.Creator, _ = jsonparser.GetString(targetData, "dj", "nickname")
	voicelist.ProgramCount, _ = jsonparser.GetInt(targetData, "programCount")
	voicelist.SubCount, _ = jsonparser.GetInt(targetData, "subCount")
	voicelist.Subed, _ = jsonparser.GetBoolean(targetData, "subed")
	return voicelist, nil
}
