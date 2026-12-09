package playback

import (
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/anhoder/foxful-cli/style"

	"github.com/go-musicfox/go-musicfox/internal/playback"
)

func TestThemePrimaryStyleFallsBackToButtonColor(t *testing.T) {
	previous := style.CurrentStyleSet()
	t.Cleanup(func() { style.SetStyleSet(previous) })

	button := lipgloss.Color("#11AA33")
	selected := lipgloss.Color("#CC2222")
	set := style.NewStyleSet(style.DefaultDarkTheme())
	set.Button = lipgloss.NewStyle().Foreground(button)
	set.SelectedItem = lipgloss.NewStyle()
	style.SetStyleSet(set)
	if got := themePrimaryStyle().GetForeground(); !playback.SameColor(got, button) {
		t.Fatalf("unset selection foreground = %v, want button color %v", got, button)
	}

	set.SelectedItem = lipgloss.NewStyle().Foreground(selected)
	style.SetStyleSet(set)
	if got := themePrimaryStyle().GetForeground(); !playback.SameColor(got, selected) {
		t.Fatalf("selection foreground = %v, want %v", got, selected)
	}
}
