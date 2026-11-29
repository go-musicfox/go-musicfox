package netease

import (
	"testing"

	_struct "github.com/go-musicfox/go-musicfox/utils/struct"
)

func TestParseCommentPage(t *testing.T) {
	response := []byte(`{
		"code": 200,
		"data": {
			"totalCount": 42,
			"hasMore": true,
			"cursor": "next-cursor",
			"comments": [{"commentId": 1, "content": "hi"}]
		}
	}`)
	page := parseCommentPage(response)
	if page.Total != 42 || !page.HasMore || page.Cursor != "next-cursor" {
		t.Errorf("unexpected page meta: %+v", page)
	}
	if len(page.Comments) != 1 || page.Comments[0].Id != 1 {
		t.Errorf("unexpected comments: %+v", page.Comments)
	}
}

func TestParseFloorPageCursorAndMore(t *testing.T) {
	numericTime := []byte(`{
		"code": 200,
		"data": {
			"time": 1700000000000,
			"more": true,
			"totalCount": 8,
			"comments": [{"commentId": 11, "content": "reply"}]
		}
	}`)
	page := parseFloorPage(numericTime)
	if page.Cursor != "1700000000000" || !page.More || page.Total != 8 {
		t.Errorf("unexpected numeric-time page: %+v", page)
	}

	stringCursor := []byte(`{
		"code": 200,
		"data": {
			"hasMore": true,
			"cursor": "abc",
			"comments": []
		}
	}`)
	page = parseFloorPage(stringCursor)
	if page.Cursor != "abc" || !page.More {
		t.Errorf("unexpected string-cursor page: %+v", page)
	}
}

func TestResponseMessage(t *testing.T) {
	cases := []struct {
		name     string
		response string
		want     string
	}{
		{"message", `{"message":"too fast"}`, "too fast"},
		{"msg", `{"msg":"denied"}`, "denied"},
		{"data message", `{"data":{"message":"nested"}}`, "nested"},
		{"empty", `{"code":200}`, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := responseMessage([]byte(tc.response)); got != tc.want {
				t.Errorf("responseMessage = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestShouldFallbackCommentWrite(t *testing.T) {
	for _, code := range []_struct.ResCode{_struct.NeedLogin, _struct.TooManyRequests} {
		if shouldFallbackCommentWrite(code) {
			t.Errorf("code %d should not fall back", code)
		}
	}
	for _, code := range []_struct.ResCode{_struct.Success, _struct.UnknownError, _struct.NetworkError, _struct.PasswordError} {
		if !shouldFallbackCommentWrite(code) {
			t.Errorf("code %d should fall back", code)
		}
	}
}
