// Package netease wraps the Netease Cloud Music APIs used by the TUI.
package netease

import (
	"strconv"

	"github.com/buger/jsonparser"
	"github.com/go-musicfox/netease-music/service"
	"github.com/go-musicfox/netease-music/util"

	"github.com/go-musicfox/go-musicfox/internal/structs"
	_struct "github.com/go-musicfox/go-musicfox/utils/struct"
)

const (
	broadcastChannelPageSize = 20
	VoicelistSearchPageSize  = 20
)

// BroadcastChannelPage is one cursor page of live broadcast channels. The API
// pages by the last item's id and score rather than an offset.
type BroadcastChannelPage struct {
	Channels  []structs.BroadcastChannel
	HasMore   bool
	Total     int64
	LastID    int64
	LastScore int64
}

// BroadcastDirectory is the category and region directory used by filters.
type BroadcastDirectory struct {
	Categories []structs.BroadcastCategory
	Regions    []structs.BroadcastRegion
}

// VoicelistPage is one offset page of podcast show search results.
type VoicelistPage struct {
	Items   []structs.Voicelist
	HasMore bool
	Total   int64
}

// FetchBroadcastChannels returns one page of broadcast channels. Pass the
// previous page's LastID/LastScore as cursor; use 0 and -1 for the first page.
func FetchBroadcastChannels(categoryID, regionID, cursorID, cursorScore int64) (BroadcastChannelPage, _struct.ResCode) {
	svc := service.BroadcastChannelListService{
		CategoryId: strconv.FormatInt(categoryID, 10),
		RegionId:   strconv.FormatInt(regionID, 10),
		Limit:      strconv.Itoa(broadcastChannelPageSize),
		LastId:     strconv.FormatInt(cursorID, 10),
		Score:      strconv.FormatInt(cursorScore, 10),
	}
	rawCode, response := svc.BroadcastChannelList()
	if code := resolveResponseCode(rawCode, response); code != _struct.Success {
		return BroadcastChannelPage{}, code
	}
	return parseBroadcastChannelPage(response), _struct.Success
}

func parseBroadcastChannelPage(response []byte) BroadcastChannelPage {
	page := BroadcastChannelPage{HasMore: false}
	page.HasMore, _ = jsonparser.GetBoolean(response, "data", "hasMore")
	page.Total, _ = jsonparser.GetInt(response, "data", "total")
	_, _ = jsonparser.ArrayEach(response, func(value []byte, _ jsonparser.ValueType, _ int, _ error) {
		channel, err := structs.NewBroadcastChannelFromJSON(value)
		if err != nil {
			return
		}
		page.Channels = append(page.Channels, channel)
		page.LastID = channel.ID
		page.LastScore = channel.Score
	}, "data", "list")
	return page
}

// FetchBroadcastDirectory returns broadcast categories and regions.
func FetchBroadcastDirectory() (BroadcastDirectory, _struct.ResCode) {
	svc := service.BroadcastCategoryRegionGetService{}
	rawCode, response := svc.BroadcastCategoryRegionGet()
	if code := resolveResponseCode(rawCode, response); code != _struct.Success {
		return BroadcastDirectory{}, code
	}

	var directory BroadcastDirectory
	_, _ = jsonparser.ArrayEach(response, func(value []byte, _ jsonparser.ValueType, _ int, _ error) {
		if category, err := structs.NewBroadcastCategoryFromJSON(value); err == nil {
			directory.Categories = append(directory.Categories, category)
		}
	}, "data", "categoryList")
	_, _ = jsonparser.ArrayEach(response, func(value []byte, _ jsonparser.ValueType, _ int, _ error) {
		if region, err := structs.NewBroadcastRegionFromJSON(value); err == nil {
			directory.Regions = append(directory.Regions, region)
		}
	}, "data", "regionList")
	return directory, _struct.Success
}

// FetchBroadcastCurrent returns the current program, live stream URL and the
// server message when the channel is unavailable (for example delisted).
func FetchBroadcastCurrent(channelID int64) (structs.BroadcastChannelInfo, string, _struct.ResCode) {
	svc := service.BroadcastChannelCurrentinfoService{Id: strconv.FormatInt(channelID, 10)}
	rawCode, response := svc.BroadcastChannelCurrentinfo()
	if code := resolveResponseCode(rawCode, response); code != _struct.Success {
		message, _ := jsonparser.GetString(response, "message")
		return structs.BroadcastChannelInfo{}, message, code
	}
	data, _, _, err := jsonparser.Get(response, "data")
	if err != nil {
		return structs.BroadcastChannelInfo{}, "", _struct.UnknownError
	}
	info, err := structs.NewBroadcastChannelInfoFromJSON(data)
	if err != nil {
		return structs.BroadcastChannelInfo{}, "", _struct.UnknownError
	}
	return info, "", _struct.Success
}

// FetchBroadcastCollected returns the account's collected broadcast channels.
func FetchBroadcastCollected() ([]structs.BroadcastChannel, _struct.ResCode) {
	svc := service.BroadcastChannelCollectListService{}
	rawCode, response := svc.BroadcastChannelCollectList()
	if code := resolveResponseCode(rawCode, response); code != _struct.Success {
		return nil, code
	}
	return parseCollectedChannels(response), _struct.Success
}

// parseCollectedChannels tolerates the different list wrappers used by the
// collect endpoint and by channel entries wrapped in a resource object.
func parseCollectedChannels(response []byte) []structs.BroadcastChannel {
	paths := [][]string{
		{"data", "list"},
		{"data", "records"},
		{"data"},
		{"list"},
	}
	for _, path := range paths {
		var channels []structs.BroadcastChannel
		_, err := jsonparser.ArrayEach(response, func(value []byte, _ jsonparser.ValueType, _ int, _ error) {
			if channel, err := structs.NewBroadcastChannelFromJSON(value); err == nil {
				channels = append(channels, channel)
				return
			}
			for _, key := range []string{"data", "resource", "channel", "content"} {
				if channel, err := structs.NewBroadcastChannelFromJSON(value, key); err == nil {
					channels = append(channels, channel)
					return
				}
			}
		}, path...)
		if err == nil {
			return channels
		}
	}
	return nil
}

// SetBroadcastSubscribed collects or cancels a live broadcast channel.
func SetBroadcastSubscribed(channelID int64, subscribe bool) _struct.ResCode {
	cancel := "false"
	if !subscribe {
		cancel = "true"
	}
	svc := service.BroadcastSubService{
		Id: strconv.FormatInt(channelID, 10),
		T:  cancel,
	}
	rawCode, response := svc.BroadcastSub()
	return resolveResponseCode(rawCode, response)
}

// FetchDifmChannels returns all music radio channels grouped by API style,
// flattened and deduplicated by channel id.
func FetchDifmChannels() ([]structs.DifmChannel, _struct.ResCode) {
	svc := service.DjDifmAllStyleChannelService{}
	rawCode, response := svc.DjDifmAllStyleChannel()
	if code := resolveResponseCode(rawCode, response); code != _struct.Success {
		return nil, code
	}

	return parseDifmChannels(response), _struct.Success
}

func parseDifmChannels(response []byte) []structs.DifmChannel {
	channels := make([]structs.DifmChannel, 0)
	seen := make(map[int64]struct{})
	_, _ = jsonparser.ArrayEach(response, func(source []byte, _ jsonparser.ValueType, _ int, _ error) {
		_, _ = jsonparser.ArrayEach(source, func(style []byte, _ jsonparser.ValueType, _ int, _ error) {
			styleName, _ := jsonparser.GetString(style, "name")
			styleChineseName, _ := jsonparser.GetString(style, "chineseName")
			_, _ = jsonparser.ArrayEach(style, func(value []byte, _ jsonparser.ValueType, _ int, _ error) {
				channel, err := structs.NewDifmChannelFromJSON(value)
				if err != nil {
					return
				}
				if _, ok := seen[channel.ID]; ok {
					return
				}
				seen[channel.ID] = struct{}{}
				channel.StyleName = styleName
				channel.StyleChineseName = styleChineseName
				channels = append(channels, channel)
			}, "channels")
		}, "styles")
	}, "data")
	return channels
}

// FetchDifmTracks returns the current tracks for a music radio channel. Each
// track carries a direct audio URL because the regular song URL API does not
// resolve DIFM tracks.
func FetchDifmTracks(channelID, source int64) ([]structs.DifmTrack, _struct.ResCode) {
	svc := service.DjDifmPlayingTracksListService{
		ChannelId: strconv.FormatInt(channelID, 10),
		Source:    strconv.FormatInt(source, 10),
	}
	rawCode, response := svc.DjDifmPlayingTracksList()
	if code := resolveResponseCode(rawCode, response); code != _struct.Success {
		return nil, code
	}

	tracks := make([]structs.DifmTrack, 0)
	_, _ = jsonparser.ArrayEach(response, func(value []byte, _ jsonparser.ValueType, _ int, _ error) {
		if track, err := structs.NewDifmTrackFromJSON(value); err == nil {
			tracks = append(tracks, track)
		}
	}, "data", "list")
	return tracks, _struct.Success
}

// SearchVoicelists searches podcast shows. The SDK service requests an
// encrypted response (e_r=true) that the shared request layer cannot decode,
// so the request is issued directly without that flag.
func SearchVoicelists(keyword string, offset, limit int) (VoicelistPage, _struct.ResCode) {
	data := map[string]string{
		"keyword": keyword,
		"scene":   "normal",
		"limit":   strconv.Itoa(limit),
		"offset":  strconv.Itoa(offset),
	}
	rawCode, response, _ := util.CreateRequest(
		"POST",
		"https://music.163.com/eapi/search/voicelist/get",
		data,
		&util.Options{Crypto: "eapi", Url: "/api/search/voicelist/get"},
	)
	if code := resolveResponseCode(rawCode, response); code != _struct.Success {
		return VoicelistPage{}, code
	}
	return parseVoicelistPage(response), _struct.Success
}

func parseVoicelistPage(response []byte) VoicelistPage {
	page := VoicelistPage{}
	page.HasMore, _ = jsonparser.GetBoolean(response, "data", "hasMore")
	page.Total, _ = jsonparser.GetInt(response, "data", "totalCount")
	_, _ = jsonparser.ArrayEach(response, func(value []byte, _ jsonparser.ValueType, _ int, _ error) {
		resourceType, _ := jsonparser.GetString(value, "resourceType")
		voicelistType, _ := jsonparser.GetString(value, "type")
		if resourceType != "voicelist" && voicelistType != "voicelist" {
			return
		}
		if voicelist, err := structs.NewVoicelistFromJSON(value, "baseInfo"); err == nil {
			page.Items = append(page.Items, voicelist)
		}
	}, "data", "resources")
	return page
}
