package symbol

import (
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestCatalogDefaultsCoverAllPresets(t *testing.T) {
	for _, preset := range []Preset{Unicode, NerdFont, ASCII} {
		for _, definition := range Definitions() {
			value := For(preset, definition.Key)
			if value == "" {
				t.Errorf("%s symbol %s has no default", preset, definition.Name)
				continue
			}
			if err := Validate(definition.Name, value); err != nil {
				t.Errorf("%s default %s is invalid: %v", preset, definition.Name, err)
			}
			if preset == ASCII {
				for _, r := range value {
					if r < ' ' || r > '~' {
						t.Errorf("ASCII symbol %s contains %U", definition.Name, r)
					}
				}
			}
		}
	}
}

func TestApplicationSymbolsAreRegistered(t *testing.T) {
	for _, tc := range []struct {
		key  Key
		name string
	}{
		{Play, "play"},
		{Pause, "pause"},
		{Favorite, "favorite"},
		{SpectrogramLevels, "spectrogramLevels"},
		{SeekBackwardLong, "seekBackwardLong"},
		{SeekForwardLong, "seekForwardLong"},
		{BrailleBase, "brailleBase"},
		{TogetherMulti, "togetherMulti"},
	} {
		if got := tc.key.Name(); got != tc.name {
			t.Fatalf("key name = %q, want %q", got, tc.name)
		}
		if got, ok := Lookup(tc.name); !ok || got != tc.key {
			t.Fatalf("lookup %q = %v, %t; want %v, true", tc.name, got, ok, tc.key)
		}
	}
}

func TestMediaSymbolsUseLargeNerdDefaults(t *testing.T) {
	for key, want := range map[Key]string{
		Play:             "\uf04b",
		Pause:            "\uf04c",
		Previous:         "\uf048",
		Next:             "\uf051",
		SeekBackward:     "\U000f11f9",
		SeekForward:      "\U000f11f8",
		SeekBackwardLong: "\U000f0d2a",
		SeekForwardLong:  "\U000f0d71",
	} {
		if got := For(NerdFont, key); got != want {
			t.Errorf("%s nerd default = %q, want %q", key.Name(), got, want)
		}
	}
}

func TestLongSeekLabelsStayPrintable(t *testing.T) {
	for _, key := range []Key{SeekBackwardLong, SeekForwardLong} {
		for _, preset := range []Preset{Unicode, NerdFont, ASCII} {
			if width := ansi.StringWidth(For(preset, key)); width == 0 {
				t.Errorf("%s %s has no visible width", preset, key.Name())
			}
		}
	}
}
