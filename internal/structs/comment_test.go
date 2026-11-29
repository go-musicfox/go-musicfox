package structs

import "testing"

func TestNewCommentFromJson(t *testing.T) {
	data := []byte(`{
		"commentId": 101,
		"content": "从前从前有个人爱你很久",
		"time": 1700000000000,
		"likedCount": 128,
		"liked": true,
		"replyCount": 3,
		"ipLocation": {"location": "上海"},
		"user": {"userId": 7, "nickname": "阿明"},
		"beReplied": [{"content": "同意", "user": {"userId": 8, "nickname": "小刚"}}]
	}`)

	comment, err := NewCommentFromJson(data)
	if err != nil {
		t.Fatalf("NewCommentFromJson error: %v", err)
	}
	if comment.Id != 101 || comment.Content != "从前从前有个人爱你很久" {
		t.Errorf("unexpected comment: %+v", comment)
	}
	if comment.Time != 1700000000000 || comment.LikedCount != 128 || !comment.Liked {
		t.Errorf("unexpected counts: %+v", comment)
	}
	if comment.ReplyCount != 3 || comment.IpLocation != "上海" {
		t.Errorf("unexpected replyCount/ipLocation: %+v", comment)
	}
	if comment.User.UserId != 7 || comment.User.Nickname != "阿明" {
		t.Errorf("unexpected user: %+v", comment.User)
	}
	if got := comment.ReplyToName(); got != "小刚" {
		t.Errorf("ReplyToName = %q, want 小刚", got)
	}
}

func TestNewCommentFromJsonToleratesMissingFields(t *testing.T) {
	comment, err := NewCommentFromJson([]byte(`{
		"commentId": 1,
		"content": "hi",
		"ipLocation": "浙江",
		"showFloorComment": {"replyCount": 5}
	}`))
	if err != nil {
		t.Fatalf("NewCommentFromJson error: %v", err)
	}
	if comment.Liked || comment.LikedCount != 0 || comment.ReplyCount != 5 {
		t.Errorf("unexpected defaults: %+v", comment)
	}
	if comment.IpLocation != "浙江" {
		t.Errorf("IpLocation = %q, want 浙江", comment.IpLocation)
	}
	if comment.ReplyToName() != "" {
		t.Errorf("ReplyToName should be empty, got %q", comment.ReplyToName())
	}
}

func TestReplyToNameDeletedUser(t *testing.T) {
	comment := Comment{BeReplied: []Comment{{Content: "已注销"}}}
	if got := comment.ReplyToName(); got != "" {
		t.Errorf("ReplyToName = %q, want empty for deleted user", got)
	}
}

func TestParseCommentsFallsBackToHotComments(t *testing.T) {
	normal := []byte(`{"data":{"comments":[{"commentId":1,"content":"a"}]}}`)
	comments := ParseComments(normal)
	if len(comments) != 1 || comments[0].Id != 1 {
		t.Fatalf("unexpected comments: %+v", comments)
	}

	hot := []byte(`{"data":{"comments":[],"hotComments":[{"commentId":2,"content":"b"}]}}`)
	comments = ParseComments(hot)
	if len(comments) != 1 || comments[0].Id != 2 {
		t.Fatalf("hot fallback failed: %+v", comments)
	}

	floor := []byte(`{"data":{"comments":[{"commentId":3,"content":"c"}]}}`)
	comments = ParseComments(floor)
	if len(comments) != 1 || comments[0].Id != 3 {
		t.Fatalf("floor parse failed: %+v", comments)
	}
}
