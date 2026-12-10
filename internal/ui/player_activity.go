package ui

import "github.com/go-musicfox/go-musicfox/internal/keybindings"

func (p *Player) recordPlaybackControl(op keybindings.OperateType) {
	p.controlActivity.Record(op)
	if p.netease != nil && p.netease.App != nil && p.onPlaybackPage() {
		p.netease.Rerender(false)
	}
}

func (p *Player) Pause() {
	p.Player.Pause()
	p.recordPlaybackControl(keybindings.OpToggle)
}

func (p *Player) Resume() {
	p.Player.Resume()
	p.recordPlaybackControl(keybindings.OpToggle)
}

func (p *Player) Toggle() {
	p.Player.Toggle()
	p.recordPlaybackControl(keybindings.OpToggle)
}
