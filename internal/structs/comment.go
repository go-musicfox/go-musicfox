package structs

import (
	"github.com/buger/jsonparser"
	"github.com/pkg/errors"
)

// Comment 表示一条网易云评论。楼层回复与 beReplied 引用复用同一结构。
type Comment struct {
	Id         int64     `json:"id"`
	Content    string    `json:"content"`
	Time       int64     `json:"time"` // 毫秒时间戳
	LikedCount int64     `json:"liked_count"`
	Liked      bool      `json:"liked"`
	ReplyCount int64     `json:"reply_count"`
	IpLocation string    `json:"ip_location"`
	User       User      `json:"user"`
	BeReplied  []Comment `json:"be_replied"`
}

// NewCommentFromJson 从评论 JSON 中解析评论。除空输入外均不报错，
// 便于兼容缺失字段、已注销用户以及楼层 / beReplied 等不同形态。
func NewCommentFromJson(data []byte) (Comment, error) {
	var comment Comment
	if len(data) == 0 {
		return comment, errors.New("json is empty")
	}

	if id, err := jsonparser.GetInt(data, "commentId"); err == nil {
		comment.Id = id
	}
	if content, err := jsonparser.GetString(data, "content"); err == nil {
		comment.Content = content
	}
	if t, err := jsonparser.GetInt(data, "time"); err == nil {
		comment.Time = t
	}
	if likedCount, err := jsonparser.GetInt(data, "likedCount"); err == nil {
		comment.LikedCount = likedCount
	}
	if liked, err := jsonparser.GetBoolean(data, "liked"); err == nil {
		comment.Liked = liked
	}
	if replyCount, err := jsonparser.GetInt(data, "replyCount"); err == nil {
		comment.ReplyCount = replyCount
	} else if replyCount, err := jsonparser.GetInt(data, "showFloorComment", "replyCount"); err == nil {
		comment.ReplyCount = replyCount
	}
	// 新接口返回对象 {"location": "上海"}，旧数据可能直接返回字符串。
	if location, err := jsonparser.GetString(data, "ipLocation", "location"); err == nil {
		comment.IpLocation = location
	} else if location, err := jsonparser.GetString(data, "ipLocation"); err == nil {
		comment.IpLocation = location
	}
	if user, err := NewUserFromJson(data, "user"); err == nil {
		comment.User = user
	}

	_, _ = jsonparser.ArrayEach(data, func(value []byte, _ jsonparser.ValueType, _ int, err error) {
		if err != nil {
			return
		}
		if replied, err := NewCommentFromJson(value); err == nil {
			comment.BeReplied = append(comment.BeReplied, replied)
		}
	}, "beReplied")

	return comment, nil
}

// ParseComments 解析评论列表响应，优先取 data.comments，
// 为空时回退到 data.hotComments。顶层列表与楼层响应均可使用。
func ParseComments(json []byte) []Comment {
	comments := parseCommentArray(json, "data", "comments")
	if len(comments) == 0 {
		comments = parseCommentArray(json, "data", "hotComments")
	}
	return comments
}

func parseCommentArray(json []byte, keys ...string) []Comment {
	var comments []Comment
	_, _ = jsonparser.ArrayEach(json, func(value []byte, _ jsonparser.ValueType, _ int, err error) {
		if err != nil {
			return
		}
		if comment, err := NewCommentFromJson(value); err == nil {
			comments = append(comments, comment)
		}
	}, keys...)
	return comments
}

// ReplyToName 返回该评论所回复的用户昵称，无上下文时返回空串。
func (c Comment) ReplyToName() string {
	if len(c.BeReplied) == 0 {
		return ""
	}
	return c.BeReplied[0].User.Nickname
}
