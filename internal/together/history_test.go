package together

import (
	"errors"
	"os"
	"testing"
	"time"
)

func TestRoomHistoryVisibility(t *testing.T) {
	api := multiAPI{request: func(string, map[string]string) (float64, []byte) {
		return 200, []byte(`{"code":200,"data":{"vip":false,"hasMore":true,"nextCursor":12,"records":[
			{"startTime":1700000000000,"nick":"private","newUnmaskFlag":false,"matchPlayInfo":{"maskDisplay":{"peerDisplayName":"听友甲"}}},
			{"startTime":1690000000000,"nick":"private","newUnmaskFlag":false},
			{"startTime":1680000000000,"hide":true,"nick":"hidden"},
			{"startTime":1670000000000,"nick":"restricted"}
		]}}`)
	}}
	page, err := api.roomHistory(t.Context(), 0)
	if err != nil || !page.Limited || page.NextCursor != 0 || len(page.Records) != 2 || page.Records[0].Members[0].Nickname != "听友甲" || page.Records[1].Members[0].Nickname != "" {
		t.Fatalf("incorrect visible history: %+v, %v", page, err)
	}
}

func TestRoomHistoryInvalidPage(t *testing.T) {
	for _, body := range []string{
		`{"code":200,"data":{}}`,
		`{"code":200,"data":{"vip":true,"records":[],"hasMore":true}}`,
		`{"code":200,"data":{"vip":true,"records":[],"hasMore":true,"nextCursor":7}}`,
	} {
		api := multiAPI{request: func(string, map[string]string) (float64, []byte) { return 200, []byte(body) }}
		if _, err := api.roomHistory(t.Context(), 7); err == nil {
			t.Fatalf("invalid response treated as a valid history page: %s", body)
		}
	}
	api := multiAPI{request: func(string, map[string]string) (float64, []byte) { return 200, []byte(`{"code":301}`) }}
	if _, err := api.roomHistory(t.Context(), 0); !errors.Is(err, ErrMatchLogin) {
		t.Fatal("expired login must not be shown as empty history")
	}
}

// TestLiveRoomHistory only reads account history and reports aggregate counts.
func TestLiveRoomHistory(t *testing.T) {
	if os.Getenv("MUSICFOX_LIVE_ROOM_HISTORY") != "readonly" {
		t.Skip("set MUSICFOX_LIVE_ROOM_HISTORY=readonly to check account history")
	}
	api := liveRoomAPI(t)
	viewer, err := chatViewer(t.Context(), api)
	if err != nil {
		t.Fatal("cannot confirm the signed-in account")
	}
	type sample struct {
		kind     RoomKind
		hasSongs bool
	}
	checked := map[sample]bool{}
	var last time.Time
	var cursor int64
	for i := 1; i <= 3; i++ {
		page, err := api.roomHistory(t.Context(), cursor)
		if err != nil {
			t.Fatalf("page %d failed (login required: %t)", i, errors.Is(err, ErrMatchLogin))
		}
		multi := 0
		for _, record := range page.Records {
			if !last.IsZero() && record.Started.After(last) {
				t.Fatal("history out of order")
			}
			last = record.Started
			key := sample{record.Kind, record.Songs > 0}
			if !checked[key] {
				detail := api.historyDetail(t.Context(), record, viewer)
				t.Logf("multi=%t report=%t roomSongs=%d songsLoaded=%t available=%t invitees=%d", record.Kind == KindMulti, detail.ReportLoaded, len(detail.SongIDs), detail.SongsLoaded, detail.Check.Joinable, len(detail.Record.Invitees(viewer)))
				if !detail.ReportLoaded || !detail.SongsLoaded || detail.Check.Status == "" {
					t.Error("incomplete history detail")
				}
				checked[key] = true
			}
			if record.Kind == KindMulti {
				multi++
			}
		}
		t.Logf("page=%d double=%d multi=%d more=%t limited=%t", i, len(page.Records)-multi, multi, page.NextCursor != 0, page.Limited)
		cursor = page.NextCursor
		if cursor == 0 {
			break
		}
	}
}
