package netease

import (
	"testing"

	_struct "github.com/go-musicfox/go-musicfox/utils/struct"
)

func TestParseStyleSongPage(t *testing.T) {
	response := []byte(`{
		"code": 200,
		"data": {
			"page": {"cursor": 3, "size": 2, "total": 10, "more": true},
			"songs": [{
				"id": 11,
				"name": "海屿你",
				"ar": [{"id": 22, "name": "马也_Crabbit"}],
				"al": {"id": 33, "name": "海屿你"},
				"dt": 295940
			}]
		}
	}`)

	page := parseStyleSongPage(response, 3)
	if page.Cursor != 3 || page.NextCursor != 4 || page.Total != 10 || !page.More {
		t.Errorf("unexpected page meta: %+v", page)
	}
	if len(page.Items) != 1 {
		t.Fatalf("got %d songs, want 1", len(page.Items))
	}
	song := page.Items[0]
	if song.Id != 11 || song.Name != "海屿你" || song.Album.Id != 33 || song.ArtistName() != "马也_Crabbit" {
		t.Errorf("unexpected song: %+v", song)
	}
}

func TestParseStylePageMetaInfersMoreFromTotal(t *testing.T) {
	response := []byte(`{"data":{"page":{"total":10},"songs":[{"id":1,"name":"a","ar":[],"al":{},"dt":0}]}}`)
	page := parseStyleSongPage(response, 0)
	if !page.More {
		t.Errorf("page should have more: %+v", page)
	}

	empty := []byte(`{"data":{"page":{"total":10,"more":true},"songs":[]}}`)
	page = parseStyleSongPage(empty, 0)
	if page.More {
		t.Errorf("empty page must not have more: %+v", page)
	}
}

func TestParseStylePlaylistPage(t *testing.T) {
	response := []byte(`{
		"code": 200,
		"data": {
			"page": {"cursor": 0, "size": 1, "total": 1, "more": false},
			"playlist": [{"id": 123, "name": "流行热歌", "userName": "云音乐", "userId": 7}]
		}
	}`)
	page := parseStylePlaylistPage(response, 0)
	if len(page.Items) != 1 || page.Items[0].Id != 123 || page.Items[0].Name != "流行热歌" {
		t.Fatalf("unexpected playlist page: %+v", page)
	}
	if page.More {
		t.Errorf("page should not have more: %+v", page)
	}
}

func TestParseStyleArtistPage(t *testing.T) {
	response := []byte(`{
		"code": 200,
		"data": {
			"page": {"cursor": 0, "size": 1, "total": 1, "more": false},
			"artists": [{"id": 6452, "name": "周杰伦"}]
		}
	}`)
	page := parseStyleArtistPage(response, 0)
	if len(page.Items) != 1 || page.Items[0].Id != 6452 || page.Items[0].Name != "周杰伦" {
		t.Fatalf("unexpected artist page: %+v", page)
	}
}

func TestParseStyleRecommendSongsVariants(t *testing.T) {
	nested := []byte(`{"data":{"songs":[{"id":1,"name":"a","ar":[],"al":{},"dt":0}]}}`)
	songs := parseStyleRecommendSongs(nested)
	if len(songs) != 1 || songs[0].Id != 1 {
		t.Fatalf("nested songs parse failed: %+v", songs)
	}

	daily := []byte(`{"data":{"dailySongs":[{"id":2,"name":"b","ar":[],"al":{},"dt":0}]}}`)
	songs = parseStyleRecommendSongs(daily)
	if len(songs) != 1 || songs[0].Id != 2 {
		t.Fatalf("dailySongs parse failed: %+v", songs)
	}

	array := []byte(`{"data":[{"id":3,"name":"c","ar":[],"al":{},"dt":0}]}`)
	songs = parseStyleRecommendSongs(array)
	if len(songs) != 1 || songs[0].Id != 3 {
		t.Fatalf("array songs parse failed: %+v", songs)
	}
}

func TestParseStyleRecommendConfig(t *testing.T) {
	response := []byte(`{
		"code": 200,
		"data": {
			"categorys": [{
				"categoryId": 1000,
				"categoryName": "曲风",
				"tagVOList": [
					{"categoryId": 1000, "tagId": 10001, "tagName": "华语流行"},
					{"categoryId": 1000, "tagId": 10013, "tagName": "R&B"}
				]
			}],
			"tags": [
				{"categoryId": 1000, "tagId": 10001, "tagName": "华语流行"}
			]
		}
	}`)
	cfg := parseStyleRecommendConfig(response)
	if len(cfg.Categories) != 1 {
		t.Fatalf("got %d categories, want 1", len(cfg.Categories))
	}
	category := cfg.Categories[0]
	if category.ID != 1000 || category.Name != "曲风" || len(category.Tags) != 2 {
		t.Errorf("unexpected category: %+v", category)
	}
	if category.Tags[0].TagID != 10001 || category.Tags[0].CategoryID != 1000 || category.Tags[0].Name != "华语流行" {
		t.Errorf("unexpected tag: %+v", category.Tags[0])
	}
	if len(cfg.SelectedTagIDs) != 1 || cfg.SelectedTagIDs[0] != 10001 || cfg.CategoryID != 1000 {
		t.Errorf("unexpected selection: %+v", cfg)
	}
}

func TestParseStyleRecommendSelection(t *testing.T) {
	response := []byte(`{
		"data": {
			"tags": {
				"categoryId": 1000,
				"categoryName": "曲风",
				"tagVOList": [
					{"categoryId": 1000, "tagId": 10001, "tagName": "华语流行"},
					{"categoryId": 1000, "tagId": 10013, "tagName": "R&B"}
				]
			}
		}
	}`)
	ids, categoryID := parseStyleRecommendSelection(response)
	if categoryID != 1000 || len(ids) != 2 || ids[0] != 10001 || ids[1] != 10013 {
		t.Errorf("unexpected selection: ids=%v category=%d", ids, categoryID)
	}
}

func TestResolveStyleRecommendCode(t *testing.T) {
	systemError := []byte(`{"code":301,"message":"系统错误"}`)
	if code := resolveStyleRecommendCode(200, systemError); code != _struct.UnknownError {
		t.Errorf("system error code = %d, want UnknownError", code)
	}
	needLogin := []byte(`{"code":301,"message":"需要登录"}`)
	if code := resolveStyleRecommendCode(200, needLogin); code != _struct.NeedLogin {
		t.Errorf("need-login code = %d, want NeedLogin", code)
	}
}
