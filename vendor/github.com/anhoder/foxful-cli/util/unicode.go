package util

import (
	"os"
	"strings"
)

// UnicodeSupported 判断当前终端是否适合显示非 ASCII 字符（框线/块字符）。
// 裸 TTY（TERM=linux/dumb）或非 UTF-8 locale 时返回 false，调用方应退化为纯 ASCII。
func UnicodeSupported() bool {
	term := strings.ToLower(os.Getenv("TERM"))
	if term == "" || term == "dumb" || term == "linux" || strings.HasPrefix(term, "vt") {
		return false
	}
	locale := os.Getenv("LC_ALL")
	if locale == "" {
		locale = os.Getenv("LC_CTYPE")
	}
	if locale == "" {
		locale = os.Getenv("LANG")
	}
	locale = strings.ToLower(locale)
	return strings.Contains(locale, "utf-8") || strings.Contains(locale, "utf8")
}
