package model

// sgrState 累积 SGR 属性状态并输出规范化绝对 SGR 前缀。
//
// lipgloss 嵌套渲染产生的是「重置 + 部分属性」的段序列（每段常以 \x1b[m
// 开头、只设置自己关心的属性），cell 的真实样式是这些段的**累积结果**，
// 而不是最后一段的原文。若网格按"最后一段原文"存储，重放时：
//   - 段间被显式重置吞掉的属性（如嵌套渲染里 \x1b[m 后的纯 bg 段）会
//     让前段的 fg/bold 泄漏进后段（时钟数字 fg==bg 不可见、选中行尾
//     色带、空行被染色——behavior-review 的 C1-C3/I1）；
//   - 未重置的累积属性（fg 段后紧跟只设 bg 的段）会被错误丢弃（I1）。
//
// 本类型按 SGR 语义逐段应用参数（0=全重置；1/2/3/4/5/7/9 及 22-29 开关；
// 30-37/38;2/38;5/39/90-97 前景；40-47/48;2/48;5/49/100-107 背景），
// canonical() 输出等价于终端实态的规范化绝对前缀。解析器对每个 cell
// Intern(canonical())，Serialize 在样式过渡时「重置 + 输出规范化前缀」，
// 重放即与源流终态一致。
//
// 有意忽略清单（与终端实态的分歧仅在外部流含下列参数时出现；本管线只
// 解析 Serialize 自产规范流与 lipgloss 输出，两者均不发射）：21/26/28/29
// 双下划线/取消类（21 在部分终端歧义为 bold-off，忽略是稳妥选择）、
// 8 隐藏、51-57 框线、58/59 下划线色（子参数已吞，见 apply）。

type sgrState struct {
	fgSet  bool
	fgCode string // "37" / "90" / "38;5;200" / "38;2;r;g;b"
	bgSet  bool
	bgCode string

	bold, dim, italic, underline, blink, reverse, strike bool

	canonCache string // canonical() 的 memo（apply/reset 时失效）
	canonValid bool
}

func (s *sgrState) reset() {
	*s = sgrState{}
	s.canonValid = false
}

// apply 应用一条 SGR 序列（形如 "\x1b[38;2;1;2;3m" 或 "\x1b[m"）。
func (s *sgrState) apply(seq string) {
	s.canonValid = false // 段级失效：canonical 只在段边界重算，cell 级零成本
	// 去掉 "\x1b[" 前缀与 "m" 后缀
	body := seq[2 : len(seq)-1]
	if body == "" {
		body = "0" // 空参数 = 0（全重置）
	}
	parts := splitSGRParams(body)
	for i := 0; i < len(parts); i++ {
		p := parts[i]
		switch {
		case p == "0":
			s.reset()
		case p == "1":
			s.bold = true
		case p == "2":
			s.dim = true
		case p == "3":
			s.italic = true
		case p == "4":
			s.underline = true
		case p == "5":
			s.blink = true
		case p == "7":
			s.reverse = true
		case p == "9":
			s.strike = true
		case p == "22":
			s.bold, s.dim = false, false
		case p == "23":
			s.italic = false
		case p == "24":
			s.underline = false
		case p == "25":
			s.blink = false
		case p == "27":
			s.reverse = false
		case p == "29":
			s.strike = false
		case p == "39":
			s.fgSet, s.fgCode = false, ""
		case p == "49":
			s.bgSet, s.bgCode = false, ""
		case p == "38":
			code, next := expandColor(parts, i, "38")
			if code != "" {
				s.fgSet, s.fgCode = true, code
			}
			i = next - 1
		case p == "48":
			code, next := expandColor(parts, i, "48")
			if code != "" {
				s.bgSet, s.bgCode = true, code
			}
			i = next - 1
		case p == "58" || p == "59":
			// 下划线颜色（58;5;n / 58;2;r;g;b；59=默认）：当前无样式使用
			// UnderlineColor（lipgloss 仅 Underline(bool)），先吞掉子参数防
			// 5/2 落成幻影 blink/dim；未来建模时在此补 canonical 输出。
			i = skipColorMode(parts, i) - 1
		case p == "":
			// ECMA-48/xterm：空参数段等价 0（全重置），如 "\x1b[;44m"。
			s.reset()
		case isFgColor(p):
			s.fgSet, s.fgCode = true, p
		case isBgColor(p):
			s.bgSet, s.bgCode = true, p
		}
	}
}

// isFgColor 判断 30-37 / 90-97 前景色代码。
func isFgColor(p string) bool {
	if len(p) != 2 {
		return false
	}
	return (p[0] == '3' && p[1] >= '0' && p[1] <= '7') ||
		(p[0] == '9' && p[1] >= '0' && p[1] <= '7')
}

// isBgColor 判断 40-47 / 100-107 背景色代码。
func isBgColor(p string) bool {
	if len(p) != 2 && len(p) != 3 {
		return false
	}
	if len(p) == 2 {
		return p[0] == '4' && p[1] >= '0' && p[1] <= '7'
	}
	return p[0] == '1' && p[1] == '0' && p[2] >= '0' && p[2] <= '7'
}

// expandColor 解析 base;5;n 或 base;2;r;g;b 子参数（base 为 "38" 或 "48"），
// 返回规范化颜色代码与消费后下标。模式子参数存在但截断/非法时同样消费
// （否则 "5"/"2" 会作为独立参数落成幻影 blink/dim）。
func expandColor(parts []string, i int, base string) (string, int) {
	next := i + 1
	if next >= len(parts) {
		return "", next
	}
	switch parts[next] {
	case "5":
		if next+1 < len(parts) {
			return base + ";5;" + parts[next+1], next + 2
		}
		return "", next + 2 // 吞掉模式子参数
	case "2":
		if next+3 < len(parts) {
			return base + ";2;" + parts[next+1] + ";" + parts[next+2] + ";" + parts[next+3], next + 4
		}
		return "", next + 4 // 吞掉模式子参数（缺失部分也一并消费，防止 r/g/b 落成属性）
	}
	return "", next
}

// skipColorMode 与 expandColor 同构：无建模的颜色模式（58/59 下划线色）
// 吞掉其子参数，防止 5/2 落成幻影属性。返回消费后下标。
func skipColorMode(parts []string, i int) int {
	next := i + 1
	if next >= len(parts) {
		return next
	}
	switch parts[next] {
	case "5":
		return next + 2
	case "2":
		return next + 4
	}
	return next
}

// splitSGRParams 按 ';' 切分 SGR 参数段（保留空段，如 "1;;31"）。
func splitSGRParams(body string) []string {
	var parts []string
	start := 0
	for i := 0; i < len(body); i++ {
		if body[i] == ';' {
			parts = append(parts, body[start:i])
			start = i + 1
		}
	}
	return append(parts, body[start:])
}

// canonical 返回当前状态的规范化绝对 SGR 前缀；全默认时返回 ""。
// 结果缓存在 canonCache：apply/reset 置 canonValid=false，段内每个 cell
// 调用零分配。
func (s *sgrState) canonical() string {
	if s.canonValid {
		return s.canonCache
	}
	var params []string
	if s.bold {
		params = append(params, "1")
	}
	if s.dim {
		params = append(params, "2")
	}
	if s.italic {
		params = append(params, "3")
	}
	if s.underline {
		params = append(params, "4")
	}
	if s.blink {
		params = append(params, "5")
	}
	if s.reverse {
		params = append(params, "7")
	}
	if s.strike {
		params = append(params, "9")
	}
	if s.fgSet {
		params = append(params, s.fgCode)
	}
	if s.bgSet {
		params = append(params, s.bgCode)
	}
	if len(params) == 0 {
		s.canonCache = ""
		s.canonValid = true
		return ""
	}
	s.canonCache = "\x1b[" + stringsJoinSGR(params) + "m"
	s.canonValid = true
	return s.canonCache
}

func stringsJoinSGR(parts []string) string {
	out := ""
	for i, p := range parts {
		if i > 0 {
			out += ";"
		}
		out += p
	}
	return out
}
