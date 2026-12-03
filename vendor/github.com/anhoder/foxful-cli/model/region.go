package model

// 本文件实现 L2 区域树：视觉块（标题/菜单/状态栏/弹窗/Tabs/加载…）
// 都是 Region，脏标记沿树上溯合并（当前区域树只有一层，O(1) 置位；
// Task 12 接入子区域后保持同一接口）。

// RegionRect 是区域在窗口中的矩形（X/Y 为行起始，W/H 为尺寸）。
type RegionRect struct {
	X, Y, W, H int
}

// Region 是一个可渲染区域。RenderInto 只允许写自身矩形内的 cell。
type Region interface {
	Rect(a *App, m *Main) RegionRect
	RenderInto(g *ScreenGrid, a *App, m *Main)
	Dirty() bool
	MarkDirty()
}

// regionTree 管理区域集合与脏状态。
type regionTree struct {
	regions []Region
	dirty   []bool
}

func newRegionTree(regions ...Region) *regionTree {
	t := &regionTree{regions: regions, dirty: make([]bool, len(regions))}
	// 全部区域初始为脏：首帧必须完整渲染（否则首帧为空帧）。
	for i := range t.dirty {
		t.dirty[i] = true
	}
	return t
}

func (t *regionTree) MarkDirty(r Region) {
	for i, reg := range t.regions {
		if reg == r {
			t.dirty[i] = true
			return
		}
	}
}

func (t *regionTree) DirtyRegions() []Region {
	var out []Region
	for i, reg := range t.regions {
		if t.dirty[i] {
			out = append(out, reg)
		}
	}
	return out
}

func (t *regionTree) ClearDirty() {
	for i := range t.dirty {
		t.dirty[i] = false
	}
}

func (t *regionTree) All() []Region { return t.regions }
