package ui

import (
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"strings"
	"testing"

	"github.com/anhoder/foxful-cli/model"
	"github.com/go-musicfox/netease-music/util"

	ne "github.com/go-musicfox/go-musicfox/internal/netease"
	"github.com/go-musicfox/go-musicfox/internal/playlist"
	"github.com/go-musicfox/go-musicfox/internal/structs"
)

func TestSongCommentActionsTargetResource(t *testing.T) {
	for _, podcast := range []bool{true, false} {
		for _, selected := range []bool{true, false} {
			t.Run(fmt.Sprintf("podcast=%v/selected=%v", podcast, selected), func(t *testing.T) {
				app, n := newFormPageTestApp(t)
				n.coverRenderer = &CoverRenderer{}
				n.player = &Player{playlistManager: playlist.NewPlaylistManager()}
				selectedSong := structs.Song{Id: 111, Name: "Selected"}
				playingSong := structs.Song{Id: 222, Name: "Playing"}
				kind, prefix := ne.CommentResourceSong, "R_SO_4_"
				if podcast {
					selectedSong.DjRadioEpisodeId = 3734037247
					playingSong.DjRadioEpisodeId = 3734037248
					kind, prefix = ne.CommentResourcePodcast, "A_DJ_1_"
				}
				if err := n.player.playlistManager.Initialize(0, []structs.Song{playingSong}); err != nil {
					t.Fatal(err)
				}
				menu := &multiroomSongsMenu{baseMenu: newBaseMenu(n), songs: []structs.Song{selectedSong}}
				app.MustMain().EnterMenu(menu, &model.MenuItem{Title: "Songs"})
				want := playingSong
				if selected {
					want = selectedSong
				}
				id := want.Id
				if podcast {
					id = want.DjRadioEpisodeId
				}
				previousTransport := http.DefaultTransport
				previousJar, previousUNM, previousProxy := util.GetGlobalCookieJar(), util.UNMSwitch, util.UNMProxyURL
				jar, _ := cookiejar.New(nil)
				util.SetGlobalCookieJar(jar)
				util.UNMSwitch, util.UNMProxyURL = false, ""
				requests := 0
				http.DefaultTransport = togetherUITransport(func(request *http.Request) (*http.Response, error) {
					requests++
					if request.URL.Path != "/eapi/v2/resource/comments" {
						t.Fatalf("unexpected network request: %s", request.URL)
					}
					payload := togetherOperationPayload(t, request)
					if got, expected := payload["threadId"], fmt.Sprintf("%s%d", prefix, id); got != expected {
						t.Fatalf("threadId = %v, want %s", got, expected)
					}
					return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"code":200,"data":{"totalCount":1,"comments":[{"commentId":123,"content":"Visible comment"}]}}`)), Request: request}, nil
				})
				t.Cleanup(func() {
					http.DefaultTransport = previousTransport
					util.SetGlobalCookieJar(previousJar)
					util.UNMSwitch, util.UNMProxyURL = previousUNM, previousProxy
				})
				found := false
				commentTitle := model.T(MsgCommentOpenSong)
				if podcast {
					commentTitle = "节目评论"
				}
				for _, action := range buildSongActions(n, selected) {
					if action.page == nil || !strings.HasSuffix(action.title.Title, commentTitle) {
						continue
					}
					found = true
					action.page()
					app.Update(app.MustMain().Msg())
					page, ok := app.CurPage().(*CommentListPage)
					if !ok {
						t.Fatal("comment action did not open a comment list")
					}
					if page.resourceType != kind || page.resourceID != id || page.resourceTitle != want.Name {
						t.Fatalf("wrong resource: type=%d id=%d title=%q", page.resourceType, page.resourceID, page.resourceTitle)
					}
					if len(page.comments) != 1 || page.comments[0].Content != "Visible comment" {
						t.Fatalf("comments not displayed: %+v, error=%q", page.comments, page.loadErr)
					}
				}
				if !found || requests != 1 {
					t.Fatalf("comment action found=%v, requests=%d", found, requests)
				}
			})
		}
	}
}

func TestPodcastCommentTargetsSurviveNavigation(t *testing.T) {
	app, n := newFormPageTestApp(t)
	n.user = &structs.User{UserId: 1}
	page := NewCommentListPage(n, ne.CommentResourcePodcast, 3734037247, "Episode")
	root := structs.Comment{Id: 123, Content: "Comment"}
	reply := structs.Comment{Id: 124, Content: "Reply"}
	page.rows = []commentRow{{kind: rowPost}, {kind: rowComment, comment: root}, {kind: rowReply, comment: reply, rootID: root.Id}}
	for index := range page.rows {
		page.selected = index
		input, ok := page.activateSelected().(*CommentInputPage)
		if !ok {
			t.Fatalf("row %d did not open the comment editor", index)
		}
		if input.target.ResourceType != ne.CommentResourcePodcast || input.target.ResourceID != 3734037247 {
			t.Fatalf("row %d lost podcast resource: %+v", index, input.target)
		}
		if index == 0 && input.target.ReplyTo != nil {
			t.Fatal("post row became a reply")
		}
		if index > 0 && (input.target.ReplyTo == nil || input.target.ReplyTo.Id != page.rows[index].comment.Id) {
			t.Fatalf("wrong reply target for row %d: %+v", index, input.target)
		}
		if index == 2 && input.target.RootID != root.Id {
			t.Fatalf("floor reply lost its root: %+v", input.target)
		}
	}
	page.selected = 2
	target := page.replyTarget(reply)
	if target.ResourceType != ne.CommentResourcePodcast || target.ResourceID != 3734037247 || target.RootID != root.Id {
		t.Fatalf("keyboard reply lost podcast target: %+v", target)
	}
	detail, _ := page.handleKey(app, "v")
	view, ok := detail.(*CommentDetailPage)
	if !ok || view.resourceType != ne.CommentResourcePodcast || view.resourceID != 3734037247 || view.comment.Id != reply.Id {
		t.Fatalf("detail lost podcast target: %+v", detail)
	}
}
