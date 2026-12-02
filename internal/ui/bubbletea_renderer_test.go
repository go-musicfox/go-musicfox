package ui

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

type rendererWidthTestModel struct {
	line string
}

func (m rendererWidthTestModel) Init() tea.Cmd { return tea.Quit }

func (m rendererWidthTestModel) Update(tea.Msg) (tea.Model, tea.Cmd) { return m, nil }

func (m rendererWidthTestModel) View() tea.View {
	v := tea.NewView("BEGIN\n" + m.line + "\nEND")
	v.AltScreen = true
	return v
}

type rendererWidthTestOutput struct {
	mu     sync.Mutex
	frames []string
}

func (o *rendererWidthTestOutput) Write(p []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if frame := string(p); strings.Contains(frame, "BEGIN") {
		o.frames = append(o.frames, frame)
	}
	return len(p), nil
}

func TestFoxfulRendererPreservesDisplayWidth(t *testing.T) {
	const width = 88
	tests := []struct {
		name string
		line string
	}{
		{name: "ascii", line: "0. playlist"},
		{name: "cjk", line: "0. 中文歌单"},
		{name: "text heart", line: "0. ❤"},
		{name: "emoji heart", line: "0. ❤️徐梦圆—China系列全收录"},
		{name: "multiple emoji hearts", line: "0. ❤️❤️歌单"},
		{name: "joined emoji", line: "0. 👩‍💻"},
		{name: "full row", line: lipgloss.NewStyle().Width(width).Render("0. ❤️歌单")},
		{name: "styled row", line: "\x1b[31m0. ❤️歌单\x1b[0m"},
		{name: "truncate emoji row", line: "❤️" + strings.Repeat("x", width)},
		{name: "emoji at right margin", line: strings.Repeat("x", width-1) + "❤️"},
		{name: "truncate keycap row", line: "1️⃣" + strings.Repeat("x", width)},
		{name: "keycap at right margin", line: strings.Repeat("x", width-1) + "1️⃣"},
		{name: "styled keycap row", line: "\x1b[31m1️⃣" + strings.Repeat("x", width) + "\x1b[0m"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			output := &rendererWidthTestOutput{}
			program := tea.NewProgram(rendererWidthTestModel{line: tt.line},
				tea.WithContext(ctx), tea.WithInput(nil), tea.WithOutput(output),
				tea.WithEnvironment([]string{"TERM=dumb"}), tea.WithoutSignalHandler(),
				tea.WithWindowSize(width, 3), tea.WithFoxfulRenderer(),
			)
			if _, err := program.Run(); err != nil {
				t.Fatal(err)
			}
			output.mu.Lock()
			defer output.mu.Unlock()
			if len(output.frames) == 0 {
				t.Fatal("renderer did not write a frame")
			}
			for _, frame := range output.frames {
				lines := strings.Split(ansi.Strip(frame), "\r\n")
				if len(lines) != 3 {
					t.Fatalf("rendered %d lines, want 3: %q", len(lines), frame)
				}
				for i, line := range lines {
					if got := ansi.StringWidth(line); got != width {
						t.Errorf("line %d display width = %d, want %d: %q", i, got, width, line)
					}
				}
				want := ansi.Strip(ansi.Truncate(tt.line, width, ""))
				want += strings.Repeat(" ", width-ansi.StringWidth(want))
				if lines[1] != want {
					t.Errorf("rendered content = %q, want %q", lines[1], want)
				}
			}
		})
	}
}
