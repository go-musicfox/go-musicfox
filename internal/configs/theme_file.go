// Package configs loads, validates, and upgrades application and theme configuration.
package configs

import (
	"fmt"
	"image/color"
	"math/rand"
	"strings"
	"sync"

	"charm.land/lipgloss/v2"
	"github.com/anhoder/foxful-cli/style"
	"github.com/anhoder/foxful-cli/util"

	"github.com/go-musicfox/go-musicfox/internal/symbol"
)

// ThemeFile represents a TOML-mappable theme definition.
type ThemeFile struct {
	Name        string       `toml:"name"`
	Description string       `toml:"description"`
	Dark        ThemeVariant `toml:"dark"`
	Light       ThemeVariant `toml:"light"`
	Symbols     ThemeSymbols `toml:"symbols"`
}

// ThemeVariant holds palette, highlight, popup, notification, and app-specific colors.
type ThemeVariant struct {
	Primary    string `toml:"primary"`
	Secondary  string `toml:"secondary"`
	Accent     string `toml:"accent"`
	Success    string `toml:"success"`
	Warning    string `toml:"warning"`
	Error      string `toml:"error"`
	Info       string `toml:"info"`
	Muted      string `toml:"muted"`
	HintKey    string `toml:"hintKey"`
	Background string `toml:"background"`
	Foreground string `toml:"foreground"`
	Border     string `toml:"border"`
	Surface    string `toml:"surface"`

	Highlights   HighlightsConfig        `toml:"highlights"`
	Popup        PopupConfig             `toml:"popup"`
	Notification ThemeNotificationConfig `toml:"notification"`
	StatusBar    StatusBarConfig         `toml:"statusBar"`
	Markdown     MarkdownConfig          `toml:"markdown"`
	App          AppColorConfig          `toml:"app"`

	MenuSelectedSepLeft  *string `toml:"menuSelectedSepLeft"`
	MenuSelectedSepRight *string `toml:"menuSelectedSepRight"`

	symbols *symbol.Set
}

// HighlightsConfig allows overriding specific Highlight fields.
type HighlightsConfig struct {
	MenuTitle         string `toml:"menuTitle"`
	MenuItem          string `toml:"menuItem"`
	SelectedItem      string `toml:"selectedItem"`
	SelectedItemBg    string `toml:"selectedItemBg"`
	MenuItemHover     string `toml:"menuItemHover"`
	SelectedItemHover string `toml:"selectedItemHover"`
	Title             string `toml:"title"`
	Prompt            string `toml:"prompt"`
	BackButton        string `toml:"backButton"`
	BackButtonHover   string `toml:"backButtonHover"`
	Subtitle          string `toml:"subtitle"`
	ProgressEmpty     string `toml:"progressEmpty"`
	ScrollTrack       string `toml:"scrollTrack"`
	ScrollThumb       string `toml:"scrollThumb"`
	Button            string `toml:"button"`
	ButtonBlurred     string `toml:"buttonBlurred"`
}

// PopupConfig mirrors the foxful-cli PopupTheme.
type PopupConfig struct {
	Surface string `toml:"surface"`
	Border  string `toml:"border"`

	Action        PopupActionConfig `toml:"action"`
	ActionFocused PopupActionConfig `toml:"actionFocused"`
	ActionHover   PopupActionConfig `toml:"actionHover"`
}

// PopupActionConfig overrides the foreground and background of popup actions.
type PopupActionConfig struct {
	Fg string `toml:"fg"`
	Bg string `toml:"bg"`
}

// ThemeNotificationConfig mirrors the foxful-cli NotificationTheme.
type ThemeNotificationConfig struct {
	Surface       string `toml:"surface"`
	InfoBorder    string `toml:"infoBorder"`
	SuccessBorder string `toml:"successBorder"`
	WarningBorder string `toml:"warningBorder"`
	ErrorBorder   string `toml:"errorBorder"`
}

// StatusBarConfig maps to foxful-cli StyleSet status bar fields.
type StatusBarConfig struct {
	Bar                string  `toml:"bar"`
	Text               string  `toml:"text"`
	Breadcrumb         string  `toml:"breadcrumb"`
	BreadcrumbSep      string  `toml:"breadcrumbSep"`
	BreadcrumbHover    string  `toml:"breadcrumbHover"`
	BreadcrumbClick    string  `toml:"breadcrumbClick"`
	Time               string  `toml:"time"`
	Nugget             string  `toml:"nugget"`
	NuggetLabel        string  `toml:"nuggetLabel"`
	NuggetLabelFg      string  `toml:"nuggetLabelFg"`
	NuggetLabelBg      string  `toml:"nuggetLabelBg"`
	TimeSepLeft        *string `toml:"timeSepLeft"`
	BreadcrumbSepRight *string `toml:"breadcrumbSepRight"`
}

// MarkdownConfig holds glamour markdown theme presets.
// Each field accepts a glamour built-in theme name (e.g. "dracula", "dark") or a file path to a custom JSON theme.
type MarkdownConfig struct {
	Dark  string `toml:"dark"`
	Light string `toml:"light"`
}

// AppColorConfig holds go-musicfox specific custom colors.
type AppColorConfig struct {
	// Lyric colors
	LyricActive     string `toml:"lyricActive"`
	LyricTransition string `toml:"lyricTransition"`
	LyricInactive   string `toml:"lyricInactive"`
	LyricHighlight  string `toml:"lyricHighlight"`

	// Playbar colors
	PlaybarMode          string `toml:"playbarMode"`
	PlaybarVolume        string `toml:"playbarVolume"`
	PlaybarPlaying       string `toml:"playbarPlaying"`
	PlaybarPaused        string `toml:"playbarPaused"`
	PlaybarHeartLiked    string `toml:"playbarHeartLiked"`
	PlaybarHeartUnliked  string `toml:"playbarHeartUnliked"`
	PlaybarArtist        string `toml:"playbarArtist"`
	PlaybarSong          string `toml:"playbarSong"`
	PlaybarTime          string `toml:"playbarTime"`
	PlaybarHover         string `toml:"playbarHover"`
	StatusBarLogo        string `toml:"statusBarLogo"`
	PlaybarProgressStart string `toml:"playbarProgressStart"`
	PlaybarProgressEnd   string `toml:"playbarProgressEnd"`

	// Visualizer colors: "random" or hex color
	VisualizerColorStart string `toml:"visualizerColorStart"`
	VisualizerColorEnd   string `toml:"visualizerColorEnd"`

	// App background
	Background string `toml:"background"`

	// Context menu (reuses foxful-cli Popup theme)
	ContextMenuBg     string `toml:"contextMenuBg"`
	ContextMenuBorder string `toml:"contextMenuBorder"`

	// Spectrum vertical gradient blend color
	SpectrumVerticalBg string `toml:"spectrumVerticalBg"`

	// Desktop lyrics background
	DesktopLyricsBg string `toml:"desktopLyricsBg"`

	// Login/auth status colors
	LoginError   string `toml:"loginError"`
	LoginSuccess string `toml:"loginSuccess"`
	AuthStatus   string `toml:"authStatus"`

	// CLI config table
	ConfigTableBorder     string `toml:"configTableBorder"`
	ConfigTableSelectedFg string `toml:"configTableSelectedFg"`
	ConfigTableSelectedBg string `toml:"configTableSelectedBg"`
}

// toTheme converts a ThemeVariant to a style.Theme.
func (v ThemeVariant) toTheme() style.Theme {
	t := style.DefaultDarkTheme()
	t.Symbols = v.symbols

	// Palette
	if v.Primary != "" {
		t.Primary = parseColor(v.Primary)
	}
	if v.Secondary != "" {
		t.Secondary = parseColor(v.Secondary)
	}
	if v.Accent != "" {
		t.Accent = parseColor(v.Accent)
	}
	if v.Success != "" {
		t.Success = parseColor(v.Success)
	}
	if v.Warning != "" {
		t.Warning = parseColor(v.Warning)
	}
	if v.Error != "" {
		t.Error = parseColor(v.Error)
	}
	if v.Info != "" {
		t.Info = parseColor(v.Info)
	}
	if v.Muted != "" {
		t.Muted = parseColor(v.Muted)
	}
	if v.HintKey != "" {
		t.HintKey = parseColor(v.HintKey)
	}

	// Terminal-level
	if v.Background != "" {
		t.Background = parseColor(v.Background)
	}
	if v.Foreground != "" {
		t.Foreground = parseColor(v.Foreground)
	}
	if v.Border != "" {
		t.Border = parseColor(v.Border)
	}
	if v.Surface != "" {
		t.Surface = parseColor(v.Surface)
	}

	// Highlights
	h := v.Highlights
	if h.MenuTitle != "" {
		t.MenuTitle = fgPtr(h.MenuTitle)
	}
	if h.MenuItem != "" {
		t.MenuItem = fgPtr(h.MenuItem)
	}
	if h.SelectedItem != "" {
		t.SelectedItem = fgPtr(h.SelectedItem)
	}
	// SelectedItemBg predates the Highlight-based theme model; keep it as a
	// background-only override so existing theme files keep working.
	if h.SelectedItemBg != "" {
		t.SelectedItemBg = style.Highlight{Bg: parseColor(h.SelectedItemBg)}
	}
	if h.MenuItemHover != "" {
		t.MenuItemHover = fgPtr(h.MenuItemHover)
	}
	if h.SelectedItemHover != "" {
		t.SelectedItemHover = fgPtr(h.SelectedItemHover)
	}
	if h.Title != "" {
		t.Title = fgPtr(h.Title)
	}
	if h.Prompt != "" {
		t.Prompt = fgPtr(h.Prompt)
	}
	if h.BackButton != "" {
		t.BackButton = fgPtr(h.BackButton)
	}
	if h.BackButtonHover != "" {
		t.BackButtonHover = fgPtr(h.BackButtonHover)
	}
	if h.Subtitle != "" {
		t.Subtitle = fgPtr(h.Subtitle)
	}
	if h.ProgressEmpty != "" {
		t.ProgressEmpty = fgPtr(h.ProgressEmpty)
	}
	if h.ScrollTrack != "" {
		t.ScrollTrack = fgPtr(h.ScrollTrack)
	}
	if h.ScrollThumb != "" {
		t.ScrollThumb = fgPtr(h.ScrollThumb)
	}
	if h.Button != "" {
		t.Button = fgPtr(h.Button)
	}
	if h.ButtonBlurred != "" {
		t.ButtonBlurred = fgPtr(h.ButtonBlurred)
	}

	// Popup
	if v.Popup.Surface != "" {
		t.Popup.Surface = parseColor(v.Popup.Surface)
	}
	if v.Popup.Border != "" {
		t.Popup.Border = parseColor(v.Popup.Border)
	}
	applyPopupAction := func(dst *style.Highlight, src PopupActionConfig) {
		if src.Fg != "" {
			dst.Fg = parseColor(src.Fg)
		}
		if src.Bg != "" {
			dst.Bg = parseColor(src.Bg)
		}
	}
	applyPopupAction(&t.Popup.Action, v.Popup.Action)
	applyPopupAction(&t.Popup.ActionFocused, v.Popup.ActionFocused)
	applyPopupAction(&t.Popup.ActionHover, v.Popup.ActionHover)

	// Notification
	if v.Notification.Surface != "" {
		t.Notification.Surface = parseColor(v.Notification.Surface)
	}
	if v.Notification.InfoBorder != "" {
		t.Notification.InfoBorder = parseColor(v.Notification.InfoBorder)
	}
	if v.Notification.SuccessBorder != "" {
		t.Notification.SuccessBorder = parseColor(v.Notification.SuccessBorder)
	}
	if v.Notification.WarningBorder != "" {
		t.Notification.WarningBorder = parseColor(v.Notification.WarningBorder)
	}
	if v.Notification.ErrorBorder != "" {
		t.Notification.ErrorBorder = parseColor(v.Notification.ErrorBorder)
	}

	// Status bar
	sb := v.StatusBar
	if sb.Bar != "" {
		t.StatusBar = fgPtr(sb.Bar)
	}
	if sb.Text != "" {
		t.StatusBarText = fgPtr(sb.Text)
	}
	if sb.Breadcrumb != "" {
		t.StatusBarBreadcrumb = fgPtr(sb.Breadcrumb)
	}
	if sb.BreadcrumbSep != "" {
		t.StatusBarBreadcrumbSep = parseColor(sb.BreadcrumbSep)
	}
	if sb.BreadcrumbHover != "" {
		t.StatusBarBreadcrumbHover = fgPtr(sb.BreadcrumbHover)
	}
	if sb.BreadcrumbClick != "" {
		t.StatusBarBreadcrumbClick = fgPtr(sb.BreadcrumbClick)
	}
	if sb.Time != "" {
		t.StatusBarTime = fgPtr(sb.Time)
	}
	if sb.Nugget != "" {
		t.StatusBarNugget = fgPtr(sb.Nugget)
	}
	// NuggetLabel is the legacy foreground key; the split Fg/Bg keys below
	// override it when present.
	if sb.NuggetLabel != "" {
		t.StatusBarNuggetLabel.Fg = parseColor(sb.NuggetLabel)
	}
	if sb.NuggetLabelFg != "" {
		t.StatusBarNuggetLabel.Fg = parseColor(sb.NuggetLabelFg)
	}
	if sb.NuggetLabelBg != "" {
		t.StatusBarNuggetLabel.Bg = parseColor(sb.NuggetLabelBg)
	}
	if sb.TimeSepLeft != nil {
		t.StatusBarTimeSepLeft = *sb.TimeSepLeft
		t.StatusBarTimeSepLeftOverride = sb.TimeSepLeft
	}
	if sb.BreadcrumbSepRight != nil {
		t.StatusBarBreadcrumbSepRight = *sb.BreadcrumbSepRight
		t.StatusBarBreadcrumbSepRightOverride = sb.BreadcrumbSepRight
	}

	// Menu selected item separators (pointer: nil=use default, non-nil=override)
	if v.MenuSelectedSepLeft != nil {
		t.MenuSelectedSepLeft = *v.MenuSelectedSepLeft
		t.MenuSelectedSepLeftOverride = v.MenuSelectedSepLeft
	}
	if v.MenuSelectedSepRight != nil {
		t.MenuSelectedSepRight = *v.MenuSelectedSepRight
		t.MenuSelectedSepRightOverride = v.MenuSelectedSepRight
	}

	// App background
	if v.App.Background != "" {
		t.AppBackground = style.Highlight{Bg: parseColor(v.App.Background)}
	}

	// Custom app styles (wrapped as Highlight for foxful-cli resolution).
	// Pass the resolved theme so missing playbar keys inherit its palette.
	t.Custom = v.App.toCustomStyles(t)

	return t
}

// fgPtr creates a Highlight with the given foreground color string.
func fgPtr(hex string) style.Highlight {
	return style.Highlight{Fg: parseColor(hex)}
}

// AppCustomStyles is the struct passed to Theme.Custom for foxful-cli reflection.
// All fields must be of type style.Highlight.
type AppCustomStyles struct {
	LyricActive           style.Highlight
	LyricTransition       style.Highlight
	LyricInactive         style.Highlight
	LyricHighlight        style.Highlight
	PlaybarMode           style.Highlight
	PlaybarVolume         style.Highlight
	PlaybarPlaying        style.Highlight
	PlaybarPaused         style.Highlight
	PlaybarHeartLiked     style.Highlight
	PlaybarHeartUnliked   style.Highlight
	PlaybarArtist         style.Highlight
	PlaybarSong           style.Highlight
	PlaybarTime           style.Highlight
	PlaybarHover          style.Highlight
	StatusBarLogo         style.Highlight
	PlaybarProgressStart  style.Highlight
	PlaybarProgressEnd    style.Highlight
	LoginError            style.Highlight
	LoginSuccess          style.Highlight
	AuthStatus            style.Highlight
	ConfigTableBorder     style.Highlight
	ConfigTableSelectedFg style.Highlight
	ConfigTableSelectedBg style.Highlight
}

// toCustomStyles converts AppColorConfig to an AppCustomStyles for Theme.Custom.
// Playbar and progress colors fall back to the theme palette when the theme file
// does not set them, so custom themes adapt to their own palette instead of
// inheriting fixed ANSI approximations.
func (c AppColorConfig) toCustomStyles(t style.Theme) AppCustomStyles {
	return AppCustomStyles{
		LyricActive:           fgHighlight(c.LyricActive, LyricActiveColor),
		LyricTransition:       fgHighlight(c.LyricTransition, LyricTransitionColor),
		LyricInactive:         fgHighlight(c.LyricInactive, LyricInactiveColor),
		LyricHighlight:        fgHighlight(c.LyricHighlight, LyricWhiteColor),
		PlaybarMode:           fgHighlightOr(c.PlaybarMode, paletteColorOr(t.Accent, PlaybarModeColor)),
		PlaybarVolume:         fgHighlightOr(c.PlaybarVolume, paletteColorOr(t.Info, PlaybarVolumeColor)),
		PlaybarPlaying:        fgHighlightOr(c.PlaybarPlaying, paletteColorOr(t.Success, PlaybarPlayingColor)),
		PlaybarPaused:         fgHighlightOr(c.PlaybarPaused, paletteColorOr(t.Warning, PlaybarPausedColor)),
		PlaybarHeartLiked:     fgHighlightOr(c.PlaybarHeartLiked, paletteColorOr(t.Error, PlaybarHeartLikedColor)),
		PlaybarHeartUnliked:   fgHighlightOr(c.PlaybarHeartUnliked, paletteColorOr(t.Muted, PlaybarHeartUnlikedColor)),
		PlaybarArtist:         fgHighlightOr(c.PlaybarArtist, paletteColorOr(t.Muted, PlaybarArtistColor)),
		PlaybarSong:           fgHighlightOr(c.PlaybarSong, paletteColorOr(t.Primary, PlaybarModeColor)),
		PlaybarTime:           fgHighlightOr(c.PlaybarTime, paletteColorOr(t.Primary, PlaybarModeColor)),
		PlaybarHover:          fgHighlightOr(c.PlaybarHover, paletteColorOr(t.Primary, PlaybarModeColor)),
		StatusBarLogo:         fgHighlightOr(c.StatusBarLogo, paletteColorOr(t.Primary, PlaybarModeColor)),
		PlaybarProgressStart:  fgHighlightOr(c.PlaybarProgressStart, paletteColorOr(t.Primary, PlaybarModeColor)),
		PlaybarProgressEnd:    fgHighlightOr(c.PlaybarProgressEnd, paletteColorOr(t.Accent, PlaybarModeColor)),
		LoginError:            fgHighlight(c.LoginError, LoginErrorColor),
		LoginSuccess:          fgHighlight(c.LoginSuccess, LoginSuccessColor),
		AuthStatus:            fgHighlight(c.AuthStatus, AuthStatusColor),
		ConfigTableBorder:     fgHighlight(c.ConfigTableBorder, ConfigTableBorderColor),
		ConfigTableSelectedFg: fgHighlight(c.ConfigTableSelectedFg, ConfigTableSelectedFgColor),
		ConfigTableSelectedBg: bgHighlight(c.ConfigTableSelectedBg, ConfigTableSelectedBgColor),
	}
}

// fgHighlightOr creates a Highlight from an explicit color, falling back to the
// given palette color when the theme key is unset.
func fgHighlightOr(hex string, fallback color.Color) style.Highlight {
	if hex == "" {
		return style.Highlight{Fg: fallback}
	}
	return style.Highlight{Fg: parseAppColor(hex, "")}
}

// paletteColorOr returns c when set, otherwise the given default color.
func paletteColorOr(c color.Color, defaultHex string) color.Color {
	if c != nil {
		return c
	}
	return parseColor(defaultHex)
}

// fgHighlight creates a Highlight with the given foreground color,
// falling back to defaultHex if empty or "random".
func fgHighlight(hex, defaultHex string) style.Highlight {
	c := parseAppColor(hex, defaultHex)
	return style.Highlight{Fg: c}
}

// bgHighlight creates a Highlight with the given background color,
// falling back to defaultHex if empty or "random".
func bgHighlight(hex, defaultHex string) style.Highlight {
	c := parseAppColor(hex, defaultHex)
	return style.Highlight{Bg: c}
}

// parseAppColor resolves an app color: empty → default, "random" → random, otherwise hex.
func parseAppColor(hex, defaultHex string) color.Color {
	switch {
	case hex == "":
		return parseColor(defaultHex)
	case strings.EqualFold(hex, "random"):
		r, g, b := rand.Intn(156)+100, rand.Intn(156)+100, rand.Intn(156)+100
		return lipgloss.Color(fmt.Sprintf("#%02X%02X%02X", r, g, b))
	default:
		return parseColor(hex)
	}
}

// ansiColorNames maps lipgloss ANSI color names to their constants.
// When used in theme TOML, these are rendered by the terminal's color scheme,
// not as fixed 24-bit hex values.
var ansiColorNames = map[string]color.Color{
	"Black":         lipgloss.Black,
	"Red":           lipgloss.Red,
	"Green":         lipgloss.Green,
	"Yellow":        lipgloss.Yellow,
	"Blue":          lipgloss.Blue,
	"Magenta":       lipgloss.Magenta,
	"Cyan":          lipgloss.Cyan,
	"White":         lipgloss.White,
	"BrightBlack":   lipgloss.BrightBlack,
	"BrightRed":     lipgloss.BrightRed,
	"BrightGreen":   lipgloss.BrightGreen,
	"BrightYellow":  lipgloss.BrightYellow,
	"BrightBlue":    lipgloss.BrightBlue,
	"BrightMagenta": lipgloss.BrightMagenta,
	"BrightCyan":    lipgloss.BrightCyan,
	"BrightWhite":   lipgloss.BrightWhite,
}

func parseColor(s string) color.Color {
	if s == "transparent" {
		return lipgloss.NoColor{}
	}
	if c, ok := ansiColorNames[s]; ok {
		return c
	}
	return lipgloss.Color(s)
}

// ResolveVisualizerColors resolves the visualizer start/end colors.
// Returns the color hex strings, applying "random" logic when configured.
func (c AppColorConfig) ResolveVisualizerColors() (start, end string) {
	if c.VisualizerColorStart == "" || strings.EqualFold(c.VisualizerColorStart, "random") ||
		c.VisualizerColorEnd == "" || strings.EqualFold(c.VisualizerColorEnd, "random") {
		return util.GetRandomRgbColor(true)
	}
	return c.VisualizerColorStart, c.VisualizerColorEnd
}

// IsVisualizerRandom returns true when the visualizer should use random colors.
func (c AppColorConfig) IsVisualizerRandom() bool {
	return c.VisualizerColorStart == "" || strings.EqualFold(c.VisualizerColorStart, "random") ||
		c.VisualizerColorEnd == "" || strings.EqualFold(c.VisualizerColorEnd, "random")
}

// ResolveSpectrumVerticalBg returns the spectrum vertical blend background color.
func (c AppColorConfig) ResolveSpectrumVerticalBg() string {
	if c.SpectrumVerticalBg == "" {
		return SpectrumVerticalBgDefault
	}
	if c.SpectrumVerticalBg == "transparent" {
		return ""
	}
	return c.SpectrumVerticalBg
}

// GetSpectrumVerticalBg returns the resolved spectrum vertical blend background color
// for the current theme and brightness.
func GetSpectrumVerticalBg() string {
	isDark := style.HasDarkBackground()
	return CurrentThemeRegistry().CurrentAppColorConfig(isDark).ResolveSpectrumVerticalBg()
}

// ResolveContextMenuBg returns the context menu background color.
func (c AppColorConfig) ResolveContextMenuBg() string {
	if c.ContextMenuBg == "" {
		return ContextMenuBgDefault
	}
	return c.ContextMenuBg
}

// ResolveContextMenuBorder returns the context menu border color.
func (c AppColorConfig) ResolveContextMenuBorder() string {
	if c.ContextMenuBorder == "" {
		return ContextMenuBorderDefault
	}
	return c.ContextMenuBorder
}

// Default application color constants (fallback when no theme is configured).
// These match the visual appearance of the original hardcoded colors:
// - Lyric colors were already hex values
// - Playbar colors were lipgloss ANSI constants; hex values are terminal-typical approximations.
const (
	// Lyric (original hex values)
	LyricActiveColor     = "#7EC8E3"
	LyricTransitionColor = "#C9B1D4"
	LyricInactiveColor   = "#6B6B6B"
	LyricWhiteColor      = "#E8E8E8"

	// Playbar (ANSI color approximations matching typical terminal palettes)
	PlaybarModeColor         = "#FF55FF" // BrightMagenta
	PlaybarVolumeColor       = "#5555FF" // BrightBlue
	PlaybarPlayingColor      = "#FFFF55" // BrightYellow
	PlaybarPausedColor       = "#CCCC00" // Yellow
	PlaybarHeartLikedColor   = "#CC0000" // Red
	PlaybarHeartUnlikedColor = "#CCCCCC" // White (ANSI White = 7, not BrightWhite = 15)
	PlaybarArtistColor       = "#767676" // BrightBlack

	// Login / auth status colors (ANSI color approximations)
	LoginErrorColor   = "#FF0000" // BrightRed
	LoginSuccessColor = "#00FF00" // BrightGreen
	AuthStatusColor   = "#0000FF" // BrightBlue

	// Config table colors
	ConfigTableBorderColor     = "#585858" // ANSI 240
	ConfigTableSelectedFgColor = "#FFFF55" // ANSI 229
	ConfigTableSelectedBgColor = "#D70000" // ANSI 160

	// Context menu defaults
	ContextMenuBgDefault     = "#383838"
	ContextMenuBorderDefault = "#5C5C5C"

	// Spectrum vertical blend background
	SpectrumVerticalBgDefault = "#000000"

	// Desktop lyrics default background
	DesktopLyricsBgDefault = "#000000"
)

// ResolvedAppStyles mirrors AppCustomStyles with lipgloss.Style fields,
// matching what foxful-cli's StyleSet.Custom map contains after resolution.
// Use style.CustomStyles[ResolvedAppStyles](ss) to obtain an instance.
type ResolvedAppStyles struct {
	LyricActive           lipgloss.Style
	LyricTransition       lipgloss.Style
	LyricInactive         lipgloss.Style
	LyricHighlight        lipgloss.Style
	PlaybarMode           lipgloss.Style
	PlaybarVolume         lipgloss.Style
	PlaybarPlaying        lipgloss.Style
	PlaybarPaused         lipgloss.Style
	PlaybarHeartLiked     lipgloss.Style
	PlaybarHeartUnliked   lipgloss.Style
	PlaybarArtist         lipgloss.Style
	PlaybarSong           lipgloss.Style
	PlaybarTime           lipgloss.Style
	PlaybarHover          lipgloss.Style
	StatusBarLogo         lipgloss.Style
	PlaybarProgressStart  lipgloss.Style
	PlaybarProgressEnd    lipgloss.Style
	LoginError            lipgloss.Style
	LoginSuccess          lipgloss.Style
	AuthStatus            lipgloss.Style
	ConfigTableBorder     lipgloss.Style
	ConfigTableSelectedFg lipgloss.Style
	ConfigTableSelectedBg lipgloss.Style
}

// appColorsCache memoizes the reflection-based resolution of the current
// StyleSet. Resolving per render frame allocated tens of kilobytes and was a
// measurable share of GC pressure at animation frame rates.
var appColorsCache struct {
	mu     sync.RWMutex
	gen    uint64
	valid  bool
	styles ResolvedAppStyles
}

// GetCurrentAppColors returns the resolved custom app styles from the current foxful-cli StyleSet.
func GetCurrentAppColors() ResolvedAppStyles {
	gen := style.StyleGeneration()
	appColorsCache.mu.RLock()
	if appColorsCache.valid && appColorsCache.gen == gen {
		styles := appColorsCache.styles
		appColorsCache.mu.RUnlock()
		return styles
	}
	appColorsCache.mu.RUnlock()

	styles := style.CustomStyles[ResolvedAppStyles](style.CurrentStyleSet())
	if style.StyleGeneration() != gen {
		return styles
	}
	appColorsCache.mu.Lock()
	appColorsCache.styles, appColorsCache.gen, appColorsCache.valid = styles, gen, true
	appColorsCache.mu.Unlock()
	return styles
}

// IsUnsetColor reports whether c is nil or lipgloss' NoColor sentinel, meaning
// the style did not carry an explicit color.
func IsUnsetColor(c color.Color) bool {
	if c == nil {
		return true
	}
	_, unset := c.(lipgloss.NoColor)
	return unset
}

// SafeGetForeground extracts the foreground color from a lipgloss.Style,
// falling back to the provided default color string (ANSI name or hex).
func SafeGetForeground(s lipgloss.Style, defaultStr string) color.Color {
	if c := s.GetForeground(); !IsUnsetColor(c) {
		return c
	}
	return parseColor(defaultStr)
}

// SafeGetForegroundColor extracts the foreground color from a lipgloss.Style,
// falling back to the provided color.
func SafeGetForegroundColor(s lipgloss.Style, fallback color.Color) color.Color {
	if c := s.GetForeground(); !IsUnsetColor(c) {
		return c
	}
	return fallback
}

// SafeGetBackground extracts the background color from a lipgloss.Style,
// falling back to the provided default color string (ANSI name or hex).
func SafeGetBackground(s lipgloss.Style, defaultStr string) color.Color {
	if c := s.GetBackground(); !IsUnsetColor(c) {
		return c
	}
	return parseColor(defaultStr)
}

// ResolveBackground resolves the background color following the fallback chain
// the app relies on: the component's own configured background first, then the
// app-level AppBackground, and finally nil (transparent) when neither is set.
//
// Renderers that build ad-hoc foreground-only styles MUST paint their text
// glyphs with this background; otherwise the glyph cells stay transparent and
// reveal whatever is drawn beneath the TUI (e.g. the cover image).
func ResolveBackground(componentBg color.Color) color.Color {
	if componentBg != nil {
		return componentBg
	}
	if c := style.CurrentStyleSet().AppBackground.GetBackground(); !IsUnsetColor(c) {
		return c
	}
	return nil
}

// AppBackgroundColor returns the resolved app-level background color, or nil
// when the current theme leaves it transparent.
func AppBackgroundColor() color.Color {
	return style.CurrentStyleSet().AppBackground.GetBackground()
}

// GetCurrentMarkdownTheme returns the configured markdown theme name for the current brightness.
func GetCurrentMarkdownTheme(darkBackground bool) string {
	registry := CurrentThemeRegistry()
	tf, ok := registry.ActiveThemeOrDefault("")
	if !ok {
		if darkBackground {
			return MarkdownDarkDefault
		}
		return MarkdownLightDefault
	}
	var cfg MarkdownConfig
	if darkBackground {
		cfg = tf.Dark.Markdown
	} else {
		cfg = tf.Light.Markdown
	}

	name := cfg.Dark
	if !darkBackground {
		name = cfg.Light
	}
	if name == "" {
		if darkBackground {
			return MarkdownDarkDefault
		}
		return MarkdownLightDefault
	}
	return name
}

// Markdown theme defaults
const (
	MarkdownDarkDefault  = "dark"
	MarkdownLightDefault = "light"
)
