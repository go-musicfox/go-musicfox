package commands

import (
	"log/slog"
	"net/http"
	_ "net/http/pprof"
	"strconv"

	tea "charm.land/bubbletea/v2"
	"github.com/anhoder/foxful-cli/model"
	"github.com/gookit/gcli/v2"
	"github.com/mattn/go-runewidth"

	"github.com/go-musicfox/go-musicfox/internal/configs"
	"github.com/go-musicfox/go-musicfox/internal/storage"
	"github.com/go-musicfox/go-musicfox/internal/types"
	"github.com/go-musicfox/go-musicfox/internal/ui"
	"github.com/go-musicfox/go-musicfox/utils/errorx"
	"github.com/go-musicfox/go-musicfox/utils/slogx"
	neteaseutil "github.com/go-musicfox/netease-music/util"
)

func NewPlayerCommand() *gcli.Command {
	cmd := &gcli.Command{
		Name:   "netease",
		UseFor: "Command line player for Netease Cloud Music",
		Func:   runPlayer,
	}
	return cmd
}

func runPlayer(_ *gcli.Command, _ []string) error {
	if GlobalOptions.PProfMode {
		errorx.Go(func() {
			panic(http.ListenAndServe(":"+strconv.Itoa(configs.AppConfig.Main.Pprof.Port), nil))
		}, true)
	}

	// Sync CLI --debug flag to AppConfig so it's visible to all packages.
	// Must be done here (inside runPlayer) because gcli parses flags during
	// app.Run(), which happens after cmd/musicfox.go's init-time sync attempt.
	if GlobalOptions.DebugMode {
		configs.AppConfig.Main.Debug = true
	}

	if GlobalOptions.DebugMode || configs.AppConfig.Main.Debug {
		slogx.LevelVar().Set(slog.LevelDebug)
	}

	http.DefaultClient.Timeout = types.AppHttpTimeout
	neteaseutil.HTTPClientTimeout = types.AppHttpTimeout
	runewidth.DefaultCondition.EastAsianWidth = false

	opts := model.DefaultOptions()
	configs.AppConfig.FillToModelOpts(opts)

	model.Submit = types.SubmitText
	model.SearchPlaceholder = types.SearchPlaceholder
	model.SearchResult = types.SearchResult
	ui.SetupI18n(configs.AppConfig.Main.Locale)

	// DBManager 初始化
	storage.DBManager = new(storage.LocalDBManager)

	var (
		netease      = ui.NewNetease(model.NewApp(opts))
		eventHandler = ui.NewEventHandler(netease)
	)
	eventHandler.RegisterGlobalHotkeys(opts)
	netease.With(
		model.WithHook(netease.InitHook, netease.CloseHook),
		model.WithMainMenu(ui.NewMainMenu(netease), &model.MenuItem{Title: "网易云音乐"}),
		func(options *model.Options) {
			options.TeaOptions = []tea.ProgramOption{
				tea.WithHardTabs(false),
				netease.WindowTitleProgramOption(),
			}
			options.LocalSearchMenu = ui.NewLocalSearchMenu(netease)
			options.Components = append(options.Components, netease.Components()...)
			options.KBControllers = append(options.KBControllers, eventHandler)
			options.MouseControllers = append(options.MouseControllers, eventHandler)
			options.Ticker = netease.Player().RenderTicker()
			options.DynamicRowCount = configs.AppConfig.Theme.DynamicMenuRows
			options.CenterEverything = configs.AppConfig.Theme.CenterEverything
			// 每次窗口尺寸变化后按实际启用组件重算底部预留，并在小屏把
			// 头部留白收窄到一行；在页面收到 resize 之前生效。
			options.WindowResizeHook = func(width, height int) {
				netease.SyncLayoutForWindow(width, height)
			}

			// 右键上下文操作：改为全屏操作列表页（终端习惯），不再弹浮窗。
			options.ContextMenuOpener = func(items []model.ContextMenuItem, exec func(model.ContextMenuItem) tea.Cmd) bool {
				slog.Info("context opener invoked", "items", len(items))
				back := netease.App.CurPage()
				page := ui.NewContextActionsPage(items, exec, back)
				netease.App.SetPage(page)
				return true
			}

			// 命令行激活时，App 级快捷键（q/ctrl+c/切换主题）必须让位给输入。
			options.InputCapture = func(tea.KeyMsg) bool {
				return netease.CommandActive()
			}

			// 状态栏 = 右上角固定信息区：默认时钟，有瞬时消息时显示消息。
			if options.StatusBar != nil {
				options.StatusBar = netease.NotifyStatusBar()
			}

			if options.DynamicRowCount {
				// 按实际启用的组件预估底部预留行数；首次 resize 后由
				// WindowResizeHook 重新计算并在小屏收窄。
				options.BottomHeight = netease.DynamicMenuBottomHeight(0, 0)
			} else {
				// Fixed menu mode: always reserve the playbar so a short terminal
				// drops menu rows instead of clipping song info/progress. Lyrics
				// and spectrum consume whatever rows remain.
				options.BottomHeight = ui.FixedTopBottomRows
			}
		},
	)
	defer netease.CloseHook(netease.App)

	return netease.Run()
}
