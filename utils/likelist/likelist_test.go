package likelist

import (
	"io"
	"net/http"
	"strings"
	"testing"

	_struct "github.com/go-musicfox/go-musicfox/utils/struct"
)

type likeListTransport func(*http.Request) (*http.Response, error)

func (f likeListTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestRandomSongID(t *testing.T) {
	previousList, previousOwner := likeList, ownerID
	t.Cleanup(func() { likeList, ownerID = previousList, previousOwner })
	ownerID = 7
	likeList = LikeList{}
	if id := RandomSongID(7); id != 0 {
		t.Fatalf("empty favorites returned %d", id)
	}
	likeList = LikeList{11: {}, 22: {}, 33: {}}
	for range 20 {
		if id := RandomSongID(7); !IsLikeSong(id) {
			t.Fatalf("selected non-favorite %d", id)
		}
	}
	if id := RandomSongID(8); id != 0 {
		t.Fatalf("another account reused favorite %d", id)
	}
	likeList = LikeList{22: {}}
	if id := RandomSongID(7); id != 22 {
		t.Fatalf("single favorite returned %d", id)
	}
}

func TestRefreshLikeList(t *testing.T) {
	previousList, previousOwner, previousTransport := likeList, ownerID, http.DefaultTransport
	t.Cleanup(func() { likeList, ownerID, http.DefaultTransport = previousList, previousOwner, previousTransport })
	for _, tc := range []struct {
		name string
		body string
		code _struct.ResCode
		want int64
	}{
		{"populated", `{"code":200,"ids":[22]}`, _struct.Success, 22},
		{"empty", `{"code":200,"ids":[]}`, _struct.Success, 0},
		{"expired login", `{"code":301}`, _struct.NeedLogin, 11},
		{"network error", `{"code":520}`, _struct.NetworkError, 11},
		{"malformed response", `{"code":200}`, _struct.NetworkError, 11},
	} {
		t.Run(tc.name, func(t *testing.T) {
			likeList, ownerID = LikeList{11: {}}, 7
			http.DefaultTransport = likeListTransport(func(r *http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(tc.body)), Request: r}, nil
			})
			if code := RefreshLikeList(7); code != tc.code {
				t.Fatalf("status = %v, want %v", code, tc.code)
			}
			if id := RandomSongID(7); id != tc.want {
				t.Fatalf("cached favorite = %d, want %d", id, tc.want)
			}
		})
	}
}
