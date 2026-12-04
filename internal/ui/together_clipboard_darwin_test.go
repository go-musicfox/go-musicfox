//go:build darwin

package ui

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/anhoder/foxful-cli/model"
)

func TestTogetherClipboardJoinOpensRoomDetails(t *testing.T) {
	app, n := newTogetherUITestApp(t)
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "pbpaste"), []byte("#!/bin/sh\nprintf 'ui_room 1'\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	menu := NewTogetherMenu(newBaseMenu(n))
	menu.buildMenus()
	next, cmd := menu.Action(app, 3)
	if next != app.MustMain() || cmd == nil {
		t.Fatalf("clipboard join returned page=%T cmd=%v, want main page and render tick", next, cmd)
	}
	if _, ok := app.MustMain().CurMenu().(*TogetherRoomMenu); !ok {
		t.Fatalf("clipboard join opened %T, want room details", app.MustMain().CurMenu())
	}
	if got := app.MustMain().MenuTitle().Title; got != model.T(MsgTogetherTitle) {
		t.Fatalf("room title = %q", got)
	}
}
