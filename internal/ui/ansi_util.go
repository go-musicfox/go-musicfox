package ui

import "github.com/charmbracelet/x/ansi"

// ansiWidth / ansiCut 统一按显示宽度处理含 ANSI 样式的字符串。
func ansiWidth(s string) int { return ansi.StringWidth(s) }

func ansiCut(s string, w int) string { return ansi.Truncate(s, w, "…") }
