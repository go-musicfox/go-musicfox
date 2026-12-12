package ui

import (
	"fmt"

	"github.com/anhoder/foxful-cli/model"
	"github.com/mattn/go-runewidth"

	"github.com/go-musicfox/go-musicfox/internal/symbol"
	"github.com/go-musicfox/go-musicfox/internal/types"
)

func playbarStateText(state types.State) string {
	key := symbol.PlaybackIdle
	if state == types.Playing {
		key = symbol.PlaybackActive
	}
	return symbolWithGap(key)
}

func playbarFavoriteText() string {
	return symbolWithGap(symbol.Favorite)
}

func symbolWithGap(key symbol.Key) string {
	value := symbol.Get(key)
	if value == "" {
		return ""
	}
	return value + " "
}

func playbarModeText(mode types.Mode, locked bool) string {
	if locked {
		return "[" + model.T(MsgTogetherPlaybackReadOnly) + "] "
	}
	return fmt.Sprintf("[%s] ", mode.Name())
}

type playbarRegion struct {
	element PlaybarElement
	start   int
	end     int
}

// playbarRegions mirrors the displayed segment widths, including clipping and centering.
func playbarRegions(state playerRendererState, column, width int, centered, locked bool) [5]playbarRegion {
	var regions [5]playbarRegion
	left, used, limit := 0, 0, width
	if centered {
		limit = max(0, width-SongInfoHorizontalPadding)
	} else if column > MenuArrowWidth {
		left = column - MenuArrowWidth
		used = left
	}
	add := func(index int, element PlaybarElement, text string) {
		start := min(used, limit)
		used = start + runewidth.StringWidth(runewidth.Truncate(text, max(0, limit-start), ""))
		regions[index] = playbarRegion{element: element, start: start, end: used}
	}
	if column > MenuArrowWidth || locked {
		add(0, PlaybarElementMode, playbarModeText(state.Mode(), locked))
		used = min(limit, used+runewidth.StringWidth(fmt.Sprintf("%d%% ", state.Volume())))
	}
	add(1, PlaybarElementState, playbarStateText(state.State()))
	song := state.CurSong()
	if song.CanLike() {
		add(2, PlaybarElementHeart, playbarFavoriteText())
	}
	if state.CurSongIndex() < len(state.Playlist()) {
		add(3, PlaybarElementSongName, runewidth.Truncate(song.Name, max(0, width-used-1), ""))
		used = min(limit, used+1)
		add(4, PlaybarElementArtist, artistsString(song))
	}
	if centered {
		left = max(0, (width-used)/2)
		for i := range regions {
			regions[i].start += left
			regions[i].end += left
		}
	}
	return regions
}

func playbarElementAt(regions [5]playbarRegion, x int) PlaybarElement {
	for _, region := range regions {
		if x >= region.start && x < region.end {
			return region.element
		}
	}
	return PlaybarElementNone
}
