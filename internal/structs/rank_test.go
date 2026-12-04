package structs

import (
	"encoding/json"
	"testing"
)

func TestNewRankFromJson(t *testing.T) {
	for _, tt := range []struct {
		name string
		body string
		want Rank
	}{
		{"legacy", `{"id":19723756,"name":"Rising","updateFrequency":"daily"}`, Rank{Id: 19723756, Name: "Rising", Frequency: "daily"}},
		{"v2", `{"id":1,"name":"New","updateFrequency":"weekly","coverUrl":"https://example.com/new","targetType":"PLAYLIST"}`, Rank{Id: 1, Name: "New", Frequency: "weekly"}},
		{"playlist", `{"id":2,"name":"Detail","coverImgUrl":"https://example.com/old"}`, Rank{Id: 2, Name: "Detail"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := NewRankFromJson([]byte(tt.body))
			if err != nil || got != tt.want {
				t.Fatalf("NewRankFromJson() = %+v, %v; want %+v", got, err, tt.want)
			}
			encoded, err := json.Marshal(got)
			if err != nil {
				t.Fatal(err)
			}
			var legacy struct {
				Id        int64  `json:"id"`
				Name      string `json:"name"`
				Frequency string `json:"updateFrequency"`
			}
			if err := json.Unmarshal(encoded, &legacy); err != nil || legacy.Id != tt.want.Id || legacy.Name != tt.want.Name || legacy.Frequency != tt.want.Frequency {
				t.Fatalf("legacy JSON contract lost: %s, %v", encoded, err)
			}
		})
	}
}

func TestNewRankFromJsonRejectsMalformedFields(t *testing.T) {
	for _, body := range []string{"", "{", `{"id":"bad"}`, `{"name":1}`} {
		if _, err := NewRankFromJson([]byte(body)); err == nil {
			t.Errorf("NewRankFromJson(%q) accepted malformed data", body)
		}
	}
}
