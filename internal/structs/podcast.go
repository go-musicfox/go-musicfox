package structs

import (
	"strconv"

	"github.com/buger/jsonparser"
)

// PodcastCategory is a podcast (voicelist) category. The API uses string ids
// for the newer category tree.
type PodcastCategory struct {
	ID          string
	Name        string
	Description string
	CoverURL    string
	Children    []PodcastCategory
}

// PodcastCategoryEntry is a flat category entry paired with its parent name.
type PodcastCategoryEntry struct {
	Category   PodcastCategory
	ParentName string
}

// ParsePodcastCategories parses data.parentCategoryVoList from the category API.
func ParsePodcastCategories(response []byte) []PodcastCategory {
	var categories []PodcastCategory
	_, _ = jsonparser.ArrayEach(response, func(value []byte, _ jsonparser.ValueType, _ int, _ error) {
		category := PodcastCategory{
			ID:          jsonStringOrInt(value, "id"),
			Name:        stringValue(value, "name"),
			Description: stringValue(value, "desc"),
			CoverURL:    stringValue(value, "coverUrl"),
		}
		if category.ID == "" {
			return
		}
		_, _ = jsonparser.ArrayEach(value, func(child []byte, _ jsonparser.ValueType, _ int, _ error) {
			sub := PodcastCategory{
				ID:   jsonStringOrInt(child, "id"),
				Name: stringValue(child, "name"),
			}
			if sub.ID == "" || sub.ID == "000" {
				return
			}
			category.Children = append(category.Children, sub)
		}, "subCategoryVO")
		categories = append(categories, category)
	}, "data", "parentCategoryVoList")
	return categories
}

// FlattenPodcastCategories returns all selectable leaf categories, deduplicated
// by id and annotated with their parent category name. "000" is the API's
// placeholder for "all".
func FlattenPodcastCategories(parents []PodcastCategory) []PodcastCategoryEntry {
	entries := make([]PodcastCategoryEntry, 0)
	seen := make(map[string]struct{})
	for _, parent := range parents {
		for _, child := range parent.Children {
			if child.ID == "" || child.ID == "000" {
				continue
			}
			if _, ok := seen[child.ID]; ok {
				continue
			}
			seen[child.ID] = struct{}{}
			entries = append(entries, PodcastCategoryEntry{
				Category:   child,
				ParentName: parent.Name,
			})
		}
	}
	return entries
}

func stringValue(data []byte, key string) string {
	value, _ := jsonparser.GetString(data, key)
	return value
}

func jsonStringOrInt(data []byte, key string) string {
	if value, err := jsonparser.GetString(data, key); err == nil {
		return value
	}
	if value, err := jsonparser.GetInt(data, key); err == nil {
		return strconv.FormatInt(value, 10)
	}
	return ""
}
