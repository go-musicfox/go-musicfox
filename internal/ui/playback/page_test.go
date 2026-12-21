package playback

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/anhoder/foxful-cli/model"
	"github.com/anhoder/foxful-cli/style"
	"github.com/charmbracelet/x/ansi"

	"github.com/go-musicfox/go-musicfox/internal/configs"
	"github.com/go-musicfox/go-musicfox/internal/lyric"
	"github.com/go-musicfox/go-musicfox/internal/player"
	"github.com/go-musicfox/go-musicfox/internal/structs"
	"github.com/go-musicfox/go-musicfox/internal/symbol"
	"github.com/go-musicfox/go-musicfox/internal/types"
)

type playbackPageTestState struct {
	song   structs.Song
	passed time.Duration
	status types.State
}

func (s *playbackPageTestState) CurSong() structs.Song     { return s.song }
func (*playbackPageTestState) CurSongIndex() int           { return 0 }
func (s *playbackPageTestState) PassedTime() time.Duration { return s.passed }
func (s *playbackPageTestState) State() types.State        { return s.status }
func (*playbackPageTestState) Volume() int                 { return 65 }
func (*playbackPageTestState) Mode() types.Mode            { return types.PmListLoop }
func (s *playbackPageTestState) Playlist() []structs.Song  { return []structs.Song{s.song} }

type playbackPageLyricFetcher struct{ data structs.LRCData }

func (f playbackPageLyricFetcher) GetLyric(context.Context, structs.Song) (structs.LRCData, error) {
	return f.data, nil
}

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

func newPlaybackPageTest(t *testing.T) (*model.App, *Page, *playbackPageTestState) {
	t.Helper()
	app := newPlaybackTestApp(t)
	configs.AppConfig.Main.PlaybackPage = configs.PlaybackPageConfig{
		Enable: true, ShowSongInfo: true, ShowPlaybackStatus: true,
		ShowCover: true, ShowLyrics: true, ShowSpectrum: true, ShowProgress: true,
	}
	previousStyle := style.CurrentStyleSet()
	style.SetStyleSet(style.DefaultStyleSet())
	t.Cleanup(func() { style.SetStyleSet(previousStyle) })
	state := &playbackPageTestState{
		song: structs.Song{
			Id:       1,
			Name:     "此刻的歌",
			Artists:  []structs.Artist{{Name: "真实歌手"}},
			Album:    structs.Album{Name: "真实专辑"},
			Duration: 3 * time.Minute,
		},
		passed: 17 * time.Second,
		status: types.Playing,
	}
	var cellWidth, cellHeight int
	p := New(Dependencies{
		State:       state,
		Visualizer:  &playbackTestVisualizer{},
		WindowSize:  func() (int, int) { return app.WindowWidth(), app.WindowHeight() },
		CellSize:    func() (int, int) { return cellWidth, cellHeight },
		SetCellSize: func(w, h int) { cellWidth, cellHeight = w, h },
	}, app.MustMain())
	p.deps.RenderLyrics = func(count int, passedMs int64) ([]string, []time.Duration) {
		return p.stageLyricLines(count), append([]time.Duration(nil), p.lyricTargets...)
	}
	return app, p, state
}

func loadPlaybackLyrics(t *testing.T, p *Page, data structs.LRCData) {
	t.Helper()
	svc := lyric.NewService(playbackPageLyricFetcher{data: data}, true, 0, false)
	svc.EnableYRC(true)
	song := p.state.CurSong()
	loadID := svc.BeginSong(song.Id)
	loaded, err := svc.SetSong(context.Background(), song, loadID)
	if err != nil || !loaded {
		t.Fatalf("SetSong() = loaded %v, error %v", loaded, err)
	}
	svc.UpdatePosition(p.state.PassedTime())
	p.lyrics.lyricService = svc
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

func TestPlaybackPageShowsLiveSongAndLyrics(t *testing.T) {
	app, p, state := newPlaybackPageTest(t)
	loadPlaybackLyrics(t, p, structs.LRCData{
		Original:   "[00:00.00]开场\n[00:15.00]现在唱的这一句\n[00:20.00]下一句",
		Translated: "[00:15.00]Current line",
	})
	plain := ansi.Strip(p.View(app))
	for _, want := range []string{"此刻的歌", "真实歌手", "真实专辑", "现在唱的这一句", "Current line", "00:17 / 03:00", "列表循环", "65%"} {
		if !strings.Contains(plain, want) {
			t.Errorf("missing live playback content %q:\n%s", want, plain)
		}
	}
	state.song = structs.Song{Id: 2, Name: "切换后的歌", Artists: []structs.Artist{{Name: "另一位歌手"}}, Album: structs.Album{Name: "另一张专辑"}, Duration: time.Minute}
	state.passed = 2 * time.Second
	loadPlaybackLyrics(t, p, structs.LRCData{Original: "[00:00.00]新歌歌词"})
	plain = ansi.Strip(p.View(app))
	for _, want := range []string{"切换后的歌", "另一位歌手", "另一张专辑", "新歌歌词", "00:02 / 01:00"} {
		if !strings.Contains(plain, want) {
			t.Errorf("song change did not update %q:\n%s", want, plain)
		}
	}
	for _, stale := range []string{"此刻的歌", "真实歌手", "真实专辑", "现在唱的这一句"} {
		if strings.Contains(plain, stale) {
			t.Errorf("song change retained stale %q", stale)
		}
	}
}

func TestPlaybackPageUsesYRCBeforeLRCAndUpdatesHighlight(t *testing.T) {
	app, p, state := newPlaybackPageTest(t)
	state.passed = 250 * time.Millisecond
	loadPlaybackLyrics(t, p, structs.LRCData{
		Original: "[00:00.00]不应显示的普通歌词",
		Yrc:      "[0,2000](0,1000,0)逐(1000,1000,0)字",
	})
	before := p.View(app)
	if plain := ansi.Strip(before); !strings.Contains(plain, "逐字") || strings.Contains(plain, "不应显示的普通歌词") {
		t.Fatalf("YRC did not take precedence:\n%s", plain)
	}
	state.passed = 750 * time.Millisecond
	p.lyrics.lyricService.UpdatePosition(state.passed)
	after := p.View(app)
	if !strings.Contains(ansi.Strip(after), "逐字") {
		t.Fatal("YRC text disappeared while progressing")
	}
	if before == after {
		t.Fatal("word highlighting did not advance with playback time")
	}
}

func TestPlaybackPageEmptySourcesAndUnknownDuration(t *testing.T) {
	app, p, state := newPlaybackPageTest(t)
	state.song.Duration = 0
	state.song.DirectURL = "https://radio.invalid/live"
	state.passed = 71 * time.Second
	plain := ansi.Strip(p.View(app))
	for _, want := range []string{"暂无歌词", "当前播放源不支持频谱", "01:11 / 直播"} {
		if !strings.Contains(plain, want) {
			t.Errorf("missing empty/live state %q:\n%s", want, plain)
		}
	}
	if strings.Contains(plain, "00:00 / 00:00") {
		t.Fatal("unknown duration rendered a finite empty track")
	}
	state.song.Duration = time.Minute
	state.passed = 2 * time.Minute
	if !strings.Contains(ansi.Strip(p.View(app)), "01:00 / 01:00") {
		t.Fatal("finite elapsed time was not clamped to track duration")
	}
	state.passed = -time.Second
	if !strings.Contains(ansi.Strip(p.View(app)), "00:00 / 01:00") {
		t.Fatal("negative elapsed time was not clamped")
	}
}

func TestPlaybackPageResizesWithoutOverflowAndPrioritizesSongAndTime(t *testing.T) {
	app, p, state := newPlaybackPageTest(t)
	state.song.Name = strings.Repeat("超长中文歌名", 60) + "\x1b[31m\n\t尾"
	state.song.Artists[0].Name = strings.Repeat("歌手", 60)
	state.song.Album.Name = strings.Repeat("专辑", 60)
	loadPlaybackLyrics(t, p, structs.LRCData{Original: "[00:00.00]" + strings.Repeat("超长歌词", 80)})
	for _, size := range [][2]int{{100, 30}, {31, 12}, {8, 5}, {1, 1}, {35, 2}, {0, 0}, {80, 24}} {
		msg := tea.WindowSizeMsg{Width: size[0], Height: size[1]}
		_, _ = app.Update(msg)
		next, _ := p.Update(msg, app)
		if next != p {
			t.Fatal("resize woke the playback page")
		}
		lines := assertPlaybackPageDimensions(t, p.View(app), size[0], size[1])
		if size[1] == 2 {
			if !strings.Contains(lines[0], "超长中文歌名") || p.buttonY != 1 || p.buttonWidth == 0 {
				t.Fatalf("small terminal lost song or collapse button: %q", lines)
			}
		}
	}
}

func TestPlaybackPageCollapseButtonRestartsBackPage(t *testing.T) {
	for _, input := range []string{"keyboard", "mouse"} {
		t.Run(input, func(t *testing.T) {
			app, p, _ := newPlaybackPageTest(t)
			back := &playbackPageBackProbe{}
			p.back = back
			p.View(app)
			var msg tea.Msg = tea.MouseClickMsg{X: p.buttonX, Y: p.buttonY, Button: tea.MouseLeft}
			if input == "keyboard" {
				p.Update(tea.KeyPressMsg{Code: tea.KeyTab}, app)
				msg = tea.KeyPressMsg{Code: tea.KeyEnter}
			}
			next, cmd := p.Update(msg, app)
			if next != back || cmd == nil {
				t.Fatalf("collapse returned %T, cmd present %t", next, cmd != nil)
			}
			if back.updates != 0 || back.messages != 0 {
				t.Fatal("collapse forwarded input or synchronously called back.Msg")
			}
			// Sequence is deliberately opaque to callers, but its commands can be
			// executed individually without a running Program or blocking Send.
			sequence := reflect.ValueOf(cmd())
			var resized, refreshed bool
			for i := range sequence.Len() {
				command := sequence.Index(i).Interface().(tea.Cmd)
				result := command()
				switch result := result.(type) {
				case tea.WindowSizeMsg:
					resized = result.Width == app.WindowWidth() && result.Height == app.WindowHeight()
				case playbackPageBackMsg:
					refreshed = true
				}
			}
			if !resized || !refreshed || back.updates != 0 {
				t.Fatalf("wake did not restore back layout/message, or replayed input: resize=%t refresh=%t updates=%d", resized, refreshed, back.updates)
			}
		})
	}
}

type playbackPageBackMsg struct{}
type playbackPageBackProbe struct{ updates, messages int }

func (*playbackPageBackProbe) Type() model.PageType             { return "playback_test_back" }
func (*playbackPageBackProbe) IgnoreQuitKeyMsg(tea.KeyMsg) bool { return false }
func (p *playbackPageBackProbe) Msg() tea.Msg {
	p.messages++
	return playbackPageBackMsg{}
}
func (*playbackPageBackProbe) View(*model.App) string { return "" }
func (p *playbackPageBackProbe) Update(tea.Msg, *model.App) (model.Page, tea.Cmd) {
	p.updates++
	return p, nil
}

func TestPlaybackPageQuitAndPauseReturn(t *testing.T) {
	app, p, state := newPlaybackPageTest(t)
	for _, key := range []tea.KeyPressMsg{{Code: 'q'}, {Code: 'Q', Text: "Q"}} {
		if p.IgnoreQuitKeyMsg(key) {
			t.Errorf("%s must keep the global quit behavior", key.String())
		}
	}
	ctrlC := tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}
	if p.IgnoreQuitKeyMsg(ctrlC) {
		t.Fatal("ctrl+c must keep the global quit behavior")
	}
	loadPlaybackLyrics(t, p, structs.LRCData{Original: "[00:15.00]暂停后保留的歌词"})
	for _, status := range []types.State{types.Playing, types.Paused, types.Stopped} {
		state.status = status
		next, _ := p.Update(struct{}{}, app)
		if next != p {
			t.Fatalf("state %v did not retain the playback page", status)
		}
		plain := ansi.Strip(p.View(app))
		for _, want := range []string{state.song.Name, "暂停后保留的歌词", "00:17 / 03:00"} {
			if !strings.Contains(plain, want) {
				t.Errorf("state %v lost playback content %q:\n%s", status, want, plain)
			}
		}
	}
	for _, status := range []types.State{types.Interrupted} {
		state.status = status
		next, cmd := p.Update(struct{}{}, app)
		if next != p.back || cmd == nil {
			t.Errorf("state %v did not restore the previous page", status)
		}
	}
	state.status = types.Playing
	cmd := p.Init(app)
	if cmd == nil {
		t.Fatal("page initialization did not schedule its independent refresh")
	}
	next, feedback := p.Update(p.Msg(), app)
	if next != p || feedback == nil || !p.controlFlashes[controlToggle] {
		t.Fatal("resuming did not provide playback feedback")
	}
	if _, duplicate := p.Update(app.MustMain().Msg(), app); duplicate != nil {
		t.Fatal("background rerender started a duplicate animation timer")
	}
	state.status = types.Stopped
	next, stopCmd := p.Update(playbackTickMsg{page: p, generation: p.generation}, app)
	if next != p || stopCmd == nil || !p.tickPending {
		t.Fatal("transition stopped state unexpectedly closed playback page")
	}
	state.status = types.Playing
	p.back = nil
	next, _ = p.collapse(app)
	if next != app.MustMain() {
		t.Fatal("missing back page did not fall back to main")
	}
	if _, stale := p.Update(playbackTickMsg{page: p, generation: p.generation - 1}, app); stale != nil {
		t.Fatal("stale playback timer scheduled another refresh after wake")
	}
}

func TestPlaybackPageCentersContentAndHonorsSymbolPreset(t *testing.T) {
	app, p, _ := newPlaybackPageTest(t)
	previous := symbol.CurrentPreset()
	t.Cleanup(func() { symbol.SetPreset(previous) })
	for _, preset := range []symbol.Preset{symbol.Unicode, symbol.ASCII, symbol.NerdFont} {
		symbol.SetPreset(preset)
		lines := assertPlaybackPageDimensions(t, p.View(app), 80, 24)
		for _, metadata := range []struct {
			key  symbol.Key
			text string
		}{{symbol.Song, "此刻的歌"}, {symbol.Artist, "真实歌手"}, {symbol.Album, "真实专辑"}} {
			found := false
			for _, line := range lines {
				if !strings.Contains(line, symbol.Get(metadata.key)+" "+metadata.text) {
					continue
				}
				found = true
				want := symbol.Get(symbol.Song) + " 此刻的歌 " + symbol.Get(symbol.Dot) + " " + symbol.Get(symbol.Artist) + " 真实歌手 " + symbol.Get(symbol.Dot) + " " + symbol.Get(symbol.Album) + " 真实专辑"
				if strings.TrimSpace(line) != want {
					t.Fatalf("%s metadata not grouped in one row: %q", preset, line)
				}
				left := ansi.StringWidth(line) - ansi.StringWidth(strings.TrimLeft(line, " "))
				right := ansi.StringWidth(line) - ansi.StringWidth(strings.TrimRight(line, " "))
				if left-right > 1 || right-left > 1 {
					t.Fatalf("%s content was not centered: %q", preset, line)
				}
			}
			if !found {
				t.Fatalf("%s metadata missing icon: %q", preset, metadata.text)
			}
		}
	}
}

func TestPlaybackPageFillsExplicitAppBackground(t *testing.T) {
	app, p, _ := newPlaybackPageTest(t)
	background := lipgloss.Color("#FAF0C8")
	withAppBackgroundTheme(t, background)
	loadPlaybackLyrics(t, p, structs.LRCData{
		Original: "[00:00.00]歌词背景",
		Yrc:      "[0,30000](0,15000,0)歌词(15000,15000,0)背景",
	})
	for _, visualizerStyle := range []string{"none", "bar", "spectrogram"} {
		configs.AppConfig.Main.Visualizer.Style = visualizerStyle
		if visualizerStyle != "none" {
			p.deps.Spectrum = playbackPageSpectrumProvider{}
		}
		for _, size := range [][2]int{{80, 24}, {17, 8}, {3, 2}} {
			_, _ = app.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
			assertPageBackground(t, p.View(app), size[0], size[1], background)
		}
	}
}

type toggleablePlaybackSpectrumProvider struct {
	playbackPageSpectrumProvider
	available bool
}

func (p *toggleablePlaybackSpectrumProvider) SpectrumAvailable() bool { return p.available }

func TestPlaybackPageRespectsSpectrumAvailabilityProvider(t *testing.T) {
	app, p, _ := newPlaybackPageTest(t)
	provider := &toggleablePlaybackSpectrumProvider{available: false}
	p.deps.Spectrum = provider

	if p.hasSpectrum() {
		t.Fatal("hasSpectrum() = true when SpectrumAvailable() is false, want false")
	}
	if view := ansi.Strip(p.View(app)); !strings.Contains(view, "当前播放源不支持频谱") {
		t.Fatalf("unavailable spectrum view missing fallback hint: %q", view)
	}

	provider.available = true
	if !p.hasSpectrum() {
		t.Fatal("hasSpectrum() = false when SpectrumAvailable() is true, want true")
	}
	if view := ansi.Strip(p.View(app)); strings.Contains(view, "当前播放源不支持频谱") {
		t.Fatalf("available spectrum view unexpectedly showed fallback hint: %q", view)
	}
}
