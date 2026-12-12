package player

import (
	"bufio"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/go-musicfox/go-musicfox/internal/types"
	"github.com/go-musicfox/go-musicfox/utils/timex"
)

// newTestMpvPlayer 构造一个不启动 mpv 守护进程的 mpvPlayer，仅用于状态/计时逻辑测试。
func newTestMpvPlayer() *mpvPlayer {
	p := &mpvPlayer{
		state:     types.Playing,
		timeChan:  make(chan time.Duration, 1),
		stateChan: make(chan types.State, 10),
		closeCh:   make(chan struct{}),
	}
	var t *timex.Timer
	t = timex.NewTimer(timex.Options{
		Duration:       8760 * time.Hour,
		TickerInternal: 2 * time.Millisecond,
		OnRun:          func(bool) {},
		OnPause:        func() {},
		OnDone:         func(bool) {},
		OnTick: func() {
			select {
			case p.timeChan <- t.Passed():
			default:
			}
		},
	})
	p.timer = t
	return p
}

// TestMpvNaturalEndKeepsPlayedTimeForReporting 回归测试：
// mpv 自然结束时不能把 timer 置空，否则 UI 在切歌前读取 PlayedTime() 会得到 0，
// 导致网易云 / Last.fm 上报被「不足 20 秒」门槛静默丢弃。
func TestMpvNaturalEndKeepsPlayedTimeForReporting(t *testing.T) {
	p := newTestMpvPlayer()
	go p.timer.Run()
	defer p.timer.Stop()

	deadline := time.Now().Add(time.Second)
	for p.PlayedTime() <= 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	before := p.PlayedTime()
	if before <= 0 {
		t.Fatalf("timer did not advance before end-file: PlayedTime=%v", before)
	}

	p.handleEndFile(true, false)

	if p.State() != types.Stopped {
		t.Fatalf("state = %v, want Stopped", p.State())
	}
	if p.timer == nil {
		t.Fatal("timer was cleared on natural end; PlayedTime would be 0 and the report dropped")
	}
	if after := p.PlayedTime(); after <= 0 {
		t.Fatalf("PlayedTime = %v after natural end, want > 0 (before=%v)", after, before)
	}
}

// TestMpvEndFileIgnoresNonNatural 非自然结束（stop/new-file）不应触发 Stopped。
func TestMpvEndFileIgnoresNonNatural(t *testing.T) {
	p := newTestMpvPlayer()
	defer p.timer.Stop()

	p.handleEndFile(false, false)

	if p.State() != types.Playing {
		t.Fatalf("state = %v, want Playing for non-natural end", p.State())
	}
}

func TestMpvCloseSendsQuitBeforeClosingIPCConn(t *testing.T) {
	client, server := net.Pipe()
	defer server.Close()

	p := newTestMpvPlayer()
	p.ipcConn = client

	lineCh := make(chan string, 1)
	errCh := make(chan error, 1)
	go func() {
		_ = server.SetReadDeadline(time.Now().Add(2 * time.Second))
		line, err := bufio.NewReader(server).ReadString('\n')
		if err != nil {
			errCh <- err
			return
		}
		lineCh <- line
	}()

	p.Close()
	// Calling Close twice must be idempotent.
	p.Close()

	select {
	case err := <-errCh:
		t.Fatalf("failed reading quit command from ipc pipe: %v", err)
	case line := <-lineCh:
		if !strings.Contains(line, `"quit"`) {
			t.Fatalf("got command %q, want quit command", line)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for quit command on ipc pipe")
	}

	if p.hasIPCConn() {
		t.Fatal("ipcConn should be nil after Close()")
	}
}

func TestMpvCloseIdempotentWithoutDaemon(t *testing.T) {
	p := newTestMpvPlayer()
	p.Close()
	p.Close()

	if p.timer != nil {
		t.Fatal("timer should be cleared after Close()")
	}
	if p.closeCh != nil {
		t.Fatal("closeCh should be cleared after Close()")
	}
}

func TestMpvSupportsMediaControls(t *testing.T) {
	tests := []struct {
		name    string
		options string
		want    bool
	}{
		{"supported", " --input-media-keys Flag (default: yes)\r\n --media-controls Flag (default: yes)\r\n", true},
		{"unsupported", " --input-media-keys Flag (default: yes)\n", false},
		{"similar option", " --media-controls-delay Integer\n", false},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := mpvSupportsMediaControls([]byte(test.options)); got != test.want {
				t.Errorf("mpvSupportsMediaControls() = %v, want %v", got, test.want)
			}
		})
	}
}
