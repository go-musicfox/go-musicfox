package symbol

import (
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"unicode"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
)

// Definition describes one catalog entry.
type Definition struct {
	Key  Key
	Name string
	Kind Kind
}

// Defaults holds one display value per preset for a registered symbol.
type Defaults struct {
	Unicode  string
	NerdFont string
	ASCII    string
}

func (d Defaults) valueAt(index int) string {
	switch index {
	case 0:
		return d.Unicode
	case 2:
		return d.ASCII
	default:
		return d.NerdFont
	}
}

type extension struct {
	def      Definition
	defaults Defaults
}

var (
	registryMu    sync.Mutex
	extensions    atomic.Pointer[[]extension]
	catalogFrozen bool
	catalogOnce   sync.Once
	catalogValue  catalogData
)

type catalogData struct {
	definitions []Definition
	byName      map[string]Key
}

var builtinDefinitions = [keyCount]Definition{
	Back:                {Back, "back", KindText},
	Up:                  {Up, "up", KindText},
	Down:                {Down, "down", KindText},
	Expand:              {Expand, "expand", KindText},
	Collapse:            {Collapse, "collapse", KindText},
	Success:             {Success, "success", KindText},
	Warning:             {Warning, "warning", KindText},
	Error:               {Error, "error", KindText},
	Info:                {Info, "info", KindText},
	Close:               {Close, "close", KindText},
	Clock:               {Clock, "clock", KindText},
	Ellipsis:            {Ellipsis, "ellipsis", KindText},
	Separator:           {Separator, "separator", KindText},
	Vertical:            {Vertical, "vertical", KindCell},
	Horizontal:          {Horizontal, "horizontal", KindCell},
	ProgressFull:        {ProgressFull, "progressFull", KindRuneCell},
	ProgressEmpty:       {ProgressEmpty, "progressEmpty", KindRuneCell},
	Dot:                 {Dot, "dot", KindRuneCell},
	ScrollTrack:         {ScrollTrack, "scrollTrack", KindCell},
	ScrollThumb:         {ScrollThumb, "scrollThumb", KindCell},
	Resize:              {Resize, "resize", KindText},
	CornerTopLeft:       {CornerTopLeft, "cornerTopLeft", KindCell},
	CornerTopRight:      {CornerTopRight, "cornerTopRight", KindCell},
	CornerBottomLeft:    {CornerBottomLeft, "cornerBottomLeft", KindCell},
	CornerBottomRight:   {CornerBottomRight, "cornerBottomRight", KindCell},
	JunctionLeft:        {JunctionLeft, "junctionLeft", KindCell},
	JunctionRight:       {JunctionRight, "junctionRight", KindCell},
	JunctionTop:         {JunctionTop, "junctionTop", KindCell},
	JunctionBottom:      {JunctionBottom, "junctionBottom", KindCell},
	SpinnerFrames:       {SpinnerFrames, "spinnerFrames", KindSequence},
	SegmentLeft:         {SegmentLeft, "segmentLeft", KindText},
	SegmentRight:        {SegmentRight, "segmentRight", KindText},
	BreadcrumbSeparator: {BreadcrumbSeparator, "breadcrumbSeparator", KindText},
	MatrixFrames:        {MatrixFrames, "matrixFrames", KindSequence},
	GlitchFrames:        {GlitchFrames, "glitchFrames", KindSequence},
	JunctionMiddle:      {JunctionMiddle, "junctionMiddle", KindCell},
	MenuSelection:       {MenuSelection, "menuSelection", KindText},
	InputPrompt:         {InputPrompt, "inputPrompt", KindText},
	PathLabel:           {PathLabel, "pathLabel", KindText},
	Particle:            {Particle, "particle", KindCell},
	ScrollUp:            {ScrollUp, "scrollUp", KindText},
	ScrollDown:          {ScrollDown, "scrollDown", KindText},
	TabNotchLeft:        {TabNotchLeft, "tabNotchLeft", KindCell},
	TabNotchRight:       {TabNotchRight, "tabNotchRight", KindCell},
}

var builtinPresets = [presetCount]*[keyCount]string{
	&unicodeSymbols,
	&nerdFontSymbols,
	&asciiSymbols,
}

var builtinNames = func() map[string]Key {
	names := make(map[string]Key, keyCount)
	for _, definition := range builtinDefinitions {
		names[definition.Name] = definition.Key
	}
	return names
}()

var defaultSets = [presetCount]Set{
	{preset: Unicode},
	{preset: NerdFont},
	{preset: ASCII},
}

// Register adds an application-owned semantic symbol to the catalog. It must
// run during package initialization, before the catalog metadata is first
// consulted; a late registration panics instead of invalidating definitions.
func Register(name string, kind Kind, defaults Defaults) Key {
	registryMu.Lock()
	defer registryMu.Unlock()
	if catalogFrozen {
		panic("symbol: Register after the catalog was frozen; register during init")
	}
	if name == "" || strings.TrimSpace(name) != name {
		panic(fmt.Sprintf("symbol: invalid name %q", name))
	}
	if _, ok := builtinNames[name]; ok {
		panic(fmt.Sprintf("symbol: duplicate name %q", name))
	}
	current := extensions.Load()
	var list []extension
	if current != nil {
		list = *current
	}
	for _, ext := range list {
		if ext.def.Name == name {
			panic(fmt.Sprintf("symbol: duplicate name %q", name))
		}
	}
	presets := [presetCount]Preset{Unicode, NerdFont, ASCII}
	for index := range presets {
		if err := validatePresetValue(presets[index], kind, defaults.valueAt(index)); err != nil {
			panic(fmt.Sprintf("symbol: registered %q: %v", name, err))
		}
	}
	key := keyCount + Key(len(list))
	next := append(append([]extension(nil), list...), extension{
		def:      Definition{Key: key, Name: name, Kind: kind},
		defaults: defaults,
	})
	extensions.Store(&next)
	return key
}

func defaultSymbol(preset Preset, key Key) string {
	index := presetIndex(preset)
	if key >= 0 && int(key) < int(keyCount) {
		return builtinPresets[index][key]
	}
	current := extensions.Load()
	if current == nil {
		return ""
	}
	offset := int(key) - int(keyCount)
	list := *current
	if offset < 0 || offset >= len(list) {
		return ""
	}
	return list[offset].defaults.valueAt(index)
}

func catalog() *catalogData {
	catalogOnce.Do(buildCatalog)
	return &catalogValue
}

func buildCatalog() {
	registryMu.Lock()
	catalogFrozen = true
	var registered []extension
	if current := extensions.Load(); current != nil {
		registered = append(registered, (*current)...)
	}
	registryMu.Unlock()

	definitions := make([]Definition, 0, int(keyCount)+len(registered))
	definitions = append(definitions, builtinDefinitions[:]...)
	for _, ext := range registered {
		definitions = append(definitions, ext.def)
	}

	byName := make(map[string]Key, len(definitions))
	for _, definition := range definitions {
		byName[definition.Name] = definition.Key
	}
	catalogValue = catalogData{definitions: definitions, byName: byName}
}

func Default(preset Preset) *Set { return &defaultSets[presetIndex(preset)] }

// Definitions returns a copy so callers cannot change the catalog.
func Definitions() []Definition {
	definitions := catalog().definitions
	result := make([]Definition, len(definitions))
	copy(result, definitions)
	return result
}

func Lookup(name string) (Key, bool) {
	key, ok := catalog().byName[name]
	return key, ok
}

func (key Key) Name() string { return catalog().definitions[key].Name }

// Validate checks one override independently of the selected preset. The
// effective ASCII and braille-base constraints are checked by Resolve.
func Validate(name, value string) error {
	key, ok := Lookup(name)
	if !ok {
		return fmt.Errorf("unknown symbol %q", name)
	}
	return validateValue(catalog().definitions[key].Kind, value)
}

func validateValue(kind Kind, value string) error {
	if !utf8.ValidString(value) {
		return fmt.Errorf("must contain valid UTF-8")
	}
	for _, r := range value {
		// Joiners are useful within printable multi-rune glyphs, but a string
		// consisting only of joiners or combining marks still fails below.
		if !unicode.IsPrint(r) && !unicode.Is(unicode.Co, r) && r != '\u200c' && r != '\u200d' {
			return fmt.Errorf("must not contain control or non-printing character %U", r)
		}
	}
	width := ansi.StringWidth(value)
	if value != "" && width == 0 {
		return fmt.Errorf("must contain a visible character")
	}
	switch kind {
	case KindCell, KindQRHalf:
		if width != 1 {
			return fmt.Errorf("must occupy exactly one display column")
		}
	case KindRuneCell:
		if width != 1 || utf8.RuneCountInString(value) != 1 {
			return fmt.Errorf("must be exactly one rune occupying one display column")
		}
	case KindSequence:
		if value == "" {
			return fmt.Errorf("must contain at least one frame")
		}
		for _, r := range value {
			if ansi.StringWidth(string(r)) != 1 {
				return fmt.Errorf("each frame must be one rune occupying one display column; got %U", r)
			}
		}
	case KindBraille:
		if value != "\u2800" && value != " " {
			return fmt.Errorf("must be U+2800 BRAILLE PATTERN BLANK, or a space for ASCII")
		}
	case KindQRModule:
		if width != 2 {
			return fmt.Errorf("QR module must occupy exactly two display columns")
		}
	}
	return nil
}

// validatePresetValue applies the preset-specific constraints on top of the
// intrinsic kind rules. Registered defaults and resolved overrides share it.
func validatePresetValue(preset Preset, kind Kind, value string) error {
	if err := validateValue(kind, value); err != nil {
		return err
	}
	if preset == ASCII {
		for _, r := range value {
			if r < ' ' || r > '~' {
				return fmt.Errorf("ASCII preset requires printable ASCII characters; got %U", r)
			}
		}
	}
	if kind == KindBraille {
		want := "\u2800"
		if preset == ASCII {
			want = " "
		}
		if value != want {
			return fmt.Errorf("%s preset requires braille base %U", preset, []rune(want)[0])
		}
	}
	return nil
}

// Resolve applies common overrides followed by preset-specific overrides.
// Presence, not non-emptiness, decides whether a text symbol is overridden.
func Resolve(preset Preset, common, specific map[string]string) (*Set, error) {
	parsed, err := ParsePreset(string(preset))
	if err != nil {
		return nil, err
	}
	if len(common) == 0 && len(specific) == 0 {
		return Default(parsed), nil
	}
	set := &Set{preset: parsed, overrides: make(map[Key]string, len(common)+len(specific))}
	for scope, overrides := range []map[string]string{common, specific} {
		for name, value := range overrides {
			path := "symbols."
			if scope == 1 {
				path += string(parsed) + "."
			}
			key, ok := Lookup(name)
			if !ok {
				return nil, fmt.Errorf("%s%s: unknown symbol %q", path, name, name)
			}
			if err := validateValue(catalog().definitions[key].Kind, value); err != nil {
				return nil, fmt.Errorf("%s%s: %w", path, name, err)
			}
			set.overrides[key] = value
		}
	}
	definitions := catalog().definitions
	for key, value := range set.overrides {
		definition := definitions[key]
		path := "symbols."
		if _, ok := specific[definition.Name]; ok {
			path += string(parsed) + "."
		}
		if err := validatePresetValue(parsed, definition.Kind, value); err != nil {
			return nil, fmt.Errorf("%s%s: %w", path, definition.Name, err)
		}
	}
	return set, nil
}
