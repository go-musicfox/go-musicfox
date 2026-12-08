package playback

import (
	"image/color"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/anhoder/foxful-cli/style"
	"github.com/charmbracelet/x/ansi"
	"github.com/go-musicfox/go-musicfox/internal/configs"
)

func TestPlaybackMetadataUsesApplicationThemeNotCoverPalette(t *testing.T) {
	app, p, state := newPlaybackPageTest(t)
	theme := style.DefaultDarkTheme()
	theme.Custom = configs.AppCustomStyles{
		PlaybarSong:   style.Highlight{Fg: lipgloss.Color("#12AB34")},
		PlaybarArtist: style.Highlight{Fg: lipgloss.Color("#AB34CD")},
	}
	style.SetStyleSet(style.NewStyleSet(theme))
	cfg := &configs.AppConfig.Main.PlaybackPage
	cfg.CoverColors = true
	server, _ := paletteFixture(t, solidPaletteImage(color.NRGBA{R: 220, G: 80, B: 60, A: 255}))
	state.song.PicUrl = server.URL
	applyPlaybackPaletteCommand(t, p)
	for _, enabled := range []bool{true, false} {
		cfg.CoverColors = enabled
		view := p.View(app)
		colors := configs.GetCurrentAppColors()
		for _, tc := range []struct {
			text string
			want color.Color
		}{
			{state.song.Name, colors.PlaybarSong.GetForeground()},
			{state.song.ArtistName(), colors.PlaybarArtist.GetForeground()},
			{state.song.Album.Name, style.CurrentStyleSet().Muted.GetForeground()},
		} {
			found := false
			for _, line := range strings.Split(view, "\n") {
				plain := ansi.Strip(line)
				if index := strings.Index(plain, tc.text); index >= 0 {
					assertCellForeground(t, formStyledScreen(line).CellAt(ansi.StringWidth(plain[:index]), 0), tc.want)
					found = true
				}
			}
			if !found {
				t.Fatalf("metadata missing %q", tc.text)
			}
		}
	}
	activatePageTestSymbols(t, map[string]string{"song": "[song]", "artist": "[artist]", "album": "", "dot": ":"})
	view := ansi.Strip(p.View(app))
	for _, want := range []string{"[song] " + state.song.Name + " : [artist] " + state.song.ArtistName() + " : " + state.song.Album.Name} {
		if !strings.Contains(view, want) {
			t.Fatalf("metadata ignored theme symbol override: missing %q", want)
		}
	}
}
