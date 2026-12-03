package model

import (
	"strings"
	"testing"

	"github.com/anhoder/foxful-cli/util"
)

// 状态栏只承载信息：导航（menuTitle / menuStack 变化）不再改变状态栏内容，
// 连续渲染必须命中缓存并输出字节相同的帧。
func TestStatusBarCacheStableAcrossNavigation(t *testing.T) {
	a := &App{windowWidth: 80, windowHeight: 24}
	m := &Main{
		state: mainState{
			menuTitle:            &MenuItem{Title: "Root Menu"},
			menuStack:            &util.Stack{},
			hoveredBreadcrumbIdx: -1,
		},
	}
	sb := &DefaultStatusBar{}

	first := sb.View(a, m)
	second := sb.View(a, m)
	if first != second {
		t.Fatalf("status bar view changed without input change:\n first=%q\nsecond=%q", first, second)
	}

	plain := stripAnsiForTest(first)
	if strings.Contains(plain, "Root Menu") || strings.Contains(plain, "»") {
		t.Fatalf("status bar still renders breadcrumb: %q", plain)
	}
	if !strings.Contains(plain, ":") {
		t.Fatalf("status bar missing clock: %q", plain)
	}
}
