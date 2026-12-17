//go:build darwin

package ui

import (
	"os"
	"path/filepath"
	"testing"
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
	if room, ok := next.(*TogetherRoomPage); !ok || room.roomID != "ui_room" || cmd == nil {
		t.Fatalf("clipboard join returned page=%T cmd=%v, want room details", next, cmd)
	}
}
