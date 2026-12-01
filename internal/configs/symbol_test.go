package configs

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/anhoder/foxful-cli/model"
	"github.com/anhoder/foxful-cli/style"

	"github.com/go-musicfox/go-musicfox/symbol"
)

func TestSymbolPresetConfig(t *testing.T) {
	for _, tc := range []struct {
		name  string
		value string
		want  symbol.Preset
	}{
		{"default", "", symbol.NerdFont},
		{"unicode", "Unicode", symbol.Unicode},
		{"nerd font", "Nerd Font", symbol.NerdFont},
		{"nerd-font", "nerd-font", symbol.NerdFont},
		{"ascii", "ASCII", symbol.ASCII},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "config.toml")
			if tc.value != "" {
				if err := os.WriteFile(path, []byte("[theme]\nsymbolPreset = \""+tc.value+"\"\n"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			cfg, err := NewConfigFromTomlFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if cfg.Theme.SymbolPreset != tc.want {
				t.Fatalf("preset = %q, want %q", cfg.Theme.SymbolPreset, tc.want)
			}
		})
	}
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte("[theme]\nsymbolPreset = \"unknown\"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := NewConfigFromTomlFile(path); err == nil || !strings.Contains(err.Error(), "symbol preset") {
		t.Fatalf("unknown preset error = %v", err)
	}
}

func TestSymbolCharacterPresetsAndOverrides(t *testing.T) {
	previous := symbol.CurrentPreset()
	t.Cleanup(func() { symbol.SetPreset(previous) })
	for _, preset := range []symbol.Preset{symbol.Unicode, symbol.NerdFont, symbol.ASCII} {
		t.Run(string(preset), func(t *testing.T) {
			symbol.SetPreset(preset)
			for _, key := range []symbol.Key{symbol.BarHalf, symbol.BarFull, symbol.Empty, symbol.ProgressFull, symbol.ProgressEmpty} {
				if got := SymbolCharacter("", key); got != symbol.Rune(key) {
					t.Fatalf("default %d = %q", key, got)
				}
				if got := SymbolCharacter("@rest", key); got != '@' {
					t.Fatalf("ASCII override = %q", got)
				}
				for _, invalid := range []string{"界", "\x1b", "\n", "\u0301"} {
					if got := SymbolCharacter(invalid, key); got != symbol.Rune(key) {
						t.Fatalf("invalid override %q = %q", invalid, got)
					}
				}
				got := SymbolCharacter("◆", key)
				want := '◆'
				if preset == symbol.ASCII {
					want = symbol.Rune(key)
				}
				if got != want {
					t.Fatalf("Unicode override = %q, want %q", got, want)
				}
			}
		})
	}
}

func TestFillToModelOptsSelectsSymbolsBeforeTheme(t *testing.T) {
	previous := symbol.CurrentPreset()
	t.Cleanup(func() { symbol.SetPreset(previous) })
	cfg := Config{Theme: ThemeConfig{SymbolPreset: symbol.ASCII}}
	opts := model.DefaultOptions()
	cfg.FillToModelOpts(opts)
	if symbol.CurrentPreset() != symbol.ASCII {
		t.Fatal("preset not applied")
	}
	if opts.ProgressOptions.FullChar != symbol.Rune(symbol.ProgressFull) || opts.ProgressOptions.EmptyChar != symbol.Rune(symbol.ProgressEmpty) {
		t.Fatalf("progress options do not use preset: %+v", opts.ProgressOptions)
	}
	dark, light := style.NewStyleSet(opts.DarkTheme), style.NewStyleSet(opts.LightTheme)
	for _, chars := range []string{dark.MenuSelectedSepLeft, dark.MenuSelectedSepRight, light.StatusBarTimeSepLeft, light.StatusBarBreadcrumbSepRight} {
		for _, r := range chars {
			if r > '~' {
				t.Fatalf("ASCII theme contains %q", chars)
			}
		}
	}
}
