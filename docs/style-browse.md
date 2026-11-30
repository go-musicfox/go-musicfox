# 曲风浏览技术方案

> 对应 [roadmap.md](roadmap.md) 第 2 项。v1 覆盖匿名浏览与每日曲风推荐；账号级曲风偏好写操作和歌曲排序切换放到后续阶段。实现以本文的接口实测与落点为准。

## 1. 目标与范围

### 做

- 新增一级菜单「曲风」：曲风列表 → 子曲风（可选）→ 曲风详情（歌曲 / 歌单 / 歌手）。
- 歌曲页可直接播放；歌单页进入现有 `PlaylistDetailMenu`；歌手页进入现有 `ArtistDetailMenu`。
- 歌曲、歌单、歌手列表都支持触底分页，按 Id 去重，避免重复数据。
- 未登录可浏览曲风列表、详情、歌曲、歌单与歌手。
- 增加「曲风推荐」入口：登录后读取账号的曲风日推歌曲。
- 曲风偏好配置（`RecommendCategory*`）已接入，保存后刷新曲风推荐列表。
- 曲风偏好设置使用自定义页，分类用 `model.Tabs`，标签多选使用 `charm.land/huh/v2` 的 `MultiSelect`。

### 不做（v1）

- 不修改 `StylePreference` 账号级偏好；v1 只读或忽略。当前 SDK 没有提供偏好写接口，不能在未确认语义前提交写请求。
- 不接入 `StyleAlbum`（SDK 已有服务，但不在本项验收范围）。
- 不提供歌曲排序切换。`StyleSong.sort` 的取值语义未确认，v1 固定 `sort=0`。
- 曲风浏览不单独做自定义页面；浏览页复用现有菜单、`PlaylistDetailMenu`、`ArtistDetailMenu` 与 `model.Menu` 的滚动/分页能力。

## 2. 现状与接口实测

SDK 为 `github.com/go-musicfox/netease-music v1.7.0`，曲风相关服务已齐全，不需要改 vendor。

### 2.1 服务清单

| SDK 服务 | 接口 | 加密 | 用途 |
|---|---|---|---|
| `StyleListService` | `/api/tag/list/get` | weapi | 曲风列表 |
| `StyleDetailService` | `/api/style-tag/home/head` | weapi | 曲风详情 |
| `StyleSongService` | `/api/style-tag/home/song` | weapi | 曲风歌曲 |
| `StylePlaylistService` | `/api/style-tag/home/playlist` | weapi | 曲风歌单 |
| `StyleArtistService` | `/api/style-tag/home/artist` | weapi | 曲风歌手 |
| `StylePreferenceService` | `/api/tag/my/preference/get` | weapi | 账号曲风偏好（只读） |
| `RecommendCategoryConfigsService` | `/api/homepage/daily/song/config/get` | weapi（SDK 默认 xeapi） | 每日曲风配置 |
| `RecommendCategorySetService` | `/api/homepage/daily/song/tag/save` | weapi（SDK 默认 xeapi） | 保存每日曲风配置 |
| `RecommendCategorySongsService` | `/api/homepage/category/daily/song/list` | weapi（SDK 默认 xeapi） | 每日曲风歌曲 |

### 2.2 匿名实测结果

以下为无登录 Cookie 的实测结果（2026-11-30）：

| 接口 | 结果 | 关键结构 |
|---|---|---|
| `StyleList` | 200 | `data` 为数组；当前 28 个一级曲风，每个带 `tagId/tagName/enName/level/childrenTags/tabs/picUrl` |
| `StyleDetail` | 200 | `data` 为对象，含 `name/desc/cover/songNum/artistNum/parentNames/tabs` |
| `StyleSong` | 200 | `data.page.{cursor,size,total,more}`；`data.songs[]` 的歌曲字段为 `id/name/ar/al/dt` |
| `StylePlaylist` | 200 | `data.page`；`data.playlist[]` 含 `id/name/cover/songCount/userName/userId/playCount` |
| `StyleArtist` | 200 | `data.page`；`data.artists[]` 为标准歌手结构 |
| `StylePreference` | 200 | 匿名返回空：`data.tagPreferenceVos=[]`、`data.tags=[]` |
| `RecommendCategoryConfigs` | 301（xeapi）/ 200（weapi） | 登录后 weapi 返回 `data.categorys[]`，每项含 `tagVOList` |
| `RecommendCategorySongs` | 200 空响应（xeapi）/ 200（weapi） | 登录后 weapi 返回 `data.dailySongs` 与 `data.tags`（当前选中的分类与标签） |

补充结论：

- `StyleSong` 的 `cursor` 是偏移量。`cursor=3&size=3` 返回第 4～6 首，`page.cursor` 回显请求值，因此下一页游标为 `cursor + len(songs)`。
- `StyleDetail` 对不存在的 `tagId` 返回 `data=null, code=200`；`StyleSong` 返回空 `songs` 与 `more=false`。封装层不能只校验业务码，还要处理空 `data`。
- 当前所有一级、二级曲风的 `tabs` 都是 `["song"]`，但 `StylePlaylist` 与 `StyleArtist` 实测有数据，因此 v1 **不根据 `tabs` 隐藏歌单/歌手入口**，三个入口固定展示。
- `RecommendCategory*` 的 SDK 封装默认使用 xeapi，实测登录态返回 301「系统错误」；改用 weapi 后配置与每日曲风歌曲均返回 200。
- 每日曲风歌曲的选中状态在 `data.tags`：单个分类对象，`tagVOList` 为当前选中的标签；配置接口本身只返回可选项，不返回已选标签。
- `StyleSong.sort`：`sort=1` 返回不同顺序，`sort=2` 的 `total` 变为 30，`sort=3` 与默认相同；语义未确认，v1 不提供切换。
- 曲风浏览接口无需登录；即使未来出现风控，也按 `NeedLogin` 引导登录，不在启动时强制登录。

## 3. 交互设计

### 3.1 主菜单入口

主菜单位置调整：

```text
每日推荐歌曲
每日推荐歌单
我的歌单
我的收藏
私人FM
曲风          ← 新增
曲风推荐      ← 新增
专辑列表
搜索
排行榜
精选歌单
热门歌手
最近播放歌曲
云盘
主播电台
LastFM
帮助
检查更新
```

- 「曲风」放在「私人FM」之后，其后紧邻「曲风推荐」。主菜单行不显示副标题；进入菜单后标题副标题固定显示「右键设置曲风」，不显示账号昵称。
- 新增后检查 `internal/ui/menu_main.go` 里的 `mainMenuHelpIndex` 与 `mainMenuCheckUpdateIndex`，避免帮助/检查更新落到错误菜单。

### 3.2 曲风列表

```text
曲风
────────────────────────────
流行                     Pop
嘻哈说唱                 Hip-Hop
电子                     Electronic
摇滚                     Rock
民谣                     Folk
...
```

- 一级曲风标题为 `tagName`，副标题为 `enName`。
- `Enter`：
  - 无 `childrenTags`：直接进入曲风详情。
  - 有 `childrenTags`：进入子曲风列表。
- `IsSearchable() = true`，复用菜单的本地过滤。

### 3.3 子曲风列表

```text
流行
────────────────────────────
全部（流行）
华语流行
粤语流行
欧美流行
KPop
日本流行
...
```

- 第一行固定为「全部（父曲风）」，进入父曲风的详情，保证一级曲风本身也可浏览。
- 其余行为子曲风，进入子曲风详情。
- 子曲风标题为 `tagName`，副标题为 `enName`。
- 当前数据最多两级；解析层递归兼容更多层级，UI 只展开两级，更深层忽略。

### 3.4 曲风详情

```text
流行
────────────────────────────
歌曲
歌单
歌手
```

- 三个入口固定展示。
- 进入时请求 `StyleDetail`，成功后用 `songNum` / `artistNum` 作为副标题；详情失败不阻塞三个入口。
- 三个子菜单分别请求自己的第一页数据。
- `Enter` 歌曲行播放；歌单行进入 `PlaylistDetailMenu`；歌手行进入 `ArtistDetailMenu`。

### 3.5 歌曲 / 歌单 / 歌手列表

- 歌曲：双行标题 + 歌手；`IsPlayable() = true`；选中最后一行继续下移时加载下一页。
- 歌单：标题为歌单名；`SubMenu` 返回 `NewPlaylistDetailMenu(baseMenu, playlist.Id)`。
- 歌手：标题为歌手名；`SubMenu` 返回 `NewArtistDetailMenu(baseMenu, artist.Id, artist.Name)`。
- 三页均 `IsSearchable() = true`。
- 首次加载失败：保持空菜单并提示 `MsgStyleLoadFailed`，不阻塞返回。
- 追加页失败：保留已有列表、游标不前进，提示失败；再次触底可重试。
- 列表为空：提示 `MsgStyleEmpty`，菜单保持空态。

### 3.6 曲风推荐

```text
曲风推荐
────────────────────────────
歌名                   歌手
...
```

- 仅登录后可用；未登录或接口返回 `NeedLogin` 时进入登录页，登录成功后回调重新进入。
- 数据来自 `RecommendCategorySongs`，不传额外参数。
- 同日缓存，复用现有 `timex.IsSameDate` 模式。
- 右键/操作弹窗增加「设置曲风偏好」，进入自定义页 `StylePreferencePage`。
- 偏好页布局：

```text
← 设置曲风偏好

 󰎈 曲风 │ 󰱨 情绪 │ 󰿎 场景 │ 󰗊 语种 │ 󰏘 主题

  > [x] 嘻哈/说唱
    [ ] 电音
    [ ] 民谣
    [x] 华语流行

 [ 使用当前分类 ]

space 切换 · s 使用当前分类 · h/l 切换分类 · esc 返回
```

- 分类用 `model.Tabs` 管理状态，页面自绘带 `│` 分隔符的 Tab 行；每个 Tab 前置 Nerd Font 语义图标（`󰎈` 曲风、`󰱨` 情绪、`󰿎` 场景、`󰗊` 语种、`󰏘` 主题），Tab 与标签列表之间保留一个空行。
- 页面颜色全部取自 `style.CurrentStyleSet()`（选中项、按钮、Muted 等），不使用旧版 `util.PrimaryColor`，切换主题后标题、Tab、标签行、箭头、保存按钮和提示都会同步。
- 标签列表用 `charm.land/huh/v2` 的 `MultiSelect`；`huh.MultiSelect` 负责上下移动、space 切换与 viewport。选项超出可视区时，列表上方/下方显示 `Muted` 的 `↑` / `↓` 提示，箭头与 `[ ]` 右侧的标签文本列对齐。
- 鼠标支持：Tab 可 hover/点击切换分类，标签行可点击切换，保存/返回可点击，标签区域支持滚轮；鼠标移动会显示 pointer。标签行点击通过 `home + down + space` 驱动 Huh 的内部光标，兼容其无公开 cursor setter 的实现。
- 颜色层级：选中标签使用主色加粗；当前光标行与鼠标 hover 行使用主色常规字重；hover 不覆盖选中状态，因此不会比选中项更显眼。
- 切换 Tab 本身保留本地选择，切回未操作的分类会恢复；在某个分类勾选/取消标签后，其他分类的本地选择会被清除，因为保存只接受一个 `categoryId`；点击保存提交当前分类。
- 保存调用 `RecommendCategorySet`，成功后返回「曲风推荐」并刷新；失败保留选择并提示。
- 当前选中项从曲风推荐歌曲响应的 `data.tags` 读取；配置读取失败时提示 `MsgStyleLoadFailed` 并拒绝进入偏好页。

## 4. 数据流

```text
主菜单「曲风」
  └─ StyleListMenu
       ├─ BeforeEnterMenuHook → netease.FetchStyleList
       └─ 选中一级曲风
            ├─ 有子曲风 → StyleSubListMenu
            │    ├─ 选中「全部」→ StyleDetailMenu(parent)
            │    └─ 选中子曲风 → StyleDetailMenu(child)
            └─ 无子曲风 → StyleDetailMenu
                 └─ StyleDetailMenu
                      ├─ 歌曲 → StyleSongMenu
                      │    ├─ BeforeEnterMenuHook → FetchStyleSongs(tag,0)
                      │    └─ BottomOutHook → FetchStyleSongs(tag,cursor)
                      ├─ 歌单 → StylePlaylistMenu → PlaylistDetailMenu
                      └─ 歌手 → StyleArtistMenu → ArtistDetailMenu

主菜单「曲风推荐」
  └─ DailyStyleRecommendMenu
       ├─ BeforeEnterMenuHook → FetchStyleRecommendSongs
       └─ 设置曲风偏好 → openStylePreferencePage → StylePreferencePage
            ├─ RecommendCategoryConfigs 分类标签 + 已选标签
            └─ 保存 → SaveStyleRecommend
```

## 5. 数据结构

新增 `internal/structs/style.go`：

```go
type StyleTag struct {
    Id       int64
    Name     string
    EnName   string
    Level    int
    PicUrl   string
    Children []StyleTag
}

type StyleDetail struct {
    Id          int64
    Name        string
    EnName      string
    ParentNames string
    Desc        string
    Cover       []string
    SongNum     string
    ArtistNum   string
}
```

字段来源：

| 字段 | JSON 路径 | 说明 |
|---|---|---|
| `StyleTag.Id` | `tagId` | `StyleList` 与详情 |
| `StyleTag.Name` | `tagName`（列表）/ `name`（详情） | 列表与详情字段名不同 |
| `StyleTag.EnName` | `enName` | 缺失时留空 |
| `StyleTag.Level` | `level` | 一级为 1，二级为 2 |
| `StyleTag.PicUrl` | `picUrl` | 列表项可能没有 |
| `StyleTag.Children` | `childrenTags` | 可能为 `null` |
| `StyleDetail.Desc` | `desc` | 可能为空 |
| `StyleDetail.Cover` | `cover` | 字符串数组，可能为空 |
| `StyleDetail.SongNum` | `songNum` | 服务端返回字符串，如 `999999+` |
| `StyleDetail.ArtistNum` | `artistNum` | 同上 |
| `StyleDetail.ParentNames` | `parentNames` | 二级曲风为父曲风名 |

解析函数：

```go
func NewStyleTag(data []byte) (StyleTag, error)
func ParseStyleTags(data []byte) []StyleTag       // 读取顶层 data 数组
func NewStyleDetail(data []byte) (StyleDetail, error) // 读取 data 对象
```

- 全部使用 `jsonparser` 容错读取，缺失字段不返回错误。
- `childrenTags` 递归解析；单个子标签解析失败时跳过该子标签，不影响父级。
- `StyleDetail` 的 `data` 为 `null` 或缺失时返回零值，调用方按「详情不可用」处理。

## 6. 接口封装

新增 `internal/netease/style.go`，复用 `song.go` 的 `resolveResponseCode`，不重复实现业务码校验。

```go
const stylePageSize = 50

type StylePage[T any] struct {
    Items      []T
    Cursor     int64
    NextCursor int64
    Total      int64
    More       bool
}

func FetchStyleList() ([]structs.StyleTag, _struct.ResCode)
func FetchStyleDetail(tagID int64) (structs.StyleDetail, _struct.ResCode)
func FetchStyleSongs(tagID, cursor int64) (StylePage[structs.Song], _struct.ResCode)
func FetchStylePlaylists(tagID, cursor int64) (StylePage[structs.Playlist], _struct.ResCode)
func FetchStyleArtists(tagID, cursor int64) (StylePage[structs.Artist], _struct.ResCode)
```

分页封装示例：

```go
func FetchStyleSongs(tagID, cursor int64) (StylePage[structs.Song], _struct.ResCode) {
    svc := service.StyleSongService{
        TagId:  strconv.FormatInt(tagID, 10),
        Cursor: strconv.FormatInt(cursor, 10),
        Size:   strconv.Itoa(stylePageSize),
        Sort:   "0",
    }
    rawCode, resp := svc.StyleSong()
    if code := resolveResponseCode(rawCode, resp); code != _struct.Success {
        return StylePage[structs.Song]{}, code
    }

    page := StylePage[structs.Song]{
        Cursor: cursor,
    }
    page.Total, _ = jsonparser.GetInt(resp, "data", "page", "total")
    more, moreErr := jsonparser.GetBoolean(resp, "data", "page", "more")

    _, _ = jsonparser.ArrayEach(resp, func(value []byte, _ jsonparser.ValueType, _ int, _ error) {
        if song, err := structs.NewSongFromShortNameSongsJson(value); err == nil {
            page.Items = append(page.Items, song)
        }
    }, "data", "songs")

    page.NextCursor = cursor + int64(len(page.Items))
    if moreErr == nil {
        page.More = more
    } else {
        page.More = page.Total > page.NextCursor
    }
    if page.More && len(page.Items) == 0 {
        page.More = false
    }
    return page, _struct.Success
}
```

歌单与歌手同理：

- 歌单读取 `data.playlist`，用 `structs.NewPlaylistFromJson`（响应已有 `id/name`，缺少 `creator` 不影响）。
- 歌手读取 `data.artists`，用 `structs.NewArtist`。
- 三者的 `page.cursor` 回显请求值，下一页统一用 `NextCursor = cursor + len(items)`；若服务端未来返回递增游标，以响应值覆盖 `NextCursor`。

列表封装：

```go
func FetchStyleList() ([]structs.StyleTag, _struct.ResCode) {
    svc := service.StyleListService{}
    rawCode, resp := svc.StyleList()
    if code := resolveResponseCode(rawCode, resp); code != _struct.Success {
        return nil, code
    }
    return structs.ParseStyleTags(resp), _struct.Success
}
```

每日曲风接口：

```go
func FetchStyleRecommendSongs() ([]structs.Song, _struct.ResCode)
func FetchStyleRecommendConfig() (StyleRecommendConfig, _struct.ResCode)
func SaveStyleRecommend(tagIDs []int64, categoryID int64) (_struct.ResCode, string)
```

- `FetchStyleRecommendSongs` 读取 `data.dailySongs`，复用 `NewSongFromShortNameSongsJson`。
- `FetchStyleRecommendConfig` 读取 `data.categorys[].tagVOList`，并额外请求每日曲风歌曲以读取 `data.tags` 中的已选标签。
- `SaveStyleRecommend` 以 weapi 调用 `tag/save`，请求体为 `tags={"tagIds":[...],"categoryId":...}`，返回 `(ResCode, message)`。
- `RecommendCategory*` 不走 SDK 的 xeapi 封装；weapi 实测可用，xeapi 返回 301「系统错误」。301 且 message 不含「登录」时映射为 `UnknownError`，避免误跳登录页。
- `StylePreference` v1 不写；如需读取，单独封装 `FetchStylePreferenceTags()`，解析失败静默返回空，不影响主流程。

## 7. UI 组件

### 7.1 文件与类型

| 文件 | 类型 |
|---|---|
| `internal/ui/menu_style_list.go` | `StyleListMenu`、`StyleSubListMenu` |
| `internal/ui/menu_style_detail.go` | `StyleDetailMenu`、`StyleSongMenu` |
| `internal/ui/menu_style_playlist.go` | `StylePlaylistMenu` |
| `internal/ui/menu_style_artist.go` | `StyleArtistMenu` |
| `internal/ui/menu_style_daily.go` | `DailyStyleRecommendMenu` |
| `internal/ui/style_preference_page.go` | `StylePreferencePage` |

`StyleListMenu`：

```go
type StyleListMenu struct {
    baseMenu
    menus  []model.MenuItem
    tags   []structs.StyleTag
    loaded bool
}
```

- `GetMenuKey() = "style_list"`。
- `BeforeEnterMenuHook`：首次加载成功后置 `loaded=true`；再次进入不重复请求。曲风列表是静态数据，进程内缓存即可。
- `SubMenu`：根据 `len(tag.Children)` 返回 `StyleSubListMenu` 或 `StyleDetailMenu`。
- `IsSearchable() = true`。

`StyleSubListMenu`：

```go
type StyleSubListMenu struct {
    baseMenu
    parent structs.StyleTag
    menus  []model.MenuItem
}
```

- `GetMenuKey() = fmt.Sprintf("style_sub_list_%d", parent.Id)`。
- 构造时直接生成「全部（父曲风）」+ 子曲风菜单，不再发请求。
- `SubMenu(0)` 返回父曲风详情；其余返回对应子曲风详情。

`StyleDetailMenu`：

```go
type StyleDetailMenu struct {
    baseMenu
    tagID  int64
    menus  []model.MenuItem
    detail structs.StyleDetail
}
```

- `GetMenuKey() = fmt.Sprintf("style_detail_%d", tagID)`。
- 构造时固定生成「歌曲」「歌单」「歌手」三项；`BeforeEnterMenuHook` 请求详情并写入副标题，失败静默保留静态文案。
- `SubMenu` 返回三个列表菜单。

`StyleSongMenu`：

```go
type StyleSongMenu struct {
    baseMenu
    tagID    int64
    menus    []model.MenuItem
    songs    []structs.Song
    cursor   int64
    hasMore  bool
    loading  bool
    seen     map[int64]struct{}
}
```

- `GetMenuKey() = fmt.Sprintf("style_songs_%d", tagID)`。
- `IsPlayable() = true`，`IsSearchable() = true`。
- `BeforeEnterMenuHook`：只在 `len(songs)==0` 时拉第一页。
- `BottomOutHook`：`hasMore && !loading` 时拉下一页；成功后追加并更新 `cursor`、`hasMore`；失败回滚 `loading`，不移动游标。
- 去重：按歌曲 Id 跳过已存在项；`seen` 在首次加载时初始化。
- `Songs()` 返回 `m.songs`，供播放与右键操作使用。

`StylePlaylistMenu` / `StyleArtistMenu`：

- 结构与 `StyleSongMenu` 同构，分别持有 `[]structs.Playlist` / `[]structs.Artist`。
- 实现 `Playlists()` / `Artists()`，供分享、右键与现有菜单接口识别。
- `SubMenu` 分别进入现有详情菜单。
- 同样使用 `cursor/hasMore/loading/seen`，按 Id 去重。

### 7.2 分页约定

- 页大小统一 `stylePageSize = 50`；服务端支持 `size` 参数。
- 首次请求 `cursor=0`；下一页 `cursor=m.cursor`。
- `hasMore` 只信 `data.page.more`；该字段缺失时用 `total > nextCursor` 推断。
- 追加失败不改变 `cursor`，用户再次触底可重试。
- 同一菜单实例只允许一个追加请求在途，避免 `BottomOutHook` 连续触发导致重复页。
- 列表为空时 `hasMore=false`，避免无限触底。

### 7.3 文案

新增 `internal/ui/i18n.go` 文案：

| MessageID | 中文 |
|---|---|
| `MsgStyleAll` | 全部（%s） |
| `MsgStyleSongs` | 歌曲 |
| `MsgStylePlaylists` | 歌单 |
| `MsgStyleArtists` | 歌手 |
| `MsgStyleEmpty` | 该曲风暂无内容 |
| `MsgStyleLoadFailed` | 曲风加载失败 |
| `MsgStyleDailyEmpty` | 暂无曲风推荐，请稍后再试 |
| `MsgStylePreference` | 设置曲风偏好 |
| `MsgStylePreferenceSave` | 使用当前分类 |
| `MsgStylePreferenceSaved` | 曲风偏好已保存 |
| `MsgStylePreferenceFailed` | 曲风偏好保存失败 |
| `MsgStylePreferenceNeedLogin` | 请先登录后再设置曲风偏好 |
| `MsgStyleRecommendHint` | 右键设置曲风 |
| `MsgStylePreferenceHint` | space 切换 · s 使用当前分类 · h/l 切换分类 · esc 返回 |

主菜单标题现有实现直接写中文；新增菜单标题遵循同一风格，其余用户可见提示走 i18n。

### 7.4 登录与错误处理

- 曲风浏览接口若返回 `NeedLogin`：`ToLoginPage(EnterMenuCallback(main))`，登录成功后重新进入当前菜单。
- `TooManyRequests`：提示稍后重试，不清空已有列表。
- 网络错误：首次加载提示 `MsgStyleLoadFailed`；追加页保留原列表。
- 曲风推荐与偏好配置必须登录；未登录不发起请求，直接引导登录。

## 8. 曲风推荐

SDK 的 `RecommendCategory*` 默认走 xeapi，登录态实测返回 301「系统错误」；改用 weapi 后配置与每日曲风歌曲正常返回。实现直接以 weapi 调用这三个接口。

### 8.1 配置读取

```go
type StyleRecommendTag struct {
    CategoryID   int64
    CategoryName string
    TagID        int64
    Name         string
}

type StyleRecommendCategory struct {
    ID   int64
    Name string
    Tags []StyleRecommendTag
}

type StyleRecommendConfig struct {
    Categories     []StyleRecommendCategory
    SelectedTagIDs []int64
    CategoryID     int64
}
```

- `RecommendCategoryConfigs` 读取 `data.categorys[].tagVOList`，得到可选分类与标签。
- 已选标签来自每日曲风歌曲响应的 `data.tags`（单个分类对象，含 `tagVOList`）；配置接口本身不返回已选标签。
- 不使用 `StylePreference` 作为每日曲风配置来源，两者语义不同。

### 8.2 保存

- `StylePreferencePage` 用 `model.Tabs` 展示分类、`huh.MultiSelect` 展示标签；一次只保留一个分类的选择。
- `huh.MultiSelect` 由 `openStylePreferencePage` 注入 `huh.NewDefaultKeyMap()` 与项目主题映射；页面拦截 `s` 保存、`esc` 返回、`h/l`/`tab` 切换分类。
- 「保存」将 `{tagIds:[...], categoryId:...}` 编码为 JSON 放入 `tags` 字段，走 weapi `tag/save`。
- 保存成功后清空「曲风推荐」菜单缓存并刷新列表。
- 保存失败保留本地选择，提示服务端 message 或 `MsgStylePreferenceFailed`。
- 未登录不展示「设置曲风偏好」入口；配置读取失败时不进入偏好页。

### 8.3 回退

- 登录态实测发现 `RecommendCategoryConfigs` 或 `RecommendCategorySet` 不可用时，只保留只读的「曲风推荐」入口，不展示偏好设置。
- `RecommendCategorySongs` 为空时提示 `MsgStyleDailyEmpty`，不回退到普通每日推荐，避免用户误以为两套数据相同。

## 9. 改动清单

| 文件 | 类型 | 改动 |
|---|---|---|
| `internal/structs/style.go` | 新增 | `StyleTag`、`StyleDetail`、`NewStyleTag`、`ParseStyleTags`、`NewStyleDetail` |
| `internal/netease/style.go` | 新增 | 列表/详情/歌曲/歌单/歌手分页封装；每日曲风只读与保存封装 |
| `internal/ui/menu_style_list.go` | 新增 | `StyleListMenu`、`StyleSubListMenu` |
| `internal/ui/menu_style_detail.go` | 新增 | `StyleDetailMenu`、`StyleSongMenu` |
| `internal/ui/menu_style_playlist.go` | 新增 | `StylePlaylistMenu` |
| `internal/ui/menu_style_artist.go` | 新增 | `StyleArtistMenu` |
| `internal/ui/menu_style_daily.go` | 新增 | `DailyStyleRecommendMenu`、`openStylePreferencePage` |
| `internal/ui/style_preference_page.go` | 新增 | `StylePreferencePage`（Tabs + huh.MultiSelect） |
| `internal/ui/menu_main.go` | 修改 | 插入「曲风推荐」「曲风」；调整帮助/检查更新索引 |
| `internal/ui/i18n.go` | 修改 | 曲风相关 MessageID 与中文文案 |
| `internal/structs/style_test.go` | 新增 | 列表/详情解析、缺失字段、空 `data` |
| `internal/netease/style_test.go` | 新增 | 业务码、分页游标、空列表、异常响应 |
| `internal/ui/menu_style_test.go` | 新增 | 子菜单映射、分页去重、触底保护、空态 |
| `AGENTS.md` | 修改 | 实现完成后在「功能模块」补充曲风能力（只写现状） |

新增 `charm.land/huh/v2` 依赖并执行 `make vendor`；其余 vendor 变更仅来自该依赖。

## 10. 实施阶段

### P0：只读曲风浏览

1. `structs.StyleTag` / `StyleDetail` 与解析测试。
2. `internal/netease/style.go` 的列表、详情、歌曲封装。
3. `StyleListMenu`、`StyleSubListMenu`、`StyleDetailMenu`、`StyleSongMenu`。
4. 主菜单入口与索引调整。
5. 验收：匿名可进入一级/二级曲风；歌曲可播放；分页无重复；空数据与网络失败有提示。

### P1：歌单与歌手

1. `FetchStylePlaylists` / `FetchStyleArtists`。
2. `StylePlaylistMenu`、`StyleArtistMenu`。
3. 复用 `PlaylistDetailMenu`、`ArtistDetailMenu`。
4. 验收：歌单/歌手列表正确；点入详情正常；翻页不重复。

### P2：曲风推荐

1. 登录态实测 `RecommendCategoryConfigs`、`RecommendCategorySet`、`RecommendCategorySongs` 的请求与响应。
2. `DailyStyleRecommendMenu` 只读列表。
3. `StylePreferencePage` 与保存流程。
4. 验收：登录后显示曲风推荐歌曲；保存偏好后列表刷新；下次启动仍生效；未登录不展示配置入口。

## 11. 测试计划

### 单元测试

- `ParseStyleTags`：完整两级、`childrenTags=null`、缺失 `enName`、空数组。
- `NewStyleDetail`：完整字段、`cover` 为空、`data=null`。
- `FetchStyleSongs`：`page.more=true/false`、`cursor` 偏移、空 `songs`、业务码非 200。
- `FetchStylePlaylists` / `FetchStyleArtists`：空列表、字段缺失。
- `StyleSongMenu.BottomOutHook`：首次加载、追加成功、追加失败不移动游标、重复 Id 去重、`loading` 防重入。
- 子菜单映射：有子曲风 → 子列表；无子曲风 → 详情；子列表第一项 → 父详情。
- 主菜单索引：帮助与检查更新仍指向正确项。

### 手工验证

- 未登录浏览一级、二级、详情、歌曲、歌单、歌手。
- 歌曲列表触底加载多页，确认无重复、无死循环。
- 歌单与歌手进入现有详情页后返回路径正确。
- 网络断开、接口 301、接口返回空 `data` 三种失败场景。
- 窄终端与长曲风名不破版。
- 登录后曲风推荐列表；保存偏好后刷新；重启后配置仍在。

### 命令

```bash
make test
make lint
```

## 12. 风险与回退

| 风险 | 影响 | 处理 |
|---|---|---|
| `StyleSong` 分页游标语义变化 | 重复或漏数据 | 用 `cursor+len(items)` 续页；按 Id 去重；`more=false` 立即停止 |
| `data.page.more` 缺失 | 无限触底 | 用 `total > nextCursor` 推断；列表为空时强制停止 |
| 曲风详情 `data=null` | 详情页空白 | 详情失败不阻塞三个入口；列表接口独立请求 |
| `tabs` 字段不可靠 | 歌单/歌手入口被错误隐藏 | v1 固定展示三个入口，不使用 `tabs` 控制可见性 |
| xeapi 风控 | 每日曲风/保存失败 | 未登录不请求；失败提示并保留只读列表；配置入口可隐藏 |
| `RecommendCategory*` 响应结构未验证 | 解析错误或保存无效 | P2 先登录实测；解析失败返回空配置；未通过则不合并写操作 |
| 曲风列表子项过多 | 菜单过长 | 两级展示 + `IsSearchable` 本地过滤；不在首屏平铺全部子项 |
| 主菜单索引硬编码 | 帮助/检查更新错位 | 插入菜单时同步调整常量，并加索引测试 |
| 菜单实例缓存 | 曲风数据过期 | 列表静态缓存；歌曲/歌单/歌手每次进入新菜单实例即重新请求；右键刷新走全局刷新 |

## 13. 验收清单

- [ ] 主菜单出现「曲风推荐」与「曲风」，且「曲风推荐」紧邻「曲风」之前；帮助/检查更新仍正确。
- [ ] 未登录可浏览一级曲风、子曲风、详情、歌曲、歌单、歌手。
- [ ] 有子曲风的父曲风可通过「全部」进入自身详情。
- [ ] 歌曲列表可播放，触底分页无重复、无死循环。
- [ ] 歌单与歌手列表可进入现有详情页并正常返回。
- [ ] 空数据、网络失败、风控、未登录都有可读提示。
- [ ] 登录后曲风推荐列表正确；偏好保存后刷新并持久化。
- [ ] `make test`、`make lint` 通过。
- [ ] `AGENTS.md` 功能模块补充曲风能力（只写现状）。

## 14. 待实测

已确认：

1. `RecommendCategoryConfigs` 登录态 weapi 返回 `data.categorys[].tagVOList`。
2. `RecommendCategorySongs` 登录态 weapi 返回 `data.dailySongs`（30 首）与 `data.tags` 当前选择，无分页参数。
3. xeapi 对三个 `RecommendCategory*` 接口返回 301「系统错误」，weapi 正常。
4. `tag/save` 使用 `tags={"tagIds":[...],"categoryId":...}` 的 weapi 请求返回 200，保存后每日曲风歌曲的选择状态保持一致。

仍需确认：

1. `StylePreference` 是否存在可用的偏好写接口；v1 不修改。
2. `StyleSong.sort` 各取值语义；确认前不提供排序切换。
3. `StylePlaylist` / `StyleArtist` 在全部曲风下是否稳定返回数据；若个别曲风为空，按空态处理。

## 15. 已定决策

| 问题 | 决策 | 理由 |
|---|---|---|
| 曲风层级如何展示 | 一级列表 + 子列表 + 详情菜单 | 复用现有菜单与返回栈，不引入树形控件 |
| 是否按 `tabs` 隐藏歌单/歌手 | 否 | 实测 `tabs` 只有 `song`，但歌单/歌手接口有数据 |
| 歌单/歌手页是否新建详情页 | 否 | 复用 `PlaylistDetailMenu`、`ArtistDetailMenu` |
| 分页方式 | `cursor` 偏移 + `more` + Id 去重 | 与服务端实测一致，能防御重复页 |
| 是否支持排序切换 | v1 不支持 | `sort` 语义未确认，避免给出错误排序 |
| 曲风浏览是否要求登录 | 不要求 | 实测匿名可读 |
| 每日曲风配置是否先做 | 已接入 weapi 读写 | SDK 默认 xeapi 不可用；weapi 读写与保存后选择状态均已实测 |
| 每日曲风一次可选几个分类 | 一次只保留一个分类的标签 | `tag/save` 只接受单个 `categoryId` |
| `StylePreference` 是否修改 | v1 不修改 | SDK 无写接口，语义与每日曲风配置不同 |
| 是否新增自定义页面 | 是 | 偏好设置需要分类 Tabs、多选列表与固定保存按钮，菜单无法表达 |
| 是否引入 huh | 是 | 上游 Bubbles 无多选组件，huh.MultiSelect 是 Charm 官方实现 |
