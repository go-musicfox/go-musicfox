package structs

import (
	"testing"
	"time"
)

func TestNewBroadcastChannelFromJSON(t *testing.T) {
	raw := []byte(`{
		"coverUrl": "http://p1.music.126.net/cover.jpg",
		"id": 477,
		"name": "黑龙江高校广播",
		"regionName": "黑龙江",
		"roomId": 0,
		"score": 1237,
		"source": "QT",
		"subed": true
	}`)
	channel, err := NewBroadcastChannelFromJSON(raw)
	if err != nil {
		t.Fatalf("parse channel: %v", err)
	}
	if channel.ID != 477 || channel.Name != "黑龙江高校广播" || channel.RegionName != "黑龙江" {
		t.Fatalf("unexpected channel: %+v", channel)
	}
	if channel.Score != 1237 || channel.Source != "QT" || !channel.Subed {
		t.Fatalf("unexpected channel flags: %+v", channel)
	}
}

func TestNewBroadcastChannelFromJSONNested(t *testing.T) {
	raw := []byte(`{"data": {"id": 9, "name": "nested", "cover": "http://c"}}`)
	channel, err := NewBroadcastChannelFromJSON(raw, "data")
	if err != nil {
		t.Fatalf("parse nested channel: %v", err)
	}
	if channel.ID != 9 || channel.Name != "nested" || channel.CoverURL != "http://c" {
		t.Fatalf("unexpected nested channel: %+v", channel)
	}
}

func TestNewBroadcastChannelInfoFromJSON(t *testing.T) {
	raw := []byte(`{
		"broadcaster": null,
		"channelCoverUrl": "http://cover",
		"channelName": "东莞综合广播",
		"duration": 0,
		"id": 131,
		"playUrl": "https://ls-open.qingting.fm/live/1276/64k.m3u8",
		"programId": 12,
		"programName": "早间新闻",
		"regionName": "广东"
	}`)
	info, err := NewBroadcastChannelInfoFromJSON(raw)
	if err != nil {
		t.Fatalf("parse info: %v", err)
	}
	if info.ID != 131 || info.ChannelName != "东莞综合广播" || info.RegionName != "广东" {
		t.Fatalf("unexpected info: %+v", info)
	}
	if info.PlayURL == "" || info.ProgramID != 12 || info.ProgramName != "早间新闻" {
		t.Fatalf("unexpected program info: %+v", info)
	}
}

func TestNewDifmTrackFromJSONToSong(t *testing.T) {
	raw := []byte(`{
		"artist": "Max Freegrant",
		"audio": "http://m8.music.126.net/a.mp3?token=1",
		"channelId": 10505,
		"cover": "http://cover",
		"duration": 351,
		"id": 246811991,
		"name": "Green Forest"
	}`)
	track, err := NewDifmTrackFromJSON(raw)
	if err != nil {
		t.Fatalf("parse track: %v", err)
	}
	if track.Duration != 351*time.Second || track.ChannelID != 10505 {
		t.Fatalf("unexpected track: %+v", track)
	}
	song := track.Song("Deep Progressive House")
	if song.Id != track.ID || song.Name != "Green Forest" || song.DirectURL != track.Audio {
		t.Fatalf("unexpected song: %+v", song)
	}
	if len(song.Artists) != 1 || song.Artists[0].Name != "Max Freegrant" {
		t.Fatalf("unexpected artists: %+v", song.Artists)
	}
	if song.Album.Name != "Deep Progressive House" || song.PicUrl != "http://cover" {
		t.Fatalf("unexpected album: %+v", song.Album)
	}
}

func TestNewVoicelistFromJSON(t *testing.T) {
	raw := []byte(`{
		"resourceType": "voicelist",
		"baseInfo": {
			"id": 985021751,
			"name": "安全警长拉布拉多",
			"picUrl": "http://pic",
			"desc": "desc",
			"category": "亲子",
			"programCount": 31,
			"subCount": 70300,
			"subed": true,
			"dj": {"nickname": "通航飞行员"}
		}
	}`)
	voicelist, err := NewVoicelistFromJSON(raw, "baseInfo")
	if err != nil {
		t.Fatalf("parse voicelist: %v", err)
	}
	if voicelist.ID != 985021751 || voicelist.Name != "安全警长拉布拉多" {
		t.Fatalf("unexpected voicelist: %+v", voicelist)
	}
	if voicelist.Creator != "通航飞行员" || voicelist.Category != "亲子" {
		t.Fatalf("unexpected voicelist metadata: %+v", voicelist)
	}
	if voicelist.ProgramCount != 31 || voicelist.SubCount != 70300 || !voicelist.Subed {
		t.Fatalf("unexpected voicelist counts: %+v", voicelist)
	}
}
