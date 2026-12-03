package configs

import (
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/anhoder/foxful-cli/model"
	"github.com/anhoder/foxful-cli/style"
	"github.com/anhoder/foxful-cli/util"

	"github.com/anhoder/foxful-cli/symbol"
	"github.com/go-musicfox/go-musicfox/internal/types"
)

// Config 是所有应用配置的根结构体
type Config struct {
	Startup     StartupConfig     `koanf:"startup"`
	Main        MainConfig        `koanf:"main"`
	Theme       ThemeConfig       `koanf:"theme"`
	Storage     StorageConfig     `koanf:"storage"`
	Player      PlayerConfig      `koanf:"player"`
	Autoplay    AutoplayConfig    `koanf:"autoplay"`
	UNM         UNMConfig         `koanf:"unm"`
	Reporter    ReporterConfig    `koanf:"reporter"`
	ExternalAPI ExternalAPIConfig `koanf:"externalApi"`
	Keybindings KeybindingsConfig `koanf:"keybindings"`
	Share       map[string]string `koanf:"share"`
}

func (cfg *Config) FillToModelOpts(opts *model.Options) {
	symbol.SetPreset(cfg.Theme.SymbolPreset)
	util.PrimaryColor = cfg.Theme.PrimaryColor
	primary := util.GetPrimaryColor()
	registry := CurrentThemeRegistry()
	opts.DarkTheme, opts.LightTheme = cfg.Theme.modelThemesFromFiles(registry, primary)
	registry.SelectTheme(cfg.Theme.ActiveTheme, true)

	if cfg.Theme.AccessibleMode {
		style.SetAccessibleMode(true)
	}
	if style.AccessibleMode() {
		dark, light := opts.DarkTheme, opts.LightTheme
		opts.DarkTheme = style.HighContrastDarkTheme()
		opts.LightTheme = style.HighContrastLightTheme()
		opts.DarkTheme.Primary = primary
		opts.LightTheme.Primary = primary
		opts.DarkTheme.Symbols = dark.Symbols
		opts.LightTheme.Symbols = light.Symbols
		opts.DarkTheme.StatusBarTimeSepLeftOverride = dark.StatusBarTimeSepLeftOverride
		opts.DarkTheme.StatusBarBreadcrumbSepRightOverride = dark.StatusBarBreadcrumbSepRightOverride
		opts.DarkTheme.MenuSelectedSepLeftOverride = dark.MenuSelectedSepLeftOverride
		opts.DarkTheme.MenuSelectedSepRightOverride = dark.MenuSelectedSepRightOverride
		opts.LightTheme.StatusBarTimeSepLeftOverride = light.StatusBarTimeSepLeftOverride
		opts.LightTheme.StatusBarBreadcrumbSepRightOverride = light.StatusBarBreadcrumbSepRightOverride
		opts.LightTheme.MenuSelectedSepLeftOverride = light.MenuSelectedSepLeftOverride
		opts.LightTheme.MenuSelectedSepRightOverride = light.MenuSelectedSepRightOverride
	}

	// Publish only the selected theme before startup and component defaults read symbols.
	style.SetStyleSet(style.NewStyleSet(opts.DarkTheme))
	opts.StartupOptions = cfg.Startup.ToModel()
	opts.ProgressOptions = cfg.Theme.Progress.ToModel()

	opts.AppName = types.AppName
	opts.WhetherDisplayTitle = cfg.Theme.ShowTitle
	opts.LoadingText = cfg.Theme.LoadingText
	if opts.LoadingText == "" {
		opts.LoadingText = "[加载中" + symbol.Get(symbol.Ellipsis) + "]"
	}
	opts.PrimaryColor = cfg.Theme.PrimaryColor

	opts.DualColumn = cfg.Theme.DoubleColumn
	opts.MaxMenuStartRow = cfg.Theme.MaxTitleStartRow
	opts.AltScreen = cfg.Main.AltScreen

	// 状态栏
	if cfg.Theme.StatusBar {
		opts.StatusBar = &model.DefaultStatusBar{}
	}
	if strings.EqualFold(cfg.Theme.StatusBarPosition, "bottom") {
		opts.StatusBarPosition = model.StatusBarBottom
	} else {
		opts.StatusBarPosition = model.StatusBarTop
	}

	// Toast 通知超时
	if cfg.Main.Notification.InAppTimeout > 0 {
		opts.NotificationOptions.DefaultTimeout = time.Duration(cfg.Main.Notification.InAppTimeout) * time.Second
	}

	// 鼠标事件
	opts.MouseMode = tea.MouseModeAllMotion
	if !cfg.Main.EnableMouseEvent {
		opts.MouseMode = tea.MouseModeNone
	}
}
