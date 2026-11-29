package ui

import (
	"context"
	"io"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/anhoder/foxful-cli/model"

	"github.com/go-musicfox/go-musicfox/internal/configs"
)

// TestPopupFollowsTerminalResize verifies that an open popup re-sizes with the
// terminal through PopupSpec.ResizeFunc and that fixed popups clamp when the
// terminal shrinks.
func TestPopupFollowsTerminalResize(t *testing.T) {
	previousConfig := configs.AppConfig
	configs.AppConfig = &configs.Config{}
	t.Cleanup(func() { configs.AppConfig = previousConfig })

	opts := model.DefaultOptions()
	opts.EnableStartup = false
	opts.WhetherDisplayTitle = true
	opts.MainMenu = &pageLayoutTestMenu{}
	opts.MainMenuTitle = &model.MenuItem{Title: "probe"}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	opts.TeaOptions = []tea.ProgramOption{
		tea.WithContext(ctx),
		tea.WithInput(nil),
		tea.WithOutput(io.Discard),
	}

	app := model.NewApp(opts)
	_ = app.Run()

	_, _ = app.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	width, height := responsivePopupSize(app.WindowWidth(), app.WindowHeight())
	popup, err := model.NewPopup(model.PopupSpec{
		Title:      "resize",
		Content:    "hello",
		MaxWidth:   width,
		MaxHeight:  height,
		ResizeFunc: responsivePopupSize,
	})
	if err != nil {
		t.Fatalf("NewPopup() error = %v", err)
	}
	app.ShowPopup(popup)

	bounds := func() (int, int) {
		_ = app.View()
		_, _, w, h, ok := app.TopModalBounds()
		if !ok {
			t.Fatal("popup is not on the modal stack")
		}
		return w, h
	}
	if w, h := bounds(); w != 56 || h != 19 {
		t.Fatalf("popup at 80x24 = %dx%d, want 56x19", w, h)
	}

	_, _ = app.Update(tea.WindowSizeMsg{Width: 160, Height: 48})
	if w, h := bounds(); w != 112 || h != 38 {
		t.Fatalf("popup at 160x48 = %dx%d, want 112x38", w, h)
	}

	_, _ = app.Update(tea.WindowSizeMsg{Width: 40, Height: 12})
	if w, h := bounds(); w > 40 || h > 12 {
		t.Fatalf("popup at 40x12 = %dx%d, want it to fit the terminal", w, h)
	}
}
