package ui

// responsivePopupSize returns popup dimensions for the given terminal size:
// 70% of the width clamped to [40, 120], and 80% of the height with a 10-row
// floor. Used as model.PopupSpec.ResizeFunc so large popups follow resizes.
func responsivePopupSize(termWidth, termHeight int) (maxWidth, maxHeight int) {
	width := termWidth * 70 / 100
	width = min(max(width, 40), 120)
	height := max(termHeight*80/100, 10)
	return width, height
}
