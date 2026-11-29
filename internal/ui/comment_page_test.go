package ui

import (
	"strings"
	"testing"

	"github.com/anhoder/foxful-cli/model"

	ne "github.com/go-musicfox/go-musicfox/internal/netease"
	"github.com/go-musicfox/go-musicfox/internal/structs"
)

func setupCommentI18n(t *testing.T) {
	t.Helper()
	prev := model.DefaultCatalog().Locale()
	SetupI18n("zh")
	t.Cleanup(func() { model.SetLocale(prev) })
}

func TestCommentInputPageTitle(t *testing.T) {
	setupCommentI18n(t)
	n := &Netease{}

	page := NewCommentInputPage(n, CommentTarget{
		ResourceType: ne.CommentResourceSong,
		ResourceID:   1,
		ResourceName: "晴天",
	}, nil)
	if page.menuTitle.Title != "评论：晴天" {
		t.Errorf("new comment title = %q", page.menuTitle.Title)
	}

	page = NewCommentInputPage(n, CommentTarget{
		ResourceType: ne.CommentResourceSong,
		ResourceID:   1,
		ResourceName: "晴天",
		ReplyTo:      &structs.Comment{Id: 9, User: structs.User{Nickname: "阿明"}},
	}, nil)
	if page.menuTitle.Title != "回复 @阿明" {
		t.Errorf("reply title = %q", page.menuTitle.Title)
	}

	page = NewCommentInputPage(n, CommentTarget{
		ResourceType: ne.CommentResourceSong,
		ResourceID:   1,
		ResourceName: "晴天",
		ReplyTo:      &structs.Comment{Id: 9},
	}, nil)
	if !strings.Contains(page.menuTitle.Title, "未知用户") {
		t.Errorf("deleted user reply title = %q", page.menuTitle.Title)
	}
}

func TestCommentInputPageRejectsBlankContent(t *testing.T) {
	setupCommentI18n(t)
	page := NewCommentInputPage(&Netease{}, CommentTarget{
		ResourceType: ne.CommentResourceSong,
		ResourceID:   1,
		ResourceName: "晴天",
	}, nil)
	page.input.SetValue("   \n  ")

	next, _ := page.enterHandler()
	if next != page {
		t.Fatalf("blank content should stay on input page")
	}
	if page.tips == "" {
		t.Fatal("blank content should show a validation tip")
	}
}
