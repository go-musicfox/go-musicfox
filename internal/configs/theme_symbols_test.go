package configs

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/anhoder/foxful-cli/model"
	"github.com/anhoder/foxful-cli/style"
	"github.com/anhoder/foxful-cli/symbol"
)

func preserveThemeSymbols(t *testing.T) {
	t.Helper()
	previousSymbols := symbol.Current()
	previousStyles := style.CurrentStyleSet()
	previousAccessible := style.AccessibleMode()
	t.Cleanup(func() {
		style.SetAccessibleMode(previousAccessible)
		style.SetStyleSet(previousStyles)
		symbol.Activate(previousSymbols)
	})
}

func TestThemeSymbolsPresetOverridesAndHiding(t *testing.T) {
	preserveThemeSymbols(t)
	const content = `
name = "Custom"
[symbols]
play = "PLAY"
pause = ""
[symbols.unicode]
play = "GO"
[symbols.nerd-font]
play = "START"
[symbols.ascii]
play = ">>"
`
	for _, tc := range []struct {
		preset symbol.Preset
		play   string
	}{
		{symbol.Unicode, "GO"},
		{symbol.NerdFont, "START"},
		{symbol.ASCII, ">>"},
	} {
		t.Run(string(tc.preset), func(t *testing.T) {
			symbol.SetPreset(tc.preset)
			theme, err := parseThemeFile(content)
			if err != nil {
				t.Fatal(err)
			}
			for _, variant := range []style.Theme{theme.Dark.toTheme(), theme.Light.toTheme()} {
				if got := variant.Symbols.Get(symbol.Play); got != tc.play {
					t.Fatalf("play = %q, want %q", got, tc.play)
				}
				if got := variant.Symbols.Get(symbol.Pause); got != "" {
					t.Fatalf("explicitly hidden pause = %q", got)
				}
			}
		})
	}
}

func TestNerdFontLargeMediaDefaultsAndOverridePriority(t *testing.T) {
	preserveThemeSymbols(t)
	large := map[symbol.Key]string{
		symbol.Play:         "\uf04b",
		symbol.Pause:        "\uf04c",
		symbol.Previous:     "\uf048",
		symbol.Next:         "\uf051",
		symbol.SeekBackward: "\uf049",
		symbol.SeekForward:  "\uf050",
		symbol.Close:        "\U000f1398",
	}
	set, err := (ThemeSymbols{}).ResolveSymbols(symbol.NerdFont)
	if err != nil {
		t.Fatal(err)
	}
	for key, want := range large {
		if got := set.Get(key); got != want {
			t.Fatalf("%s = %q, want %q", key.Name(), got, want)
		}
	}
	if got := symbol.For(symbol.NerdFont, symbol.Play); got == large[symbol.Play] {
		t.Fatal("upstream preset unexpectedly changed; application default is no longer needed")
	}

	set, err = ThemeSymbols{Common: map[string]string{"play": "common"}}.ResolveSymbols(symbol.NerdFont)
	if err != nil {
		t.Fatal(err)
	}
	if got := set.Get(symbol.Play); got != "common" {
		t.Fatalf("common override lost: %q", got)
	}
	set, err = ThemeSymbols{Presets: map[symbol.Preset]map[string]string{
		symbol.NerdFont: {"pause": "specific"},
	}}.ResolveSymbols(symbol.NerdFont)
	if err != nil {
		t.Fatal(err)
	}
	if got := set.Get(symbol.Pause); got != "specific" {
		t.Fatalf("preset override lost: %q", got)
	}
	if got := set.Get(symbol.Play); got != large[symbol.Play] {
		t.Fatalf("unrelated default lost: %q", got)
	}

	set, err = (ThemeSymbols{}).ResolveSymbols(symbol.Unicode)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := set.Get(symbol.Play), symbol.For(symbol.Unicode, symbol.Play); got != want {
		t.Fatalf("unicode preset changed: %q, want %q", got, want)
	}
}

func TestThemeSymbolsRejectInvalidOverrides(t *testing.T) {
	preserveThemeSymbols(t)
	symbol.SetPreset(symbol.Unicode)
	for _, tc := range []struct {
		name string
		body string
		path string
	}{
		{"unknown common name", "[symbols]\nunknownSymbol = 'x'", "symbols.unknownSymbol"},
		{"unknown preset name", "[symbols.unicode]\nunknownSymbol = 'x'", "symbols.unicode.unknownSymbol"},
		{"unknown scope", "[symbols.other]\nplay = 'x'", "symbols.other"},
		{"common type", "[symbols]\nplay = 3", "symbols.play"},
		{"inactive preset type", "[symbols.ascii]\nplay = false", "symbols.ascii.play"},
		{"scope type", "[symbols]\nascii = 'x'", "symbols.ascii"},
		{"nested scope", "[symbols.unicode.play]\nvalue = 'x'", "symbols.unicode.play"},
		{"controls", "[symbols]\nplay = \"\\u001B[31m\"", "symbols.play"},
		{"inactive controls", "[symbols.ascii]\nplay = \"line\\nfeed\"", "symbols.ascii.play"},
		{"wide drawing glyph", "[symbols]\nprogressFull = '界'", "symbols.progressFull"},
		{"empty drawing glyph", "[symbols]\nprogressFull = ''", "symbols.progressFull"},
		{"empty sequence", "[symbols]\nspinnerFrames = ''", "symbols.spinnerFrames"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := parseThemeFile("name = 'Invalid'\n" + tc.body)
			if err == nil || !strings.Contains(err.Error(), tc.path) {
				t.Fatalf("error = %v, want path %q", err, tc.path)
			}
		})
	}
}

func TestThemeSymbolsValidateOnlyEffectiveASCIIValues(t *testing.T) {
	preserveThemeSymbols(t)
	const content = `
name = "Portable"
[symbols]
play = "▶"
[symbols.ascii]
play = ">"
[symbols.nerd-font]
pause = "Ⅱ"
`
	symbol.SetPreset(symbol.ASCII)
	theme, err := parseThemeFile(content)
	if err != nil {
		t.Fatal(err)
	}
	if got := theme.Dark.toTheme().Symbols.Get(symbol.Play); got != ">" {
		t.Fatalf("ASCII play = %q", got)
	}
	_, err = parseThemeFile("name = 'Invalid'\n[symbols]\nplay = '▶'")
	if err == nil || !strings.Contains(err.Error(), "symbols.play") {
		t.Fatalf("effective non-ASCII error = %v", err)
	}
	symbol.SetPreset(symbol.Unicode)
	if _, err := parseThemeFile("name = 'Unicode'\n[symbols.ascii]\nplay = '▶'"); err != nil {
		t.Fatalf("inactive ASCII override: %v", err)
	}
}

func TestThemeSymbolsRegistryDoesNotActivateDuringEnumeration(t *testing.T) {
	preserveThemeSymbols(t)
	symbol.SetPreset(symbol.Unicode)
	theme, err := parseThemeFile(`
name = "Custom"
[dark]
primary = "#112233"
[light]
primary = "#AABBCC"
[symbols]
play = "CUSTOM"
`)
	if err != nil {
		t.Fatal(err)
	}
	registry := ThemeRegistry{themes: map[string]*ThemeFile{theme.Name: theme}}
	registry.rebuildIndex()
	registry.SelectTheme(theme.Name, true)
	before := symbol.Current()
	dark, light, ok := registry.CurrentThemePair()
	if !ok {
		t.Fatal("missing theme pair")
	}
	list, _ := BuildThemeList(registry.themes, false)
	current := registry.CurrentStyleSet(true)
	next := registry.NextStyleSet(false)
	sets := []*symbol.Set{dark.Symbols, light.Symbols, list[0].Symbols, current.Symbols, next.Symbols}
	for _, set := range sets {
		if got := set.Get(symbol.Play); got != "CUSTOM" {
			t.Fatalf("theme lost custom play symbol: %q", got)
		}
	}
	if symbol.Current() != before {
		t.Fatal("theme enumeration changed active symbols")
	}
	style.SetStyleSet(*next)
	if got := symbol.Get(symbol.Play); got != "CUSTOM" {
		t.Fatalf("selected theme play = %q", got)
	}
}

func TestFillToModelOptsUsesThemeSymbolsBeforeDefaults(t *testing.T) {
	preserveThemeSymbols(t)
	symbol.SetPreset(symbol.Unicode)
	theme, err := parseThemeFile(`
name = "Custom"
[dark]
primary = "#112233"
[light]
primary = "#AABBCC"
[symbols]
progressFull = "F"
progressEmpty = "E"
ellipsis = "...CUSTOM"
play = "GO"
`)
	if err != nil {
		t.Fatal(err)
	}
	previousRegistry := globalThemeRegistry
	globalThemeRegistry = &ThemeRegistry{themes: map[string]*ThemeFile{theme.Name: theme}}
	globalThemeRegistry.rebuildIndex()
	t.Cleanup(func() { globalThemeRegistry = previousRegistry })
	for _, accessible := range []bool{false, true} {
		style.SetAccessibleMode(false)
		cfg := Config{Theme: ThemeConfig{
			ActiveTheme:    theme.Name,
			SymbolPreset:   symbol.Unicode,
			AccessibleMode: accessible,
		}}
		opts := model.DefaultOptions()
		cfg.FillToModelOpts(opts)
		if opts.FullChar != 'F' || opts.EmptyChar != 'E' {
			t.Fatalf("accessible=%v: progress = %+v", accessible, opts.ProgressOptions)
		}
		if opts.LoadingText != "[加载中...CUSTOM]" {
			t.Fatalf("loading text = %q", opts.LoadingText)
		}
		if opts.DarkTheme.Symbols.Get(symbol.Play) != "GO" || opts.LightTheme.Symbols.Get(symbol.Play) != "GO" || symbol.Get(symbol.Play) != "GO" {
			t.Fatalf("accessible=%v: custom symbols were lost", accessible)
		}
	}
}

func TestLoadUserThemesRejectsInvalidSymbolsWithoutOverridingBuiltin(t *testing.T) {
	preserveThemeSymbols(t)
	symbol.SetPreset(symbol.Unicode)
	dir := t.TempDir()
	themesDir := filepath.Join(dir, UserThemesSubDir)
	if err := os.Mkdir(themesDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(themesDir, "invalid.toml"), []byte("name = 'Default'\n[symbols]\nplay = 7"), 0600); err != nil {
		t.Fatal(err)
	}
	loaded := LoadAllThemes(dir)
	if loaded["Default"] == nil || loaded["Default"].Dark.Primary == "" {
		t.Fatal("invalid user theme replaced the built-in default")
	}
}

func TestThemeSymbolsFollowPresetSelectedAfterLoading(t *testing.T) {
	preserveThemeSymbols(t)
	symbol.SetPreset(symbol.Unicode)
	theme, err := parseThemeFile(`
name = "Portable"
[dark]
primary = "#112233"
[light]
primary = "#AABBCC"
[symbols.unicode]
play = "UNICODE"
[symbols.ascii]
play = "ASCII"
`)
	if err != nil {
		t.Fatal(err)
	}
	registry := ThemeRegistry{themes: map[string]*ThemeFile{theme.Name: theme}}
	registry.rebuildIndex()
	registry.SelectTheme(theme.Name, true)
	symbol.SetPreset(symbol.ASCII)
	dark, light, ok := registry.CurrentThemePair()
	if !ok {
		t.Fatal("missing theme pair after preset switch")
	}
	list, _ := BuildThemeList(registry.themes, true)
	for _, set := range []*symbol.Set{dark.Symbols, light.Symbols, list[0].Symbols, registry.CurrentStyleSet(true).Symbols, registry.NextStyleSet(false).Symbols} {
		if got := set.Get(symbol.Play); got != "ASCII" {
			t.Fatalf("play after preset switch = %q", got)
		}
	}
	if got := symbol.Get(symbol.Play); got == "ASCII" {
		t.Fatal("resolving theme variants activated custom symbols")
	}
}

func TestThemeSymbolsPreserveExplicitLegacySeparatorHiding(t *testing.T) {
	preserveThemeSymbols(t)
	symbol.SetPreset(symbol.Unicode)
	theme, err := parseThemeFile(`
name = "Hidden separators"
[dark]
primary = "#112233"
menuSelectedSepLeft = ""
menuSelectedSepRight = "custom-right"
[dark.statusBar]
timeSepLeft = ""
breadcrumbSepRight = ""
[symbols]
segmentLeft = "{"
segmentRight = "}"
`)
	if err != nil {
		t.Fatal(err)
	}
	styles := style.NewStyleSet(theme.Dark.toTheme())
	if styles.MenuSelectedSepLeft != "" || styles.MenuSelectedSepRight != "custom-right" || styles.StatusBarTimeSepLeft != "" || styles.StatusBarBreadcrumbSepRight != "" {
		t.Fatal("explicit legacy separators were replaced by symbol defaults")
	}
}
