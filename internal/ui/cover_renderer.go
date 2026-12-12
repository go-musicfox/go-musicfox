// Package ui implements the music client terminal interface.
package ui

import (
	"context"
	"fmt"
	"image"
	"log/slog"
	"os"
	"runtime"
	"strings"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"
	lipgloss "charm.land/lipgloss/v2"
	"github.com/anhoder/foxful-cli/model"

	"github.com/go-musicfox/go-musicfox/internal/configs"
	"github.com/go-musicfox/go-musicfox/internal/structs"
	"github.com/go-musicfox/go-musicfox/internal/types"
	"github.com/go-musicfox/go-musicfox/internal/ui/kitty"
	"github.com/go-musicfox/go-musicfox/utils/app"
	"github.com/go-musicfox/go-musicfox/utils/slogx"
)

// placeBackoffInitial is the first retry delay after a failed placement
// (tmux pane offset query).
const placeBackoffInitial = time.Second

// placeBackoffMax caps the exponential placement retry delay.
const placeBackoffMax = 30 * time.Second

// staticFetchBackoffInitial is the first retry delay after a failed static
// cover fetch. It prevents a broken cover URL from re-running a blocking
// network request on every View call.
const staticFetchBackoffInitial = time.Second

// staticFetchBackoffMax caps the exponential static fetch retry delay.
const staticFetchBackoffMax = 30 * time.Second

const (
	coverWriteTraceMinBytes = 1024
	coverWriteSlowThreshold = 200 * time.Millisecond

	imageSingleMaxBytes      = 768 * 1024
	imageRateBytes           = 1024 * 1024
	imageBurstBytes          = 1024 * 1024
	imageSlowCooldownInitial = 5 * time.Second
	imageSlowCooldownMax     = 30 * time.Second

	// maxSpinFrames bounds one animation's frame count. The configured
	// rotation duration is preserved by lowering the effective FPS when the
	// requested fps*duration exceeds this limit; 60 fps * 30s would otherwise
	// require 1800 encoded frames and an unbounded terminal-side frame store.
	maxSpinFrames = 360

	// spinFrameBatchSize bounds how many generated frames are held before
	// being written to the terminal.
	spinFrameBatchSize = 16

	// tmuxMaxFrameBatchBytes keeps a wrapped tmux passthrough packet below
	// tmux's default input-buffer limit (1 MiB).
	tmuxMaxFrameBatchBytes = 512 * 1024
)

// coverStdoutWrite is the actual stdout write used by writeStdout. Tests stub it.
var coverStdoutWrite = func(s string) (int, error) {
	return os.Stdout.WriteString(s)
}

var (
	tmuxCoverDisabledLogOnce sync.Once
	imageOversizeLogOnce     sync.Once
	coverTmuxPaneOffset      = kitty.TmuxPaneOffset
)

type coverWriteResult struct {
	written  int
	duration time.Duration
	err      error
}

func (r coverWriteResult) complete(want int) bool {
	return r.err == nil && r.written == want
}

// logTmuxCoverDisabledOnce explains once why covers are suppressed inside
// tmux when the experimental passthrough flag is not opted in, so a silent
// blank cover area is not mistaken for a rendering bug.
func logTmuxCoverDisabledOnce() {
	tmuxCoverDisabledLogOnce.Do(func() {
		slog.Warn("cover: kitty graphics disabled inside tmux (set main.lyric.cover.tmuxPassthrough=true to enable rate-limited static covers)")
	})
}

// CoverRenderer is a dedicated UI component for rendering album cover images
// using the Kitty graphics protocol.
type CoverRenderer struct {
	netease      *Netease
	state        playerRendererState
	imageCache   *kitty.ImageCache
	kittySupport bool

	mu sync.Mutex
	// writeMu serializes direct os.Stdout writes from the render thread, the
	// animation goroutine and Close(), so kitty sequences never interleave
	// and corrupt the escape stream.
	writeMu       sync.Mutex
	currentSongID int64  // Track currently displayed song to avoid redundant renders
	cachedSeq     string // Cached kitty sequence
	lastStartRow  int    // Last rendered start row position
	lastStartCol  int    // Last rendered start column position
	imageRendered bool   // Whether the image has been rendered to terminal
	imageVisible  bool   // Whether an image may still be on screen (survives resize resets)
	forceRerender bool   // Force re-render on next View call (set after resize)
	skipFrames    int    // Number of View calls to skip before rendering (for resize timing)

	animImageID     uint32      // ID for animated cover
	lastPlayerState types.State // Track player state to control animation

	renderingID int64              // Song ID currently being rendered in background
	renderChan  chan renderResult  // Channel for async render results
	cancelFunc  context.CancelFunc // Function to cancel the current rendering goroutine

	// Static covers are fetched and encoded off the render thread. staticChan
	// carries at most one result; staticRenderToken invalidates results that
	// belong to a cancelled request.
	staticChan          chan staticRenderResult
	staticRenderToken   uint64
	staticRequestSongID int64
	staticTokenSeq      uint64
	staticFailSongID    int64
	staticFailAt        time.Time
	staticBackoff       time.Duration
	// staticDone closes when the current static fetch goroutine exits; tests
	// use it to avoid leaving image work running across cases.
	staticDone chan struct{}

	// Display dimensions
	cols int
	rows int

	// lastBgTransparent tracks whether the previous frame used a transparent
	// app background. When it changes, the cached kitty sequence is invalidated
	// so the cover is re-rendered with the correct z-index.
	lastBgTransparent bool

	// placeFailAt/placeBackoff implement an exponential retry backoff after
	// a failed placement (tmux pane offset query): without it, render
	// retries (song change, resize, mouse-driven rerender — even while
	// music is paused) would regenerate and rewrite megabytes of animation
	// frame data every frame while the offset query keeps failing. Guarded
	// by mu.
	placeFailAt  time.Time
	placeBackoff time.Duration

	limiterOnce  sync.Once
	writeLimiter *imageLimiter
}

func coverDebugEnabled() bool {
	return configs.AppConfig != nil && configs.AppConfig.Main.Debug
}

func coverWriteIsSlow(d time.Duration) bool {
	return d > coverWriteSlowThreshold
}

func coverWriteShouldTraceBegin(debug bool, n int) bool {
	return debug && n >= coverWriteTraceMinBytes
}

type renderResult struct {
	songID   int64
	sequence string
	startRow int
	startCol int
	cols     int
	rows     int
	animID   uint32
	// ok reports whether the animation placement (including the pane offset
	// query it depends on) succeeded. On failure the sequence is empty and
	// the receiver must not apply it to the terminal.
	ok bool
}

type staticRenderResult struct {
	token    uint64
	songID   int64
	sequence string
	cols     int
	rows     int
	err      error
}

// NewCoverRenderer creates a new cover image renderer component.
func NewCoverRenderer(netease *Netease, state playerRendererState) *CoverRenderer {
	kittySupport := kitty.IsSupported()

	r := &CoverRenderer{
		netease:      netease,
		state:        state,
		imageCache:   kitty.NewImageCache(10),
		kittySupport: kittySupport,
		animImageID:  kitty.NewImageID(),
		renderChan:   make(chan renderResult, 1),
		staticChan:   make(chan staticRenderResult, 1),
	}
	r.logCoverEnvSnapshot()
	return r
}

func (r *CoverRenderer) logCoverEnvSnapshot() {
	show, spin, tmuxPass := false, false, false
	var frameRate configs.FrameRate
	visualizerEnable := false
	playerEngine := ""
	debug := false
	if cfg := configs.AppConfig; cfg != nil {
		show = cfg.Main.Lyric.Cover.Show
		spin = cfg.Main.Lyric.Cover.Spin
		tmuxPass = cfg.Main.Lyric.Cover.TmuxPassthrough
		frameRate = cfg.Main.FrameRate
		visualizerEnable = cfg.Main.Visualizer.Enable
		playerEngine = cfg.Player.Engine
		debug = cfg.Main.Debug
	}
	// One-shot startup snapshot (not a periodic probe). Flush once so a
	// hard kill shortly after launch still leaves the env line on disk.
	slog.Info("cover: env snapshot",
		slog.Int("pid", os.Getpid()),
		slog.Uint64("rssBytes", processRSSBytes()),
		slog.String("TERM", os.Getenv("TERM")),
		slog.String("TERM_PROGRAM", os.Getenv("TERM_PROGRAM")),
		slog.Bool("tmux", os.Getenv("TMUX") != ""),
		slog.Bool("herdr", kitty.IsHerdr()),
		slog.Bool("kittySupport", r.kittySupport),
		slog.Bool("kittyTmuxPassthrough", kitty.UseTmuxPassthrough()),
		slog.Bool("cover.show", show),
		slog.Bool("cover.spin", spin),
		slog.Bool("cover.tmuxPassthrough", tmuxPass),
		slog.Int("frameRate", int(frameRate)),
		slog.Bool("visualizer.enable", visualizerEnable),
		slog.String("player.engine", playerEngine),
		slog.Bool("debug", debug),
	)
	slogx.Flush()
}

// IsEnabled returns whether cover rendering is enabled and supported.
func (r *CoverRenderer) IsEnabled() bool {
	return configs.AppConfig.Main.Lyric.Cover.Show && r.isAvailable()
}

// isAvailable checks transport support independently of a page's visibility setting.
func (r *CoverRenderer) isAvailable() bool {
	if !r.kittySupport {
		return false
	}
	// Require an explicit opt-in before sending image payloads through tmux.
	// The enabled path uses static covers, resizing, rate limits and cooldown.
	if kitty.UseTmuxPassthrough() && !configs.AppConfig.Main.Lyric.Cover.TmuxPassthrough {
		logTmuxCoverDisabledOnce()
		return false
	}
	return true
}

// Update handles UI messages, primarily for resizing.
func (r *CoverRenderer) Update(msg tea.Msg, a *model.App) {
	if !r.IsEnabled() {
		return
	}

	switch msg.(type) {
	case tea.WindowSizeMsg:
		// Pane offsets change when the window is resized or panes are
		// rearranged; drop the cached geometry so the next render re-queries.
		if kitty.UseTmuxPassthrough() {
			kitty.InvalidateTmuxPaneOffset()
		}
		// Reset state to force re-render after resize
		// Note: Don't calculate dimensions here - netease.WindowWidth/Height
		// might not be updated yet. We'll calculate in View instead.
		r.mu.Lock()
		r.cancelPendingRenderLocked()
		r.renderingID = 0
		r.cachedSeq = ""
		r.imageRendered = false
		r.lastStartRow = 0
		r.lastStartCol = 0
		r.currentSongID = 0
		r.forceRerender = true // Force re-render on next View call
		r.cols = 0             // Reset to trigger recalculation in View
		r.rows = 0
		r.skipFrames = 2 // Skip 2 frames to let bubbletea finish redrawing
		r.mu.Unlock()
	}
}

// coverStartRowFor returns the 0-based row where a cover of `rows` rows starts
// so its vertical center matches the lyric block's center. Callers converting
// to the terminal's 1-based cursor row add one.
func coverStartRowFor(lyricStartRow, lyricLines, rows int) int {
	return lyricStartRow + (lyricLines-rows)/2
}

// calculateDimensions calculates the cover image display dimensions.
func (r *CoverRenderer) calculateDimensions() {
	main := r.netease.MustMain()
	spaceHeight := r.netease.EffectiveWindowHeight() - FixedTopBottomRows - main.MenuBottomRow() - r.netease.SpectrumLines(main)

	if spaceHeight < MinSpaceHeight {
		r.rows = 0
		r.cols = 0
		return
	}

	// Get width ratio from config, default to 0.3 if not set or invalid
	widthRatio := configs.AppConfig.Main.Lyric.Cover.WidthRatio
	if widthRatio <= 0 || widthRatio > 1 {
		widthRatio = DefaultCoverWidthRatio
	}

	windowWidth := r.netease.WindowWidth()
	r.cols = max(int(float64(windowWidth)*widthRatio), MinCoverCols) // Minimum width

	// Calculate rows to maintain square visual aspect ratio
	// Terminal cells are typically 2:1 (twice as tall as wide, e.g., 8x16 pixels)
	// So rows = cols / 2 makes the image appear visually square
	r.rows = max(r.cols/TerminalCellAspectRatio, MinCoverRows)
	// Don't exceed available space
	if r.rows > spaceHeight {
		r.rows = spaceHeight
		// Adjust cols to maintain square aspect ratio (cols = rows * 2)
		r.cols = r.rows * TerminalCellAspectRatio
	}
}

// rectsOverlap returns true if two rectangles overlap.
// All coordinates are 0-indexed.
func rectsOverlap(x1, y1, w1, h1, x2, y2, w2, h2 int) bool {
	return x1 < x2+w2 && x1+w1 > x2 && y1 < y2+h2 && y1+h2 > y2
}

// isAppBackgroundTransparent returns true when the current theme's app
// background is transparent.
func isAppBackgroundTransparent(a *model.App) bool {
	bg := a.StyleSet().AppBackground.GetBackground()
	_, isNoColor := bg.(lipgloss.NoColor)
	return isNoColor
}

// View renders the cover image component.
// This component writes directly to stdout for kitty graphics,
// bypassing bubbletea's rendering pipeline which may not handle APC sequences correctly.
func (r *CoverRenderer) View(a *model.App, main *model.Main) (view string, lines int) {
	if !r.IsEnabled() {
		return "", 0
	}

	if r.cols == 0 || r.rows == 0 {
		r.calculateDimensions()
	}
	if r.rows == 0 {
		r.hideIfVisible()
		return "", 0
	}
	windowHeight := r.netease.EffectiveWindowHeight()

	lyricStartRow, lyricLines := r.netease.GetLyricPosition()
	// The cover is positioned relative to the lyric block; when the lyric area
	// is hidden (resize), remove the stale image instead of leaving it floating
	// over the menu.
	if lyricLines == 0 {
		r.hideIfVisible()
		return "", 0
	}

	// Vertically center the cover on the lyric block. Centering on the last
	// lyric line (the previous behavior) shifted the cover down further as the
	// block grew (3 vs 5 lines), so the two blocks looked misaligned.
	// Kitty cursor positions are 1-based; lyric rows are 0-based, so add one.
	coverStartRow := coverStartRowFor(lyricStartRow, lyricLines, r.rows) + 1
	if coverStartRow < main.MenuBottomRow()+1 {
		coverStartRow = main.MenuBottomRow() + 1
	}

	// If cover can't fit at all, skip rendering
	if r.rows > windowHeight-FixedTopBottomRows {
		return "", 0
	}

	// Calculate start column. In centerEverything mode, center the cover and the
	// lyric block together as a single group so they stay visually grouped and
	// centered in the window; otherwise align with the menu arrow.
	coverStartCol := max(main.MenuStartColumn(), 1)
	if main.CenterEverything() {
		if c, _, _ := centeredCoverLyricLayout(r.netease.WindowWidth(), r.cols); c > 0 {
			coverStartCol = c
		}
	}
	return r.viewAt(a, coverStartCol, coverStartRow, r.cols, r.rows)
}

// viewAt renders into an explicit terminal rectangle using 1-based coordinates.
func (r *CoverRenderer) viewAt(a *model.App, coverStartCol, coverStartRow, cols, rows int) (string, int) {
	if !r.isAvailable() {
		return "", 0
	}
	playerState := r.state.State()
	if playerState != types.Playing && playerState != types.Paused {
		return "", 0
	}
	if cols <= 0 || rows <= 0 {
		r.hideIfVisible()
		return "", 0
	}
	r.mu.Lock()
	resized := r.cols != cols || r.rows != rows
	r.mu.Unlock()
	if resized {
		r.ClearDisplayed()
		r.mu.Lock()
		r.cols, r.rows = cols, rows
		r.forceRerender = true
		r.mu.Unlock()
	}
	r.mu.Lock()
	if r.skipFrames > 0 {
		r.skipFrames--
		r.mu.Unlock()
		return "", 0
	}
	r.mu.Unlock()

	song := r.state.CurSong()
	picURL := getCoverURL(song)

	if picURL == "" {
		r.hideIfVisible()
		return "", 0
	}

	// Choose the cover z-index based on whether the app background is
	// transparent. Transparent backgrounds let the cover render below the
	// text grid (z < 0), with popups naturally occluding it. Opaque
	// backgrounds require z > 0 and explicit collision detection.
	isTransparent := isAppBackgroundTransparent(a)

	r.mu.Lock()
	if isTransparent {
		kitty.CoverZIndex = -2000000000
	} else {
		kitty.CoverZIndex = 1
	}
	// Capture the z-index under the lock: the animation goroutine renders
	// asynchronously and must not read the mutable global (it races with the
	// next View() call that may flip it on a theme change).
	zIndex := kitty.CoverZIndex
	// Invalidate cached sequences when background transparency changes,
	// since the kitty sequence embeds a z-index that is now stale.
	// Always clear the image cache regardless of current render state:
	// the next View() pass must regenerate sequences with the correct z-index.
	if r.lastBgTransparent != isTransparent {
		r.imageCache.Clear()
		r.cachedSeq = ""
		r.imageRendered = false
	}
	r.lastBgTransparent = isTransparent

	// Popup collision detection: hide cover when a modal overlaps the cover area.
	// Only needed for opaque backgrounds; transparent backgrounds let the text
	// grid and popup cells naturally cover the cover via z-order.
	if !isTransparent {
		if mx, my, mw, mh, ok := a.TopModalBounds(); ok {
			if rectsOverlap(coverStartCol-1, coverStartRow-1, r.cols, r.rows, mx, my, mw, mh) {
				if r.imageRendered || r.imageVisible {
					r.writeKitty(kitty.DeleteAllImages())
					r.imageRendered = false
					r.imageVisible = false
					r.cachedSeq = ""
				}
				r.mu.Unlock()
				return "", 0
			}
		}
	}
	r.mu.Unlock()

	// Check if we need to re-render
	r.mu.Lock()
	forceRerender := r.forceRerender
	songChanged := song.Id != r.currentSongID
	positionChanged := r.lastStartRow != coverStartRow || r.lastStartCol != coverStartCol
	// Placement backoff: while active, no new render is spawned even if the
	// conditions below hold (song change / resize / theme change included);
	// the capped backoff guarantees a retry eventually happens.
	backoffActive := r.placeBackoffActive(time.Now())

	spin := configs.AppConfig.Main.Lyric.Cover.Spin && !kitty.RequiresStaticImages()

	if spin {
		// Native Animation Mode
		// 1. Check for Async Results (Non-blocking)
		select {
		case res := <-r.renderChan:
			// Ignore results generated for a previous page or terminal geometry.
			if res.songID == song.Id && res.startRow == coverStartRow && res.startCol == coverStartCol && res.cols == r.cols && res.rows == r.rows {
				if !res.ok {
					// Placement failed (e.g. pane offset query): keep the
					// currently displayed cover untouched, clear the
					// rendering flag and arm the exponential backoff so the
					// next spawn is delayed instead of regenerating and
					// rewriting megabytes of frame data every frame.
					if r.renderingID == res.songID {
						r.renderingID = 0
					}
					r.recordPlaceFailure(time.Now())
					r.mu.Unlock()
					return "", 0
				}
				// Apply the placement first, then start the animation only if
				// the player is still playing. A generation that finishes
				// while paused must not begin spinning; the pause/resume
				// branch above starts it on the next resume.
				r.writeStdout(res.sequence)
				if startSeq := animationStartFor(playerState, res.animID); startSeq != "" {
					r.writeKitty(startSeq)
				}

				r.currentSongID = res.songID
				r.animImageID = res.animID
				r.lastStartRow = res.startRow
				r.lastStartCol = res.startCol
				r.imageRendered = true
				r.imageVisible = true
				r.forceRerender = false
				r.renderingID = 0               // Clear rendering flag
				r.lastPlayerState = playerState // Initialize player state
				r.recordPlaceSuccess()          // Placement succeeded, reset backoff

				// Successfully updated, return immediately to avoid re-triggering logic below
				r.mu.Unlock()
				return "", 0
			} else {
				// Old result for different song, ignore but clear flag if it matched
				if r.renderingID == res.songID {
					r.renderingID = 0
				}
			}
		default:
			// No results pending
		}

		// Check if player state changed (pause/resume)
		stateChanged := playerState != r.lastPlayerState
		if stateChanged && r.imageRendered && r.animImageID != 0 {
			if playerState == types.Paused {
				// Pause animation
				r.writeKitty(kitty.StopAnimation(r.animImageID))
			} else if playerState == types.Playing && r.lastPlayerState == types.Paused {
				// Resume animation
				r.writeKitty(kitty.StartAnimation(r.animImageID))
			}
			r.lastPlayerState = playerState
		}

		// 2. Short-circuit if state is perfect
		if !forceRerender && !songChanged && !positionChanged && r.imageRendered && song.Id != 0 {
			r.mu.Unlock()
			return "", 0
		}

		// 3. If we are already generating this song, just wait
		if r.renderingID == song.Id {
			r.mu.Unlock()
			return "", 0
		}

		// 4. Start Async Generation
		// Only if we actually have something to render, and not while a
		// placement failure backoff is active: mouse-driven rerenders can
		// re-enter View every frame (even while music is paused), and without
		// the gate each retry would regenerate and rewrite megabytes of
		// frame data after the failed placement.
		if (songChanged || forceRerender || !r.imageRendered || positionChanged) && song.Id != 0 && !backoffActive {
			// Cancel previous work if any
			if r.cancelFunc != nil {
				r.cancelFunc()
			}
			// Create cancellable context
			ctx, cancel := context.WithCancel(context.Background())
			r.cancelFunc = cancel

			r.renderingID = song.Id

			// Use double-buffering: Prepare new ID, then swap and delete old
			// Capture current (old) ID to delete later
			oldAnimID := r.animImageID
			newAnimID := kitty.NewImageID()

			r.mu.Unlock() // Release lock before spawning goroutine

			// Capture variables for closure
			go func(ctx context.Context, bgSong structs.Song, bgUrl string, bgRow, bgCol int, bgCols, bgRows int, bgAnimID uint32, oldBgAnimID uint32, bgZIndex int) {
				// Render the static fallback first, entirely off the render
				// thread: the network fetch and PNG encode used to block View
				// here before the frame goroutine was even spawned. It still
				// runs before frame generation, so the cover appears as soon
				// as the image is available.
				renderStaticForAnimation(ctx, bgSong, bgUrl, bgRow, bgCol, bgCols, bgRows, r, bgAnimID, bgZIndex)
				// In tmux passthrough mode the pane offset must be known
				// before any frame data is generated or written: on failure
				// the placement cannot be built, and frame data written
				// beforehand (megabytes, wrapped in DCS passthrough) would be
				// wasted and re-written on every retry — an output flood
				// driven even by mouse motion while music is paused. Query
				// once up front; on failure report without any stdout output
				// so View clears renderingID and arms the backoff. On success
				// the captured offset is reused for the placement (a few
				// seconds of staleness while frames are generated is
				// acceptable; the next song change re-queries). The static
				// image rendered at the start of this goroutine queried the
				// offset separately; its result is shared through the short
				// kitty-level offset cache.
				var paneTop, paneLeft int
				if kitty.UseTmuxPassthrough() {
					top, left, ok := kitty.TmuxPaneOffset()
					if !ok {
						select {
						case <-ctx.Done():
							return
						case r.renderChan <- renderResult{songID: bgSong.Id, startRow: bgRow, startCol: bgCol, cols: bgCols, rows: bgRows, ok: false}:
						}
						return
					}
					paneTop, paneLeft = top, left
				}

				// Fetch image with timeout (derived from cancellable context)
				fetchCtx, fetchCancel := context.WithTimeout(ctx, 15*time.Second)
				defer fetchCancel()

				img, err := r.imageCache.GetImage(fetchCtx, bgUrl, bgCols, bgRows)
				if err != nil || img == nil {
					// Log error but don't reset renderingID to avoid retry loops.
					// If we failed, we failed. Wait for song change.
					return
				}

				// Check for cancellation after network call
				select {
				case <-ctx.Done():
					return
				default:
				}

				// Bound the frame count and keep the configured rotation
				// duration by lowering the effective FPS when necessary.
				spinFPS := configs.AppConfig.Main.Lyric.Cover.SpinFPS
				spinDuration := configs.AppConfig.Main.Lyric.Cover.SpinDuration
				frameCount, frameDuration := spinFramePlan(spinFPS, spinDuration)

				// Calculate step size (degrees per frame) to complete 360 degrees
				step := 360.0 / float64(frameCount)

				// Use available CPU cores, capped by the batch size.
				numWorkers := max(runtime.NumCPU(), 4)
				srcRGBA := kitty.EnsureRGBA(img)
				tmuxMode := kitty.UseTmuxPassthrough()

				// Generate and write bounded batches: peak memory is limited to
				// spinFrameBatchSize encoded frames instead of the whole
				// animation, and cancellation is checked between batches.
				for from := 0; from < frameCount; from += spinFrameBatchSize {
					to := min(from+spinFrameBatchSize, frameCount)
					workers := min(numWorkers, to-from)
					seqs, ok := renderSpinFrameBatch(ctx, srcRGBA, bgAnimID, frameDuration, from, to, step, workers)
					if !ok {
						return
					}
					if !r.writeSpinFrameBatch(ctx, seqs, tmuxMode) {
						return
					}
				}

				select {
				case <-ctx.Done():
					return
				default:
				}

				// Assemble the placement sequence; the placement is built
				// from the pane offset captured at goroutine start — do not
				// re-query here. Animation start is decided by View when the
				// result is consumed, so a generation that finishes while
				// paused does not start spinning.
				sequence, seqOK := buildAnimationSequence(bgAnimID, oldBgAnimID, frameDuration, bgRow, bgCol, bgCols, bgZIndex, paneTop, paneLeft)

				// Send result (only if not cancelled); seqOK=false tells the
				// receiver the placement failed and must not be applied.
				select {
				case <-ctx.Done():
					return
				case r.renderChan <- renderResult{
					songID:   bgSong.Id,
					sequence: sequence,
					startRow: bgRow,
					startCol: bgCol,
					animID:   bgAnimID,
					cols:     bgCols,
					rows:     bgRows,
					ok:       seqOK,
				}:
				}
			}(ctx, song, picURL, coverStartRow, coverStartCol, r.cols, r.rows, newAnimID, oldAnimID, zIndex)

			return "", 0
		}

		r.mu.Unlock()
		return "", 0
	}

	// Static Logic
	// Consume at most one asynchronous result. Fetching and PNG encoding run
	// off the render thread; applying the result here keeps every terminal
	// write on the View goroutine and preserves write ordering.
	select {
	case res := <-r.staticChan:
		if res.token == r.staticRenderToken {
			r.staticRenderToken = 0
			r.staticRequestSongID = 0
			r.cancelFunc = nil
			if res.err != nil {
				r.recordStaticFailureLocked(res.songID, time.Now())
				r.mu.Unlock()
				slog.Debug("CoverRenderer: failed to fetch image", slog.Any("error", res.err))
				return "", 0
			}
			if res.songID == song.Id && res.cols == r.cols && res.rows == r.rows {
				seq := res.sequence
				r.mu.Unlock()
				written := r.writeToTerminal(seq, coverStartRow, coverStartCol, true)
				r.mu.Lock()
				if written {
					r.currentSongID = res.songID
					r.cachedSeq = seq
					r.lastStartRow = coverStartRow
					r.lastStartCol = coverStartCol
					r.imageRendered = true
					r.imageVisible = true
					r.forceRerender = false
					r.resetStaticFailureLocked()
					r.recordPlaceSuccess()
				} else if !r.placeBackoffActive(time.Now()) {
					// A limiter rejection already armed the backoff; a tmux
					// offset failure did not.
					r.recordPlaceFailure(time.Now())
				}
				r.mu.Unlock()
				return "", 0
			}
			// The result is for a stale geometry; drop it and let the next
			// View request the cover for the current layout.
			r.mu.Unlock()
			return "", 0
		}
		// A stale result from a cancelled request: ignore it.
	default:
	}

	// A new song invalidates an in-flight fetch for the previous one. Do not
	// cancel just because the displayed song differs: currentSongID is still
	// the previous image until the async result is committed.
	if r.staticRenderToken != 0 && r.staticRequestSongID != song.Id {
		r.cancelPendingRenderLocked()
	}

	// If force rerender is set (e.g., after resize), skip all caching logic
	if !forceRerender {
		// If nothing changed and image is already rendered, skip
		if !songChanged && !positionChanged && r.imageRendered && r.cachedSeq != "" && song.Id != 0 {
			r.mu.Unlock()
			return "", 0
		}

		// If only position changed but same song, re-render at new position
		// (skipped while the placement backoff is active; the fall-through
		// gate below returns instead).
		if !songChanged && r.cachedSeq != "" && song.Id != 0 && !backoffActive {
			seq := r.cachedSeq
			r.mu.Unlock()
			written := r.writeToTerminal(seq, coverStartRow, coverStartCol, true)
			r.mu.Lock()
			if written {
				r.lastStartRow = coverStartRow
				r.lastStartCol = coverStartCol
				r.imageRendered = true
				r.imageVisible = true
				r.recordPlaceSuccess()
			}
			r.mu.Unlock()
			return "", 0
		}
	}
	r.mu.Unlock()

	// Throttle fetch/render retries while either backoff is active.
	if backoffActive {
		return "", 0
	}

	r.mu.Lock()
	now := time.Now()
	if r.staticRenderToken != 0 || r.staticRetryActiveLocked(song.Id, now) {
		r.mu.Unlock()
		return "", 0
	}

	// Start the fetch off the render thread. The token lets the receiver
	// discard results that belong to a cancelled song, resize, or page.
	if r.cancelFunc != nil {
		r.cancelFunc()
	}
	ctx, cancel := context.WithCancel(context.Background())
	r.cancelFunc = cancel
	if r.staticChan == nil {
		r.staticChan = make(chan staticRenderResult, 1)
	}
	r.staticTokenSeq++
	token := r.staticTokenSeq
	r.staticRenderToken = token
	r.staticRequestSongID = song.Id
	done := make(chan struct{})
	r.staticDone = done
	cols, rows = r.cols, r.rows
	r.mu.Unlock()

	go func(ctx context.Context, token uint64, song structs.Song, picURL string, cols, rows, zIndex int) {
		defer close(done)
		fetchCtx, fetchCancel := context.WithTimeout(ctx, 15*time.Second)
		defer fetchCancel()

		seq, err := r.imageCache.GetOrFetchWithZIndex(fetchCtx, picURL, cols, rows, zIndex)
		if err == nil && seq == "" {
			err = fmt.Errorf("empty cover image sequence")
		}

		select {
		case <-ctx.Done():
			return
		case r.staticChan <- staticRenderResult{
			token:    token,
			songID:   song.Id,
			sequence: seq,
			cols:     cols,
			rows:     rows,
			err:      err,
		}:
			r.requestRerender()
		}
	}(ctx, token, song, picURL, cols, rows, zIndex)

	return "", 0
}

// writeStdout serializes direct terminal writes from the cover renderer
// (View, animation goroutines, Close) so kitty sequences never interleave.
//
// Intentionally does not Sync(): Kitty image payloads can be large, and
// Sync() blocks until the PTY consumer drains. If the terminal GPU path is
// stalled (the Ghostty + tmux failure mode), Sync turns a soft lag into a
// hard hang that can freeze the UI thread and contribute to watchdog
// timeouts. The kernel still delivers writes through the PTY buffer.
func (r *CoverRenderer) writeStdout(s string) coverWriteResult {
	r.writeMu.Lock()
	defer r.writeMu.Unlock()

	n := len(s)
	debug := coverDebugEnabled()
	if coverWriteShouldTraceBegin(debug, n) {
		// Event-driven only (no periodic probe). Match upstream debug style:
		// log when something happens; do not fsync on every debug line.
		slog.Debug("cover: stdout write begin",
			slog.Int("bytes", n),
			slog.Uint64("rssBytes", processRSSBytes()),
			slog.Int("goroutines", runtime.NumGoroutine()),
		)
	}

	start := time.Now()
	written, err := coverStdoutWrite(s)
	dur := time.Since(start)

	if coverWriteShouldTraceBegin(debug, n) {
		limitState := r.imageLimiter().snapshot(time.Now())
		slog.Debug("cover: stdout write end",
			slog.Int("bytes", n),
			slog.Duration("duration", dur),
			slog.Int("n", written),
			slog.Any("err", err),
			slog.Uint64("rssBytes", processRSSBytes()),
			slog.Int("goroutines", runtime.NumGoroutine()),
			slog.Int64("imageAdmittedBytes", limitState.admittedBytes),
			slog.Int64("imageLimitedCount", limitState.limitedCount),
			slog.Duration("imageCooldownRemaining", limitState.cooldownRemaining),
		)
	}
	if coverWriteIsSlow(dur) {
		slog.Warn("cover: stdout write slow",
			slog.Int("bytes", n),
			slog.Duration("duration", dur),
			slog.Uint64("rssBytes", processRSSBytes()),
		)
		// Flush only on Warn: survives hard kill without turning debug into
		// a continuous fsync load.
		slogx.Flush()
	}
	return coverWriteResult{written: written, duration: dur, err: err}
}

// writeKitty writes a bare kitty APC sequence, wrapping it in tmux DCS
// passthrough when running in tmux passthrough mode (Wrap checks the mode
// itself). For positioning writes use writePositioned instead: pane-relative
// cursor sequences must not be passed through to the outer terminal.
func (r *CoverRenderer) writeKitty(s string) {
	r.writeStdout(kitty.Wrap(s))
}

// writePositioned writes the kitty image sequence positioned at the given
// 1-based in-pane row/column and reports whether anything was written.
// Non-tmux mode uses bare positioning; Herdr image writes are budgeted.
// In tmux passthrough mode,
// positioning must target the outer terminal's absolute cursor: tmux only
// restores the real cursor to the focused pane on redraw, so pane-relative
// CUP sequences would paint the image at whatever pane currently owns the
// cursor. Instead, the pane offset is queried via `tmux display -p` and the
// whole payload (save outer cursor + absolute CUP + image + restore outer
// cursor) is wrapped into a single DCS passthrough packet to avoid races with
// tmux redrawing. If the pane offset cannot be queried, nothing is written —
// better to skip the cover than paint it into another pane — and callers must
// not mark the render as successful so the next frame retries.
func (r *CoverRenderer) writePositioned(startRow, startCol int, imageSeq string, deleteOld bool) bool {
	if kitty.UseTmuxPassthrough() {
		top, left, ok := coverTmuxPaneOffset()
		if !ok {
			slog.Debug("CoverRenderer: failed to query tmux pane offset, skipping cover render")
			return false
		}
		payload := kitty.BuildTmuxPositionedPayload(top, left, startRow, startCol, imageSeq, deleteOld)
		wrapped := kitty.Wrap(payload)
		if imageSeq == "" {
			r.writeStdout(wrapped)
			return true
		}
		return r.writeImageLimited(wrapped)
	}

	// Direct positioning, including Herdr panes.
	// Build the output sequence
	var output string

	// Delete previous images only when requested (e.g., when song changes)
	if deleteOld {
		output += kitty.DeleteAllImages()
	}

	// Save cursor position
	output += "\x1b[s"

	// Move to the cover position (row, col)
	// Using CSI sequence for cursor positioning: ESC [ row ; col H
	output += fmt.Sprintf("\x1b[%d;%dH", startRow, startCol)

	// Output the kitty image sequence
	output += imageSeq

	// Restore cursor position
	output += "\x1b[u"

	if kitty.IsHerdr() && imageSeq != "" {
		return r.writeImageLimited(output)
	}
	r.writeStdout(output)
	return true
}

// writeToTerminal writes the kitty graphics sequence directly to stdout,
// bypassing bubbletea's rendering pipeline. It reports whether anything was
// written (see writePositioned).
// deleteOld controls whether to delete existing images first (only needed when changing images).
func (r *CoverRenderer) writeToTerminal(kittySeq string, startRow, startCol int, deleteOld bool) bool {
	return r.writePositioned(startRow, startCol, kittySeq, deleteOld)
}

// recordPlaceFailure arms the exponential placement backoff: the retry delay
// starts at placeBackoffInitial and doubles on every consecutive failure,
// capped at placeBackoffMax, so a persistently failing placement (tmux pane
// offset query) is retried at most once per window instead of per frame.
// Caller must hold r.mu.
func (r *CoverRenderer) recordPlaceFailure(now time.Time) {
	if r.placeBackoff == 0 {
		r.placeBackoff = placeBackoffInitial
	} else {
		r.placeBackoff = min(r.placeBackoff*2, placeBackoffMax)
	}
	r.placeFailAt = now
}

// placeBackoffActive reports whether a failed placement still suppresses
// render retries at time now. Caller must hold r.mu.
func (r *CoverRenderer) placeBackoffActive(now time.Time) bool {
	return r.placeBackoff > 0 && now.Sub(r.placeFailAt) < r.placeBackoff
}

// recordPlaceSuccess clears the placement backoff after a successful
// placement (static image or animation). Caller must hold r.mu.
func (r *CoverRenderer) recordPlaceSuccess() {
	r.placeFailAt = time.Time{}
	r.placeBackoff = 0
}

// cancelPendingRenderLocked cancels background image work and invalidates any
// result it may still deliver. Caller must hold r.mu.
func (r *CoverRenderer) cancelPendingRenderLocked() {
	if r.cancelFunc != nil {
		r.cancelFunc()
		r.cancelFunc = nil
	}
	r.staticRenderToken = 0
	r.staticRequestSongID = 0
}

// staticRetryActiveLocked reports whether a failed static fetch for songID is
// still inside its retry backoff window. Caller must hold r.mu.
func (r *CoverRenderer) staticRetryActiveLocked(songID int64, now time.Time) bool {
	return r.staticFailSongID == songID &&
		r.staticBackoff > 0 &&
		now.Sub(r.staticFailAt) < r.staticBackoff
}

// recordStaticFailureLocked arms the static fetch retry backoff for songID.
// Consecutive failures for the same song double the delay up to the cap.
// Caller must hold r.mu.
func (r *CoverRenderer) recordStaticFailureLocked(songID int64, now time.Time) {
	if r.staticFailSongID == songID && r.staticBackoff > 0 {
		r.staticBackoff = min(r.staticBackoff*2, staticFetchBackoffMax)
	} else {
		r.staticBackoff = staticFetchBackoffInitial
	}
	r.staticFailSongID = songID
	r.staticFailAt = now
}

// resetStaticFailureLocked clears the static fetch retry state. Caller must
// hold r.mu.
func (r *CoverRenderer) resetStaticFailureLocked() {
	r.staticFailSongID = 0
	r.staticFailAt = time.Time{}
	r.staticBackoff = 0
}

// requestRerender pokes the program so a completed static fetch is applied
// even while playback is paused and no player time tick would trigger a View.
func (r *CoverRenderer) requestRerender() {
	if r.netease == nil || r.netease.App == nil {
		return
	}
	r.netease.Rerender(false)
}

// spinFramePlan derives the bounded frame count and per-frame gap from the
// configured FPS and rotation duration. The duration is preserved: when
// fps*duration exceeds maxSpinFrames, the effective FPS drops instead of
// holding an unbounded number of encoded frames in memory.
func spinFramePlan(fps, duration int) (frameCount, frameDurationMS int) {
	if fps <= 0 || fps > 60 {
		fps = 30
	}
	if duration <= 0 || duration > 30 {
		duration = 6
	}
	frameCount = min(fps*duration, maxSpinFrames)
	if frameCount < 1 {
		frameCount = 1
	}
	frameDurationMS = 1000 * duration / frameCount
	if frameDurationMS < 1 {
		frameDurationMS = 1
	}
	return frameCount, frameDurationMS
}

type spinFrameTask struct {
	index int
	angle float64
}

// renderSpinFrameBatch generates the frame sequences for [from, to) using a
// bounded worker pool. It always closes the task channel and waits for every
// worker before returning, including on cancellation, so a cancelled song
// change cannot leave blocked goroutines holding the frame buffers.
func renderSpinFrameBatch(ctx context.Context, src *image.RGBA, animID uint32, frameDuration, from, to int, step float64, workers int) ([]string, bool) {
	if workers < 1 {
		workers = 1
	}
	seqs := make([]string, to-from)
	tasks := make(chan spinFrameTask, workers*2)

	var wg sync.WaitGroup
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-ctx.Done():
					return
				case task, ok := <-tasks:
					if !ok {
						return
					}
					if task.index == 0 {
						continue
					}
					rotated := kitty.RotateImagePooled(src, task.angle)
					seq, _ := kitty.TransmitFrame(rotated, animID, frameDuration)
					kitty.PutPooledRGBA(rotated)
					seqs[task.index-from] = seq
				}
			}
		}()
	}

dispatch:
	for i := from; i < to; i++ {
		select {
		case tasks <- spinFrameTask{index: i, angle: float64(i) * step}:
		case <-ctx.Done():
			break dispatch
		}
	}
	close(tasks)
	wg.Wait()

	if ctx.Err() != nil {
		return nil, false
	}
	return seqs, true
}

// writeSpinFrameBatch writes one batch of frame sequences. In tmux passthrough
// mode it flushes before a wrapped packet would exceed the tmux input-buffer
// safety budget, so a single huge write is never handed to tmux. The batch
// buffer is released after every call to bound memory.
func (r *CoverRenderer) writeSpinFrameBatch(ctx context.Context, seqs []string, tmuxMode bool) bool {
	var frameData strings.Builder
	flush := func() bool {
		if frameData.Len() == 0 {
			return true
		}
		select {
		case <-ctx.Done():
			return false
		default:
		}
		r.writeKitty(frameData.String())
		frameData.Reset()
		return true
	}

	for _, seq := range seqs {
		if seq == "" {
			continue
		}
		if tmuxMode && frameData.Len() > 0 && frameData.Len()+len(seq) > tmuxMaxFrameBatchBytes {
			if !flush() {
				return false
			}
		}
		frameData.WriteString(seq)
	}
	return flush()
}

// animationStartFor returns the start command only when the player is actually
// playing. The placement is written separately, so a frame generation that
// finishes while paused must not start the terminal-driven animation.
func animationStartFor(state types.State, imageID uint32) string {
	if state != types.Playing {
		return ""
	}
	return kitty.StartAnimation(imageID)
}

// buildAnimationSequence assembles the animation placement sequence (frame
// gap setup, old image delete, new image placement) and reports whether the
// placement succeeded. Animation start is intentionally not part of this
// sequence: it is written by the View thread once it knows the current player
// state, so a generation finishing while paused does not start the animation.
// In non-tmux mode it keeps the original layout: SetFrameGap first, then
// pane-relative cursor save / CUP / PlaceImage / restore, old image delete
// last; it always returns ok=true and ignores paneTop/paneLeft. In tmux
// passthrough mode the whole placement travels as a single wrapped DCS;
// animation control/placement APCs written bare to the pane are consumed by
// tmux as a pane title (dropped or polluting the title) instead of reaching
// the outer terminal. The placement targets the outer terminal's absolute
// cursor (see writePositioned). paneTop/paneLeft must have been queried
// successfully before any frame data was generated (see the render goroutine)
// and are reused here — the function never re-queries. The old image delete is
// merged into the payload so that when the offset query fails nothing is sent
// at all and the old cover stays on screen — a standalone delete packet would
// drop the old cover and leave nothing in its place. The delete is a by-ID
// delete (not a=d,d=a) because the placement only references
// already-transmitted image data: deleting all images would also wipe the new
// animation's data and make a=p fail (the static path can afford d=a only
// because a full re-transmit follows it). The sequence must be written with
// writeStdout (it is already wrapped).
func buildAnimationSequence(animID, oldAnimID uint32, frameDuration, bgRow, bgCol, bgCols, bgZIndex, paneTop, paneLeft int) (string, bool) {
	placement := kitty.PlaceImage(animID, bgCols, 0, bgZIndex)

	if kitty.UseTmuxPassthrough() {
		// Single fully wrapped DCS: frame gap + positioning + placement.
		// Merge the old image delete into the payload; the direct-mode path
		// keeps the delete as a separate plain command appended after the
		// placement.
		if oldAnimID != 0 && oldAnimID != animID {
			placement = kitty.DeleteImage(oldAnimID) + placement
		}
		payload := kitty.SetFrameGap(animID, 1, frameDuration) +
			kitty.BuildTmuxPositionedPayload(paneTop, paneLeft, bgRow, bgCol, placement, false)
		return kitty.Wrap(payload), true
	}

	// Non-tmux path.
	var sb strings.Builder
	sb.WriteString(kitty.SetFrameGap(animID, 1, frameDuration))

	// Placement
	sb.WriteString("\x1b[s")
	fmt.Fprintf(&sb, "\x1b[%d;%dH", bgRow, bgCol)
	sb.WriteString(placement)
	sb.WriteString("\x1b[u")

	// Delete OLD ID
	if oldAnimID != 0 && oldAnimID != animID {
		sb.WriteString(kitty.DeleteImage(oldAnimID))
	}

	return sb.String(), true
}

// renderStaticForAnimation renders a static (non-spinning) version of the cover image
// immediately while the animation is being calculated in the background.
// Animation frames will overwrite this static image when ready.
func renderStaticForAnimation(ctx context.Context, song structs.Song, picURL string, startRow, startCol, cols, rows int, r *CoverRenderer, animID uint32, zIndex int) {
	// In tmux passthrough mode check the pane offset before doing any work:
	// on failure nothing may be written (zero output), not even the image
	// fetch or PNG encode. This query runs before the animation goroutine
	// spawns; the goroutine re-queries separately and shares the result via
	// the short kitty-level offset cache (success or negative cache), with
	// the renderer-level backoff as the flood guard.
	if kitty.UseTmuxPassthrough() {
		if _, _, ok := kitty.TmuxPaneOffset(); !ok {
			return
		}
	}

	img, err := r.imageCache.GetImage(ctx, picURL, cols, rows)
	if err != nil || img == nil {
		return
	}

	// Transmit and display the static image, with the z-index captured by the
	// caller (the global CoverZIndex is mutable and read from this goroutine).
	kittySeq, err := kitty.TransmitAndDisplayWithIDZ(img, cols, rows, animID, zIndex)
	if err != nil {
		return
	}

	// On failure (tmux pane offset query) return before touching any state,
	// so the renderer keeps treating the old cover as current and retries.
	if !r.writePositioned(startRow, startCol, kittySeq, false) {
		return
	}

	r.mu.Lock()
	r.currentSongID = song.Id
	r.cachedSeq = kittySeq
	r.lastStartRow = startRow
	r.lastStartCol = startCol
	r.imageRendered = true
	r.imageVisible = true
	r.recordPlaceSuccess()
	r.mu.Unlock()
}

// ClearCache clears the image cache.
func (r *CoverRenderer) ClearCache() {
	r.imageCache.Clear()
	r.mu.Lock()
	r.cachedSeq = ""
	r.currentSongID = 0
	r.imageRendered = false
	r.mu.Unlock()
}

// GetCoverWidth returns the current cover width in columns.
// Returns 0 if cover is not enabled.
func (r *CoverRenderer) GetCoverWidth() int {
	if !r.IsEnabled() {
		return 0
	}
	if r.cols == 0 {
		r.calculateDimensions()
	}
	return r.cols
}

// GetCoverEndColumn returns the column where the cover ends (start column + width).
// Returns 0 if cover is not enabled.
func (r *CoverRenderer) GetCoverEndColumn() int {
	if !r.IsEnabled() {
		return 0
	}
	main := r.netease.MustMain()
	startCol := max(main.MenuStartColumn(), 1)
	if r.cols == 0 {
		r.calculateDimensions()
	}
	return startCol + r.cols
}

// centeredCoverLyricLayout computes horizontal positions for the cover +
// lyric group in centerEverything mode. It returns the 1-indexed terminal
// column where the cover starts, the number of leading spaces before the
// lyric block, and the lyric block width used to center each lyric line.
//
// The cover, a fixed gap, and the lyric block are treated as one group that is
// centered in the window. lyricWidth is derived from windowWidth (not the
// current lyric text) so the cover's column stays stable while lyrics scroll.
// When coverWidth <= 0 (cover disabled) lyrics center across the full window,
// preserving the previous no-cover behavior.
func centeredCoverLyricLayout(windowWidth, coverWidth int) (coverStartCol, lyricStartCol, lyricWidth int) {
	if coverWidth <= 0 {
		return 1, 0, windowWidth
	}
	gap := CoverRightPadding
	lyricWidth = windowWidth / CenteredLyricBlockDivisor
	if coverWidth+gap+lyricWidth > windowWidth {
		lyricWidth = windowWidth - coverWidth - gap
	}
	if lyricWidth < MinLyricWidth {
		lyricWidth = MinLyricWidth
	}
	groupWidth := coverWidth + gap + lyricWidth
	groupStart := max(0, (windowWidth-groupWidth)/2)
	coverStartCol = groupStart + 1 // 1-indexed terminal column
	lyricStartCol = coverStartCol + coverWidth + gap
	return coverStartCol, lyricStartCol, lyricWidth
}

// getCoverURL extracts the cover URL from a song, with resize parameter.
func getCoverURL(song structs.Song) string {
	picURL := song.PicUrl
	if picURL == "" {
		return ""
	}
	// Add resize parameter for better performance (request smaller image)
	return app.AddResizeParamForPicUrl(picURL, 512)
}

// ClearDisplayed clears the displayed cover image when switching pages.
// hideIfVisible removes the displayed cover when the current layout no longer
// has room for it. imageRendered is reset on resize, so a separate flag tracks
// whether an image may still be on screen.
func (r *CoverRenderer) hideIfVisible() {
	r.mu.Lock()
	visible := r.imageVisible
	r.mu.Unlock()
	if visible {
		r.ClearDisplayed()
	}
}

func (r *CoverRenderer) ClearDisplayed() {
	if !r.isAvailable() {
		return
	}

	r.writeKitty(kitty.DeleteAllImages())

	r.mu.Lock()
	defer r.mu.Unlock()

	r.cancelPendingRenderLocked()
	r.resetStaticFailureLocked()

	r.imageRendered = false
	r.imageVisible = false
	r.cachedSeq = ""
	r.currentSongID = 0
	r.animImageID = 0
	r.renderingID = 0
	r.lastStartRow = 0
	r.lastStartCol = 0
	// Geometry belongs to the page that drew the image. Pages that share this
	// renderer (the standalone playback page) use their own cover size, so a
	// stale width/height would repaint that size on the next page. Reset it so
	// View recalculates for the layout actually rendering now.
	r.cols = 0
	r.rows = 0
}

// Close cleans up the cover renderer, clearing any displayed images.
// This should be called when the application exits.
func (r *CoverRenderer) Close() {
	if !r.kittySupport {
		return
	}

	r.mu.Lock()
	wasRendered := r.imageRendered || r.imageVisible
	r.imageVisible = false
	r.mu.Unlock()

	// Only attempt cleanup if an image was actually rendered
	if !wasRendered {
		r.ClearCache()
		return
	}

	// Delete all Kitty graphics images
	r.writeKitty(kitty.DeleteAllImages())

	// In non-alt-screen mode, we need to be more aggressive with cleanup.
	// Move cursor to where the image was and clear that area.
	// Capture the geometry under the lock, then query the tmux pane offset
	// outside it: the `tmux` subprocess can block for up to tmuxExecTimeout
	// and must not stall other renderers holding r.mu.
	r.mu.Lock()
	startRow, startCol, rows := r.lastStartRow, r.lastStartCol, r.rows
	r.mu.Unlock()

	if startRow > 0 && startCol > 0 && rows > 0 {
		// Build the clear-rows payload (clear each line, moving down).
		var clearLines strings.Builder
		for i := 0; i < rows; i++ {
			clearLines.WriteString("\x1b[2K") // Clear entire line
			if i < rows-1 {
				clearLines.WriteString("\x1b[B") // Move down one line
			}
		}

		if kitty.UseTmuxPassthrough() {
			// The clear sequence must target the outer terminal's absolute
			// cursor (see writePositioned): wrap save/absolute CUP/clear/
			// restore into a single DCS passthrough packet. If the pane
			// offset cannot be queried, skip this cleanup — DeleteAllImages
			// above already removed the image.
			top, left, ok := kitty.TmuxPaneOffset()
			if ok {
				payload := kitty.BuildTmuxPositionedPayload(top, left, startRow, startCol, clearLines.String(), false)
				r.writeStdout(kitty.Wrap(payload))
			}
		} else {
			// Non-tmux path: unchanged behavior.
			var cleanup strings.Builder

			// Save cursor position
			cleanup.WriteString("\x1b[s")

			// Move to where the image started
			fmt.Fprintf(&cleanup, "\x1b[%d;%dH", startRow, startCol)

			// Clear the area where the image was
			cleanup.WriteString(clearLines.String())

			// Restore cursor position
			cleanup.WriteString("\x1b[u")

			r.writeStdout(cleanup.String())
		}
	}

	// Small delay to ensure terminal processes the commands
	// This is especially important in non-alt-screen mode
	time.Sleep(10 * time.Millisecond)

	r.ClearCache()
}
