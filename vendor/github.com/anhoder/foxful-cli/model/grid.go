package model

// 本文件实现 L3 网格层：ScreenGrid 影子缓冲 + style interning。
// 语义参照 Neovim ScreenGrid（线性数组、行优先）与 Claude Code terminal-ui
// 的 interning（样式整数 ID，cell 比较 = 整数比较）。

import "github.com/mattn/go-runewidth"

// Cell 是网格单元。W 为显示宽度（1 或 2），双宽字符的右半格 W=0。
// St 为 interner 样式 ID，0 = 无样式（ID 自 1 起分配）；右半格恒为 0。
type Cell struct {
	R  rune
	W  int
	St uint32
}

// styleInterner 把 ANSI 样式前缀映射为整数 ID。
// Reset 用于长会话周期回收（策略：每次窗口 Resize 时若 ID 数 > 4096 则复位）。
type styleInterner struct {
	nextID uint32
	byID   map[uint32]string
	byKey  map[string]uint32
}

func newStyleInterner() *styleInterner {
	return &styleInterner{
		nextID: 1,
		byID:   map[uint32]string{},
		byKey:  map[string]uint32{},
	}
}

func (s *styleInterner) Intern(ansiPrefix string) uint32 {
	if id, ok := s.byKey[ansiPrefix]; ok {
		return id
	}
	id := s.nextID
	s.nextID++
	s.byID[id] = ansiPrefix
	s.byKey[ansiPrefix] = id
	return id
}

func (s *styleInterner) Style(id uint32) string {
	return s.byID[id]
}

func (s *styleInterner) Reset() {
	*s = *newStyleInterner()
}

// ScreenGrid 是行优先的线性 cell 数组。
type ScreenGrid struct {
	width  int
	height int
	cells  []Cell
	styles *styleInterner
}

func NewScreenGrid(w, h int, styles *styleInterner) *ScreenGrid {
	if w < 0 || h < 0 {
		w, h = 0, 0
	}
	return &ScreenGrid{width: w, height: h, cells: make([]Cell, w*h), styles: styles}
}

func (g *ScreenGrid) Resize(w, h int) {
	if w == g.width && h == g.height {
		return
	}
	if w < 0 || h < 0 {
		w, h = 0, 0
	}
	nw, nh := w, h
	cells := make([]Cell, nw*nh)
	// 保留重叠区域内容（行列取交集）
	cw, ch := min(g.width, nw), min(g.height, nh)
	for y := 0; y < ch; y++ {
		copy(cells[y*nw:y*nw+cw], g.cells[y*g.width:y*g.width+cw])
	}
	g.width, g.height, g.cells = nw, nh, cells
	// 周期回收 style 池
	if g.styles != nil && g.styles.nextID > 4096 {
		g.styles.Reset()
	}
}

func (g *ScreenGrid) Width() int  { return g.width }
func (g *ScreenGrid) Height() int { return g.height }

func (g *ScreenGrid) Set(x, y int, r rune, w int, st uint32) {
	if x < 0 || y < 0 || x >= g.width || y >= g.height {
		return
	}
	g.cells[y*g.width+x] = Cell{R: r, W: w, St: st}
}

// WriteString 从 (x,y) 起按显示宽度写入字符串，返回写入的列数。
func (g *ScreenGrid) WriteString(x, y int, s string, st uint32) int {
	if y < 0 || y >= g.height {
		return 0
	}
	col := x
	for _, r := range s {
		if r == '\n' {
			continue
		}
		w := runewidth.RuneWidth(r)
		if w == 0 {
			w = 1
		}
		if col >= g.width {
			break
		}
		g.Set(col, y, r, w, st)
		if w == 2 && col+1 < g.width {
			g.Set(col+1, y, 0, 0, 0) // 双宽右半格：无独立样式（与 Serialize 跳过规则一致）
		}
		col += w
	}
	return col - x
}

func (g *ScreenGrid) Clear(st uint32) {
	for i := range g.cells {
		g.cells[i] = Cell{St: st}
	}
}

func (g *ScreenGrid) Row(y int) []Cell {
	if y < 0 || y >= g.height {
		return nil
	}
	return g.cells[y*g.width : (y+1)*g.width]
}

// EqualRow 比较两网格第 y 行是否逐 cell 一致。
func (g *ScreenGrid) EqualRow(y int, other *ScreenGrid) bool {
	a, b := g.Row(y), other.Row(y)
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// DirtyRows 返回 cur 相对 prev 内容变化的行号列表（升序）。
func (g *ScreenGrid) DirtyRows(prev *ScreenGrid) []int {
	if prev == nil || prev.width != g.width || prev.height != g.height {
		rows := make([]int, g.height)
		for i := range rows {
			rows[i] = i
		}
		return rows
	}
	var rows []int
	for y := 0; y < g.height; y++ {
		if !g.EqualRow(y, prev) {
			rows = append(rows, y)
		}
	}
	return rows
}
