package ui

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/anhoder/foxful-cli/model"
	"github.com/anhoder/foxful-cli/style"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/go-musicfox/go-musicfox/internal/configs"
	"github.com/go-musicfox/go-musicfox/internal/keybindings"
	"github.com/go-musicfox/go-musicfox/internal/lyric"
	"github.com/go-musicfox/go-musicfox/internal/player"
	"github.com/go-musicfox/go-musicfox/internal/playlist"
	"github.com/go-musicfox/go-musicfox/internal/remote_control"
	"github.com/go-musicfox/go-musicfox/internal/reporter"
	"github.com/go-musicfox/go-musicfox/internal/storage"
	"github.com/go-musicfox/go-musicfox/internal/structs"
	"github.com/go-musicfox/go-musicfox/internal/symbol"
	"github.com/go-musicfox/go-musicfox/internal/track"
	"github.com/go-musicfox/go-musicfox/internal/types"
	"github.com/go-musicfox/go-musicfox/internal/ui/kitty"
	playbackpage "github.com/go-musicfox/go-musicfox/internal/ui/playback"
	apputils "github.com/go-musicfox/go-musicfox/utils/app"
)

type playbackHostFixture struct {
	*playbackpage.Page
	app         *model.App
	netease     *Netease
	state       *playbackPageTestState
	cover       *CoverRenderer
	spectrum    *SpectrumRenderer
	spectrogram *SpectrogramRenderer
	visualizer  *playbackVisualizer
	lyrics      *lyric.Service
	fetcher     *playbackHostLyricFetcher
}
type playbackHostLyricFetcher struct{ data structs.LRCData }

func (f *playbackHostLyricFetcher) GetLyric(context.Context, structs.Song) (structs.LRCData, error) {
	return f.data, nil
}
func (f *playbackHostFixture) mount() {
	var cover playbackpage.Cover
	if f.cover != nil {
		cover = playbackCover{f.cover}
	}
	f.Page = playbackpage.New(playbackpage.Dependencies{
		State: f.state, Lyrics: f.lyrics, Spectrum: f.spectrum.provider, Cover: cover, Visualizer: f.visualizer,
		RenderLyrics: func(count int, ms int64) ([]string, []time.Duration) {
			r := &LyricRenderer{lyricService: f.lyrics, lyricLines: count, lyrics: make([]string, count), currentTimeMs: ms}
			state := f.lyrics.State()
			center := (count - 1) / 2
			if state.YRCEnabled && len(state.YRCLines) > 0 {
				state.YRCLineIndex = max(0, state.YRCLineIndex)
				r.prepareYRCLines(state, center)
			} else if state.IsRunning && len(state.Fragments) > 0 {
				state.CurrentIndex = max(0, state.CurrentIndex)
				r.renderLRCWithMode(state, center, ms)
			} else {
				r.lyrics[center] = style.CurrentStyleSet().Muted.Render("暂无歌词")
			}
			return r.lyrics, nil
		},
		Control: func(keybindings.OperateType) {}, PlaybackLocked: func() bool { return false }, OnCollapse: func() {},
		CellSize:    func() (int, int) { return f.netease.terminalCellWidth, f.netease.terminalCellHeight },
		SetCellSize: func(w, h int) { f.netease.terminalCellWidth, f.netease.terminalCellHeight = w, h },
		WindowSize:  func() (int, int) { return f.app.WindowWidth(), f.app.WindowHeight() },
	}, f.app.MustMain())
}
func (f *playbackHostFixture) spectrumLines(width, height int) []string {
	frame := f.spectrum.provider.Spectrum()
	var view string
	if configs.AppConfig.Main.Visualizer.IsSpectrogram() {
		view = f.visualizer.RenderSpectrogram(frame, width, height, time.Now(), configs.AppConfig.Main.FrameRate.Interval(), false)
	} else {
		view = f.visualizer.RenderSpectrum(frame, width, height)
	}
	return strings.Split(strings.TrimSuffix(view, "\n"), "\n")
}
func newPlaybackPageTest(t *testing.T) (*model.App, *playbackHostFixture, *playbackPageTestState) {
	t.Helper()
	a, n := newFormPageTestApp(t)
	configs.AppConfig.Main.PlaybackPage = configs.PlaybackPageConfig{Enable: true, ShowSongInfo: true, ShowPlaybackStatus: true, ShowCover: true, ShowLyrics: true, ShowSpectrum: true, ShowProgress: true}
	state := &playbackPageTestState{song: structs.Song{Id: 1, Name: "此刻的歌", Artists: []structs.Artist{{Name: "真实歌手"}}, Album: structs.Album{Name: "真实专辑"}, Duration: 3 * time.Minute}, passed: 17 * time.Second, status: types.Playing}
	fetcher := &playbackHostLyricFetcher{}
	f := &playbackHostFixture{app: a, netease: n, state: state, spectrum: &SpectrumRenderer{}, spectrogram: &SpectrogramRenderer{nowFn: time.Now}, fetcher: fetcher}
	f.lyrics = lyric.NewService(fetcher, true, 0, false)
	f.lyrics.EnableYRC(true)
	f.visualizer = &playbackVisualizer{spectrum: f.spectrum, spectrogram: f.spectrogram}
	f.mount()
	return a, f, state
}
func loadPlaybackLyrics(t *testing.T, f *playbackHostFixture, data structs.LRCData) {
	t.Helper()
	f.fetcher.data = data
	song := f.state.CurSong()
	loadID := f.lyrics.BeginSong(song.Id)
	loaded, err := f.lyrics.SetSong(context.Background(), song, loadID)
	if err != nil || !loaded {
		t.Fatalf("SetSong() = loaded %v, error %v", loaded, err)
	}
	f.lyrics.UpdatePosition(f.state.PassedTime())
}
func newPlaybackCoverTest(t *testing.T) (*model.App, *playbackHostFixture, *playbackPageTestState, *strings.Builder) {
	t.Helper()
	a, f, state := newPlaybackPageTest(t)
	configs.AppConfig.Main.Lyric.Cover.Show = true
	previousTmux := kitty.UseTmuxPassthrough()
	kitty.SetTmuxPassthroughForTest(false)
	t.Setenv("HERDR_PANE_ID", "")
	previousWrite, previousZ := coverStdoutWrite, kitty.CoverZIndex
	writes := new(strings.Builder)
	coverStdoutWrite = func(s string) (int, error) { return writes.WriteString(s) }
	t.Cleanup(func() {
		coverStdoutWrite = previousWrite
		kitty.CoverZIndex = previousZ
		kitty.SetTmuxPassthroughForTest(previousTmux)
	})
	server, _ := newPlaybackCoverPNGServer(t)
	state.song.PicUrl = server.URL + "/first.png"
	f.cover = &CoverRenderer{state: state, imageCache: kitty.NewImageCache(2), kittySupport: true, renderChan: make(chan renderResult, 1)}
	f.mount()
	t.Cleanup(func() {
		f.cover.ClearDisplayed()
		waitForPendingCover(f.cover)
	})
	return a, f, state, writes
}
func playbackButtonPoint(t *testing.T, view, label string) (int, int) {
	t.Helper()
	key := map[string]symbol.Key{"收起": symbol.Close, "上一曲": symbol.Previous, "下一曲": symbol.Next, "暂停": symbol.Pause, "继续": symbol.Play}[label]
	label = symbol.Get(key)
	lines := strings.Split(ansi.Strip(view), "\n")
	for row, line := range lines {
		if index := strings.Index(line, label); index >= 0 {
			return ansi.StringWidth(line[:index]), row
		}
	}
	t.Fatalf("button %q absent", label)
	return 0, 0
}
func playbackButtonX(t *testing.T, view, label string) int {
	x, _ := playbackButtonPoint(t, view, label)
	return x
}

type idleTestAudio struct {
	player.Player
	state types.State
}

func (p *idleTestAudio) State() types.State { return p.state }

func newPlaybackIdleTestApp(t *testing.T) (*model.App, *Netease, *idleTestAudio) {
	t.Helper()
	a, n := newFormPageTestApp(t, func(opts *model.Options) {
		opts.MainMenu = &playbackIdleSearchMenu{}
	})
	configs.AppConfig.Main.PlaybackPage = configs.PlaybackPageConfig{Enable: true, IdleSeconds: 60}
	engine := &idleTestAudio{state: types.Playing}
	n.player = &Player{Player: engine, playlistManager: playlist.NewPlaylistManager()}
	n.lyricService = lyric.NewService(nil, false, 0, false)
	a.Options().UnknownMsgHandler = n.PlaybackPageMsgHandle
	return a, n, engine
}

type playbackIdleSearchMenu struct{ pageLayoutTestMenu }

func (*playbackIdleSearchMenu) IsSearchable() bool { return true }
func TestPlaybackIdleEntersOnlyAfterFullDelay(t *testing.T) {
	a, n, _ := newPlaybackIdleTestApp(t)
	start := time.Unix(100, 0)
	tick := a.MustMain().Msg()
	n.filterPlaybackIdle(tick, start)
	before := n.filterPlaybackIdle(tick, start.Add(time.Minute-time.Nanosecond))
	if _, entered := before.(enterPlaybackPageMsg); entered {
		t.Fatal("entered before idle delay")
	}
	request := n.filterPlaybackIdle(tick, start.Add(time.Minute))
	if _, entered := request.(enterPlaybackPageMsg); !entered {
		t.Fatalf("idle tick = %T", request)
	}
	a.Update(request)
	if a.CurPage().Type() != playbackpage.PageType {
		t.Fatalf("active page = %T", a.CurPage())
	}
}

func TestPlaybackPageSuppressesPlayerTimeRerender(t *testing.T) {
	a, n, _ := newPlaybackIdleTestApp(t)
	n.player.netease = n
	if n.player.onPlaybackPage() {
		t.Fatal("main page was flagged as the playback page")
	}
	start := time.Unix(100, 0)
	tick := a.MustMain().Msg()
	n.filterPlaybackIdle(tick, start)
	a.Update(n.filterPlaybackIdle(tick, start.Add(time.Minute)))
	if !n.player.onPlaybackPage() {
		t.Fatal("playback page was not detected")
	}
}

func TestPlaybackIdleInputRestartsDelay(t *testing.T) {
	for _, msg := range []tea.Msg{
		tea.KeyPressMsg{Code: 'j'}, tea.MouseMotionMsg{X: 2, Y: 3},
		tea.MouseClickMsg{Button: tea.MouseLeft}, tea.MouseWheelMsg{Button: tea.MouseWheelDown},
		tea.PasteMsg{Content: "hello"},
	} {
		t.Run(inputTestName(msg), func(t *testing.T) {
			a, n, _ := newPlaybackIdleTestApp(t)
			start := time.Unix(100, 0)
			tick := a.MustMain().Msg()
			n.filterPlaybackIdle(tick, start)
			if got := n.filterPlaybackIdle(msg, start.Add(59*time.Second)); got != msg {
				t.Fatalf("input was intercepted: %T", got)
			}
			if _, entered := n.filterPlaybackIdle(tick, start.Add(time.Minute)).(enterPlaybackPageMsg); entered {
				t.Fatal("input did not reset idle delay")
			}
			if _, entered := n.filterPlaybackIdle(tick, start.Add(119*time.Second)).(enterPlaybackPageMsg); !entered {
				t.Fatal("did not enter after a new idle interval")
			}
		})
	}
}

func inputTestName(msg tea.Msg) string {
	switch msg.(type) {
	case tea.KeyPressMsg:
		return "key"
	case tea.MouseMotionMsg:
		return "motion"
	case tea.MouseClickMsg:
		return "click"
	case tea.MouseWheelMsg:
		return "wheel"
	default:
		return "paste"
	}
}

func TestPlaybackIdlePauseAndDisable(t *testing.T) {
	a, n, engine := newPlaybackIdleTestApp(t)
	start := time.Unix(100, 0)
	tick := a.MustMain().Msg()
	n.filterPlaybackIdle(tick, start)
	engine.state = types.Paused
	if _, entered := n.filterPlaybackIdle(tick, start.Add(time.Hour)).(enterPlaybackPageMsg); entered {
		t.Fatal("paused playback entered")
	}
	engine.state = types.Playing
	n.filterPlaybackIdle(tick, start.Add(2*time.Hour))
	if _, entered := n.filterPlaybackIdle(tick, start.Add(2*time.Hour+time.Second)).(enterPlaybackPageMsg); entered {
		t.Fatal("resume reused old delay")
	}
	configs.AppConfig.Main.PlaybackPage.Enable = false
	if _, entered := n.filterPlaybackIdle(tick, start.Add(3*time.Hour)).(enterPlaybackPageMsg); entered {
		t.Fatal("disabled playback page entered")
	}
}

func TestPlaybackIdleDoesNotInterruptModalOrCustomPage(t *testing.T) {
	a, n, _ := newPlaybackIdleTestApp(t)
	start := time.Unix(100, 0)
	tick := a.MustMain().Msg()
	n.filterPlaybackIdle(tick, start)
	popup, err := model.NewPopup(model.PopupSpec{Content: "keep reading"})
	if err != nil {
		t.Fatal(err)
	}
	a.ShowPopup(popup)
	if _, entered := n.filterPlaybackIdle(tick, start.Add(time.Hour)).(enterPlaybackPageMsg); entered {
		t.Fatal("modal was interrupted")
	}
	a.DismissPopup()
	if _, entered := n.filterPlaybackIdle(tick, start.Add(time.Hour+time.Second)).(enterPlaybackPageMsg); entered {
		t.Fatal("modal time counted as idle")
	}
	search := NewSearchPage(n)
	a.MustMain().DeferWithLoading(func(*model.Main) (bool, model.Page) { return false, search })
	a.Update(tick)
	if a.CurPage() != search {
		t.Fatal("search page did not activate")
	}
	if _, entered := n.filterPlaybackIdle(tick, start.Add(2*time.Hour)).(enterPlaybackPageMsg); entered {
		t.Fatal("custom page was interrupted")
	}
}

func TestPlaybackIdlePreservesDeferredNavigation(t *testing.T) {
	a, n, _ := newPlaybackIdleTestApp(t)
	start := time.Unix(100, 0)
	tick := a.MustMain().Msg()
	n.filterPlaybackIdle(tick, start)
	search := NewSearchPage(n)
	a.MustMain().DeferWithLoading(func(*model.Main) (bool, model.Page) { return false, search })
	a.Update(n.filterPlaybackIdle(tick, start.Add(time.Minute)))
	if a.CurPage() != search {
		t.Fatalf("pending navigation replaced by %T", a.CurPage())
	}
}

func TestPlaybackIdleKeepsInputOnPlaybackPage(t *testing.T) {
	a, n, _ := newPlaybackIdleTestApp(t)
	start := time.Unix(100, 0)
	tick := a.MustMain().Msg()
	n.filterPlaybackIdle(tick, start)
	a.Update(n.filterPlaybackIdle(tick, start.Add(time.Minute)))
	p := a.CurPage().(*playbackpage.Page)
	for _, msg := range []tea.Msg{tea.KeyPressMsg{Code: 'j'}, tea.MouseMotionMsg{X: 1, Y: 1}, tea.MouseClickMsg{Button: tea.MouseLeft}, tea.PasteMsg{Content: "keep open"}} {
		filtered := n.filterPlaybackIdle(msg, start.Add(61*time.Second))
		if filtered != msg {
			t.Fatalf("input transformed into %T", filtered)
		}
		a.Update(filtered)
		if a.CurPage() != p {
			t.Fatal("ordinary input exited playback page")
		}
	}
	view := p.View(a)
	x, y := playbackButtonPoint(t, view, "收起")
	a.Update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
	if a.CurPage() != a.MustMain() {
		t.Fatal("collapse did not restore menu")
	}
	closedAt := n.playbackIdle.lastActivity
	if _, entered := n.filterPlaybackIdle(tick, closedAt.Add(time.Second)).(enterPlaybackPageMsg); entered {
		t.Fatal("collapse immediately reentered")
	}
	if _, entered := n.filterPlaybackIdle(tick, closedAt.Add(time.Minute)).(enterPlaybackPageMsg); !entered {
		t.Fatal("collapse did not restart full idle interval")
	}
}
func TestPlaybackIdleDoesNotInterruptLocalSearch(t *testing.T) {
	a, n, _ := newPlaybackIdleTestApp(t)
	start := time.Unix(100, 0)
	tick := a.MustMain().Msg()
	n.filterPlaybackIdle(tick, start)
	a.Update(tea.KeyPressMsg{Code: '/'})
	if !a.MustMain().IgnoreQuitKeyMsg(tea.KeyPressMsg{}) {
		t.Fatal("local search did not activate")
	}
	if _, entered := n.filterPlaybackIdle(tick, start.Add(time.Hour)).(enterPlaybackPageMsg); entered {
		t.Fatal("local search was interrupted")
	}
}

type playbackPageTestState struct {
	song   structs.Song
	passed time.Duration
	status types.State
}

func (s *playbackPageTestState) CurSong() structs.Song { return s.song }

func (*playbackPageTestState) CurSongIndex() int { return 0 }

func (s *playbackPageTestState) PassedTime() time.Duration { return s.passed }

func (s *playbackPageTestState) State() types.State { return s.status }

func (*playbackPageTestState) Volume() int { return 65 }

func (*playbackPageTestState) Mode() types.Mode { return types.PmListLoop }

func (s *playbackPageTestState) Playlist() []structs.Song { return []structs.Song{s.song} }

type playbackPageSpectrumProvider struct{}

func (playbackPageSpectrumProvider) Spectrum() player.SpectrumFrame {
	var frame player.SpectrumFrame
	for i := range player.SpectrumBandCount {
		frame.Levels[i] = 0.6
		frame.LevelsL[i] = 0.7
		frame.LevelsR[i] = 0.5
	}
	return frame
}

func (playbackPageSpectrumProvider) RawSamples(dst player.RawSampleFrame) player.RawSampleFrame {
	dst.SamplesL = []float64{-0.8, -0.4, 0, 0.4, 0.8, 0.4, 0, -0.4}
	dst.SamplesR = []float64{0.8, 0.4, 0, -0.4, -0.8, -0.4, 0, 0.4}
	dst.Count = len(dst.SamplesL)
	dst.SampleRate = 44100
	return dst
}

func assertPlaybackPageDimensions(t *testing.T, view string, width, height int) []string {
	t.Helper()
	plain := ansi.Strip(view)
	if width <= 0 || height <= 0 {
		if plain != "" {
			t.Fatalf("zero-sized terminal rendered %q", plain)
		}
		return nil
	}
	lines := strings.Split(plain, "\n")
	if len(lines) != height {
		t.Fatalf("rendered %d rows, want %d: %q", len(lines), height, plain)
	}
	for row, line := range lines {
		if got := ansi.StringWidth(line); got != width {
			t.Fatalf("row %d has width %d, want %d: %q", row, got, width, line)
		}
	}
	return lines
}

type playbackTransportAudio struct {
	player.Player
	status    types.State
	volume    int
	toggles   int
	passed    time.Duration
	music     player.URLMusic
	seekCalls int
	resumes   int
}

func (e *playbackTransportAudio) State() types.State { return e.status }
func (e *playbackTransportAudio) Toggle() {
	e.toggles++
	if e.status == types.Playing {
		e.status = types.Paused
	} else {
		e.status = types.Playing
	}
}
func (e *playbackTransportAudio) Pause()                    { e.status = types.Paused }
func (e *playbackTransportAudio) PassedTime() time.Duration { return e.passed }
func (e *playbackTransportAudio) PlayedTime() time.Duration { return 17 * time.Second }
func (e *playbackTransportAudio) Volume() int               { return e.volume }
func (e *playbackTransportAudio) UpVolume()                 { e.volume++ }
func (e *playbackTransportAudio) DownVolume()               { e.volume-- }

func (e *playbackTransportAudio) Seek(d time.Duration)      { e.passed = d; e.seekCalls++ }
func (e *playbackTransportAudio) CurMusic() player.URLMusic { return e.music }
func (e *playbackTransportAudio) Resume()                   { e.status = types.Playing; e.resumes++ }

type playbackTransportRemote struct {
	info remote_control.PlayingInfo
	seek time.Duration
}

func (r *playbackTransportRemote) SetPlayingInfo(info remote_control.PlayingInfo) { r.info = info }
func (*playbackTransportRemote) SetPosition(time.Duration)                        {}
func (r *playbackTransportRemote) EmitSeeked(d time.Duration)                     { r.seek = d }
func (*playbackTransportRemote) Release()                                         {}

func TestPlaybackTransportCurrentTrackControls(t *testing.T) {
	root := os.Getenv("MUSICFOX_TRANSPORT_TEST_ROOT")
	if root == "" {
		cmd := exec.Command(os.Args[0], "-test.run=^TestPlaybackTransportCurrentTrackControls$", "-test.v")
		cmd.Env = append(os.Environ(), "MUSICFOX_TRANSPORT_TEST_ROOT="+t.TempDir())
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("transport integration failed: %v\n%s", err, out)
		}
		return
	}
	apputils.SetupPureRoot(root)
	storage.DBManager = &storage.LocalDBManager{}
	if _, err := storage.DBManager.GetDBFromCache(storage.PlayerSnapshot{}); err != nil {
		t.Fatal(err)
	}
	a, n := newFormPageTestApp(t)
	engine := &playbackTransportAudio{status: types.Playing, volume: 60, passed: 17 * time.Second}
	n.lyricService = lyric.NewService(nil, false, 0, false)
	n.trackManager = track.NewManager(track.WithFetcher(rankPlaybackFetcher{}))
	n.player = &Player{netease: n, Player: engine, playlistManager: playlist.NewPlaylistManager(), reporter: reporter.NewService(), lyricService: n.lyricService}
	remote := &playbackTransportRemote{}
	n.player.stateHandler = remote
	configs.AppConfig.Player.MaxPlayErrCount = 1
	n.player.InitSongManager(1, []structs.Song{{Id: 1, Name: "First", Duration: time.Minute}, {Id: 2, Name: "Current", Duration: time.Minute}, {Id: 3, Name: "Last", Duration: time.Minute}})
	n.player.playingMenuKey = "different-menu"
	previous := configs.EffectiveKeybindings
	configs.EffectiveKeybindings = keybindings.BuildEffectiveBindings(nil, true)
	defer func() { configs.EffectiveKeybindings = previous }()
	p := n.playbackPage(a.MustMain())
	a.MustMain().SetSelectedIndex(0)
	next, _ := p.Update(tea.KeyPressMsg{Code: ' '}, a)
	if next != p || engine.status != types.Paused || engine.toggles != 1 || n.player.CurSong().Id != 2 {
		t.Fatal("space did not pause loaded song independently of menu selection")
	}
	if !strings.Contains(ansi.Strip(p.View(a)), symbol.Get(symbol.Play)) {
		t.Fatal("paused page did not expose resume button")
	}
	p.Update(tea.KeyPressMsg{Code: tea.KeyTab}, a)
	next, _ = p.Update(tea.KeyPressMsg{Code: ' '}, a)
	if next != p || engine.status != types.Playing || engine.toggles != 2 {
		t.Fatal("space did not resume in place")
	}
	p.View(a)
	x, y := playbackButtonPoint(t, p.View(a), "暂停")
	p.Update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft}, a)
	if engine.status != types.Paused {
		t.Fatal("pause button did not control backend")
	}
	p.View(a)
	x, y = playbackButtonPoint(t, p.View(a), "继续")
	p.Update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft}, a)
	if engine.status != types.Playing {
		t.Fatal("resume button did not control backend")
	}
	p.Update(tea.KeyPressMsg{Code: '='}, a)
	p.Update(tea.KeyPressMsg{Code: '-'}, a)
	if engine.volume != 60 {
		t.Fatal("volume shortcuts did not reach backend")
	}
	for _, tc := range []struct {
		key  rune
		want time.Duration
	}{
		{'v', 22 * time.Second}, {'V', 32 * time.Second}, {'X', 27 * time.Second}, {'x', 26 * time.Second},
	} {
		p.Update(tea.KeyPressMsg{Code: tc.key, Text: string(tc.key)}, a)
		if engine.passed != tc.want || remote.seek != tc.want {
			t.Fatalf("seek %c: audio %v remote %v want %v", tc.key, engine.passed, remote.seek, tc.want)
		}
	}
	n.controlPlaybackPage(keybindings.OpSeekBackward10s)
	if engine.passed != 16*time.Second || remote.seek != 16*time.Second {
		t.Fatalf("backward ten second control: audio %v remote %v", engine.passed, remote.seek)
	}
	p.Update(tea.KeyPressMsg{Code: ']'}, a)
	if n.player.CurSong().Id != 3 {
		t.Fatalf("next shortcut selected %d", n.player.CurSong().Id)
	}
	p.View(a)
	x, y = playbackButtonPoint(t, p.View(a), "上一曲")
	p.Update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft}, a)
	if n.player.CurSong().Id != 2 {
		t.Fatal("previous button did not move queue")
	}
	engine.status = types.Playing
	p.Update(tea.KeyPressMsg{Code: 'p'}, a)
	if n.player.Mode() == types.PmListLoop {
		t.Fatal("play-mode shortcut did not change mode")
	}
	configs.EffectiveKeybindings = keybindings.BuildEffectiveBindings(map[keybindings.OperateType][]string{keybindings.OpToggle: {"z"}}, true)
	p = n.playbackPage(a.MustMain())
	p.Update(tea.KeyPressMsg{Code: tea.KeyTab}, a)
	p.Update(tea.KeyPressMsg{Code: 'z'}, a)
	if engine.status != types.Paused {
		t.Fatal("custom shortcut not honored")
	}
}
func TestPlaybackTransportMultiroomReadOnly(t *testing.T) {
	_, n, engine := newMultiroomControlTestApp(t)
	for _, op := range []keybindings.OperateType{keybindings.OpToggle, keybindings.OpPlayOrToggle, keybindings.OpPrevious, keybindings.OpNext, keybindings.OpSeekBackward1s, keybindings.OpSeekBackward5s, keybindings.OpSeekBackward10s, keybindings.OpSeekForward5s, keybindings.OpSeekForward10s, keybindings.OpSwitchPlayMode} {
		n.controlPlaybackPage(op)
	}
	assertMultiroomQueueUnchanged(t, n, engine)
}

func TestPlaybackProgressSeekMatchesMainPage(t *testing.T) {
	root := os.Getenv("MUSICFOX_PROGRESS_TEST_ROOT")
	if root == "" {
		cmd := exec.Command(os.Args[0], "-test.run=^TestPlaybackProgressSeekMatchesMainPage$", "-test.v")
		cmd.Env = append(os.Environ(), "MUSICFOX_PROGRESS_TEST_ROOT="+t.TempDir())
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("progress integration failed: %v\n%s", err, out)
		}
		return
	}
	apputils.SetupPureRoot(root)
	storage.DBManager = &storage.LocalDBManager{}
	if _, err := storage.DBManager.GetDBFromCache(storage.PlayerSnapshot{}); err != nil {
		t.Fatal(err)
	}
	for _, caller := range []string{"main", "playback"} {
		for _, scenario := range []string{"playing", "paused", "first cell", "last cell", "unknown duration", "negative duration", "subsecond duration", "no song", "before bar", "after bar", "wrong row", "right button"} {
			t.Run(caller+"/"+scenario, func(t *testing.T) {
				a, n := newFormPageTestApp(t)
				configs.AppConfig.Main.PlaybackPage = configs.PlaybackPageConfig{Enable: true, ShowProgress: true}
				configs.AppConfig.Theme.Progress = configs.ProgressConfig{
					FullChar: "~", FullCharWhenFirst: "~", FullCharWhenLast: "~", LastFullChar: "~",
					EmptyChar: "~", EmptyCharWhenFirst: "~", EmptyCharWhenLast: "~", FirstEmptyChar: "~",
				}
				song := structs.Song{Id: 1, Name: "Seek fixture", Duration: 181500 * time.Millisecond}
				engine := &playbackTransportAudio{status: types.Playing, passed: 17 * time.Second, music: player.URLMusic{Song: song}}
				n.lyricService = lyric.NewService(nil, false, 0, false)
				queue := playlist.NewPlaylistManager()
				if err := queue.Initialize(0, []structs.Song{song}); err != nil {
					t.Fatal(err)
				}
				remote := &playbackTransportRemote{}
				n.player = &Player{netease: n, Player: engine, playlistManager: queue, lyricService: n.lyricService, stateHandler: remote}
				p := n.playbackPage(a.MustMain())
				left, row, width := 0, a.MustMain().EffectiveWindowHeight(a)-1, a.WindowWidth()-ProgressTimeDisplayWidth
				if caller == "playback" {
					found := false
					for y, line := range strings.Split(ansi.Strip(p.View(a)), "\n") {
						if first := strings.Index(line, "~"); first >= 0 {
							left, row, width = ansi.StringWidth(line[:first]), y, strings.LastIndex(line, "~")-first+1
							found = true
						}
					}
					if !found {
						t.Fatal("playback progress bar missing")
					}
				}
				offset := width / 2
				click := tea.MouseClickMsg{X: left + offset, Y: row, Button: tea.MouseLeft}
				wantSeek := true
				switch scenario {
				case "paused":
					engine.status = types.Paused
				case "first cell":
					offset = 0
					click.X = left
				case "last cell":
					offset = width - 1
					click.X = left + offset
				case "unknown duration":
					engine.music.Duration = 0
					wantSeek = false
				case "negative duration":
					engine.music.Duration = -time.Second
					wantSeek = false
				case "subsecond duration":
					engine.music.Duration = time.Second - 1
					wantSeek = false
				case "no song":
					engine.music.Id = 0
					wantSeek = false
				case "before bar":
					click.X = left - 1
					wantSeek = false
				case "after bar":
					click.X = left + width
					wantSeek = false
				case "wrong row":
					click.Y--
					wantSeek = false
				case "right button":
					click.Button = tea.MouseRight
					wantSeek = false
				}
				if caller == "main" {
					h := &EventHandler{netease: n}
					_, next, cmd := h.handleProgressBarSeek(click, a, a.MustMain())
					if next != a.MustMain() || (cmd != nil) != wantSeek {
						t.Fatal("main seek returned incorrect page or redraw")
					}
				} else {
					next, _ := p.Update(click, a)
					if next != p {
						t.Fatal("seek left playback page")
					}
				}
				if !wantSeek {
					if engine.seekCalls != 0 || engine.resumes != 0 || engine.passed != 17*time.Second {
						t.Fatal("invalid seek reached backend")
					}
					return
				}
				want := time.Duration(float64(offset)*song.Duration.Seconds()/float64(width)) * time.Second
				if engine.seekCalls != 1 || engine.passed != want || remote.seek != want || remote.info.PassedDuration != want {
					t.Fatalf("seek position: backend=%v remote=%v info=%v want=%v", engine.passed, remote.seek, remote.info.PassedDuration, want)
				}
				wantResumes := 0
				if scenario == "paused" {
					wantResumes = 1
				}
				if engine.status != types.Playing || engine.resumes != wantResumes {
					t.Fatal("seek did not preserve playing state or resume paused playback")
				}
				clock := fmt.Sprintf("%02d:%02d / 03:01", int(want/time.Second)/60, int(want/time.Second)%60)
				if view := ansi.Strip(p.View(a)); !strings.Contains(view, clock) {
					t.Fatalf("seeked time missing from rendered page: want %q", clock)
				}
			})
		}
	}
}

func TestPlaybackProgressSeekRejectsMissingPlayerAndWidth(t *testing.T) {
	n := &Netease{}
	if n.seekPlaybackProgress(0, 80) {
		t.Fatal("seek succeeded without a player")
	}
	n.player = &Player{}
	for _, point := range [][2]int{{0, 80}, {0, 0}, {0, -1}, {-1, 80}, {80, 80}} {
		if n.seekPlaybackProgress(point[0], point[1]) {
			t.Fatalf("seek succeeded with unavailable player or invalid dimensions: %v", point)
		}
	}
}

func TestPlaybackProgressSeekMultiroomReadOnly(t *testing.T) {
	a, n, engine := newMultiroomControlTestApp(t)
	if n.seekPlaybackProgress(10, 80) {
		t.Fatal("multiroom seek reported success")
	}
	configs.AppConfig.Main.PlaybackPage = configs.PlaybackPageConfig{Enable: true, ShowProgress: true}
	configs.AppConfig.Theme.Progress = configs.ProgressConfig{
		FullChar: "~", FullCharWhenFirst: "~", FullCharWhenLast: "~", LastFullChar: "~",
		EmptyChar: "~", EmptyCharWhenFirst: "~", EmptyCharWhenLast: "~", FirstEmptyChar: "~",
	}
	engine.music.Duration = time.Minute
	songs := n.player.Playlist()
	songs[0].Duration = engine.music.Duration
	if err := n.player.playlistManager.Initialize(0, songs); err != nil {
		t.Fatal(err)
	}
	p := n.playbackPage(a.MustMain())
	view := strings.Split(ansi.Strip(p.View(a)), "\n")
	found := false
	for y, line := range view {
		if first := strings.Index(line, "~"); first >= 0 {
			p.Update(tea.MouseClickMsg{X: ansi.StringWidth(line[:first]), Y: y, Button: tea.MouseLeft}, a)
			found = true
		}
	}
	if !found {
		t.Fatal("multiroom fixture did not render its progress bar")
	}
	assertMultiroomQueueUnchanged(t, n, engine)
}

func newPlaybackCoverPNGServer(t *testing.T) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var images [2][]byte
	for i := range images {
		img := image.NewRGBA(image.Rect(0, 0, 2, 2))
		for y := range 2 {
			for x := range 2 {
				img.SetRGBA(x, y, color.RGBA{R: uint8(40 + i*150), G: uint8(30 + x*50), B: uint8(80 + y*50), A: 255})
			}
		}
		var encoded bytes.Buffer
		if err := png.Encode(&encoded, img); err != nil {
			t.Fatal(err)
		}
		images[i] = encoded.Bytes()
	}
	requests := new(atomic.Int32)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.Header().Set("Content-Type", "image/png")
		index := 0
		if r.URL.Path == "/second.png" {
			index = 1
		}
		_, _ = w.Write(images[index])
	}))
	t.Cleanup(server.Close)
	return server, requests
}

type playbackCoverTransfer struct {
	col, row, cols, rows, z int
	png                     []byte
}

var playbackCoverCursorPattern = regexp.MustCompile("\x1b\\[([0-9]+);([0-9]+)H")
var playbackCoverAPCPattern = regexp.MustCompile("\x1b_G([^;]*);([^\x1b]*)\x1b\\\\")

func assertPlaybackCoverTransfer(t *testing.T, output string) playbackCoverTransfer {
	t.Helper()
	cursor := playbackCoverCursorPattern.FindStringSubmatch(output)
	if cursor == nil {
		t.Fatalf("cover did not position its terminal cursor: %q", output)
	}
	transfer := playbackCoverTransfer{}
	transfer.row, _ = strconv.Atoi(cursor[1])
	transfer.col, _ = strconv.Atoi(cursor[2])
	var payload strings.Builder
	found := false
	for _, command := range playbackCoverAPCPattern.FindAllStringSubmatch(output, -1) {
		params := make(map[string]string)
		for _, param := range strings.Split(command[1], ",") {
			key, value, _ := strings.Cut(param, "=")
			params[key] = value
		}
		if params["a"] == "T" {
			if found {
				t.Fatal("one frame transmitted more than one cover")
			}
			found = true
			transfer.cols, _ = strconv.Atoi(params["c"])
			transfer.rows, _ = strconv.Atoi(params["r"])
			transfer.z, _ = strconv.Atoi(params["z"])
			if params["f"] != "100" || params["t"] != "d" {
				t.Fatalf("cover is not a direct PNG transfer: %q", command[1])
			}
		}
		if found && (params["a"] == "T" || params["a"] == "") {
			payload.WriteString(command[2])
		}
	}
	if !found || transfer.cols <= 0 || transfer.rows != 0 || transfer.col < 1 || transfer.row < 1 {
		t.Fatalf("missing valid positioned Kitty cover transfer: %q", output)
	}
	var err error
	transfer.png, err = base64.StdEncoding.DecodeString(payload.String())
	if err != nil {
		t.Fatalf("invalid cover payload: %v", err)
	}
	if _, err := png.Decode(bytes.NewReader(transfer.png)); err != nil {
		t.Fatalf("Kitty transfer did not contain a real PNG: %v", err)
	}
	return transfer
}

func assertPlaybackCoverDeleted(t *testing.T, output string) {
	t.Helper()
	if !strings.Contains(output, kitty.DeleteAllImages()) {
		t.Fatalf("stale cover was not deleted: %q", output)
	}
	if strings.Contains(output, "a=T") {
		t.Fatal("hidden cover was retransmitted")
	}
}

func assertPlaybackCoverSongAndTime(t *testing.T, lines []string, song, clock string) {
	t.Helper()
	plain := strings.Join(lines, "\n")
	for _, want := range []string{song, clock} {
		if !strings.Contains(plain, want) {
			t.Fatalf("cover layout lost %q:\n%s", want, plain)
		}
	}
}

func TestPlaybackCoverTransmitsOnceAndReplacesSong(t *testing.T) {
	app, p, state, writes := newPlaybackCoverTest(t)
	lines := assertPlaybackPageDimensions(t, waitForPlaybackCover(t, p, app, state.song.Id), 80, 24)
	assertPlaybackCoverSongAndTime(t, lines, state.song.Name, "00:17 / 03:00")
	first := assertPlaybackCoverTransfer(t, writes.String())
	writes.Reset()
	assertPlaybackPageDimensions(t, p.View(app), 80, 24)
	if writes.Len() != 0 {
		t.Fatalf("unchanged playback frame rewrote the cover: %q", writes.String())
	}

	state.song.Id = 2
	state.song.Name = "换歌后的封面"
	state.song.PicUrl = strings.TrimSuffix(state.song.PicUrl, "/first.png") + "/second.png"
	state.song.Duration = time.Minute
	state.passed = 2 * time.Second
	lines = assertPlaybackPageDimensions(t, waitForPlaybackCover(t, p, app, state.song.Id), 80, 24)
	assertPlaybackCoverSongAndTime(t, lines, state.song.Name, "00:02 / 01:00")
	second := assertPlaybackCoverTransfer(t, writes.String())
	if bytes.Equal(first.png, second.png) {
		t.Fatal("song change transmitted the previous song's cover")
	}
	if !strings.Contains(writes.String(), kitty.DeleteAllImages()) {
		t.Fatal("song change did not remove the previous cover")
	}
}

func TestPlaybackCoverReappearsAfterResizeWithoutMenuCover(t *testing.T) {
	for _, status := range []types.State{types.Playing, types.Paused} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			app, p, state, writes := newPlaybackCoverTest(t)
			configs.AppConfig.Main.Lyric.Cover.Show = false
			state.status = status
			app.Update(tea.WindowSizeMsg{Width: 120, Height: 32})
			waitForPlaybackCover(t, p, app, state.song.Id)
			first := assertPlaybackCoverTransfer(t, writes.String())
			writes.Reset()

			// A fullscreen round trip can lose the terminal image even
			// when the final cover rectangle matches the original one.
			resize := func(width, height int) tea.Cmd {
				size := tea.WindowSizeMsg{Width: width, Height: height}
				app.Update(size)
				_, cmd := p.Update(size, app)
				p.View(app)
				return cmd
			}
			stale := resize(160, 48)
			cmd := resize(120, 32)
			writes.Reset() // simulate the terminal losing the placement
			var deliver func(tea.Cmd)
			deliver = func(cmd tea.Cmd) {
				if cmd == nil {
					return
				}
				msg := cmd()
				if batch, ok := msg.(tea.BatchMsg); ok {
					for _, child := range batch {
						deliver(child)
					}
					return
				}
				p.Update(msg, app)
				p.View(app)
			}
			deliver(stale)
			if writes.Len() != 0 {
				t.Fatal("superseded resize redrew the cover")
			}
			deliver(cmd)
			second := assertPlaybackCoverTransfer(t, writes.String())
			if first.col != second.col || first.row != second.row || !bytes.Equal(first.png, second.png) {
				t.Fatal("expected the same cover at the same position")
			}
			writes.Reset()
			p.View(app)
			if writes.Len() != 0 {
				t.Fatal("unchanged frame retransmitted the cover")
			}
		})
	}
}

func TestPlaybackCoverResizeAndSmallWindowCleanup(t *testing.T) {
	app, p, state, writes := newPlaybackCoverTest(t)
	assertPlaybackPageDimensions(t, waitForPlaybackCover(t, p, app, state.song.Id), 80, 24)
	initial := assertPlaybackCoverTransfer(t, writes.String())
	writes.Reset()
	_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 32})
	lines := assertPlaybackPageDimensions(t, waitForPlaybackCover(t, p, app, state.song.Id), 120, 32)
	resized := assertPlaybackCoverTransfer(t, writes.String())
	assertPlaybackCoverSongAndTime(t, lines, state.song.Name, "00:17 / 03:00")
	if initial.cols == resized.cols {
		t.Fatal("larger playback layout retained the old image dimensions")
	}

	for _, size := range [][2]int{{75, 24}, {80, 15}, {35, 2}, {0, 0}} {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			_, _ = app.Update(tea.WindowSizeMsg{Width: 76, Height: 16})
			writes.Reset()
			assertPlaybackPageDimensions(t, waitForPlaybackCover(t, p, app, state.song.Id), 76, 16)
			assertPlaybackCoverTransfer(t, writes.String())
			writes.Reset()
			_, _ = app.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
			lines := assertPlaybackPageDimensions(t, p.View(app), size[0], size[1])
			assertPlaybackCoverDeleted(t, writes.String())
			if size[1] >= 3 {
				assertPlaybackCoverSongAndTime(t, lines, state.song.Name, "00:17 / 03:00")
			}
			writes.Reset()
			p.View(app)
			if writes.Len() != 0 {
				t.Fatalf("small window repeatedly cleared an absent image: %q", writes.String())
			}
		})
	}
}

func TestPlaybackCoverMissingURLRemovesPreviousImage(t *testing.T) {
	app, p, state, writes := newPlaybackCoverTest(t)
	waitForPlaybackCover(t, p, app, state.song.Id)
	assertPlaybackCoverTransfer(t, writes.String())
	writes.Reset()
	state.song.Id++
	state.song.Name = "没有封面的歌"
	state.song.PicUrl = ""
	lines := assertPlaybackPageDimensions(t, p.View(app), 80, 24)
	assertPlaybackCoverSongAndTime(t, lines, state.song.Name, "00:17 / 03:00")
	assertPlaybackCoverDeleted(t, writes.String())
	writes.Reset()
	p.View(app)
	if writes.Len() != 0 {
		t.Fatalf("missing cover URL caused more terminal writes: %q", writes.String())
	}
}

func TestPlaybackCoverCollapseClearsAndPauseKeepsImage(t *testing.T) {
	for _, event := range []string{"escape", "keyboard button", "mouse button", "paused", "stopped", "interrupted"} {
		t.Run(event, func(t *testing.T) {
			app, p, state, writes := newPlaybackCoverTest(t)
			loadPlaybackLyrics(t, p, structs.LRCData{Original: "[00:15.00]暂停后保留的歌词"})
			waitForPlaybackCover(t, p, app, state.song.Id)
			assertPlaybackCoverTransfer(t, writes.String())
			writes.Reset()
			var msg tea.Msg
			switch event {
			case "escape":
				msg = tea.KeyPressMsg{Code: tea.KeyEscape}
			case "keyboard button":
				p.Update(tea.KeyPressMsg{Code: tea.KeyTab}, app)
				msg = tea.KeyPressMsg{Code: tea.KeyEnter}
			case "mouse button":
				x, y := playbackButtonPoint(t, p.View(app), "收起")
				msg = tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft}
			case "paused", "stopped", "interrupted":
				switch event {
				case "paused":
					state.status = types.Paused
				case "stopped":
					state.status = types.Stopped
				case "interrupted":
					state.status = types.Interrupted
				}
				msg = p.Msg()
			}
			next, cmd := p.Update(msg, app)
			if event == "paused" || event == "stopped" {
				if next != p.Page {
					t.Fatal("pause did not retain the playback page")
				}
				lines := assertPlaybackPageDimensions(t, p.View(app), 80, 24)
				assertPlaybackCoverSongAndTime(t, lines, state.song.Name, "00:17 / 03:00")
				if !strings.Contains(strings.Join(lines, "\n"), "暂停后保留的歌词") {
					t.Fatal("pause removed the current lyrics")
				}
				if writes.Len() != 0 {
					t.Fatalf("pause deleted or retransmitted the cover: %q", writes.String())
				}
				return
			}
			if next != app.MustMain() || cmd == nil {
				t.Fatal("wake or playback stop did not return to the previous page")
			}
			assertPlaybackCoverDeleted(t, writes.String())
		})
	}
}

func TestPlaybackCoverBackgroundsKeepImageAwayFromText(t *testing.T) {
	for _, background := range []struct {
		name string
		bg   color.Color
		z    int
	}{{"opaque", lipgloss.Color("#1E1E2E"), 1}, {"transparent", lipgloss.NoColor{}, -2000000000}} {
		t.Run(background.name, func(t *testing.T) {
			app, p, state, writes := newPlaybackCoverTest(t)
			withAppBackgroundTheme(t, background.bg)
			app.SetStyleSet(style.CurrentStyleSet())
			configs.AppConfig.Main.Visualizer.Style = "bar"
			p.spectrum.provider = playbackPageSpectrumProvider{}
			p.mount()
			loadPlaybackLyrics(t, p, structs.LRCData{Original: "[00:00.00]封面右侧的歌词"})
			for _, size := range [][2]int{{76, 16}, {80, 24}, {120, 32}} {
				_, _ = app.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
				writes.Reset()
				lines := assertPlaybackPageDimensions(t, waitForPlaybackCover(t, p, app, state.song.Id), size[0], size[1])
				assertPlaybackCoverSongAndTime(t, lines, state.song.Name, "00:17 / 03:00")
				transfer := assertPlaybackCoverTransfer(t, writes.String())
				if transfer.z != background.z {
					t.Fatalf("cover z-index = %d, want %d", transfer.z, background.z)
				}
				left, top := transfer.col-1, transfer.row-1
				bottom := top + p.cover.rows
				if bottom > len(lines) || left+transfer.cols > size[0] {
					t.Fatalf("cover rectangle overflows %dx%d: %+v rows=%d", size[0], size[1], transfer, p.cover.rows)
				}
				for row := top; row < bottom; row++ {
					if text := ansi.Cut(lines[row], left, left+transfer.cols); strings.TrimSpace(text) != "" {
						t.Fatalf("cover overlaps text on row %d: %q", row, text)
					}
				}
				for _, text := range []string{state.song.Name, "真实歌手", "真实专辑", "封面右侧的歌词"} {
					found := false
					for _, line := range lines {
						if index := strings.Index(line, text); index >= 0 {
							found = true
							if ansi.StringWidth(line[:index]) < left+transfer.cols {
								t.Fatalf("%q was not placed to the right of the cover: %q", text, line)
							}
						}
					}
					if !found {
						t.Fatalf("cover layout lost %q", text)
					}
				}
				progressRow := -1
				for row, line := range lines {
					if strings.Contains(line, "00:17 / 03:00") {
						progressRow = row
						if row < bottom || strings.TrimSpace(ansi.Cut(line, left, left+transfer.cols)) == "" {
							t.Fatalf("progress did not span the full area below the cover: %q", line)
						}
					}
				}
				fullWidthSpectrum := false
				for row := bottom; row < progressRow; row++ {
					if strings.TrimSpace(ansi.Cut(lines[row], left, left+transfer.cols)) != "" {
						fullWidthSpectrum = true
					}
				}
				if !fullWidthSpectrum {
					t.Fatal("spectrum did not use the area below the cover")
				}
			}
		})
	}
}

func TestPlaybackCoverDisabledDoesNotReserveImageColumn(t *testing.T) {
	for _, disabled := range []string{"configuration", "terminal"} {
		t.Run(disabled, func(t *testing.T) {
			app, p, state, writes := newPlaybackCoverTest(t)
			if disabled == "configuration" {
				configs.AppConfig.Main.PlaybackPage.ShowCover = false
			} else {
				p.cover.kittySupport = false
			}
			lines := assertPlaybackPageDimensions(t, p.View(app), 80, 24)
			assertPlaybackCoverSongAndTime(t, lines, state.song.Name, "00:17 / 03:00")
			if writes.Len() != 0 {
				t.Fatalf("disabled cover emitted image commands: %q", writes.String())
			}
			for _, line := range lines {
				if index := strings.Index(line, state.song.Name); index >= 0 {
					left := ansi.StringWidth(line[:index])
					prefixWidth := 0
					if icon := symbol.Get(symbol.Song); icon != "" {
						prefixWidth = ansi.StringWidth(icon) + 1
					}
					want := (80-ansi.StringWidth(strings.TrimSpace(line)))/2 + prefixWidth
					if left != want {
						t.Fatalf("disabled cover retained a left column: title starts at %d, want %d", left, want)
					}
				}
			}
		})
	}
}

func TestPlaybackCoverViewAtMovesWithoutDownloadingAgain(t *testing.T) {
	app, p, state, writes := newPlaybackCoverTest(t)
	server, requests := newPlaybackCoverPNGServer(t)
	state.song.PicUrl = server.URL + "/first.png"
	waitForCoverState(t, func() { p.cover.viewAt(app, 2, 3, 20, 10) }, func() bool {
		p.cover.mu.Lock()
		defer p.cover.mu.Unlock()
		return p.cover.imageRendered && p.cover.currentSongID == state.song.Id
	})
	first := assertPlaybackCoverTransfer(t, writes.String())
	writes.Reset()
	p.cover.viewAt(app, 11, 7, 20, 10)
	moved := assertPlaybackCoverTransfer(t, writes.String())
	if moved.col != 11 || moved.row != 7 || moved.cols != 20 {
		t.Fatalf("cover ignored the 1-based destination rectangle: %+v", moved)
	}
	if !bytes.Equal(first.png, moved.png) || requests.Load() != 1 {
		t.Fatalf("moving the same cover downloaded or regenerated its image: requests=%d", requests.Load())
	}
	writes.Reset()
	p.cover.viewAt(app, 11, 7, 20, 10)
	if writes.Len() != 0 {
		t.Fatalf("unchanged explicit rectangle retransmitted its image: %q", writes.String())
	}
}

func TestPlaybackCoverViewAtRejectsStaleAnimationGeometry(t *testing.T) {
	app, p, state, writes := newPlaybackCoverTest(t)
	configs.AppConfig.Main.Lyric.Cover.Spin = true
	r := p.cover
	r.cols, r.rows = 20, 10
	r.lastStartCol, r.lastStartRow = 4, 3
	r.currentSongID = state.song.Id
	r.imageRendered, r.imageVisible = true, true
	r.lastBgTransparent = isAppBackgroundTransparent(app)
	r.lastPlayerState = types.Playing
	r.cachedSeq = "existing-cover"
	for _, stale := range []struct {
		name                 string
		col, row, cols, rows int
	}{{"position", 1, 1, 20, 10}, {"dimensions", 4, 3, 18, 9}} {
		t.Run(stale.name, func(t *testing.T) {
			r.renderChan <- renderResult{
				songID: state.song.Id, startCol: stale.col, startRow: stale.row,
				cols: stale.cols, rows: stale.rows, ok: true, sequence: "STALE-COVER",
			}
			r.viewAt(app, 4, 3, 20, 10)
			if strings.Contains(writes.String(), "STALE-COVER") {
				t.Fatal("an animation rendered for the previous page rectangle was displayed")
			}
		})
	}
	r.renderChan <- renderResult{
		songID: state.song.Id, startCol: 4, startRow: 3, cols: 20, rows: 10,
		ok: true, sequence: "CURRENT-COVER",
	}
	r.viewAt(app, 4, 3, 20, 10)
	if !strings.Contains(writes.String(), "CURRENT-COVER") {
		t.Fatal("the animation rendered for the current rectangle was not displayed")
	}
}

func TestPlaybackPageRendersConfiguredSpectrumWithMainVisualizerDisabled(t *testing.T) {
	app, p, _ := newPlaybackPageTest(t)
	configs.AppConfig.Main.Visualizer.Enable = false
	configs.AppConfig.Main.FrameRate = 5
	p.spectrum.provider = playbackPageSpectrumProvider{}
	p.mount()
	activatePageTestSymbols(t, map[string]string{"spectrogramLevels": " .+#"})
	for _, visualizerStyle := range []string{"bar", "mirror_bar", "line", "dot", "oscilloscope", "vectorscope", "spectrogram"} {
		t.Run(visualizerStyle, func(t *testing.T) {
			configs.AppConfig.Main.Visualizer.Style = visualizerStyle
			for _, size := range [][2]int{{80, 24}, {17, 16}, {1, 16}} {
				_, _ = app.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
				assertPlaybackPageDimensions(t, p.View(app), size[0], size[1])
			}
			lines := p.spectrumLines(30, 5)
			visible := strings.TrimSpace(ansi.Strip(strings.Join(lines, "")))
			if visible == "" {
				t.Fatalf("configured %s spectrum has no visible signal", visualizerStyle)
			}
			if visualizerStyle == "spectrogram" {
				if !strings.ContainsAny(visible, ".+#") {
					t.Fatalf("spectrogram ignored its configured symbol ramp: %q", visible)
				}
			}
		})
	}
}

func TestPlaybackLocalSpectrumPaletteDoesNotChangeTheme(t *testing.T) {
	a, p, _ := newPlaybackPageTest(t)
	red, blue := lipgloss.Color("#FF6040"), lipgloss.Color("#40A0FF")
	p.spectrum.provider = playbackPageSpectrumProvider{}
	p.mount()
	for _, preset := range []symbol.Preset{symbol.Unicode, symbol.ASCII} {
		previous := symbol.CurrentPreset()
		symbol.SetPreset(preset)
		generation := style.StyleGeneration()
		for _, mode := range []string{"bar", "mirror_bar", "line", "dot", "oscilloscope", "vectorscope"} {
			configs.AppConfig.Main.Visualizer.Style = mode
			p.spectrum.setPalette(red, blue)
			colored := strings.Join(p.spectrumLines(30, 5), "\n")
			p.spectrum.setPalette(blue, red)
			changed := strings.Join(p.spectrumLines(30, 5), "\n")
			if colored == changed {
				t.Errorf("%s ignored local palette change", mode)
			}
			p.spectrum.setPalette(nil, nil)
			assertPlaybackPageDimensions(t, p.View(a), 80, 24)
		}
		if style.StyleGeneration() != generation {
			t.Fatal("local palette changed global theme")
		}
		symbol.SetPreset(previous)
	}
}

func TestPlaybackSpectrogramLocalPaletteRefresh(t *testing.T) {
	_, p, _ := newPlaybackPageTest(t)
	configs.AppConfig.Main.Visualizer.Style = "spectrogram"
	configs.AppConfig.Main.FrameRate = 5
	p.spectrum.provider = playbackPageSpectrumProvider{}
	p.mount()
	r := p.spectrogram
	r.paletteStart, r.paletteEnd = lipgloss.Color("#FF6040"), lipgloss.Color("#40A0FF")
	first := strings.Join(p.spectrumLines(30, 5), "\n")
	r.paletteStart, r.paletteEnd = r.paletteEnd, r.paletteStart
	r.rampLastW = -1
	second := strings.Join(p.spectrumLines(30, 5), "\n")
	if first == second {
		t.Fatal("spectrogram ignored changed page palette")
	}
}

func TestPlaybackBreathingDoesNotRetransmitCover(t *testing.T) {
	a, p, state, writes := newPlaybackCoverTest(t)
	configs.AppConfig.Main.PlaybackPage.EnergyBreathing = true
	configs.AppConfig.Main.PlaybackPage.ShowSpectrum = false
	provider := &playbackEnergyProvider{level: 0.8}
	p.spectrum.provider = provider
	p.mount()
	activatePageTestSymbols(t, map[string]string{"brailleBase": "⠀"})
	waitForPlaybackCover(t, p, a, state.song.Id)
	view := p.View(a)
	assertPlaybackPageDimensions(t, view, 80, 24)
	transfer := assertPlaybackCoverTransfer(t, writes.String())
	if !strings.ContainsFunc(ansi.Strip(view), func(r rune) bool { return r > 0x2800 && r <= 0x28ff }) {
		t.Fatal("audio did not draw breathing decoration")
	}
	writes.Reset()
	provider.level = 0
	// The async cover settle above renders several frames at the loud level;
	// allow enough time for the smoothed energy to visibly decay.
	time.Sleep(50 * time.Millisecond)
	quiet := p.View(a)
	if quiet == view {
		t.Fatal("breathing did not respond to silence")
	}
	if writes.Len() != 0 {
		t.Fatal("energy frame retransmitted unchanged cover")
	}
	for row, line := range strings.Split(ansi.Strip(quiet), "\n") {
		if row >= transfer.row-1 && row < transfer.row-1+p.cover.rows {
			if strings.TrimSpace(ansi.Cut(line, transfer.col-1, transfer.col-1+p.cover.cols)) != "" {
				t.Fatal("breathing painted over cover image")
			}
		}
	}
	state.song.Id++
	provider.level = 0
	p.View(a)
}

func TestPlaybackPageIndependentCoverAndTextVisibility(t *testing.T) {
	a, p, state, writes := newPlaybackCoverTest(t)
	configs.AppConfig.Main.Lyric.Cover.Show = false
	configs.AppConfig.Main.Lyric.Show = false
	configs.AppConfig.Main.Visualizer.Enable = false
	loadPlaybackLyrics(t, p, structs.LRCData{Original: "[00:00.00]独立歌词"})
	p.spectrum.provider = playbackPageSpectrumProvider{}
	p.mount()
	view := waitForPlaybackCover(t, p, a, state.song.Id)
	assertPlaybackCoverTransfer(t, writes.String())
	if !strings.Contains(ansi.Strip(view), "独立歌词") {
		t.Fatal("main lyric switch hid playback lyrics")
	}
	writes.Reset()
	configs.AppConfig.Main.PlaybackPage.ShowCover = false
	p.View(a)
	assertPlaybackCoverDeleted(t, writes.String())
	writes.Reset()
	p.View(a)
	if writes.Len() != 0 {
		t.Fatal("disabled playback cover kept writing")
	}
}

type playbackEnergyProvider struct {
	playbackPageSpectrumProvider
	level float64
	reads int
}

func (p *playbackEnergyProvider) Spectrum() player.SpectrumFrame {
	p.reads++
	var f player.SpectrumFrame
	for i := range f.Levels {
		f.Levels[i] = p.level
		f.LevelsL[i] = p.level
		f.LevelsR[i] = p.level
	}
	return f
}

func TestPlaybackPageQuitKeysQuitApp(t *testing.T) {
	for _, key := range []tea.KeyPressMsg{{Code: 'q'}, {Code: 'Q', Text: "Q"}} {
		t.Run(key.String(), func(t *testing.T) {
			a, n, _ := newPlaybackIdleTestApp(t)
			start := time.Unix(100, 0)
			tick := a.MustMain().Msg()
			n.filterPlaybackIdle(tick, start)
			a.Update(n.filterPlaybackIdle(tick, start.Add(time.Minute)))
			_, cmd := a.Update(key)
			if cmd == nil {
				t.Fatal("q did not quit")
			}
			if _, ok := cmd().(tea.QuitMsg); !ok {
				t.Fatalf("q returned %T instead of quitting", cmd())
			}
		})
	}
}

func TestPlaybackEscapeRestoresMenuAndIdleDelay(t *testing.T) {
	a, n, _ := newPlaybackIdleTestApp(t)
	start := time.Unix(100, 0)
	tick := a.MustMain().Msg()
	n.filterPlaybackIdle(tick, start)
	a.Update(n.filterPlaybackIdle(tick, start.Add(time.Minute)))
	before := time.Now()
	a.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if a.CurPage() != a.MustMain() {
		t.Fatal("Esc did not restore menu")
	}
	if n.playbackIdle.lastActivity.Before(before) {
		t.Fatal("Esc did not reset idle delay")
	}
	if _, entered := n.filterPlaybackIdle(tick, n.playbackIdle.lastActivity.Add(time.Second)).(enterPlaybackPageMsg); entered {
		t.Fatal("Esc immediately reopened playback")
	}
}

func TestPlaybackPausedBreathingFreezesWithoutResize(t *testing.T) {
	a, p, state, writes := newPlaybackCoverTest(t)
	configs.AppConfig.Main.PlaybackPage.EnergyBreathing = true
	configs.AppConfig.Main.FrameRate = 5
	source := &playbackEnergyProvider{level: 0.8}
	p.spectrum.provider = source
	p.mount()
	p.View(a)
	writes.Reset()

	state.status = types.Paused
	view := p.View(a)
	if view != p.View(a) {
		t.Fatal("paused visual output kept animating")
	}
	if source.reads != 1 || writes.Len() != 0 {
		t.Fatal("pause animated or resized cover")
	}
	assertPlaybackPageDimensions(t, view, a.WindowWidth(), a.WindowHeight())
}

func TestPlaybackTerminalCellReportsAreRetainedAcrossPages(t *testing.T) {
	a, n, _ := newPlaybackIdleTestApp(t)
	n.filterPlaybackIdle(uv.CellSizeEvent{Width: 10, Height: 25}, time.Unix(100, 0))
	p := n.playbackPage(a.MustMain())
	if n.terminalCellWidth != 10 || n.terminalCellHeight != 25 {
		t.Fatal("page discarded terminal cell geometry")
	}
	p.Update(uv.CellSizeEvent{Width: 0, Height: 0}, a)
	if n.terminalCellWidth != 10 || n.terminalCellHeight != 25 {
		t.Fatal("invalid terminal report replaced known dimensions")
	}
}

func TestPlaybackLyricRowsExposeSeekTargets(t *testing.T) {
	_, f, state := newPlaybackPageTest(t)
	state.passed = 16 * time.Second
	loadPlaybackLyrics(t, f, structs.LRCData{Original: "[00:15.00]这一句\n[00:20.00]下一句"})
	f.netease.lyricService = f.lyrics
	renderer := NewLyricRenderer(f.netease, f.lyrics, true)
	lines, targets := f.netease.renderPlaybackLyricRows(renderer, 7, state.PassedTime().Milliseconds())
	if len(lines) != 7 || len(targets) != 7 {
		t.Fatalf("rendered %d lines and %d targets, want 7", len(lines), len(targets))
	}
	want := map[time.Duration]string{15 * time.Second: "这一句", 20 * time.Second: "下一句"}
	blank := false
	for i, target := range targets {
		text, ok := want[target]
		if !ok {
			blank = blank || target < 0
			continue
		}
		if !strings.Contains(ansi.Strip(lines[i]), text) {
			t.Fatalf("row %d target %v rendered %q, want %q", i, target, ansi.Strip(lines[i]), text)
		}
		delete(want, target)
	}
	if len(want) != 0 {
		t.Fatalf("missing lyric targets: %v in %v", want, targets)
	}
	if !blank {
		t.Fatal("blank rows must not expose seek targets")
	}
}
