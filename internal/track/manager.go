// Package track resolves, caches and downloads playable audio sources.
package track

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"

	"github.com/go-musicfox/netease-music/service"
	"golang.org/x/sync/errgroup"
	"golang.org/x/sync/singleflight"

	"github.com/go-musicfox/go-musicfox/internal/audioformat"
	"github.com/go-musicfox/go-musicfox/internal/composer"
	"github.com/go-musicfox/go-musicfox/internal/rss"
	"github.com/go-musicfox/go-musicfox/internal/structs"
	"github.com/go-musicfox/go-musicfox/utils/app"
	"github.com/go-musicfox/go-musicfox/utils/filex"
	"github.com/go-musicfox/go-musicfox/utils/netease"
)

// supportedFileExtensions 本地下载目录中会尝试解析的扩展名。
// 与 utils/filex.SniffAudioFormat 的识别范围保持一致：下载时若内容嗅探结果
// 与声明不同，文件会以嗅探出的后缀落盘，这里必须能重新解析到该文件。
var supportedFileExtensions = []string{"mp3", "flac", "ogg", "wav"}

type persistJob struct {
	ctx           context.Context
	stream        io.ReadCloser
	finalFilePath string
	source        PlayableSource
	isFromCache   bool
	cacheEpoch    uint64
}

// Manager 是 songmanager 包的统一入口和协调器。
// 它为上层应用提供了简单、健壮且并发安全的接口。
type Manager struct {
	cacher      *Cacher
	fetcher     Fetcher
	tagger      Tagger
	nameGen     *composer.FileNameGenerator
	downloadDir string
	lyricDir    string
	quality     service.SongQualityLevel
	sfGroup     singleflight.Group
	cloudUserID atomic.Int64
	rssClient   *rss.Client
}

// ManagerOption 是用于配置 Manager 的函数类型。
type ManagerOption func(*Manager)

// NewManager 创建一个新的 Manager 实例。
func NewManager(opts ...ManagerOption) *Manager {
	m := &Manager{
		quality: service.Standard, // 默认音质
	}

	for _, opt := range opts {
		opt(m)
	}

	if m.downloadDir == "" {
		m.downloadDir = app.DownloadDir()
	}
	if m.lyricDir == "" {
		m.lyricDir = app.DownloadLyricDir()
	}

	if m.cacher == nil {
		m.cacher = NewCacher(0) // 禁用
	}
	if m.fetcher == nil {
		m.fetcher = NewFetcher(WithFetcherSongQuality(m.quality))
	}
	if m.tagger == nil {
		m.tagger = NewTagger()
	}
	if m.nameGen == nil {
		m.nameGen = composer.NewFileNameGenerator()
	}
	if m.rssClient == nil {
		m.rssClient = rss.NewClient()
	}

	return m
}

// WithRSSClient supplies the shared RSS feed client used to resolve episodes.
func WithRSSClient(client *rss.Client) ManagerOption {
	return func(m *Manager) {
		m.rssClient = client
	}
}

// WithCacheLimit 是一个配置选项，用于设置缓存大小(MB)。
func WithCacheLimit(sizeMB int64) ManagerOption {
	return func(m *Manager) {
		if m.cacher == nil {
			m.cacher = NewCacher(sizeMB)
		}
	}
}

// WithSongQuality 是一个配置选项，用于设置期望的歌曲音质。
func WithSongQuality(quality service.SongQualityLevel) ManagerOption {
	return func(m *Manager) {
		m.quality = quality
	}
}

// WithCacher 是一个配置选项，用于提供一个自定义的 Cacher 实例。
// 这在测试时非常有用，可以注入一个 mock cacher。
func WithCacher(cacher *Cacher) ManagerOption {
	return func(m *Manager) {
		m.cacher = cacher
	}
}

// WithFetcher 是一个配置选项，用于提供一个自定义的 Fetcher 实例。
func WithFetcher(fetcher Fetcher) ManagerOption {
	return func(m *Manager) {
		m.fetcher = fetcher
	}
}

// WithTagger 是一个配置选项，用于提供一个自定义的 Tagger 实例。
func WithTagger(tagger Tagger) ManagerOption {
	return func(m *Manager) {
		m.tagger = tagger
	}
}

// WithNameGenerator 是一个配置选项，用于提供一个自定义的文件名生成器。
func WithNameGenerator(nameGen *composer.FileNameGenerator) ManagerOption {
	return func(m *Manager) {
		m.nameGen = nameGen
	}
}

// WithDownloadDir 是一个配置选项，用于设置歌曲下载目录。
func WithDownloadDir(dir string) ManagerOption {
	return func(m *Manager) {
		m.downloadDir = dir
	}
}

// WithDownloadLyricDir 是一个配置选项，用于设置歌词下载目录。
func WithDownloadLyricDir(dir string) ManagerOption {
	return func(m *Manager) {
		m.lyricDir = dir
	}
}

// ResolvePlayableSource 是 Manager 最核心的公共方法。
// 它解析一首歌的最佳可播放源，查找顺序: 已下载文件 -> 缓存文件 -> 远程网络。
func (m *Manager) ResolvePlayableSource(ctx context.Context, song structs.Song) (PlayableSource, error) {
	source, err := m.ResolveSongSource(ctx, song)
	if err != nil {
		return PlayableSource{}, err
	}
	m.CacheInBackground(ctx, source)
	return source, nil
}

// CacheEnabled reports whether songs can be cached across playbacks.
func (m *Manager) CacheEnabled() bool {
	return !m.cacher.IsDisabled()
}

// CacheInBackground schedules caching for a resolved remote song.
func (m *Manager) CacheInBackground(ctx context.Context, source PlayableSource) {
	if source.Type == SourceRemote && m.CacheEnabled() {
		go m.backgroundCache(ctx, source, m.cacher.epoch())
	}
}

// DownloadSong 下载一首歌并返回其本地路径。
func (m *Manager) DownloadSong(ctx context.Context, song structs.Song) (string, error) {
	if song.Id == 0 {
		return "", fmt.Errorf("song does not exist, id = 0")
	}
	key := fmt.Sprintf("song-download-%d", song.Id)
	result, err, _ := m.sfGroup.Do(key, func() (any, error) {
		source, err := m.ResolveSongSource(ctx, song)
		if err != nil {
			return "", err
		}

		switch source.Type {
		case SourceDownloaded:
			return source.Path, os.ErrExist
		case SourceCached:
			slog.Debug("Persisting song from cache to downloads", "songId", song.Id)
			return m.persistCachedSource(ctx, source)
		case SourceRemote, SourceDirect:
			slog.Debug("Persisting song from remote to downloads", "songId", song.Id)
			return m.persistRemoteSource(ctx, source)
		}
		return "", fmt.Errorf("unknown source type encountered for song %d", song.Id)
	})

	if err != nil && !errors.Is(err, os.ErrExist) {
		return "", err
	}
	return result.(string), err
}

// DownloadLyric 下载一首歌的歌词并返回其本地路径。
func (m *Manager) DownloadLyric(ctx context.Context, song structs.Song) (string, error) {
	if song.Id == 0 {
		return "", errors.New("song does not exist, id = 0")
	}
	key := fmt.Sprintf("lyric-download-%d-%d", song.Id, song.DjRadioEpisodeId)
	result, err, _ := m.sfGroup.Do(key, func() (any, error) {
		fileName, err := m.nameGen.Lyric(song, "lrc")
		if err != nil {
			return "", err
		}
		filePath := filepath.Join(m.lyricDir, fileName)

		if _, err := os.Stat(filePath); err == nil {
			return filePath, os.ErrExist
		}

		lrc, err := m.GetLyric(ctx, song)
		if err != nil {
			return "", err
		}

		if err := m.ensureDirExists(m.lyricDir); err != nil {
			return "", err
		}
		if err = os.WriteFile(filePath, []byte(lrc.Original), 0644); err != nil {
			return "", err
		}
		return filePath, nil
	})

	if err != nil && !errors.Is(err, os.ErrExist) {
		return "", err
	}
	return result.(string), err
}

// GetLyric 获取一首歌的歌词。
func (m *Manager) GetLyric(ctx context.Context, song structs.Song) (structs.LRCData, error) {
	if err := ctx.Err(); err != nil {
		return structs.LRCData{}, err
	}
	if song.RSS != nil {
		return structs.LRCData{}, errors.New("RSS episodes do not provide lyrics")
	}
	cloudUserID := m.cloudUserID.Load()
	preferCloudLyric := shouldPreferCloudLyric(song)
	key := fmt.Sprintf("lyric-fetch-%d-%d-%d-%t", cloudUserID, song.Id, song.DjRadioEpisodeId, preferCloudLyric)
	// The shared request must outlive any one waiter. The SDK does not support
	// transport cancellation; callers can independently stop waiting below.
	fetchCtx := context.WithoutCancel(ctx)
	resultCh := m.sfGroup.DoChan(key, func() (any, error) {
		if song.DjRadioEpisodeId != 0 {
			return m.fetcher.FetchPodcastLyric(fetchCtx, song.DjRadioEpisodeId)
		}
		if preferCloudLyric && cloudUserID != 0 {
			data, cloudErr := m.fetcher.FetchCloudLyric(fetchCtx, cloudUserID, song.Id)
			if cloudErr == nil && data.Original != "" {
				return data, nil
			}
			if cloudErr != nil {
				slog.Debug("Failed to fetch embedded cloud lyric, falling back to regular lyric",
					"songId", song.Id, "error", cloudErr)
			} else {
				slog.Debug("Cloud lyric response empty, falling back to regular lyric",
					"songId", song.Id)
			}
		}
		return m.fetcher.FetchLyric(fetchCtx, song.Id)
	})

	select {
	case <-ctx.Done():
		return structs.LRCData{}, ctx.Err()
	case result := <-resultCh:
		if err := ctx.Err(); err != nil {
			return structs.LRCData{}, err
		}
		if result.Err != nil {
			return structs.LRCData{}, result.Err
		}
		return result.Val.(structs.LRCData), nil
	}
}

func shouldPreferCloudLyric(song structs.Song) bool {
	if song.RSS != nil {
		return false
	}
	if song.UnMatched {
		return true
	}
	if song.DjRadioEpisodeId != 0 || song.Album.Id != 0 || len(song.Artists) == 0 {
		return false
	}
	for _, artist := range song.Artists {
		if artist.Id != 0 {
			return false
		}
	}
	// Older playlist snapshots may lack UnMatched but retain zero-ID cloud metadata.
	return true
}

// SetCloudUserID updates the account used to fetch cloud disk lyrics.
func (m *Manager) SetCloudUserID(userID int64) {
	m.cloudUserID.Store(userID)
}

func (m *Manager) ClearCache() error {
	slog.Info("Clearing all song cache...")
	return m.cacher.Clear()
}

// ResolveSongSource checks downloads, cache, then the network without starting a cache job.
func (m *Manager) ResolveSongSource(ctx context.Context, song structs.Song) (PlayableSource, error) {
	key := fmt.Sprintf("song-resolve-%d", song.Id)
	result, err, _ := m.sfGroup.Do(key, func() (any, error) {
		// 检查下载目录。RSS 单集可能使用 beep 不支持的扩展名，按其声明格式查找。
		extensions := supportedFileExtensions
		if song.RSS != nil {
			if format := audioformat.Normalize(song.RSS.Format); audioformat.IsKnown(format) && format != audioformat.HLS {
				extensions = []string{format}
			}
		}
		for _, ext := range extensions {
			fileName, err := m.nameGen.Song(song, ext)
			if err != nil {
				slog.Warn("Failed to generate potential filename", "songId", song.Id, "ext", ext, "error", err)
				continue
			}
			finalFilePath := filepath.Join(m.downloadDir, fileName)
			if _, err := os.Stat(finalFilePath); err == nil {
				slog.Debug("Resolved source: Downloaded", "songId", song.Id)
				return PlayableSource{
					Song: song,
					Type: SourceDownloaded,
					Path: finalFilePath,
					Info: &netease.PlayableInfo{
						URL:       "file://" + finalFilePath,
						MusicType: ext,
					},
				}, nil
			}
		}

		// 检查缓存
		if m.CacheEnabled() {
			cachePath, fileType, cacheErr := m.cacher.GetPath(song.Id, m.quality)
			if cacheErr == nil {
				slog.Debug("Resolved source: Cached", "songId", song.Id)
				return PlayableSource{
					Song: song,
					Type: SourceCached,
					Path: cachePath,
					Info: &netease.PlayableInfo{
						URL:       "file://" + cachePath,
						MusicType: fileType,
					},
				}, nil
			}
			if !errors.Is(cacheErr, os.ErrNotExist) {
				slog.Error("Cache system error during source resolution", "songId", song.Id, "error", cacheErr)
				return nil, cacheErr
			}
		}

		// 自定义 RSS/Atom 单集：只持久化 feed 与 GUID，播放时重新解析
		// enclosure，避免使用快照中已经过期的签名地址。
		if song.RSS != nil {
			info, err := m.resolveRSSInfo(ctx, song)
			if err != nil {
				return nil, err
			}
			slog.Debug("Resolved source: RSS", "songId", song.Id, "feed", song.RSS.FeedURL, "format", info.MusicType)
			return PlayableSource{
				Song: song,
				Type: SourceDirect,
				Info: info,
			}, nil
		}

		// 使用歌曲自带的直链（直播流、音乐电台），不请求歌曲 URL 接口
		if song.DirectURL != "" {
			slog.Debug("Resolved source: Direct", "songId", song.Id)
			return PlayableSource{
				Song: song,
				Type: SourceDirect,
				Info: &netease.PlayableInfo{
					URL:       song.DirectURL,
					MusicType: directMusicType(song.DirectURL),
				},
			}, nil
		}

		// 从网络获取
		slog.Debug("Local sources miss, resolving from network...", "songId", song.Id)
		info, err := m.fetcher.FetchPlayableInfo(ctx, song.Id)
		if err != nil {
			return nil, fmt.Errorf("failed to fetch playable info: %w", err)
		}
		slog.Debug("Resolved source: Remote", "songId", song.Id)
		return PlayableSource{
			Song: song,
			Type: SourceRemote,
			Info: info,
		}, nil
	})

	if err != nil {
		return PlayableSource{}, err
	}
	return result.(PlayableSource), nil
}

func (m *Manager) resolveRSSInfo(ctx context.Context, song structs.Song) (*netease.PlayableInfo, error) {
	if m.rssClient == nil {
		return nil, errors.New("RSS client is not configured")
	}
	feed, err := m.rssClient.Fetch(ctx, song.RSS.FeedURL, rss.FetchOptions{})
	if err != nil {
		return nil, fmt.Errorf("failed to load RSS feed: %w", err)
	}
	episode, ok := feed.Episode(song.RSS.GUID)
	if !ok {
		// Feeds are append-only in practice, but a stale cache could miss a
		// newly added GUID. Force one refresh before failing.
		feed, err = m.rssClient.Fetch(ctx, song.RSS.FeedURL, rss.FetchOptions{Force: true})
		if err != nil {
			return nil, fmt.Errorf("failed to refresh RSS feed: %w", err)
		}
		episode, ok = feed.Episode(song.RSS.GUID)
	}
	if !ok {
		return nil, fmt.Errorf("RSS episode %q not found in %s", song.RSS.GUID, song.RSS.FeedURL)
	}
	return &netease.PlayableInfo{
		URL:       episode.EnclosureURL,
		MusicType: episode.Format(),
	}, nil
}

func directMusicType(rawURL string) string {
	if format := audioformat.Detect(rawURL, ""); format != audioformat.Unknown {
		return format
	}
	return "mp3"
}

func (m *Manager) backgroundCache(ctx context.Context, source PlayableSource, epoch uint64) {
	cacheKey := fmt.Sprintf("song-cache-%d-%d", source.Id, epoch)
	_, _, _ = m.sfGroup.Do(cacheKey, func() (any, error) {
		slog.Debug("Starting background caching...", "songId", source.Id)
		stream, err := m.fetcher.FetchStream(ctx, source)
		if err != nil {
			slog.Error("Background cache: fetch stream failed", "songId", source.Id)
			return nil, err
		}
		defer func() { _ = stream.Close() }()

		err = m.cacher.put(epoch, source.Song, m.quality, source.Info.MusicType, stream)
		if err != nil {
			slog.Error("Background cache: put failed", "songId", source.Id, "error", err)
		} else {
			slog.Debug("Background caching succeeded", "songId", source.Id)
		}
		return nil, err
	})
}

func (m *Manager) persistCachedSource(ctx context.Context, source PlayableSource) (string, error) {
	if err := m.ensureDirExists(m.downloadDir); err != nil {
		return "", err
	}
	fileName, _ := m.nameGen.Song(source.Song, source.Info.MusicType)
	finalFilePath := filepath.Join(m.downloadDir, fileName)

	stream, _, err := m.cacher.Get(source.Id, m.quality)
	if err != nil {
		return "", err
	}

	job := persistJob{
		ctx:           ctx,
		stream:        stream,
		finalFilePath: finalFilePath,
		source:        source,
		isFromCache:   true,
	}
	finalFilePath, err = m.persistStream(job)
	if err != nil {
		return "", err
	}
	if err := m.tagger.SetSongTag(finalFilePath, source.Song); err != nil {
		slog.Warn("Song persisted from cache, but failed to set metadata.", "file", finalFilePath, "error", err)
	}
	return finalFilePath, nil
}

func (m *Manager) persistRemoteSource(ctx context.Context, source PlayableSource) (string, error) {
	if err := m.ensureDirExists(m.downloadDir); err != nil {
		return "", err
	}
	epoch := m.cacher.epoch()
	stream, err := m.fetcher.FetchStream(ctx, source)
	if err != nil {
		return "", err
	}

	fileName, _ := m.nameGen.Song(source.Song, source.Info.MusicType)
	filePath := filepath.Join(m.downloadDir, fileName)

	job := persistJob{
		ctx:           ctx,
		stream:        stream,
		finalFilePath: filePath,
		source:        source,
		isFromCache:   false,
		cacheEpoch:    epoch,
	}
	finalFilePath, err := m.persistStream(job)
	if err != nil {
		return "", err
	}
	if err := m.tagger.SetSongTag(finalFilePath, source.Song); err != nil {
		slog.Warn("Song downloaded, but failed to set metadata.", "file", finalFilePath, "error", err)
	}
	return finalFilePath, nil
}

func (m *Manager) persistStream(job persistJob) (string, error) {
	defer func() { _ = job.stream.Close() }()

	tempFile, err := os.CreateTemp(filepath.Dir(job.finalFilePath), "download-*.tmp")
	if err != nil {
		return "", fmt.Errorf("failed to create temp file: %w", err)
	}
	defer func() { _ = os.Remove(tempFile.Name()) }()

	var (
		writer     io.Writer = tempFile
		eg         errgroup.Group
		pipeWriter *io.PipeWriter
	)

	if !job.isFromCache && m.CacheEnabled() {
		var pipeReader *io.PipeReader
		pipeReader, pipeWriter = io.Pipe()

		eg.Go(func() error {
			defer func() { _ = pipeReader.Close() }()
			return m.cacher.put(job.cacheEpoch, job.source.Song, m.quality, job.source.Info.MusicType, pipeReader)
		})

		writer = io.MultiWriter(tempFile, pipeWriter)
	}

	_, copyErr := io.Copy(writer, job.stream)

	if pipeWriter != nil {
		if copyErr != nil {
			_ = pipeWriter.CloseWithError(copyErr)
		} else {
			_ = pipeWriter.Close()
		}
	}

	waitErr := eg.Wait()
	closeErr := tempFile.Close()

	if finalErr := errors.Join(copyErr, waitErr, closeErr); finalErr != nil {
		return "", finalErr
	}

	// 与播放路径一致：按内容嗅探真实音频格式，检测结果决定下载文件后缀
	// （如云盘 FLAC 内容被 API 声明为 mp3）。嗅探失败时维持原声明后缀。
	finalFilePath := job.finalFilePath
	if detected, sniffed := sniffDownloadFormat(tempFile.Name()); sniffed && detected != strings.TrimPrefix(filepath.Ext(finalFilePath), ".") {
		if fileName, nameErr := m.nameGen.Song(job.source.Song, detected); nameErr == nil {
			finalFilePath = filepath.Join(m.downloadDir, fileName)
		}
	}

	if err := os.Rename(tempFile.Name(), finalFilePath); err != nil {
		return "", err
	}
	return finalFilePath, nil
}

// sniffDownloadFormat 读取文件头部嗅探音频格式，返回对应的小写扩展名。
func sniffDownloadFormat(path string) (string, bool) {
	f, err := os.Open(path)
	if err != nil {
		return "", false
	}
	defer func() { _ = f.Close() }()
	return filex.SniffAudioFormat(f)
}

func (m *Manager) ensureDirExists(dir string) error {
	if _, err := os.Stat(dir); os.IsNotExist(err) {
		return os.MkdirAll(dir, os.ModePerm)
	}
	return nil
}
