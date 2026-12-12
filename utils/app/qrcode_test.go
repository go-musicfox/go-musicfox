package app

import (
	"strings"
	"testing"

	"github.com/mattn/go-runewidth"

	"github.com/go-musicfox/go-musicfox/internal/symbol"
)

func TestQRCodePresetsPreserveModules(t *testing.T) {
	previous := symbol.CurrentPreset()
	t.Cleanup(func() { symbol.SetPreset(previous) })
	const url = "https://music.163.com/login?code=123"
	var compact, full []string
	for _, preset := range []symbol.Preset{symbol.Unicode, symbol.NerdFont, symbol.ASCII} {
		symbol.SetPreset(preset)
		buffer := QRCodeView(url)
		lines := strings.Split(strings.TrimSuffix(buffer.String(), "\n"), "\n")
		width := runewidth.StringWidth(lines[0])
		for _, line := range lines {
			if runewidth.StringWidth(line) != width {
				t.Fatalf("%s ragged QR row %q", preset, line)
			}
			if preset == symbol.ASCII {
				for _, r := range line {
					if r != ' ' && r != '#' {
						t.Fatalf("ASCII QR contains %q", r)
					}
				}
			}
		}
		if preset == symbol.Unicode {
			compact = lines
		}
		if preset == symbol.ASCII {
			full = lines
		}
	}
	// Half-block rendering is inverted so its solid white cells remain visible
	// on dark terminals; unpack it and compare every QR module to ASCII.
	for y, line := range compact {
		for x, r := range line {
			upperWhite, lowerWhite := r == '█' || r == '▀', r == '█' || r == '▄'
			for half, white := range []bool{upperWhite, lowerWhite} {
				row := y*2 + half
				if row >= len(full) {
					continue
				}
				want := byte('#')
				if white {
					want = ' '
				}
				column := runewidth.StringWidth(line[:x]) * 2
				if column+1 >= len(full[row]) {
					t.Fatalf("QR module outside ASCII row")
				}
				if full[row][column] != want || full[row][column+1] != want {
					t.Fatalf("module (%d,%d) differs between presets", column/2, row)
				}
			}
		}
	}
}

func TestQRCodeUsesIndependentResolvedModules(t *testing.T) {
	previous := symbol.Current()
	t.Cleanup(func() { symbol.Activate(previous) })
	const url = "https://music.163.com/login?code=123"
	for _, preset := range []symbol.Preset{symbol.Unicode, symbol.NerdFont, symbol.ASCII} {
		symbol.SetPreset(preset)
		before := QRCodeView(url)
		set, err := symbol.Resolve(preset, map[string]string{"barFull": "@", "empty": "."}, nil)
		if err != nil {
			t.Fatal(err)
		}
		symbol.Activate(set)
		after := QRCodeView(url)
		if before.String() != after.String() {
			t.Fatalf("%s plot glyph override changed QR modules", preset)
		}
	}
	set, err := symbol.Resolve(symbol.ASCII, nil, map[string]string{"qrDark": "@@", "qrLight": "  "})
	if err != nil {
		t.Fatal(err)
	}
	symbol.Activate(set)
	view := QRCodeView(url)
	if !strings.Contains(view.String(), "@@") || strings.Contains(view.String(), "#") {
		t.Fatalf("resolved full QR modules were not used: %q", view.String())
	}
}
