package configs

import (
	"fmt"
	"sort"

	"github.com/anhoder/foxful-cli/symbol"
)

// ThemeSymbols holds common overrides and optional preset-specific overrides.
// Map membership distinguishes an omitted symbol from an explicitly hidden one.
type ThemeSymbols struct {
	Common  map[string]string
	Presets map[symbol.Preset]map[string]string
}

// UnmarshalTOML validates every scope, including presets not currently selected.
func (s *ThemeSymbols) UnmarshalTOML(value any) error {
	table, ok := value.(map[string]any)
	if !ok {
		return fmt.Errorf("symbols: expected a table, got %T", value)
	}

	decoded := ThemeSymbols{
		Common:  make(map[string]string),
		Presets: make(map[symbol.Preset]map[string]string),
	}
	for _, name := range sortedSymbolNames(table) {
		value := table[name]
		path := "symbols." + name
		switch symbol.Preset(name) {
		case symbol.NerdFont, symbol.Unicode, symbol.ASCII:
			presetTable, ok := value.(map[string]any)
			if !ok {
				return fmt.Errorf("%s: expected a table, got %T", path, value)
			}
			overrides := make(map[string]string, len(presetTable))
			for _, key := range sortedSymbolNames(presetTable) {
				text, err := decodeThemeSymbol(path+"."+key, key, presetTable[key])
				if err != nil {
					return err
				}
				overrides[key] = text
			}
			decoded.Presets[symbol.Preset(name)] = overrides
		default:
			if _, isTable := value.(map[string]any); isTable {
				return fmt.Errorf("%s: unknown symbol preset scope", path)
			}
			text, err := decodeThemeSymbol(path, name, value)
			if err != nil {
				return err
			}
			decoded.Common[name] = text
		}
	}
	*s = decoded
	return nil
}

func decodeThemeSymbol(path, name string, value any) (string, error) {
	text, ok := value.(string)
	if !ok {
		return "", fmt.Errorf("%s: expected a string, got %T", path, value)
	}
	if err := symbol.Validate(name, text); err != nil {
		return "", fmt.Errorf("%s: %w", path, err)
	}
	return text, nil
}

func sortedSymbolNames(table map[string]any) []string {
	names := make([]string, 0, len(table))
	for name := range table {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// nerdFontLargeMediaSymbols upgrades the compact media glyphs of foxful-cli's
// nerd-font preset to larger, solid, sharp-cornered icons from Font Awesome and
// Material Design. They keep the single-cell advance but render roughly 20-40%
// larger while avoiding circular or rounded variants.
var nerdFontLargeMediaSymbols = map[symbol.Key]string{
	symbol.Play:         "\uf04b",
	symbol.Pause:        "\uf04c",
	symbol.Previous:     "\uf048",
	symbol.Next:         "\uf051",
	symbol.SeekBackward: "\uf049",
	symbol.SeekForward:  "\uf050",
	symbol.Close:        "\U000f1398",
}

func (s ThemeSymbols) resolve(preset symbol.Preset) (*symbol.Set, error) {
	if preset != symbol.NerdFont {
		return symbol.Resolve(preset, s.Common, s.Presets[preset])
	}
	common := make(map[string]string, len(nerdFontLargeMediaSymbols)+len(s.Common))
	for key, value := range nerdFontLargeMediaSymbols {
		common[key.Name()] = value
	}
	for name, value := range s.Common {
		common[name] = value
	}
	return symbol.Resolve(preset, common, s.Presets[preset])
}

// ResolveSymbols resolves a preset with application defaults applied before
// the theme's common and preset-specific overrides.
func (s ThemeSymbols) ResolveSymbols(preset symbol.Preset) (*symbol.Set, error) {
	return s.resolve(preset)
}

// DefaultSymbolValue is the effective built-in glyph for the preset, including
// application defaults that refine the upstream symbol set.
func DefaultSymbolValue(preset symbol.Preset, key symbol.Key) string {
	if preset == symbol.NerdFont {
		if value, ok := nerdFontLargeMediaSymbols[key]; ok {
			return value
		}
	}
	return symbol.For(preset, key)
}

func (tf *ThemeFile) resolveSymbols(preset symbol.Preset) error {
	set, err := tf.Symbols.resolve(preset)
	if err != nil {
		return err
	}
	tf.Dark.symbols = set
	tf.Light.symbols = set
	return nil
}

// forPreset resolves a copy when a caller selects a different vocabulary after loading.
// Registry reads never mutate shared theme files or the active symbol table.
func (tf *ThemeFile) forPreset(preset symbol.Preset) (*ThemeFile, error) {
	if tf.Dark.symbols != nil && tf.Dark.symbols.Preset() == preset {
		return tf, nil
	}
	resolved := *tf
	if err := resolved.resolveSymbols(preset); err != nil {
		return nil, err
	}
	return &resolved, nil
}
