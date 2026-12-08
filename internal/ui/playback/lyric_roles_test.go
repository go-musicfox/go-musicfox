package playback

import (
	playback "github.com/go-musicfox/go-musicfox/internal/playback"
	"image/color"
	"testing"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/anhoder/foxful-cli/style"
	"github.com/go-musicfox/go-musicfox/internal/configs"
	"github.com/go-musicfox/go-musicfox/internal/structs"
	"github.com/lucasb-eyer/go-colorful"
)

func TestPlaybackLyricReadingRolesAreQuietAndReadable(t *testing.T) {
	for _, bg := range []color.RGBA{{A: 255}, {R: 248, G: 248, B: 248, A: 255}} {
		_, p, _ := newPlaybackPageTest(t)
		ss := style.NewStyleSet(style.DefaultDarkTheme())
		ss.AppBackground = lipgloss.NewStyle().Background(bg)
		style.SetStyleSet(ss)
		for depth := range 3 {
			c := p.lyricReadingColor(depth)
			rgb := playback.RGBA(c)
			if playback.Contrast(rgb, bg) < 4.5 {
				t.Fatalf("reading role %d lost contrast", depth)
			}
			v, _ := colorful.MakeColor(c)
			_, s, _ := v.Hsl()
			if s > 0.1 {
				t.Fatalf("reading role %d too saturated: %.3f", depth, s)
			}
		}
		if playback.SameColor(p.lyricReadingColor(0), p.lyricReadingColor(1)) {
			t.Fatal("unread word and context lack hierarchy")
		}
	}
}

func TestPlaybackYRCDoesNotUseEffectCompanionForUnreadWords(t *testing.T) {
	_, p, state := newPlaybackPageTest(t)
	configs.AppConfig.Main.PlaybackPage.CoverColors = true
	state.passed = time.Second
	server, _ := paletteFixture(t, solidPaletteImage(color.NRGBA{R: 210, G: 80, B: 60, A: 255}))
	state.song.PicUrl = server.URL
	applyPlaybackPaletteCommand(t, p)
	loadPlaybackLyrics(t, p, structs.LRCData{Original: "[00:00.00]已未", Translated: "[00:00.00]Translation", Yrc: "[0,5000](0,500,0)已(2000,1000,0)未"})
	lines := p.stageLyricLines(2)
	screen := formStyledScreen(lines[0])
	assertCellForeground(t, screen.CellAt(0, 0), p.accentColor())
	assertCellForeground(t, screen.CellAt(2, 0), p.lyricReadingColor(0))
	if playback.SameColor(screen.CellAt(2, 0).Style.Fg, p.secondaryColor()) {
		t.Fatal("unread word inherited effect companion")
	}
	assertCellForeground(t, formStyledScreen(lines[1]).CellAt(0, 0), p.lyricReadingColor(1))
}
