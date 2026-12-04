package netease

import (
	"encoding/json"
	"strconv"
	"strings"

	"github.com/go-musicfox/netease-music/service"

	"github.com/go-musicfox/go-musicfox/internal/structs"
	_struct "github.com/go-musicfox/go-musicfox/utils/struct"
)

const rankSongPageSize = 50

// RankDetail holds an ordered, deduplicated snapshot for subsequent song pages.
type RankDetail struct {
	Rank     structs.Rank
	TrackIDs []int64
}

// RankSongPage advances through snapshot IDs, including unavailable songs.
type RankSongPage struct {
	Songs      []structs.Song
	NextOffset int
	More       bool
}

func FetchRanks() ([]structs.Rank, _struct.ResCode) {
	list := service.ToplistDetailV2Service{}
	code, response := list.ToplistDetailV2()
	if codeType := resolveResponseCode(code, response); codeType == _struct.Success {
		if ranks, codeType := parseRanks(response, true); codeType == _struct.Success {
			return ranks, codeType
		}
	}

	legacy := service.ToplistService{}
	code, response = legacy.Toplist()
	if codeType := resolveResponseCode(code, response); codeType != _struct.Success {
		return nil, codeType
	}
	return parseRanks(response, false)
}

func parseRanks(response []byte, grouped bool) ([]structs.Rank, _struct.ResCode) {
	var envelope struct {
		Data json.RawMessage `json:"data"`
		List json.RawMessage `json:"list"`
	}
	if err := json.Unmarshal(response, &envelope); err != nil {
		return nil, _struct.NetworkError
	}
	var lists []json.RawMessage
	if grouped {
		var groups []struct {
			List json.RawMessage `json:"list"`
		}
		if len(envelope.Data) == 0 || string(envelope.Data) == "null" || json.Unmarshal(envelope.Data, &groups) != nil {
			return nil, _struct.NetworkError
		}
		for _, group := range groups {
			lists = append(lists, group.List)
		}
	} else {
		lists = append(lists, envelope.List)
	}

	ranks := make([]structs.Rank, 0)
	seen := make(map[int64]struct{})
	for _, list := range lists {
		var items []json.RawMessage
		if len(list) == 0 || string(list) == "null" || json.Unmarshal(list, &items) != nil {
			return nil, _struct.NetworkError
		}
		for _, item := range items {
			var target struct {
				TargetType string `json:"targetType"`
			}
			if json.Unmarshal(item, &target) != nil {
				return nil, _struct.NetworkError
			}
			if target.TargetType != "" && target.TargetType != "PLAYLIST" {
				continue
			}
			rank, err := structs.NewRankFromJson(item)
			if err != nil {
				return nil, _struct.NetworkError
			}
			if rank.Id <= 0 || strings.TrimSpace(rank.Name) == "" {
				continue
			}
			if _, exists := seen[rank.Id]; exists {
				continue
			}
			seen[rank.Id] = struct{}{}
			ranks = append(ranks, rank)
		}
	}
	return ranks, _struct.Success
}

func FetchRankDetail(rankID int64) (RankDetail, _struct.ResCode) {
	id := strconv.FormatInt(rankID, 10)
	detail := service.TopListService{Id: id}
	code, response := detail.TopList()
	if codeType := resolveResponseCode(code, response); codeType == _struct.Success {
		return parseRankDetail(response, rankID)
	} else if codeType == _struct.NeedLogin || codeType == _struct.TooManyRequests {
		return RankDetail{}, codeType
	}

	// The v4 endpoint currently rejects the SDK's parameters for public charts.
	legacy := service.PlaylistDetailService{Id: id, S: "0"}
	code, response = legacy.PlaylistDetail()
	if codeType := resolveResponseCode(code, response); codeType != _struct.Success {
		return RankDetail{}, codeType
	}
	return parseRankDetail(response, rankID)
}

func parseRankDetail(response []byte, rankID int64) (RankDetail, _struct.ResCode) {
	var envelope struct {
		Playlist json.RawMessage `json:"playlist"`
	}
	if json.Unmarshal(response, &envelope) != nil || len(envelope.Playlist) == 0 {
		return RankDetail{}, _struct.NetworkError
	}
	rank, err := structs.NewRankFromJson(envelope.Playlist)
	if err != nil || rank.Id != rankID || rank.Id <= 0 || strings.TrimSpace(rank.Name) == "" {
		return RankDetail{}, _struct.NetworkError
	}
	var playlist struct {
		TrackIDs json.RawMessage `json:"trackIds"`
	}
	if json.Unmarshal(envelope.Playlist, &playlist) != nil || len(playlist.TrackIDs) == 0 || string(playlist.TrackIDs) == "null" {
		return RankDetail{}, _struct.NetworkError
	}
	var tracks []struct {
		ID int64 `json:"id"`
	}
	if json.Unmarshal(playlist.TrackIDs, &tracks) != nil {
		return RankDetail{}, _struct.NetworkError
	}
	ids := make([]int64, 0, len(tracks))
	seen := make(map[int64]struct{}, len(tracks))
	for _, track := range tracks {
		if track.ID <= 0 {
			continue
		}
		if _, exists := seen[track.ID]; exists {
			continue
		}
		seen[track.ID] = struct{}{}
		ids = append(ids, track.ID)
	}
	return RankDetail{Rank: rank, TrackIDs: ids}, _struct.Success
}

func FetchRankSongs(trackIDs []int64, offset int) (RankSongPage, _struct.ResCode) {
	if offset < 0 {
		return RankSongPage{}, _struct.NetworkError
	}
	if offset >= len(trackIDs) {
		return RankSongPage{NextOffset: len(trackIDs)}, _struct.Success
	}
	end := min(offset+rankSongPageSize, len(trackIDs))
	ids := trackIDs[offset:end]
	idStrings := make([]string, len(ids))
	for i, id := range ids {
		idStrings[i] = strconv.FormatInt(id, 10)
	}
	detail := service.SongDetailService{Ids: strings.Join(idStrings, ",")}
	code, response := detail.SongDetail()
	if codeType := resolveResponseCode(code, response); codeType != _struct.Success {
		return RankSongPage{}, codeType
	}
	var envelope struct {
		Songs json.RawMessage `json:"songs"`
	}
	if json.Unmarshal(response, &envelope) != nil || len(envelope.Songs) == 0 || string(envelope.Songs) == "null" {
		return RankSongPage{}, _struct.NetworkError
	}
	var values []json.RawMessage
	if json.Unmarshal(envelope.Songs, &values) != nil {
		return RankSongPage{}, _struct.NetworkError
	}
	byID := make(map[int64]structs.Song, len(values))
	for _, value := range values {
		song, err := structs.NewSongFromShortNameSongsJson(value)
		if err != nil || song.Id <= 0 {
			return RankSongPage{}, _struct.NetworkError
		}
		if _, exists := byID[song.Id]; !exists {
			byID[song.Id] = song
		}
	}
	songs := make([]structs.Song, 0, len(ids))
	for _, id := range ids {
		if song, exists := byID[id]; exists {
			songs = append(songs, song)
		}
	}
	return RankSongPage{Songs: songs, NextOffset: end, More: end < len(trackIDs)}, _struct.Success
}
