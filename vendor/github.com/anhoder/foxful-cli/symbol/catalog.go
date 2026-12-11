package symbol

import (
	"fmt"
	"sync/atomic"
	"unicode"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
)

// Kind describes the intrinsic geometry required by a symbol's consumers.
type Kind uint8

const (
	KindText Kind = iota
	KindCell
	KindRuneCell
	KindSequence
	KindBraille
	KindQRModule
	KindQRHalf
)

type Definition struct {
	Key  Key
	Name string
	Kind Kind
}

var definitions = [keyCount]Definition{
	Play:                {Play, "play", KindText},
	Pause:               {Pause, "pause", KindText},
	Stop:                {Stop, "stop", KindText},
	PlayPause:           {PlayPause, "playPause", KindText},
	Previous:            {Previous, "previous", KindText},
	Next:                {Next, "next", KindText},
	SeekBackward:        {SeekBackward, "seekBackward", KindText},
	SeekForward:         {SeekForward, "seekForward", KindText},
	Repeat:              {Repeat, "repeat", KindText},
	RepeatOne:           {RepeatOne, "repeatOne", KindText},
	Sequential:          {Sequential, "sequential", KindText},
	Shuffle:             {Shuffle, "shuffle", KindText},
	InfiniteShuffle:     {InfiniteShuffle, "infiniteShuffle", KindText},
	Intelligent:         {Intelligent, "intelligent", KindText},
	Volume:              {Volume, "volume", KindText},
	Muted:               {Muted, "muted", KindText},
	Song:                {Song, "song", KindText},
	Album:               {Album, "album", KindText},
	Artist:              {Artist, "artist", KindText},
	Playlist:            {Playlist, "playlist", KindText},
	Favorite:            {Favorite, "favorite", KindText},
	Unfavorite:          {Unfavorite, "unfavorite", KindText},
	Like:                {Like, "like", KindText},
	Unlike:              {Unlike, "unlike", KindText},
	Dislike:             {Dislike, "dislike", KindText},
	Download:            {Download, "download", KindText},
	Lyrics:              {Lyrics, "lyrics", KindText},
	AddToPlaylist:       {AddToPlaylist, "addToPlaylist", KindText},
	RemoveFromPlaylist:  {RemoveFromPlaylist, "removeFromPlaylist", KindText},
	Delete:              {Delete, "delete", KindText},
	Search:              {Search, "search", KindText},
	Similar:             {Similar, "similar", KindText},
	Share:               {Share, "share", KindText},
	ExternalLink:        {ExternalLink, "externalLink", KindText},
	Refresh:             {Refresh, "refresh", KindText},
	Selected:            {Selected, "selected", KindText},
	Playing:             {Playing, "playing", KindText},
	Controls:            {Controls, "controls", KindText},
	Comment:             {Comment, "comment", KindText},
	Reply:               {Reply, "reply", KindText},
	Copy:                {Copy, "copy", KindText},
	Detail:              {Detail, "detail", KindText},
	Genre:               {Genre, "genre", KindText},
	Mood:                {Mood, "mood", KindText},
	Scene:               {Scene, "scene", KindText},
	Language:            {Language, "language", KindText},
	Style:               {Style, "style", KindText},
	Tag:                 {Tag, "tag", KindText},
	Back:                {Back, "back", KindText},
	Up:                  {Up, "up", KindText},
	Down:                {Down, "down", KindText},
	Left:                {Left, "left", KindText},
	Right:               {Right, "right", KindText},
	Expand:              {Expand, "expand", KindText},
	Collapse:            {Collapse, "collapse", KindText},
	Success:             {Success, "success", KindText},
	Warning:             {Warning, "warning", KindText},
	Error:               {Error, "error", KindText},
	Info:                {Info, "info", KindText},
	Close:               {Close, "close", KindText},
	Clock:               {Clock, "clock", KindText},
	Star:                {Star, "star", KindText},
	Ellipsis:            {Ellipsis, "ellipsis", KindText},
	Separator:           {Separator, "separator", KindText},
	Vertical:            {Vertical, "vertical", KindCell},
	Horizontal:          {Horizontal, "horizontal", KindCell},
	SelectionBar:        {SelectionBar, "selectionBar", KindText},
	TreeBranch:          {TreeBranch, "treeBranch", KindText},
	TreeLast:            {TreeLast, "treeLast", KindText},
	Password:            {Password, "password", KindRuneCell},
	ProgressFull:        {ProgressFull, "progressFull", KindRuneCell},
	ProgressEmpty:       {ProgressEmpty, "progressEmpty", KindRuneCell},
	BarFull:             {BarFull, "barFull", KindRuneCell},
	BarHalf:             {BarHalf, "barHalf", KindRuneCell},
	Empty:               {Empty, "empty", KindRuneCell},
	Dot:                 {Dot, "dot", KindRuneCell},
	Line:                {Line, "line", KindRuneCell},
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
	SpectrogramLevels:   {SpectrogramLevels, "spectrogramLevels", KindSequence},
	SegmentLeft:         {SegmentLeft, "segmentLeft", KindText},
	BrailleBase:         {BrailleBase, "brailleBase", KindBraille},
	QRDark:              {QRDark, "qrDark", KindQRModule},
	QRLight:             {QRLight, "qrLight", KindQRModule},
	QRUpper:             {QRUpper, "qrUpper", KindQRHalf},
	QRLower:             {QRLower, "qrLower", KindQRHalf},
	SegmentRight:        {SegmentRight, "segmentRight", KindText},
	QRFull:              {QRFull, "qrFull", KindCell},
	QRBlank:             {QRBlank, "qrBlank", KindCell},
	BreadcrumbSeparator: {BreadcrumbSeparator, "breadcrumbSeparator", KindText},
	MatrixFrames:        {MatrixFrames, "matrixFrames", KindSequence},
	GlitchFrames:        {GlitchFrames, "glitchFrames", KindSequence},
	JunctionMiddle:      {JunctionMiddle, "junctionMiddle", KindCell},
	MenuSelection:       {MenuSelection, "menuSelection", KindText},
	Checkbox:            {Checkbox, "checkbox", KindText},
	InputPrompt:         {InputPrompt, "inputPrompt", KindText},
	Target:              {Target, "target", KindText},
	PlaybackActive:      {PlaybackActive, "playbackActive", KindText},
	PlaybackIdle:        {PlaybackIdle, "playbackIdle", KindText},
	PathLabel:           {PathLabel, "pathLabel", KindText},
	Particle:            {Particle, "particle", KindCell},
	SuccessBadge:        {SuccessBadge, "successBadge", KindText},
	ErrorBadge:          {ErrorBadge, "errorBadge", KindText},
	ScrollUp:            {ScrollUp, "scrollUp", KindText},
	ScrollDown:          {ScrollDown, "scrollDown", KindText},
	TabNotchLeft:        {TabNotchLeft, "tabNotchLeft", KindCell},
	TabNotchRight:       {TabNotchRight, "tabNotchRight", KindCell},
	TogetherDouble:      {TogetherDouble, "togetherDouble", KindText},
	TogetherMulti:       {TogetherMulti, "togetherMulti", KindText},
}

var keysByName = func() map[string]Key {
	keys := make(map[string]Key, keyCount)
	for _, definition := range definitions {
		keys[definition.Name] = definition.Key
	}
	return keys
}()

// Definitions returns a copy so callers cannot change the catalog.
func Definitions() []Definition {
	result := make([]Definition, len(definitions))
	copy(result, definitions[:])
	return result
}

func Lookup(name string) (Key, bool) {
	key, ok := keysByName[name]
	return key, ok
}

func (key Key) Name() string { return definitions[key].Name }

// Set is an immutable preset with all theme overrides already resolved.
type Set struct {
	preset Preset
	values [keyCount]string
}

func (set *Set) Preset() Preset     { return set.preset }
func (set *Set) Get(key Key) string { return set.values[key] }
func (set *Set) Rune(key Key) rune {
	r, _ := utf8.DecodeRuneInString(set.values[key])
	return r
}

var (
	unicodeDefault  = Set{preset: Unicode, values: unicodeSymbols}
	nerdFontDefault = Set{preset: NerdFont, values: nerdFontSymbols}
	asciiDefault    = Set{preset: ASCII, values: asciiSymbols}
)

func Default(preset Preset) *Set {
	switch preset {
	case Unicode:
		return &unicodeDefault
	case ASCII:
		return &asciiDefault
	default:
		return &nerdFontDefault
	}
}

type activeState struct {
	set        *Set
	generation uint64
}

var active = func() *atomic.Pointer[activeState] {
	state := new(atomic.Pointer[activeState])
	state.Store(&activeState{set: &nerdFontDefault})
	return state
}()

func Current() *Set      { return active.Load().set }
func Generation() uint64 { return active.Load().generation }

// Activate publishes a complete set and its content generation atomically.
func Activate(set *Set) {
	for {
		previous := active.Load()
		if previous.set == set {
			return
		}
		generation := previous.generation
		if previous.set.values != set.values {
			generation++
		} else if previous.set.preset == set.preset {
			return
		}
		if active.CompareAndSwap(previous, &activeState{set: set, generation: generation}) {
			return
		}
	}
}

// Validate checks one override independently of the selected preset. The
// effective ASCII and braille-base constraints are checked by Resolve.
func Validate(name, value string) error {
	key, ok := Lookup(name)
	if !ok {
		return fmt.Errorf("unknown symbol %q", name)
	}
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
	switch definitions[key].Kind {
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
	set := *Default(parsed)
	for scope, overrides := range []map[string]string{common, specific} {
		for name, value := range overrides {
			path := "symbols."
			if scope == 1 {
				path += string(parsed) + "."
			}
			if err := Validate(name, value); err != nil {
				return nil, fmt.Errorf("%s%s: %w", path, name, err)
			}
			key, _ := Lookup(name)
			set.values[key] = value
		}
	}
	for key, value := range set.values {
		name := Key(key).Name()
		path := "symbols."
		if _, ok := specific[name]; ok {
			path += string(parsed) + "."
		}
		if parsed == ASCII {
			for _, r := range value {
				if r < ' ' || r > '~' {
					return nil, fmt.Errorf("%s%s: ASCII preset requires printable ASCII characters; got %U", path, name, r)
				}
			}
		}
		if Key(key) == BrailleBase {
			want := "\u2800"
			if parsed == ASCII {
				want = " "
			}
			if value != want {
				return nil, fmt.Errorf("%s%s: %s preset requires braille base %U", path, name, parsed, []rune(want)[0])
			}
		}
	}
	return &set, nil
}
