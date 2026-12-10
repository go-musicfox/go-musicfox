package ui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/anhoder/foxful-cli/model"
	"github.com/anhoder/foxful-cli/style"
	"github.com/charmbracelet/x/ansi"

	"github.com/go-musicfox/go-musicfox/internal/lyric"
	audio "github.com/go-musicfox/go-musicfox/internal/player"
	"github.com/go-musicfox/go-musicfox/internal/playlist"
	control "github.com/go-musicfox/go-musicfox/internal/remote_control"
	"github.com/go-musicfox/go-musicfox/internal/structs"
	"github.com/go-musicfox/go-musicfox/internal/types"
	_struct "github.com/go-musicfox/go-musicfox/utils/struct"
)

// This queue has no persistence or background workers.
type chapterTestQueue struct {
	playlist.PlaylistManager
	song structs.Song
}

func (q chapterTestQueue) GetCurrentSong() (structs.Song, error) { return q.song, nil }
func (q chapterTestQueue) GetPlaylist() []structs.Song           { return []structs.Song{q.song} }
func (chapterTestQueue) GetCurrentIndex() int                    { return 0 }
func (chapterTestQueue) GetPlayMode() types.Mode                 { return types.PmOrdered }

type chapterTestAudio struct {
	audio.Player
	music   audio.URLMusic
	state   types.State
	passed  time.Duration
	seeks   int
	resumes int
}

func (p *chapterTestAudio) CurMusic() audio.URLMusic  { return p.music }
func (p *chapterTestAudio) State() types.State        { return p.state }
func (p *chapterTestAudio) PassedTime() time.Duration { return p.passed }
func (*chapterTestAudio) Volume() int                 { return 50 }
func (p *chapterTestAudio) Seek(d time.Duration)      { p.passed = d; p.seeks++ }
func (p *chapterTestAudio) Resume()                   { p.state = types.Playing; p.resumes++ }

type chapterTestRemote struct {
	info   control.PlayingInfo
	seek   time.Duration
	events int
}

func (r *chapterTestRemote) SetPlayingInfo(info control.PlayingInfo) { r.info = info }
func (*chapterTestRemote) SetPosition(time.Duration)                 {}
func (r *chapterTestRemote) EmitSeeked(d time.Duration)              { r.seek = d; r.events++ }
func (*chapterTestRemote) Release()                                  {}

func newChapterTestPage(t *testing.T) (*model.App, *podcastChaptersPage, *chapterTestAudio, *chapterTestRemote) {
	t.Helper()
	a, n := newFormPageTestApp(t)
	song := structs.Song{Id: 42, DjRadioEpisodeId: 99, Name: "测试节目", Duration: 12 * time.Minute}
	engine := &chapterTestAudio{music: audio.URLMusic{Song: song}, state: types.Playing}
	remote := &chapterTestRemote{}
	n.player = &Player{
		netease: n, Player: engine, stateHandler: remote,
		playlistManager: chapterTestQueue{song: song}, lyricService: lyric.NewService(nil, false, 0, false),
	}
	p := newPodcastChaptersPage(n, song)
	p.started, p.loading = true, false
	p.chapters = []structs.PodcastChapter{{Title: "开场", Start: 35 * time.Second}, {Title: "进入主题", Start: 118 * time.Second}}
	return a, p, engine, remote
}

func TestPodcastChaptersClickAndEnterSeek(t *testing.T) {
	for _, paused := range []bool{false, true} {
		for _, click := range []bool{false, true} {
			t.Run(fmt.Sprintf("paused=%t/click=%t", paused, click), func(t *testing.T) {
				a, p, engine, remote := newChapterTestPage(t)
				if paused {
					engine.state = types.Paused
				}
				p.View(a)
				if click {
					p.Update(tea.MouseClickMsg{X: p.listX + 8, Y: p.listTop + 1, Button: tea.MouseLeft}, a)
				} else {
					p.Update(tea.KeyPressMsg{Code: tea.KeyDown}, a)
					p.Update(tea.KeyPressMsg{Code: tea.KeyEnter}, a)
				}
				if engine.seeks != 1 || engine.passed != 118*time.Second || remote.seek != engine.passed || remote.events != 1 {
					t.Fatalf("seek engine=%+v remote=%+v", engine, remote)
				}
				if engine.state != types.Playing || (engine.resumes == 1) != paused || remote.info.State != types.Playing || remote.info.PassedDuration != engine.passed {
					t.Fatalf("playback did not resume/synchronize: engine=%+v remote=%+v", engine, remote)
				}
				if !strings.Contains(ansi.Strip(p.View(a)), "已定位到 01:58") {
					t.Fatal("successful seek has no visible feedback")
				}
			})
		}
	}
}

func TestPodcastChaptersHoverAndFirstChapter(t *testing.T) {
	a, p, engine, _ := newChapterTestPage(t)
	p.chapters[0].Start = 0
	p.View(a)
	p.Update(tea.MouseMotionMsg{X: p.listX + 7, Y: p.listTop + 1}, a)
	if p.hovered != 1 || engine.seeks != 0 {
		t.Fatal("hover must identify the chapter without seeking")
	}
	p.Update(tea.MouseClickMsg{X: p.listX + 7, Y: p.listTop + 1, Button: tea.MouseLeft}, a)
	p.Update(tea.KeyPressMsg{Code: tea.KeyUp}, a)
	p.Update(tea.KeyPressMsg{Code: tea.KeyEnter}, a)
	if engine.passed != 0 || engine.seeks != 2 {
		t.Fatalf("first chapter could not seek to zero: %+v", engine)
	}
	p.Update(tea.MouseMotionMsg{X: p.backX, Y: p.backRow}, a)
	if !p.backHovered || p.hovered != -1 {
		t.Fatal("back hover was not distinguished from an in-place chapter action")
	}
}

func TestPodcastChaptersRejectUnsafeSeek(t *testing.T) {
	for _, scenario := range []string{"other track", "other episode", "queue only", "stopped", "unknown duration", "negative duration", "negative chapter", "at end", "past end", "no player"} {
		t.Run(scenario, func(t *testing.T) {
			a, p, engine, remote := newChapterTestPage(t)
			want := "请先播放该节目"
			switch scenario {
			case "other track":
				engine.music.Id++
			case "other episode":
				engine.music.DjRadioEpisodeId++
			case "queue only":
				engine.music = audio.URLMusic{}
			case "stopped":
				engine.state = types.Stopped
			case "unknown duration", "negative duration":
				engine.music.Duration = 0
				if scenario == "negative duration" {
					engine.music.Duration = -time.Second
				}
				want = "时长未知"
			case "negative chapter":
				p.chapters[0].Start = -time.Second
				want = "超出节目时长"
			case "at end", "past end":
				p.chapters[0].Start = engine.music.Duration
				if scenario == "past end" {
					p.chapters[0].Start += time.Second
				}
				want = "超出节目时长"
			case "no player":
				p.netease.player = nil
			}
			p.Update(tea.KeyPressMsg{Code: tea.KeyEnter}, a)
			if engine.seeks != 0 || engine.resumes != 0 || remote.events != 0 || !strings.Contains(p.tips, want) {
				t.Fatalf("unsafe seek: engine=%+v remote=%+v tips=%q", engine, remote, p.tips)
			}
		})
	}
}

func TestPodcastChaptersMultiroomRejectsSeek(t *testing.T) {
	a, n, engine := newMultiroomControlTestApp(t)
	p := newPodcastChaptersPage(n, structs.Song{Id: 1, DjRadioEpisodeId: 99})
	p.chapters = []structs.PodcastChapter{{Title: "开场", Start: time.Second}}
	p.Update(tea.KeyPressMsg{Code: tea.KeyEnter}, a)
	if len(engine.calls) != 0 || !strings.Contains(p.tips, "多人听歌房") {
		t.Fatalf("room seek was not rejected: calls=%v tips=%q", engine.calls, p.tips)
	}
}

func TestPodcastChaptersScrollResizeAndReturn(t *testing.T) {
	a, p, engine, _ := newChapterTestPage(t)
	for i := range 80 {
		p.chapters = append(p.chapters, structs.PodcastChapter{Title: fmt.Sprintf("章节 %d 中文长标题", i), Start: time.Duration(i+120) * time.Second})
	}
	p.View(a)
	p.Update(tea.MouseWheelMsg{Button: tea.MouseWheelDown}, a)
	if p.offset != 3 || p.selected != 0 {
		t.Fatalf("wheel offset=%d selected=%d", p.offset, p.selected)
	}
	for _, size := range []tea.WindowSizeMsg{{Width: 32, Height: 12}, {Width: 120, Height: 30}, {Width: 8, Height: 4}, {Width: 1, Height: 1}, {Width: 80, Height: 24}} {
		a.Update(size)
		p.Update(size, a)
		p.Update(tea.MouseClickMsg{X: p.listX, Y: p.listTop, Button: tea.MouseLeft}, a)
		if engine.seeks != 0 {
			t.Fatal("stale resize hitbox performed a seek")
		}
		view := ansi.Strip(p.View(a))
		lines := strings.Split(view, "\n")
		if len(lines) != size.Height {
			t.Fatalf("%dx%d rendered %d rows: %q", size.Width, size.Height, len(lines), view)
		}
		for _, line := range lines {
			if ansi.StringWidth(line) > size.Width {
				t.Fatalf("row exceeds %d columns: %q", size.Width, line)
			}
		}
	}
	p.Update(tea.KeyPressMsg{Code: tea.KeyEnd}, a)
	p.View(a)
	if p.chapterAt(p.listX, p.listTop+p.listHeight-1) != len(p.chapters)-1 {
		t.Fatal("keyboard selection did not scroll the last chapter into view")
	}
	p.Update(tea.MouseClickMsg{X: p.listX + p.listWidth, Y: p.listTop, Button: tea.MouseLeft}, a)
	p.Update(tea.MouseClickMsg{X: p.listX, Y: p.listTop, Button: tea.MouseRight}, a)
	if engine.seeks != 0 {
		t.Fatal("outside/right click sought playback")
	}
	for _, msg := range []tea.Msg{tea.KeyPressMsg{Code: tea.KeyEscape}, tea.MouseClickMsg{X: p.backX, Y: p.backRow, Button: tea.MouseLeft}} {
		next, _ := p.Update(msg, a)
		if next != a.MustMain() {
			t.Fatalf("return stayed on %T", next)
		}
	}
}

func TestPodcastChaptersLoadingEmptyErrorAndSanitizing(t *testing.T) {
	a, p, _, _ := newChapterTestPage(t)
	p.started, p.loading, p.chapters = false, true, nil
	_, cmd := p.Update(p.Msg(), a)
	if cmd == nil || !strings.Contains(ansi.Strip(p.View(a)), "正在加载") {
		t.Fatal("first tick must schedule a fetch without blocking the loading view")
	}
	if _, again := p.Update(p.Msg(), a); again != nil {
		t.Fatal("render tick scheduled a duplicate fetch")
	}
	p.Update(podcastChaptersLoadedMsg{page: p, code: _struct.Success}, a)
	if !strings.Contains(ansi.Strip(p.View(a)), "暂无官方章节") {
		t.Fatal("empty chapters have no returnable state")
	}
	p.Update(podcastChaptersLoadedMsg{page: p, code: _struct.NetworkError}, a)
	if !strings.Contains(ansi.Strip(p.View(a)), "网络异常") {
		t.Fatal("failed chapters have no recovery message")
	}
	p.song.Name = "节目\x1b[2J\x00标题\n第二行"
	p.Update(podcastChaptersLoadedMsg{page: p, code: _struct.Success, chapters: []structs.PodcastChapter{{Title: "章节\x1b[4m标题\x1b[0m\n续", Start: time.Second}}}, a)
	previous := style.CurrentStyleSet()
	t.Cleanup(func() { style.SetStyleSet(previous) })
	ss := previous
	ss.MenuItem, ss.MenuItemHover, ss.SelectedItem = ss.MenuItem.Underline(true), ss.MenuItemHover.Underline(true), ss.SelectedItem.Underline(true)
	style.SetStyleSet(ss)
	view := p.View(a)
	if strings.Contains(view, "\x1b[2J") || strings.Contains(view, "\x00") || !strings.Contains(ansi.Strip(view), "章节标题 续") {
		t.Fatalf("chapter title was not sanitized: %q", view)
	}
	if strings.Contains(strings.Split(view, "\n")[p.listTop], "[4m") || strings.Contains(strings.Split(view, "\n")[p.listTop], ";4m") {
		t.Fatal("in-place chapter action was rendered as an underlined navigation link")
	}
}

func TestPodcastChaptersEntryDefersNavigation(t *testing.T) {
	a, n := newFormPageTestApp(t)
	if page := openPodcastChaptersPage(n, structs.Song{Id: 42, DjRadioEpisodeId: 99}); page != nil {
		t.Fatalf("entry navigated before the deferred loading frame: %T", page)
	}
	a.Update(a.MustMain().Msg())
	if _, ok := a.CurPage().(*podcastChaptersPage); !ok {
		t.Fatalf("deferred entry landed on %T", a.CurPage())
	}
}
