package together

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// ParseInvite parses an invitation share link. Short links are returned with
// Short=true and resolved by ResolveShortInvite before joining.
func ParseInvite(text string) (Invite, bool) {
	clean := strings.TrimSpace(text)
	clean = strings.ReplaceAll(clean, "&amp;", "&")
	if clean == "" {
		return Invite{}, false
	}
	if strings.Contains(clean, "163cn.tv") || strings.Contains(clean, "url.cn") {
		return Invite{URL: clean, Short: true}, true
	}

	if strings.Contains(clean, "://") {
		parsed, err := url.Parse(clean)
		if err != nil {
			return Invite{}, false
		}
		query := parsed.Query()
		if strings.EqualFold(query.Get("isFLT"), "true") {
			return Invite{}, false
		}
		roomID := query.Get("roomId")
		inviterUID := query.Get("inviterUid")
		inviterID := query.Get("inviterId")
		if roomID == "" {
			return Invite{}, false
		}
		if inviterUID != "" {
			return Invite{URL: clean, RoomID: roomID, InviterUID: inviterUID, Kind: KindMulti}, true
		}
		if inviterID != "" {
			return Invite{URL: clean, RoomID: roomID, InviterID: inviterID, Kind: KindDouble}, true
		}
		return Invite{}, false
	}

	fields := strings.Fields(strings.ReplaceAll(clean, ",", " "))
	if len(fields) < 2 {
		return Invite{}, false
	}
	kind := KindDouble
	if len(fields) >= 3 && strings.EqualFold(fields[2], "multi") {
		kind = KindMulti
	}
	if kind == KindMulti {
		return Invite{RoomID: fields[0], InviterUID: fields[1], Kind: KindMulti}, true
	}
	return Invite{RoomID: fields[0], InviterID: fields[1], Kind: KindDouble}, true
}

// BuildShareLink builds the platform invite link for a room.
func BuildShareLink(kind RoomKind, roomID string, userID int64) string {
	if kind == KindMulti {
		return "https://st.music.163.com/listen-together/multishare/index.html?roomId=" + url.QueryEscape(roomID) +
			"&inviterUid=" + strconv.FormatInt(userID, 10) + "&isFLT=false"
	}
	return "https://st.music.163.com/listen-together/share/index.html?roomId=" + url.QueryEscape(roomID) +
		"&inviterId=" + strconv.FormatInt(userID, 10)
}

// ResolveShortInvite follows a short invite URL and parses the final location.
func ResolveShortInvite(shortURL string) (Invite, bool) {
	client := &http.Client{Timeout: 15 * time.Second}
	req, err := http.NewRequest(http.MethodGet, shortURL, nil)
	if err != nil {
		return Invite{}, false
	}
	req.Header.Set("User-Agent", "Mozilla/5.0")
	resp, err := client.Do(req)
	if err != nil {
		return Invite{}, false
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.Request == nil || resp.Request.URL == nil {
		return Invite{}, false
	}
	return ParseInvite(resp.Request.URL.String())
}
