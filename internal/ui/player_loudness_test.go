package ui

import (
	"context"
	"math"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-musicfox/go-musicfox/internal/configs"
	"github.com/go-musicfox/go-musicfox/internal/loudness"
	playerpkg "github.com/go-musicfox/go-musicfox/internal/player"
	"github.com/go-musicfox/go-musicfox/internal/playlist"
	"github.com/go-musicfox/go-musicfox/internal/structs"
	"github.com/go-musicfox/go-musicfox/internal/track"
	"github.com/go-musicfox/go-musicfox/internal/types"
	"github.com/go-musicfox/go-musicfox/utils/netease"
)

type fakeLoudnessGaplessPlayer struct {
	mu          sync.Mutex
	cur         playerpkg.URLMusic
	preloaded   []playerpkg.URLMusic
	canceled    int
	transitions chan playerpkg.GaplessTransition
}

func (f *fakeLoudnessGaplessPlayer) Play(m playerpkg.URLMusic) {
	f.mu.Lock()
	f.cur = m
	f.mu.Unlock()
}
func (f *fakeLoudnessGaplessPlayer) CurMusic() playerpkg.URLMusic {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.cur
}
func (f *fakeLoudnessGaplessPlayer) Pause()                         {}
func (f *fakeLoudnessGaplessPlayer) Resume()                        {}
func (f *fakeLoudnessGaplessPlayer) Stop()                          {}
func (f *fakeLoudnessGaplessPlayer) Toggle()                        {}
func (f *fakeLoudnessGaplessPlayer) Seek(time.Duration)             {}
func (f *fakeLoudnessGaplessPlayer) PassedTime() time.Duration      { return 0 }
func (f *fakeLoudnessGaplessPlayer) PlayedTime() time.Duration      { return 0 }
func (f *fakeLoudnessGaplessPlayer) TimeChan() <-chan time.Duration { return nil }
func (f *fakeLoudnessGaplessPlayer) State() types.State             { return types.Playing }
func (f *fakeLoudnessGaplessPlayer) StateChan() <-chan types.State  { return nil }
func (f *fakeLoudnessGaplessPlayer) Volume() int                    { return 100 }
func (f *fakeLoudnessGaplessPlayer) SetVolume(int)                  {}
func (f *fakeLoudnessGaplessPlayer) UpVolume()                      {}
func (f *fakeLoudnessGaplessPlayer) DownVolume()                    {}
func (f *fakeLoudnessGaplessPlayer) Close()                         {}

func (f *fakeLoudnessGaplessPlayer) Preload(m playerpkg.URLMusic) {
	f.mu.Lock()
	f.preloaded = append(f.preloaded, m)
	f.mu.Unlock()
}

func (f *fakeLoudnessGaplessPlayer) CancelPreload() {
	f.mu.Lock()
	f.canceled++
	f.mu.Unlock()
}

func (f *fakeLoudnessGaplessPlayer) GaplessTransitionChan() <-chan playerpkg.GaplessTransition {
	return f.transitions
}

func (f *fakeLoudnessGaplessPlayer) lastPreload() (playerpkg.URLMusic, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.preloaded) == 0 {
		return playerpkg.URLMusic{}, false
	}
	return f.preloaded[len(f.preloaded)-1], true
}

func waitUntil(t *testing.T, timeout time.Duration, cond func() bool, desc string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", desc)
}

func TestLoudnessPreloadTimingCachesAnalyzesAndForwardsToGapless(t *testing.T) {
	prevCfg := configs.AppConfig
	t.Cleanup(func() { configs.AppConfig = prevCfg })
	configs.AppConfig = &configs.Config{
		Player: configs.PlayerConfig{
			Gapless:                true,
			GaplessPreloadSeconds:  10,
			LoudnessNormalize:      true,
			LoudnessTargetLUFS:     -14.0,
			LoudnessPreloadSeconds: 15,
		},
	}

	song1 := structs.Song{Id: 101, Name: "Song 1", Duration: 100 * time.Second}
	song2 := structs.Song{Id: 202, Name: "Song 2", Duration: 120 * time.Second}

	engine := &fakeLoudnessGaplessPlayer{
		cur: playerpkg.URLMusic{Song: song1, URL: "file:///tmp/song1.mp3", Type: playerpkg.Mp3},
	}

	var resolvedCount atomic.Int32
	var released atomic.Bool
	p := &Player{
		playlistManager: playlist.NewPlaylistManager(),
		Player:          engine,
		loudnessResolveFn: func(_ context.Context, song structs.Song) (track.PlayableSource, error) {
			resolvedCount.Add(1)
			return track.PlayableSource{
				Song: song,
				Type: track.SourceRemote,
				Info: &netease.PlayableInfo{URL: "https://example.com/song2.mp3", MusicType: "mp3"},
			}, nil
		},
		loudnessPrepareFileFn: func(_ context.Context, _ structs.Song, _, _ string) (string, func(), error) {
			return "/tmp/staged-song2.mp3", func() { released.Store(true) }, nil
		},
		loudnessAnalyzeFn: func(_ context.Context, path, format string) (loudness.Measurement, string, error) {
			if path != "/tmp/staged-song2.mp3" || format != "mp3" {
				t.Errorf("unexpected analyze args: %q %q", path, format)
			}
			// Hot track at -8 LUFS -> expects -6 dB linear gain (~0.501187).
			return loudness.Measurement{IntegratedLUFS: -8.0, Peak: 0.9, Valid: true}, "mp3", nil
		},
	}
	if err := p.playlistManager.Initialize(0, []structs.Song{song1, song2}); err != nil {
		t.Fatal(err)
	}
	if err := p.playlistManager.SetPlayMode(types.PmOrdered); err != nil {
		t.Fatal(err)
	}
	defer p.closeLoudness()

	// Still 20s remaining (> 15s preload window): should NOT preload yet.
	p.maybePreloadNextTrack(80 * time.Second)
	if got := resolvedCount.Load(); got != 0 {
		t.Fatalf("preloaded too early: resolvedCount = %d, want 0", got)
	}

	// Now 15s remaining: should cache, analyze, store prepared track, and forward to gapless.
	p.maybePreloadNextTrack(85 * time.Second)

	wantGain := loudness.LinearGain(loudness.Measurement{IntegratedLUFS: -8.0, Peak: 0.9, Valid: true}, -14.0)
	waitUntil(t, 2*time.Second, func() bool {
		m, ok := engine.lastPreload()
		return ok && m.Id == song2.Id
	}, "gapless preload with loudness gain")

	preloaded, _ := engine.lastPreload()
	if preloaded.URL != "file:///tmp/staged-song2.mp3" {
		t.Fatalf("gapless preload URL = %q, want file:///tmp/staged-song2.mp3", preloaded.URL)
	}
	if math.Abs(preloaded.LoudnessGain-wantGain) > 1e-6 {
		t.Fatalf("gapless preload LoudnessGain = %.6f, want %.6f", preloaded.LoudnessGain, wantGain)
	}

	// Subsequent ticks must not re-trigger preload for the same current track.
	p.maybePreloadNextTrack(90 * time.Second)
	if got := resolvedCount.Load(); got != 1 {
		t.Fatalf("resolvedCount = %d, want 1", got)
	}

	// Measurement is cached for future replays.
	if m, ok := p.getLoudnessCache().Get(song2.Id); !ok || m.IntegratedLUFS != -8.0 {
		t.Fatalf("cached measurement = %+v, %v; want -8.0 LUFS", m, ok)
	}

	// Taking prepared loudness for song2 returns the staged track and clears the slot.
	taken := p.takePreparedLoudness(song2.Id)
	if taken == nil || taken.localPath != "/tmp/staged-song2.mp3" {
		t.Fatalf("takePreparedLoudness(song2) = %+v, want staged track", taken)
	}
	if p.takePreparedLoudness(song2.Id) != nil {
		t.Fatal("second takePreparedLoudness should return nil")
	}

	// Closing taken releases the staging file.
	taken.close()
	if !released.Load() {
		t.Fatal("staging file release callback was not invoked")
	}
}

func TestLoudnessActiveRetiredReleaseLifecycle(t *testing.T) {
	p := &Player{}
	var r1, r2, r3 atomic.Bool

	p.setActiveLoudnessRelease(func() { r1.Store(true) })
	if r1.Load() {
		t.Fatal("r1 should remain alive while active")
	}

	p.setActiveLoudnessRelease(func() { r2.Store(true) })
	if r1.Load() || r2.Load() {
		t.Fatal("r1 should remain alive in retired slot for one more switch")
	}

	p.setActiveLoudnessRelease(func() { r3.Store(true) })
	if !r1.Load() {
		t.Fatal("r1 should be released once displaced from retired slot")
	}
	if r2.Load() || r3.Load() {
		t.Fatal("r2 and r3 should still be alive")
	}

	p.closeLoudness()
	if !r2.Load() || !r3.Load() {
		t.Fatal("closeLoudness should release both active and retired staging files")
	}
}

func TestCancelLoudnessPreloadReleasesStagedFile(t *testing.T) {
	var released atomic.Bool
	p := &Player{
		loudnessPrepared: &preparedLoudness{
			fromID:    1,
			songID:    2,
			localPath: "/tmp/unused.mp3",
			release:   func() { released.Store(true) },
		},
		loudnessTriedFor: 1,
	}
	p.cancelLoudnessPreload()
	if !released.Load() {
		t.Fatal("cancelLoudnessPreload did not release staged file")
	}
	if p.loudnessPrepared != nil || p.loudnessTriedFor != 0 {
		t.Fatal("cancelLoudnessPreload did not reset preload state")
	}
}

func TestLoudnessFallbackRespectsGaplessDisabled(t *testing.T) {
	prevCfg := configs.AppConfig
	t.Cleanup(func() { configs.AppConfig = prevCfg })
	configs.AppConfig = &configs.Config{
		Player: configs.PlayerConfig{
			Gapless:                false,
			LoudnessNormalize:      true,
			LoudnessPreloadSeconds: 15,
		},
	}

	song1 := structs.Song{Id: 1, Duration: 100 * time.Second}
	song2 := structs.Song{Id: 2, Duration: 100 * time.Second}
	engine := &fakeLoudnessGaplessPlayer{cur: playerpkg.URLMusic{Song: song1, Type: playerpkg.Mp3}}
	done := make(chan struct{})
	p := &Player{
		playlistManager: playlist.NewPlaylistManager(),
		Player:          engine,
		loudnessResolveFn: func(_ context.Context, song structs.Song) (track.PlayableSource, error) {
			defer close(done)
			return track.PlayableSource{
				Song: song,
				Type: track.SourceRemote,
				Info: &netease.PlayableInfo{URL: "https://example.com/song2.m4a", MusicType: "m4a"},
			}, nil
		},
	}
	if err := p.playlistManager.Initialize(0, []structs.Song{song1, song2}); err != nil {
		t.Fatal(err)
	}
	defer p.closeLoudness()

	p.maybePreloadNextTrack(90 * time.Second)
	<-done
	waitUntil(t, time.Second, func() bool {
		p.loudnessMu.Lock()
		defer p.loudnessMu.Unlock()
		return !p.loudnessLoading
	}, "preload completion")

	if _, ok := engine.lastPreload(); ok {
		t.Fatal("gapless.Preload must not run when gapless is disabled")
	}
}

func TestLoudnessPreloadSkipsStaleCurMusicMismatchAndCanceledContext(t *testing.T) {
	prevCfg := configs.AppConfig
	t.Cleanup(func() { configs.AppConfig = prevCfg })
	configs.AppConfig = &configs.Config{
		Player: configs.PlayerConfig{
			Gapless:                true,
			LoudnessNormalize:      true,
			LoudnessPreloadSeconds: 15,
		},
	}

	song1 := structs.Song{Id: 1, Duration: 100 * time.Second}
	song2 := structs.Song{Id: 2, Duration: 100 * time.Second}
	// Engine already transitioned to song2 while playlistManager is still on song1.
	engine := &fakeLoudnessGaplessPlayer{cur: playerpkg.URLMusic{Song: song2, Type: playerpkg.Mp3}}
	var resolved atomic.Int32
	p := &Player{
		playlistManager: playlist.NewPlaylistManager(),
		Player:          engine,
		loudnessResolveFn: func(_ context.Context, song structs.Song) (track.PlayableSource, error) {
			resolved.Add(1)
			return track.PlayableSource{}, nil
		},
	}
	if err := p.playlistManager.Initialize(0, []structs.Song{song1, song2}); err != nil {
		t.Fatal(err)
	}

	p.maybePreloadNextTrack(90 * time.Second)
	if resolved.Load() != 0 {
		t.Fatal("must not preload when engine CurMusic disagrees with playlist CurSong")
	}

	// Canceled preload context must not forward a deleted file into gapless.Preload.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	p.preloadGaplessWithMusic(ctx, song2.Id, playerpkg.URLMusic{Song: song2, URL: "file:///tmp/deleted.mp3"})
	if _, ok := engine.lastPreload(); ok {
		t.Fatal("canceled context must not call gapless.Preload")
	}
}

func TestAdoptPreparedLoudnessRotatesReleaseWhenNil(t *testing.T) {
	p := &Player{}
	var r1 atomic.Bool
	p.setActiveLoudnessRelease(func() { r1.Store(true) })

	// Two transitions to cached/downloaded tracks (no staged release) must retire and release r1.
	p.adoptPreparedLoudness(2)
	if r1.Load() {
		t.Fatal("r1 should still live in retired slot after first transition")
	}
	p.adoptPreparedLoudness(3)
	if !r1.Load() {
		t.Fatal("r1 leaked across nil-release gapless transitions")
	}
}

func TestPreparePlayLoudnessTimeoutFallsBackAndSupersededAborts(t *testing.T) {
	prevCfg := configs.AppConfig
	t.Cleanup(func() { configs.AppConfig = prevCfg })
	configs.AppConfig = &configs.Config{
		Player: configs.PlayerConfig{
			LoudnessNormalize:  true,
			LoudnessTargetLUFS: -14.0,
		},
	}

	song := structs.Song{Id: 42, Duration: 60 * time.Second}
	source := track.PlayableSource{
		Song: song,
		Type: track.SourceRemote,
		Info: &netease.PlayableInfo{URL: "https://example.com/42.mp3", MusicType: "mp3"},
	}

	// Timeout (DeadlineExceeded) with matching playSeq must fall back to unnormalized playback.
	var released atomic.Bool
	p := &Player{
		Player: &fakeLoudnessGaplessPlayer{},
		loudnessPrepareFileFn: func(_ context.Context, _ structs.Song, _, _ string) (string, func(), error) {
			return "/tmp/staged-42.mp3", func() { released.Store(true) }, nil
		},
		loudnessAnalyzeFn: func(_ context.Context, _, _ string) (loudness.Measurement, string, error) {
			return loudness.Measurement{}, "", context.DeadlineExceeded
		},
	}
	playSeq := p.loudnessPlaySeq.Add(1)
	timedOutCtx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel()

	gotURL, gotType, gotGain, gotRel, ok := p.preparePlayLoudness(timedOutCtx, playSeq, song, source, source.Info.URL, "mp3")
	if !ok || gotURL != source.Info.URL || gotType != "mp3" || gotGain != 1.0 || gotRel != nil {
		t.Fatalf("timeout fallback = (%q, %q, %v, %v, %v), want unnormalized fallback", gotURL, gotType, gotGain, gotRel != nil, ok)
	}
	if !released.Load() {
		t.Fatal("staged file should be released on analysis timeout fallback")
	}

	// Superseded playSeq must abort (ok=false) and release staged file.
	released.Store(false)
	p.loudnessAnalyzeFn = func(_ context.Context, _, _ string) (loudness.Measurement, string, error) {
		p.loudnessPlaySeq.Add(1) // simulate concurrent PlaySong/Close
		return loudness.Measurement{IntegratedLUFS: -10, Peak: 0.8, Valid: true}, "mp3", nil
	}
	_, _, _, gotRel, ok = p.preparePlayLoudness(context.Background(), playSeq, song, source, source.Info.URL, "mp3")
	if ok || gotRel != nil || !released.Load() {
		t.Fatalf("superseded play = (ok=%v, rel=%v, released=%v), want abort + release", ok, gotRel != nil, released.Load())
	}
}
