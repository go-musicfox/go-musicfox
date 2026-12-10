package structs

import (
	"testing"
	"time"
)

func TestParseSongChorusIntervals(t *testing.T) {
	for _, response := range []string{
		`{"code":200,"chorus":[{"id":1,"startTime":84498,"endTime":142301}],"data":[]}`,
		`{"code":200,"chorus":[],"data":[{"id":1,"startTime":84498,"endTime":142301}]}`,
	} {
		chorus, err := ParseSongChorus([]byte(response))
		if err != nil {
			t.Fatal(err)
		}
		if chorus.Start != 84498*time.Millisecond || chorus.End != 142301*time.Millisecond || !chorus.Valid() {
			t.Fatalf("chorus = %+v", chorus)
		}
	}
}

func TestParseSongChorusMissingAndInvalid(t *testing.T) {
	for _, response := range []string{
		`{"code":200,"chorus":[],"data":[]}`,
		`{"code":200,"chorus":[{"startTime":100,"endTime":100}]}`,
		`{"code":200,"chorus":[{"startTime":-1,"endTime":100}]}`,
	} {
		chorus, err := ParseSongChorus([]byte(response))
		if err != nil || chorus.Valid() {
			t.Fatalf("invalid chorus = %+v, err = %v", chorus, err)
		}
	}
	if _, err := ParseSongChorus([]byte(`{`)); err == nil {
		t.Fatal("malformed JSON accepted")
	}
}
