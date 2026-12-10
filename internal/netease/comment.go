package netease

import (
	"strconv"

	"github.com/buger/jsonparser"
	"github.com/go-musicfox/netease-music/service"

	"github.com/go-musicfox/go-musicfox/internal/structs"
	_struct "github.com/go-musicfox/go-musicfox/utils/struct"
)

// CommentResourceType 对应网易云评论 threadId 前缀。
type CommentResourceType int

const (
	CommentResourceSong     CommentResourceType = 0
	CommentResourcePlaylist CommentResourceType = 2
	CommentResourceAlbum    CommentResourceType = 3
	CommentResourcePodcast  CommentResourceType = 4
)

// CommentSort 对应评论列表 sortType。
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

type FloorPage struct {
	Comments []structs.Comment
	More     bool
	Cursor   string
	Total    int64
}

// FetchComments 拉取顶层评论分页。pageNo 从 1 开始；
// 仅「最新」排序使用 cursor，其余排序由 SDK 依据 pageNo 生成游标。
func FetchComments(t CommentResourceType, id int64, sort CommentSort, pageNo int, cursor string) (CommentPage, _struct.ResCode) {
	svc := service.CommentNewService{
		Type:     strconv.Itoa(int(t)),
		Id:       strconv.FormatInt(id, 10),
		PageSize: strconv.Itoa(commentPageSize),
		PageNo:   strconv.Itoa(pageNo),
		SortType: strconv.Itoa(int(sort)),
		Cursor:   cursor,
	}
	rawCode, response := svc.CommentNew()
	if code := resolveResponseCode(rawCode, response); code != _struct.Success {
		return CommentPage{}, code
	}

	return parseCommentPage(response), _struct.Success
}

func parseCommentPage(response []byte) CommentPage {
	page := CommentPage{Comments: structs.ParseComments(response)}
	page.Total, _ = jsonparser.GetInt(response, "data", "totalCount")
	page.HasMore, _ = jsonparser.GetBoolean(response, "data", "hasMore")
	page.Cursor, _ = jsonparser.GetString(response, "data", "cursor")
	return page
}

// FetchFloorComments 拉取某条顶层评论的楼层回复。cursor 为空表示首屏。
func FetchFloorComments(t CommentResourceType, id, parentID int64, cursor string, limit int) (FloorPage, _struct.ResCode) {
	if limit <= 0 {
		limit = commentPageSize
	}
	svc := service.CommentFloorService{
		Type:            strconv.Itoa(int(t)),
		Id:              strconv.FormatInt(id, 10),
		ParentCommentId: strconv.FormatInt(parentID, 10),
		Time:            cursor,
		Limit:           strconv.Itoa(limit),
	}
	rawCode, response := svc.CommentFloor()
	if code := resolveResponseCode(rawCode, response); code != _struct.Success {
		return FloorPage{}, code
	}

	return parseFloorPage(response), _struct.Success
}

func parseFloorPage(response []byte) FloorPage {
	page := FloorPage{Comments: structs.ParseComments(response)}
	page.More, _ = jsonparser.GetBoolean(response, "data", "more")
	if !page.More {
		page.More, _ = jsonparser.GetBoolean(response, "data", "hasMore")
	}
	if ts, err := jsonparser.GetInt(response, "data", "time"); err == nil {
		page.Cursor = strconv.FormatInt(ts, 10)
	} else {
		page.Cursor, _ = jsonparser.GetString(response, "data", "cursor")
	}
	page.Total, _ = jsonparser.GetInt(response, "data", "totalCount")
	return page
}

// PostComment 发表评论。新接口失败且不属于登录 / 限流错误时回退旧 weapi。
func PostComment(t CommentResourceType, id int64, content string) (_struct.ResCode, string) {
	svc := service.CommentAddService{
		Type:    strconv.Itoa(int(t)),
		Id:      strconv.FormatInt(id, 10),
		Content: content,
	}
	rawCode, response := svc.CommentAdd()
	code := resolveResponseCode(rawCode, response)
	if code == _struct.Success {
		return _struct.Success, ""
	}
	if !shouldFallbackCommentWrite(code) {
		return code, responseMessage(response)
	}

	old := service.CommentService{
		Type:    strconv.Itoa(int(t)),
		ID:      strconv.FormatInt(id, 10),
		Content: content,
		T:       "1", // add
	}
	rawCode, response = old.Comment()
	code = resolveResponseCode(rawCode, response)
	if code == _struct.Success {
		return _struct.Success, ""
	}
	return code, responseMessage(response)
}

// ReplyComment 回复评论（顶层评论或楼层回复）。失败时回退旧 weapi。
func ReplyComment(t CommentResourceType, id, cid int64, content string) (_struct.ResCode, string) {
	svc := service.CommentReplyService{
		Type:    strconv.Itoa(int(t)),
		Id:      strconv.FormatInt(id, 10),
		Cid:     strconv.FormatInt(cid, 10),
		Content: content,
	}
	rawCode, response := svc.CommentReply()
	code := resolveResponseCode(rawCode, response)
	if code == _struct.Success {
		return _struct.Success, ""
	}
	if !shouldFallbackCommentWrite(code) {
		return code, responseMessage(response)
	}

	old := service.CommentService{
		Type:      strconv.Itoa(int(t)),
		ID:        strconv.FormatInt(id, 10),
		Content:   content,
		T:         "2", // reply
		CommentId: strconv.FormatInt(cid, 10),
	}
	rawCode, response = old.Comment()
	code = resolveResponseCode(rawCode, response)
	if code == _struct.Success {
		return _struct.Success, ""
	}
	return code, responseMessage(response)
}

// LikeComment 点赞或取消点赞。
func LikeComment(t CommentResourceType, id, cid int64, like bool) (_struct.ResCode, string) {
	tValue := "0"
	if like {
		tValue = "1"
	}
	svc := service.CommentLikeService{
		Type: strconv.Itoa(int(t)),
		ID:   strconv.FormatInt(id, 10),
		Cid:  strconv.FormatInt(cid, 10),
		T:    tValue,
	}
	rawCode, response := svc.CommentLike()
	code := resolveResponseCode(rawCode, response)
	if code == _struct.Success {
		return _struct.Success, ""
	}
	return code, responseMessage(response)
}

// DeleteComment 删除自己的评论。失败时回退旧 weapi。
func DeleteComment(t CommentResourceType, id, cid int64) (_struct.ResCode, string) {
	svc := service.CommentDeleteService{
		Type: strconv.Itoa(int(t)),
		Id:   strconv.FormatInt(id, 10),
		Cid:  strconv.FormatInt(cid, 10),
	}
	rawCode, response := svc.CommentDelete()
	code := resolveResponseCode(rawCode, response)
	if code == _struct.Success {
		return _struct.Success, ""
	}
	if !shouldFallbackCommentWrite(code) {
		return code, responseMessage(response)
	}

	old := service.CommentService{
		Type:      strconv.Itoa(int(t)),
		ID:        strconv.FormatInt(id, 10),
		T:         "0", // delete
		CommentId: strconv.FormatInt(cid, 10),
	}
	rawCode, response = old.Comment()
	code = resolveResponseCode(rawCode, response)
	if code == _struct.Success {
		return _struct.Success, ""
	}
	return code, responseMessage(response)
}

func shouldFallbackCommentWrite(code _struct.ResCode) bool {
	return code != _struct.NeedLogin && code != _struct.TooManyRequests
}

// responseMessage 依次读取服务端返回的 message、msg 与 data.message。
func responseMessage(response []byte) string {
	for _, keys := range [][]string{
		{"message"},
		{"msg"},
		{"data", "message"},
	} {
		if msg, err := jsonparser.GetString(response, keys...); err == nil && msg != "" {
			return msg
		}
	}
	return ""
}
