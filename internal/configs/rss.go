package configs

// RSSConfig holds user-added RSS podcast subscriptions.
type RSSConfig struct {
	Subscriptions []RSSSubscription `koanf:"subscriptions" toml:"subscriptions"`
}

// RSSSubscription is one stored RSS/Atom podcast feed.
type RSSSubscription struct {
	URL          string `koanf:"url" toml:"url"`
	Title        string `koanf:"title" toml:"title"`
	Description  string `koanf:"description" toml:"description"`
	Link         string `koanf:"link" toml:"link"`
	Image        string `koanf:"image" toml:"image"`
	ETag         string `koanf:"etag" toml:"etag"`
	LastModified string `koanf:"lastModified" toml:"lastModified"`
	EpisodeCount int    `koanf:"episodeCount" toml:"episodeCount"`
	LastRefresh  string `koanf:"lastRefresh" toml:"lastRefresh"`
}
