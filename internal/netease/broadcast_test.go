package netease

import "testing"

func TestParseBroadcastChannelPage(t *testing.T) {
	response := []byte(`{
		"code": 200,
		"data": {
			"hasMore": true,
			"total": 843,
			"list": [
				{"id": 477, "name": "A", "score": 1237},
				{"id": 131, "name": "B", "score": 1166}
			]
		}
	}`)
	page := parseBroadcastChannelPage(response)
	if len(page.Channels) != 2 || !page.HasMore || page.Total != 843 {
		t.Fatalf("unexpected page: %+v", page)
	}
	if page.LastID != 131 || page.LastScore != 1166 {
		t.Fatalf("cursor must come from the last item, got id=%d score=%d", page.LastID, page.LastScore)
	}
}

func TestParseCollectedChannelsWrappers(t *testing.T) {
	responses := map[string]string{
		"data list":      `{"data": {"list": [{"id": 1, "name": "A"}]}}`,
		"data records":   `{"data": {"records": [{"id": 2, "name": "B"}]}}`,
		"data array":     `{"data": [{"id": 3, "name": "C"}]}`,
		"resource inner": `{"data": {"list": [{"data": {"id": 4, "name": "D"}}]}}`,
	}
	for name, body := range responses {
		t.Run(name, func(t *testing.T) {
			channels := parseCollectedChannels([]byte(body))
			if len(channels) != 1 {
				t.Fatalf("want 1 channel, got %+v", channels)
			}
		})
	}
}

func TestParseDifmChannelsDeduplicates(t *testing.T) {
	response := []byte(`{
		"code": 200,
		"data": [{
			"source": 0,
			"styles": [
				{"name": "New", "chineseName": "最新电音", "channels": [
					{"id": 10505, "name": "Deep Progressive House", "source": 0},
					{"id": 10504, "name": "Chill EDM", "source": 0}
				]},
				{"name": "Chill", "chineseName": "轻松", "channels": [
					{"id": 10505, "name": "Deep Progressive House", "source": 0}
				]}
			]
		}]
	}`)
	channels := parseDifmChannels(response)
	if len(channels) != 2 {
		t.Fatalf("want 2 deduplicated channels, got %+v", channels)
	}
	if channels[0].StyleName != "New" || channels[0].StyleChineseName != "最新电音" {
		t.Fatalf("style metadata missing: %+v", channels[0])
	}
}

func TestParseVoicelistPage(t *testing.T) {
	response := []byte(`{
		"code": 200,
		"data": {
			"hasMore": true,
			"totalCount": 349,
			"resources": [
				{"resourceType": "voicelist", "type": "voicelist", "baseInfo": {"id": 1, "name": "A"}},
				{"resourceType": "song", "type": "song", "baseInfo": {"id": 2}},
				{"resourceType": "voicelist", "type": "voicelist", "baseInfo": {"id": 3, "name": "C"}}
			]
		}
	}`)
	page := parseVoicelistPage(response)
	if len(page.Items) != 2 || page.Total != 349 || !page.HasMore {
		t.Fatalf("unexpected voicelist page: %+v", page)
	}
	if page.Items[0].ID != 1 || page.Items[1].ID != 3 {
		t.Fatalf("non-voicelist resources must be filtered: %+v", page.Items)
	}
}
