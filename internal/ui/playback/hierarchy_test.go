package playback

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/go-musicfox/go-musicfox/internal/configs"
	"github.com/go-musicfox/go-musicfox/internal/structs"
	"github.com/go-musicfox/go-musicfox/internal/symbol"
)

func TestPlaybackPageGroupsStatusAboveCenteredSongAndLyrics(t *testing.T) {
	for _, withCover := range []bool{false, true} {
		a, p, _ := newPlaybackPageTest(t)
		if withCover {
			a, p, _, _ = newPlaybackCoverTest(t)
		}
		loadPlaybackLyrics(t, p, structs.LRCData{Original: "[00:00.00]上一句\n[00:15.00]当前歌词\n[00:25.00]下一句"})
		for _, size := range [][2]int{{100, 30}, {80, 24}, {76, 16}, {40, 12}} {
			a.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
			lines := assertPlaybackPageDimensions(t, p.View(a), size[0], size[1])
			statusRow, songRow, lyricRow, progressRow := -1, -1, -1, -1
			for row, line := range lines {
				if strings.Contains(line, "列表循环") && strings.Contains(line, "音量 65%") {
					statusRow = row
				}
				if strings.Contains(line, "此刻的歌") {
					songRow = row
				}
				if strings.Contains(line, "当前歌词") {
					lyricRow = row
				}
				if strings.Contains(line, "00:17 / 03:00") {
					progressRow = row
				}
			}
			if statusRow < 0 || songRow != statusRow+2 || strings.TrimSpace(lines[statusRow+1]) != "" {
				t.Fatalf("status must sit one blank line above song: status=%d song=%d", statusRow, songRow)
			}
			if songRow < 2 || lyricRow <= songRow || progressRow <= lyricRow {
				t.Fatalf("bad hierarchy: song=%d lyric=%d progress=%d", songRow, lyricRow, progressRow)
			}
			controlsRow := -1
			for row, line := range lines {
				if strings.Contains(line, symbol.Get(symbol.Close)) {
					controlsRow = row
				}
			}
			if controlsRow != len(lines)-3 || p.buttonY != controlsRow || p.buttonWidth == 0 {
				t.Fatalf("controls must sit one blank line above progress: controls=%d buttonY=%d", controlsRow, p.buttonY)
			}
			if progressRow != len(lines)-1 || strings.TrimSpace(lines[len(lines)-2]) != "" {
				t.Fatalf("progress must be bottom anchored after a blank: progress=%d", progressRow)
			}
		}
	}
}

func TestPlaybackPageHiddenStatusUsesFullContentArea(t *testing.T) {
	a, p, _ := newPlaybackPageTest(t)
	configs.AppConfig.Main.PlaybackPage.ShowPlaybackStatus = false
	a.Update(tea.WindowSizeMsg{Width: 40, Height: 12})
	lines := assertPlaybackPageDimensions(t, p.View(a), 40, 12)
	if strings.Contains(strings.Join(lines, "\n"), "音量") {
		t.Fatal("disabled status remained visible")
	}
	if !strings.Contains(ansi.Strip(p.View(a)), "此刻的歌") {
		t.Fatal("status switch hid song")
	}
}

func TestPlaybackPageBiasesStageTowardBottomControls(t *testing.T) {
	for _, withCover := range []bool{false, true} {
		for _, withSpectrum := range []bool{false, true} {
			a, p, _, cover := newPlaybackCoverTest(t)
			cfg := &configs.AppConfig.Main.PlaybackPage
			cfg.ShowCover = withCover
			cfg.ShowSpectrum = withSpectrum
			cfg.EnergyBreathing = withCover
			p.deps.Spectrum = playbackPageSpectrumProvider{}
			loadPlaybackLyrics(t, p, structs.LRCData{Original: "[00:00.00]第一句\n[00:02.00]第二句\n[00:04.00]第三句\n[00:06.00]第四句\n[00:08.00]第五句\n[00:10.00]第六句\n[00:12.00]上一句\n[00:15.00]当前歌词\n[00:20.00]下一句\n[00:25.00]第十句\n[00:30.00]第十一句\n[00:35.00]第十二句\n[00:40.00]第十三句\n[00:45.00]第十四句\n[00:50.00]最后一句"})
			for _, size := range [][2]int{{120, 40}, {100, 30}, {80, 24}, {76, 16}, {40, 12}} {
				a.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
				lines := assertPlaybackPageDimensions(t, p.View(a), size[0], size[1])
				progressRow, controlsRow := -1, -1
				for row, line := range lines {
					text := strings.TrimSpace(line)
					if strings.Contains(text, "00:17 / 03:00") {
						progressRow = row
					}
					if strings.Contains(line, symbol.Get(symbol.Close)) {
						controlsRow = row
					}
				}
				if progressRow != size[1]-1 || controlsRow != size[1]-3 || p.buttonY != controlsRow {
					t.Fatalf("bottom layout moved: progress=%d controls=%d/%d", progressRow, controlsRow, p.buttonY)
				}
				if strings.TrimSpace(lines[size[1]-2]) != "" {
					t.Fatal("controls and progress must be separated by one blank line")
				}
				stageTop, stageBottom, lyricBottom, spectrumTop := -1, -1, -1, -1
				limit := len(lines)
				if controlsRow > 0 {
					limit = controlsRow
				}
				for row, line := range lines[:limit] {
					text := strings.TrimSpace(line)
					if text != "" {
						if stageTop < 0 {
							stageTop = row
						}
						stageBottom = row + 1
					}
					if strings.Contains(text, "歌词") || strings.Contains(text, "句") {
						lyricBottom = row + 1
					}
					if withSpectrum && strings.HasPrefix(text, "####") && spectrumTop < 0 {
						spectrumTop = row
					}
				}
				bodyBottom := lyricBottom
				if withCover && size[0] >= 76 && size[1] >= 16 {
					stageTop = min(stageTop, cover.row-1-2)
					bodyBottom = max(bodyBottom, cover.row-1+cover.rows+2)
					stageBottom = max(stageBottom, bodyBottom)
				}
				if gap := controlsRow - 1 - stageBottom; stageTop+gap > 4 && gap >= stageTop {
					t.Fatalf("cover=%t spectrum=%t size=%v: stage not biased toward controls: top=%d gap=%d", withCover, withSpectrum, size, stageTop, gap)
				}
				if spectrumTop >= 0 && spectrumTop-bodyBottom > 1 {
					t.Fatalf("spectrum separated from song and cover by %d rows", spectrumTop-bodyBottom)
				}
			}
		}
	}
}
