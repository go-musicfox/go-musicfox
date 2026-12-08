package playback

import (
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"context"
	"github.com/anhoder/foxful-cli/style"
	"github.com/go-musicfox/go-musicfox/internal/configs"
	playback "github.com/go-musicfox/go-musicfox/internal/playback"
	"image/color"
	"time"
)

const playbackPaletteTimeout = 3 * time.Second

// A palette belongs to one page and one song, including failed attempts.
// Keeping the attempted key prevents the normal frame tick from retrying failures.
type playbackPalette struct {
	songID      int64
	url         string
	attempted   bool
	request     uint64
	cancel      context.CancelFunc
	valid       bool
	primary     color.RGBA
	secondary   color.RGBA
	background  color.RGBA
	muted       color.RGBA
	inactive    color.RGBA
	accent      color.RGBA
	end         color.RGBA
	colorsReady bool
	accentSafe  bool
	endSafe     bool
}

type playbackPaletteMsg struct {
	page      *Page
	request   uint64
	songID    int64
	url       string
	primary   color.RGBA
	secondary color.RGBA
	err       error
}

// syncPalette only schedules work; HTTP and decoding run in the returned command.
func (p *Page) syncPalette() tea.Cmd {
	if !configs.AppConfig.Main.PlaybackPage.CoverColors || p.state == nil {
		if p.palette.attempted {
			p.cancelPalette()
		}
		return nil
	}
	song := p.state.CurSong()
	if p.palette.attempted && p.palette.songID == song.Id && p.palette.url == song.PicUrl {
		return nil
	}
	p.cancelPalette()
	p.palette.songID, p.palette.url, p.palette.attempted = song.Id, song.PicUrl, true
	if song.PicUrl == "" {
		return nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), playbackPaletteTimeout)
	p.palette.cancel = cancel
	msg := playbackPaletteMsg{page: p, request: p.palette.request, songID: song.Id, url: song.PicUrl}
	return func() tea.Msg {
		defer cancel()
		msg.primary, msg.secondary, msg.err = playback.LoadPalette(ctx, msg.url)
		return msg
	}
}

func (p *Page) applyPalette(msg playbackPaletteMsg) bool {
	if msg.page != p || msg.request != p.palette.request || !p.palette.attempted ||
		!configs.AppConfig.Main.PlaybackPage.CoverColors || p.state == nil {
		return false
	}
	song := p.state.CurSong()
	if song.Id != msg.songID || song.PicUrl != msg.url || p.palette.songID != msg.songID || p.palette.url != msg.url {
		return false
	}
	if p.palette.cancel != nil {
		p.palette.cancel()
		p.palette.cancel = nil
	}
	p.palette.valid = msg.err == nil
	p.palette.colorsReady = false
	p.palette.primary, p.palette.secondary = msg.primary, msg.secondary
	return true
}

func (p *Page) cancelPalette() {
	if p.palette.cancel != nil {
		p.palette.cancel()
	}
	p.palette = playbackPalette{request: p.palette.request + 1}
}

func (p *Page) hasCoverPalette() bool {
	if !configs.AppConfig.Main.PlaybackPage.CoverColors || !p.palette.valid || p.state == nil {
		return false
	}
	song := p.state.CurSong()
	return song.Id == p.palette.songID && song.PicUrl == p.palette.url
}

func (p *Page) accentColor() color.Color {
	if !p.hasCoverPalette() {
		return themePrimaryStyle().GetForeground()
	}
	p.updatePaletteContrast()
	if !p.palette.accentSafe {
		return themePrimaryStyle().GetForeground()
	}
	return p.palette.accent
}

func (p *Page) secondaryColor() color.Color {
	if !p.hasCoverPalette() {
		return themePrimaryStyle().GetForeground()
	}
	p.updatePaletteContrast()
	if !p.palette.endSafe {
		return themePrimaryStyle().GetForeground()
	}
	return p.palette.end
}

func (p *Page) updatePaletteContrast() {
	bg := playbackPaletteBackground()
	inactive := playback.RGBA(lyricInactiveColor())
	muted := playback.RGBA(configs.SafeGetForegroundColor(style.CurrentStyleSet().Muted, inactive))
	if p.palette.colorsReady && p.palette.background == bg && p.palette.muted == muted && p.palette.inactive == inactive {
		return
	}
	p.palette.background, p.palette.muted, p.palette.inactive = bg, muted, inactive
	p.palette.accent, p.palette.accentSafe = playback.ReadableColor(p.palette.primary, bg)
	p.palette.end, p.palette.endSafe = playback.ReadableColor(p.palette.secondary, bg)
	p.palette.accentSafe = p.palette.accentSafe && playback.DistinctColor(p.palette.accent, muted, inactive)
	p.palette.endSafe = p.palette.endSafe && playback.DistinctColor(p.palette.end, muted, inactive)
	p.palette.colorsReady = true
}

func playbackPaletteBackground() color.RGBA {
	bg := style.CurrentStyleSet().AppBackground.GetBackground()
	if _, noColor := bg.(lipgloss.NoColor); bg != nil && !noColor {
		return color.RGBAModel.Convert(bg).(color.RGBA)
	}
	if style.HasDarkBackground() {
		return color.RGBA{A: 255}
	}
	return color.RGBA{R: 255, G: 255, B: 255, A: 255}
}
