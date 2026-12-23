package track

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/go-musicfox/go-musicfox/internal/audioformat"
	"github.com/go-musicfox/go-musicfox/internal/structs"
	"github.com/go-musicfox/go-musicfox/utils/netease"
)

// PrepareSeekFile blocks until a complete local file is available. The caller
// owns the returned path until release, independently of cache eviction.
func (m *Manager) PrepareSeekFile(ctx context.Context, song structs.Song, rawURL, format string) (path string, release func(), err error) {
	if err := ctx.Err(); err != nil {
		return "", nil, err
	}
	format = audioformat.Normalize(format)
	if !audioformat.IsKnown(format) || format == audioformat.HLS {
		return "", nil, errors.New("unsupported seek file format")
	}

	persist := m.CacheEnabled() && song.Id > 0 && song.RSS == nil && song.DirectURL == ""
	epoch := m.cacher.epoch()
	dir, err := os.MkdirTemp("", "musicfox-seek-*")
	if err != nil {
		return "", nil, err
	}
	cleanup := func() { _ = os.RemoveAll(dir) }
	defer func() {
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		if err != nil {
			cleanup()
			path, release = "", nil
		}
	}()
	path = filepath.Join(dir, "audio."+format)

	if persist {
		cached, ext, cacheErr := m.cacher.GetPath(song.Id, m.quality)
		if cacheErr == nil && ext == format {
			if err := os.Link(cached, path); err == nil {
				return path, cleanup, nil
			}
			// The system temp directory and the cache can be on different volumes.
			if file, openErr := os.Open(cached); openErr == nil {
				defer file.Close()
				if _, err := writeSeekFile(ctx, path, file); err != nil {
					return "", nil, err
				}
				return path, cleanup, nil
			}
		}
	}

	source := PlayableSource{
		Song: song,
		Type: SourceRemote,
		Info: &netease.PlayableInfo{URL: rawURL, MusicType: format, Quality: m.quality},
	}
	if song.RSS != nil || song.DirectURL != "" {
		source.Type = SourceDirect
	}
	stream, err := m.fetcher.FetchStream(ctx, source)
	if err != nil {
		// Fetcher errors may contain a signed URL.
		return "", nil, fmt.Errorf("failed to fetch seek file for song %d", song.Id)
	}
	defer stream.Close()
	size, err := writeSeekFile(ctx, path, stream)
	if err != nil {
		return "", nil, err
	}
	if persist && (m.cacher.maxSize < 0 || size <= m.cacher.maxSize) {
		key := m.cacher.buildKey(song.Id, m.quality, format)
		if err := m.cacher.publish(epoch, key, path, true); err != nil {
			// If hard links are unavailable, cache from disk, never from a second request.
			file, cacheErr := os.Open(path)
			if cacheErr == nil {
				cacheErr = m.cacher.put(epoch, song, m.quality, format, file)
				_ = file.Close()
			}
			if cacheErr != nil {
				slog.Warn("Failed to cache seek file", "songId", song.Id, "error", cacheErr)
			}
		}
	}
	return path, cleanup, nil
}

func writeSeekFile(ctx context.Context, path string, stream io.Reader) (int64, error) {
	file, err := os.Create(path)
	if err != nil {
		return 0, err
	}
	size, copyErr := io.Copy(file, stream)
	closeErr := file.Close()
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if err := errors.Join(copyErr, closeErr); err != nil {
		return 0, err
	}
	if size == 0 {
		return 0, io.ErrUnexpectedEOF
	}
	return size, nil
}
