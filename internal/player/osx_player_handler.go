//go:build darwin

package player

import (
	"github.com/ebitengine/purego/objc"

	"github.com/go-musicfox/go-musicfox/internal/macdriver"
	"github.com/go-musicfox/go-musicfox/internal/macdriver/core"
)

var (
	class_AVPlayerHandler objc.Class
	sel_handleFinish      = objc.RegisterName("handleFinish:")
	sel_handleFailed      = objc.RegisterName("handleFailed:")
	_player               *osxPlayer
)

func init() {
	var err error
	class_AVPlayerHandler, err = objc.RegisterClass(
		"AVPlayerHandler",
		objc.GetClass("NSObject"),
		[]*objc.Protocol{},
		[]objc.FieldDef{},
		[]objc.MethodDef{
			{
				Cmd: sel_handleFinish,
				Fn:  handleFinish,
			},
			{
				Cmd: sel_handleFailed,
				Fn:  handleFailed,
			},
		},
	)
	if err != nil {
		panic(err)
	}
}

func handleFinish(id objc.ID, cmd objc.SEL, event objc.ID) {
	_player.itemEnded(event, false)
}

func handleFailed(id objc.ID, cmd objc.SEL, event objc.ID) {
	_player.itemEnded(event, true)
}

func (p *osxPlayer) itemEnded(event objc.ID, failed bool) {
	core.Autorelease(func() {
		p.l.Lock()
		defer p.l.Unlock()
		if p.closed || p.timer == nil || event.Send(macdriver.SEL_object) != p.player.CurrentItem().ID {
			return
		}
		if p.waitingForSeekLocked() {
			return // The outgoing stream no longer controls queue advancement.
		}
		if failed && p.startup != nil {
			p.startup.failed = true
			return
		}
		p.stopLocked()
	})
}

type playerHandler struct {
	core.NSObject
}

func playerHandler_new(p *osxPlayer) playerHandler {
	_player = p
	return playerHandler{
		core.NSObject{
			ID: objc.ID(class_AVPlayerHandler).Send(macdriver.SEL_new),
		},
	}
}
