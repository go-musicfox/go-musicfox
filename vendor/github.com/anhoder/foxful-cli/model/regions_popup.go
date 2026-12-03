package model

// 本文件实现 L2 弹窗覆盖层区域（popupRegion）：App 级 modalStack 的合成
// 内容（= app.compositeModals 的字符串合成结果）解析进网格覆盖层、整帧
// 覆盖到基网格之上（与 compositeModals 语义一致：弹窗画在基内容之上）。
// 注意：与 frame 桥共用同一 interner（g.styles），样式 ID 才能跨帧还原。

// popupRegion 是 App 级覆盖层：把 modalStack 的弹窗内容合成到基网格上。
// 渲染逻辑 = app.compositeModals 的字符串合成 → 解析进网格覆盖层。
type popupRegion struct {
	app   *App
	dirty bool
}

func (r *popupRegion) Rect(_ *App, _ *Main) RegionRect {
	return RegionRect{X: 0, Y: 0, W: r.app.WindowWidth(), H: r.app.WindowHeight()}
}

func (r *popupRegion) RenderInto(g *ScreenGrid, a *App, m *Main) {
	if !a.HasPopup() {
		return
	}
	base := Serialize(g)
	composed := a.compositeModals(base)
	overlay := gridFromString(composed, g.Width(), g.styles)
	// 覆盖层整帧替换（与 compositeModals 语义一致：弹窗画在基内容之上）
	for y := 0; y < min(overlay.Height(), g.Height()); y++ {
		copy(g.Row(y), overlay.Row(y))
	}
	r.dirty = false
}

func (r *popupRegion) Dirty() bool { return r.dirty }
func (r *popupRegion) MarkDirty()  { r.dirty = true }
