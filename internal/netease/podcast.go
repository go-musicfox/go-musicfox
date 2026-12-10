package netease

import (
	"strconv"

	"github.com/buger/jsonparser"
	"github.com/go-musicfox/netease-music/service"

	"github.com/go-musicfox/go-musicfox/internal/structs"
	_struct "github.com/go-musicfox/go-musicfox/utils/struct"
)

const podcastPageSize = 30

// PodcastListPage is one offset page of podcasts within a category.
type PodcastListPage struct {
	Radios  []structs.DjRadio
	HasMore bool
	Total   int64
}

// FetchPodcastCategories returns the podcast category tree.
func FetchPodcastCategories() ([]structs.PodcastCategory, _struct.ResCode) {
	svc := service.DjCategoryListService{}
	rawCode, response := svc.DjCategoryList()
	if code := resolveResponseCode(rawCode, response); code != _struct.Success {
		return nil, code
	}
	categories := structs.ParsePodcastCategories(response)
	if len(categories) == 0 {
		return nil, _struct.UnknownError
	}
	return categories, _struct.Success
}

// FetchRecommendedPodcasts returns personalized podcast recommendations.
func FetchRecommendedPodcasts(limit int) ([]structs.DjRadio, _struct.ResCode) {
	if limit <= 0 {
		limit = 12
	}
	svc := service.DjPersonalizeRecommendService{Limit: strconv.Itoa(limit)}
	rawCode, response := svc.DjPersonalizeRecommend()
	if code := resolveResponseCode(rawCode, response); code != _struct.Success {
		return nil, code
	}
	return _struct.GetDjRadiosOfToday(response), _struct.Success
}

// FetchPodcastsByCategory returns one page of podcasts in a category.
func FetchPodcastsByCategory(categoryID string, offset, limit int) (PodcastListPage, _struct.ResCode) {
	if limit <= 0 {
		limit = podcastPageSize
	}
	svc := service.DjRadioHotService{
		CateId: categoryID,
		Limit:  strconv.Itoa(limit),
		Offset: strconv.Itoa(offset),
	}
	rawCode, response := svc.DjRadioHot()
	if code := resolveResponseCode(rawCode, response); code != _struct.Success {
		return PodcastListPage{}, code
	}
	return parsePodcastListPage(response, limit), _struct.Success
}

func parsePodcastListPage(response []byte, limit int) PodcastListPage {
	page := PodcastListPage{Radios: _struct.GetDjRadios(response)}
	page.Total, _ = jsonparser.GetInt(response, "count")
	hasMore, err := jsonparser.GetBoolean(response, "hasMore")
	if err != nil {
		hasMore = len(page.Radios) == limit
	}
	page.HasMore = hasMore
	return page
}

// SetPodcastSubscribed collects or uncollects a podcast, not an individual episode.
func SetPodcastSubscribed(radioID int64, subscribe bool) _struct.ResCode {
	t := "0"
	if subscribe {
		t = "1"
	}
	svc := service.DjSubService{RID: strconv.FormatInt(radioID, 10), T: t}
	code, response := svc.DjSub()
	return resolveResponseCode(code, response)
}

// FetchPodcastChapters reads the official time-stamped program description.
func FetchPodcastChapters(programID int64) ([]structs.PodcastChapter, _struct.ResCode) {
	svc := service.DjProgramDetailService{ID: strconv.FormatInt(programID, 10)}
	rawCode, response := svc.DjProgramDetail()
	if code := resolveResponseCode(rawCode, response); code != _struct.Success {
		return nil, code
	}
	chapters, err := structs.ParsePodcastChapters(response)
	if err != nil {
		return nil, _struct.UnknownError
	}
	return chapters, _struct.Success
}
