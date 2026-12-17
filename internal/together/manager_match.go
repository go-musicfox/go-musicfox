package together

import (
	"context"
	"log/slog"
)

// Match reserves one manager until the attempt is adopted or cleaned up.
type Match struct {
	userID   int64
	api      multiAPI
	ctx      context.Context
	cancel   context.CancelFunc
	done     chan struct{}
	released chan struct{}

	room       Room
	snapshot   RoomSnapshot
	err        error
	cleanupErr error
}

// Done closes when the match result is ready for FinishMatch.
func (a *Match) Done() <-chan struct{} { return a.done }

// Cancel invalidates a pending result immediately. Cleanup runs off the UI thread.
func (a *Match) Cancel() { a.cancel() }

// StartMatch reserves the room slot before starting any network requests.
func (m *Manager) StartMatch(userID, songID int64, kind RoomKind) (*Match, error) {
	if kind != KindDouble && kind != KindMulti {
		return nil, ErrMatchRejected
	}
	return m.startMatch(userID, songID, func(api multiAPI, ctx context.Context, id int64) (Room, RoomSnapshot, error) {
		return api.runMatch(ctx, id, kind)
	})
}

func (m *Manager) startMatch(userID, songID int64, run func(multiAPI, context.Context, int64) (Room, RoomSnapshot, error)) (*Match, error) {
	if userID <= 0 {
		return nil, ErrMatchLogin
	}
	if songID <= 0 {
		return nil, errMatchSong
	}
	if !m.reserveRoom() {
		return nil, ErrMatchBusy
	}
	defer m.lifecycle.Unlock()

	api := m.multi
	if api.request == nil {
		api = newMatchAPI()
	}
	ctx, cancel := context.WithCancel(context.Background())
	a := &Match{userID: userID, ctx: ctx, cancel: cancel, done: make(chan struct{}), released: make(chan struct{})}
	m.mu.Lock()
	m.match = a
	m.mu.Unlock()

	go func() {
		defer close(a.released)
		defer cancel()
		a.room, a.snapshot, a.err = run(api, ctx, songID)
		ready := a.err == nil && ctx.Err() == nil
		if ready {
			// Keep ownership until the UI commits or rejects the ACK. Cancel
			// must also work after Done, even if the UI has already gone away.
			a.api = api
			close(a.done)
			<-ctx.Done()
			m.mu.Lock()
			a.api = multiAPI{}
			adopted := m.match != a
			m.mu.Unlock()
			if adopted {
				return
			}
		}
		// runMatch cleans up protocol errors. Only a confirmed, unclaimed ACK
		// needs a targeted exit, using the account that sent the request.
		if a.err == nil {
			if a.room.Kind == KindDouble {
				a.cleanupErr = api.cleanupDoubleMatch(a.room.RoomID)
			} else {
				a.cleanupErr = api.exitMatch(a.room.RoomID)
			}
			if a.cleanupErr != nil {
				slog.Debug("listen together match cleanup failed", "error", a.cleanupErr)
			}
		}
		m.mu.Lock()
		m.match = nil
		if !ready {
			if ctx.Err() != nil {
				a.err = matchContextError{ctx.Err()}
			}
			close(a.done)
		}
		m.mu.Unlock()
	}()
	return a, nil
}

// FinishMatch commits a completed match only for the account that started it.
func (m *Manager) FinishMatch(a *Match, userID int64) error {
	if a == nil {
		return matchContextError{context.Canceled}
	}
	select {
	case <-a.done:
	default:
		return ErrMatchBusy
	}
	if a.err != nil {
		return a.err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.match != a || a.ctx.Err() != nil {
		return matchContextError{context.Canceled}
	}
	if a.userID != userID {
		a.Cancel()
		return ErrMatchLogin
	}
	m.match = nil
	a.cancel()
	if a.room.Kind == KindDouble {
		m.attachDoubleLocked(a.room, userID)
	} else {
		m.attachMultiLocked(a.room, a.snapshot, userID, a.api)
	}
	m.startLocked(true)
	return nil
}
