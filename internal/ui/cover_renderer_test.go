package ui

import (
	"context"
	"errors"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/anhoder/foxful-cli/model"

	"github.com/go-musicfox/go-musicfox/internal/configs"
	"github.com/go-musicfox/go-musicfox/internal/structs"
	"github.com/go-musicfox/go-musicfox/internal/types"
	"github.com/go-musicfox/go-musicfox/internal/ui/kitty"
)

func TestClearDisplayedResetsCoverGeometry(t *testing.T) {
	orig := coverStdoutWrite
	t.Cleanup(func() { coverStdoutWrite = orig })
	coverStdoutWrite = func(string) (int, error) { return 0, nil }

	// The playback page leaves its own (larger) cover geometry on the shared
	// renderer; clearing must drop it so the next page recalculates.
	r := &CoverRenderer{kittySupport: true, cols: 32, rows: 16, imageRendered: true, imageVisible: true}
	r.ClearDisplayed()

	if r.cols != 0 || r.rows != 0 {
		t.Fatalf("cover geometry after ClearDisplayed = %dx%d, want 0x0", r.cols, r.rows)
	}
}

func TestPlaceBackoffTransitions(t *testing.T) {
	r := &CoverRenderer{}
	now := time.Now()

	if r.placeBackoffActive(now) {
		t.Fatal("backoff should be inactive initially")
	}

	// First failure: 1s window.
	r.recordPlaceFailure(now)
	if !r.placeBackoffActive(now) || !r.placeBackoffActive(now.Add(999*time.Millisecond)) {
		t.Fatal("expected an active 1s backoff window after the first failure")
	}
	if r.placeBackoffActive(now.Add(time.Second)) {
		t.Fatal("backoff should expire after 1s")
	}

	// Consecutive failures double the window: 2s, then 4s.
	secondFailure := now.Add(time.Second)
	r.recordPlaceFailure(secondFailure)
	if !r.placeBackoffActive(secondFailure.Add(2*time.Second - time.Millisecond)) {
		t.Fatal("expected an active 2s backoff window after the second failure")
	}
	if r.placeBackoffActive(secondFailure.Add(2 * time.Second)) {
		t.Fatal("second backoff window should expire after 2s")
	}

	thirdFailure := secondFailure.Add(2 * time.Second)
	r.recordPlaceFailure(thirdFailure)
	if !r.placeBackoffActive(thirdFailure.Add(4*time.Second - time.Millisecond)) {
		t.Fatal("expected an active 4s backoff window after the third failure")
	}
	if r.placeBackoffActive(thirdFailure.Add(4 * time.Second)) {
		t.Fatal("third backoff window should expire after 4s")
	}

	// Repeated failures cap the window at 30s.
	failureTime := thirdFailure.Add(4 * time.Second)
	for range 10 {
		r.recordPlaceFailure(failureTime)
	}
	if r.placeBackoff != placeBackoffMax {
		t.Fatalf("backoff should be capped at %v, got %v", placeBackoffMax, r.placeBackoff)
	}
	if !r.placeBackoffActive(failureTime.Add(placeBackoffMax - time.Millisecond)) {
		t.Fatal("capped backoff window should still be active just before expiry")
	}
	if r.placeBackoffActive(failureTime.Add(placeBackoffMax)) {
		t.Fatal("capped backoff window should expire")
	}

	// Success resets the backoff entirely.
	r.recordPlaceSuccess()
	if r.placeBackoffActive(time.Now()) || r.placeBackoff != 0 || !r.placeFailAt.IsZero() {
		t.Fatal("success should reset the backoff state")
	}
}

// stripTmuxWrapped removes every DCS tmux; passthrough packet from s,
// unwrapping ESC-doubled payloads with the same rules tmux uses: ESC ESC
// inside the payload is a literal ESC, a lone ESC \ terminates the packet. A
// plain regex is not enough because the doubled inner terminators would
// confuse a non-greedy match.
func stripTmuxWrapped(s string) string {
	const dcs = "\x1bPtmux;"
	var b strings.Builder
	for {
		i := strings.Index(s, dcs)
		if i < 0 {
			b.WriteString(s)
			return b.String()
		}
		b.WriteString(s[:i])
		rest := s[i+len(dcs):]
		j := 0
		for j < len(rest) {
			if rest[j] == 0x1b {
				if j+1 < len(rest) && rest[j+1] == 0x1b {
					j += 2
					continue
				}
				if j+1 < len(rest) && rest[j+1] == '\\' {
					break
				}
			}
			j++
		}
		if j >= len(rest) {
			b.WriteString(rest)
			return b.String()
		}
		s = rest[j+2:]
	}
}

// TestBuildAnimationSequenceTmuxWrapsAllAPCs asserts that in tmux passthrough
// mode every Kitty APC of the assembled animation sequence — including the
// animation control commands SetFrameGap/StartAnimation, not just the
// placement payload — travels inside the DCS passthrough packet: tmux
// consumes bare APCs as pane titles (dropping or polluting them), so the
// animation would silently never start. Tests mutate the kitty package's
// global passthrough mode and must not run in parallel.
func TestBuildAnimationSequenceTmuxWrapsAllAPCs(t *testing.T) {
	kitty.SetTmuxPassthroughForTest(true)
	t.Cleanup(func() { kitty.SetTmuxPassthroughForTest(false) })

	const (
		animID   = 7
		oldAnimD = 5
		row      = 5
		col      = 1
	)
	seq, ok := buildAnimationSequence(animID, oldAnimD, 33, row, col, 20, 1, 0, 74)
	if !ok {
		t.Fatal("expected the placement to succeed")
	}
	if !strings.Contains(seq, "a=p,i=7,c=20,z=") || strings.Contains(seq, "c=20,r=") {
		t.Fatalf("animation must preserve the image aspect ratio: %q", seq)
	}

	if n := strings.Count(seq, "\x1bPtmux;"); n != 1 {
		t.Fatalf("expected exactly one DCS passthrough packet, got %d", n)
	}
	rest := stripTmuxWrapped(seq)
	if strings.Contains(rest, "\x1b_G") {
		t.Fatalf("found a bare Kitty APC outside the passthrough packet: %q", rest)
	}
	// The wrapped payload must carry the outer-terminal absolute CUP
	// (pane top 0 + row 5, pane left 74 + col 1) and the cursor save/restore.
	if !strings.Contains(seq, "\x1b[5;75H") || !strings.Contains(seq, "\x1b7") || !strings.Contains(seq, "\x1b8") {
		t.Fatalf("expected absolute CUP (row 5, col 75) with cursor save/restore in the payload: %q", seq)
	}
}

func TestIsEnabledRequiresTmuxPassthroughOptIn(t *testing.T) {
	prev := configs.AppConfig
	t.Cleanup(func() { configs.AppConfig = prev })

	configs.AppConfig = &configs.Config{}
	configs.AppConfig.Main.Lyric.Cover.Show = true

	kitty.SetTmuxPassthroughForTest(true)
	t.Cleanup(func() { kitty.SetTmuxPassthroughForTest(false) })

	r := &CoverRenderer{kittySupport: true}

	if r.IsEnabled() {
		t.Fatal("expected cover disabled inside tmux without the tmuxPassthrough opt-in")
	}

	configs.AppConfig.Main.Lyric.Cover.TmuxPassthrough = true
	if !r.IsEnabled() {
		t.Fatal("expected cover enabled inside tmux after the tmuxPassthrough opt-in")
	}

	kitty.SetTmuxPassthroughForTest(false)
	configs.AppConfig.Main.Lyric.Cover.TmuxPassthrough = false
	if !r.IsEnabled() {
		t.Fatal("expected cover enabled outside tmux even without tmuxPassthrough")
	}
}

func TestCoverDebugEnabled(t *testing.T) {
	prev := configs.AppConfig
	t.Cleanup(func() { configs.AppConfig = prev })

	configs.AppConfig = nil
	if coverDebugEnabled() {
		t.Fatal("expected debug disabled when AppConfig is nil")
	}

	configs.AppConfig = &configs.Config{}
	if coverDebugEnabled() {
		t.Fatal("expected debug disabled when Main.Debug is false")
	}

	configs.AppConfig.Main.Debug = true
	if !coverDebugEnabled() {
		t.Fatal("expected debug enabled when Main.Debug is true")
	}
}

func TestCoverWriteTraceHelpers(t *testing.T) {
	if coverWriteIsSlow(coverWriteSlowThreshold) {
		t.Fatal("duration equal to the threshold should not be slow")
	}
	if !coverWriteIsSlow(coverWriteSlowThreshold + time.Millisecond) {
		t.Fatal("duration above the threshold should be slow")
	}
	if coverWriteShouldTraceBegin(false, coverWriteTraceMinBytes) {
		t.Fatal("begin/end trace should be off when debug is false")
	}
	if coverWriteShouldTraceBegin(true, coverWriteTraceMinBytes-1) {
		t.Fatal("begin/end trace should skip tiny writes")
	}
	if !coverWriteShouldTraceBegin(true, coverWriteTraceMinBytes) {
		t.Fatal("begin/end trace should run for large writes when debug is on")
	}
}

func TestImageLimiterTokenBucket(t *testing.T) {
	now := time.Unix(100, 0)
	l := newImageLimiter(now)

	if decision := l.allow(now, imageSingleMaxBytes); !decision.allowed {
		t.Fatalf("initial packet should be allowed: %+v", decision)
	}
	if decision := l.allow(now, imageSingleMaxBytes+1); decision.allowed || decision.reason != "single_packet_limit" {
		t.Fatalf("oversized packet should be rejected: %+v", decision)
	}
	if decision := l.allow(now, imageSingleMaxBytes); decision.allowed || decision.reason != "rate_limit" {
		t.Fatalf("packet exceeding remaining tokens should be rejected: %+v", decision)
	}
	if decision := l.allow(now.Add(time.Second), imageSingleMaxBytes); !decision.allowed {
		t.Fatalf("tokens should refill after time advances: %+v", decision)
	}

	state := l.snapshot(now.Add(10 * time.Second))
	if state.tokens != imageBurstBytes {
		t.Fatalf("tokens should not refill past burst: got %d, want %d", state.tokens, imageBurstBytes)
	}
}

func TestImageLimiterCooldown(t *testing.T) {
	now := time.Unix(200, 0)
	l := newImageLimiter(now)
	slow := coverWriteResult{written: 1, duration: coverWriteSlowThreshold + time.Millisecond}

	want := imageSlowCooldownInitial
	for i := 0; i < 5; i++ {
		if pressure := l.report(now, slow, 1); pressure != "slow" {
			t.Fatalf("slow report pressure = %q, want slow", pressure)
		}
		state := l.snapshot(now)
		if state.cooldownRemaining != want {
			t.Fatalf("cooldown %d = %v, want %v", i, state.cooldownRemaining, want)
		}
		if decision := l.allow(now, 1); decision.allowed || decision.reason != "cooldown" {
			t.Fatalf("write during cooldown should be rejected: %+v", decision)
		}
		now = now.Add(want)
		want = min(want*2, imageSlowCooldownMax)
	}

	fast := coverWriteResult{written: 1, duration: time.Millisecond}
	if pressure := l.report(now, fast, 1); pressure != "normal" {
		t.Fatalf("fast report pressure = %q, want normal", pressure)
	}
	if state := l.snapshot(now); state.cooldownRemaining != 0 || l.cooldownLevel != 0 {
		t.Fatalf("fast write should reset cooldown: %+v", state)
	}
	l.report(now, slow, 1)
	if state := l.snapshot(now); state.cooldownRemaining != imageSlowCooldownInitial {
		t.Fatalf("cooldown after reset = %v, want %v", state.cooldownRemaining, imageSlowCooldownInitial)
	}
}

func prepareTmuxWriteTest(t *testing.T) {
	t.Helper()
	origWrite := coverStdoutWrite
	origOffset := coverTmuxPaneOffset
	kitty.SetTmuxPassthroughForTest(true)
	coverTmuxPaneOffset = func() (int, int, bool) { return 2, 3, true }
	t.Cleanup(func() {
		coverStdoutWrite = origWrite
		coverTmuxPaneOffset = origOffset
		kitty.SetTmuxPassthroughForTest(false)
	})
}

func TestWritePositionedTmuxLimiterRejectsWithoutWriting(t *testing.T) {
	prepareTmuxWriteTest(t)
	called := false
	coverStdoutWrite = func(s string) (int, error) {
		called = true
		return len(s), nil
	}

	r := &CoverRenderer{writeLimiter: newImageLimiter(time.Now())}
	if r.writePositioned(4, 5, strings.Repeat("x", imageSingleMaxBytes), true) {
		t.Fatal("oversized wrapped image should be rejected")
	}
	if called {
		t.Fatal("stdout must not be called for a limited image")
	}
	if r.placeBackoff == 0 {
		t.Fatal("limiter rejection should arm placement backoff")
	}
}

func TestWritePositionedTmuxRecordsWrappedBytes(t *testing.T) {
	prepareTmuxWriteTest(t)
	var got string
	coverStdoutWrite = func(s string) (int, error) {
		got = s
		return len(s), nil
	}

	now := time.Now()
	r := &CoverRenderer{writeLimiter: newImageLimiter(now)}
	const imageSeq = "\x1b_Gf=100;abc\x1b\\"
	if !r.writePositioned(4, 5, imageSeq, true) {
		t.Fatal("expected tmux image write to succeed")
	}
	want := kitty.Wrap(kitty.BuildTmuxPositionedPayload(2, 3, 4, 5, imageSeq, true))
	if got != want {
		t.Fatalf("stdout payload differs from wrapped positioned payload")
	}
	if state := r.writeLimiter.snapshot(now); state.admittedBytes != int64(len(want)) {
		t.Fatalf("admitted bytes = %d, want %d", state.admittedBytes, len(want))
	}
}

func TestWritePositionedTmuxWriteFailure(t *testing.T) {
	tests := []struct {
		name  string
		write func(string) (int, error)
	}{
		{name: "short write", write: func(s string) (int, error) { return len(s) - 1, nil }},
		{name: "error", write: func(string) (int, error) { return 0, errors.New("write failed") }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			prepareTmuxWriteTest(t)
			coverStdoutWrite = tt.write
			r := &CoverRenderer{writeLimiter: newImageLimiter(time.Now())}
			if r.writePositioned(4, 5, "image", false) {
				t.Fatal("failed stdout write must not count as a successful render")
			}
			if state := r.writeLimiter.snapshot(time.Now()); state.cooldownRemaining <= 0 {
				t.Fatal("failed stdout write should enter congestion cooldown")
			}
		})
	}
}

func TestWritePositionedDirectBypassesLimiter(t *testing.T) {
	t.Setenv("HERDR_PANE_ID", "")
	kitty.SetTmuxPassthroughForTest(false)
	orig := coverStdoutWrite
	t.Cleanup(func() { coverStdoutWrite = orig })

	called := false
	coverStdoutWrite = func(s string) (int, error) {
		called = true
		return 0, errors.New("best effort direct write")
	}
	r := &CoverRenderer{writeLimiter: newImageLimiter(time.Now())}
	if !r.writePositioned(1, 1, strings.Repeat("x", imageBurstBytes+1), false) {
		t.Fatal("direct writes should preserve best-effort success behavior")
	}
	if !called {
		t.Fatal("direct write should reach stdout regardless of tmux limiter")
	}
	if state := r.writeLimiter.snapshot(time.Now()); state.admittedBytes != 0 {
		t.Fatalf("direct write unexpectedly consumed limiter tokens: %+v", state)
	}
}

func TestWriteStdoutInvokesStubAndRecordsDuration(t *testing.T) {
	orig := coverStdoutWrite
	t.Cleanup(func() { coverStdoutWrite = orig })

	const payload = "x"
	called := false
	coverStdoutWrite = func(s string) (int, error) {
		called = true
		if s != payload {
			t.Errorf("stub got %q, want %q", s, payload)
		}
		time.Sleep(250 * time.Millisecond)
		return len(s), nil
	}

	r := &CoverRenderer{}
	got := r.writeStdout(payload)
	if !called {
		t.Fatal("expected coverStdoutWrite stub to be invoked")
	}
	if got.written != len(payload) {
		t.Fatalf("written = %d, want %d", got.written, len(payload))
	}
	if !coverWriteIsSlow(got.duration) {
		t.Fatalf("expected write duration to be slow, got %v", got.duration)
	}
}

func TestNewCoverRendererEmptyConfigDoesNotPanic(t *testing.T) {
	prev := configs.AppConfig
	t.Cleanup(func() { configs.AppConfig = prev })

	configs.AppConfig = &configs.Config{}
	r := NewCoverRenderer(nil, nil)
	if r == nil {
		t.Fatal("expected a renderer")
	}
	r.Close()

	configs.AppConfig = nil
	r = NewCoverRenderer(nil, nil)
	if r == nil {
		t.Fatal("expected a renderer with nil AppConfig")
	}
	r.Close()
}

func TestProcessRSSBytesDoesNotPanic(t *testing.T) {
	_ = processRSSBytes()
}

func TestCoverCloseWithDebugDoesNotHang(t *testing.T) {
	prev := configs.AppConfig
	t.Cleanup(func() { configs.AppConfig = prev })

	configs.AppConfig = &configs.Config{}
	configs.AppConfig.Main.Debug = true
	r := NewCoverRenderer(nil, nil)

	done := make(chan struct{})
	go func() {
		r.Close()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Close hung with debug enabled")
	}
}

func TestWritePositionedHerdrUsesLimiter(t *testing.T) {
	t.Setenv("HERDR_PANE_ID", "1")
	kitty.SetTmuxPassthroughForTest(false)
	orig := coverStdoutWrite
	t.Cleanup(func() { coverStdoutWrite = orig })
	var writes []string
	coverStdoutWrite = func(s string) (int, error) { writes = append(writes, s); return len(s), nil }
	r := &CoverRenderer{}
	if r.writePositioned(1, 1, strings.Repeat("x", imageSingleMaxBytes+1), false) {
		t.Fatal("herdr oversized image must be rejected")
	}
	if len(writes) != 0 {
		t.Fatal("rejected image reached stdout")
	}
	if !r.writePositioned(1, 1, "image", false) {
		t.Fatal("small image should be admitted")
	}
	if len(writes) != 1 || strings.Contains(writes[0], "tmux;") {
		t.Fatal("herdr must use bare positioning without tmux wrapping")
	}
	if r.imageLimiter().snapshot(time.Now()).admittedBytes != int64(len(writes[0])) {
		t.Fatal("herdr write was not charged to limiter")
	}
}

func TestWritePositionedHerdrFailureEntersCooldown(t *testing.T) {
	t.Setenv("HERDR_PANE_ID", "1")
	kitty.SetTmuxPassthroughForTest(false)
	orig := coverStdoutWrite
	t.Cleanup(func() { coverStdoutWrite = orig })
	calls := 0
	coverStdoutWrite = func(s string) (int, error) { calls++; return 0, errors.New("write failed") }
	r := &CoverRenderer{}
	if r.writePositioned(1, 1, "image", false) {
		t.Fatal("failed image write reported success")
	}
	if r.writePositioned(1, 1, "image", false) || calls != 1 {
		t.Fatal("cooldown must suppress subsequent writes")
	}
}

func TestCoverDebugWriteWhileStateLocked(t *testing.T) {
	previous := configs.AppConfig
	previousWrite := coverStdoutWrite
	coverStdoutWrite = func(s string) (int, error) { return len(s), nil }
	defer func() { coverStdoutWrite = previousWrite }()
	configs.AppConfig = &configs.Config{}
	configs.AppConfig.Main.Debug = true
	defer func() { configs.AppConfig = previous }()
	r := &CoverRenderer{}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.writeStdout(strings.Repeat(" ", coverWriteTraceMinBytes))
}

func TestCoverHidesWhenLyricAreaDisappears(t *testing.T) {
	app := newTopStatusTestApp(t, 80, 12)
	configs.AppConfig.Main.Lyric.Cover.Show = true

	n := &Netease{App: app}
	state := songInfoTestState{song: structs.Song{Id: 1, Name: "cover"}}
	r := NewCoverRenderer(n, state)
	r.kittySupport = true
	r.imageVisible = true

	var writes []string
	prevWrite := coverStdoutWrite
	coverStdoutWrite = func(s string) (int, error) {
		writes = append(writes, s)
		return len(s), nil
	}
	t.Cleanup(func() { coverStdoutWrite = prevWrite })

	view, lines := r.View(app, app.Main())
	if view != "" || lines != 0 {
		t.Fatalf("cover view = %q/%d, want empty when lyric area is hidden", view, lines)
	}
	if r.imageVisible {
		t.Fatal("cover still marked visible after the lyric area disappeared")
	}
	if joined := strings.Join(writes, ""); !strings.Contains(joined, "d=a") {
		t.Fatalf("stale cover image was not deleted; writes = %q", joined)
	}
}

func TestCoverCentersOnLyricBlock(t *testing.T) {
	cases := []struct {
		lyricStart, lyricLines, rows int
	}{
		{10, 3, 4},
		{10, 3, 6},
		{10, 5, 6},
		{4, 5, 8},
	}
	for _, tc := range cases {
		start := coverStartRowFor(tc.lyricStart, tc.lyricLines, tc.rows)
		coverCenter2 := 2*start + tc.rows - 1
		lyricCenter2 := 2*tc.lyricStart + tc.lyricLines - 1
		if diff := coverCenter2 - lyricCenter2; diff < -1 || diff > 1 {
			t.Fatalf("cover center offset = %d half-rows for %+v", diff, tc)
		}
	}
}

func TestBuildAnimationSequenceLeavesStartToView(t *testing.T) {
	seq, ok := buildAnimationSequence(7, 0, 33, 5, 1, 20, 1, 0, 0)
	if !ok {
		t.Fatal("expected the placement to succeed")
	}
	if strings.Contains(seq, ",s=3") {
		t.Fatalf("animation must not start inside the background placement sequence: %q", seq)
	}
	if !strings.Contains(seq, "a=a,i=7,r=1,z=33") {
		t.Fatalf("sequence is missing the frame gap command: %q", seq)
	}
}

func TestAnimationStartOnlyWhilePlaying(t *testing.T) {
	if got := animationStartFor(types.Playing, 7); got == "" {
		t.Fatal("playing state should start the animation")
	}
	for _, state := range []types.State{types.Paused, types.Stopped, types.Interrupted, types.Unknown} {
		if got := animationStartFor(state, 7); got != "" {
			t.Fatalf("state %v must not start the animation: %q", state, got)
		}
	}
}

func TestSpinFramePlanCapsFramesAndPreservesDuration(t *testing.T) {
	tests := []struct {
		fps, duration int
		wantFrames    int
		wantFrameMS   int
	}{
		{fps: 30, duration: 6, wantFrames: 180, wantFrameMS: 33},
		{fps: 60, duration: 6, wantFrames: 360, wantFrameMS: 16},
		{fps: 60, duration: 30, wantFrames: maxSpinFrames, wantFrameMS: 83},
		{fps: 30, duration: 30, wantFrames: maxSpinFrames, wantFrameMS: 83},
		{fps: 0, duration: 0, wantFrames: 180, wantFrameMS: 33},
	}
	for _, tt := range tests {
		frames, frameMS := spinFramePlan(tt.fps, tt.duration)
		if frames != tt.wantFrames || frameMS != tt.wantFrameMS {
			t.Fatalf("spinFramePlan(%d, %d) = (%d, %d), want (%d, %d)",
				tt.fps, tt.duration, frames, frameMS, tt.wantFrames, tt.wantFrameMS)
		}
	}
}

func TestRenderSpinFrameBatchReturnsOnCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	src := image.NewRGBA(image.Rect(0, 0, kitty.DefaultRotationSize, kitty.DefaultRotationSize))

	done := make(chan struct{})
	go func() {
		defer close(done)
		if _, ok := renderSpinFrameBatch(ctx, src, 1, 33, 0, 16, 22.5, 4); ok {
			t.Error("cancelled batch reported success")
		}
	}()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("cancelled spin batch did not return; workers leaked")
	}
}

func TestStaticFetchBackoff(t *testing.T) {
	r := &CoverRenderer{}
	now := time.Now()

	r.recordStaticFailureLocked(1, now)
	if !r.staticRetryActiveLocked(1, now.Add(staticFetchBackoffInitial-time.Millisecond)) {
		t.Fatal("first failure should arm the initial retry window")
	}
	if r.staticRetryActiveLocked(1, now.Add(staticFetchBackoffInitial)) {
		t.Fatal("initial retry window should expire at its deadline")
	}
	if r.staticRetryActiveLocked(2, now) {
		t.Fatal("a different song must not inherit the retry window")
	}

	for range 10 {
		r.recordStaticFailureLocked(1, now)
	}
	if r.staticBackoff != staticFetchBackoffMax {
		t.Fatalf("retry backoff = %v, want capped %v", r.staticBackoff, staticFetchBackoffMax)
	}
	r.resetStaticFailureLocked()
	if r.staticRetryActiveLocked(1, now) || r.staticBackoff != 0 {
		t.Fatal("reset should clear the retry state")
	}
}

// waitForCoverState pumps a view function until the renderer reports the
// requested state or the deadline expires. Static cover fetching is async, so
// tests that previously relied on a single View call must drive the pending
// result through another render.
func waitForCoverState(t *testing.T, view func(), done func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		view()
		if done() {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("cover render did not settle")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func waitForPendingCover(r *CoverRenderer) {
	r.mu.Lock()
	done := r.staticDone
	r.mu.Unlock()
	if done == nil {
		return
	}
	select {
	case <-done:
	case <-time.After(2 * time.Second):
	}
}

func waitForPlaybackCover(t *testing.T, p *playbackHostFixture, app *model.App, songID int64) string {
	t.Helper()
	var out string
	waitForCoverState(t, func() { out = p.View(app) }, func() bool {
		p.cover.mu.Lock()
		defer p.cover.mu.Unlock()
		return p.cover.imageRendered && p.cover.currentSongID == songID
	})
	return out
}

func TestStaticCoverFetchDoesNotBlockView(t *testing.T) {
	app := newTopStatusTestApp(t, 100, 40)
	configs.AppConfig.Main.Lyric.Cover.Show = true
	configs.AppConfig.Main.Lyric.Cover.WidthRatio = 0.2
	configs.AppConfig.Main.Lyric.Cover.Spin = false
	configs.AppConfig.Main.Lyric.Cover.CornerRadius = 0

	kitty.SetTmuxPassthroughForTest(false)
	t.Cleanup(func() { kitty.SetTmuxPassthroughForTest(false) })
	t.Setenv("HERDR_PANE_ID", "")

	prevWrite := coverStdoutWrite
	var writeMu sync.Mutex
	var writes []string
	coverStdoutWrite = func(s string) (int, error) {
		writeMu.Lock()
		writes = append(writes, s)
		writeMu.Unlock()
		return len(s), nil
	}
	t.Cleanup(func() { coverStdoutWrite = prevWrite })

	var startedOnce sync.Once
	started := make(chan struct{})
	release := make(chan struct{})
	var releaseOnce sync.Once
	releaseFn := func() { releaseOnce.Do(func() { close(release) }) }
	t.Cleanup(releaseFn)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		startedOnce.Do(func() { close(started) })
		<-release
		w.Header().Set("Content-Type", "image/png")
		img := image.NewRGBA(image.Rect(0, 0, 8, 8))
		for i := range img.Pix {
			img.Pix[i] = 255
		}
		_ = png.Encode(w, img)
	}))
	t.Cleanup(server.Close)

	song := structs.Song{
		Id:    42,
		Name:  "cover",
		Album: structs.Album{PicUrl: server.URL + "/cover.png"},
	}
	n := &Netease{App: app}
	n.lyricRenderer = &LyricRenderer{netease: n, isVisible: true, lyricStartRow: 5, lyricLines: 3}
	r := NewCoverRenderer(n, songInfoTestState{song: song})
	r.kittySupport = true

	viewDone := make(chan struct{})
	go func() {
		defer close(viewDone)
		r.View(app, app.Main())
	}()

	select {
	case <-viewDone:
	case <-time.After(2 * time.Second):
		t.Fatal("View blocked while fetching the static cover")
	}
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("cover fetch never started")
	}
	releaseFn()

	deadline := time.Now().Add(3 * time.Second)
	for {
		r.View(app, app.Main())
		r.mu.Lock()
		rendered := r.imageRendered
		r.mu.Unlock()
		if rendered {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("async cover result was never applied")
		}
		time.Sleep(10 * time.Millisecond)
	}

	writeMu.Lock()
	joined := strings.Join(writes, "")
	writeMu.Unlock()
	if !strings.Contains(joined, "a=T") {
		t.Fatalf("cover image sequence was not written: %q", joined)
	}
}
