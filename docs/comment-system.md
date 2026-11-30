# 评论体系技术方案

> 对应 [roadmap.md](roadmap.md) 第 1 项。目标版本：v1 做歌曲/专辑/歌单评论与一层楼中楼展开；热评墙、举报等放后续。

## 1. 目标与范围

### 做

- 歌曲、专辑、歌单详情页右键进入评论列表。
- 评论列表分页（pageNo/cursor）、排序切换（推荐/最热/最新）。
- 对单条评论：回复、点赞/取消点赞、复制、删除（仅自己的）。
- 发表新评论：复用 `page_layout.go` 的输入框、提交按钮与命中检测。
- 楼中楼展开：评论行下显示「查看 N 条回复」，展开后按时间列出回复，支持「查看更多回复」与「收起」；回复内容带 `回复 @昵称` 上下文。
- 错误与空态提示，全部走 i18n。

### 不做（v1）

- 抱抱/热评墙、举报、@用户、表情图片。
- 无限层级嵌套（网易云楼层本身是扁平的，回复只通过 `beReplied` 引用被回复人）。
- MV/电台/视频评论（接口已具备，按同一模型扩展即可）。
- 多行输入（当前 vendor 只有 `textinput`，没有 `textarea`；引入依赖需单独评估）。

## 2. 现状与约束

- SDK：`github.com/go-musicfox/netease-music v1.7.0`，评论相关服务已齐全，不需要改 vendor。
- 读接口：`CommentNewService` → `/api/v2/resource/comments`（eapi）。
- 楼层接口：`CommentFloorService` → `/api/resource/comment/floor/get`（weapi），参数 `parentCommentId` + `time` 游标。
- 写接口：`CommentAddService` / `CommentReplyService` / `CommentDeleteService` 走 xeapi（`interface3.music.163.com`），`CommentLikeService` 走 weapi。
- 旧接口：`CommentService`（weapi，`/api/resource/comments/{add,reply,delete}`）可作为写操作回退。
- threadId 前缀由 `commentResourceThreadPrefixes` 决定：`0` 歌曲、`2` 歌单、`3` 专辑。
- 浏览评论预期不强制登录（以实测为准）；点赞、回复、发表、删除需要有效 Cookie。
- 评论列表使用自定义页面：每条评论渲染为标题行 + 副标题行，超长内容截断；完整内容通过详情页查看或复制。

## 3. 交互设计

### 入口

- 歌曲行右键 → 「查看评论」（当前选中或当前播放均可）。
- 专辑详情/歌单详情右键 → 「查看专辑评论」/「查看歌单评论」。
- 专辑列表/歌单列表行右键 → 对应资源评论。

### 评论页面

```text
评论  周杰伦 - 晴天
────────────────────────────
󰅺 发表评论
󰋑 128  从前从前有个人爱你很久…
      阿明 · 11-28 21:03 · 上海
  └ 查看 3 条回复
󰋑 42   刮风这天我试过握着你手…
      小红 · 11-27 09:12 · 浙江
```

展开后：

```text
󰋑 128  从前从前有个人爱你很久…
      阿明 · 11-28 21:03 · 上海
  └ 󰋑 6  同意，前奏一响就回去了
        小刚 · 11-28 21:10 · 回复 @阿明
  └ 󰋑 2  这歌陪我走过整个高三
        小美 · 11-28 20:55
  └ 收起回复
```

回复超过一页时，末行改为「查看更多回复」；全部展开后显示「收起回复」。

- 第一行固定为「发表评论」，其余为评论与楼层行。
- `Enter`：在「发表评论」上进入新评论输入页；在评论/回复上进入回复输入页；在「查看 N 条回复」「查看更多回复」上展开；在「收起」上折叠。
- 评论有回复时，下一行固定显示「└ 查看 N 条回复」；展开后插入回复行（带 `└` 前缀与 `回复 @昵称`），末尾按需显示「查看更多回复」或「收起回复」。
- 右键评论/回复：回复、点赞/取消点赞、复制内容、删除（自己的）。
- 右键任意位置：排序（推荐/最热/最新）、刷新列表。
- 滚动到底部自动加载下一页（顶层评论；楼层只在点「查看更多回复」时翻页，避免误触）。

### 输入页

- 标题：`评论：<资源名>`（新评论）、`回复 @<昵称>`（回复顶层评论或楼层回复）。
- 输入框单行，最多 140 字；`Enter` 提交，`Esc` 返回评论页面。
- 提交成功后返回评论页面并刷新；回复楼层时该楼层保持展开；失败保留输入内容并展示错误。

## 4. 数据流

```text
右键菜单 (action_select.go)
  └─ openCommentListPage (operate.go)
       └─ NewOperation(...).ShowLoading() → CommentListPage.load()
            └─ netease.FetchComments → structs.ParseComments → View 渲染
                 ├─ Enter 评论/回复 → openCommentInputPage → CommentInputPage
                 │    └─ submit → netease.PostComment / ReplyComment
                 │         └─ 成功 → CommentListPage.refreshAfterReply()
                 ├─ Enter「查看 N 条回复」→ netease.FetchFloorComments
                 │    └─ 插入回复行 / 更新 floorCursor
                 └─ m / 右键 → 操作弹窗（详情/点赞/复制/删除/排序/刷新）
```

## 5. 数据结构

新增 `internal/structs/comment.go`：

```go
type Comment struct {
    Id         int64
    Content    string
    Time       int64 // 毫秒时间戳
    LikedCount int64
    Liked      bool
    ReplyCount int64
    IpLocation string
    User       User
    BeReplied  []Comment
}

func NewCommentFromJson(data []byte) (Comment, error)
func ParseComments(data []byte) []Comment // 读取 data.comments，空时回退 data.hotComments
func (c Comment) ReplyToName() string      // 渲染「回复 @昵称」
```

字段来源（以实测为准，全部用 `jsonparser` 容错读取）：

| 字段 | JSON 路径 |
|---|---|
| Id | `commentId` |
| Content | `content` |
| Time | `time` |
| LikedCount | `likedCount` |
| Liked | `liked` |
| ReplyCount | `replyCount` |
| IpLocation | `ipLocation.location` |
| User | `user`（复用 `NewUserFromJson`） |
| BeReplied | `beReplied` 数组 |

`ReplyCount` 优先读 `replyCount`，缺失时回退 `showFloorComment.replyCount`；两者都没有则视为无回复。

时间显示放在 UI 层，避免数据层出现中文：

```go
func commentTimeText(ms int64) string {
    if ms <= 0 {
        return ""
    }
    t := time.UnixMilli(ms)
    if t.Year() == time.Now().Year() {
        return t.Format("01-02 15:04")
    }
    return t.Format("2006-01-02")
}
```

## 6. 接口封装

新增 `internal/netease/comment.go`，复用 `song.go` 里的 `resolveResponseCode`。

```go
type CommentResourceType int

const (
    CommentResourceSong     CommentResourceType = 0
    CommentResourcePlaylist CommentResourceType = 2
    CommentResourceAlbum    CommentResourceType = 3
)

type CommentSort int

const (
    CommentSortRecommend CommentSort = 99
    CommentSortHot       CommentSort = 2
    CommentSortNewest    CommentSort = 3
)

const commentPageSize = 20

type CommentPage struct {
    Comments []structs.Comment
    Total    int64
    HasMore  bool
    Cursor   string
}

func FetchComments(t CommentResourceType, id int64, sort CommentSort, pageNo int, cursor string) (CommentPage, _struct.ResCode) {
    svc := service.CommentNewService{
        Type:     strconv.Itoa(int(t)),
        Id:       strconv.FormatInt(id, 10),
        PageSize: strconv.Itoa(commentPageSize),
        PageNo:   strconv.Itoa(pageNo),
        SortType: strconv.Itoa(int(sort)),
        Cursor:   cursor,
    }
    rawCode, resp := svc.CommentNew()
    if code := resolveResponseCode(rawCode, resp); code != _struct.Success {
        return CommentPage{}, code
    }
    page := CommentPage{Comments: structs.ParseComments(resp)}
    page.Total, _ = jsonparser.GetInt(resp, "data", "totalCount")
    page.HasMore, _ = jsonparser.GetBoolean(resp, "data", "hasMore")
    page.Cursor, _ = jsonparser.GetString(resp, "data", "cursor")
    return page, _struct.Success
}
```

楼层分页：

```go
type FloorPage struct {
    Comments []structs.Comment
    More     bool
    Cursor   string
    Total    int64
}

func FetchFloorComments(t CommentResourceType, id, parentID int64, cursor string, limit int) (FloorPage, _struct.ResCode) {
    svc := service.CommentFloorService{
        Type:            strconv.Itoa(int(t)),
        Id:              strconv.FormatInt(id, 10),
        ParentCommentId: strconv.FormatInt(parentID, 10),
        Time:            cursor,
        Limit:           strconv.Itoa(limit),
    }
    rawCode, resp := svc.CommentFloor()
    if code := resolveResponseCode(rawCode, resp); code != _struct.Success {
        return FloorPage{}, code
    }
    page := FloorPage{Comments: structs.ParseComments(resp)}
    page.More, _ = jsonparser.GetBoolean(resp, "data", "more")
    if !page.More {
        page.More, _ = jsonparser.GetBoolean(resp, "data", "hasMore")
    }
    if ts, err := jsonparser.GetInt(resp, "data", "time"); err == nil {
        page.Cursor = strconv.FormatInt(ts, 10)
    } else {
        page.Cursor, _ = jsonparser.GetString(resp, "data", "cursor")
    }
    page.Total, _ = jsonparser.GetInt(resp, "data", "totalCount")
    return page, _struct.Success
}
```

`structs.ParseComments` 同时适用于顶层评论与楼层响应（两者都在 `data.comments`）。

写操作统一返回 `(_struct.ResCode, string)`，第二个值是服务端 message，便于提示：

```go
func PostComment(t CommentResourceType, id int64, content string) (_struct.ResCode, string)
func ReplyComment(t CommentResourceType, id, cid int64, content string) (_struct.ResCode, string)
func LikeComment(t CommentResourceType, id, cid int64, like bool) (_struct.ResCode, string)
func DeleteComment(t CommentResourceType, id, cid int64) (_struct.ResCode, string)
```

发表/回复/删除优先用新接口，失败且不是登录/限流错误时回退旧 weapi：

```go
func PostComment(t CommentResourceType, id int64, content string) (_struct.ResCode, string) {
    svc := service.CommentAddService{
        Type:    strconv.Itoa(int(t)),
        Id:      strconv.FormatInt(id, 10),
        Content: content,
    }
    rawCode, resp := svc.CommentAdd()
    if code := resolveResponseCode(rawCode, resp); code == _struct.Success {
        return _struct.Success, ""
    } else if code == _struct.NeedLogin || code == _struct.TooManyRequests {
        return code, responseMessage(resp)
    }

    old := service.CommentService{
        Type:    strconv.Itoa(int(t)),
        ID:      strconv.FormatInt(id, 10),
        Content: content,
        T:       "1", // add
    }
    rawCode, resp = old.Comment()
    return resolveResponseCode(rawCode, resp), responseMessage(resp)
}
```

`responseMessage` 依次读 `message`、`msg`，读不到返回空串。

## 7. UI 组件

### 7.1 CommentListPage

新增 `internal/ui/comment_list_page.go`，实现 `model.Page`，不再使用菜单：

```go
type CommentListPage struct {
    netease   *Netease
    menuTitle *model.MenuItem

    resourceType  netease.CommentResourceType
    resourceID    int64
    resourceTitle string

    comments []structs.Comment
    rows     []commentRow
    sort     netease.CommentSort
    pageNo   int
    cursor   string
    hasMore  bool
    total    int64
    loadErr  string

    expanded    map[int64]bool
    replies     map[int64][]structs.Comment
    floorMore   map[int64]bool
    floorCursor map[int64]string

    selected     int
    scrollOffset int
    // 鼠标命中与行高由 View 计算
    rowY []int
    rowH []int
}
```

要点：

- 首屏：`openCommentListPage` 在 `NewOperation(...).ShowLoading()` 内同步 `load()`，完成后返回页面；失败写 `loadErr`，不阻塞进入。进入页面前调用 `coverRenderer.ClearDisplayed()` 清理主界面残留封面。
- 行模型：`rowPost`（发表评论）、`rowComment`、`rowReply`、`rowMoreReplies`、`rowCollapse`。根评论为「元信息头 + Markdown 正文」：作者主色，时间/IP/回复上下文弱化，点赞右对齐，已点赞的心形显示为主题红色，心形区域支持鼠标点击点赞/取消点赞；正文经 `model.NewMarkdown(...).RenderToString(width)` 渲染并缓存，去除 Glamour 固定左边距与行尾填充，预览最多 6 行。楼中楼回复使用 tree 风格 `├──` / `└──` 连接符压成单行「作者 回复 @xxx: 内容」，超长时只截断正文并保留作者/回复对象样式，最右侧显示点赞数与时间；Markdown 行对超长不可折行 token 做兜底截断。根评论组之间插入空行；评论页标题紧贴顶部状态栏（留 3 行空白），内容固定 100 列并在超宽终端居中；选中组用选中色条，hover 用弱色条，色条不延伸至组尾空行；展开楼层后聚焦第一条回复。
- 选择与滚动：`j/k`、`↑/↓`、`PgUp/PgDn`、`g/G`；选中行由 View 的 `ensureVisible` 保证可见；滚轮按 3 行移动。
- 键盘：`Enter` 回复/展开，`v` 详情，`l` 点赞/取消，`c` 复制，`x` 删除，`s` 循环排序，`R` 刷新，`m` 操作弹窗，`b/esc` 返回。
- 鼠标：hover 高亮当前行，单击选中、双击激活，点击心形区域点赞/取消；右键评论行打开操作弹窗，右键空白打开排序/刷新弹窗；滚轮滚动，标题栏返回按钮与面包屑照常处理。
- resize：列表/详情/输入页处理 `WindowSizeMsg`，按新窗口宽度重算居中列与折行、按新高度重算标题行与可视区，并清理 Markdown 宽度缓存；选中/滚动在下一帧重新钳制。
- 安全：评论正文、昵称与 IP 展示前统一 `ansi.Strip` 并过滤不可见控制字符，防止 ANSI 序列注入下划线/颜色或破坏后续行。
- 顶层分页：`hasMore` 且选中最后一行继续下移时加载下一页，按 Id 去重。
- 楼层：首次展开 `FetchFloorComments(..., cursor="", limit=20)`；「查看更多回复」用 `floorCursor` 续页；「收起」保留缓存。
- 回复成功后 `refreshAfterReply` 保留 `expanded`/`replies`；`RootID == 0` 重拉第一页并定位被回复评论，否则只重拉该楼层并定位回复/控制行。
- 排序：`CommentSortRecommend`（99）、`CommentSortHot`（2）、`CommentSortNewest`（3）；最新排序使用响应 `data.cursor`。

行模型与展开：

```go
func (p *CommentListPage) rebuildRows() {
    rows := []commentRow{{kind: rowPost}}
    for _, c := range p.comments {
        rows = append(rows, commentRow{kind: rowComment, comment: c})
        if c.ReplyCount <= 0 {
            continue
        }
        if !p.expanded[c.Id] {
            rows = append(rows, commentRow{kind: rowMoreReplies, rootID: c.Id})
            continue
        }
        for _, r := range p.replies[c.Id] {
            rows = append(rows, commentRow{kind: rowReply, comment: r, rootID: c.Id})
        }
        if p.floorMore[c.Id] {
            rows = append(rows, commentRow{kind: rowMoreReplies, rootID: c.Id})
        } else {
            rows = append(rows, commentRow{kind: rowCollapse, rootID: c.Id})
        }
    }
    p.rows = rows
}
```

`commentOneLine` 把换行替换为空格，并按 rune 截断到 60 字，避免超长文本反复参与布局计算。

### 7.2 CommentInputPage

新增 `internal/ui/comment_page.go`，实现 `model.Page`：

```go
type CommentInputPage struct {
    netease   *Netease
    menuTitle *model.MenuItem
    input     textinput.Model
    submit    string
    tips      string
    target    CommentTarget
    origin    *CommentListPage // 返回目标

    // 命中检测，与 SearchPage 一致
    inputRowY, inputStartX, inputEndX int
    submitRowY, submitStartX, submitEndX int
    backBtnRowY, backBtnStartX int
    hoveredInput, hoveredSubmit, backBtnHovered bool
}

type CommentTarget struct {
    ResourceType netease.CommentResourceType
    ResourceID   int64
    ResourceName string
    ReplyTo      *structs.Comment // nil 表示发表新评论
    RootID       int64            // ReplyTo 所属顶层评论；0 表示新评论或顶层评论
}
```

复用 `page_layout.go` 的 `pageTitleView`、`pageMenuTitleViewWithBack`、`pageInputView`、`pageSubmitButton`、`pageButtonHoverView`、`focusPageInput`、`blurPageInput`、`setPageInputCursor`、`pageBreadcrumbMotion`、`pageBreadcrumbClick`、`finishCustomPageView`。

要点：

- `IgnoreQuitKeyMsg` 返回 `true`，保证 `q` 能输入。
- `CharLimit = 140`，`Placeholder` 走 i18n。
- `Enter` 提交；`Esc`/返回按钮回到打开它的 `CommentListPage`（`origin`），无 origin 时回 `MustMain()`。
- 提交前校验空内容与长度；提交时用 `model.NewLoading` 显示 loading。
- 成功后调用 `origin.refreshAfterReply(target)`：`RootID == 0` 时重拉第一页；否则重拉该楼层并保持展开，再返回 `origin`。
- 失败按 `ResCode` 分支：`NeedLogin` 提示登录，`TooManyRequests` 提示频繁，其余展示服务端 message 或通用失败文案。

### 7.3 入口

修改 `internal/ui/action_select.go`：

- 新增图标常量：`iconComment`、`iconReply`、`iconCopy`、`iconDetail`（Nerd Font v3，沿用现有图标风格）。
- `buildSongActions` 增加「查看评论」，`page` 闭包里调用 `openCommentListPage`。
- `buildPlaylistActions` 增加「查看歌单评论」，目标取 `getSelectedPlaylist`。
- 新增 `buildAlbumActions`，目标取新增的 `getSelectedAlbum`。
- `actionItemsForMenu` 里对 `*AlbumDetailMenu`、`*PlaylistDetailMenu` 追加资源级评论入口，仅在 `!playing` 时添加，避免和「当前播放」分组重复。

`internal/ui/operate.go` 新增：

```go
func openCommentListPage(n *Netease, t ne.CommentResourceType, id int64, name string) model.Page
func openCommentInputPage(n *Netease, target CommentTarget, origin *CommentListPage) model.Page
func getSelectedAlbum(n *Netease) (structs.Album, bool)
func likeSelectedComment(n *Netease, c structs.Comment, like bool)
func deleteSelectedComment(n *Netease, c structs.Comment)
```

注意：`operate.go` 已把 `utils/netease` 导入为 `netease`，因此 `internal/netease` 需使用别名 `ne`，避免冲突。

`openCommentListPage` 使用 `NewOperation(...).ShowLoading()`，在 deferred 核心中构造页面、同步加载第一页并返回该页面；浏览评论不调用 `NeedsAuth`。

## 8. 改动清单

| 文件 | 类型 | 改动 | 预估 |
|---|---|---|---|
| `internal/structs/comment.go` | 新增 | `Comment`、`ParseComments`、`NewCommentFromJson`、`ReplyToName` | ~100 行 |
| `internal/netease/comment.go` | 新增 | 顶层/楼层读接口、写接口、类型常量、错误消息提取、weapi 回退 | ~190 行 |
| `internal/ui/comment_list_page.go` | 新增 | `CommentListPage`、双行行模型、楼层展开、分页、排序、鼠标与操作弹窗 | ~900 行 |
| `internal/ui/comment_page.go` | 新增 | `CommentInputPage`、命中检测、提交、返回来源页 | ~280 行 |
| `internal/ui/action_select.go` | 修改 | 3 个图标常量；歌曲/专辑/歌单入口；`buildAlbumActions` | ~60 行 |
| `internal/ui/operate.go` | 修改 | `openCommentListPage`、`openCommentInputPage`、`getSelectedAlbum`、点赞/删除、楼层刷新 | ~140 行 |
| `internal/ui/comment_detail_page.go` | 新增 | 长评论详情页、折行与滚动 | ~220 行 |
| `internal/ui/i18n.go` | 修改 | 评论、列表、详情与楼层相关 MessageID 与中文文案 | ~45 行 |
| `internal/ui/comment_list_page_test.go` | 新增 | 行模型、行高、选择、分页去重、空态、页面渲染 | ~180 行 |
| `internal/ui/comment_page_test.go` | 新增 | 输入/提交/命中检测 | ~150 行 |
| `internal/ui/comment_detail_page_test.go` | 新增 | 折行、滚动、详情渲染 | ~130 行 |
| `internal/structs/comment_test.go` | 新增 | JSON 解析、缺失字段、热评回退 | ~90 行 |
| `internal/netease/comment_test.go` | 新增 | 业务码、回退路径、楼层游标（可用 httptest/替身） | ~130 行 |
| `AGENTS.md` | 修改 | 功能模块增加「评论」一条（实现完成后） | ~3 行 |

不改 `vendor/`，不新增第三方依赖。

不改 `vendor/`，不新增第三方依赖。

## 9. 实施阶段

### P0：只读列表 + 楼层展开

1. `structs.Comment` + 解析测试（含 `ReplyToName`）。
2. `internal/netease.FetchComments` 与 `FetchFloorComments`。
3. `CommentListPage`：双行行模型（评论/回复/查看回复/收起）、发表评论行、顶层分页、楼层展开与查看更多、空态、刷新、鼠标与操作弹窗。
4. 右键入口（歌曲/专辑/歌单）。
5. 验收：三种资源都能打开评论；顶层翻页无重复；楼层展开/收起正确；网络失败有提示。

### P1：写操作与输入页

1. `CommentInputPage`，复用 page_layout，支持对评论与对楼层回复两种标题，并记录返回的列表页。
2. `PostComment` / `ReplyComment`，含旧接口回退。
3. 点赞/取消、删除（二次确认）、复制。
4. 排序切换。
5. 验收：发评论/回复成功后列表刷新；回复楼层后该楼层保持展开并刷新；失败保留输入；未登录跳登录。

### P2：详情与扩展

1. 长评论详情页（多行渲染 + 滚动）— 已实现（`internal/ui/comment_detail_page.go`）。
2. `CommentHugList`（抱抱）、热评墙、举报（可选）。

## 10. 测试计划

- 单元测试：
  - `NewCommentFromJson`：完整字段、缺失 `ipLocation`、`liked` 缺省、`beReplied` 空数组。
  - `ReplyToName`：有 `beReplied`、无 `beReplied`、被回复用户已注销。
  - `ParseComments`：`data.comments` 为空时回退 `data.hotComments`；楼层响应同样可解析。
  - `FetchFloorComments`：`more`/`hasMore` 兼容、`time` 数字与字符串游标。
  - `commentOneLine`：换行、CJK 宽度、超长截断。
  - `rebuildRows`：无回复、未展开、已展开、`floorMore` 四种组合的行序列。
  - `CommentListPage` 行模型与行高、选择钳制、空态渲染。
  - 分页去重：同一评论出现在两页时只保留一条；楼层追加去重。
- 手工验证：
  - 未登录浏览、登录后点赞/回复。
  - 空评论、仅热评、超过 20 条、最后一页。
  - 楼层 1 条 / 20 条 / 超过 20 条，展开、查看更多、收起、再次展开。
  - 回复楼层后列表刷新，展开状态与滚动位置合理。
  - 140 字边界、纯空格、含换行粘贴。
  - 终端窄宽度、双栏模式、鼠标点击输入框/提交/返回。
  - 限流（连续点赞）与服务端报错文案。
- 命令：`make test`、`make lint`。

## 11. 风险与回退

| 风险 | 影响 | 处理 |
|---|---|---|
| xeapi 风控 | 发评论/回复返回非 200 | 回退旧 weapi `CommentService`；仍失败则提示稍后重试 |
| `CommentAddService` 的 `resourceType` 固定为 `"0"` | 歌曲/专辑评论可能被拒 | 先实测三类资源；失败时在封装层改用旧接口，必要时向上游 SDK 提 issue |
| 易盾 token 获取失败 | 写操作直接失败 | `fetchCheckToken` 失败返回空串，按服务端错误提示，不重试轰炸 |
| 评论 140 字限制 | 提交被拒 | 输入页 `CharLimit=140`，提交前再次校验 |
| 私密歌单/已删除资源 | 列表为空或 404 | 空态提示，不反复重试 |
| 列表双行截断长评论 | 信息丢失 | 提供详情页与复制 |
| 浏览也需要 Cookie 的极端情况 | 未登录无法查看 | 按 `NeedLogin` 引导登录，登录后回调重新进入 |
| 楼层 `time` 游标语义不确定 | 分页重复或漏数据 | 首屏 `time=0`，后续用响应里的 `data.time`；按 Id 去重，拿不到游标即停止翻页 |
| 展开楼层后行数激增 | 滚动卡顿 | 单评论最多展开一页 20 条，靠「查看更多」继续；行内容单行截断 |
| 顶层分页与楼层行混排 | 到底自动翻页误触 | `BottomOutHook` 仅在 `hasMore && !loadingMore` 时触发，且顶层新评论追加在末尾 |
| 回复楼层后展开态丢失 | 上下文跳走 | `refreshAfterReply` 保留 `expanded`/`replies`，并只重拉受影响的楼层 |

## 12. 验收清单

- [ ] 歌曲、专辑、歌单右键均出现评论入口。
- [ ] 评论列表首屏、翻页、排序、刷新正常。
- [ ] 有回复的评论显示「查看 N 条回复」，展开/查看更多/收起均正常。
- [ ] 回复楼层后该楼层保持展开并刷新内容。
- [ ] 发表评论与回复成功，列表立即刷新。
- [ ] 点赞/取消点赞状态与计数正确。
- [ ] 仅自己的评论可删除，且有二次确认。
- [ ] 未登录、限流、网络失败均有可读提示。
- [ ] 窄终端与双栏模式下不破版。
- [ ] `make test`、`make lint` 通过。
- [ ] `AGENTS.md` 功能模块补充评论能力（只写现状）。

## 13. 已定决策

| 问题 | 决策 | 理由 |
|---|---|---|
| 列表用菜单还是自定义页面 | 自定义 Page | 双行评论、滚动与操作弹窗不受菜单单行与返回栈限制；复用 `page_layout.go` |
| 楼层如何呈现 | 内联插入回复行 + 「收起」 | 不新开页面，保持上下文；与网易云客户端一致 |
| 楼层是否自动翻页 | 否，显式「查看更多回复」 | 楼层混排在顶层列表里，自动翻页会打乱阅读位置 |
| 楼层展开缓存 | 内存缓存 + 折叠不清空 | 反复展开不重复请求；刷新时只重拉已展开楼层 |
| 评论内容如何展示 | Markdown 块级预览 + 详情页 + 复制 | 复用上游 `MarkdownComponent`，正文富文本渲染，预览限 6 行 |
| 输入框 | 单行 `textinput`，140 字 | vendor 无 `textarea`，不新增依赖 |
| 写接口 | 新 xeapi 优先，旧 weapi 回退 | 兼顾新接口能力与可用性 |
| 浏览是否要求登录 | 不要求 | 只读接口匿名可用，避免无谓登录墙 |
