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

func (p *Player) loudnessEnabled() bool {
	return configs.AppConfig.Player.LoudnessNormalizeEnabled() && player.SupportsLoudness(p.Player)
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
	if !p.loudnessEnabled() {
		p.maybePreloadGapless(position)
		return
	}
	p.maybePreloadLoudness(position)
}

func (p *Player) maybePreloadLoudness(position time.Duration) {
	cur := p.CurMusic()
	if cur.Id == 0 || cur.Duration <= 0 || cur.Id != p.CurSong().Id {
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
		prep, fallback, err := p.prepareNextTrackLoudness(ctx, next)

		p.loudnessMu.Lock()
		if ctx.Err() == nil {
			p.loudnessLoading = false
		}
		if err != nil || ctx.Err() != nil || p.CurMusic().Id != fromID {
			p.loudnessMu.Unlock()
			prep.close()
			if err != nil && !errors.Is(err, context.Canceled) {
				slog.Warn("loudness preload failed", "song_id", next.Id, "error", err)
			}
			// If normalization was skipped (e.g., unsupported format) while
			// gapless is enabled, still preload the raw URL into gapless.
			if ctx.Err() == nil && fallback.URL != "" && p.CurMusic().Id == fromID {
				p.preloadGaplessWithMusic(ctx, fromID, fallback)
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

		p.preloadGaplessWithMusic(ctx, fromID, player.URLMusic{
			URL:          localFileURL(prep.localPath),
			Song:         next,
			Type:         player.SongTypeForFormat(prep.musicType),
			LoudnessGain: gain,
		})
	}, true)
}

func (p *Player) preloadGaplessWithMusic(ctx context.Context, fromID int64, music player.URLMusic) {
	if !configs.AppConfig.Player.GaplessEnabled() {
		return
	}
	gapless, ok := p.Player.(player.GaplessPlayer)
	if !ok {
		return
	}
	p.gaplessMu.Lock()
	defer p.gaplessMu.Unlock()
	if ctx.Err() != nil || p.CurMusic().Id != fromID {
		return
	}
	gapless.Preload(music)
	p.gaplessPending = music.Id
	p.gaplessTriedFor = fromID
}

func (p *Player) stageAndMeasureLoudness(ctx context.Context, song structs.Song, source track.PlayableSource) (prep *preparedLoudness, stageFailed bool, err error) {
	musicType := source.Info.MusicType
	var (
		localPath string
		release   func()
	)
	if (source.Type == track.SourceDownloaded || source.Type == track.SourceCached) && source.Path != "" {
		localPath = source.Path
	} else if p.loudnessPrepareFileFn != nil {
		localPath, release, err = p.loudnessPrepareFileFn(ctx, song, source.Info.URL, musicType)
	} else {
		localPath, release, err = p.netease.trackManager.PrepareSeekFile(ctx, song, source.Info.URL, musicType)
	}
	if err != nil {
		return nil, true, err
	}

	cache := p.getLoudnessCache()
	m, ok := cache.Get(song.Id)
	if !ok {
		var detected string
		if p.loudnessAnalyzeFn != nil {
			m, detected, err = p.loudnessAnalyzeFn(ctx, localPath, musicType)
		} else {
			m, detected, err = loudness.AnalyzeFile(ctx, localPath, musicType)
		}
		if err != nil {
			if release != nil {
				release()
			}
			return nil, false, err
		}
		if m.Valid {
			cache.Set(song.Id, m)
		}
		if detected != "" {
			musicType = detected
		}
	}
	return &preparedLoudness{
		songID:      song.Id,
		localPath:   localPath,
		musicType:   musicType,
		measurement: m,
		release:     release,
	}, false, nil
}

// preparePlayLoudness resolves per-track loudness gain for PlaySong.
// Returns ok=false only when superseded (playSeq mismatch); timeouts and errors
// fall back to unnormalized playback.
func (p *Player) preparePlayLoudness(ctx context.Context, playSeq uint64, song structs.Song, source track.PlayableSource, rawURL, musicType string) (string, string, float64, func(), bool) {
	if isLiveSong(song) || !loudness.SupportsFormat(musicType) {
		p.scheduleBackgroundCache(source)
		return rawURL, musicType, 1.0, nil, true
	}
	targetLUFS := configs.AppConfig.Player.EffectiveLoudnessTargetLUFS()
	if m, ok := p.getLoudnessCache().Get(song.Id); ok {
		p.scheduleBackgroundCache(source)
		return rawURL, musicType, loudness.LinearGain(m, targetLUFS), nil, true
	}
	prep, stageFailed, err := p.stageAndMeasureLoudness(ctx, song, source)
	if p.loudnessPlaySeq.Load() != playSeq {
		prep.close()
		return "", "", 1.0, nil, false
	}
	if err != nil {
		slog.Warn("loudness prepare failed, playing without normalization", "song_id", song.Id, "error", err)
		if stageFailed {
			p.scheduleBackgroundCache(source)
		}
		return rawURL, musicType, 1.0, nil, true
	}
	rel := prep.release
	prep.release = nil
	return localFileURL(prep.localPath), prep.musicType, loudness.LinearGain(prep.measurement, targetLUFS), rel, true
}

func (p *Player) prepareNextTrackLoudness(ctx context.Context, song structs.Song) (*preparedLoudness, player.URLMusic, error) {
	source, err := p.resolveSongSource(ctx, song)
	if err != nil || source.Info == nil || source.Info.URL == "" {
		return nil, player.URLMusic{}, err
	}
	fallback := player.URLMusic{
		URL:  source.Info.URL,
		Song: song,
		Type: player.SongTypeForFormat(source.Info.MusicType),
	}
	if isLiveSong(song) || !loudness.SupportsFormat(source.Info.MusicType) {
		return nil, fallback, loudness.ErrUnsupportedFormat
	}
	prep, _, err := p.stageAndMeasureLoudness(ctx, song, source)
	if err != nil {
		return nil, fallback, err
	}
	return prep, player.URLMusic{}, nil
}

func (p *Player) resolveSongSource(ctx context.Context, song structs.Song) (track.PlayableSource, error) {
	if p.loudnessResolveFn != nil {
		return p.loudnessResolveFn(ctx, song)
	}
	return p.netease.trackManager.ResolveSongSource(ctx, song)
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

	p.setActiveLoudnessRelease(release)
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
	p.cancelLoudnessPreload()

	p.loudnessMu.Lock()
	playStop := p.loudnessPlayStop
	p.loudnessPlayStop = nil
	active := p.loudnessActive
	p.loudnessActive = nil
	retired := p.loudnessRetired
	p.loudnessRetired = nil
	p.loudnessMu.Unlock()

	if playStop != nil {
		playStop()
	}
	if active != nil {
		active()
	}
	if retired != nil {
		retired()
	}
}
