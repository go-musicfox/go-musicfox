package structs

import (
	"github.com/buger/jsonparser"
	"github.com/pkg/errors"
)

// StyleTag is a genre tag returned by /api/tag/list/get.
type StyleTag struct {
	Id       int64
	Name     string
	EnName   string
	Level    int
	PicUrl   string
	Children []StyleTag
}

// StyleDetail is the payload of /api/style-tag/home/head.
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

// NewStyleTag parses one tag object, including its children.
func NewStyleTag(data []byte) (StyleTag, error) {
	var tag StyleTag
	if len(data) == 0 {
		return tag, errors.New("json is empty")
	}

	id, err := jsonparser.GetInt(data, "tagId")
	if err != nil {
		return tag, err
	}
	tag.Id = id

	if name, err := jsonparser.GetString(data, "tagName"); err == nil {
		tag.Name = name
	}
	if enName, err := jsonparser.GetString(data, "enName"); err == nil {
		tag.EnName = enName
	}
	if level, err := jsonparser.GetInt(data, "level"); err == nil {
		tag.Level = int(level)
	}
	if picUrl, err := jsonparser.GetString(data, "picUrl"); err == nil {
		tag.PicUrl = picUrl
	}

	_, _ = jsonparser.ArrayEach(data, func(value []byte, _ jsonparser.ValueType, _ int, _ error) {
		if child, err := NewStyleTag(value); err == nil {
			tag.Children = append(tag.Children, child)
		}
	}, "childrenTags")

	return tag, nil
}

// ParseStyleTags reads the top-level data array from a style list response.
func ParseStyleTags(data []byte) []StyleTag {
	var tags []StyleTag
	_, _ = jsonparser.ArrayEach(data, func(value []byte, _ jsonparser.ValueType, _ int, _ error) {
		if tag, err := NewStyleTag(value); err == nil {
			tags = append(tags, tag)
		}
	}, "data")
	return tags
}

// NewStyleDetail reads the data object from a style detail response.
func NewStyleDetail(data []byte) (StyleDetail, error) {
	var detail StyleDetail
	payload, dataType, _, err := jsonparser.Get(data, "data")
	if err != nil || dataType == jsonparser.Null {
		return detail, errors.New("style detail data is empty")
	}

	if id, err := jsonparser.GetInt(payload, "tagId"); err == nil {
		detail.Id = id
	}
	if name, err := jsonparser.GetString(payload, "name"); err == nil {
		detail.Name = name
	}
	if enName, err := jsonparser.GetString(payload, "enName"); err == nil {
		detail.EnName = enName
	}
	if parentNames, err := jsonparser.GetString(payload, "parentNames"); err == nil {
		detail.ParentNames = parentNames
	}
	if desc, err := jsonparser.GetString(payload, "desc"); err == nil {
		detail.Desc = desc
	}
	if songNum, err := jsonparser.GetString(payload, "songNum"); err == nil {
		detail.SongNum = songNum
	}
	if artistNum, err := jsonparser.GetString(payload, "artistNum"); err == nil {
		detail.ArtistNum = artistNum
	}

	_, _ = jsonparser.ArrayEach(payload, func(value []byte, _ jsonparser.ValueType, _ int, _ error) {
		detail.Cover = append(detail.Cover, string(value))
	}, "cover")

	return detail, nil
}
