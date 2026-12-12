package playback

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/go-musicfox/go-musicfox/internal/configs"
	playback "github.com/go-musicfox/go-musicfox/internal/playback"
	"github.com/go-musicfox/go-musicfox/internal/structs"
	"github.com/go-musicfox/go-musicfox/internal/symbol"
)

func TestPlaybackLyricStageContentTranslationAndHierarchy(t *testing.T) {
	_, p, state := newPlaybackPageTest(t)
	configs.AppConfig.Main.PlaybackPage.LyricStage = true
	state.passed = 22 * time.Second
	loadPlaybackLyrics(t, p, structs.LRCData{
		Original:   "[00:00.00]遥远过去\n[00:10.00]上一句\n[00:20.00]正在唱\n[00:30.00]下一句\n[00:40.00]遥远未来",
		Translated: "[00:20.00]Singing now",
	})
	lines := p.stageLyricLines(7)
	for i, want := range []string{"遥远过去", "上一句", "正在唱", "[Singing now]", "下一句", "遥远未来", ""} {
		if got := ansi.Strip(lines[i]); got != want {
			t.Errorf("row %d = %q, want %q", i, got, want)
		}
		if want == "" {
			continue
		}
		cell := formStyledScreen(lines[i]).CellAt(0, 0)
		if got := cell.Style.Attrs&uv.AttrBold != 0; got != (i == 2) {
			t.Errorf("row %d bold = %v, want %v", i, got, i == 2)
		}
	}
	near := formStyledScreen(lines[1]).CellAt(0, 0).Style.Fg
	far := formStyledScreen(lines[0]).CellAt(0, 0).Style.Fg
	if playback.SameColor(near, far) {
		t.Fatal("near and distant context have the same emphasis")
	}
	p.lyrics.lyricService.EnableTranslation(false)
	if got := ansi.Strip(p.stageLyricLines(1)[0]); got != "正在唱" {
		t.Fatalf("disabled translation remains visible: %q", got)
	}
}

func TestPlaybackLyricStageYRCUsesWordTimesAndTranslation(t *testing.T) {
	_, p, state := newPlaybackPageTest(t)
	configs.AppConfig.Main.PlaybackPage.LyricStage = true
	state.passed = 250 * time.Millisecond
	loadPlaybackLyrics(t, p, structs.LRCData{
		Original:   "[00:00.00]逐字\n[00:03.00]后句",
		Translated: "[00:00.00]Word by word",
		Yrc:        "[0,2000](0,1000,0)逐(1000,1000,0)字\n[3000,1000](3000,1000,0)后句",
	})
	before := p.stageLyricLines(2)[0]
	if got := ansi.Strip(before); got != "逐字" || ansi.Strip(p.lyrics.lyrics[1]) != "[Word by word]" {
		t.Fatalf("YRC content or translation = %q", got)
	}
	screen := formStyledScreen(before)
	if playback.SameColor(screen.CellAt(0, 0).Style.Fg, screen.CellAt(2, 0).Style.Fg) {
		t.Fatal("active word and future word have the same color")
	}
	state.passed = 750 * time.Millisecond
	after := p.stageLyricLines(2)[0]
	if before == after || ansi.Strip(after) != ansi.Strip(before) {
		t.Fatal("YRC word progress did not change color while preserving text")
	}
	state.passed = 1500 * time.Millisecond
	advanced := p.stageLyricLines(2)[0]
	assertCellForeground(t, formStyledScreen(advanced).CellAt(0, 0), p.accentColor())
	if playback.SameColor(formStyledScreen(advanced).CellAt(2, 0).Style.Fg, p.accentColor()) {
		t.Fatal("second word completed before its own end timestamp")
	}
	p.lyrics.lyricService.EnableTranslation(false)
	if got := ansi.Strip(p.stageLyricLines(1)[0]); got != "逐字" {
		t.Fatalf("YRC ignored translation visibility: %q", got)
	}
}

func TestPlaybackLyricStageLRCStableColorAndOffset(t *testing.T) {
	_, p, state := newPlaybackPageTest(t)
	configs.AppConfig.Main.PlaybackPage.LyricStage = true
	state.passed = time.Second
	loadPlaybackLyrics(t, p, structs.LRCData{
		Original: "[00:00.00]普通歌词色扫\n[00:10.00]另一句",
	})
	before := p.stageLyricLines(1)[0]
	state.passed = 8 * time.Second
	after := p.stageLyricLines(1)[0]
	if before != after || ansi.Strip(before) != "普通歌词色扫" || ansi.Strip(after) != "普通歌词色扫" {
		t.Fatal("LRC current line changed its reading color over time")
	}
	p.lyrics.lyricService.SetOffset(3 * time.Second)
	if got := ansi.Strip(p.stageLyricLines(1)[0]); got != "另一句" {
		t.Fatalf("positive LRC offset selected %q, want next line", got)
	}
	p.lyrics.lyricService.SetOffset(-3 * time.Second)
	if got := ansi.Strip(p.stageLyricLines(1)[0]); got != "普通歌词色扫" {
		t.Fatalf("negative LRC offset selected %q, want earlier line", got)
	}
	state.passed = time.Minute
	if got := ansi.Strip(p.stageLyricLines(1)[0]); got != "另一句" {
		t.Fatalf("final LRC line invented an endless countdown: %q", got)
	}
}

func TestPlaybackLyricStageYRCOffsetMatchesWordProgress(t *testing.T) {
	_, p, state := newPlaybackPageTest(t)
	configs.AppConfig.Main.PlaybackPage.LyricStage = true
	state.passed = 500 * time.Millisecond
	loadPlaybackLyrics(t, p, structs.LRCData{
		Original: "[00:00.00]逐字\n[00:03.00]下一句",
		Yrc:      "[0,2000](0,1000,0)逐(1000,1000,0)字\n[3000,1000](3000,1000,0)下一句",
	})
	p.lyrics.lyricService.SetOffset(time.Second)
	withOffset := p.stageLyricLines(1)[0]
	p.lyrics.lyricService.SetOffset(0)
	state.passed = 1500 * time.Millisecond
	if withoutOffset := p.stageLyricLines(1)[0]; withOffset != withoutOffset {
		t.Fatal("YRC offset and equivalent playback time disagree")
	}
	state.passed = 2500 * time.Millisecond
	p.lyrics.lyricService.SetOffset(time.Second)
	if got := ansi.Strip(p.stageLyricLines(1)[0]); got != "下一句" {
		t.Fatalf("YRC offset did not advance active line: %q", got)
	}
}

func TestPlaybackLyricStageYRCPreservesWordSpacesAndCleansANSI(t *testing.T) {
	_, p, state := newPlaybackPageTest(t)
	configs.AppConfig.Main.PlaybackPage.LyricStage = true
	state.passed = 1500 * time.Millisecond
	loadPlaybackLyrics(t, p, structs.LRCData{
		Original: "[00:00.00]Hello world 很长的中文",
		Yrc:      "[0,4000](0,1000,0)Hello (1000,1000,0)world (2000,2000,0)\x1b[31m很长的中文\x1b[0m",
	})
	if got := ansi.Strip(p.stageLyricLines(1)[0]); got != "Hello world 很长的中文" {
		t.Fatalf("YRC word spaces were lost or ANSI escaped cleaning: %q", got)
	}
}

func TestPlaybackLyricStagePreludeCountdownAndSeekBack(t *testing.T) {
	_, p, state := newPlaybackPageTest(t)
	configs.AppConfig.Main.PlaybackPage.LyricStage = true
	state.passed = 2 * time.Second
	loadPlaybackLyrics(t, p, structs.LRCData{
		Original: "[00:00.00]\n[00:10.00]真正第一句\n[00:20.00]下一句",
	})
	if got := ansi.Strip(p.stageLyricLines(3)[1]); got != "真正第一句" || ansi.Strip(p.lyrics.countdown) != strings.Repeat(symbol.Get(symbol.Dot), 5) {
		t.Fatalf("prelude countdown = %q", got)
	}
	state.passed = 3500 * time.Millisecond
	if got := ansi.Strip(p.stageLyricLines(3)[1]); got != "真正第一句" || ansi.Strip(p.lyrics.countdown) != strings.Repeat(symbol.Get(symbol.Dot), 5) {
		t.Fatalf("countdown did not follow playback time: %q", got)
	}
	state.passed = 11 * time.Second
	p.lyrics.lyricService.UpdatePosition(state.passed)
	if got := ansi.Strip(p.stageLyricLines(1)[0]); got != "真正第一句" {
		t.Fatalf("countdown replaced an active lyric: %q", got)
	}
	state.passed = 2 * time.Second
	if got := ansi.Strip(p.stageLyricLines(1)[0]); got != "真正第一句" || ansi.Strip(p.lyrics.countdown) != strings.Repeat(symbol.Get(symbol.Dot), 5) {
		t.Fatalf("backward seek retained stale lyric state: %q", got)
	}
}

func TestPlaybackLyricStagePreludeBeforeFirstTimestamp(t *testing.T) {
	_, p, state := newPlaybackPageTest(t)
	configs.AppConfig.Main.PlaybackPage.LyricStage = true
	state.passed = time.Second
	loadPlaybackLyrics(t, p, structs.LRCData{Original: "[00:05.00]首句"})
	if got := ansi.Strip(p.stageLyricLines(3)[1]); got != "首句" || ansi.Strip(p.lyrics.countdown) != strings.Repeat(symbol.Get(symbol.Dot), 4) {
		t.Fatalf("prelude without blank fragment = %q", got)
	}
	state.passed = 5 * time.Second
	if got := ansi.Strip(p.stageLyricLines(1)[0]); got != "首句" {
		t.Fatalf("first lyric did not replace countdown at its timestamp: %q", got)
	}
}

func TestPlaybackLyricStageBlankTimelineDoesNotInventLRCInterlude(t *testing.T) {
	_, p, state := newPlaybackPageTest(t)
	configs.AppConfig.Main.PlaybackPage.LyricStage = true
	loadPlaybackLyrics(t, p, structs.LRCData{
		Original: "[00:00.00]长句并不代表间奏\n[00:20.00]\n[00:30.00]再次开唱\n[00:35.00]",
	})
	state.passed = 18 * time.Second
	if got := ansi.Strip(p.stageLyricLines(1)[0]); got != "长句并不代表间奏" {
		t.Fatalf("long LRC interval invented an interlude: %q", got)
	}
	state.passed = 22 * time.Second
	if got := ansi.Strip(p.stageLyricLines(1)[0]); got != "再次开唱" || ansi.Strip(p.lyrics.countdown) != strings.Repeat(symbol.Get(symbol.Dot), 5) {
		t.Fatalf("explicit blank timeline countdown = %q", got)
	}
	state.passed = 40 * time.Second
	if got := ansi.Strip(p.stageLyricLines(1)[0]); got != "" {
		t.Fatalf("terminal blank fragment kept counting down: %q", got)
	}
}

func TestPlaybackLyricStageYRCGapUsesDeclaredLineEnd(t *testing.T) {
	_, p, state := newPlaybackPageTest(t)
	configs.AppConfig.Main.PlaybackPage.LyricStage = true
	loadPlaybackLyrics(t, p, structs.LRCData{
		Original: "[00:00.00]持续这句\n[00:12.00]末句",
		Yrc:      "[0,8000](0,1000,0)持续这句\n[12000,2000](12000,1000,0)末句",
	})
	state.passed = 3 * time.Second
	if got := ansi.Strip(p.stageLyricLines(1)[0]); got != "持续这句" {
		t.Fatalf("word end was incorrectly treated as line end: %q", got)
	}
	state.passed = 8 * time.Second
	if got := ansi.Strip(p.stageLyricLines(1)[0]); got != "末句" || ansi.Strip(p.lyrics.countdown) != strings.Repeat(symbol.Get(symbol.Dot), 4) {
		t.Fatalf("YRC gap after declared line end = %q", got)
	}
	state.passed = 9 * time.Second
	if got := ansi.Strip(p.stageLyricLines(1)[0]); got != "末句" || ansi.Strip(p.lyrics.countdown) != strings.Repeat(symbol.Get(symbol.Dot), 3) {
		t.Fatalf("YRC gap countdown did not advance: %q", got)
	}
	state.passed = 30 * time.Second
	if got := ansi.Strip(p.stageLyricLines(1)[0]); got != "末句" {
		t.Fatalf("last YRC line invented an endless countdown: %q", got)
	}
}

func TestPlaybackLyricStagePaletteOnlyRetainsOrdinaryHierarchy(t *testing.T) {
	_, p, state := newPlaybackPageTest(t)
	configs.AppConfig.Main.PlaybackPage.LyricStage = false
	state.passed = 22 * time.Second
	loadPlaybackLyrics(t, p, structs.LRCData{
		Original: "[00:00.00]远句\n[00:10.00]近句\n[00:20.00]当前句\n[00:30.00]后句",
	})
	lines := p.stageLyricLines(5)
	for i, line := range lines {
		if line == "" {
			continue
		}
		if formStyledScreen(line).CellAt(0, 0).Style.Attrs&uv.AttrBold != 0 {
			t.Fatalf("palette-only row %d gained stage bold", i)
		}
	}
	if !playback.SameColor(formStyledScreen(lines[0]).CellAt(0, 0).Style.Fg, formStyledScreen(lines[1]).CellAt(0, 0).Style.Fg) {
		t.Fatal("palette-only context acquired distance fading")
	}
	state.passed = -time.Second
	if got := ansi.Strip(p.stageLyricLines(1)[0]); got != "远句" {
		t.Fatalf("palette-only mode added a prelude countdown: %q", got)
	}
}

func TestPlaybackLyricStageEmptyAndLongSanitizedText(t *testing.T) {
	_, p, state := newPlaybackPageTest(t)
	configs.AppConfig.Main.PlaybackPage.LyricStage = true
	for _, count := range []int{1, 3, 5, 0, -1} {
		lines := p.stageLyricLines(count)
		if len(lines) != max(0, count) || strings.TrimSpace(strings.Join(lines, "")) != "" {
			t.Fatalf("missing lyrics did not release content for count %d: %q", count, lines)
		}
	}
	loadPlaybackLyrics(t, p, structs.LRCData{Original: "[00:00.00]\n[00:05.00]"})
	if got := strings.Join(p.stageLyricLines(3), ""); got != "" {
		t.Fatalf("blank lyrics produced placeholder content: %q", got)
	}
	state.passed = time.Second
	content := strings.Repeat("长中文歌词", 100) + "\x1b[31m尾\t词\r"
	translation := "\x1b[34m译文\t清洗"
	loadPlaybackLyrics(t, p, structs.LRCData{
		Original:   "[00:00.00]" + content,
		Translated: "[00:00.00]" + translation,
	})
	lines := p.stageLyricLines(2)
	line := lines[0]
	if got := ansi.Strip(line); got != playbackText(content) || !utf8.ValidString(got) || strings.ContainsAny(got, "\n\r\t\x1b") {
		t.Fatalf("long ANSI lyric was corrupted or leaked controls: %q", got)
	}
	if got := ansi.Strip(lines[1]); got != "["+playbackText(translation)+"]" {
		t.Fatalf("translation was not sanitized on its own row: %q", got)
	}
	for _, width := range []int{1, 7, 30, 80} {
		clipped := ansi.Truncate(line, width, "")
		if ansi.StringWidth(clipped) > width || !utf8.ValidString(clipped) {
			t.Fatalf("ANSI clipping at width %d corrupted lyric: %q", width, clipped)
		}
	}
}

func TestPlaybackLyricStageCountdownHasStatusStyle(t *testing.T) {
	app, p, state := newPlaybackPageTest(t)
	configs.AppConfig.Main.PlaybackPage.LyricStage = true
	state.passed = time.Second
	loadPlaybackLyrics(t, p, structs.LRCData{Original: "[00:05.00]真正歌词"})
	p.stageLyricLines(3)
	status := formStyledScreen(p.lyrics.countdown).CellAt(0, 0)
	if status.Style.Attrs&(uv.AttrBold|uv.AttrItalic) != 0 {
		t.Fatal("countdown must use quiet, non-bold styling")
	}
	state.passed = 5 * time.Second
	lyric := formStyledScreen(p.stageLyricLines(1)[0]).CellAt(0, 0)
	if lyric.Style.Attrs&uv.AttrItalic != 0 || lyric.Style.Attrs&uv.AttrBold == 0 || p.lyrics.countdown != "" {
		t.Fatal("actual lyrics retained countdown styling")
	}
	if playback.SameColor(status.Style.Fg, lyric.Style.Fg) {
		t.Fatal("countdown and active lyrics have identical emphasis")
	}
	state.passed = time.Second
	view := p.View(app)
	assertPlaybackPageDimensions(t, view, 80, 24)
	if !strings.Contains(ansi.Strip(view), strings.Repeat(symbol.Get(symbol.Dot), 4)+" 真正歌词") || strings.Contains(ansi.Strip(view), "等待演唱") {
		t.Fatal("playback page lost the compact countdown beside its lyric")
	}
}
