package ui

import (
	"strings"
	"unicode"

	"github.com/anhoder/foxful-cli/model"
)

// emojiToText 把 emoji 转成 "[name]" 纯文本（name 来自 gemoji 表），
// 未命中的 emoji 直接删除；变体选择符 / 零宽连接符 / 肤色修饰一律丢弃。
// 这样任何数据进入渲染前都只剩可稳定显示的 ASCII 与普通文字。
func emojiToText(s string) string {
	if s == "" {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch {
		case r == '\uFE0F' || r == '\u200D' || r == '\u20E3' || (r >= 0x1F3FB && r <= 0x1F3FF):
			continue
		}
		if name, ok := emojiName[r]; ok {
			b.WriteString("[" + name + "]")
			continue
		}
		if unicode.Is(unicode.So, r) || isEmojiRange(r) {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func isEmojiRange(r rune) bool {
	switch {
	case r >= 0x1F000 && r <= 0x1FAFF,
		r >= 0x1F1E6 && r <= 0x1F1FF,
		r >= 0x2600 && r <= 0x27BF,
		r >= 0x2B00 && r <= 0x2BFF,
		r >= 0xFE00 && r <= 0xFE0F:
		return true
	}
	return false
}

// 让 foxful-cli 的菜单渲染共用同一张 gemoji 表。
func init() { model.SetEmojiText(emojiToText) }

// stripEmoji 兼容旧调用：现在等价于 emojiToText（有名字则替换，否则删除）。
func stripEmoji(s string) string { return emojiToText(s) }
