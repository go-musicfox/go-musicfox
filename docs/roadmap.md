# 后续功能实现路径

本文件记录已确认的后续能力、接口来源与实现落点，按建议顺序排列。这里只描述"要做什么、从哪里接"，不记录实现过程；完成后更新状态并链接实现 PR。架构现状仍以 `AGENTS.md` 为准。

## 总览

| # | 能力 | 状态 | 主要依赖 | 主要落点 |
|---|---|---|---|---|
| 1 | 评论体系 | 已实现 | 登录 Cookie | `internal/ui/menu_comment.go` |
| 2 | [曲风浏览](style-browse.md) | 已实现 | 登录（曲风推荐） | `internal/ui/menu_style_*.go`、`style_preference_page.go` |
| 3 | 播客/广播 | 待实现 | 接口可用性实测 | `internal/ui/menu_broadcast.go` |
| 4 | 歌词增强 | 待实现 | 上游 SDK 参数 | `utils/netease/lyric.go` |
| 5 | 听歌数据 | 待实现 | 活动接口开放时间 | `internal/ui/menu_listen_report.go` |
| 6 | 一起听 | 待实现 | 心跳/状态同步设计 | `internal/together` + `internal/ui/menu_together.go` |
| 7 | 榜单新版 | 待实现 | 字段兼容 | `internal/netease/rank.go` |

所有能力共用同一套接入约定，见文末「横向约定」。

## 1. 评论体系（已实现）

- 目标：在 TUI 内浏览歌曲、专辑、歌单评论，支持分页、排序、楼中楼展开、点赞、回复、发表、删除、复制与长评论详情页。
- 入口：歌曲/专辑/歌单的右键菜单。
- 接口：`CommentNew`（顶层列表）、`CommentFloor`（楼层分页）、`CommentAdd` / `CommentReply` / `CommentLike` / `CommentDelete`（写）；`CommentHugList`（抱抱）后续。
- 详细方案与改动清单：[comment-system.md](comment-system.md)。

## 2. 曲风浏览

- 目标：新增「曲风」一级菜单，形成「曲风列表 → 曲风详情（热门歌曲/歌单/歌手）」；新增「曲风推荐」入口。
- 接口：`StyleList`、`StyleDetail`、`StyleSong`、`StylePlaylist`、`StyleArtist`、`StylePreference`；曲风推荐使用 `RecommendCategoryConfigs` / `RecommendCategorySet` / `RecommendCategorySongs`。
- 落点：新增 `menu_style_list.go`、`menu_style_detail.go`、`menu_style_playlist.go`、`menu_style_artist.go`、`menu_style_daily.go`、`style_preference_page.go`；在 `menu_main.go` 增加「曲风推荐」「曲风」；在 `internal/structs/style.go` 定义曲风模型，在 `internal/netease/style.go` 做接口封装与业务码校验。
- 依赖：新增 `charm.land/huh/v2`，偏好多选使用其 `MultiSelect`。
- 实测：曲风列表、详情、歌曲、歌单、歌手匿名可读；`StyleSong` 使用 `cursor` 偏移分页；`StyleDetail` 无效 id 返回 `data=null, code=200`；`RecommendCategory*` 登录态 weapi 可读，xeapi 返回 301「系统错误」。
- 注意：`StylePreference` 是账号级偏好，v1 只读；`RecommendCategory*` 的 SDK 封装默认走 xeapi 会返回 301「系统错误」，实现改用 weapi；`tabs` 字段不应作为隐藏歌单/歌手入口的依据。
- 验收：未登录可浏览曲风；切换曲风后歌曲/歌单/歌手列表正确；曲风推荐配置可保存并在下次启动生效。
- 详细方案：[style-browse.md](style-browse.md)。

## 3. 播客/广播

- 目标：新增「播客/广播」菜单，支持频道列表、当前节目、订阅与播放，复用现有 DJ 播放链路。
- 接口：`BroadcastChannelList`、`BroadcastChannelCurrentinfo`、`BroadcastChannelCollectList`、`BroadcastSub`、`DjPersonalizeRecommend`、`DjDifmAllStyleChannel`、`DjDifmPlayingTracksList`、`VoicelistSearch`、`AidjContentRcmd`。
- 落点：新增 `menu_broadcast.go`、`menu_podcast.go`；播放侧复用 `DjMenu` / `SongsMenu` 与现有节目播放流程。
- 注意：`/api/voice/workbench/*` 属播客创作者工作台，普通账号不可用；`Broadcast*` 的可用性与分页（lastId/score）需实测。
- 验收：频道可连续播放；订阅状态与账号一致；分页无重复、无死循环。

## 4. 歌词增强

- 目标：提升逐字歌词（YRC）覆盖率；支持歌词报错/打点。
- 现状：`utils/netease/lyric.go` 已请求 `/api/song/lyric/v1` 并读取 `yrc`，但参数 `yv` / `ytv` 传 `0`；SDK 的 `LyricNewService` 同样写死 `0`。
- 计划：先实测 `yv=1&ytv=1` 是否返回 `yrc`；若有效，优先推动上游 SDK 暴露参数，或在仓库内封装中直接传参。随后接入 `SearchLyric`（按歌词搜歌）与 `SongLyricsMark*`（打点/纠错）。
- 落点：`utils/netease/lyric.go`、`internal/lyric`、`internal/ui/lyric_renderer.go`。
- 验收：有 YRC 的歌曲逐字高亮；无 YRC 时回退 LRC；打点失败有可读提示。

## 5. 听歌数据

- 目标：年度报告、听歌排行、音乐日历。
- 接口：`ListenDataYearReport`、`SummaryAnnual`、`ListenDataSongPlayRank`、`ListenDataRealtimeReport`、`Calendar`、`RecentListenList`、`RecordRecent*`。
- 落点：新增 `menu_listen_report.go`、`menu_calendar.go`；只读数据适合自定义页面 + 分页。
- 注意：年度报告接口可能只在活动期开放；需处理空数据与未登录。
- 验收：无数据时展示空态；分页与时间范围正确；不阻塞播放。

## 6. 一起听

- 目标：创建/加入房间、同步播放列表与播放指令、心跳保活。
- 接口：`ListentogetherRoomCreate`、`ListentogetherRoomCheck`、`ListentogetherStatus`、`ListentogetherHeatbeat`、`ListentogetherPlayCommand`、`ListentogetherSyncListCommand`、`ListentogetherSyncPlaylistGet`、`ListentogetherAccept`、`ListentogetherEnd`。
- 落点：新增 `internal/together` 包与 `menu_together.go`；与 `internal/player` 状态机对接。
- 注意：需要常驻心跳与冲突处理（本地操作 vs 远端指令），复杂度最高，建议最后做。
- 验收：双端播放/暂停/切歌同步；断线可恢复；退出时正确清理房间与心跳。

## 7. 榜单新版

- 目标：替换或补充现有榜单数据源，支持榜单详情与歌曲分页。
- 接口：`ChartDetail`、`ChartSongDetail`、`TopList`（v4）、`ToplistDetailV2`、`ToplistArtist`。
- 落点：`menu_ranks.go`、`internal/netease/rank.go`。
- 注意：新旧字段差异较大，需兼容现有 `structs.Rank`，避免破坏榜单页。
- 验收：榜单列表与详情一致；分页无重复；旧入口行为不变。

## 横向约定

- 写操作统一走 `NewOperation(...).NeedsAuth()`；耗时任务用 `errorx.Go`，结果用 `notify` 或 i18n 文案提示。
- 新增用户可见文案统一写入 `internal/ui/i18n.go`，不在代码里硬编码中文。
- eapi/xeapi 接口统一在 `internal/netease` 封装，并校验 JSON 业务码（复用 `resolveResponseCode`）。
- 每个能力完成后只更新 `AGENTS.md` 的「功能模块」现状描述，不写实现过程。
- 不接入：广告、创作者后台（`Musician*`、`Fanscenter*`、`Voice*` 工作台）、UGC 审核与考试、营销抽奖。
