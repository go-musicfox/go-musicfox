package structs

import (
	"fmt"
	"testing"
)

func TestParsePodcastCategories(t *testing.T) {
	response := []byte(`{
		"code": 200,
		"data": {
			"parentCategoryVoList": [
				{
					"id": "0020141111",
					"name": "精品播客",
					"desc": "深度对谈",
					"coverUrl": "http://cover",
					"subCategoryVO": [
						{"id": "000", "name": "全部"},
						{"id": "3", "name": "情感"}
					]
				},
				{
					"id": "3",
					"name": "情感",
					"subCategoryVO": [
						{"id": "000", "name": "全部"},
						{"id": "469052", "name": "情感故事"}
					]
				}
			]
		}
	}`)
	parents := ParsePodcastCategories(response)
	if len(parents) != 2 {
		t.Fatalf("unexpected parents: %+v", parents)
	}
	if parents[0].ID != "0020141111" || parents[0].Name != "精品播客" {
		t.Fatalf("unexpected parent: %+v", parents[0])
	}
	if len(parents[0].Children) != 1 || parents[0].Children[0].ID != "3" {
		t.Fatalf("placeholder category not filtered: %+v", parents[0].Children)
	}

	entries := FlattenPodcastCategories(parents)
	if len(entries) != 2 {
		t.Fatalf("duplicate categories not removed: %+v", entries)
	}
	if entries[0].Category.ID != "3" || entries[0].ParentName != "精品播客" {
		t.Fatalf("unexpected first entry: %+v", entries[0])
	}
	if entries[1].Category.ID != "469052" || entries[1].ParentName != "情感" {
		t.Fatalf("unexpected second entry: %+v", entries[1])
	}
}

func TestFlattenPodcastCategoriesEmpty(t *testing.T) {
	entries := FlattenPodcastCategories([]PodcastCategory{{ID: "1", Name: "empty"}})
	if len(entries) != 0 {
		t.Fatalf("parents without children must not be selectable: %+v", entries)
	}
}

func TestPodcastProgramMetadataAndCoverFallback(t *testing.T) {
	for _, tc := range []struct {
		name, cover, radioCover, albumCover, want string
	}{
		{"episode", "episode.jpg", "radio.jpg", "album.jpg", "episode.jpg"},
		{"radio", "", "radio.jpg", "album.jpg", "radio.jpg"},
		{"album", "", "", "album.jpg", "album.jpg"},
		{"missing", "", "", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := []byte(fmt.Sprintf(`{"program":{"id":99,"createTime":1735689600000,"coverUrl":%q,"mainSong":{"id":42,"name":"Episode","album":{"id":0,"picUrl":%q}},"radio":{"id":7,"name":"Podcast","picUrl":%q,"dj":{"userId":8,"nickname":"Host"},"privacy":true}}}`, tc.cover, tc.albumCover, tc.radioCover))
			song, err := NewSongFromDjRankProgramJson(raw)
			if err != nil {
				t.Fatal(err)
			}
			if song.Id != 42 || song.DjRadioEpisodeId != 99 || song.PublishTime != 1735689600000 || song.Album.PicUrl != tc.want {
				t.Fatalf("incorrect program metadata: %+v", song)
			}
			if song.DjRadio.Id != 7 || song.DjRadio.Dj.Nickname != "Host" || !song.DjRadio.Privacy || song.ArtistName() != "Host" {
				t.Fatalf("nested radio metadata lost: %+v", song.DjRadio)
			}
		})
	}
}
