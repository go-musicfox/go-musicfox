package ui

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/go-musicfox/go-musicfox/internal/configs"
	"github.com/go-musicfox/go-musicfox/internal/loudness"
	"github.com/go-musicfox/go-musicfox/internal/player"
	"github.com/go-musicfox/go-musicfox/internal/structs"
	"github.com/go-musicfox/go-musicfox/internal/track"
	"github.com/go-musicfox/go-musicfox/utils/errorx"
)

const loudnessPrepTimeout = 45 * time.Second

type preparedLoudness struct {
	fromID      int64
	songID      int64
	localPath   string
	musicType   string
	measurement loudness.Measurement
	release     func()
}

func (pr *preparedLoudness) close() {
	if pr == nil || pr.release == nil {
		return
	}
	release := pr.release
	pr.release = nil
	release()
}

func localFileURL(path string) string {
	return "file://" + path
}

func isLiveSong(song structs.Song) bool {
	return song.DirectURL != "" && song.Duration == 0
}

func (p *Player) getLoudnessCache() *loudness.Cache {
	p.loudnessMu.Lock()
	defer p.loudnessMu.Unlock()
	if p.loudnessCache == nil {
		p.loudnessCache = loudness.NewCache(0)
	}
	return p.loudnessCache
}

// maybePreloadNextTrack coordinates next-track preloading on the playback tick.
// When loudness normalization is disabled it delegates directly to the existing
// gapless preload path. When enabled, it caches the next track ahead of time,
// analyzes its integrated EBU R128 loudness, and optionally feeds the local
// normalized track into the gapless player.
func (p *Player) maybePreloadNextTrack(position time.Duration) {
	if !configs.AppConfig.Player.LoudnessNormalizeEnabled() {
		p.maybePreloadGapless(position)
		return
	}
	p.maybePreloadLoudness(position)
}

func (p *Player) maybePreloadLoudness(position time.Duration) {
	cur := p.CurMusic()
	if cur.Id == 0 || cur.Duration <= 0 {
		return
	}

	preloadSeconds := configs.AppConfig.Player.EffectiveLoudnessPreloadSeconds()
	if configs.AppConfig.Player.GaplessEnabled() {
		if gs := configs.AppConfig.Player.EffectiveGaplessPreloadSeconds(); gs > preloadSeconds {
			preloadSeconds = gs
		}
	}
	if cur.Duration-position > time.Duration(preloadSeconds)*time.Second {
		return
	}

	// Fast hot-path guard identical to maybePreloadGapless: avoid touching the
	// playlist once a preload is in flight or has already been tried for cur.
	p.loudnessMu.Lock()
	if p.loudnessLoading || p.loudnessTriedFor == cur.Id {
		p.loudnessMu.Unlock()
		return
	}
	p.loudnessMu.Unlock()

	next, ok := p.peekGaplessSong()
	if !ok || next.Id == 0 {
		return
	}

	p.loudnessMu.Lock()
	if p.loudnessLoading || p.loudnessTriedFor == cur.Id ||
		(p.loudnessPrepared != nil && p.loudnessPrepared.fromID == cur.Id && p.loudnessPrepared.songID == next.Id) {
		p.loudnessMu.Unlock()
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), loudnessPrepTimeout)
	if p.loudnessCancel != nil {
		p.loudnessCancel()
	}
	p.loudnessCancel = cancel
	p.loudnessLoading = true
	p.loudnessTriedFor = cur.Id
	p.loudnessMu.Unlock()

	fromID := cur.Id
	errorx.Go(func() {
		defer cancel()
		prep, fallbackURL, fallbackType, err := p.prepareNextTrackLoudness(ctx, next)

		p.loudnessMu.Lock()
		p.loudnessLoading = false
		if err != nil || ctx.Err() != nil || p.CurMusic().Id != fromID {
			p.loudnessMu.Unlock()
			prep.close()
			if err != nil && !errors.Is(err, context.Canceled) {
				slog.Warn("loudness preload failed", "song_id", next.Id, "error", err)
			}
			// If normalization was skipped (e.g., unsupported format) while
			// gapless is enabled, still preload the raw URL into gapless.
			if ctx.Err() == nil && fallbackURL != "" && p.CurMusic().Id == fromID {
				p.preloadGaplessWithMusic(fromID, player.URLMusic{
					URL:  fallbackURL,
					Song: next,
					Type: player.SongTypeForFormat(fallbackType),
				})
			}
			return
		}
		prep.fromID = fromID
		old := p.loudnessPrepared
		p.loudnessPrepared = prep
		p.loudnessMu.Unlock()
		old.close()

		gain := loudness.LinearGain(prep.measurement, configs.AppConfig.Player.EffectiveLoudnessTargetLUFS())
		slog.Info("loudness preload ready",
			"song_id", next.Id,
			"lufs", prep.measurement.IntegratedLUFS,
			"peak", prep.measurement.Peak,
			"gain", gain,
		)

		if configs.AppConfig.Player.GaplessEnabled() {
			p.preloadGaplessWithMusic(fromID, player.URLMusic{
				URL:          localFileURL(prep.localPath),
				Song:         next,
				Type:         player.SongTypeForFormat(prep.musicType),
				LoudnessGain: gain,
			})
		}
	}, true)
}

func (p *Player) preloadGaplessWithMusic(fromID int64, music player.URLMusic) {
	gapless, ok := p.Player.(player.GaplessPlayer)
	if !ok {
		return
	}
	p.gaplessMu.Lock()
	defer p.gaplessMu.Unlock()
	if p.CurMusic().Id != fromID {
		return
	}
	gapless.Preload(music)
	p.gaplessPending = music.Id
	p.gaplessTriedFor = fromID
}

// prepareNextTrackLoudness resolves, caches locally, and analyzes the next track.
// When the format is unsupported or live, it returns fallbackURL/fallbackType
// with an error so callers can gracefully play without normalization.
func (p *Player) prepareNextTrackLoudness(ctx context.Context, song structs.Song) (*preparedLoudness, string, string, error) {
	source, err := p.resolveSongSource(ctx, song)
	if err != nil || source.Info == nil || source.Info.URL == "" {
		return nil, "", "", err
	}
	musicType := source.Info.MusicType
	if isLiveSong(song) || !loudness.SupportsFormat(musicType) {
		return nil, source.Info.URL, musicType, loudness.ErrUnsupportedFormat
	}

	localPath, release, err := p.ensureLocalAudioFile(ctx, song, source)
	if err != nil {
		return nil, source.Info.URL, musicType, err
	}

	measurement, detectedType, err := p.measureOrCachedLoudness(ctx, song.Id, localPath, musicType)
	if err != nil {
		if release != nil {
			release()
		}
		return nil, source.Info.URL, musicType, err
	}
	if detectedType != "" {
		musicType = detectedType
	}

	return &preparedLoudness{
		songID:      song.Id,
		localPath:   localPath,
		musicType:   musicType,
		measurement: measurement,
		release:     release,
	}, "", "", nil
}

func (p *Player) ensureLocalAudioFile(ctx context.Context, song structs.Song, source track.PlayableSource) (string, func(), error) {
	if (source.Type == track.SourceDownloaded || source.Type == track.SourceCached) && source.Path != "" {
		return source.Path, nil, nil
	}
	return p.prepareLocalFile(ctx, song, source.Info.URL, source.Info.MusicType)
}

func (p *Player) measureOrCachedLoudness(ctx context.Context, songID int64, localPath, musicType string) (loudness.Measurement, string, error) {
	cache := p.getLoudnessCache()
	if m, ok := cache.Get(songID); ok {
		return m, musicType, nil
	}
	m, detected, err := p.analyzeLoudnessFile(ctx, localPath, musicType)
	if err != nil {
		return loudness.Measurement{}, detected, err
	}
	if m.Valid {
		cache.Set(songID, m)
	}
	return m, detected, nil
}

func (p *Player) resolveSongSource(ctx context.Context, song structs.Song) (track.PlayableSource, error) {
	if p.loudnessResolveFn != nil {
		return p.loudnessResolveFn(ctx, song)
	}
	return p.netease.trackManager.ResolveSongSource(ctx, song)
}

func (p *Player) prepareLocalFile(ctx context.Context, song structs.Song, rawURL, format string) (string, func(), error) {
	if p.loudnessPrepareFileFn != nil {
		return p.loudnessPrepareFileFn(ctx, song, rawURL, format)
	}
	return p.netease.trackManager.PrepareSeekFile(ctx, song, rawURL, format)
}

func (p *Player) analyzeLoudnessFile(ctx context.Context, path, format string) (loudness.Measurement, string, error) {
	if p.loudnessAnalyzeFn != nil {
		return p.loudnessAnalyzeFn(ctx, path, format)
	}
	return loudness.AnalyzeFile(ctx, path, format)
}

// takePreparedLoudness detaches a ready preloaded track if it matches songID so
// PlaySong can consume its cached local file and loudness measurement directly.
func (p *Player) takePreparedLoudness(songID int64) *preparedLoudness {
	p.loudnessMu.Lock()
	defer p.loudnessMu.Unlock()
	if p.loudnessPrepared == nil || p.loudnessPrepared.songID != songID {
		return nil
	}
	prep := p.loudnessPrepared
	p.loudnessPrepared = nil
	p.loudnessTriedFor = 0
	return prep
}

// adoptPreparedLoudness promotes the preloaded staging file into active
// ownership when a gapless transition switches directly to the preloaded track.
func (p *Player) adoptPreparedLoudness(songID int64) {
	var release func()
	p.loudnessMu.Lock()
	if p.loudnessPrepared != nil && p.loudnessPrepared.songID == songID {
		release = p.loudnessPrepared.release
		p.loudnessPrepared.release = nil
		p.loudnessPrepared = nil
	}
	p.loudnessTriedFor = 0
	p.loudnessMu.Unlock()

	if release != nil {
		p.setActiveLoudnessRelease(release)
	}
}

func (p *Player) beginLoudnessPlay() (uint64, context.Context, context.CancelFunc) {
	seq := p.loudnessPlaySeq.Add(1)
	ctx, cancel := context.WithTimeout(context.Background(), loudnessPrepTimeout)
	p.loudnessMu.Lock()
	if p.loudnessPlayStop != nil {
		p.loudnessPlayStop()
	}
	p.loudnessPlayStop = cancel
	p.loudnessMu.Unlock()
	return seq, ctx, cancel
}

// setActiveLoudnessRelease transfers ownership of the current track's staging
// file. The previous track's file is kept for one more track switch so async
// player goroutines finish closing it before removal.
func (p *Player) setActiveLoudnessRelease(release func()) {
	p.loudnessMu.Lock()
	toFree := p.loudnessRetired
	p.loudnessRetired = p.loudnessActive
	p.loudnessActive = release
	p.loudnessMu.Unlock()

	if toFree != nil {
		toFree()
	}
}

func (p *Player) cancelLoudnessPreload() {
	p.loudnessMu.Lock()
	cancel := p.loudnessCancel
	p.loudnessCancel = nil
	prep := p.loudnessPrepared
	p.loudnessPrepared = nil
	p.loudnessLoading = false
	p.loudnessTriedFor = 0
	p.loudnessMu.Unlock()

	if cancel != nil {
		cancel()
	}
	prep.close()
}

func (p *Player) closeLoudness() {
	p.loudnessPlaySeq.Add(1)
	p.loudnessMu.Lock()
	playStop := p.loudnessPlayStop
	p.loudnessPlayStop = nil
	preloadCancel := p.loudnessCancel
	p.loudnessCancel = nil
	prep := p.loudnessPrepared
	p.loudnessPrepared = nil
	active := p.loudnessActive
	p.loudnessActive = nil
	retired := p.loudnessRetired
	p.loudnessRetired = nil
	p.loudnessLoading = false
	p.loudnessTriedFor = 0
	p.loudnessMu.Unlock()

	if playStop != nil {
		playStop()
	}
	if preloadCancel != nil {
		preloadCancel()
	}
	prep.close()
	if active != nil {
		active()
	}
	if retired != nil {
		retired()
	}
}
