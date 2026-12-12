package configs

import (
	"unicode/utf8"

	"github.com/mattn/go-runewidth"

	"github.com/go-musicfox/go-musicfox/internal/symbol"
)

// SymbolCharacter resolves a single-cell override without breaking plot geometry.
// ASCII keeps printable ASCII overrides and replaces all other glyphs.
func SymbolCharacter(value string, key symbol.Key) rune {
	if value != "" {
		r, _ := utf8.DecodeRuneInString(value)
		if runewidth.RuneWidth(r) == 1 && (symbol.CurrentPreset() != symbol.ASCII || r >= ' ' && r <= '~') {
			return r
		}
	}
	return symbol.Rune(key)
}
