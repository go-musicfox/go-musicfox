package playback

import (
	"sync/atomic"

	"github.com/go-musicfox/go-musicfox/internal/keybindings"
)

// ControlActivity records business operations independently of their input source.
// Producers may run outside the UI loop; only Page.Update changes visual state.
type ControlActivity struct {
	sequence [controlCount]atomic.Uint64
}

func (a *ControlActivity) Record(op keybindings.OperateType) {
	if index := controlForOperation(op); index >= 0 {
		a.sequence[index].Add(1)
	}
}

func (a *ControlActivity) Snapshot() (sequence [controlCount]uint64) {
	for i := range sequence {
		sequence[i] = a.sequence[i].Load()
	}
	return
}

func controlForOperation(op keybindings.OperateType) int {
	switch op {
	case keybindings.OpLikePlayingSong:
		return controlLike
	case keybindings.OpSeekBackward5s, keybindings.OpSeekBackward1s, keybindings.OpSeekBackward10s:
		return controlSeekBackward
	case keybindings.OpPrevious:
		return controlPrevious
	case keybindings.OpPlayOrToggle, keybindings.OpToggle:
		return controlToggle
	case keybindings.OpNext:
		return controlNext
	case keybindings.OpSeekForward5s, keybindings.OpSeekForward10s:
		return controlSeekForward
	default:
		return -1
	}
}
