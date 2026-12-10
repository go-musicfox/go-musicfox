package structs

import (
	"testing"
	"time"
)

func TestPodcastChaptersOfficialDescription(t *testing.T) {
	response := []byte(`{"program":{"programDesc":[
		{"content":"节目介绍","timeStamp":null},
		{"content":"01:58 一条四星中评，为什么让我记到今天？","timeStamp":"01:58"},
		{"content":"00:35 为什么要给人生写下一则「注释」？","timeStamp":"00:35"},
		{"content":"","timeStamp":"01:02:03","nestedData":{"textList":[{"text":"长节目"},{"text":"章节"}]}},
		{"content":"invalid","timeStamp":"00:99"},
		{"content":"negative","timeStamp":"-1:30"},
		{"content":"overflow","timeStamp":"999999999999999999:00"},
		{"content":"00:10","timeStamp":"00:10"}
	]}}`)
	chapters, err := ParsePodcastChapters(response)
	if err != nil {
		t.Fatal(err)
	}
	if len(chapters) != 3 {
		t.Fatalf("chapters = %+v", chapters)
	}
	if chapters[0].Start != 35*time.Second || chapters[0].Title != "为什么要给人生写下一则「注释」？" {
		t.Fatalf("first chapter = %+v", chapters[0])
	}
	if chapters[1].Start != 118*time.Second || chapters[1].Title != "一条四星中评，为什么让我记到今天？" {
		t.Fatalf("second chapter = %+v", chapters[1])
	}
	if chapters[2].Start != 3723*time.Second || chapters[2].Title != "长节目章节" {
		t.Fatalf("hour/nested chapter = %+v", chapters[2])
	}
}

func TestPodcastChaptersMissingAndMalformed(t *testing.T) {
	for _, response := range []string{`{"program":{}}`, `{"program":{"programDesc":[]}}`} {
		chapters, err := ParsePodcastChapters([]byte(response))
		if err != nil || len(chapters) != 0 {
			t.Fatalf("missing chapters = %v, %v", chapters, err)
		}
	}
	if _, err := ParsePodcastChapters([]byte(`{`)); err == nil {
		t.Fatal("invalid JSON accepted")
	}
}
