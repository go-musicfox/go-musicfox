# go-musicfox 项目架构文档

> 本文档描述**系统架构、模块职责与开发约定**。变更历史、bug 修复过程、临时规避方案与版本演进细节不写入本文档，判定标准见「文档记录边界」。

## 沟通语言准则

### 重要准则：与用户交流必须使用中文

**所有贡献者、开发者以及 AI 助手在与用户交流时，必须使用中文。**

#### 适用场景
- 代码审查意见和反馈
- Issue 回复和讨论
- Pull Request 描述和评论
- 文档编写（README、CHANGELOG 等除外，代码注释和提交信息仍使用英文）
- AI 助手与用户的对话

#### 例外情况：产物使用英文

简言之：**与人交流用中文，进入仓库历史与标识系统的产物用英文。**

- **Git Commit Message**：使用英文（遵循 Conventional Commits 规范）
- **PR 标题**：使用英文（squash merge 后即成为提交标题）
- **分支名与 tag**：使用英文
- **代码注释**：使用英文（保持代码可读性和国际化标准）
- **代码变量/函数命名**：使用英文（遵循 Go 语言惯例）
- **API 文档和错误消息**：根据实际情况使用中文或英文

PR 描述、review 评论与 issue 讨论属于交流，可使用中文；其中引用的代码、日志、命令行输出与提交信息保持原文，不要翻译。

#### 示例

```markdown
✓ 正确示例（中文交流）：
"这个 PR 优化了歌词封面图圆角渲染，CPU 占用从 10% 降至 2%。"

✗ 错误示例（英文交流）：
"This PR optimizes the lyric cover cornerRadius rendering..."
```

## 编码行为准则

本准则旨在减少 AI 编码常见的错误。**权衡原则**：这些准则偏向谨慎而非速度，对于简单任务可自行判断。

> 本准则改编自 [andrej-karpathy-skills/CLAUDE.md](https://github.com/forrestchang/andrej-karpathy-skills/blob/main/CLAUDE.md)

### 1. 三思而后行

**不要假设。不要隐藏困惑。明确权衡。**

在实现之前：
- 明确陈述你的假设。如果不确定，先问。
- 如果存在多种解释方案，全部提出——不要默默选择一个。
- 如果存在更简单的方案，指出它。有理由时可以反驳。
- 如果有不清楚的地方，停下来。说出哪里不清楚，然后问。

### 2. 简单性优先

**最小代码解决问题。不要 speculative。**

- 不添加需求之外的功能。
- 一次性使用的代码不抽象。
- 不添加未被请求的"灵活性"或"可配置性"。
- 不处理不可能发生的错误场景。
- 如果写了 200 行而可以用 50 行完成，重写。

问自己："高级工程师会觉得这过于复杂吗？"如果是，简化。

### 3. 精准修改

**只触碰必须改的。只清理自己造成的混乱。**

编辑现有代码时：
- 不"改进"相邻代码、注释或格式。
- 不重构没坏的东西。
- 匹配现有风格，即使你可能用不同方式实现。
- 如果发现无关的死代码，指出它——不要删除它。

当你的修改产生孤儿（不再使用的代码）时：
- 移除因你的修改而不再使用的 import/变量/函数。
- 不要移除预先存在的死代码，除非被要求。

**检验标准**：每一行修改都应该能直接追溯到用户的请求。

### 4. 目标驱动执行

**定义成功标准。循环验证直到完成。**

将任务转化为可验证的目标：

| 模糊表述 | 可验证目标 |
|---|---|
| "添加验证" | "为无效输入编写测试，然后让测试通过" |
| "修复 bug" | "编写能复现问题的测试，然后让测试通过" |
| "重构 X" | "确保重构前后测试都通过" |

对于多步骤任务，简要陈述计划：

```
1. [步骤] → 验证: [检查点]
2. [步骤] → 验证: [检查点]
3. [步骤] → 验证: [检查点]
```

明确的目标让你能独立循环验证。模糊的目标（"让它能工作"）需要不断确认。

---

**这些准则生效的标志**：diff 中不必要的修改更少，因过度复杂而返工更少，澄清问题在错误之前而非错误之后提出。

## 项目概述

go-musicfox 是基于 Go 和 bubbletea 的网易云音乐 TUI 客户端，支持 macOS/Linux/Windows。

**技术栈**：
- **UI 框架**：bubbletea + foxful-cli（部分定制）
- **音频处理**：beep、go-mp3、go-flac
- **存储**：BoltDB
- **配置**：TOML + mapstructure；`configs.SetTOMLValue(path, keyPath, value)` 按键路径保真编辑既有 TOML，`configs.UpgradeConfig(path)` 将内嵌默认 TOML 中缺失的叶子项补入对应 table（`upgrade-config` 子命令调用），两者均保留注释、布局、已有值、未知键与原文件权限
- **API**：netease-music SDK

**项目结构**：`cmd/` 入口 | `internal/` 核心业务（22 个包） | `utils/` 工具 | `configs/` 嵌入式配置

## 核心架构

### 应用入口与初始化

**入口**：`cmd/musicfox.go` → `runtime.Run()` → 加载配置 → 数据迁移 → 启动 TUI

### UI 协调器

**文件**：`internal/ui/netease.go`

核心结构包含：login、search、player、lyricService、trackManager 等组件。

独立播放页 `internal/ui/playback/` 在播放且主菜单或一起听房间详情页闲置时展示歌曲信息、播放状态、封面、进度、歌词与频谱；宿主适配与闲置切换集中在 `internal/ui/playback.go`，通过页面依赖接口连接播放器、歌词与共享渲染器。`internal/playback` 提供不依赖终端的封面取色、颜色计算和音频能量算法。`[main.playbackPage]` 控制启用、等待时间与组件可见性，渲染复用主界面样式但不受其显示开关影响。

播放页还支持默认开启、独立配置的封面取色、歌词舞台与能量呼吸，局部配色不改变全局主题，歌词舞台遵循歌词可见性，能量呼吸遵循封面可见性及音频能力；能量呼吸提供 `ripple`（扩散涟漪）、`spectrum`（按角度铺开最近 8 帧频带的径向频谱）与 `pulse`（低频瞬态驱动的冲击波）三种样式，由 `main.playbackPage.energyEffect` 选择；`energyCentroid`、`energyStereo`、`rippleTrail` 分别控制频谱质心配色、立体声分侧与 ripple 样式的子帧拖尾；播放页与能量呼吸均沿用 `main.frameRate` 刷新；暂停时停止自行刷新，由暂停/恢复消息驱动重绘。暂停时保留封面、歌词与进度，能量呼吸静止，不删除或重传已显示的封面。

播放页歌词随窗口高度扩展，原文与译文上下分行；支持鼠标滚轮浏览前后文，停止滚动 3 秒后恢复跟随当前播放进度，切歌时立即恢复。浏览不改变播放进度，歌词高亮仍对应实际播放位置。悬停歌词文字时右侧显示播放按钮，默认使用非选中样式，仅指针悬停按钮本身时高亮；空白区域与空白行不显示，点击定位到该行并继续播放，直播流或未知时长不提供。

播放页进度条支持点击定位，比例与秒粒度沿用主菜单，暂停时定位后继续播放；未知时长与多人房同步状态不允许本地定位。

`internal/ui/playback.go` 统一记录主菜单和一起听房间详情页的键鼠活动，分别通过菜单消息与房间刷新消息自动切换播放页，不打断表单或弹窗。`openPlaybackPage`（默认 `Ctrl+P`）可在播放或暂停时手动打开；`main.playbackPage.idleSeconds <= 0` 仅禁用自动进入，`enable = false` 禁用整个播放页。播放、暂停及切歌过渡时均留在播放页，中断播放时返回原页面；`Esc` 或「收起」返回原页面并重置闲置等待，`q` / `Q` / `Ctrl+C` 直接退出程序。

播放页在进度条上方以一空行分隔提供喜欢（心形）、上一曲、快退、暂停 / 继续、快进、下一曲、收起图标按钮，读取 `favorite`、`previous`、`seekBackward`、`pause` / `play`、`seekForward`、`next`、`close` 语义符号并适配三字符集；快退 / 快进按钮每次定位 5 秒，按住 Ctrl 时改用 `seekBackwardLong` / `seekForwardLong` 图标并定位 10 秒，多人房限制与键盘快进快退一致；直播流或未知时长不显示快退 / 快进按钮。未喜欢心形与其他按钮使用相同默认色，已喜欢使用主题喜欢色，悬停与焦点使用统一控件样式，点击添加或取消喜欢，未登录时提示登录。`Tab` / `Shift+Tab` 循环聚焦（首次聚焦收起），`Enter` 激活焦点按钮。播放控制复用主页面的 `configs.EffectiveKeybindings`，优先于按钮焦点，空格不会激活焦点按钮；自定义播放绑定同样生效。上一曲、下一曲、暂停 / 播放、快退 / 快进与喜欢的按钮回显由播放器业务操作驱动，覆盖键鼠、系统媒体键、远程控制与自动切歌，各按钮独立短暂高亮；播放引擎的外部暂停 / 恢复同样回显，进入页面不重放历史操作。`OpPlayOrToggle` 与 `OpToggle` 均作用于当前播放曲，不依赖背后菜单的选中项；多人房中禁止本地播放、切歌、快进快退与模式切换，音量控制和收起仍可用。
歌曲喜欢能力由 `structs.Song.CanLike()` 统一判定；播客节目不显示主界面与播放页心形按钮，也不调用歌曲喜欢接口。节目资源点赞与播客订阅是独立操作。

### 核心接口

**Menu 接口**（`internal/ui/menu.go`）：
```go
type Menu interface {
    model.Menu
    IsPlayable() bool
    IsLocatable() bool
}
type SongsMenu interface { Songs() []structs.Song }
type PlaylistsMenu interface { Playlists() []structs.Playlist }
```

**Player 接口**（`internal/player/player.go`）：
```go
type Player interface {
    Play(music URLMusic)
    Pause()/Resume()/Stop()/Toggle()
    Seek(duration time.Duration)
    PassedTime()/PlayedTime() time.Duration
    Volume()/SetVolume()/UpVolume()/DownVolume()
    State() types.State
    Close()
}
```

### 播放引擎

| 引擎 | 平台 | 特点 |
|------|------|------|
| Beep（跨平台通用/兜底） | 跨平台 | MP3/FLAC/OGG/WAV；可选 MP3 无缝播放 |
| DLNA | 跨平台 | 设备投送 |
| GStreamer（64 位 Linux 默认优先） | Linux（64 位） | `internal/linuxdriver/gstreamer` 经 purego 零 CGO 懒加载 `libgstreamer-1.0.so.0`（`playbin3`/`playbin`），支持 PipeWire/PulseAudio/ALSA、管线内 pad probe 实时频谱、`about-to-finish` 无缝播放与 Go `appsrc` 灌流；32 位架构或运行时插件探测不可用时 `auto` 在 `NewPlayerFromConfig` 中自动回退 `beep` |
| MPV | 跨平台 | 64 位 Linux 未指定自定义 `bin` 时优先经 `internal/linuxdriver/libmpv`（purego `libmpv.so.2`/`so.1`）进程内直调（含 `loadfile append` 无缝播放），32 位或缺失时自动回退外部进程 IPC 控制；自然结束时暂停并保留播放计时供切歌上报 |
| MPD | Linux | 远程服务器 |
|AVFoundation|macOS|起播期间为 `types.Buffering`，原生播放时钟推进后进入 `types.Playing`；远程歌曲通过 `player.SourceRetryPlayer` 重新解析失效音源，房间结束后不再重试。`player.SeekCachePlayer` 接管 FLAC、MP3 的播放缓存，远程 FLAC 开启缓存时起播后后台下载，关闭缓存时首次跳转才下载临时文件，跳转时切换到本地精确时间轴。|
| MediaPlayer | Windows | WinRT API |

### 事件处理

**文件**：`internal/ui/event_handler.go`

支持 40+ 键盘操作、鼠标事件（单击/双击/滚轮/右键）、可配置快捷键。

### 功能模块

- **歌词**：LRC/YRC 格式，支持 smooth/wave/glow 渲染模式。`lyric.Service` 异步加载歌词并支持取消（`BeginSong` 递增 load ID，新请求作废旧请求，`Stop` 清理状态）；`track.Manager.GetLyric` 用 `singleflight` 合并并发请求。未匹配的云盘歌曲优先获取云盘内嵌歌词，失败回退普通歌词接口。
  主界面与播放页的当前长歌词共用 `internal/lyric` 的时间驱动横向视口，按句持续时间和超出宽度调整速度，保留 ANSI 高亮；暂停时静止，定位后重算，前后文仅截断。主界面歌词支持鼠标滚轮浏览前后文，停止滚动 3 秒后恢复跟随播放进度，浏览不改变播放进度；悬停歌词文字时右侧显示播放按钮，默认非选中样式，仅指针悬停按钮本身时高亮；空白区域与空白行不显示，点击定位到该行并继续播放，直播流或未知时长不显示。
- **播放列表**：列表循环/顺序/单曲循环/随机/无限随机/智能心动模式。随机序由 `internal/playlist` 维护，队列不变时前后切歌在随机序内移动。心动模式可在任意菜单按 `P` 启动，起始歌曲按「我喜欢的音乐」歌单选中项、正在播放的已喜欢歌曲、账号喜欢歌曲 ID 缓存随机选的优先级选取（缓存为空时刷新接口）；仅当起始歌曲正在播放时保留进度并仅替换队列，非播放状态回退为随机喜欢歌曲；未登录时进入登录页并在登录后继续。心动队列耗尽后自动追加下一批推荐并续播，手动切歌同样支持续接。
- **曲风浏览**：一级菜单「曲风」按两级标签浏览歌曲/歌单/歌手，接口封装在 `internal/netease/style.go`；「曲风推荐」读取账号曲风日推，右键「设置曲风偏好」进入 `StylePreferencePage`（Tabs + `huh.MultiSelect`），通过 `RecommendCategory*`（weapi）保存，未登录不展示配置入口。
- **榜单**：一级菜单「排行榜」通过 `internal/netease/rank.go` 读取新版分类榜单并兼容旧列表。详情复用 `PlaylistDetailMenu`，按榜单有序歌曲 ID 快照分批浏览；开始播放或整榜入队前补齐快照，保留歌单评论与播放操作。普通歌单不使用榜单分页。
- **一起听**：一级菜单「一起听」支持创建双人房/多人房、分享链接或 `roomId inviterId [multi]` 加入、从剪贴板加入、退出与重启恢复。`internal/together` 封装双人房间（`sync/playlist`）与多人房间（`multi/match`）API；房间状态由 HTTP 轮询与心跳维护。双人房双向同步播放列表与指令，多人房按 `status` 与 `nextSongs` 跟随播放，禁用本地播放控制和队列修改，保留音量、浏览与收藏，退出后恢复控制。播放控制通过 `together.Player` 与 `internal/ui.Player` 对接；关闭应用时结束房间并停止心跳。
- **历史房间**：「一起听」→「历史房间」按游标读取账号记录，可滚动的详情弹窗区分个人参与报告与房间歌曲，遵循匿名和会员可见范围。`internal/together` 校验账号与房间状态，凭对应邀请加入原房间，或确认后创建新房再次邀请。
- **多人房已播记录**：「我听过」按播放结束时间倒序展示当前房间最近 100 条已播推荐，以业务 ID 区分重复歌曲。与待播列表独立保留焦点和滚动位置，切歌或手动刷新时更新，不改变本地播放队列。
- **一起听匹配**：选中歌曲（`m` / 右键）、当前歌曲（`M`）及「一起听」菜单可选择双人或多人匹配。`internal/together` 按账号隔离请求，`internal/together/mini` 仅在匹配期间接收对应房型的通知；等待弹窗支持取消，保留本地播放。双人匹配经确认与成功通知、多人匹配经房间快照确认后，由 UI 线程校验会话并交给 `together.Manager`，复用对应房型的详情与播放同步。
- **一起听房间详情**：创建、加入、匹配、状态栏与播放页均进入 `internal/ui/together_room_page.go` 的 `TogetherRoomPage`。详情读取 `Manager.Snapshot()` 展示播放进度、成员与角色，支持复制邀请、刷新和确认退出；双人房可共享控制，多人房提供切歌请求、推歌搜索与页内待播操作。邀请支持 `share`/`multishare` 与 `163cn.tv`/`url.cn` 短链。
- **房间播放与待播**：状态栏与播放页用 `Manager.RoomSummary()` 读取缓存的房型、人数及推荐标识。播放页用房型图标打开详情，双人房保留播放控制，多人房以「想切歌」图标（`togetherSkip`）发起请求，收起、喜欢和音量可用。播放页图标按钮按当前操作显示悬停文字。`TogetherRoomPage` 的待播区按游标自动加载全部页面，按推荐业务 ID 去重并保留同歌不同推荐，支持顶歌与经归属校验、确认后的删除本人推荐。
- **多人房聊天**：`internal/together.ChatSession` 按账号及房间会话隔离历史轮询、游标分页、发送回显、未读与草稿。`TogetherRoomPage` 内的聊天视图支持输入、历史浏览和消息操作，不触发闲置切换。播放页 `roomChat` 图标显示未读数，直接打开聊天。无有效聊天室 ID 的房间及双人房不提供该入口。
- **播客/广播**：一级菜单「播客/广播」提供广播电台、DIFM、播客推荐、分类、搜索与「我的播客收藏」；账号订阅使用 `DjSub` / `DjSublist`。节目复用 `DjRadioDetailMenu`，默认按发布时间倒序并显示短日期、节目封面；按 `DjRadioEpisodeId` 查看节目评论。「节目章节」由官方 `programDesc` 时间戳驱动，点击或 Enter 定位当前节目，暂停时恢复，多人房禁止本地定位；页面位于 `internal/ui/podcast_chapters_page.go`。接口位于 `internal/netease/{broadcast,podcast}.go`；直播流与 DIFM 曲目经 `structs.Song.DirectURL` 直链解析，直播流需要支持 HLS 的播放引擎。
  主界面与播放页的进度条共享 `internal/ui/chapterbar` 章节标记与悬停预览，分隔符仅在指针悬停进度条时显示，官方章节按当前节目异步加载；普通歌曲以 `/api/song/chorus` 的副歌区间显示单个「副歌」标记，因仅有点位数据不提供悬停提示，点击定位到副歌起点；边界点击定位章节开头，其余位置保留精确定位，未知时长与多人房禁止本地跳转。
- **自定义 RSS 播客**：一级菜单「播客/广播」的「RSS 订阅」与「我的收藏」的「RSS 播客」共用订阅列表，支持添加、异步刷新、删除 RSS 2.0 / iTunes 与 Atom feed；`internal/rss` 负责抓取、解析、条件请求与内存缓存，订阅列表存于 `config.toml` 的 `[rss].subscriptions`。`structs.Song.RSS` 持久化 feed URL、GUID、单集页面、格式及可选的文本/章节元数据，`track.Manager` 播放时按 GUID 重新解析 enclosure。`internal/rss` 同时解析 `podcast:transcript`、`podcast:chapters` 与 Podlove 内嵌章节，单集操作菜单按需异步加载文本或章节。`internal/audioformat` 按播放引擎判定格式，单集列表标记不支持项，播放时通过 `notify.Notify` 同时触发应用内 toast 与桌面通知。
- **歌词增强**：歌曲接口 `/api/song/lyric/v1` 的 `yrc` 驱动逐字渲染，无 YRC 时回退 LRC；播客按节目 ID 请求 `/api/voice/lyric/get`，下载官方带时间戳的口播文本并接入共享歌词链路，无文本时保持空歌词。当前播放歌曲操作菜单提供「歌词摘录」，通过 `SongLyricsMarkAdd` 写入账号歌词本，失败与未登录均有提示；UI 逻辑位于 `internal/ui/lyric_mark.go`。
- **评论**：歌曲/专辑/歌单右键「查看评论」进入自定义页面 `CommentListPage`，支持顶层分页（推荐/最热/最新）、楼中楼展开与逐页异步加载（同一时刻最多一个请求，失败后停止自动翻页）、点赞、回复、发表、删除（仅自己）、复制与键盘/鼠标操作（hover/单击/双击/右键/滚轮）。根评论经上游 `MarkdownComponent`（Glamour）排版为块级阅读流，正文去除全部终端样式（前景色、背景色、粗体、斜体）后输出纯文本：作者用主色、元信息弱化，点赞右对齐，已点赞的心形用主题红色并支持鼠标点击点赞/取消点赞；头部整行带统一弱色下划线，正文去除 Glamour 固定边距与行尾填充；楼中楼回复使用 tree 风格 `├──` / `└──` 连接符压成单行「作者 回复 @xxx: 内容」，正文同样不带样式，超长时只截断正文并保留作者/回复对象样式，右侧显示点赞数与时间。评论列表与详情页内容超出视口时，阅读列右侧显示垂直滚动条，支持拖动滑块与点击轨道跳转。根评论之间留空行，评论页固定 100 列并居中；选中组用左侧选中色条，hover 用弱色条，色条不延伸至组尾空行；展开楼层后聚焦第一条回复。`v` 或操作弹窗进入 `CommentDetailPage` 查看全文纯文本，作者/时间/点赞在同一行。输入页为 `CommentInputPage`，未登录时先跳转登录。三张评论页标题紧贴顶部状态栏（留 3 行空白），并响应 `WindowSizeMsg`：按新窗口重算居中列、标题行与可视区，清理宽度相关的 Markdown 缓存。展示前统一清洗评论正文、昵称与 IP 中的 ANSI 转义和控制字符，避免用户内容影响终端样式。进入评论页前调用 `coverRenderer.ClearDisplayed()` 清理主界面残留的 Kitty/tmux 封面图。接口封装在 `internal/netease/comment.go`（新 xeapi 写接口失败时回退旧 weapi），数据模型与解析在 `internal/structs/comment.go`。评论页颜色取自 `style.CurrentStyleSet()`；评论正文不使用 Markdown 主题配色。
- **远程控制**：MPRIS(Linux)、Now Playing(macOS)、System Media(Windows)。切歌时先同步清空歌词归属并立即发送基础元数据，音频起播不等待歌词网络请求；歌词后台加载按递增 load ID 执行 last-request-wins 提交，只有歌词 `CurrentSongID` 与当前歌曲一致时才发送 MPRIS `xesam:asText`，加载完成后立即补发元数据。macOS 侧 `internal/macdriver` 在框架不可用时静默降级，禁用对应功能而不影响启动。
- **状态栏组件**：`model.DefaultStatusBar.Components` 注入 `StatusBarComponent`；交互组件实现 `InteractiveStatusBarComponent`，悬停组件额外实现 `HoverableStatusBarComponent.UpdateHover`，均使用局部坐标。房间标识与播放位置计数使用统一悬停样式，点击分别进入房间详情与定位当前播放列表。状态栏只负责布局、悬停分发与指针，不持有业务回调。
- **悬停语义**：颜色沿用所在区域的主题 hover 样式；下划线仅标识左键单击导航到页面、菜单或 URL，原地操作与仅选择的列表行不加下划线。弹窗、右键菜单及通知动作通过 `Navigate` 声明导航语义，不根据回调类型或文案推断；键盘焦点与静态正文排版保持各自语义。
- **菜单长标题**：foxful-cli 在列表可用宽度内循环滚动超长标题，仅当前选中项与鼠标悬停项滚动，其余项静态截断；索引与选择标记保持固定，支持居中、双列与宽字符；滚动不依赖歌曲播放进度。标题与副标题循环回绕处插入当前符号集的 `Separator`，用于区分文本结尾与开头。
- **存储**：BoltDB，保存用户信息、播放状态、播放列表快照、桌面歌词窗口位置/显示器。播放列表快照丢弃依赖临时直链的条目（直播流、DIFM 曲目），避免重启后恢复为不可播放项。
- **扫码登录**：`internal/ui/login_qr_page.go` 经 `internal/ui/qr_login_client.go` 直接请求网易云接口（非 `service.LoginQRService`），以 `req/v3` 的 `SetTLSFingerprintChrome()` 与完整浏览器 Headers 规避反爬检测；轮询每次绑定最新全局 CookieJar（`neteaseutil.GetGlobalCookieJar()`）。
- **网页登录**：页面层 `internal/ui/login_webview_page.go` 平台无关，三平台实现均零 CGO——macOS WKWebView（`internal/macdriver/webkit`）、Windows WebView2（`internal/ui/login_webview_windows.go`，依赖 `13thgoutham/go-webview2` fork）、Linux WebKitGTK（`internal/webkitgtk`，优先 6.0 栈、回退 4.1）。通过原生 cookie API 轮询 HttpOnly 的 `MUSIC_U`；WebView 运行时不可用时「网页登录」入口自动隐藏。
- **实时频谱**：`osx`（macOS）、`gstreamer`（Linux，`internal/linuxdriver/gstreamer` 管线内 `tee` 旁路 `fakesink` pad probe 零权限采集 F32LE PCM）、`beep` 与 `win_media`（Windows，`internal/windriver/wasapi` 纯 Go COM 调 `ActivateAudioInterfaceAsync` 进程级 WASAPI 环回采集，探测失败经 `player.SpectrumAvailabilityProvider` / `player.HasSpectrum` 静默降级不占行）引擎提供 PCM，`internal/player/spectrum.go` 异步分析并用 `harmonica` 弹簧插值。主菜单频谱由 `[main].frameRate` 与 `[main.visualizer]` 控制，播放页由 `main.playbackPage.enable` 与 `showSpectrum` 独立启用并复用渲染样式；macOS 桌面歌词通过 `Controller.SetSpectrumProvider` 绑定音频源，按 `[main.lyric.desktopLyrics].spectrumFPS` 独立刷新（默认 30，上限 60），隐藏或暂停时停止刷新。共享分析器满足各界面的较高帧率，各界面持有独立 PCM 快照缓冲。
- **终端窗口标题**：`[main.windowTitle]` 控制 OSC 2 标题同步；`enable` 默认开启，`idle` 为启动页与无歌曲时的标题（默认 `musicfox`）。启动页以跑马灯滚动 `idle`，播放时显示「歌名 - 歌手」，退出时清空；更新经 `tea.RawMsg` 汇入渲染输出队列。tmux 需开启 `set-titles on` 才会传递到外层终端。
- **主题**：`[dark.app]` / `[light.app]` 的显式非透明 `background` 作为应用与自定义页面整窗背景；未设置或 `transparent` 时保持终端透明。语义色、状态栏、播放栏、弹窗动作按钮（`[dark.popup.action]` 等）、菜单圆角分隔符（`menuSelectedSepLeft`/`menuSelectedSepRight`）与进度条渐变均可覆写，缺省回落到主题调色板。切换主题时以名称写入 `theme.activeTheme`，系统外观变化只切换当前主题的明暗变体。
- **符号集**：`[theme].symbolPreset` 选择 `nerd-font`（默认）、`unicode` 或 `ascii`。`github.com/anhoder/foxful-cli/symbol` 只保留框架自身引用的语义符号；musicfox 在 `internal/symbol` 包初始化期用 `Register` 注册应用符号，二者合并为同一目录，主题覆写、校验与「Symbol 自检」一致生效。注册必须在包初始化期完成，目录冻结后再注册会 panic。主题文件 `[symbols]` 与分预设子表覆写内置预设，普通符号支持多字符与隐藏，绘图单元保留网格约束。主题激活时发布不可变符号表并使布局缓存失效；其他依赖内部字符不接入覆写，用户内容保持原样。完整键与约束见 [docs/symbols.md](docs/symbols.md)。
- **符号自检**：首次提示和右键菜单底部的「Symbol 自检」打开 Markdown 弹窗，复用帮助弹窗的滚动、尺寸与关闭交互，展示完整符号目录、列宽与网格参考。底部按钮切换三种字符集，先持久化再发布符号表；字体覆盖与终端实际字宽由用户目视确认。
- **自定义表单页面**：`internal/ui/page_layout.go` 统一提供标题返回按钮、面包屑、输入框焦点/hover 样式与按钮文本；Search、Login、Last.fm API account 页面按其渲染结果记录命中坐标，并用 `pageSubmitButton`/`pageButton` 同步键盘与鼠标状态。
- **封面图**：Kitty 协议图像渲染在应用背景预留的透明区域，位于文本与单元格背景之下。tmux 内通过 DCS 透传（需 tmux ≥3.3 且 `allow-passthrough on`），启用还要求 `main.lyric.cover.tmuxPassthrough=true`（默认关闭）；开启后强制静态封面、缩图并以 768 KiB 单包 / 1 MiB/s 预算限流，慢写触发退避冷却。herdr pane 使用裸 Kitty 定位序列与静态封面。播放页在窗口尺寸变化后独立刷新封面位置，不依赖主菜单封面开关或播放进度更新。独立页面清理封面须在 deferred `MenuToPage.BeforeEnterMenuHook` 中调用 `coverRenderer.ClearDisplayed()`。
- **版本检查**：`utils/version.CheckUpdate` 仅查询 GitHub 最新稳定 Release；nightly 按基础版本检查后续稳定版，不提示安装同基础版本的稳定版。版本比较支持数字版本段及预发布标识，保留本地 `-dev` 构建的优先级。

## 开发指南

### 添加新菜单

1. 创建 `internal/ui/menu_new_feature.go`，嵌入 `baseMenu`
2. 实现 `Menu` 接口
3. 注册到导航系统

### 添加新播放器引擎

1. 实现 `internal/player.Player` 接口
2. 在 `player.go:NewPlayerFromConfig()` 添加 case
3. 添加配置支持

### 修改快捷键

1. 在 `internal/keybindings/keybindings.go` 定义 `OperateType`
2. 在 `event_handler.go` 添加键映射
3. 在配置文件中添加自定义绑定

### 添加新渲染器

1. 实现 `Update()` 和 `View()` 方法
   需要悬停浮层时额外实现 `model.OverlayComponent.Overlay`，在整窗背景渲染后叠加；弹窗打开时不显示组件浮层。
2. 在 `netease.go:Components()` 注册

### 更新依赖

使用 `make vendor` 更新 vendor 目录，该命令会依次执行 `go mod tidy`、`go mod vendor` 并复制 CGo 依赖的头文件。

```bash
make vendor
```

#### foxful-cli 依赖更新流程

foxful-cli 是本项目的核心 UI 框架，位于 `vendor/github.com/anhoder/foxful-cli/`。更新流程：

1. 在 `go.mod` 中使用 `replace` 指向本地 foxful-cli 仓库开发
2. foxful-cli 改动完成后，在本地仓库 commit 并推送
3. 在 foxful-cli 仓库打 tag（如 `v1.0.5`）
4. 在本项目 `go.mod` 中注释掉本地 `replace`，将版本升为新 tag
5. 执行 `make vendor` 同步 vendor 目录

### Nightly 构建

`.github/workflows/nightly.yaml` 每天北京时间 02:23 构建默认分支，03:23 再次调度作为备用，并支持 `workflow_dispatch` 手动触发。工作流以版本号最高的稳定 `vMAJOR.MINOR.PATCH` tag 为基础，创建带日期与提交标识的本地预发布 tag，以 `MUSICFOX_NIGHTLY=true` 调用 `make release`；无稳定 tag 时终止发布。`.goreleaser.yaml` 统一负责跨平台构建、非 latest 预发布 Release、`go-musicfox-nightly` Formula，以及 macOS 的 `go-musicfox-nightly` / `go-musicfox-macapp-nightly` Cask。Homebrew 配置通过现有 `ACCESS_TOKEN`（需具备 tap 的 contents 写权限）更新到 `go-musicfox/homebrew-go-musicfox`；nightly 不更新稳定版 Formula/Cask 或 WinGet，Actions artifacts 保留 14 天。

Nightly 版本格式为 `v<基础版本>-nightly.<UTC日期YYYYMMDD>.<短提交号>`；短提交号至少 7 位，必要时由 Git 延长以消除歧义。工作流在准备构建环境前检查完整 tag，已存在则跳过构建、发布和产物上传。

### 跨平台构建兼容性

**修改 `Makefile` 或 `hack/` 目录下的构建脚本时，必须确保 Windows 系统兼容。**

#### 原因
go-musicfox 支持 macOS/Linux/Windows 三平台，构建脚本需要在不同环境下正确执行。

#### 检查清单
- [ ] 新增的 target 是否包含 Unix 特有命令（`which`、`cp`、`mkdir -p`、`chmod`、`tar`、`awk` 等）
- [ ] 是否使用 `$(OS)` / `Windows_NT` 条件分支提供 Windows 替代逻辑
- [ ] Shell 脚本（`.sh`）是否有对应的 PowerShell（`.ps1`）实现
- [ ] 路径分隔符是否兼容（使用 `$(PACKAGE_ROOT)` 而非 `` `pwd` ``）
- [ ] 重定向和设备文件是否有 Windows 替代（`nul` 对应 `/dev/null`，`where` 对应 `which`）

#### Windows 兼容模式参考

```makefile
# 使用 OS 条件分支
ifeq ($(OS),Windows_NT)
    # Windows 逻辑
else
    # Unix 逻辑
endif
```

| Unix 写法 | Windows 替代 |
|---|---|
| `which <cmd>` | `where <cmd>` |
| `/dev/null` | `nul` |
| `` `pwd` `` | `$(PACKAGE_ROOT)`（Make 变量） |
| `<cmd> >/dev/null 2>&1` | `<cmd> >nul 2>&1` |
| `<cmd>\|\|{ cmd2; }` | `<cmd>\|\|( cmd2 )` |
| `hack/*.sh` | `hack/*.ps1`（PowerShell 实现） |

**例外**：纯交叉编译/CI 内部工具（如 `hack/init_linux_env.sh`、`hack/init_windows_env.sh` 等 Docker 内部脚本），仅在 Linux Docker 容器中执行，无需适配 Windows。

## 文档维护准则

### 重要准则：修改代码后需维护 AGENTS.md

**所有贡献者在修改代码后，必须检查并更新 AGENTS.md 文档，防止文档腐化。**

#### 何时需要更新文档

| 变更类型 | 动作 |
|---|---|
| 架构变更 | 必须立即更新 |
| 新增/删除核心模块或组件 | 必须补充或移除对应说明 |
| 新增播放器引擎、菜单类型、渲染模式 | 必须更新核心架构章节与开发指南 |
| 公共接口或配置格式变化 | 必须更新接口定义与配置语义 |
| 核心文件或目录重命名、迁移 | 及时更新路径与项目结构 |
| 快捷键变更 | 必须同步 README 的快捷键说明（help 菜单由 keybindings 动态生成，无需手动修改） |
| 细微修复、参数调优、bugfix | **不更新**（见「文档记录边界」） |

### 重要准则：只记录架构与功能，不记录修复细节（文档记录边界）

**AGENTS.md 是架构说明书，不是变更日志。** 任何写入的内容都必须描述系统"当前长什么样、为什么这样组织"，而不是"某次改动为什么被做"。

#### 应当记录
- 模块划分、职责边界与依赖方向
- 公共接口、扩展点与注册方式（新增菜单/引擎/渲染器的步骤）
- 配置项的语义与默认行为
- 平台差异与降级策略（如某功能仅在特定平台可用）
- 关键数据流（入口 → 初始化 → 运行 → 渲染）
- 构建、依赖与发布流程

#### 不应记录
- **Bug 修复的因果叙事**：症状、根因、修复手法
- **Issue / PR 编号引用**及其讨论上下文
- **小改动与调优**：参数微调、格式化、日志、单点性能数字
- **临时规避手段**：workaround、watchdog、冷却、重试次数的实现细节
- **测试细节**：具体测试文件名、测试替身策略、回归用例清单
- **变更历史**：与旧实现的对比、"此前错误/现在修正"的表述
- **计划与限制清单**："后续将…"、"已知限制…"、"不代表…已根治"
- **Agent 工作日志**：任务过程、调试结论、临时假设、已尝试但放弃的方案
- **文件级实现内幕**：私有函数名、锁粒度、goroutine 编排等需要读代码才能理解的细节

以上内容分别归属：变更历史 → `CHANGELOG.md` / Git log；用户可见行为 → `README.md`；特定子系统的深度设计 → 独立 `docs/*.md` 或代码注释。

#### 写法要求
- 使用现在时的陈述句描述现状，例如"tmux 内通过 DCS 透传…"，不写"本次修复了…"
- 每个功能模块最多 3–5 条要点，单条不超过 3 行
- 优先写配置键、接口名、包路径等稳定锚点，避免行号与临时符号
- 同一事实只出现一次；细节已存在于 README/`docs/` 时只保留链接或一句摘要
- 新增条目必须能回答"读者是否会因此改变对系统的理解"；答案为否即删除

#### 判断标准
提交前对每一条新增内容自问：

1. 它是**现状描述**还是**变更说明**？后者不写入。
2. 删掉它，新维护者是否仍能定位代码并正确扩展系统？能则删掉。
3. 它是否只对某次修复有意义、对后续开发无指导价值？是则删除。
4. 它是否依赖具体 issue、PR、commit 才能理解？是则删除。

#### 检查清单
- [ ] 目录结构与核心文件路径与实际代码一致
- [ ] 接口定义与代码一致，无已删除 API
- [ ] 新增功能只以"能力 + 入口 + 配置"的形式描述
- [ ] 无 issue/PR 编号、无 bugfix 过程叙述、无测试文件清单
- [ ] 无重复描述；与 README/CHANGELOG 无矛盾

### 文档腐化警告信号
- 文件路径与实际不符
- 过时的 API 接口描述
- 已删除功能仍出现在文档中
- 章节被按时间顺序堆叠的改动说明填充
- 出现"本次/此前/修复了/临时"等变更叙事词汇
- 与 README/CHANGELOG 存在矛盾

违反此准则可能导致：新贡献者无法理解项目结构、文档失去参考价值、维护成本持续增加。

## Git 提交规范

### 重要准则：Git Commit Message 必须遵循 Conventional Commits 规范

**所有贡献者在提交代码时，必须遵循 [Conventional Commits](https://www.conventionalcommits.org/en/v1.0.0/) 规范。**

**Git Commit Message 必须全部使用英文**：标题、body、footer（含 `BREAKING CHANGE` 描述）不得出现中文或其他非英文自然语言。中文仅用于 PR 描述、Issue 讨论与代码审查意见。

#### 提交格式

```
<type>(<scope>)!: <description>

<body>

<footer>
```

- 标题行：`type` 必填，`scope` 可选，`!` 标记破坏性变更，冒号后接一个空格再接描述
- 标题与 body、body 与 footer 之间各空一行
- 只写标题的提交同样合法；无 body 时不要在标题后追加句点或列表符号

#### Type 类型

| Type | 说明 |
|---|---|
| `feat` | 新功能开发 |
| `fix` | Bug 修复 |
| `docs` | 文档更新 |
| `style` | 代码格式调整（不影响功能） |
| `refactor` | 代码重构（既不修复 bug 也不添加功能） |
| `perf` | 性能优化 |
| `test` | 测试相关 |
| `chore` | 构建工具、辅助工具、配置变更 |
| `revert` | 回滚提交 |

`type` 必须与实际变更一致：行为变化不得用 `chore`/`docs` 隐藏，纯文档改动不得用 `feat`。

#### Scope 约定

可选、小写、单个模块。跨模块改动可省略 scope，或取影响最大的模块，不写 `ui,player` 这类组合。

| Scope | 覆盖范围 |
|---|---|
| `ui` | `internal/ui` 页面、菜单、事件与渲染 |
| `player` | `internal/player` 播放引擎与控制 |
| `lyric` | 歌词获取、解析与渲染 |
| `playlist` | 播放列表模式与随机序 |
| `track` | `internal/track` 歌曲、缓存与目录管理 |
| `login` | 扫码、网页登录与 Cookie 流程 |
| `keybindings` | 快捷键定义与映射 |
| `storage` | BoltDB 持久化与迁移 |
| `configs` | 配置定义、升级与 TOML 编辑 |
| `deps` | `go.mod` 与 vendor 更新 |
| `build` | `Makefile`、`hack/` 与 CI |
| `docs` | 文档 |

#### 标题规则

1. 全部英文，祈使句、现在时：`add`、`fix`、`remove`，不写 `added`、`fixes`、`updating`
2. 不超过 50 字符（硬上限 72），结尾不加句号
3. 描述具体行为：`fix(player): resume mpv after seek`，而不是 `fix: bug`、`update code`、`changes`
4. 不写 issue 编号、不加 `[tag]` 前缀或 emoji
5. scope 后描述使用小写开头（专有名词如 `MPV`、`Kitty` 保持原样）
6. 禁止中文字符：标题、body、footer 与示例提交文本均不得包含中文

#### Body 与 Footer

- **Body**：说明动机与影响（为什么改、改变了哪些行为、兼容性后果），不复述 diff；每行不超过 72 字符，可用 `-` 列表
- **`BREAKING CHANGE: <描述>`**：紧随 `!` 使用，写明破坏点与迁移方式；仅有 `!` 无法让人判断影响范围
- **`Closes #<n>` / `Refs #<n>`**：关联 issue/PR；纯文档或内部重构不必强行关联
- **`Co-authored-by: Name <email>`**：多作者协作
- 依赖升级用 `deps` scope；仅调整构建脚本用 `build` scope；两者混在同一提交时以主要意图为准

#### 提交粒度

- 逻辑变更、格式化/重命名、vendor 同步分开提交，便于 review 与回滚
- 不提交无关文件、调试输出、临时脚本与本地生成物
- 回滚使用 `revert: <被回滚提交的标题>`，在 body 中引用原 commit hash 与原因

#### PR 标题

PR 标题与 commit 标题同规则：`<type>(<scope>): <description>`，英文、祈使句、≤50 字符、结尾无句号、标题内不带 issue 编号。

仓库使用 squash merge，**PR 标题会成为最终提交标题**，因此：

- 不得省略 type，也不得写成一句话描述（如 `首曲前 Resume 致 nil timer 解引用`）
- 不得使用中文；关联 issue 写在 body 的 `Closes #<n>` / `Refs #<n>`
- 修正已有 PR 标题时同样适用，不因历史标题风格而放宽

PR body 可使用中文，但引用的日志、代码与命令保持原文。

#### 示例

功能（含 body 与 footer）：

```
feat(player): add mpv playback engine support

Add an IPC-controlled backend so existing mpv users can reuse their
audio filters and output configuration.

Closes #123
```

修复（单行标题）：

```
fix(lyric): keep active line when switching render mode
```

破坏性变更：

```
refactor(configs)!: move visualizer options under [main.visualizer]

BREAKING CHANGE: keys under `[main].spectrum` are no longer read; migrate
them to `[main.visualizer]` before upgrading.
```

#### 提交前检查

- [ ] 标题与 body、footer 全部为英文，无中文字符
- [ ] 标题符合 `<type>(<scope>): <description>`，≤50 字符，英文祈使句，无句号
- [ ] `type` 与实际变更一致，未用 `chore` 掩盖行为变化
- [ ] body（如有）说明动机与影响，每行 ≤72 字符
- [ ] 破坏性变更同时使用 `!` 与 `BREAKING CHANGE:` footer
- [ ] 无无关文件、调试残留、临时产物；vendor 变更与代码变更已拆分
- [ ] issue 关联写在 footer，而非标题
- [ ] 创建或修改 PR 时：标题为英文 `<type>(<scope>): <description>`，不带 issue 编号与句号
