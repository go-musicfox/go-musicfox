package symbol

import (
	"testing"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
)

func TestPresetsCompleteAndASCIIPrintable(t *testing.T) {
	for _, preset := range []Preset{Unicode, NerdFont, ASCII} {
		for key := Key(0); key < keyCount; key++ {
			value := For(preset, key)
			if value == "" {
				t.Errorf("%s key %d has no display value", preset, key)
			}
			if preset == ASCII {
				for _, r := range value {
					if r < ' ' || r > '~' {
						t.Errorf("ASCII key %d contains %U", key, r)
					}
				}
			}
		}
	}
}

func TestStructuralCellsRemainOneColumn(t *testing.T) {
	keys := []Key{Up, Down, Left, Right, Expand, Collapse, Close, Vertical, Horizontal,
		SelectionBar, TreeBranch, TreeLast, Password, ProgressFull, ProgressEmpty,
		BarFull, BarHalf, Empty, Dot, Line, ScrollTrack, ScrollThumb, Resize,
		CornerTopLeft, CornerTopRight, CornerBottomLeft, CornerBottomRight,
		JunctionLeft, JunctionRight, JunctionTop, JunctionBottom, JunctionMiddle, BrailleBase,
		Checkbox, InputPrompt, Particle, ScrollUp, ScrollDown, TabNotchLeft, TabNotchRight}
	for _, preset := range []Preset{Unicode, NerdFont, ASCII} {
		for _, key := range keys {
			value := For(preset, key)
			if utf8.RuneCountInString(value) != 1 || ansi.StringWidth(value) != 1 {
				t.Errorf("%s primitive %d is not one rune and one cell: %q", preset, key, value)
			}
		}
		for _, key := range []Key{SpinnerFrames, SpectrogramLevels, MatrixFrames, GlitchFrames} {
			for _, r := range For(preset, key) {
				if ansi.StringWidth(string(r)) != 1 {
					t.Errorf("%s animation %d contains non-cell frame %U", preset, key, r)
				}
			}
		}
		if ansi.StringWidth(For(preset, QRDark)) != 2 || ansi.StringWidth(For(preset, QRLight)) != 2 {
			t.Errorf("%s QR modules must remain two columns", preset)
		}
	}
}

func TestParsePresetNames(t *testing.T) {
	for input, want := range map[string]Preset{
		"": NerdFont, " Unicode ": Unicode, "ASCII": ASCII,
		"Nerd Font": NerdFont, "NERD-FONT": NerdFont, "nerdfont": NerdFont,
	} {
		got, err := ParsePreset(input)
		if err != nil || got != want {
			t.Errorf("ParsePreset(%q) = %q, %v; want %q", input, got, err, want)
		}
	}
	if _, err := ParsePreset("emoji"); err == nil {
		t.Error("unknown preset must report a configuration error")
	}
}

func TestUnicodeActionGlyphsStaySingleCell(t *testing.T) {
	keys := []Key{Play, Pause, Stop, PlayPause, Previous, Next, Song, Album, Artist,
		Playlist, Favorite, Unfavorite, Like, Unlike, Dislike, Download, Lyrics,
		AddToPlaylist, RemoveFromPlaylist, Delete, Search, Similar, Share, ExternalLink,
		Refresh, Selected, Playing, Controls, Comment, Reply, Copy, Detail, Genre,
		Mood, Scene, Language, Style, Tag, Target, Star, SuccessBadge, ErrorBadge}
	for _, key := range keys {
		value := For(Unicode, key)
		if utf8.RuneCountInString(value) != 1 || ansi.StringWidth(value) != 1 {
			t.Errorf("Unicode action %d must use one text cell: %q", key, value)
		}
	}
}

func TestASCIIActionGlyphsUseBasicSingleCells(t *testing.T) {
	keys := []Key{Play, PlayPause, Previous, Next, Song, Album, Artist, Playlist,
		Favorite, Unfavorite, Like, Unlike, Dislike, Download, Lyrics, AddToPlaylist,
		RemoveFromPlaylist, Delete, Search, Similar, Share, ExternalLink, Refresh,
		Selected, Playing, Controls, Comment, Reply, Copy, Genre, Mood, Scene,
		Language, Style, Tag, Target, Star, SuccessBadge, ErrorBadge, Clock}
	for _, key := range keys {
		value := For(ASCII, key)
		if len(value) != 1 || value[0] < '!' || value[0] > '~' || value[0] >= 'A' && value[0] <= 'Z' || value[0] >= 'a' && value[0] <= 'z' && value != "v" && value != "x" {
			t.Errorf("ASCII action %d must use one basic symbol: %q", key, value)
		}
	}
}
