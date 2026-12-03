package model

import (
	"github.com/anhoder/foxful-cli/style"
)

// 本文件实现帧调度：damage accumulator + 按需渲染。
// 语义参照 Chromium DamageAccumulator：脏矩形合并成帧损伤区，无变化不提交。
//
// 接线规则（不变式）：每次渲染输入状态写入必须使缓存失效——要么以
// bumpState 收尾（bumpState = state.bumpVersion + 整帧损伤标记，版本推进
// 使 memo 整表失效），要么标损伤且行级失效由 memo 键字段保证：
//   - SetSelectedIndex、Move*、PrePage/NextPage、enterMenuWithLoading、
//     switchTab、RefreshMenuList、loadingTips 等写入点走前者（见
//     menu_tips.go / events.go / main.go），保证写入后缓存帧必然失效；
//   - hover 走后者：markHoverRow（events.go）永不推版本——只 markFrameDamage
//     损伤 + 失效单行 memo 槽位，行级失效由渲染期键字段校验承担；版本
//     推进会使扫过菜单退化为每帧全行重算（I-1）；
//   - View 空闲时（无损伤、无动画）返回 lastFrame 缓存帧，零渲染零输出
//     （foxfulRenderer 对相同内容不做终端写入）。
//
// 损伤一律标整帧（Task 15 接线）；行级成本由 L1 memo 键字段失效承担
// （hover 单行，见 markHoverRow），区域级损伤未接线。

// damageAccumulator 逐行记录帧损伤区。
type damageAccumulator struct {
	rows []bool
	any  bool
}

func (d *damageAccumulator) AddRow(y int) {
	if y < 0 {
		return
	}
	for len(d.rows) <= y {
		d.rows = append(d.rows, false)
	}
	d.rows[y] = true
	d.any = true
}

func (d *damageAccumulator) AddRect(rect RegionRect) {
	for y := rect.Y; y < rect.Y+rect.H; y++ {
		d.AddRow(y)
	}
}

func (d *damageAccumulator) Reset() {
	clear(d.rows)
	d.any = false
}

func (d *damageAccumulator) Any() bool { return d.any }

// bumpState 是渲染输入状态写入的统一收口：递增 L0 状态版本（L1 派生视图
// 失效）并标记整帧损伤（帧缓存失效）。需要整表失效的写入点必须以
// bumpState 收尾（等价旧约定"写入后调用 state.bumpVersion"），否则空闲时
// View 直接返回旧缓存帧，状态变化不呈现；hover 是有意例外——不推版本，
// 只走损伤 + memo 键字段行级失效（见 markHoverRow 与文件头部接线规则）。
// 状态写入均在 Update 内完成（与 View 串行，无并发），View 消费损伤后
// Reset。
func (m *Main) bumpState() {
	m.state.bumpVersion()
	m.markFrameDamage()
}

// markFrameDamage 把整帧矩形标记进损伤区（Task 15 接线：所有写入点统一
// 标整帧；行级细化由 L1 memo 键字段失效承担，见文件头接线规则）。
func (m *Main) markFrameDamage() {
	m.damage.AddRect(RegionRect{
		X: 0,
		Y: 0,
		W: m.app.WindowWidth(),
		H: m.app.WindowHeight(),
	})
}

// needRender 判定本帧是否需要真正重新渲染（而非返回缓存帧）：
//   - 有损伤：上一帧后有渲染输入状态写入，帧内容必然变化；
//   - loadingTips 非空：加载提示在屏是动画期，每帧都要新鲜渲染；
//   - lastFrame 为空：首帧必须渲染（缓存与损伤区都无从谈起）；
//   - 样式代数过期（style.StyleGeneration() != frameStyleGen）：帧样式在
//     渲染时解析，缓存帧只对写入时刻的样式集有效——任何全局样式集写入
//     （style.SetStyleSet，或 SetAccessibleMode 重建全局样式集；含绕过
//     App 写入路径的外部主题切换，Task 17 I-1）都会让缓存帧过期，无需
//     损伤标记（损伤丢失时此检查兜底）。
func (m *Main) needRender(a *App) bool {
	return m.damage.Any() || m.state.loadingTips != "" || m.lastFrame == "" ||
		style.StyleGeneration() != m.frameStyleGen ||
		// 注册了组件的应用（go-musicfox 播放页：进度条/歌词/播放栏等）必须
		// 禁用空闲帧缓存：组件状态无版本号、由外部 Rerender/鼠标驱动，损伤
		// 模型观测不到（曾导致进度条冻结、clearScreen 后错位变色）。内容
		// 未变时 foxfulRenderer 层仍会跳过输出，空闲 CPU 不受影响。
		len(m.components) > 0
}
