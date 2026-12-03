package model

// 本文件实现 L4 输出层：网格 ↔ 字符串转换、最小 diff、同步输出。
// 语义参照 Notcurses（diff 成本 ∝ 变化 cell）与 kitty DEC 2026。

import (
	"strings"
	"unicode/utf8"

	"github.com/mattn/go-runewidth"
)

// gridFromString 把含 SGR 的整帧字符串解析进网格（P2 过渡桥：区域尚未
// 直接渲染进网格前，用它让 View 走网格管线）。自研最小解析器：只认
// \x1b[...m（SGR），其余转义序列整体跳过不产生 cell。
func gridFromString(s string, w int, st *styleInterner) *ScreenGrid {
	lines := strings.Split(s, "\n")
	g := NewScreenGrid(w, len(lines), st)
	var state sgrState
	lastCanon := ""
	lastID := uint32(0)
	for y, line := range lines {
		col := 0
		i := 0
		for i < len(line) {
			if line[i] == '\x1b' {
				// 尝试匹配 CSI 序列 \x1b[ <params> <final>
				j := i + 1
				if j < len(line) && line[j] == '[' {
					k := j + 1
					for k < len(line) && !(line[k] >= 0x40 && line[k] <= 0x7e) {
						k++
					}
					if k < len(line) && line[k] == 'm' {
						state.apply(line[i : k+1]) // SGR：按语义累积状态
						i = k + 1
						continue
					}
					if k < len(line) {
						i = k + 1 // 非 SGR：跳过整个序列
					} else {
						i = len(line)
					}
					continue
				}
				i += 2 // 孤立 ESC：跳过
				continue
			}
			r, size := utf8.DecodeRuneInString(line[i:])
			if r == utf8.RuneError && size == 1 {
				r = rune(line[i])
			}
			if canon := state.canonical(); canon != lastCanon {
				lastCanon = canon
				if canon != "" {
					lastID = st.Intern(canon)
				} else {
					lastID = 0
				}
			}
			stID := lastID
			if col < w {
				rw := runewidth.RuneWidth(r)
				if rw == 0 {
					rw = 1
				}
				g.Set(col, y, r, rw, stID)
				if rw == 2 && col+1 < w {
					g.Set(col+1, y, 0, 0, 0) // 双宽右半格：无独立样式
				}
				col += rw
			}
			i += size
		}
	}
	return g
}

// Serialize 把网格序列化为整帧字符串（含样式序列）。供 View() 输出。
// 规则：每个 cell 若 R!=0（字符）或 St!=0（样式填充）则输出；双宽右半格
// （W==0 && R==0 && St==0）跳过；每行输出到最后一个非空 cell 为止；
// 样式切换时先输出 "\x1b[m" 重置再输出新样式前缀（规范化绝对样式，
// 见 sgr.go），每行行尾闭合（开放样式不跨行延续）。
func Serialize(g *ScreenGrid) string {
	if g == nil || g.height == 0 {
		return ""
	}
	var b strings.Builder
	prevStyle := uint32(0)
	for y := 0; y < g.height; y++ {
		row := g.Row(y)
		last := -1
		for x := 0; x < len(row); x++ {
			if row[x].R != 0 || row[x].St != 0 {
				last = x
			}
		}
		for x := 0; x <= last; x++ {
			c := row[x]
			if c.R == 0 && c.St == 0 {
				continue // 双宽右半格：无字符无样式，跳过
			}
			if c.St != prevStyle {
				// 样式过渡先重置再输出：网格存的是规范化绝对样式（sgrState
				// canonical），重放必须从默认态出发，否则前段的属性（fg/
				// bold/反显等）会泄漏进后段（lipgloss 源流每段自带重置）。
				if prevStyle != 0 {
					b.WriteString("\x1b[m")
				}
				if c.St != 0 {
					if s := g.styles.Style(c.St); s != "" {
						b.WriteString(s)
					}
				}
				prevStyle = c.St
			}
			if c.R != 0 {
				b.WriteRune(c.R)
			} else {
				b.WriteByte(' ') // 样式化填充空格（如背景铺底）
			}
		}
		// 行尾闭合：开放样式不跨行延续。diff 渲染器会跳过字节相同的行并
		// 用终端当前状态续画后续行——行尾不闭合时，上一行的开放样式会流
		// 到行尾填充（顶栏右缘色带）或下一行首字形（透明主题渐变行首
		// 被 bold/bg 污染）。每行自包含也使 diff 行语义更稳。
		if prevStyle != 0 {
			b.WriteString("\x1b[m")
			prevStyle = 0
		}
		if y < g.height-1 {
			b.WriteByte('\n')
		}
	}
	// 帧尾自闭合：行尾闭合（上方循环）已保证每行末 prevStyle 归零，此处在
	// 07c89dd 后恒不可达——防御性保留（若未来行尾闭合被移除仍需兜底）。
	if prevStyle != 0 {
		b.WriteString("\x1b[m")
	}
	return b.String()
}

// Diff 输出两网格间的最小 ANSI 更新序列：只写变化行，带光标定位。
// 行首用 \x1b[{y+1};1H 定位，行内不做 cell 级定位（行内 diff 由
// 序列化时机的字符数差异自然覆盖；P4 帧调度接入后按需细化）。
func Diff(old, cur *ScreenGrid) []byte {
	if old == nil || old.width != cur.width || old.height != cur.height {
		return []byte(Serialize(cur))
	}
	var b strings.Builder
	for _, y := range cur.DirtyRows(old) {
		b.WriteString("\x1b[")
		b.WriteString(itoa(y + 1))
		b.WriteString(";1H")
		b.WriteString(rowString(cur, y))
		// 每行（含末行）都清行尾残余：rowString 只写到最后一个非空 cell，
		// 内容缩短时残留的旧 cell 必须擦除，否则终端留下上一帧的行尾碎片。
		b.WriteString("\x1b[K")
	}
	return []byte(b.String())
}

// rowString 序列化单行（内部 helper，供 Diff 使用）。
func rowString(g *ScreenGrid, y int) string {
	if g == nil || y < 0 || y >= g.height {
		return ""
	}
	sub := NewScreenGrid(g.width, 1, g.styles)
	copy(sub.cells, g.Row(y))
	return Serialize(sub)
}

// itoa 小整数转字符串（避免 strconv 依赖高频路径）。
func itoa(v int) string {
	if v == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	return string(buf[i:])
}

// WithSyncOutput 用 DEC 2026 synchronized output 包裹帧，防闪烁。
func WithSyncOutput(frame string) string {
	return "\x1b[?2026h" + frame + "\x1b[?2026l"
}
