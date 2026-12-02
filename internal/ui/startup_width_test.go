package ui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/anhoder/foxful-cli/model"
	"github.com/charmbracelet/x/ansi"
)

// startupViewportPage records window sizes without forwarding them to a main page.
type startupViewportPage struct{ model.InitPage }

func (p startupViewportPage) Update(tea.Msg, *model.App) (model.Page, tea.Cmd) {
	return p, nil
}

func TestStartupPagePreservesKeycapGraphemes(t *testing.T) {
	for _, tc := range []struct {
		name  string
		width int
		want  string
	}{
		{name: "keycap fits", width: 2, want: "1️⃣"},
		{name: "entire logo fits", width: 3, want: "1️⃣X"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			options := model.DefaultOptions()
			options.StartupOptions.Welcome = "1️⃣X"
			options.StartupOptions.ReducedMotion = true
			options.StartupOptions.Animation = model.StartupAnimationFadeIn
			page := model.NewStartup(&options.StartupOptions, nil)
			options.InitPage = startupViewportPage{page}
			app := model.NewApp(options)
			app.Update(tea.WindowSizeMsg{Width: tc.width, Height: 12})
			view := page.View(app)
			lines := strings.Split(ansi.Strip(view), "\n")
			if len(lines) != 12 {
				t.Fatalf("startup height = %d, want 12", len(lines))
			}
			if got := strings.TrimSpace(lines[3]); got != tc.want {
				t.Fatalf("startup logo = %q, want %q", got, tc.want)
			}
			for _, line := range lines {
				if width := ansi.StringWidth(line); width > tc.width {
					t.Fatalf("startup line width = %d, exceeds %d: %q", width, tc.width, line)
				}
			}
		})
	}
}
