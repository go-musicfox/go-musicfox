package playback

import (
	"math"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"github.com/go-musicfox/go-musicfox/internal/configs"
)

func TestPlaybackRippleFollowsSquareCoverCellRatio(t *testing.T) {
	for _, cell := range [][2]int{{10, 20}, {10, 25}, {10, 30}, {12, 18}} {
		app, p, _, cover := newPlaybackCoverTest(t)
		configs.AppConfig.Main.PlaybackPage.EnergyBreathing = true
		p.deps.Spectrum = &playbackEnergyProvider{level: 0.8}
		p.Update(uv.CellSizeEvent{Width: cell[0], Height: cell[1]}, app)
		for _, size := range [][2]int{{100, 30}, {80, 24}, {76, 16}} {
			app.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
			assertPlaybackPageDimensions(t, p.View(app), size[0], size[1])
			expectedRows := int(math.Ceil(float64(cover.cols*cell[0]) / float64(cell[1])))
			if cover.rows != expectedRows {
				t.Fatalf("cell %v: ripple image height %d, square cover height %d", cell, cover.rows, expectedRows)
			}
			outerCols, outerRows := cover.cols+8, cover.rows+4
			for row := range outerRows {
				plain := ansi.Strip(p.breathingLine(row, outerCols, outerRows))
				if row >= 2 && row < outerRows-2 && strings.TrimSpace(ansi.Cut(plain, 4, outerCols-4)) != "" {
					t.Fatal("ripple overlapped square cover")
				}
			}
		}
	}
}

func TestPlaybackRippleHeightChangesWithoutStretchingCover(t *testing.T) {
	app, p, _, cover := newPlaybackCoverTest(t)
	configs.AppConfig.Main.PlaybackPage.EnergyBreathing = true
	p.deps.Spectrum = &playbackEnergyProvider{level: 0.8}
	p.Update(uv.CellSizeEvent{Width: 10, Height: 20}, app)
	p.View(app)
	cols, rows := cover.cols, cover.rows
	p.Update(uv.CellSizeEvent{Width: 10, Height: 30}, app)
	p.View(app)
	if cover.cols != cols {
		t.Fatal("cell ratio correction changed cover width")
	}
	if cover.rows >= rows {
		t.Fatal("taller terminal cells did not reduce ripple height")
	}
	p.Update(uv.CellSizeEvent{}, app)
	if p.coverCellAspectRatio() != 3 {
		t.Fatal("invalid terminal report replaced known dimensions")
	}
}
