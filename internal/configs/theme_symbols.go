package configs

import (
	"fmt"
	"sort"

	"github.com/go-musicfox/go-musicfox/symbol"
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

func (s ThemeSymbols) resolve(preset symbol.Preset) (*symbol.Set, error) {
	return symbol.Resolve(preset, s.Common, s.Presets[preset])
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
