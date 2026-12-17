package together

import (
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"testing"

	cookiejar "github.com/juju/persistent-cookiejar"

	"github.com/go-musicfox/go-musicfox/utils/app"
)

// TestLiveSongMatch briefly joins a real room. Opt in explicitly with a song ID:
// MUSICFOX_LIVE_MATCH_SONG=186016 go test ./internal/together -run '^TestLiveSongMatch$' -count=1 -v
func TestLiveSongMatch(t *testing.T) {
	value := os.Getenv("MUSICFOX_LIVE_MATCH_SONG")
	if value == "" {
		t.Skip("set MUSICFOX_LIVE_MATCH_SONG to run a real match")
	}
	song, err := strconv.ParseInt(value, 10, 64)
	if err != nil || song <= 0 {
		t.Fatal("expected a positive song ID")
	}
	ctx, stop := signal.NotifyContext(t.Context(), os.Interrupt)
	defer stop()
	api := liveRoomAPI(t)
	room, snapshot, err := api.runMatch(ctx, song, KindMulti)
	if err != nil {
		t.Fatal(err)
	}
	if err := api.exitMatch(room.RoomID); err != nil {
		t.Fatal("room cleanup:", err)
	}
	if status, id, err := api.matchStatus(t.Context()); err != nil || status != "IDLE" || id != "" {
		t.Fatalf("could not confirm exit: %v", err)
	}
	t.Logf("ACK and exit confirmed; online=%d, playing requested song=%t", snapshot.OnlineCount, snapshot.SongID == song)
}

func liveRoomAPI(t *testing.T) multiAPI {
	t.Helper()
	cookie := os.Getenv("MUSICFOX_COOKIE")
	jar, err := cookiejar.New(&cookiejar.Options{Filename: filepath.Join(app.DataDir(), "cookie"), NoPersist: cookie != ""})
	if err != nil || (cookie != "" && app.ParseCookieFromStr(cookie, jar) != nil) {
		t.Fatal("cannot load musicfox login")
	}
	return multiAPI{matchHTTP: newMatchHTTP(jar)}
}
