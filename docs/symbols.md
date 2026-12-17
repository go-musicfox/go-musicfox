# 主题符号配置

## 位置与继承

在当前主题 `.toml` 文件中定义符号，不放在主 `config.toml` 中。主配置的 `[theme].symbolPreset` 选择 `nerd-font`（默认）、`unicode` 或 `ascii`。

```toml
name = "My Theme"

[symbols]
menuSelection = "=>"
back = "<<"
favorite = "**"
playbackIdle = "[paused]"

[symbols.nerd-font]
favorite = "󰋑"

[symbols.unicode]
favorite = "[喜欢]"

[symbols.ascii]
favorite = "*"

[dark]
primary = "#EA403F"

[light]
primary = "#EA403F"
```

musicfox 为 nerd-font 预设内置了更大的实心锐角 Font Awesome / Material Design 图标：`play`、`pause`、`previous`、`next`、`seekBackward`、`seekForward` 由应用目录注册，`close` 在主题解析阶段套用；快退 / 快进使用 5 秒图标，按住 Ctrl 时按 `seekBackwardLong` / `seekForwardLong` 显示 10 秒图标。这些仍属于内置默认，可被下方主题覆写覆盖。

优先级：**内置预设 → `[symbols]` → `[symbols.<当前预设>]`**。已有主配置中的进度条、频谱字符，以及主题明暗变体中的显式菜单/状态栏分隔符，保留更高优先级。

- 未写该键：继承。
- 普通符号写 `""`：隐藏，并移除图标后的分隔空格。
- 写 `" "`：显示一格空白。
- 多字符普通符号完整显示，不截取首个字符；动作图标按最大图标宽度对齐，返回按钮、播放栏和评论按实际显示宽度计算命中区域。
- 同一主题的明暗变体共用符号定义。切换主题同步更新符号；切换到未配置符号的主题恢复对应内置预设，不继承上一个主题的覆写。
- 编辑磁盘上的主题文件或手动修改预设后重启加载。「Symbol 自检」Markdown 弹窗可查看完整符号目录与显示列宽，底部按钮切换字符集并保存，立即生效；关闭不修改配置，保存失败保留原预设。

旧式进度条、频谱字符留空时继承；明暗主题分隔符省略时继承，显式 `""` 时隐藏。

完整示例见 [`utils/filex/embed/themes/default.toml`](../utils/filex/embed/themes/default.toml)，其中列出所有符号配置键，默认不启用覆写。

配置范围仅限 musicfox 与 foxful-cli 自身的展示。Glamour 的 Markdown 装饰、bubbles 内部帮助分隔符与 spinner、huh 内部加载图标、Lipgloss table 内部省略号保持依赖默认值，不支持主题覆写。共享键仅影响调用方明确读取它的展示点，例如 `spinnerFrames` 只影响 foxful-cli 启动动画，不修改依赖 spinner；`ellipsis` 不修改依赖表格内部省略号。ASCII 模式不强制转换这些依赖内部字符。

## Symbol 自检

首次启动提示仅提供「进行自检」按钮；该按钮和右键菜单底部的「Symbol 自检」打开与帮助相同的 Markdown 弹窗，不增加主菜单项。上下键、PageUp / PageDown、Home / End 或鼠标滚轮浏览内容，Tab / 左右键选择底部字符集按钮，Enter 确认；也可鼠标点击。Esc / q 关闭。

弹窗展示当前字符集的主题符号、隐藏/空白状态、程序计算的列宽、与内置预设不同的覆写值，以及播放图标和网格参考。点击「使用 nerd-font」「使用 unicode」或「使用 ascii」后切换并保存，弹窗刷新显示结果；自动校验只检查字符与网格约束，字体缺字和实际字宽仍需目视确认。切换预设不影响歌曲名等用户内容或依赖内部符号。


## 类型与校验

| 类型 | 可用值 | 可隐藏 |
| --- | --- | --- |
| 文本 | 任意长度的可打印字符串，包括组合字素、多列汉字与多个图标 | 是 |
| 单列单元 | 一个显示列，可包含组成同一个可见单元的多个字符 | 否 |
| 单字符单元 | 一个 Unicode 字符，显示宽度必须为一列 | 否 |
| 字符序列 | 非空字符串，每个字符一列；依次作为动画帧、字符池或密度档位 | 否 |
| 盲文基值 | Unicode/Nerd Font 为 U+2800，ASCII 为空格 | 否 |
| 二维码整格 | 恰好两个显示列，保证二维码模块比例 | 否 |
| 二维码半格 | 恰好一个显示列，与上下半模块对应 | 否 |

所有覆写禁止 ANSI 转义、换行、制表符与其他控制字符，不接受只有零宽字符的字符串。未知键、非字符串值、错误预设表名和不符合网格尺寸的值会报告具体主题配置路径。

ASCII 模式的最终有效符号必须全部为可打印 ASCII。公共表若使用非 ASCII 值，必须在 `[symbols.ascii]` 中提供 ASCII 覆写，或直接将该项放进 `[symbols.unicode]` / `[symbols.nerd-font]`。

边框、进度条、滚动条和频谱是真正的终端单元网格，不能用 `"##"` 替换一个单元。动画序列 `spinnerFrames = "|/-\\"` 表示四帧，不表示一个四字符图标。普通图标没有这项限制，例如 `menuSelection = "[选中]"`、`back = "<< 返回"`、`favorite = "♥♥"`。

`qrDark` / `qrLight` 用于 ASCII 全高二维码，`qrFull` / `qrBlank`、`qrUpper` / `qrLower` 用于 Unicode/Nerd Font 压缩二维码。改变这些字符会影响实际扫码对比度，建议保留默认值。频谱字符与二维码字符独立。

一起听状态栏和播放页「房间详情」按房型使用 `togetherDouble` / `togetherMulti`（Nerd Font：`md-account_multiple` / `fa-users`）。多人房「想切歌」使用 `togetherSkip`（`md-skip_next_circle`），与本地下一曲 `next` 分开配置。多人房聊天入口使用 `roomChat`（`md-chat_outline`）。这些图标均支持主题覆写与隐藏。

## 完整语义目录

以下清单列出 musicfox 与 foxful-cli 合并后的全部键名：框架自有的结构、状态与边框符号保留在 `github.com/anhoder/foxful-cli/symbol`，应用符号由 `internal/symbol` 在包初始化期通过 `Register` 注册。键名大小写敏感，默认值由当前预设提供，具体可参考完整主题示例。


| 配置键 | 类型 |
| --- | --- |
| `play` | 多字符文本，可隐藏 |
| `pause` | 多字符文本，可隐藏 |
| `stop` | 多字符文本，可隐藏 |
| `playPause` | 多字符文本，可隐藏 |
| `previous` | 多字符文本，可隐藏 |
| `next` | 多字符文本，可隐藏 |
| `seekBackward` | 多字符文本，可隐藏 |
| `seekForward` | 多字符文本，可隐藏 |
| `seekBackwardLong` | 多字符文本，可隐藏 |
| `seekForwardLong` | 多字符文本，可隐藏 |
| `repeat` | 多字符文本，可隐藏 |
| `repeatOne` | 多字符文本，可隐藏 |
| `sequential` | 多字符文本，可隐藏 |
| `shuffle` | 多字符文本，可隐藏 |
| `infiniteShuffle` | 多字符文本，可隐藏 |
| `intelligent` | 多字符文本，可隐藏 |
| `volume` | 多字符文本，可隐藏 |
| `muted` | 多字符文本，可隐藏 |
| `song` | 多字符文本，可隐藏 |
| `album` | 多字符文本，可隐藏 |
| `artist` | 多字符文本，可隐藏 |
| `playlist` | 多字符文本，可隐藏 |
| `favorite` | 多字符文本，可隐藏 |
| `unfavorite` | 多字符文本，可隐藏 |
| `like` | 多字符文本，可隐藏 |
| `unlike` | 多字符文本，可隐藏 |
| `dislike` | 多字符文本，可隐藏 |
| `download` | 多字符文本，可隐藏 |
| `lyrics` | 多字符文本，可隐藏 |
| `addToPlaylist` | 多字符文本，可隐藏 |
| `removeFromPlaylist` | 多字符文本，可隐藏 |
| `delete` | 多字符文本，可隐藏 |
| `search` | 多字符文本，可隐藏 |
| `similar` | 多字符文本，可隐藏 |
| `share` | 多字符文本，可隐藏 |
| `externalLink` | 多字符文本，可隐藏 |
| `refresh` | 多字符文本，可隐藏 |
| `selected` | 多字符文本，可隐藏 |
| `playing` | 多字符文本，可隐藏 |
| `controls` | 多字符文本，可隐藏 |
| `comment` | 多字符文本，可隐藏 |
| `reply` | 多字符文本，可隐藏 |
| `copy` | 多字符文本，可隐藏 |
| `detail` | 多字符文本，可隐藏 |
| `genre` | 多字符文本，可隐藏 |
| `mood` | 多字符文本，可隐藏 |
| `scene` | 多字符文本，可隐藏 |
| `language` | 多字符文本，可隐藏 |
| `style` | 多字符文本，可隐藏 |
| `tag` | 多字符文本，可隐藏 |
| `back` | 多字符文本，可隐藏 |
| `up` | 多字符文本，可隐藏 |
| `down` | 多字符文本，可隐藏 |
| `left` | 多字符文本，可隐藏 |
| `right` | 多字符文本，可隐藏 |
| `expand` | 多字符文本，可隐藏 |
| `collapse` | 多字符文本，可隐藏 |
| `success` | 多字符文本，可隐藏 |
| `warning` | 多字符文本，可隐藏 |
| `error` | 多字符文本，可隐藏 |
| `info` | 多字符文本，可隐藏 |
| `close` | 多字符文本，可隐藏 |
| `clock` | 多字符文本，可隐藏 |
| `star` | 多字符文本，可隐藏 |
| `ellipsis` | 多字符文本，可隐藏 |
| `separator` | 多字符文本，可隐藏 |
| `vertical` | 单显示列 |
| `horizontal` | 单显示列 |
| `selectionBar` | 多字符文本，可隐藏 |
| `treeBranch` | 多字符文本，可隐藏 |
| `treeLast` | 多字符文本，可隐藏 |
| `password` | 单字符、单显示列 |
| `progressFull` | 单字符、单显示列 |
| `progressEmpty` | 单字符、单显示列 |
| `barFull` | 单字符、单显示列 |
| `barHalf` | 单字符、单显示列 |
| `empty` | 单字符、单显示列 |
| `dot` | 单字符、单显示列 |
| `line` | 单字符、单显示列 |
| `scrollTrack` | 单显示列 |
| `scrollThumb` | 单显示列 |
| `resize` | 多字符文本，可隐藏 |
| `cornerTopLeft` | 单显示列 |
| `cornerTopRight` | 单显示列 |
| `cornerBottomLeft` | 单显示列 |
| `cornerBottomRight` | 单显示列 |
| `junctionLeft` | 单显示列 |
| `junctionRight` | 单显示列 |
| `junctionTop` | 单显示列 |
| `junctionBottom` | 单显示列 |
| `spinnerFrames` | 非空单列字符序列 |
| `spectrogramLevels` | 非空单列字符序列 |
| `segmentLeft` | 多字符文本，可隐藏 |
| `brailleBase` | 固定编码基值 |
| `qrDark` | 二维码整格（两列） |
| `qrLight` | 二维码整格（两列） |
| `qrUpper` | 二维码半格（一列） |
| `qrLower` | 二维码半格（一列） |
| `segmentRight` | 多字符文本，可隐藏 |
| `qrFull` | 单显示列 |
| `qrBlank` | 单显示列 |
| `breadcrumbSeparator` | 多字符文本，可隐藏 |
| `matrixFrames` | 非空单列字符序列 |
| `glitchFrames` | 非空单列字符序列 |
| `junctionMiddle` | 单显示列 |
| `menuSelection` | 多字符文本，可隐藏 |
| `checkbox` | 多字符文本，可隐藏 |
| `inputPrompt` | 多字符文本，可隐藏 |
| `target` | 多字符文本，可隐藏 |
| `playbackActive` | 多字符文本，可隐藏 |
| `playbackIdle` | 多字符文本，可隐藏 |
| `pathLabel` | 多字符文本，可隐藏 |
| `particle` | 单显示列 |
| `successBadge` | 多字符文本，可隐藏 |
| `errorBadge` | 多字符文本，可隐藏 |
| `scrollUp` | 多字符文本，可隐藏 |
| `scrollDown` | 多字符文本，可隐藏 |
| `tabNotchLeft` | 单显示列 |
| `tabNotchRight` | 单显示列 |
| `togetherDouble` | 多字符文本，可隐藏 |
| `togetherMulti` | 多字符文本，可隐藏 |
| `togetherSkip` | 多字符文本，可隐藏 |
| `roomChat` | 多字符文本，可隐藏 |
