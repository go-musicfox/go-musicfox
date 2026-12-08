package playback

import "math"

// coverCellAspectRatio converts square image pixels to the terminal's actual cell grid.
func (p *Page) coverCellAspectRatio() float64 {
	width, height := p.deps.CellSize()
	if width > 0 && height > 0 {
		return float64(height) / float64(width)
	}
	return terminalCellAspectRatio
}

func (p *Page) coverLayout(windowWidth, contentHeight int, breathing bool) (cols, rows int) {
	ratio := p.coverCellAspectRatio()
	cols = min(32, min(windowWidth, 100)/3, max(0, contentHeight-4)*terminalCellAspectRatio)
	if breathing {
		// Keep the existing image width; only its surrounding frame follows pixel geometry.
		imageCols := cols - 8
		imageRows := int(math.Ceil(float64(imageCols) / ratio))
		rows = imageRows + 4
		if rows > contentHeight-2 {
			imageRows = max(1, contentHeight-6)
			imageCols = int(math.Floor(float64(imageRows) * ratio))
			cols, rows = imageCols+8, imageRows+4
		}
	} else {
		rows = int(math.Ceil(float64(cols) / ratio))
		if rows > contentHeight-2 {
			rows = max(1, contentHeight-2)
			cols = int(math.Floor(float64(rows) * ratio))
		}
	}
	return cols, rows
}
