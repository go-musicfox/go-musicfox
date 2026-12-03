package netease

import (
	"encoding/json"
	"testing"
)

func TestParseCloudLyricResponse(t *testing.T) {
	const want = "[00:00.00]作词 : 刘畊宏\n[00:01.00]作曲 : 周杰伦"

	got, err := parseCloudLyricResponse(200, []byte(`{"code":200,"lrc":"[00:00.00]作词 : 刘畊宏\n[00:01.00]作曲 : 周杰伦"}`))
	if err != nil {
		t.Fatalf("parse cloud lyric response: %v", err)
	}
	if got.Original != want {
		t.Fatalf("original lyric = %q, want %q", got.Original, want)
	}
}

func TestParseCloudLyricResponseRejectsMissingLyrics(t *testing.T) {
	if _, err := parseCloudLyricResponse(200, []byte(`{"code":200}`)); err == nil {
		t.Fatal("expected missing cloud lyric to return an error")
	}
}

func TestParseCloudLyricResponseRejectsEmptyLyrics(t *testing.T) {
	if _, err := parseCloudLyricResponse(200, []byte(`{"code":200,"lrc":""}`)); err == nil {
		t.Fatal("expected empty cloud lyric to return an error")
	}
}

func TestParseCloudLyricResponseRejectsFailedRequest(t *testing.T) {
	if _, err := parseCloudLyricResponse(401, []byte(`{"code":401}`)); err == nil {
		t.Fatal("expected failed cloud lyric request to return an error")
	}
}

func TestBuildLyricMarkData(t *testing.T) {
	raw := buildLyricMarkData("今天我 寒夜里看雪飘过", 102695, "")
	var details []LyricMarkDetail
	if err := json.Unmarshal([]byte(raw), &details); err != nil {
		t.Fatalf("invalid payload: %v", err)
	}
	if len(details) != 1 {
		t.Fatalf("unexpected details: %+v", details)
	}
	if details[0].OriginalLyricsText != "今天我 寒夜里看雪飘过" || details[0].StartTimeStamp != 102695 {
		t.Fatalf("unexpected detail: %+v", details[0])
	}
	if details[0].TranslateLyricsText != nil {
		t.Fatalf("empty translation must serialize as null: %+v", details[0])
	}

	raw = buildLyricMarkData("line", 1, "translation")
	details = nil
	if err := json.Unmarshal([]byte(raw), &details); err != nil {
		t.Fatalf("invalid payload: %v", err)
	}
	if details[0].TranslateLyricsText == nil || *details[0].TranslateLyricsText != "translation" {
		t.Fatalf("translation missing: %+v", details[0])
	}
}
