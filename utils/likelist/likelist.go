package likelist

import (
	"math/rand/v2"
	"strconv"
	"sync"

	"github.com/buger/jsonparser"
	"github.com/go-musicfox/netease-music/service"

	_struct "github.com/go-musicfox/go-musicfox/utils/struct"
)

type LikeList map[int64]struct{}

var (
	likeList = make(LikeList)
	mu       sync.Mutex
	ownerID  int64
)

func IsLikeSong(songId int64) bool {
	mu.Lock()
	defer mu.Unlock()
	_, ok := likeList[songId]
	return ok
}

// RandomSongID samples the cached favorites without copying the ID set.
func RandomSongID(userID int64) int64 {
	mu.Lock()
	defer mu.Unlock()
	if ownerID != userID || len(likeList) == 0 {
		return 0
	}
	index := rand.IntN(len(likeList))
	for id := range likeList {
		if index == 0 {
			return id
		}
		index--
	}
	return 0
}

func RefreshLikeList(userId int64) _struct.ResCode {
	s := &service.LikeListService{UID: strconv.FormatInt(userId, 10)}
	code, resp := s.LikeList()
	if codeType := _struct.CheckCode(code); codeType != _struct.Success {
		return codeType
	}

	list := make(LikeList)
	_, err := jsonparser.ArrayEach(resp, func(value []byte, _ jsonparser.ValueType, _ int, err error) {
		if err != nil {
			return
		}
		if id, err := jsonparser.ParseInt(value); err == nil {
			list[id] = struct{}{}
		}
	}, "ids")
	if err != nil {
		return _struct.NetworkError
	}

	mu.Lock()
	likeList = list
	ownerID = userId
	mu.Unlock()
	return _struct.Success
}
