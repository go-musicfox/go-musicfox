package ui

import (
	"strings"
	"testing"

	"github.com/anhoder/foxful-cli/model"

	togetherpkg "github.com/go-musicfox/go-musicfox/internal/together"
)

func modelT(id model.MessageID) string { return model.T(id) }

func TestTogetherMenuBuildsRoomItems(t *testing.T) {
	SetupI18n("zh")
	menu := NewTogetherMenu(baseMenu{})
	menu.status = togetherpkg.Status{
		InRoom: true,
		Room: togetherpkg.Room{
			RoomID: "room_123",
			Users:  []togetherpkg.RoomUser{{UserID: 1, Nickname: "host"}},
		},
	}
	menu.buildMenus()
	if len(menu.menus) != 4 || menu.menus[3].Title != "历史房间" {
		t.Fatalf("menus = %+v", menu.menus)
	}
	if !strings.Contains(menu.menus[0].Title, "room_123") || !strings.Contains(menu.menus[0].Subtitle, "host") {
		t.Fatalf("room info missing: %+v", menu.menus[0])
	}
	if menu.menus[1].Title != modelT(MsgTogetherCopyLink) {
		t.Fatalf("copy item = %+v", menu.menus[1])
	}
	if menu.menus[2].Title != modelT(MsgTogetherLeave) {
		t.Fatalf("leave item = %+v", menu.menus[2])
	}
}

func TestTogetherMenuShowsCreateAndJoinOutsideRoom(t *testing.T) {
	SetupI18n("zh")
	menu := NewTogetherMenu(baseMenu{})
	menu.status = togetherpkg.Status{}
	menu.buildMenus()
	if len(menu.menus) != 7 || menu.menus[6].Title != "历史房间" ||
		menu.menus[0].Title != modelT(MsgTogetherCreateDouble) ||
		menu.menus[1].Title != modelT(MsgTogetherCreateMulti) ||
		menu.menus[2].Title != modelT(MsgTogetherJoin) ||
		menu.menus[3].Title != modelT(MsgTogetherJoinClipboard) ||
		menu.menus[4].Title != modelT(MsgTogetherMatchDouble) ||
		menu.menus[5].Title != modelT(MsgTogetherMatchMulti) {
		t.Fatalf("unexpected menus: %+v", menu.menus)
	}
}
