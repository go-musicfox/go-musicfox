package structs

import "testing"

func TestParseStyleTags(t *testing.T) {
	response := []byte(`{
		"code": 200,
		"data": [
			{
				"tagId": 1000,
				"tagName": "流行",
				"enName": "Pop",
				"level": 1,
				"picUrl": "pic",
				"childrenTags": [
					{"tagId": 1020, "tagName": "华语流行", "enName": "C-Pop", "level": 2, "childrenTags": null}
				]
			}
		]
	}`)

	tags := ParseStyleTags(response)
	if len(tags) != 1 {
		t.Fatalf("got %d tags, want 1", len(tags))
	}
	tag := tags[0]
	if tag.Id != 1000 || tag.Name != "流行" || tag.EnName != "Pop" || tag.Level != 1 || tag.PicUrl != "pic" {
		t.Errorf("unexpected tag: %+v", tag)
	}
	if len(tag.Children) != 1 {
		t.Fatalf("got %d children, want 1", len(tag.Children))
	}
	child := tag.Children[0]
	if child.Id != 1020 || child.Name != "华语流行" || child.EnName != "C-Pop" || child.Level != 2 {
		t.Errorf("unexpected child: %+v", child)
	}
}

func TestParseStyleTagsToleratesMissingFields(t *testing.T) {
	response := []byte(`{"data":[{"tagId":1,"tagName":"摇滚"},{"tagName":"无 id"}]}`)
	tags := ParseStyleTags(response)
	if len(tags) != 1 {
		t.Fatalf("got %d tags, want 1", len(tags))
	}
	if tags[0].EnName != "" || tags[0].Level != 0 || tags[0].Children != nil {
		t.Errorf("unexpected defaults: %+v", tags[0])
	}
}

func TestNewStyleDetail(t *testing.T) {
	response := []byte(`{
		"code": 200,
		"data": {
			"tagId": 1000,
			"name": "流行",
			"enName": "Pop",
			"parentNames": "",
			"desc": "流行音乐",
			"cover": ["https://example.com/cover.jpg"],
			"songNum": "999999+",
			"artistNum": "1000+",
			"tabs": ["song"]
		}
	}`)

	detail, err := NewStyleDetail(response)
	if err != nil {
		t.Fatalf("NewStyleDetail error: %v", err)
	}
	if detail.Id != 1000 || detail.Name != "流行" || detail.EnName != "Pop" {
		t.Errorf("unexpected detail: %+v", detail)
	}
	if detail.Desc != "流行音乐" || detail.SongNum != "999999+" || detail.ArtistNum != "1000+" {
		t.Errorf("unexpected detail stats: %+v", detail)
	}
	if len(detail.Cover) != 1 || detail.Cover[0] != "https://example.com/cover.jpg" {
		t.Errorf("unexpected cover: %+v", detail.Cover)
	}
}

func TestNewStyleDetailNullData(t *testing.T) {
	detail, err := NewStyleDetail([]byte(`{"code":200,"data":null}`))
	if err == nil {
		t.Fatal("NewStyleDetail should reject null data")
	}
	if detail.Id != 0 || detail.Name != "" || len(detail.Cover) != 0 {
		t.Errorf("detail = %+v, want zero value", detail)
	}
}
