//go:build darwin

package player

import (
	"context"
	"log/slog"
	"net/url"

	"github.com/go-musicfox/go-musicfox/internal/audioformat"
	"github.com/go-musicfox/go-musicfox/internal/macdriver/avcore"
	"github.com/go-musicfox/go-musicfox/internal/macdriver/core"
	"github.com/go-musicfox/go-musicfox/internal/types"
)

// One stream belongs to one playback attempt, even when the same URL is replayed.
// All fields are guarded by the player lock. A completed download alone never
// replaces the playing item.
type osxStream struct {
	cancel  context.CancelFunc
	release func()
	path    string
	ready   bool
	precise bool
}

func isLiveStream(m URLMusic) bool {
	return m.DirectURL != "" && m.Duration == 0
}

// UsesSeekCache keeps the regular background cacher from fetching a second copy.
func (p *osxPlayer) UsesSeekCache(format SongType) bool {
	return format == Flac || format == Mp3
}

func (p *osxPlayer) releaseStreamLocked() {
	s := p.stream
	if s == nil {
		return
	}
	p.stream = nil
	if s.cancel != nil {
		s.cancel()
	}
	if s.release != nil {
		s.release()
	}
}

func (p *osxPlayer) audioConsumerLocked() func(float64, []float32, []float32) {
	if p.spectrum == nil {
		return nil
	}
	return p.spectrum.NewConsumer()
}

// Calls that may load track metadata run outside the player lock.
func osxItem(raw string, precise bool, consume func(float64, []float32, []float32)) avcore.AVPlayerItem {
	str := core.String(raw)
	source := core.NSURL_URLWithString(str)
	str.Release()
	var item avcore.AVPlayerItem
	if precise {
		item = avcore.AVPlayerItemWithPreciseTiming(source)
	} else {
		item = avcore.AVPlayerItem_playerItemWithURL(source)
	}
	if consume != nil {
		tap, err := avcore.NewAudioTap(consume)
		if err != nil {
			slog.Warn("failed to create audio spectrum tap", "error", err)
		} else if !item.AttachAudioTap(tap) {
			tap.Close()
			slog.Warn("failed to attach audio spectrum tap")
		}
	}
	return item
}

// With caching disabled, only the first seek starts a temporary FLAC download.
// With caching enabled, a seek reuses the download started after playback began.
func (p *osxPlayer) startSeekCacheLocked() {
	s := p.stream
	if s.ready || s.cancel != nil {
		return
	}
	music := p.curMusic
	if music.Type == Mp3 && (!p.tracks.CacheEnabled() || music.Id <= 0 || music.DirectURL != "") {
		s.ready = true // No persistent MP3 cache: request precise timing on demand.
		return
	}
	p.downloadStreamLocked(nil)
}

func (p *osxPlayer) waitingForSeekLocked() bool {
	return p.stream != nil && !p.stream.precise && p.hasPendingSeek && p.timer != nil
}

func (p *osxPlayer) beginStreamSeekLocked() {
	p.startup = nil // Waiting for the download is not an AVPlayer startup timeout.
	p.player.Pause()
	if p.state == types.Playing {
		p.timer.Pause()
		p.setState(types.Buffering)
	}
	p.startSeekCacheLocked()
	if p.stream.ready {
		p.replaceForSeekLocked(p.stream)
	}
}

// Some endpoints serve a normal GET but reject the native player's byte ranges.
// Use one complete file for both startup and subsequent precise seeks.
func (p *osxPlayer) startLocalRecoveryLocked(failed *osxStartup) {
	p.player.Pause()
	p.timer = nil
	recovery := &osxStartup{retried: true, done: failed.done, downloading: true}
	p.startup = recovery
	p.downloadStreamLocked(recovery)
}

func (p *osxPlayer) downloadStreamLocked(recovery *osxStartup) {
	s, music := p.stream, p.curMusic
	format := audioformat.FLAC
	if music.Type == Mp3 {
		format = audioformat.MP3
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	if recovery != nil && recovery.done != nil {
		go func() {
			select {
			case <-recovery.done:
				cancel()
			case <-ctx.Done():
			}
		}()
	}
	go func() {
		defer cancel()
		path, release, err := p.tracks.PrepareSeekFile(ctx, music.Song, music.URL, format)
		p.l.Lock()
		if p.stream != s {
			p.l.Unlock()
			if release != nil {
				release()
			}
			return
		}
		s.path, s.release, s.ready = path, release, true
		if recovery != nil {
			if err != nil || recovery.roomEnded() {
				if !recovery.roomEnded() {
					slog.Warn("AVPlayer local recovery failed", "song_id", music.Id)
				}
				p.interruptLocked()
				p.l.Unlock()
				return
			}
			s.precise, recovery.downloading = true, false
			p.installItemLocked(recovery, s.source(music.URL), true)
			return
		}
		if err != nil {
			slog.Warn("seek cache unavailable; using precise remote seek", "song_id", music.Id)
		}
		if p.hasPendingSeek {
			p.replaceForSeekLocked(s)
		}
		p.l.Unlock()
	}()
}

func (s *osxStream) source(remote string) string {
	if s.path == "" {
		return remote
	}
	return (&url.URL{Scheme: "file", Path: s.path}).String()
}

func (p *osxPlayer) replaceForSeekLocked(s *osxStream) {
	raw := s.source(p.curMusic.URL)
	consume := p.audioConsumerLocked()
	go core.Autorelease(func() {
		item := osxItem(raw, true, consume)
		p.l.Lock()
		defer p.l.Unlock()
		if p.stream != s {
			return
		}
		p.player.ReplaceCurrentItemWithPlayerItem(item)
		// Keep the new item paused until the pending seek has been submitted;
		// otherwise the beginning of the track can leak through on replacement.
		p.seekWhenReadyLocked()
	})
}
