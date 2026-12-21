//go:build linux && (amd64 || arm64 || loong64 || ppc64le || riscv64)

// Package libmpv provides a zero-CGO purego bridge to libmpv.so.2 (with
// fallback to libmpv.so.1) for in-process audio playback on Linux without
// spawning an external mpv subprocess or managing JSON IPC sockets.
package libmpv

import (
	"errors"
	"fmt"
	"log/slog"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
)

// mpv_format enum constants (mpv/client.h).
const (
	mpvFormatFlag   int32 = 3
	mpvFormatDouble int32 = 5

	// Linux glibc LC_NUMERIC category constant (<locale.h>).
	lcNumeric int32 = 1
)

// C ABI structures verified against mpv/client.h across 64-bit and 32-bit Linux.
type mpvEvent struct {
	eventID       int32
	errCode       int32
	replyUserdata uint64
	data          unsafe.Pointer
}

type mpvEventEndFile struct {
	reason  int32
	errCode int32
}

var (
	// libc.so.6
	cSetlocale func(category int32, locale *byte) *byte

	// libmpv.so.2 / libmpv.so.1
	mpvCreate           func() uintptr
	mpvInitialize       func(ctx uintptr) int32
	mpvSetOptionString  func(ctx uintptr, name, data *byte) int32
	mpvCommand          func(ctx uintptr, args **byte) int32
	mpvSetProperty      func(ctx uintptr, name *byte, format int32, data unsafe.Pointer) int32
	mpvGetProperty      func(ctx uintptr, name *byte, format int32, data unsafe.Pointer) int32
	mpvWaitEvent        func(ctx uintptr, timeout float64) *mpvEvent
	mpvWakeup           func(ctx uintptr)
	mpvTerminateDestroy func(ctx uintptr)
	mpvErrorString      func(err int32) *byte
)

var (
	initOnce      sync.Once
	setlocaleOnce sync.Once
	probeCached   ProbeResult
)

// Probe lazily loads libmpv.so.2 (falling back to libmpv.so.1) and checks
// required symbols without panicking.
func Probe() ProbeResult {
	initOnce.Do(func() {
		probeCached = loadAndProbe()
	})
	return probeCached
}

// Available reports whether libmpv is usable on this Linux machine.
func Available() bool {
	return Probe().Ready
}

func dlopen(name string, register func(lib uintptr)) bool {
	lib, err := purego.Dlopen(name, purego.RTLD_LAZY|purego.RTLD_GLOBAL)
	if err != nil {
		slog.Debug("libmpv: dlopen failed", "lib", name, "error", err)
		return false
	}
	register(lib)
	return true
}

func registerSymbol(fptr any, lib uintptr, name string) {
	sym, err := purego.Dlsym(lib, name)
	if err != nil {
		slog.Debug("libmpv: symbol not found", "symbol", name)
		return
	}
	purego.RegisterFunc(fptr, sym)
}

func loadAndProbe() ProbeResult {
	res := ProbeResult{}

	// Best-effort load of libc setlocale so LC_NUMERIC can be set to "C".
	dlopen("libc.so.6", func(lib uintptr) {
		registerSymbol(&cSetlocale, lib, "setlocale")
	})

	for _, candidate := range []string{"libmpv.so.2", "libmpv.so.1"} {
		if dlopen(candidate, registerLibMpv) {
			res.Library = candidate
			break
		}
	}
	if res.Library == "" {
		res.Err = errors.New("libmpv.so.2 / libmpv.so.1 not found")
		return res
	}

	if missing := missingSymbols(); len(missing) > 0 {
		res.Err = fmt.Errorf("missing required libmpv symbols: %s", strings.Join(missing, ", "))
		return res
	}

	res.Ready = true
	return res
}

func registerLibMpv(lib uintptr) {
	registerSymbol(&mpvCreate, lib, "mpv_create")
	registerSymbol(&mpvInitialize, lib, "mpv_initialize")
	registerSymbol(&mpvSetOptionString, lib, "mpv_set_option_string")
	registerSymbol(&mpvCommand, lib, "mpv_command")
	registerSymbol(&mpvSetProperty, lib, "mpv_set_property")
	registerSymbol(&mpvGetProperty, lib, "mpv_get_property")
	registerSymbol(&mpvWaitEvent, lib, "mpv_wait_event")
	registerSymbol(&mpvWakeup, lib, "mpv_wakeup")
	registerSymbol(&mpvTerminateDestroy, lib, "mpv_terminate_destroy")
	registerSymbol(&mpvErrorString, lib, "mpv_error_string")
}

func missingSymbols() []string {
	var missing []string
	check := func(ok bool, name string) {
		if !ok {
			missing = append(missing, name)
		}
	}
	check(mpvCreate != nil, "mpv_create")
	check(mpvInitialize != nil, "mpv_initialize")
	check(mpvSetOptionString != nil, "mpv_set_option_string")
	check(mpvCommand != nil, "mpv_command")
	check(mpvSetProperty != nil, "mpv_set_property")
	check(mpvGetProperty != nil, "mpv_get_property")
	check(mpvWaitEvent != nil, "mpv_wait_event")
	check(mpvWakeup != nil, "mpv_wakeup")
	check(mpvTerminateDestroy != nil, "mpv_terminate_destroy")
	check(mpvErrorString != nil, "mpv_error_string")
	return missing
}

type nativeInstance struct {
	mu     sync.RWMutex
	ctx    uintptr
	closed bool
}

// NewInstance creates and initializes an audio-only in-process libmpv instance.
func NewInstance(initialVolume int) (Instance, error) {
	probe := Probe()
	if !probe.Ready {
		return nil, fmt.Errorf("%w: %s", ErrUnavailable, probe.Summary())
	}

	// libmpv requires LC_NUMERIC="C"; otherwise mpv_create/mpv_initialize fails.
	// Guard with sync.Once to avoid repeated non-thread-safe setlocale calls.
	setlocaleOnce.Do(func() {
		if cSetlocale != nil {
			cSetlocale(lcNumeric, cString("C"))
		}
	})

	ctx := mpvCreate()
	if ctx == 0 {
		return nil, errors.New("libmpv: mpv_create returned NULL")
	}

	if initialVolume < 0 {
		initialVolume = 0
	}
	if initialVolume > 100 {
		initialVolume = 100
	}

	options := [][2]string{
		{"video", "no"},
		{"terminal", "no"},
		{"idle", "yes"},
		{"cache", "yes"},
		{"demuxer-max-bytes", "120MiB"},
		{"demuxer-readahead-secs", "120"},
		{"input-media-keys", "no"},
		{"audio-client-name", "go-musicfox"},
		{"gapless-audio", "yes"},
		{"volume", strconv.Itoa(initialVolume)},
	}
	for _, opt := range options {
		if rc := mpvSetOptionString(ctx, cString(opt[0]), cString(opt[1])); rc < 0 {
			slog.Debug("libmpv: option rejected", "option", opt[0], "value", opt[1], "error", errorString(rc))
		}
	}

	if rc := mpvInitialize(ctx); rc < 0 {
		mpvTerminateDestroy(ctx)
		return nil, fmt.Errorf("libmpv: mpv_initialize failed: %s", errorString(rc))
	}

	return &nativeInstance{ctx: ctx}, nil
}

func (m *nativeInstance) Command(args ...string) error {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.closed || m.ctx == 0 {
		return errors.New("libmpv: instance closed")
	}

	ptrs := make([]*byte, len(args)+1)
	for i, a := range args {
		ptrs[i] = cString(a)
	}
	ptrs[len(args)] = nil

	rc := mpvCommand(m.ctx, &ptrs[0])
	runtime.KeepAlive(ptrs)
	if rc < 0 {
		return fmt.Errorf("libmpv: command %v failed: %s", args, errorString(rc))
	}
	return nil
}

func (m *nativeInstance) SetPropertyFlag(name string, value bool) error {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.closed || m.ctx == 0 {
		return errors.New("libmpv: instance closed")
	}
	var v int32
	if value {
		v = 1
	}
	rc := mpvSetProperty(m.ctx, cString(name), mpvFormatFlag, unsafe.Pointer(&v))
	runtime.KeepAlive(&v)
	if rc < 0 {
		return fmt.Errorf("libmpv: set flag %q failed: %s", name, errorString(rc))
	}
	return nil
}

func (m *nativeInstance) SetPropertyDouble(name string, value float64) error {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.closed || m.ctx == 0 {
		return errors.New("libmpv: instance closed")
	}
	v := value
	rc := mpvSetProperty(m.ctx, cString(name), mpvFormatDouble, unsafe.Pointer(&v))
	runtime.KeepAlive(&v)
	if rc < 0 {
		return fmt.Errorf("libmpv: set double %q failed: %s", name, errorString(rc))
	}
	return nil
}

func (m *nativeInstance) GetPropertyDouble(name string) (float64, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.closed || m.ctx == 0 {
		return 0, errors.New("libmpv: instance closed")
	}
	var v float64
	rc := mpvGetProperty(m.ctx, cString(name), mpvFormatDouble, unsafe.Pointer(&v))
	runtime.KeepAlive(&v)
	if rc < 0 {
		return 0, fmt.Errorf("libmpv: get double %q failed: %s", name, errorString(rc))
	}
	return v, nil
}

func (m *nativeInstance) WaitEvent(timeout time.Duration) Event {
	m.mu.RLock()
	ctx := m.ctx
	closed := m.closed
	m.mu.RUnlock()
	if closed || ctx == 0 {
		return Event{ID: EventShutdown}
	}

	ev := mpvWaitEvent(ctx, timeout.Seconds())
	if ev == nil {
		return Event{ID: EventNone}
	}

	out := Event{
		ID:    EventID(ev.eventID),
		Error: ev.errCode,
	}
	if out.ID == EventEndFile && ev.data != nil {
		ef := (*mpvEventEndFile)(ev.data)
		out.EndReason = EndFileReason(ef.reason)
		out.EndError = ef.errCode
		if ef.errCode < 0 {
			out.EndErrorString = errorString(ef.errCode)
		}
	}
	return out
}

func (m *nativeInstance) Wakeup() {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if !m.closed && m.ctx != 0 {
		mpvWakeup(m.ctx)
	}
}

func (m *nativeInstance) Close() {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return
	}
	m.closed = true
	ctx := m.ctx
	m.ctx = 0
	m.mu.Unlock()

	if ctx != 0 {
		mpvTerminateDestroy(ctx)
	}
}

func errorString(code int32) string {
	if mpvErrorString == nil {
		return fmt.Sprintf("mpv error %d", code)
	}
	return copyCString(mpvErrorString(code))
}

func cString(s string) *byte {
	b := append([]byte(s), 0)
	return &b[0]
}

func copyCString(p *byte) string {
	if p == nil {
		return ""
	}
	n := 0
	for ptr := unsafe.Pointer(p); *(*byte)(unsafe.Add(ptr, n)) != 0; n++ {
	}
	return string(unsafe.Slice(p, n))
}
