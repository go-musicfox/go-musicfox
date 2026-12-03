package netease

import "testing"

func TestParsePodcastListPage(t *testing.T) {
	response := []byte(`{
		"code": 200,
		"count": 499,
		"hasMore": true,
		"djRadios": [
			{"id": 1, "name": "A", "picUrl": "http://pic", "dj": {"nickname": "n"}},
			{"id": 2, "name": "B"}
		]
	}`)
	page := parsePodcastListPage(response, 30)
	if len(page.Radios) != 2 || !page.HasMore || page.Total != 499 {
		t.Fatalf("unexpected page: %+v", page)
	}
}

func TestParsePodcastListPageFallbackHasMore(t *testing.T) {
	response := []byte(`{"code":200,"djRadios":[{"id":1,"name":"A"}]}`)
	if page := parsePodcastListPage(response, 1); !page.HasMore {
		t.Fatalf("full page without hasMore should allow next page: %+v", page)
	}
	if page := parsePodcastListPage(response, 2); page.HasMore {
		t.Fatalf("short page without hasMore should stop: %+v", page)
	}
}
