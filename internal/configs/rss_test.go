package configs

import (
	"os"
	"path/filepath"
	"testing"

	toml "github.com/pelletier/go-toml/v2"
)

func TestSetTOMLValueStoresRSSSubscriptions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte("[rss]\nsubscriptions = []\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	items := []RSSSubscription{{
		URL:          "https://example.com/feed.xml",
		Title:        "Example",
		EpisodeCount: 3,
		LastRefresh:  "2026-12-12T10:00:00Z",
	}}
	if err := SetTOMLValue(path, []string{"rss", "subscriptions"}, items); err != nil {
		t.Fatalf("SetTOMLValue() error = %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var decoded struct {
		RSS RSSConfig `toml:"rss"`
	}
	if err := toml.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("decode stored TOML: %v\n%s", err, data)
	}
	if len(decoded.RSS.Subscriptions) != 1 || decoded.RSS.Subscriptions[0].URL != items[0].URL || decoded.RSS.Subscriptions[0].EpisodeCount != 3 {
		t.Fatalf("unexpected subscriptions: %+v\n%s", decoded.RSS.Subscriptions, data)
	}
}

func TestNewConfigFromTomlFileReadsRSSSubscriptions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	content := `[rss]
subscriptions = [{ url = "https://example.com/feed.xml", title = "Example", episodeCount = 2 }]
`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := NewConfigFromTomlFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.RSS.Subscriptions) != 1 || cfg.RSS.Subscriptions[0].Title != "Example" || cfg.RSS.Subscriptions[0].EpisodeCount != 2 {
		t.Fatalf("unexpected config subscriptions: %+v", cfg.RSS.Subscriptions)
	}
}
