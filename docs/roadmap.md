# 后续功能实现路径

本文件记录已确认的后续能力、接口来源与实现落点，按建议顺序排列。这里只描述"要做什么、从哪里接"，不记录实现过程；完成后更新状态并链接实现 PR。架构现状仍以 `AGENTS.md` 为准。

## 总览

| # | 能力 | 状态 | 主要依赖 | 主要落点 |
|---|---|---|---|---|
| 1 | 评论体系 | 已实现 | 登录 Cookie | `internal/ui/menu_comment.go` |
| 2 | [曲风浏览](style-browse.md) | 已实现 | 登录（曲风推荐） | `internal/ui/menu_style_*.go`、`style_preference_page.go` |
| 3 | 播客/广播 | 已实现 | 登录（订阅/收藏） | `internal/ui/menu_broadcast.go`、`menu_podcast.go` |
| 4 | 歌词增强 | 已实现 | 登录（歌词摘录） | `utils/netease/lyric.go`、`internal/ui/lyric_mark.go` |
| 5 | 听歌数据 | 待实现 | 活动接口开放时间 | `internal/ui/menu_listen_report.go` |
| 6 | 一起听 | 已实现 | 登录 + 双端联调 | `internal/together` + `internal/ui/menu_together.go` |
| 7 | 榜单新版 | 待实现 | 字段兼容 | `internal/netease/rank.go` |

所有能力共用同一套接入约定，见文末「横向约定」。

## 1. 评论体系（已实现）

- 目标：在 TUI 内浏览歌曲、专辑、歌单评论，支持分页、排序、楼中楼展开、点赞、回复、发表、删除、复制与长评论详情页。
- 入口：歌曲/专辑/歌单的右键菜单。
- 接口：`CommentNew`（顶层列表）、`CommentFloor`（楼层分页）、`CommentAdd` / `CommentReply` / `CommentLike` / `CommentDelete`（写）；`CommentHugList`（抱抱）后续。
- 详细方案与改动清单：[comment-system.md](comment-system.md)。

## 2. 曲风浏览（已实现）

- 目标：新增「曲风」一级菜单，形成「曲风列表 → 曲风详情（热门歌曲/歌单/歌手）」；新增「曲风推荐」入口。
- 接口：`StyleList`、`StyleDetail`、`StyleSong`、`StylePlaylist`、`StyleArtist`、`StylePreference`；曲风推荐使用 `RecommendCategoryConfigs` / `RecommendCategorySet` / `RecommendCategorySongs`。
- 落点：新增 `menu_style_list.go`、`menu_style_detail.go`、`menu_style_playlist.go`、`menu_style_artist.go`、`menu_style_daily.go`、`style_preference_page.go`；在 `menu_main.go` 增加「曲风推荐」「曲风」；在 `internal/structs/style.go` 定义曲风模型，在 `internal/netease/style.go` 做接口封装与业务码校验。
- 依赖：新增 `charm.land/huh/v2`，偏好多选使用其 `MultiSelect`。
- 实测：曲风列表、详情、歌曲、歌单、歌手匿名可读；`StyleSong` 使用 `cursor` 偏移分页；`StyleDetail` 无效 id 返回 `data=null, code=200`；`RecommendCategory*` 登录态 weapi 可读，xeapi 返回 301「系统错误」。
- 注意：`StylePreference` 是账号级偏好，v1 只读；`RecommendCategory*` 的 SDK 封装默认走 xeapi 会返回 301「系统错误」，实现改用 weapi；`tabs` 字段不应作为隐藏歌单/歌手入口的依据。
- 验收：未登录可浏览曲风；切换曲风后歌曲/歌单/歌手列表正确；曲风推荐配置可保存并在下次启动生效。
- 详细方案：[style-browse.md](style-browse.md)。

## 3. 播客/广播（已实现）

- 目标：新增「播客/广播」一级菜单，提供广播电台、按分类/地区筛选、我的广播收藏、音乐电台（DIFM）、播客推荐、播客分类与播客搜索。
- 接口：`BroadcastChannelList`、`BroadcastCategoryRegionGet`、`BroadcastChannelCurrentinfo`、`BroadcastChannelCollectList`、`BroadcastSub`、`DjDifmAllStyleChannel`、`DjDifmPlayingTracksList`、`DjPersonalizeRecommend`、`DjCategoryList`、`DjRadioHot`、`VoicelistSearch`；播客节目列表复用现有 `DjProgramService`。
- 落点：`internal/ui/menu_broadcast.go`、`internal/ui/menu_podcast.go`、`internal/netease/broadcast.go`、`internal/netease/podcast.go`、`internal/structs/broadcast.go`、`internal/structs/podcast.go`；播客搜索作为 `SearchType` 接入现有搜索结果页。
- 播放：广播电台的 `playUrl` 是直播流（m3u8 或 ICY MP3），仅支持流媒体的引擎可播放（beep 会提示切换 mpv）；DIFM 曲目由接口直接返回 `audio` 直链，常规歌曲 URL 接口对同 id 返回空，因此通过 `structs.Song.DirectURL` 交给 `internal/track` 直链解析。直链条目不写入播放快照，重启后不会恢复为不可播放项。
- 实测：广播电台列表与分类/地区匿名可读，`lastId` + `score` 为末项游标，全量列表不严格遵循 `limit`，按 id 去重并以重复游标/空页终止；`currentinfo` 的 `programName` 常为空，部分 RADIO_GPT 频道返回 400「广播电台已下架」，详情页保留订阅入口并展示下架原因。`DjCategoryList`（xeapi）返回「精品播客/情感/脱口秀/知识」等分类树，`DjRadioHot` 按分类 id 分页返回播客，`DjPersonalizeRecommend` 提供个性化推荐，且无 offset；实现一次性以 `limit=500` 拉取（当前服务端约返回 417 条），不做触底追加。`VoicelistSearch` 携带 `e_r=true` 时返回无法解密的响应，直接请求需省略该参数。`AidjContentRcmd` 匿名返回 500，未接入。
- 验收：频道可连续播放；订阅状态与账号一致；分页无重复、无死循环。

## 4. 歌词增强（已实现）

- 目标：保证逐字歌词（YRC）可用与回退，并支持歌词摘录（打点）。
- 实测：`/api/song/lyric/v1` 在 `yv=0/1`、`ytv=0/1` 下返回结果一致；有 YRC 的歌曲始终返回 `yrc`，没有则缺失，无法通过参数提升覆盖率。现有解析与渲染已覆盖 YRC；请求参数改为显式 `1` 以兼容后续 API 变化。
- 搜索：现有「按歌词」搜索（`SearchType=1006`）已可返回歌曲，无需额外接口。
- 摘录：`SongLyricsMark*` 实际语义是「歌词摘录/我的歌词本」，不是歌词报错；当前播放歌曲的右键操作新增「歌词摘录」，将当前行与原/译文写入歌词本，未登录或失败均有可读提示。歌词报错没有公开接口，不做伪造实现。
- 落点：`utils/netease/lyric.go`、`internal/ui/lyric_mark.go`、`internal/ui/action_select.go`。
- 验收：有 YRC 的歌曲逐字高亮；无 YRC 时回退 LRC；摘录失败有可读提示。

## 5. 听歌数据

- 目标：年度报告、听歌排行、音乐日历。
- 接口：`ListenDataYearReport`、`SummaryAnnual`、`ListenDataSongPlayRank`、`ListenDataRealtimeReport`、`Calendar`、`RecentListenList`、`RecordRecent*`。
- 落点：新增 `menu_listen_report.go`、`menu_calendar.go`；只读数据适合自定义页面 + 分页。
- 注意：年度报告接口可能只在活动期开放；需处理空数据与未登录。
- 验收：无数据时展示空态；分页与时间范围正确；不阻塞播放。

## 6. 一起听（已实现）

- 目标：创建双人房/多人房、加入房间、同步播放列表与播放指令、心跳保活，并在状态栏与详情页展示房间状态。
- 接口：双人房使用 `ListentogetherRoomCreate`、`ListentogetherRoomCheck`、`ListentogetherStatus`、`ListentogetherHeatbeat`、`ListentogetherPlayCommand`、`ListentogetherSyncListCommand`、`ListentogetherSyncPlaylistGet`、`ListentogetherAccept`、`ListentogetherEnd`；多人房使用 `multi/room/create`、`multi/match/ack`、`multi/match/status/get`、`multi/match/heartbeat`、`multi/match/exit`。加入方通过分享链接、短链或 `roomId inviterId [multi]` 输入，也可从剪贴板读取链接。
- 落点：新增 `internal/together` 包（API、邀请解析、会话与轮询）与 `internal/ui/menu_together.go`、`together_join_page.go`；状态栏组件与 `TogetherRoomMenu` 提供人数/成员入口、当前歌曲、进度、复制链接、刷新与退出。与 `internal/player` 暴露的播放控制方法对接。
- 协议：双人房 `sync/playlist/get` 返回 `playCommand`（含 `serverSeq`/`userId`）与 `displayList.result`；每 2 秒轮询，收到非本人、更新的 `serverSeq` 后应用 PLAY/PAUSE/GOTO/seek；本地变化上报 GOTO/PLAY/PAUSE/seek，3 秒抑制窗口防止回环；每 5 秒发送心跳。房主在创建/列表变化时 REPLACE 同步播放列表，加入方按房间列表拉取歌曲。多人房 `status` 返回 `roomPlaySongInfo.playSong.songId`、`startTime`、`nextSongs` 与 `multiLtRoomUserAgg.onlineUserInfos`，按其快照切歌并用 `nextSongs` 维持连续播放；多人房没有公开的暂停状态，按播放中处理。客户端不建立长连接，房间成员与播放状态由 2 秒 HTTP 轮询加 5 秒心跳维护；官方 App 的成员实时推送走云信长连接，当前未接入。
- 提示：创建房间后的 TUI toast 带「复制邀请链接」按钮，双人链接包含 `roomId`/`inviterId`，多人链接包含 `roomId`/`inviterUid`/`isFLT=false` 与当前歌曲 ID；短链在加入时跟随跳转后解析。第三方 TUI 无法拦截网易云网页端的「一起听」链接，从聊天复制的链接通过剪贴板加入。
- 注意：多人房创建/加入/推歌/切歌使用易盾 `register/checktoken/v3` 返回的 `checkToken`，缺失时加入会失败；双人房加入前调用 `room/check`，`joinable=false`（如 `status=FULL`、已失效）直接提示房间不可加入；退出与进程关闭调用对应 `end`/`exit` 关闭房间并停止心跳；双端同步仍需用两个账号实际联调。
- 验收：双人房播放/暂停/切歌同步，多人房成员变化与当前歌曲同步；断线可恢复（重新进入菜单按 `status` 恢复房间）；退出时正确清理房间与心跳。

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
