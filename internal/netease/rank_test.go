package netease

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"reflect"
	"strings"
	"testing"

	"github.com/go-musicfox/netease-music/util"

	"github.com/go-musicfox/go-musicfox/internal/structs"
	_struct "github.com/go-musicfox/go-musicfox/utils/struct"
)

type rankRoundTripper func(*http.Request) (*http.Response, error)

func (f rankRoundTripper) RoundTrip(request *http.Request) (*http.Response, error) {
	return f(request)
}

type rankReply struct {
	path string
	body string
	err  error
}

// Exercise the real SDK while preventing any request from reaching the network.
func mockRankNetwork(t *testing.T, replies ...rankReply) {
	t.Helper()
	transport := http.DefaultTransport
	jar := util.GetGlobalCookieJar()
	unm := util.UNMSwitch
	cleanJar, _ := cookiejar.New(nil)
	util.SetGlobalCookieJar(cleanJar)
	util.UNMSwitch = false
	next := 0
	http.DefaultTransport = rankRoundTripper(func(request *http.Request) (*http.Response, error) {
		if next >= len(replies) {
			t.Fatalf("unexpected request %s", request.URL.Path)
		}
		reply := replies[next]
		next++
		if request.URL.Path != reply.path {
			t.Fatalf("request path = %s, want %s", request.URL.Path, reply.path)
		}
		if reply.err != nil {
			return nil, reply.err
		}
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(reply.body)), Request: request}, nil
	})
	t.Cleanup(func() {
		http.DefaultTransport = transport
		util.SetGlobalCookieJar(jar)
		util.UNMSwitch = unm
		if next != len(replies) {
			t.Errorf("made %d requests, want %d", next, len(replies))
		}
	})
}

func TestFetchRanksNewList(t *testing.T) {
	mockRankNetwork(t, rankReply{path: "/weapi/toplist/detail/v2", body: `{"code":200,"data":[
		{"list":[{"id":2,"name":"Second","updateFrequency":"daily","targetType":"PLAYLIST"},{"id":0,"name":"Invalid"},{"id":-1,"name":"Negative"},{"id":3,"name":"External","targetType":"H5"}]},
		{"list":[{"id":2,"name":"Duplicate"},{"id":4,"name":"  "},{"id":1,"name":"First"}]}]}`})
	ranks, code := FetchRanks()
	want := []structs.Rank{{Id: 2, Name: "Second", Frequency: "daily"}, {Id: 1, Name: "First"}}
	if code != _struct.Success || !reflect.DeepEqual(ranks, want) {
		t.Fatalf("FetchRanks() = %+v, %v; want %+v", ranks, code, want)
	}
}

func TestFetchRanksFallback(t *testing.T) {
	for _, body := range []string{`{"code":400}`, `{"code":200}`, `{"code":200,"data":null}`, `{"code":200,"data":{}}`, `{"code":200,"data":[{}]}`, `<html>gateway error</html>`} {
		t.Run(body, func(t *testing.T) {
			mockRankNetwork(t,
				rankReply{path: "/weapi/toplist/detail/v2", body: body},
				rankReply{path: "/weapi/toplist", body: `{"code":200,"list":[{"id":3,"name":"Legacy","updateFrequency":"weekly"},{"id":3,"name":"Duplicate"}]}`},
			)
			ranks, code := FetchRanks()
			if code != _struct.Success || !reflect.DeepEqual(ranks, []structs.Rank{{Id: 3, Name: "Legacy", Frequency: "weekly"}}) {
				t.Fatalf("fallback = %+v, %v", ranks, code)
			}
		})
	}
}

func TestFetchRanksEmptyAndErrors(t *testing.T) {
	for _, tt := range []struct {
		name    string
		replies []rankReply
		code    _struct.ResCode
	}{
		{"empty new list", []rankReply{{path: "/weapi/toplist/detail/v2", body: `{"code":200,"data":[]}`}}, _struct.Success},
		{"empty category", []rankReply{{path: "/weapi/toplist/detail/v2", body: `{"code":200,"data":[{"list":[]}]}`}}, _struct.Success},
		{"empty legacy", []rankReply{{path: "/weapi/toplist/detail/v2", body: `{"code":400}`}, {path: "/weapi/toplist", body: `{"code":200,"list":[]}`}}, _struct.Success},
		{"legacy auth", []rankReply{{path: "/weapi/toplist/detail/v2", body: `{"code":400}`}, {path: "/weapi/toplist", body: `{"code":301}`}}, _struct.NeedLogin},
		{"legacy malformed", []rankReply{{path: "/weapi/toplist/detail/v2", body: `{"code":400}`}, {path: "/weapi/toplist", body: `{"code":200,"list":{}}`}}, _struct.NetworkError},
		{"legacy partial", []rankReply{{path: "/weapi/toplist/detail/v2", body: `{"code":400}`}, {path: "/weapi/toplist", body: `{"code":200,"list":[{"id":1,"name":"Valid"},{"id":"bad","name":"Invalid"}]}`}}, _struct.NetworkError},
		{"network", []rankReply{{path: "/weapi/toplist/detail/v2", err: errors.New("offline")}, {path: "/weapi/toplist", err: errors.New("offline")}}, _struct.NetworkError},
	} {
		t.Run(tt.name, func(t *testing.T) {
			mockRankNetwork(t, tt.replies...)
			ranks, code := FetchRanks()
			if code != tt.code || len(ranks) != 0 {
				t.Fatalf("FetchRanks() = %+v, %v; want empty, %v", ranks, code, tt.code)
			}
		})
	}
}

func TestFetchRankDetailSnapshot(t *testing.T) {
	mockRankNetwork(t, rankReply{path: "/eapi/playlist/v4/detail", body: `{"code":200,"playlist":{"id":7,"name":"Chart","trackIds":[{"id":4},{"id":2},{"id":4},{"id":0},{"id":-1},{"id":3},{"id":2}]}}`})
	detail, code := FetchRankDetail(7)
	if code != _struct.Success || detail.Rank.Id != 7 || detail.Rank.Name != "Chart" || !reflect.DeepEqual(detail.TrackIDs, []int64{4, 2, 3}) {
		t.Fatalf("FetchRankDetail() = %+v, %v", detail, code)
	}
}

func TestFetchRankDetailFallbackAndErrors(t *testing.T) {
	for _, tt := range []struct {
		name    string
		replies []rankReply
		code    _struct.ResCode
	}{
		{"v6 fallback", []rankReply{{path: "/eapi/playlist/v4/detail", body: `{"code":400}`}, {path: "/weapi/v6/playlist/detail", body: `{"code":200,"playlist":{"id":7,"name":"Empty","trackIds":[]}}`}}, _struct.Success},
		{"empty", []rankReply{{path: "/eapi/playlist/v4/detail", body: `{"code":200,"playlist":{"id":7,"name":"Empty","trackIds":[]}}`}}, _struct.Success},
		{"different chart", []rankReply{{path: "/eapi/playlist/v4/detail", body: `{"code":200,"playlist":{"id":8,"name":"Wrong","trackIds":[]}}`}}, _struct.NetworkError},
		{"null playlist", []rankReply{{path: "/eapi/playlist/v4/detail", body: `{"code":200,"playlist":null}`}}, _struct.NetworkError},
		{"missing IDs", []rankReply{{path: "/eapi/playlist/v4/detail", body: `{"code":200,"playlist":{"id":7,"name":"Incomplete","tracks":[]}}`}}, _struct.NetworkError},
		{"null IDs", []rankReply{{path: "/eapi/playlist/v4/detail", body: `{"code":200,"playlist":{"id":7,"name":"Incomplete","trackIds":null}}`}}, _struct.NetworkError},
		{"invalid ID structure", []rankReply{{path: "/eapi/playlist/v4/detail", body: `{"code":200,"playlist":{"id":7,"name":"Chart","trackIds":[{"id":1},{"id":"bad"}]}}`}}, _struct.NetworkError},
		{"auth", []rankReply{{path: "/eapi/playlist/v4/detail", body: `{"code":301}`}}, _struct.NeedLogin},
		{"rate limit", []rankReply{{path: "/eapi/playlist/v4/detail", body: `{"code":-462}`}}, _struct.TooManyRequests},
		{"fallback business error", []rankReply{{path: "/eapi/playlist/v4/detail", body: `{"code":400}`}, {path: "/weapi/v6/playlist/detail", body: `{"code":404}`}}, _struct.PasswordError},
	} {
		t.Run(tt.name, func(t *testing.T) {
			mockRankNetwork(t, tt.replies...)
			detail, code := FetchRankDetail(7)
			if code != tt.code {
				t.Fatalf("FetchRankDetail() code = %v; want %v", code, tt.code)
			}
			if code == _struct.Success {
				if detail.Rank.Id != 7 || len(detail.TrackIDs) != 0 {
					t.Fatalf("unexpected empty chart: %+v", detail)
				}
			} else if detail.Rank.Id != 0 || detail.TrackIDs != nil {
				t.Fatalf("failed response published partial chart: %+v", detail)
			}
		})
	}
}

func TestFetchRankSongsSnapshotPages(t *testing.T) {
	tracks := make([]map[string]int64, 0, 56)
	for id := int64(1); id <= 53; id++ {
		tracks = append(tracks, map[string]int64{"id": id})
	}
	tracks = append(tracks[:50], append([]map[string]int64{{"id": 1}, {"id": 50}, {"id": 0}}, tracks[50:]...)...)
	encoded, _ := json.Marshal(tracks)
	mockRankNetwork(t,
		rankReply{path: "/eapi/playlist/v4/detail", body: fmt.Sprintf(`{"code":200,"playlist":{"id":7,"name":"Chart","trackIds":%s}}`, encoded)},
		rankReply{path: "/weapi/v3/song/detail", body: `{"code":200,"songs":[{"id":50,"name":"Fifty"},{"id":2,"name":"Two"},{"id":2,"name":"Duplicate"},{"id":1,"name":"One"},{"id":51,"name":"Unrequested"}]}`},
		rankReply{path: "/weapi/v3/song/detail", body: `{"code":200,"songs":[{"id":53,"name":"Last"},{"id":1,"name":"Previous page"},{"id":51,"name":"Fifty one"}]}`},
	)
	detail, code := FetchRankDetail(7)
	if code != _struct.Success || len(detail.TrackIDs) != 53 {
		t.Fatalf("snapshot = %+v, %v", detail, code)
	}
	first, code := FetchRankSongs(detail.TrackIDs, 0)
	if code != _struct.Success || first.NextOffset != 50 || !first.More || !reflect.DeepEqual(rankSongIDs(first.Songs), []int64{1, 2, 50}) || first.Songs[1].Name != "Two" {
		t.Fatalf("first page = %+v, %v", first, code)
	}
	last, code := FetchRankSongs(detail.TrackIDs, first.NextOffset)
	if code != _struct.Success || last.NextOffset != 53 || last.More || !reflect.DeepEqual(rankSongIDs(last.Songs), []int64{51, 53}) {
		t.Fatalf("last page = %+v, %v", last, code)
	}
	for _, offset := range []int{53, 99} {
		page, code := FetchRankSongs(detail.TrackIDs, offset)
		if code != _struct.Success || page.NextOffset != 53 || page.More || len(page.Songs) != 0 {
			t.Fatalf("past end page = %+v, %v", page, code)
		}
	}
}

func TestFetchRankSongsFailureCanRetry(t *testing.T) {
	for _, tt := range []struct {
		name  string
		reply rankReply
		code  _struct.ResCode
	}{
		{"business", rankReply{body: `{"code":301,"songs":[{"id":1}]}`}, _struct.NeedLogin},
		{"network", rankReply{err: errors.New("offline")}, _struct.NetworkError},
		{"HTML", rankReply{body: `<html>Bad gateway</html>`}, _struct.NetworkError},
		{"missing songs", rankReply{body: `{"code":200}`}, _struct.NetworkError},
		{"null songs", rankReply{body: `{"code":200,"songs":null}`}, _struct.NetworkError},
		{"wrong shape", rankReply{body: `{"code":200,"songs":{}}`}, _struct.NetworkError},
		{"partial malformed", rankReply{body: `{"code":200,"songs":[{"id":1},{"id":"bad"}]}`}, _struct.NetworkError},
	} {
		t.Run(tt.name, func(t *testing.T) {
			tt.reply.path = "/weapi/v3/song/detail"
			mockRankNetwork(t, tt.reply, rankReply{path: "/weapi/v3/song/detail", body: `{"code":200,"songs":[{"id":2},{"id":1}]}`})
			ids := []int64{1, 2}
			failed, code := FetchRankSongs(ids, 0)
			if code != tt.code || failed.Songs != nil || failed.NextOffset != 0 || failed.More {
				t.Fatalf("failed page published state = %+v, %v; want %v", failed, code, tt.code)
			}
			retry, code := FetchRankSongs(ids, 0)
			if code != _struct.Success || retry.NextOffset != 2 || retry.More || !reflect.DeepEqual(rankSongIDs(retry.Songs), []int64{1, 2}) {
				t.Fatalf("retry page = %+v, %v", retry, code)
			}
		})
	}
}

func TestFetchRankSongsEmptyPages(t *testing.T) {
	ids := make([]int64, 51)
	for i := range ids {
		ids[i] = int64(i + 1)
	}
	mockRankNetwork(t, rankReply{path: "/weapi/v3/song/detail", body: `{"code":200,"songs":[]}`}, rankReply{path: "/weapi/v3/song/detail", body: `{"code":200,"songs":[]}`})
	page, code := FetchRankSongs(ids, 0)
	if code != _struct.Success || page.NextOffset != 50 || !page.More || len(page.Songs) != 0 {
		t.Fatalf("missing songs must consume IDs without ending snapshot: %+v, %v", page, code)
	}
	page, code = FetchRankSongs(ids, page.NextOffset)
	if code != _struct.Success || page.NextOffset != 51 || page.More || len(page.Songs) != 0 {
		t.Fatalf("empty last page = %+v, %v", page, code)
	}
	page, code = FetchRankSongs(nil, 0)
	if code != _struct.Success || page.NextOffset != 0 || page.More || len(page.Songs) != 0 {
		t.Fatalf("empty snapshot = %+v, %v", page, code)
	}
}

func rankSongIDs(songs []structs.Song) []int64 {
	ids := make([]int64, len(songs))
	for i, song := range songs {
		ids[i] = song.Id
	}
	return ids
}
