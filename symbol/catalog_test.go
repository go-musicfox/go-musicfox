package symbol

import (
	"strings"
	"testing"
)

func TestResolveInheritsAndOverlaysText(t *testing.T) {
	common := map[string]string{
		"play":         "[播放]",
		"pause":        "paused",
		"selectionBar": "|| ",
		"resize":       "resize",
		"up":           "up up",
		"treeBranch":   "branch ",
		"segmentLeft":  "<<",
	}
	specific := map[string]string{"play": "▶ Play", "pause": "", "close": ""}
	set, err := Resolve(Unicode, common, specific)
	if err != nil {
		t.Fatal(err)
	}
	for key, want := range map[Key]string{
		Play: "▶ Play", Pause: "", Close: "", SelectionBar: "|| ",
		Resize: "resize", Up: "up up", TreeBranch: "branch ", SegmentLeft: "<<",
	} {
		if got := set.Get(key); got != want {
			t.Errorf("%s = %q; want %q", key.Name(), got, want)
		}
	}
	if set.Preset() != Unicode || set.Get(Next) != For(Unicode, Next) {
		t.Error("unmodified symbols must inherit the selected preset")
	}
	common["selectionBar"] = "changed"
	specific["play"] = "changed"
	if set.Get(Play) != "▶ Play" || set.Get(SelectionBar) != "|| " {
		t.Error("resolved sets must not retain mutable override maps")
	}
	if For(Unicode, Play) != "▷" || Default(Unicode).Get(Pause) != "Ⅱ" {
		t.Error("resolving a theme must not mutate preset defaults")
	}
}

func TestResolveASCIITextAndEffectiveOverrides(t *testing.T) {
	set, err := Resolve(ASCII,
		map[string]string{"play": "播放", "pause": "", "menuSelection": "[selected]"},
		map[string]string{"play": "[play]"},
	)
	if err != nil {
		t.Fatal(err)
	}
	if set.Get(Play) != "[play]" || set.Get(Pause) != "" || set.Get(MenuSelection) != "[selected]" {
		t.Error("ASCII text must support multiple characters, hiding, and specific overlays")
	}
	for _, name := range []string{"play", "selectionBar", "spinnerFrames", "qrDark"} {
		value := "é"
		if name == "qrDark" {
			value = "██"
		}
		_, err := Resolve(ASCII, map[string]string{name: value}, nil)
		if err == nil || !strings.Contains(err.Error(), "symbols."+name) || !strings.Contains(err.Error(), "ASCII") {
			t.Errorf("non-ASCII effective %s must report a contextual ASCII error; got %v", name, err)
		}
	}
	_, err = Resolve(ASCII, nil, map[string]string{"play": "播放"})
	if err == nil || !strings.Contains(err.Error(), "symbols.ascii.play") {
		t.Errorf("specific error must include its full path; got %v", err)
	}
}

func TestOverrideValidationRejectsUnsafeTextAndInvalidGeometry(t *testing.T) {
	cases := []struct {
		name  string
		value string
	}{
		{"unknown", "x"},
		{"play_pause", "x"},
		{"markdownArrow", ">"},
		{"play", "\x1b[31mx"},
		{"play", "line\nbreak"},
		{"play", "\t"},
		{"play", "\r"},
		{"play", "\x00"},
		{"play", "\x7f"},
		{"play", "\u009b31m"},
		{"play", "\u202eabc"},
		{"play", "\u2028"},
		{"play", "\xff"},
		{"play", "\u0301"},
		{"play", "\u200d"},
		{"password", ""},
		{"password", "ab"},
		{"password", "界"},
		{"password", "e\u0301"},
		{"horizontal", ""},
		{"horizontal", "--"},
		{"vertical", "界"},
		{"cornerTopLeft", "++"},
		{"junctionMiddle", ""},
		{"tabNotchLeft", "ab"},
		{"progressFull", "##"},
		{"progressEmpty", ""},
		{"barFull", "ab"},
		{"barHalf", "界"},
		{"empty", ""},
		{"dot", "e\u0301"},
		{"line", "ab"},
		{"scrollTrack", "||"},
		{"scrollThumb", ""},
		{"particle", "ab"},
		{"spinnerFrames", ""},
		{"spectrogramLevels", "a界"},
		{"matrixFrames", "e\u0301"},
		{"glitchFrames", "\u0301"},
		{"brailleBase", "*"},
		{"qrDark", "#"},
		{"qrLight", ""},
		{"qrUpper", "##"},
		{"qrLower", "界"},
		{"qrFull", "##"},
		{"qrBlank", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name+"/"+tc.value, func(t *testing.T) {
			if err := Validate(tc.name, tc.value); err == nil {
				t.Errorf("Validate(%q, %q) accepted invalid override", tc.name, tc.value)
			}
			_, err := Resolve(Unicode, map[string]string{tc.name: tc.value}, nil)
			if err == nil || !strings.Contains(err.Error(), "symbols."+tc.name) {
				t.Errorf("Resolve must reject invalid common value with path; got %v", err)
			}
			_, err = Resolve(Unicode, nil, map[string]string{tc.name: tc.value})
			if err == nil || !strings.Contains(err.Error(), "symbols.unicode."+tc.name) {
				t.Errorf("Resolve must reject invalid specific value with path; got %v", err)
			}
		})
	}
	if _, err := Resolve(Preset("invalid"), nil, nil); err == nil {
		t.Error("unknown presets must report an error")
	}
	if _, err := Resolve(ASCII, map[string]string{"play": "\n"}, map[string]string{"play": ">"}); err == nil {
		t.Error("overridden common entries must still reject unsafe text")
	}
}

func TestOverrideValidationAcceptsPrintableGlyphsAndSequences(t *testing.T) {
	for name, value := range map[string]string{
		"play": "👩\u200d💻 e\u0301", "pause": "", "menuSelection": "=>=>",
		"horizontal": "e\u0301", "qrUpper": "e\u0301", "qrDark": "界",
		"spinnerFrames": "◐◓◑◒", "matrixFrames": "αβγ", "glitchFrames": "éø",
		"spectrogramLevels": " .#", "brailleBase": " ",
	} {
		if err := Validate(name, value); err != nil {
			t.Errorf("Validate(%q, %q): %v", name, value, err)
		}
	}
	if _, err := Resolve(Unicode, map[string]string{"brailleBase": " "}, nil); err == nil {
		t.Error("Unicode braille arithmetic requires the U+2800 base")
	}
	if _, err := Resolve(Unicode, nil, map[string]string{"brailleBase": "\u2800"}); err != nil {
		t.Fatal(err)
	}
	if _, err := Resolve(ASCII, map[string]string{"brailleBase": "\u2800"}, map[string]string{"brailleBase": " "}); err != nil {
		t.Fatal(err)
	}
}

func TestDefinitionsCoverEveryConfigurableSymbol(t *testing.T) {
	definitions := Definitions()
	if len(definitions) != int(keyCount) {
		t.Fatalf("got %d definitions for %d keys", len(definitions), keyCount)
	}
	seen := make(map[string]bool, len(definitions))
	for key := Key(0); key < keyCount; key++ {
		definition := definitions[key]
		if definition.Key != key || definition.Name == "" || seen[definition.Name] {
			t.Fatalf("missing or duplicate definition for key %d: %+v", key, definition)
		}
		seen[definition.Name] = true
		if got, ok := Lookup(definition.Name); !ok || got != key || key.Name() != definition.Name {
			t.Errorf("name lookup failed for key %d", key)
		}
		for _, preset := range []Preset{NerdFont, Unicode, ASCII} {
			value := For(preset, key)
			if err := Validate(definition.Name, value); err != nil {
				t.Errorf("%s default %s is invalid: %v", preset, definition.Name, err)
			}
			if _, err := Resolve(preset, map[string]string{definition.Name: value}, nil); err != nil {
				t.Errorf("%s must allow configuring %s: %v", preset, definition.Name, err)
			}
		}
	}
	definitions[Play].Name = "mutated"
	if name := Play.Name(); name != "play" {
		t.Errorf("mutating returned definitions changed the catalog: %q", name)
	}
}

func TestActivatePublishesOverridesAndPresetSwitchResetsThem(t *testing.T) {
	previous := Current()
	t.Cleanup(func() { Activate(previous) })
	SetPreset(NerdFont)
	set, err := Resolve(Unicode, map[string]string{"play": "Play now", "pause": "", "password": "?"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	before := Generation()
	Activate(set)
	if CurrentPreset() != Unicode || Get(Play) != "Play now" || Get(Pause) != "" || Rune(Password) != '?' {
		t.Error("activation must publish both the preset and the entire override table")
	}
	if Current().Get(Play) != "Play now" || Generation() != before+1 {
		t.Error("activating changed content must advance the generation once")
	}
	Activate(set)
	identical, err := Resolve(Unicode, map[string]string{"play": "Play now", "pause": "", "password": "?"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	Activate(identical)
	if Generation() != before+1 {
		t.Error("re-activating identical effective content must not advance the generation")
	}
	SetPreset(Unicode)
	if Get(Play) != "▷" || Get(Pause) != "Ⅱ" || Rune(Password) != '•' || Generation() != before+2 {
		t.Error("selecting a preset must reset theme overrides")
	}
	SetPreset(ASCII)
	if CurrentPreset() != ASCII || Get(Play) != ">" {
		t.Error("preset switches must replace the active table")
	}
	SetPreset(ASCII)
	after := Generation()
	SetPreset(ASCII)
	if Generation() != after {
		t.Error("selecting the current default preset must not advance the generation")
	}
}

func TestGenerationDependsOnEffectiveContentNotPresetLabel(t *testing.T) {
	previous := Current()
	t.Cleanup(func() { Activate(previous) })
	common := make(map[string]string, keyCount)
	for _, definition := range Definitions() {
		common[definition.Name] = For(Unicode, definition.Key)
	}
	unicodeSet, err := Resolve(Unicode, common, nil)
	if err != nil {
		t.Fatal(err)
	}
	nerdSet, err := Resolve(NerdFont, common, nil)
	if err != nil {
		t.Fatal(err)
	}
	Activate(unicodeSet)
	before := Generation()
	Activate(nerdSet)
	if CurrentPreset() != NerdFont || Generation() != before {
		t.Error("a label-only preset change must update the preset without advancing content generation")
	}
}
