package together

import (
	"context"
	"encoding/json"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/buger/jsonparser"

	"github.com/go-musicfox/go-musicfox/internal/structs"
	_struct "github.com/go-musicfox/go-musicfox/utils/struct"
)

// roomIDJSON preserves opaque recommendation IDs without floating-point conversion.
type roomIDJSON string

func (id *roomIDJSON) UnmarshalJSON(body []byte) error {
	var text string
	if len(body) > 0 && body[0] == '"' {
		if err := json.Unmarshal(body, &text); err != nil {
			return err
		}
	} else {
		text = string(body)
	}
	if text == "" {
		return &strconv.NumError{Func: "roomIDJSON", Num: text, Err: strconv.ErrSyntax}
	}
	for _, char := range text {
		if char < '0' || char > '9' {
			return &strconv.NumError{Func: "roomIDJSON", Num: text, Err: strconv.ErrSyntax}
		}
	}
	*id = roomIDJSON(text)
	return nil
}

// multiAPI keeps the protocol transport replaceable in deterministic room tests.
type multiAPI struct {
	request    func(string, map[string]string) (float64, []byte)
	checkToken func() string
	matchHTTP  *matchHTTP
}

func (api multiAPI) call(path string, data map[string]string) (float64, []byte) {
	if api.request != nil {
		return api.request(path, data)
	}
	return multiRequest(path, data)
}

func multiResponse(code float64, body []byte) (json.RawMessage, string, _struct.ResCode) {
	var envelope struct {
		Code    *int            `json:"code"`
		Message string          `json:"message"`
		Data    json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil {
		return nil, "", _struct.UnknownError
	}
	var detail struct {
		Message string `json:"message"`
	}
	_ = json.Unmarshal(envelope.Data, &detail)
	message := detail.Message
	if message == "" {
		message = envelope.Message
	}
	if codeType := responseCode(code, body); codeType != _struct.Success {
		return nil, message, codeType
	}
	if envelope.Code == nil {
		return nil, message, _struct.UnknownError
	}
	return envelope.Data, message, _struct.Success
}

func (api multiAPI) status() (Room, RoomSnapshot, string, _struct.ResCode) {
	code, body := api.call("/api/listen/together/multi/match/status/get", nil)
	_, message, codeType := multiResponse(code, body)
	if codeType != _struct.Success {
		return Room{}, RoomSnapshot{}, message, codeType
	}
	room, snapshot, err := parseMultiSnapshot(body)
	if err != nil {
		return Room{}, RoomSnapshot{}, message, _struct.UnknownError
	}
	return room, snapshot, message, _struct.Success
}

func (api multiAPI) operate(roomID string, songID int64, bizID, operation, token string) (string, _struct.ResCode) {
	code, body := api.call("/api/listen/together/multi/match/song/operate", map[string]string{
		"roomId": roomID, "songId": strconv.FormatInt(songID, 10),
		"bizId": bizID, "operate": operation, "checkToken": token,
	})
	message, codeType := operationResult(code, body, operation)
	if operation == "4" {
		logSkipResponse(code, body, token, message, codeType)
	}
	return message, codeType
}

// Only log scalar diagnostics. A result object or a transport error may contain private data.
func logSkipResponse(code float64, body []byte, token, message string, outcome _struct.ResCode) {
	level := slog.LevelInfo
	if outcome != _struct.Success {
		level = slog.LevelWarn
	}
	field := func(key string) string {
		value, kind, _, _ := jsonparser.Get(body, "data", key)
		if kind == jsonparser.Boolean || kind == jsonparser.Number {
			return string(value)
		}
		return kind.String()
	}
	failedMsg, _ := jsonparser.GetString(body, "data", "failedMsg")
	safeMessage := func(text string) string {
		if len(text) > 512 || strings.Contains(text, token) || strings.ContainsAny(text, "={}") {
			return "[redacted]"
		}
		return text
	}
	slog.Log(context.Background(), level, "together skip", "stage", "operate", "code", code,
		"client_success", outcome == _struct.Success, "valid_json", json.Valid(body),
		"failedCode", field("failedCode"), "result", field("result"),
		"failedMsg", safeMessage(failedMsg), "message", safeMessage(message))
}

func operationResult(code float64, body []byte, operation string) (string, _struct.ResCode) {
	data, message, codeType := multiResponse(code, body)
	if codeType != _struct.Success {
		return message, codeType
	}
	var result struct {
		FailedCode *int            `json:"failedCode"`
		Result     json.RawMessage `json:"result"`
	}
	if err := json.Unmarshal(data, &result); err != nil || result.FailedCode == nil || *result.FailedCode != 0 {
		return message, _struct.UnknownError
	}
	if len(result.Result) > 0 {
		var confirmed *bool
		if err := json.Unmarshal(result.Result, &confirmed); err != nil || (confirmed != nil && !*confirmed) || ((operation == "2" || operation == "7") && confirmed == nil) {
			return message, _struct.UnknownError
		}
	}
	return "", _struct.Success
}

func (api multiAPI) waiting(roomID, cursor string) (RoomQueuePage, string, _struct.ResCode) {
	pagination, _ := json.Marshal(struct {
		Size   int    `json:"size"`
		Cursor string `json:"cursor"`
	}{50, cursor})
	code, body := api.call("/api/listen/together/multi/match/wait/song/list", map[string]string{
		"roomId": roomID, "page": string(pagination),
	})
	data, message, codeType := multiResponse(code, body)
	if codeType != _struct.Success {
		return RoomQueuePage{}, message, codeType
	}
	var result struct {
		SongLists *[]struct {
			SongInfo struct {
				ResourceID roomIDJSON      `json:"resourceId"`
				BizID      roomIDJSON      `json:"bizId"`
				Title      string          `json:"title"`
				ArtistName []string        `json:"artistName"`
				CoverURL   string          `json:"coverUrl"`
				Uped       json.RawMessage `json:"uped"`
				UpCount    json.RawMessage `json:"upCnt"`
			} `json:"songInfo"`
			UserID          roomIDJSON `json:"rcmdUid"`
			Nickname        string     `json:"nickname"`
			Uped            bool       `json:"uped"`
			SelfRecommended bool       `json:"selfRcmd"`
		} `json:"songLists"`
		Page struct {
			More   *bool  `json:"more"`
			Cursor string `json:"cursor"`
		} `json:"page"`
	}
	if err := json.Unmarshal(data, &result); err != nil || result.SongLists == nil || result.Page.More == nil {
		return RoomQueuePage{}, message, _struct.UnknownError
	}
	page := RoomQueuePage{Cursor: result.Page.Cursor, HasMore: *result.Page.More}
	if page.HasMore && (page.Cursor == "" || page.Cursor == cursor) {
		return page, message, _struct.UnknownError
	}
	page.Entries = make([]RoomQueueEntry, 0, len(*result.SongLists))
	for _, item := range *result.SongLists {
		id, err := strconv.ParseInt(string(item.SongInfo.ResourceID), 10, 64)
		if err != nil || id <= 0 || item.SongInfo.BizID == "" {
			return RoomQueuePage{}, message, _struct.UnknownError
		}
		var userID int64
		if item.UserID != "" {
			userID, err = strconv.ParseInt(string(item.UserID), 10, 64)
			if err != nil {
				return RoomQueuePage{}, message, _struct.UnknownError
			}
		}
		song := structs.Song{Id: id, Name: item.SongInfo.Title, Album: structs.Album{PicUrl: item.SongInfo.CoverURL}}
		for _, name := range item.SongInfo.ArtistName {
			song.Artists = append(song.Artists, structs.Artist{Name: name})
		}
		uped := item.Uped
		var songUped *bool
		if json.Unmarshal(item.SongInfo.Uped, &songUped) == nil && songUped != nil {
			uped = *songUped
		}
		var count roomIDJSON
		var upCount int64
		if json.Unmarshal(item.SongInfo.UpCount, &count) == nil {
			if value, err := strconv.ParseInt(string(count), 10, 64); err == nil {
				upCount = value
			}
		}
		page.Entries = append(page.Entries, RoomQueueEntry{
			BizID: string(item.SongInfo.BizID), Song: song, UserID: userID, Recommender: item.Nickname,
			Uped: uped, UpCount: upCount, SelfRecommended: item.SelfRecommended,
		})
	}
	return page, "", _struct.Success
}

func (m *Manager) multiSession() (RoomSnapshot, uint64, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	snapshot := m.snapshot
	snapshot.RoomID = m.room.RoomID
	return snapshot, m.session, m.kind == KindMulti && m.room.RoomID != ""
}

func (m *Manager) sameMultiSession(roomID string, session uint64) bool {
	return m.kind == KindMulti && m.room.RoomID == roomID && m.session == session
}

// RequestSkip requests a skip for the current recommendation, never local playback.
func (m *Manager) RequestSkip() (string, _struct.ResCode) {
	m.requestMu.Lock()
	defer m.requestMu.Unlock()
	expected, session, ok := m.multiSession()
	if !ok {
		slog.Warn("together skip", "stage", "session", "reason", "not_in_multi_room")
		return "当前不在多人一起听房间", _struct.UnknownError
	}
	start := time.Now()
	token, err := m.multi.token(context.Background())
	if err != nil {
		slog.Warn("together skip", "stage", "token", "elapsed", time.Since(start))
		return err.Error(), CheckTokenUnavailable
	}
	room, latest, message, code := m.multi.status()
	if code != _struct.Success {
		slog.Warn("together skip", "stage", "status", "res_code", code, "has_message", message != "")
		return message, code
	}
	m.mu.Lock()
	valid := m.sameMultiSession(room.RoomID, session) && room.RoomID == expected.RoomID && latest.SongID > 0 && latest.SongBizID != ""
	if m.snapshot.SongID > 0 && m.snapshot.SongBizID != "" {
		valid = valid && m.snapshot.SongID == latest.SongID && m.snapshot.SongBizID == latest.SongBizID
	}
	if expected.SongID > 0 && expected.SongBizID != "" {
		valid = valid && expected.SongID == latest.SongID && expected.SongBizID == latest.SongBizID
	}
	if !valid {
		m.mu.Unlock()
		slog.Warn("together skip", "stage", "target", "has_song", latest.SongID > 0, "has_biz_id", latest.SongBizID != "")
		return "房间或当前推荐已变更，请刷新后重试", _struct.UnknownError
	}
	if m.skippedBizID == latest.SongBizID {
		m.mu.Unlock()
		slog.Info("together skip", "stage", "duplicate")
		return "", _struct.Success
	}
	m.mu.Unlock()
	message, code = m.multi.operate(room.RoomID, latest.SongID, latest.SongBizID, "4", token)
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.sameMultiSession(room.RoomID, session) {
		slog.Warn("together skip", "stage", "session", "reason", "changed_after_submit")
		return "房间已变更", _struct.UnknownError
	}
	if code == _struct.Success && (m.snapshot.SongBizID == "" || m.snapshot.SongBizID == latest.SongBizID) {
		m.skippedBizID = latest.SongBizID
	}
	return message, code
}

// RecommendSong submits a music ID to the room without changing the personal queue.
func (m *Manager) RecommendSong(songID int64) (string, _struct.ResCode) {
	if songID <= 0 {
		return "无效的音乐 ID", _struct.UnknownError
	}
	m.requestMu.Lock()
	defer m.requestMu.Unlock()
	snapshot, session, ok := m.multiSession()
	if !ok {
		return "当前不在多人一起听房间", _struct.UnknownError
	}
	token, err := m.multi.token(context.Background())
	if err != nil {
		return err.Error(), CheckTokenUnavailable
	}
	m.mu.Lock()
	valid := m.sameMultiSession(snapshot.RoomID, session)
	m.mu.Unlock()
	if !valid {
		return "房间已变更", _struct.UnknownError
	}
	message, code := m.multi.operate(snapshot.RoomID, songID, "0", "1", token)
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.sameMultiSession(snapshot.RoomID, session) {
		return "房间已变更", _struct.UnknownError
	}
	return message, code
}

// UpvoteSong promotes a waiting recommendation without changing local playback.
func (m *Manager) UpvoteSong(songID int64, bizID string) (string, _struct.ResCode) {
	return m.operateWaitingSong(songID, bizID, "2")
}

// RemoveRecommendedSong removes only the account's exact waiting recommendation.
func (m *Manager) RemoveRecommendedSong(songID int64, bizID string) (string, _struct.ResCode) {
	return m.operateWaitingSong(songID, bizID, "7")
}

func (m *Manager) operateWaitingSong(songID int64, bizID, operation string) (string, _struct.ResCode) {
	if songID <= 0 || bizID == "" {
		return "无效的待播推荐", _struct.UnknownError
	}
	m.requestMu.Lock()
	defer m.requestMu.Unlock()
	expected, session, ok := m.multiSession()
	if !ok {
		return "当前不在多人一起听房间", _struct.UnknownError
	}
	token, err := m.multi.token(context.Background())
	if err != nil {
		return err.Error(), CheckTokenUnavailable
	}
	room, latest, message, code := m.multi.status()
	if code != _struct.Success {
		return message, code
	}
	m.mu.Lock()
	valid := room.RoomID == expected.RoomID && m.sameMultiSession(expected.RoomID, session)
	current := latest.SongBizID == bizID || m.snapshot.SongBizID == bizID
	m.mu.Unlock()
	if !valid {
		return "房间已变更", _struct.UnknownError
	}
	if current {
		return "该推荐已在播放，请刷新待播列表", _struct.UnknownError
	}
	cursor := ""
	var cursors map[string]struct{}
	for {
		page, message, code := m.multi.waiting(room.RoomID, cursor)
		m.mu.Lock()
		valid := m.sameMultiSession(room.RoomID, session)
		current := m.snapshot.SongBizID == bizID
		userID := m.userID
		m.mu.Unlock()
		if !valid {
			return "房间已变更", _struct.UnknownError
		}
		if code != _struct.Success {
			return message, code
		}
		if current {
			return "该推荐已在播放，请刷新待播列表", _struct.UnknownError
		}
		for _, entry := range page.Entries {
			if entry.Song.Id != songID || entry.BizID != bizID {
				continue
			}
			if operation == "7" && (userID <= 0 || entry.UserID != userID) {
				return "只能删除本人推荐的待播歌曲", _struct.UnknownError
			}
			confirmedRoom, confirmed, message, code := m.multi.status()
			m.mu.Lock()
			valid = m.sameMultiSession(room.RoomID, session) && confirmedRoom.RoomID == room.RoomID
			current = confirmed.SongBizID == bizID || m.snapshot.SongBizID == bizID
			m.mu.Unlock()
			if code != _struct.Success {
				return message, code
			}
			if !valid {
				return "房间已变更", _struct.UnknownError
			}
			if current {
				return "该推荐已在播放，请刷新待播列表", _struct.UnknownError
			}
			if operation == "2" && entry.Uped {
				return "", _struct.Success
			}
			message, code = m.multi.operate(room.RoomID, songID, bizID, operation, token)
			m.mu.Lock()
			valid = m.sameMultiSession(room.RoomID, session)
			m.mu.Unlock()
			if !valid {
				return "房间已变更", _struct.UnknownError
			}
			return message, code
		}
		if !page.HasMore {
			return "该推荐已不在待播列表，请刷新后重试", _struct.UnknownError
		}
		if cursors == nil {
			cursors = map[string]struct{}{"": {}}
		}
		if _, seen := cursors[page.Cursor]; seen {
			return "待播列表分页已变更，请刷新后重试", _struct.UnknownError
		}
		cursors[page.Cursor] = struct{}{}
		cursor = page.Cursor
	}
}

// WaitingSongs reads one page and excludes only the current recommendation ID.
func (m *Manager) WaitingSongs(cursor string) (RoomQueuePage, _struct.ResCode) {
	snapshot, session, ok := m.multiSession()
	if !ok {
		return RoomQueuePage{}, _struct.UnknownError
	}
	m.requestMu.Lock()
	page, _, code := m.multi.waiting(snapshot.RoomID, cursor)
	m.requestMu.Unlock()
	if code != _struct.Success {
		return page, code
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.sameMultiSession(snapshot.RoomID, session) {
		return RoomQueuePage{}, _struct.UnknownError
	}
	entries := page.Entries[:0]
	for _, entry := range page.Entries {
		if entry.BizID != m.snapshot.SongBizID {
			entries = append(entries, entry)
		}
	}
	page.Entries = entries
	return page, _struct.Success
}
