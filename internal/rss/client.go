package rss

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/go-musicfox/go-musicfox/internal/types"
)

const (
	maxFeedSize = 32 << 20
	feedTimeout = 30 * time.Second
)

// FetchOptions controls conditional and cached feed requests.
type FetchOptions struct {
	ETag         string
	LastModified string
	Force        bool
}

type cacheEntry struct {
	feed      Feed
	fetchedAt time.Time
}

// Client fetches feeds with a short in-memory cache.
type Client struct {
	HTTP     *http.Client
	CacheTTL time.Duration

	mu    sync.Mutex
	cache map[string]cacheEntry
}

// NewClient returns a client suitable for podcast feeds.
func NewClient() *Client {
	return &Client{
		HTTP:     &http.Client{Timeout: feedTimeout},
		CacheTTL: 10 * time.Minute,
		cache:    make(map[string]cacheEntry),
	}
}

// Fetch downloads and parses a feed. A cached feed is returned when fresh,
// unless Force is set. Conditional headers let a forced refresh receive 304.
func (c *Client) Fetch(ctx context.Context, rawURL string, opts FetchOptions) (Feed, error) {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return Feed{}, fmt.Errorf("invalid RSS URL %q", rawURL)
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return Feed{}, fmt.Errorf("invalid RSS URL %q", rawURL)
	}

	cached, hasCached := c.cached(rawURL)
	if !opts.Force && hasCached && time.Since(cached.fetchedAt) < c.CacheTTL {
		return cached.feed, nil
	}
	if !hasCached {
		// A stored ETag/Last-Modified can outlive the process-local cache.
		// Without a cached copy a 304 would be unusable, so fetch fully.
		opts.ETag = ""
		opts.LastModified = ""
	} else {
		if opts.ETag == "" {
			opts.ETag = cached.feed.ETag
		}
		if opts.LastModified == "" {
			opts.LastModified = cached.feed.LastModified
		}
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return Feed{}, err
	}
	req.Header.Set("User-Agent", types.AppName+"/"+types.AppVersion)
	req.Header.Set("Accept", "application/rss+xml, application/atom+xml, application/xml, text/xml;q=0.9, */*;q=0.8")
	if opts.ETag != "" {
		req.Header.Set("If-None-Match", opts.ETag)
	}
	if opts.LastModified != "" {
		req.Header.Set("If-Modified-Since", opts.LastModified)
	}

	client := c.HTTP
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return Feed{}, err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode == http.StatusNotModified {
		if !hasCached {
			return Feed{}, fmt.Errorf("feed returned 304 without a cached copy")
		}
		cached.feed.FetchedAt = time.Now()
		c.store(rawURL, cached.feed)
		return cached.feed, nil
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return Feed{}, fmt.Errorf("feed request failed: %s", resp.Status)
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, maxFeedSize+1))
	if err != nil {
		return Feed{}, err
	}
	if len(data) > maxFeedSize {
		return Feed{}, fmt.Errorf("feed exceeds %d bytes", maxFeedSize)
	}
	feedURL := rawURL
	if resp.Request != nil && resp.Request.URL != nil {
		feedURL = resp.Request.URL.String()
	}
	feed, err := Parse(data, feedURL)
	if err != nil {
		return Feed{}, err
	}
	feed.URL = feedURL
	feed.ETag = resp.Header.Get("ETag")
	feed.LastModified = resp.Header.Get("Last-Modified")
	feed.FetchedAt = time.Now()
	c.store(rawURL, feed)
	return feed, nil
}

func (c *Client) cached(rawURL string) (cacheEntry, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.cache[rawURL]
	return entry, ok
}

func (c *Client) store(rawURL string, feed Feed) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cache == nil {
		c.cache = make(map[string]cacheEntry)
	}
	if len(c.cache) >= 32 {
		var oldestKey string
		var oldest time.Time
		for key, entry := range c.cache {
			if oldestKey == "" || entry.fetchedAt.Before(oldest) {
				oldestKey, oldest = key, entry.fetchedAt
			}
		}
		delete(c.cache, oldestKey)
	}
	c.cache[rawURL] = cacheEntry{feed: feed, fetchedAt: feed.FetchedAt}
}
