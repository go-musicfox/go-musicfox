package ui

import (
	"strings"
	"testing"

	togetherpkg "github.com/go-musicfox/go-musicfox/internal/together"
)

func TestParseTogetherInvite(t *testing.T) {
	cases := []struct {
		input     string
		roomID    string
		inviterID string
		ok        bool
	}{
		{
			input:     "https://st.music.163.com/listen-together/share/?songId=1&roomId=abc_123&inviterId=42",
			roomID:    "abc_123",
			inviterID: "42",
			ok:        true,
		},
		{input: "abc_123 42", roomID: "abc_123", inviterID: "42", ok: true},
		{input: "abc_123,42", roomID: "abc_123", inviterID: "42", ok: true},
		{input: "abc_123", ok: false},
		{input: "https://example.com/?roomId=abc", ok: false},
		{input: "https://st.music.163.com/listen-together/multishare/index.html?roomId=abc&inviterUid=42&isFLT=true", ok: false},
		{input: "", ok: false},
	}
	for _, tc := range cases {
		invite, ok := togetherpkg.ParseInvite(tc.input)
		if ok != tc.ok || invite.RoomID != tc.roomID || invite.InviterID != tc.inviterID {
			t.Fatalf("parse %q = (%+v,%v), want room=%q inviter=%q ok=%v", tc.input, invite, ok, tc.roomID, tc.inviterID, tc.ok)
		}
	}
}

func TestTogetherShareURLRoundTrip(t *testing.T) {
	link := togetherpkg.BuildShareLink(togetherpkg.KindDouble, "abc_123", 42)
	invite, ok := togetherpkg.ParseInvite(link)
	if !ok || invite.RoomID != "abc_123" || invite.InviterID != "42" || invite.Kind != togetherpkg.KindDouble {
		t.Fatalf("share link not parseable: %q -> (%+v,%v)", link, invite, ok)
	}
	if !strings.Contains(link, "share/index.html?") || !strings.Contains(link, "inviterId=42") {
		t.Fatalf("share link malformed: %q", link)
	}

	multi := togetherpkg.BuildShareLink(togetherpkg.KindMulti, "room_9", 42)
	if !strings.Contains(multi, "multishare/index.html?") || !strings.Contains(multi, "isFLT=false") {
		t.Fatalf("multi share link malformed: %q", multi)
	}
	invite, ok = togetherpkg.ParseInvite(multi)
	if !ok || invite.RoomID != "room_9" || invite.InviterUID != "42" || invite.Kind != togetherpkg.KindMulti {
		t.Fatalf("multi share link not parseable: %q -> (%+v,%v)", multi, invite, ok)
	}
}
