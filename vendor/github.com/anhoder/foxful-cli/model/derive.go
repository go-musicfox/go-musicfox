package model

// 本文件实现 L1 增量计算：memoized 派生视图。
// 语义参照 ftui-runtime IVM：按版本失效，脏比例超过阈值回退全量重算。
// 现有 menuItemCache/menuLineCache 迁移为 memoSlice 的实例。

const deriveDirtyThreshold = 0.5

// memo 缓存单个派生值，按源状态版本失效。
type memo struct {
	version uint64
	value   any
}

func (m *memo) get(v uint64) (any, bool) {
	if m == nil || m.version != v {
		return nil, false
	}
	return m.value, true
}

func (m *memo) set(v uint64, val any) {
	m.version = v
	m.value = val
}

// memoSlice 缓存按索引派生的值（如每行菜单项渲染结果），带脏比例回退。
type memoSlice struct {
	version uint64
	values  []any
	dirty   int // 本版本内失效槽位数
	total   int // 本版本窗口内 set 调用次数（新版本首个 set 时清零）
}

func (m *memoSlice) get(v uint64, i int) (any, bool) {
	if m == nil || m.version != v || i < 0 || i >= len(m.values) {
		return nil, false
	}
	if m.values[i] == nil {
		// set 为跨越空洞填充的 nil 槽位不算已缓存：返回 miss，
		// 避免调用方对 (nil, true) 做类型断言 panic。
		return nil, false
	}
	return m.values[i], true
}

func (m *memoSlice) set(v uint64, i int, val any) {
	if m.version != v {
		m.version = v
		m.dirty = 0
		m.total = 0
		m.values = nil
	}
	for i >= len(m.values) {
		m.values = append(m.values, nil)
	}
	m.values[i] = val
	m.total++
}

// invalidate 标记槽位 i 失效并返回是否超过 50% 阈值（true = 调用方应全量重算）。
// 版本切换时整表槽位随版本自然失效，仅重开脏计数；total 保留作比例分母
// （测试语义：填充 10 槽后失效 5 个为 50% 不触发，第 6 个 60% 触发）。
func (m *memoSlice) invalidate(v uint64, i int) bool {
	if m.version != v {
		m.version = v
		m.dirty = 0
	}
	m.dirty++
	return float64(m.dirty)/float64(max(m.total, 1)) > deriveDirtyThreshold
}
