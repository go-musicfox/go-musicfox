package ui

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/anhoder/foxful-cli/model"
	"github.com/anhoder/foxful-cli/style"
	"github.com/buger/jsonparser"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/go-musicfox/netease-music/service"
	neteaseutil "github.com/go-musicfox/netease-music/util"
	cookiejar "github.com/juju/persistent-cookiejar"
	"github.com/pkg/errors"

	"github.com/go-musicfox/go-musicfox/internal/automator"
	"github.com/go-musicfox/go-musicfox/internal/composer"
	"github.com/go-musicfox/go-musicfox/internal/configs"
	"github.com/go-musicfox/go-musicfox/internal/desktop_lyrics"
	"github.com/go-musicfox/go-musicfox/internal/lastfm"
	"github.com/go-musicfox/go-musicfox/internal/lyric"
	"github.com/go-musicfox/go-musicfox/internal/rss"
	"github.com/go-musicfox/go-musicfox/internal/storage"
	"github.com/go-musicfox/go-musicfox/internal/structs"
	"github.com/go-musicfox/go-musicfox/internal/symbol"
	togetherpkg "github.com/go-musicfox/go-musicfox/internal/together"
	"github.com/go-musicfox/go-musicfox/internal/track"
	"github.com/go-musicfox/go-musicfox/internal/types"
	playbackpage "github.com/go-musicfox/go-musicfox/internal/ui/playback"
	apputils "github.com/go-musicfox/go-musicfox/utils/app"
	"github.com/go-musicfox/go-musicfox/utils/errorx"
	"github.com/go-musicfox/go-musicfox/utils/filex"
	"github.com/go-musicfox/go-musicfox/utils/likelist"
	"github.com/go-musicfox/go-musicfox/utils/notify"
	"github.com/go-musicfox/go-musicfox/utils/slogx"
	"github.com/go-musicfox/go-musicfox/utils/version"
)

var appCookieJar *cookiejar.Jar

type Netease struct {
	user   *structs.User
	lastfm *lastfm.Client

	*model.App
	program *tea.Program
	login   *LoginPage
	search  *SearchPage

	lyricService *lyric.Service

	lyricRenderer       *LyricRenderer
	songInfoRenderer    *SongInfoRenderer
	progressRenderer    *ProgressRenderer
	coverRenderer       *CoverRenderer
	spectrumRenderer    *SpectrumRenderer
	spectrogramRenderer *SpectrogramRenderer

	player       *Player
	together     *togetherpkg.Manager
	match        *togetherMatch
	shareSvc     *composer.ShareService
	trackManager *track.Manager
	rssClient    *rss.Client

	playbarHoveredElement PlaybarElement
	chapterProgress       chapterProgressCache

	windowTitle                           *windowTitleController
	playbackIdle                          playbackIdleState
	terminalCellWidth, terminalCellHeight int

	// Theme switch notification: update in-place when visible, recreate when expired.
	themeNotifID    model.NotificationID
	themeNotifTimer *time.Timer

	desktopLyrics desktop_lyrics.Controller
	closeOnce     sync.Once
}

func NewNetease(app *model.App) *Netease {
	n := new(Netease)
	n.lastfm = lastfm.NewClient()

	quality := configs.AppConfig.Player.SongLevel
	maxSizeMB := configs.AppConfig.Storage.Cache.Limit
	nameGen := composer.NewFileNameGenerator()
	_ = nameGen.RegisterSongTemplate(configs.AppConfig.Storage.FileNameTpl)
	_ = nameGen.RegisterLyricTemplate(configs.AppConfig.Storage.FileNameTpl)
	n.rssClient = rss.NewClient()
	n.trackManager = track.NewManager(
		track.WithNameGenerator(nameGen),
		track.WithCacher(track.NewCacher(maxSizeMB)),
		track.WithSongQuality(quality),
		track.WithRSSClient(n.rssClient))

	showTranslation := configs.AppConfig.Main.Lyric.ShowTranslation
	offset := time.Duration(configs.AppConfig.Main.Lyric.Offset) * time.Millisecond
	showLyric := configs.AppConfig.Main.Lyric.Show
	skipParseErr := configs.AppConfig.Main.Lyric.SkipParseErr

	n.lyricService = lyric.NewService(n.trackManager, showTranslation, offset, skipParseErr)
	n.lyricService.EnableYRC(true) // Enable word-by-word lyrics

	// Initialize desktop lyrics
	n.desktopLyrics = desktop_lyrics.NewController(configs.AppConfig.Main.Lyric.DesktopLyrics)

	n.player = NewPlayer(n, n.lyricService)
	n.together = togetherpkg.New(n.player)

	n.lyricRenderer = NewLyricRenderer(n, n.lyricService, showLyric)
	n.songInfoRenderer = NewSongInfoRenderer(n, n.player)
	n.progressRenderer = NewProgressRenderer(n, n.player)
	n.coverRenderer = NewCoverRenderer(n, n.player)
	n.spectrumRenderer = NewSpectrumRenderer(n.player)
	n.spectrogramRenderer = NewSpectrogramRenderer(n.player)

	n.login = NewLoginPage(n)
	n.search = NewSearchPage(n)
	n.App = app

	n.shareSvc = composer.NewShareService()
	_ = n.shareSvc.RegisterTemplates(configs.AppConfig.Share)
	n.windowTitle = newWindowTitleController(n)

	return n
}

// ProgramOption captures the program before Init starts any background work.
func (n *Netease) ProgramOption() tea.ProgramOption {
	return func(p *tea.Program) {
		n.program = p
		if n.together != nil {
			n.together.SetChatNotifier(func() { go p.Send(roomChatChanged{}) })
		}
	}
}

// Run starts the TUI and restores the terminal window title when it exits.
func (n *Netease) Run() error {
	defer n.playbackIdle.stopTimer()
	err := n.App.Run()
	n.windowTitle.close()
	return err
}

func (n *Netease) Components() []model.Component {
	var components []model.Component
	if n.spectrumRenderer.IsEnabled() {
		components = append(components, n.spectrumRenderer)
	}
	if n.spectrogramRenderer.IsEnabled() {
		components = append(components, n.spectrogramRenderer)
	}
	components = append(components, n.lyricRenderer)
	components = append(components, n.songInfoRenderer, n.progressRenderer)
	// CoverRenderer uses absolute positioning and returns 0 lines, so it must
	// be rendered last to overlay the normal layout.
	if n.coverRenderer.IsEnabled() {
		components = append(components, n.coverRenderer)
	}
	return components
}

func (n *Netease) SpectrumLines(main *model.Main) int {
	windowHeight := n.EffectiveWindowHeight()
	menuBottomRow := main.MenuBottomRow()
	if n.spectrumRenderer != nil && n.spectrumRenderer.IsEnabled() {
		return n.spectrumRenderer.LineCount(windowHeight, menuBottomRow)
	}
	if n.spectrogramRenderer != nil && n.spectrogramRenderer.IsEnabled() {
		return n.spectrogramRenderer.LineCount(windowHeight, menuBottomRow)
	}
	return 0
}

// DynamicMenuBottomHeight returns the rows reserved below the menu. Menu rows
// come first: lyrics (and spectrum) are reserved only when a full default page
// of 10 entries still fits, so short terminals shrink or hide the lyric area
// instead of the menu. windowWidth/windowHeight <= 0 return the pre-resize
// estimate with every enabled component reserved.
func (n *Netease) DynamicMenuBottomHeight(windowWidth, windowHeight int) int {
	lyricRows := 0
	if n.lyricRenderer != nil && n.lyricRenderer.isVisible {
		lyricRows = DynamicMenuLyricLines
	}
	spectrumRows := 0
	if n.spectrumOrSpectrogramEnabled() {
		spectrumRows = DynamicMenuSpectrumLines
	}

	if windowHeight <= 0 {
		return DynamicMenuOverhead + DynamicMenuBottomLines + lyricRows + spectrumRows
	}

	compact := windowHeight <= SmallScreenHeaderMaxRows
	cols := 1
	var opts *model.Options
	if n.App != nil {
		opts = n.Options()
		if opts != nil && opts.DualColumn && windowWidth >= 75 {
			cols = 2
		}
	}

	// Mirror the framework's menu start row for the fit check.
	start := windowHeight / 3
	if compact {
		start = min(start, SmallScreenMenuStartRow)
	}
	if start > 1 && opts != nil && opts.StatusBar != nil && opts.StatusBarPosition == model.StatusBarTop {
		start--
	}

	// Tight playbar reservation (song info + progress + one gutter); the
	// search/gap overhead is dropped so it does not compete with menu rows.
	base := SongInfoLines + ProgressBarLines + 1
	menuLinesNeed := (10 + cols - 1) / cols

	if compact {
		lyricRows = CompactLyricLines + 1
	}

	bottom := base
	if lyricRows > 0 && windowHeight-start-bottom-lyricRows >= menuLinesNeed {
		bottom += lyricRows
	}
	if spectrumRows > 0 && !compact && windowHeight-start-bottom-spectrumRows >= menuLinesNeed {
		bottom += spectrumRows
	}

	// Never reserve so much that the menu drops below its minimum row count.
	maxBottom := windowHeight - start - DynamicMenuMinMenuRows
	if maxBottom < base {
		maxBottom = base
	}
	return min(bottom, maxBottom)
}

func (n *Netease) spectrumOrSpectrogramEnabled() bool {
	return (n.spectrumRenderer != nil && n.spectrumRenderer.IsEnabled()) ||
		(n.spectrogramRenderer != nil && n.spectrogramRenderer.IsEnabled())
}

// SyncDynamicMenuBottomHeight recomputes the reserved bottom rows after a
// terminal resize so short screens hand rows back to the menu.
func (n *Netease) SyncDynamicMenuBottomHeight(windowWidth, windowHeight int) {
	opts := n.Options()
	if opts == nil || !opts.DynamicRowCount {
		return
	}
	opts.BottomHeight = n.DynamicMenuBottomHeight(windowWidth, windowHeight)
}

// SyncLayoutForWindow adapts layout options to the current terminal height:
// the dynamic bottom reserve, and a compact header on small screens (one blank
// line above the menu title instead of the default h/3 spacing).
func (n *Netease) SyncLayoutForWindow(windowWidth, windowHeight int) {
	n.SyncDynamicMenuBottomHeight(windowWidth, windowHeight)

	opts := n.Options()
	if opts == nil || windowHeight <= 0 {
		return
	}
	if windowHeight <= SmallScreenHeaderMaxRows {
		opts.MaxMenuStartRow = SmallScreenMenuStartRow
		return
	}
	if configs.AppConfig != nil {
		opts.MaxMenuStartRow = configs.AppConfig.Theme.MaxTitleStartRow
	}
}

// EffectiveWindowHeight returns the available content height, excluding the
// status bar if present. Components should use this instead of WindowHeight()
// for bottom-anchored layout to avoid overlapping the status bar.
func (n *Netease) EffectiveWindowHeight() int {
	return n.MustMain().EffectiveWindowHeight(n.App)
}

// ToLoginPage 需要登录的处理
func (n *Netease) ToLoginPage(callback func() model.Page) (model.Page, tea.Cmd) {
	n.login.AfterLogin = callback
	n.coverRenderer.ClearDisplayed()
	return n.login, tickLogin(time.Nanosecond)
}

// ToSearchPage 搜索
func (n *Netease) ToSearchPage(searchType SearchType) (model.Page, tea.Cmd) {
	n.search.searchType = searchType
	n.coverRenderer.ClearDisplayed()
	return n.search, tickSearch(time.Nanosecond)
}

func (n *Netease) InitHook(_ *model.App) {
	config := configs.AppConfig
	dataDir := apputils.DataDir()

	// 注册 TUI 内 toast 回调（此时 App.Run 已启动，program 就绪）
	n.registerToastHook()

	n.windowTitle.start()

	// 全局文件Jar
	cookiePath := filepath.Join(dataDir, "cookie")
	jar, err := cookiejar.New(&cookiejar.Options{
		Filename: cookiePath,
	})
	if err != nil {
		slog.Warn("检测到旧版或损坏的 Cookie 文件，准备备份并重置", slogx.Error(err))

		// 备份旧文件
		timestamp := time.Now().Format("20060102-150405")
		backupPath := fmt.Sprintf("%s.bak.%s", cookiePath, timestamp)

		if renameErr := os.Rename(cookiePath, backupPath); renameErr != nil && !os.IsNotExist(renameErr) {
			slog.Error("无法备份损坏的 Cookie 文件", slogx.Error(renameErr))
			n.user = nil
		} else {
			slog.Info("已将损坏的 Cookie 文件备份", "backup_path", backupPath)
		}

		// 重新初始化
		jar, err = cookiejar.New(&cookiejar.Options{
			Filename: cookiePath,
		})
		if err != nil {
			slog.Error("无法创建持久化 Cookie Jar，将降级为临时会话，重启后将丢失登录状态", slogx.Error(err))
			// 降级为内存模式
			memJar, _ := cookiejar.New(nil)
			jar = memJar

			n.user = nil
		} else {
			slog.Info("Cookie 文件已重置，请重新登陆")
		}
	}

	appCookieJar = jar
	neteaseutil.SetGlobalCookieJar(appCookieJar)

	// 获取用户信息
	errorx.Go(func() {
		table := storage.NewTable()

		// PUA glyphs have no terminal-side coverage query; ask the user once.
		if config.Theme.SymbolPreset == symbol.NerdFont {
			n.maybeNotifyNerdFontHint(table, config.Startup.ToModel().LoadingDuration)
		}

		// 获取用户信息
		if jsonStr, err := table.GetByKVModel(storage.User{}); err == nil {
			if user, err := structs.NewUserFromLocalJson(jsonStr); err == nil {
				n.user = &user
			}
		}

		cookieStr := os.Getenv("MUSICFOX_COOKIE")
		if cookieStr == "" {
			cookieStr = config.Main.Account.NeteaseCookie
		}
		if n.user == nil && cookieStr != "" {
			// 使用cookie登录

			err := apputils.ParseCookieFromStr(cookieStr, appCookieJar)
			if err != nil {
				slog.Error("网易云 cookies 格式错误", "error", err)
			} else {
				neteaseutil.SetGlobalCookieJar(appCookieJar)
				newJar, err := apputils.RefreshCookieJar()
				if err != nil {
					slog.Error("使用配置项的cookie登录/刷新失败，将以游客模式启动", slogx.Error(err))
					n.user = nil
				} else {
					appCookieJar = newJar
					neteaseutil.SetGlobalCookieJar(appCookieJar)

					// 先保存 cookie，确保 token 刷新成功后 cookie 被持久化
					// 即使后续 LoginCallback 失败，cookie 也已保存
					if err := appCookieJar.Save(); err != nil {
						slog.Warn("持久化 Cookie 失败", slogx.Error(err))
					}

					if err := n.LoginCallback(); err != nil {
						slog.Warn("使用配置项的cookie获取用户信息失败", slogx.Error(err))
						n.user = nil
					}
				}
			}
		}

		if n.user != nil {
			newJar, err := apputils.RefreshCookieJar()
			if err != nil {
				slog.Error("Token 刷新失败，Cookie已彻底失效，降级为游客模式", slogx.Error(err))
				n.user = nil
				_ = table.DeleteByKVModel(storage.User{})
				_ = os.Remove(cookiePath)
			} else {
				appCookieJar = newJar
				neteaseutil.SetGlobalCookieJar(appCookieJar)
				slog.Info("Token 刷新成功~")

				// 先保存 cookie，确保 token 刷新成功后 cookie 被持久化
				// 即使后续 LoginCallback 失败，cookie 也已保存
				if err := appCookieJar.Save(); err != nil {
					slog.Warn("持久化 Cookie 失败", slogx.Error(err))
				}

				if err := n.LoginCallback(); err != nil {
					slog.Warn("触发登录回调失败", slogx.Error(err))
				}
			}
		}

		cloudUserID := int64(0)
		if n.user != nil {
			cloudUserID = n.user.UserId
		}
		n.trackManager.SetCloudUserID(cloudUserID)

		// 刷新界面用户名
		n.MustMain().RefreshMenuTitle()

		// 获取播放模式
		if jsonStr, err := table.GetByKVModel(storage.PlayMode{}); err == nil && len(jsonStr) > 0 {
			var playMode types.Mode
			if err = json.Unmarshal(jsonStr, &playMode); err == nil {
				n.player.SetMode(playMode)
			}
		}

		// 获取音量
		if jsonStr, err := table.GetByKVModel(storage.Volume{}); err == nil && len(jsonStr) > 0 {
			var volume int
			if err = json.Unmarshal(jsonStr, &volume); err == nil {
				v, ok := n.player.Player.(storage.VolumeStorable)
				if ok {
					v.SetVolume(volume)
				}
			}
		}

		// 加载播放列表状态
		if err := n.player.playlistManager.LoadState(); err != nil {
			// 如果加载失败，记录错误但不影响启动
			slog.Warn("Failed to load playlist state", slogx.Error(err))
		}
		// Sync the restored track to the system remote control so playback can
		// be controlled after a silent startup without playing in-app first.
		if n.player.CurSong().Id != 0 {
			n.player.SyncPlayingInfo()
		}
		n.Rerender(false)

		// 获取扩展信息
		{
			var (
				extInfo    storage.ExtInfo
				needUpdate = true
			)
			jsonStr, _ := table.GetByKVModel(extInfo)
			if len(jsonStr) != 0 {
				if err := json.Unmarshal(jsonStr, &extInfo); err == nil && version.CompareVersion(extInfo.StorageVersion, types.AppVersion, true) {
					needUpdate = false
				}
			}
			if needUpdate {
				// 删除旧notifier
				_ = os.RemoveAll(filepath.Join(dataDir, "musicfox-notifier.app"))

				// 删除旧logo
				_ = os.Remove(filepath.Join(dataDir, types.DefaultNotifyIcon))

				extInfo.StorageVersion = types.AppVersion
				_ = table.SetByKVModel(extInfo, extInfo)
			}
		}

		// 刷新like list
		if n.user != nil {
			likelist.RefreshLikeList(n.user.UserId)
			n.Rerender(false)
		}

		// 签到
		if config.Startup.SignIn {
			var lastSignIn int
			if jsonStr, err := table.GetByKVModel(storage.LastSignIn{}); err == nil && len(jsonStr) > 0 {
				_ = json.Unmarshal(jsonStr, &lastSignIn)
			}
			today, err := strconv.Atoi(time.Now().Format("20060102"))
			if n.user != nil && err == nil && lastSignIn != today {
				var notifyMsg string
				// 手机签到
				signInService := service.DailySigninService{}
				signInService.Type = "0"
				signInService.DailySignin()
				notifyMsg += "手机" + symbol.Get(symbol.SuccessBadge) + " "
				// PC签到
				signInService.Type = "1"
				signInService.DailySignin()
				notifyMsg += "PC" + symbol.Get(symbol.SuccessBadge) + " "
				// 云贝签到
				yunbeiService := service.YunbeiService{}
				result, err := yunbeiService.Sign()

				var yunbeiResult string
				if err != nil {
					slog.Error("云贝签到网络/接口错误", slogx.Error(err))
					yunbeiResult = "云贝:异常" + symbol.Get(symbol.ErrorBadge)
				} else if result.Code != 200 {
					slog.Warn("云贝签到返回非200", "code", result.Code, "msg", result.Message)
					yunbeiResult = "云贝:失败" + symbol.Get(symbol.ErrorBadge)
				} else {
					if result.Data.YunbeiNum > 0 {
						yunbeiResult = fmt.Sprintf("云贝:+%d%s", result.Data.YunbeiNum, symbol.Get(symbol.SuccessBadge))
						slog.Info("云贝签到成功", "数量", result.Data.YunbeiNum)
					} else {
						yunbeiResult = "云贝:无奖励" + symbol.Get(symbol.SuccessBadge)
					}
				}
				notifyMsg += yunbeiResult

				_ = table.SetByKVModel(storage.LastSignIn{}, today)
				notify.Notify(notify.NotifyContent{
					Title:   "自动签到完成",
					Text:    notifyMsg,
					Url:     types.AppGithubUrl,
					GroupId: types.GroupID,
					Level:   notify.ToastSuccess,
				})
			}
		}

		// 检查更新
		if config.Startup.CheckUpdate {
			if ok, newVersion := version.CheckUpdate(); ok {
				notify.Notify(newVersionNotifyContent(newVersion))
			}
		}

		// 自动播放
		if config.Autoplay.Enable {
			autoPlayer := automator.NewAutoPlayer(n.user, n.player, config.Autoplay)
			if err := autoPlayer.Start(); err != nil {
				slog.Error("自动播放失败", slogx.Error(err))
				notify.Notify(notify.NotifyContent{
					Title: "自动播放失败",
					Text:  err.Error(),
					Level: notify.ToastError,
				})
			}
		}

		// changelog: 首次启动新版本或 debug 模式 → 弹更新日志
		// 使用 AfterFunc 延迟弹窗，确保 startup 页完成、主页面已进入
		{
			slog.Debug("changelog: entering check",
				"debug", configs.AppConfig.Main.Debug,
				"appVersion", types.AppVersion,
				"app", n.App != nil,
			)
			jsonStr, _ := table.GetByKVModel(storage.ChangelogSeen{})
			var seen storage.ChangelogSeen
			if len(jsonStr) > 0 {
				_ = json.Unmarshal(jsonStr, &seen)
			}
			shouldShow := configs.AppConfig.Main.Debug || seen.Version == "" || version.CompareVersion(types.AppVersion, seen.Version, false)
			slog.Debug("changelog: shouldShow",
				"shouldShow", shouldShow,
				"debug", configs.AppConfig.Main.Debug,
				"seenVersion", seen.Version,
			)
			if shouldShow {
				if !configs.AppConfig.Main.Debug {
					if err := table.SetByKVModel(storage.ChangelogSeen{}, storage.ChangelogSeen{Version: types.AppVersion}); err != nil {
						slog.Error("changelog: failed to persist seen version", slogx.Error(err))
					} else {
						slog.Debug("changelog: persisted seen version", "version", types.AppVersion)
					}
				}
				time.AfterFunc(max(configs.AppConfig.Startup.ToModel().LoadingDuration, time.Second)-750*time.Millisecond, func() {
					n.program.Send(showChangelogMsg{})
				})
			}
		}
	})
}

func (n *Netease) CloseHook(_ *model.App) {
	n.closeOnce.Do(func() {
		n.windowTitle.cancelUpdates()
		if page, ok := n.CurPage().(*playbackpage.Page); ok {
			page.Close()
		}
		if n.together != nil {
			n.together.Close()
		}

		_ = n.player.Close()
		n.lastfm.Close()

		if n.desktopLyrics != nil {
			n.desktopLyrics.Close()
		}

		if n.coverRenderer != nil {
			n.coverRenderer.Close()
		}

		CloseGohookLogger()
	})
}

func (n *Netease) Player() *Player {
	return n.player
}

func (n *Netease) userID() int64 {
	if n.user == nil {
		return 0
	}
	return n.user.UserId
}

// DesktopLyrics returns the desktop lyrics controller.
func (n *Netease) DesktopLyrics() desktop_lyrics.Controller {
	return n.desktopLyrics
}

// GetDesktopLyricsLines returns the current lyrics lines for desktop display.
// Returns the current line, the next line (with word-level data when YRC is available),
// and the current index.
func (n *Netease) GetDesktopLyricsLines() (curLine, nextLine desktop_lyrics.LyricLine, currentIndex int) {
	if n.desktopLyrics == nil || n.lyricService == nil {
		return desktop_lyrics.LyricLine{}, desktop_lyrics.LyricLine{}, -1
	}

	state := n.lyricService.State()
	if !state.IsRunning {
		return desktop_lyrics.LyricLine{}, desktop_lyrics.LyricLine{}, -1
	}

	// Helper to build display text including translation
	buildText := func(content, translation string) string {
		if translation != "" {
			return content + "\n" + translation
		}
		return content
	}

	if state.YRCEnabled && len(state.YRCLines) > 0 {
		idx := state.YRCLineIndex
		if idx < 0 {
			idx = 0
		}
		if idx >= len(state.YRCLines) {
			idx = len(state.YRCLines) - 1
		}

		// Current line — with word data
		if idx < len(state.YRCLines) {
			line := state.YRCLines[idx]
			var sb strings.Builder
			words := make([]desktop_lyrics.LyricWord, len(line.Words))
			for i, w := range line.Words {
				sb.WriteString(w.Word)
				words[i] = desktop_lyrics.LyricWord{
					Word:      w.Word,
					StartTime: w.StartTime,
					EndTime:   w.EndTime,
				}
			}
			curLine = desktop_lyrics.LyricLine{Text: buildText(sb.String(), line.TranslatedLyric), Words: words}
		}

		// Next line
		nextIdx := idx + 1
		if nextIdx < len(state.YRCLines) {
			line := state.YRCLines[nextIdx]
			var sb strings.Builder
			nextWords := make([]desktop_lyrics.LyricWord, len(line.Words))
			for i, w := range line.Words {
				sb.WriteString(w.Word)
				nextWords[i] = desktop_lyrics.LyricWord{
					Word:      w.Word,
					StartTime: w.StartTime,
					EndTime:   w.EndTime,
				}
			}
			nextLine = desktop_lyrics.LyricLine{Text: buildText(sb.String(), line.TranslatedLyric), Words: nextWords}
		}

		return curLine, nextLine, idx

	} else if len(state.Fragments) > 0 {
		idx := state.CurrentIndex
		if idx < 0 {
			idx = 0
		}
		if idx >= len(state.Fragments) {
			idx = len(state.Fragments) - 1
		}

		// Current line — plain text (no word data for LRC)
		if idx < len(state.Fragments) {
			f := state.Fragments[idx]
			trans := ""
			if state.ShowTranslation {
				trans = state.TranslatedFragments[f.StartTimeMs]
			}
			curLine = desktop_lyrics.LyricLine{Text: buildText(f.Content, trans)}
		}

		// Next line
		if idx+1 < len(state.Fragments) {
			f := state.Fragments[idx+1]
			trans := ""
			if state.ShowTranslation {
				trans = state.TranslatedFragments[f.StartTimeMs]
			}
			nextLine = desktop_lyrics.LyricLine{Text: buildText(f.Content, trans)}
		}

		return curLine, nextLine, idx
	}

	return desktop_lyrics.LyricLine{}, desktop_lyrics.LyricLine{}, -1
}

// GetCoverWidth returns the cover image width in columns, or 0 if cover is disabled.
func (n *Netease) GetCoverWidth() int {
	if n.coverRenderer == nil {
		return 0
	}
	return n.coverRenderer.GetCoverWidth()
}

// GetCoverEndColumn returns the column where the cover ends, or 0 if cover is disabled.
func (n *Netease) GetCoverEndColumn() int {
	if n.coverRenderer == nil {
		return 0
	}
	return n.coverRenderer.GetCoverEndColumn()
}

// GetLyricPosition returns the current lyric display position.
// Returns (startRow, lineCount). If lyrics are not visible, returns (0, 0).
func (n *Netease) GetLyricPosition() (startRow int, lineCount int) {
	if n.lyricRenderer == nil {
		return 0, 0
	}
	return n.lyricRenderer.GetLyricPosition()
}

func (n *Netease) LoginCallback() error {
	code, resp := (&service.UserAccountService{}).AccountInfo()
	if code != 200 {
		return errors.Errorf("accountInfo code: %f, resp: %s", code, string(resp))
	}

	user, err := structs.NewUserFromJsonForLogin(resp)
	if err != nil {
		return errors.WithMessagef(err, "parse user err, code: %f, resp: %s", code, string(resp))
	}
	if n.together != nil && n.userID() != 0 && n.userID() != user.UserId {
		n.together.Close()
	}
	n.user = &user
	n.trackManager.SetCloudUserID(user.UserId)

	// 获取我喜欢的歌单
	userPlaylists := service.UserPlaylistService{
		Uid:    strconv.FormatInt(n.user.UserId, 10),
		Limit:  strconv.Itoa(1),
		Offset: strconv.Itoa(0),
	}
	_, response := userPlaylists.UserPlaylist()
	n.user.MyLikePlaylistID, err = jsonparser.GetInt(response, "playlist", "[0]", "id")
	if err != nil {
		slog.Warn("获取歌单ID失败", slogx.Error(err), slog.String("response", string(response)))
	}

	// 写入本地数据库
	table := storage.NewTable()
	_ = table.SetByKVModel(storage.User{}, user)

	// 持久化存储
	if err := appCookieJar.Save(); err != nil {
		slog.Error("登录成功，但持久化 cookie 到文件失败", slogx.Error(err))
	} else {
		slog.Info("登录成功，会话Cookie成功保存")
	}

	// 更新like list
	go likelist.RefreshLikeList(user.UserId)

	return nil
}

type showChangelogMsg struct{}

// showChangelogPopup reads the embedded CHANGELOG.md and displays it as a markdown popup.
func showChangelogPopup(app *model.App) {
	data, err := filex.ReadFileFromEmbed("embed/changelog.md")
	if err != nil {
		slog.Error("changelog load failure", slogx.Error(err))
		return
	}

	popupWidth, maxHeight := responsivePopupSize(app.WindowWidth(), app.WindowHeight())

	popup, err := model.NewMarkdownPopup(model.MarkdownPopupSpec{
		Title:           types.AppVersion + " 更新日志",
		MarkdownContent: string(data),
		MaxWidth:        popupWidth,
		MaxHeight:       maxHeight,
		ResizeFunc:      responsivePopupSize,
		Anchor:          model.AnchorCenter,
		DisableResize:   false,
		CloseKeys:       []string{"esc", "q"},
	})
	if err != nil {
		slog.Error("changelog popup creation failure", slogx.Error(err))
		return
	}
	app.ShowPopup(popup)
	// Trigger a rerender so the popup appears immediately without waiting for a keypress
	app.Rerender(true)
}

// Update intercepts system background-change messages to rebuild the StyleSet
// from go-musicfox's ThemeRegistry with the correct dark/light variant.
// Foxful-cli's built-in onBackgroundChanged handles SetDarkBackground and popup
// cache invalidation; we override the StyleSet afterwards to use our theme files.
func (n *Netease) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg.(type) {
	case tea.BackgroundColorMsg, uv.LightColorSchemeEvent, uv.DarkColorSchemeEvent:
		registry := configs.CurrentThemeRegistry()
		syncActiveThemePair(n.App, registry)
		// Let foxful-cli process the message first (SetDarkBackground, popup cache, etc.)
		_, cmd := n.App.Update(msg)
		// Rebuild StyleSet from our ThemeRegistry with correct dark/light variant
		isDark := style.HasDarkBackground()
		ss := registry.CurrentStyleSet(isDark)
		if ss != nil {
			style.SetStyleSet(*ss)
			n.SetStyleSet(*ss)
		}
		n.notifyThemeSwitch(n.App, "外观模式已切换", configs.CurrentThemeRegistry().CurrentName(isDark))
		return n, tea.Sequence(cmd, n.RerenderCmd(true))
	default:
		_, cmd := n.App.Update(msg)
		return n, cmd
	}
}

func syncActiveThemePair(app *model.App, registry *configs.ThemeRegistry) {
	dark, light, ok := registry.CurrentThemePair()
	if ok {
		app.SetThemePair(dark, light)
	}
}

// notifyThemeSwitch shows or updates a theme switch notification.
// If a previous notification is still visible, updates it in place.
// If it has expired, creates a new one.
func (n *Netease) notifyThemeSwitch(app *model.App, title, name string) {
	const timeout = 4 * time.Second
	spec := model.NotificationSpec{
		Level:   model.NotificationInfo,
		Title:   title,
		Message: name,
		Timeout: timeout,
	}
	if n.themeNotifID == 0 {
		n.themeNotifID = app.Notify(spec)
	} else {
		app.UpdateNotification(n.themeNotifID, spec)
	}
	if n.themeNotifTimer != nil {
		n.themeNotifTimer.Stop()
	}
	n.themeNotifTimer = time.AfterFunc(timeout, func() {
		n.themeNotifID = 0
	})
}
