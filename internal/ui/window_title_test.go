package ui

import (
	"strings"
	"testing"

	"github.com/go-musicfox/go-musicfox/internal/structs"
)

func TestSanitizeWindowTitleStripsControlCharacters(t *testing.T) {
	got := sanitizeWindowTitle("\x1b]2;pwn\x07a\tb\nc")
	if strings.ContainsAny(got, "\x1b\x07\t\n") {
		t.Fatalf("sanitizeWindowTitle left control characters: %q", got)
	}
	if want := "]2;pwnabc"; got != want {
		t.Fatalf("sanitizeWindowTitle = %q, want %q", got, want)
	}
}

func TestSanitizeWindowTitleCapsLength(t *testing.T) {
	got := sanitizeWindowTitle(strings.Repeat("界", windowTitleMaxRunes+10))
	if n := len([]rune(got)); n != windowTitleMaxRunes {
		t.Fatalf("sanitized rune count = %d, want %d", n, windowTitleMaxRunes)
	}
}

func TestSongWindowTitleFormatsSongAndFallsBackToIdle(t *testing.T) {
	song := structs.Song{
		Id:      1,
		Name:    "我记得",
		Artists: []structs.Artist{{Name: "赵雷"}},
	}
	if got, want := songWindowTitle(song, "musicfox"), "我记得 - 赵雷"; got != want {
		t.Fatalf("songWindowTitle = %q, want %q", got, want)
	}

	song.Artists = nil
	if got, want := songWindowTitle(song, "musicfox"), "我记得"; got != want {
		t.Fatalf("songWindowTitle without artist = %q, want %q", got, want)
	}

	if got, want := songWindowTitle(structs.Song{}, "musicfox"), "musicfox"; got != want {
		t.Fatalf("songWindowTitle without song = %q, want %q", got, want)
	}
}

func TestMarqueeWindowTitleRotatesWithGap(t *testing.T) {
	if got, want := marqueeWindowTitle("abc", 0), "abc    "; got != want {
		t.Fatalf("marquee step 0 = %q, want %q", got, want)
	}
	if got, want := marqueeWindowTitle("abc", 1), "bc    a"; got != want {
		t.Fatalf("marquee step 1 = %q, want %q", got, want)
	}
	if got, want := marqueeWindowTitle("abc", 7), marqueeWindowTitle("abc", 0); got != want {
		t.Fatalf("marquee should wrap: step 7 = %q, step 0 = %q", got, want)
	}
}
