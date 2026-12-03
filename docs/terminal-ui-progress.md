# 终端化改造进度与遗留项

本分支（`feat/statusbar-plain`）把界面朝"终端语义"收敛：去 GUI 化、去字体依赖、命令行与上下文操作页面化。以下是当前状态、未完成项与已知问题，供后续接手。

## 已完成

### 状态栏
- 移除 PATH 标签、面包屑、`musicfox` 品牌字与 Powerline 色块；只保留右侧时钟
- 时钟用弱化灰（`Subtitle`），状态更新用主题色（`StatusBarLogo`），错误用 `LoginError`
- 左侧瞬时消息（5s / 错误 8s），右侧时钟常驻；命令行激活时左侧显示 `:命令`（与时钟同色）
- 面包屑的点击/悬停/指针逻辑一并停用

### 播放栏与进度条
- 播放栏全宽居中；去掉按菜单列缩进
- 播放状态指示改为 ASCII：播放 `>>>`、暂停 `_Zz`；收藏标记 ` *`（前空格、后无空格）
- 进度条宽度按实际时间文本计算，时间贴右边缘
- 播放栏鼠标命中基准改为居中偏移（不再用菜单列推算）

### 歌词
- 歌词框：无封面时 = `长句中位数 + 左右各 10`，限制在 `[播放栏宽-20, 播放栏宽+20]`，与播放栏同中心
- 框内左对齐；有封面时从封面右缘起算，不参与居中
- 宽度按显示宽度计算（`ansi.StringWidth`），避免 ANSI 被当宽度

### 菜单
- 双列/单列块整体居中：`menuStartColumn = s0/2 + 4`（宽度沿用原算法）
- 但"真正按内容宽居中"的版本会引发行宽反馈环，已回退，见遗留项

### 命令行（cmus 风格）
- `:` 打开；`Esc` 或"空输入再按退格"取消；`Enter` 执行；`↑↓` 历史；`Tab` 命令名补全
- 命令：`play/pause/toggle`、`next/prev`、`seek <秒|mm:ss>`、`volume <0-100>`、`help`、`quit`
- `play`/`pause` 幂等（不再与 toggle 等价）
- 历史持久化：`~/.local/state/go-musicfox/command_history`（200 条、去重）
- `:help` 等多行输出走状态栏上方的临时面板（组件参与布局，Esc 关闭）
- 命令输入期间屏蔽 App 级快捷键（`q`/`Ctrl+C`/主题切换/Tab 切换）与鼠标事件

### 帮助 / 更新日志
- 帮助改为全屏 Markdown 页面（Glamour），`Esc`/`Enter`/`q` 返回，`j/k` 滚动
- 快捷键表改为列表（Glamour 表格在窄终端会错位）
- 更新日志同样改为全屏页面
- 页面宽度处理改为 ANSI 感知（`ansi.StringWidth/Truncate`）

### 字体与 emoji
- UI 内写死的 emoji 已清除（`⭐️`、`✅`、`❌` → 文本）
- 数据层 emoji 统一过滤：`internal/ui/emoji.go` 的 `emojiToText`，由 `github/gemoji` 生成 1040 条映射（`emoji_table_gen.go`），命中转 `[name]`、未命中删除
- 菜单标题/副标题、播放栏歌名与歌手、状态栏消息已接入
- 箭头符号改 ASCII：`<-`、`up/down`、`j/k`

### 其它
- 裸 TTY 判定 `util.UnicodeSupported()`（`TERM`/locale），启动页欢迎语在不支持 Unicode 时退化为纯文本，不再画块字符 ASCII 艺术字
- vendor 内修了 bubbletea 渲染器宽度口径：`ansi.Truncate/StringWidth`（替代 runewidth），修复含 `❤️` 的菜单行错行/重复行

## 未完成

### 1. 右键上下文操作（进行中，当前不生效）
- 已实现：fork 新增 `Options.ContextMenuOpener` 钩子；`ContextActionsPage` 全屏操作列表（`Enter` 执行、`j/k` 选择、`Esc` 返回）
- 现状：右键实测未打开页面，已加日志 `context opener invoked` 待定位
- 待查：右键事件是否进入 `Main.mouseMsgHandle`、`ContextMenuItems` 是否返回空（`action_menu` 页会直接返回 nil）、`SetPage` 是否被启动页/模态覆盖

### 2. 上下文操作"填充下方空区域"
- 目标：操作列表渲染在歌词与播放栏之间的空白区，不覆盖菜单；空间不足时才全屏
- 需要：内嵌面板组件 + 动态行数 + 溢出时提示"还有 N 项"，或直接升级为 `ContextActionsPage`

### 3. 菜单真正按内容宽居中
- 目标：块宽 = 内容 + 列间距，行尾补白不计入，然后居中
- 障碍：列宽公式依赖 `menuStartColumn`，与居中形成反馈环；需先把列宽改为只依赖窗口宽（`(W-12)/2`），再按内容宽居中；此改法曾因标题截断导致测试失败，需同步调整列宽下限

### 4. 状态栏信息精简（第二阶段）
- 计划：队列/音质等低频信息可配置隐藏；状态栏单行、低视觉权重
- 现状：队列位置已移到播放栏，状态栏只剩消息 + 时钟

### 5. 命令扩展
- 未实现：`:repeat <模式>`、`:shuffle`、`:theme`、`:queue`、`:like/:unlike`
- 未实现：参数级 Tab 补全、光标显示、历史时间戳

### 6. 宽度口径统一
- `runewidth` 与 `ansi.StringWidth` 混用仍是隐患（菜单/歌词已改，其它组件未全面排查）
- 建议：全仓库统一用 `ansi.StringWidth`/`ansi.Truncate`

### 7. 其它遗留
- `vendor/charm.land/bubbletea/v2/foxful_renderer.go` 的宽度修复是 vendor 补丁，需提交到 `github.com/go-musicfox/bubbletea` fork 并打 tag 后更新 `replace`
- 歌词 `CenterEverything`/全屏路径尚未按"框居中、框内左对齐"统一
- `.dsh/`（构建缓存）与 `.dsh-fx6/`（foxful 工作副本）为本地临时目录，不应提交

## 已知问题
- 右键上下文操作不弹出（见上）
- 菜单在大窗口下"内容居中"仍偏左（块宽包含行尾补白）
- 命令行多行输出面板依赖 `SyncLayoutForWindow` 重新计算底部预留，快速连续执行时可能有 1 帧跳变
