package style

import (
	"charm.land/lipgloss/v2"

	"github.com/go-musicfox/go-musicfox/symbol"
)

// SymbolBorder resolves frame cells from the supplied immutable symbol set.
func SymbolBorder(set *symbol.Set) lipgloss.Border {
	return lipgloss.Border{
		Top: set.Get(symbol.Horizontal), Bottom: set.Get(symbol.Horizontal),
		Left: set.Get(symbol.Vertical), Right: set.Get(symbol.Vertical),
		TopLeft: set.Get(symbol.CornerTopLeft), TopRight: set.Get(symbol.CornerTopRight),
		BottomLeft: set.Get(symbol.CornerBottomLeft), BottomRight: set.Get(symbol.CornerBottomRight),
		MiddleLeft: set.Get(symbol.JunctionLeft), MiddleRight: set.Get(symbol.JunctionRight),
		MiddleTop: set.Get(symbol.JunctionTop), MiddleBottom: set.Get(symbol.JunctionBottom),
		Middle: set.Get(symbol.JunctionMiddle),
	}
}

// SymbolCharacter keeps explicit character choices except non-ASCII overrides
// in the portability preset. Empty overrides use the semantic default.
func SymbolCharacter(set *symbol.Set, override string, key symbol.Key) string {
	if override != "" {
		if set.Preset() != symbol.ASCII {
			return override
		}
		ascii := true
		for _, r := range override {
			if r < ' ' || r > '~' {
				ascii = false
				break
			}
		}
		if ascii {
			return override
		}
	}
	return set.Get(key)
}

func symbolSuffix(value string) string {
	if value == "" {
		return ""
	}
	return value + " "
}

func symbolOverride(set *symbol.Set, explicit *string, legacy string, key symbol.Key) string {
	if explicit != nil {
		if *explicit == "" {
			return ""
		}
		return SymbolCharacter(set, *explicit, key)
	}
	return SymbolCharacter(set, legacy, key)
}
