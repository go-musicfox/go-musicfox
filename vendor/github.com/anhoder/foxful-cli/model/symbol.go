package model

import (
	"github.com/charmbracelet/x/ansi"

	"github.com/go-musicfox/go-musicfox/symbol"
)

func symbolSuffix(value string) string {
	if value == "" {
		return ""
	}
	return value + " "
}

func symbolPrefix(value string) string {
	if value == "" {
		return ""
	}
	return " " + value
}

func symbolSurround(value string) string {
	if value == "" {
		return ""
	}
	return " " + value + " "
}

func notificationCloseText(width int) string {
	return ansi.Truncate(symbolPrefix(symbol.Get(symbol.Close)), max(width-1, 0), "")
}
