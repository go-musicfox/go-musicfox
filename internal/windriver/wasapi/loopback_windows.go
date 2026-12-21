//go:build windows

package wasapi

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	// Virtual device path defined in audioclientactivationparams.h.
	virtualAudioDeviceProcessLoopback = `VAD\Process_Loopback`

	// AUDIOCLIENT_ACTIVATION_TYPE
	audioClientActivationTypeProcessLoopback uint32 = 1

	// PROCESS_LOOPBACK_MODE
	processLoopbackModeIncludeTargetProcessTree uint32 = 0

	// PROPVARIANT VARTYPE
	vtBlob uint16 = 65 // VT_BLOB

	// AUDCLNT_SHAREMODE
	audclntShareModeShared uint32 = 0

	// AUDCLNT_STREAMFLAGS_*
	audclntStreamFlagsLoopback          uint32 = 0x00020000
	audclntStreamFlagsEventCallback     uint32 = 0x00040000
	audclntStreamFlagsSrcDefaultQuality uint32 = 0x08000000
	audclntStreamFlagsAutoConvertPCM    uint32 = 0x80000000

	// AUDCLNT_BUFFERFLAGS_*
	audclntBufferFlagsSilent uint32 = 0x2

	// WAVEFORMATEXTENSIBLE constants
	waveFormatTagExtensible uint16 = 0xFFFE
	speakerFrontLeft        uint32 = 0x1
	speakerFrontRight       uint32 = 0x2

	// COM & WASAPI HRESULTs
	sOK                            uint32 = 0x00000000
	sFalse                         uint32 = 0x00000001
	eNoInterface                   uint32 = 0x80004002
	ePointer                       uint32 = 0x80004003
	rpcEChangedMode                uint32 = 0x80010106
	audclntSEmpty                  uint32 = 0x08890001
	audclntErrDeviceInvalidated    uint32 = 0x88890004
	audclntErrResourcesInvalidated uint32 = 0x88890026
	coinitMultithreaded            uint32 = 0x0

	// Capture wait and recovery timings
	captureWaitTimeoutMs  uint32 = 50
	silenceEmitFrames     int    = 1024
	reconnectInitialDelay        = 200 * time.Millisecond
	reconnectMaxDelay            = 2 * time.Second
)

var (
	mmdevapi                        = windows.NewLazySystemDLL("mmdevapi.dll")
	procActivateAudioInterfaceAsync = mmdevapi.NewProc("ActivateAudioInterfaceAsync")

	ole32              = windows.NewLazySystemDLL("ole32.dll")
	procCoInitializeEx = ole32.NewProc("CoInitializeEx")
	procCoUninitialize = ole32.NewProc("CoUninitialize")

	iidIUnknown = windows.GUID{
		Data1: 0x00000000, Data2: 0x0000, Data3: 0x0000,
		Data4: [8]byte{0xC0, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x46},
	}
	iidIAgileObject = windows.GUID{
		Data1: 0x94EA2B94, Data2: 0xE9CC, Data3: 0x49E0,
		Data4: [8]byte{0xC0, 0xFF, 0xEE, 0x64, 0xCA, 0x8F, 0x5B, 0x90},
	}
	iidIActivateAudioInterfaceCompletionHandler = windows.GUID{
		Data1: 0x41D949AB, Data2: 0x9862, Data3: 0x444A,
		Data4: [8]byte{0x80, 0xF6, 0xC2, 0x61, 0x33, 0x4D, 0xA5, 0xEB},
	}
	iidIAudioClient = windows.GUID{
		Data1: 0x1CB9AD4C, Data2: 0xDBFA, Data3: 0x4C32,
		Data4: [8]byte{0xB1, 0x78, 0xC2, 0xF5, 0x68, 0xA7, 0x03, 0xB2},
	}
	iidIAudioCaptureClient = windows.GUID{
		Data1: 0xC8ADBD64, Data2: 0xE71E, Data3: 0x48A0,
		Data4: [8]byte{0xA4, 0xDE, 0x18, 0x5C, 0x39, 0x5C, 0xD3, 0x17},
	}
	ksDataFormatSubtypeIEEEFloat = windows.GUID{
		Data1: 0x00000003, Data2: 0x0000, Data3: 0x0010,
		Data4: [8]byte{0x80, 0x00, 0x00, 0xAA, 0x00, 0x38, 0x9B, 0x71},
	}
)

// audioClientActivationParams mirrors AUDIOCLIENT_ACTIVATION_PARAMS with the
// ProcessLoopbackParams union arm (12 bytes on 32-bit and 64-bit Windows).
type audioClientActivationParams struct {
	activationType      uint32
	targetProcessID     uint32
	processLoopbackMode uint32
}

// propBlob mirrors the Windows BLOB structure (size + pointer).
type propBlob struct {
	cbSize    uint32
	pBlobData *byte
}

// propVariantBlob mirrors the VT_BLOB arm of PROPVARIANT.
// On 64-bit Windows: vt..wReserved3 occupy bytes 0..7, propBlob starts at
// offset 8 (cbSize at 8..11, 4-byte padding, pBlobData at 16..23; total 24).
type propVariantBlob struct {
	vt         uint16
	wReserved1 uint16
	wReserved2 uint16
	wReserved3 uint16
	blob       propBlob
}

// waveFormatExtensible mirrors WAVEFORMATEXTENSIBLE (40 bytes, no hidden pad).
type waveFormatExtensible struct {
	wFormatTag      uint16
	nChannels       uint16
	nSamplesPerSec  uint32
	nAvgBytesPerSec uint32
	nBlockAlign     uint16
	wBitsPerSample  uint16
	cbSize          uint16
	validBits       uint16
	dwChannelMask   uint32
	subFormat       windows.GUID
}

func stereoFloat32Format(sampleRate uint32) waveFormatExtensible {
	const (
		channels      uint16 = DefaultChannels
		bitsPerSample uint16 = 32
		blockAlign    uint16 = channels * (bitsPerSample / 8)
	)
	return waveFormatExtensible{
		wFormatTag:      waveFormatTagExtensible,
		nChannels:       channels,
		nSamplesPerSec:  sampleRate,
		nAvgBytesPerSec: sampleRate * uint32(blockAlign),
		nBlockAlign:     blockAlign,
		wBitsPerSample:  bitsPerSample,
		cbSize:          22,
		validBits:       bitsPerSample,
		dwChannelMask:   speakerFrontLeft | speakerFrontRight,
		subFormat:       ksDataFormatSubtypeIEEEFloat,
	}
}

// --- COM interfaces ---

type iUnknownVtbl struct {
	queryInterface uintptr
	addRef         uintptr
	release        uintptr
}

type iUnknown struct {
	vtbl *iUnknownVtbl
}

func (u *iUnknown) queryInterface(riid *windows.GUID) (unsafe.Pointer, error) {
	if u == nil {
		return nil, errors.New("wasapi: QueryInterface on nil IUnknown")
	}
	var out unsafe.Pointer
	r, _, _ := syscall.SyscallN(
		u.vtbl.queryInterface,
		uintptr(unsafe.Pointer(u)),
		uintptr(unsafe.Pointer(riid)),
		uintptr(unsafe.Pointer(&out)),
	)
	runtime.KeepAlive(riid)
	if uint32(r) != sOK {
		return nil, hresultError("IUnknown::QueryInterface", uint32(r))
	}
	return out, nil
}

func (u *iUnknown) release() uint32 {
	if u == nil {
		return 0
	}
	r, _, _ := syscall.SyscallN(u.vtbl.release, uintptr(unsafe.Pointer(u)))
	return uint32(r)
}

type iActivateAudioInterfaceAsyncOperationVtbl struct {
	iUnknownVtbl
	getActivateResult uintptr
}

type iActivateAudioInterfaceAsyncOperation struct {
	vtbl *iActivateAudioInterfaceAsyncOperationVtbl
}

func (op *iActivateAudioInterfaceAsyncOperation) release() uint32 {
	if op == nil {
		return 0
	}
	r, _, _ := syscall.SyscallN(op.vtbl.release, uintptr(unsafe.Pointer(op)))
	return uint32(r)
}

func (op *iActivateAudioInterfaceAsyncOperation) getActivateResult() (uint32, *iUnknown, error) {
	var activateHR uint32
	var activated *iUnknown
	r, _, _ := syscall.SyscallN(
		op.vtbl.getActivateResult,
		uintptr(unsafe.Pointer(op)),
		uintptr(unsafe.Pointer(&activateHR)),
		uintptr(unsafe.Pointer(&activated)),
	)
	if uint32(r) != sOK {
		return activateHR, nil, hresultError("IActivateAudioInterfaceAsyncOperation::GetActivateResult", uint32(r))
	}
	return activateHR, activated, nil
}

type iAudioClientVtbl struct {
	iUnknownVtbl
	initialize        uintptr
	getBufferSize     uintptr
	getStreamLatency  uintptr
	getCurrentPadding uintptr
	isFormatSupported uintptr
	getMixFormat      uintptr
	getDevicePeriod   uintptr
	start             uintptr
	stop              uintptr
	reset             uintptr
	setEventHandle    uintptr
	getService        uintptr
}

type iAudioClient struct {
	vtbl *iAudioClientVtbl
}

func (c *iAudioClient) release() uint32 {
	if c == nil {
		return 0
	}
	r, _, _ := syscall.SyscallN(c.vtbl.release, uintptr(unsafe.Pointer(c)))
	return uint32(r)
}

func (c *iAudioClient) initialize(shareMode, streamFlags uint32, bufferDuration, periodicity int64, format *waveFormatExtensible) error {
	var r uintptr
	if unsafe.Sizeof(uintptr(0)) == 8 {
		r, _, _ = syscall.SyscallN(
			c.vtbl.initialize,
			uintptr(unsafe.Pointer(c)),
			uintptr(shareMode),
			uintptr(streamFlags),
			uintptr(bufferDuration),
			uintptr(periodicity),
			uintptr(unsafe.Pointer(format)),
			0,
		)
	} else {
		r, _, _ = syscall.SyscallN(
			c.vtbl.initialize,
			uintptr(unsafe.Pointer(c)),
			uintptr(shareMode),
			uintptr(streamFlags),
			uintptr(uint32(bufferDuration)),
			uintptr(uint32(bufferDuration>>32)),
			uintptr(uint32(periodicity)),
			uintptr(uint32(periodicity>>32)),
			uintptr(unsafe.Pointer(format)),
			0,
		)
	}
	runtime.KeepAlive(format)
	if uint32(r) != sOK {
		return hresultError("IAudioClient::Initialize", uint32(r))
	}
	return nil
}

func (c *iAudioClient) setEventHandle(eventHandle windows.Handle) error {
	r, _, _ := syscall.SyscallN(
		c.vtbl.setEventHandle,
		uintptr(unsafe.Pointer(c)),
		uintptr(eventHandle),
	)
	if uint32(r) != sOK {
		return hresultError("IAudioClient::SetEventHandle", uint32(r))
	}
	return nil
}

func (c *iAudioClient) getService(riid *windows.GUID) (unsafe.Pointer, error) {
	var svc unsafe.Pointer
	r, _, _ := syscall.SyscallN(
		c.vtbl.getService,
		uintptr(unsafe.Pointer(c)),
		uintptr(unsafe.Pointer(riid)),
		uintptr(unsafe.Pointer(&svc)),
	)
	runtime.KeepAlive(riid)
	if uint32(r) != sOK {
		return nil, hresultError("IAudioClient::GetService", uint32(r))
	}
	return svc, nil
}

func (c *iAudioClient) start() error {
	r, _, _ := syscall.SyscallN(c.vtbl.start, uintptr(unsafe.Pointer(c)))
	if uint32(r) != sOK {
		return hresultError("IAudioClient::Start", uint32(r))
	}
	return nil
}

func (c *iAudioClient) stop() error {
	r, _, _ := syscall.SyscallN(c.vtbl.stop, uintptr(unsafe.Pointer(c)))
	if uint32(r) != sOK && uint32(r) != sFalse {
		return hresultError("IAudioClient::Stop", uint32(r))
	}
	return nil
}

type iAudioCaptureClientVtbl struct {
	iUnknownVtbl
	getBuffer         uintptr
	releaseBuffer     uintptr
	getNextPacketSize uintptr
}

type iAudioCaptureClient struct {
	vtbl *iAudioCaptureClientVtbl
}

func (c *iAudioCaptureClient) release() uint32 {
	if c == nil {
		return 0
	}
	r, _, _ := syscall.SyscallN(c.vtbl.release, uintptr(unsafe.Pointer(c)))
	return uint32(r)
}

func (c *iAudioCaptureClient) getNextPacketSize() (uint32, uint32) {
	var frames uint32
	r, _, _ := syscall.SyscallN(
		c.vtbl.getNextPacketSize,
		uintptr(unsafe.Pointer(c)),
		uintptr(unsafe.Pointer(&frames)),
	)
	return frames, uint32(r)
}

func (c *iAudioCaptureClient) getBuffer() (data unsafe.Pointer, frames uint32, flags uint32, hr uint32) {
	r, _, _ := syscall.SyscallN(
		c.vtbl.getBuffer,
		uintptr(unsafe.Pointer(c)),
		uintptr(unsafe.Pointer(&data)),
		uintptr(unsafe.Pointer(&frames)),
		uintptr(unsafe.Pointer(&flags)),
		0,
		0,
	)
	return data, frames, flags, uint32(r)
}

func (c *iAudioCaptureClient) releaseBuffer(frames uint32) uint32 {
	r, _, _ := syscall.SyscallN(
		c.vtbl.releaseBuffer,
		uintptr(unsafe.Pointer(c)),
		uintptr(frames),
	)
	return uint32(r)
}

// --- COM completion handler (IActivateAudioInterfaceCompletionHandler + IAgileObject) ---

type completionHandlerVtbl struct {
	queryInterface    uintptr
	addRef            uintptr
	release           uintptr
	activateCompleted uintptr
}

// completionHandlerCOM is pinned via runtime.Pinner and kept in handlerRegistry
// until its COM reference count drops to zero, so Windows COM threads can
// safely hold a raw pointer to it across async activation.
type completionHandlerCOM struct {
	vtbl     *completionHandlerVtbl
	refCount int32
	id       uintptr
}

type pinnedCompletionHandler struct {
	handler *completionHandlerCOM
	pinner  runtime.Pinner
}

type activationState struct {
	done       chan struct{}
	activateHR uint32
	client     *iAudioClient
	err        error
}

var (
	completionVtblOnce sync.Once
	completionVtbl     completionHandlerVtbl
	activationSeq      atomic.Uintptr
	activationRegistry sync.Map // map[uintptr]*activationState
	handlerRegistry    sync.Map // map[uintptr]*pinnedCompletionHandler
)

func initCompletionHandlerVtbl() *completionHandlerVtbl {
	completionVtblOnce.Do(func() {
		completionVtbl.queryInterface = syscall.NewCallback(completionHandlerQueryInterface)
		completionVtbl.addRef = syscall.NewCallback(completionHandlerAddRef)
		completionVtbl.release = syscall.NewCallback(completionHandlerRelease)
		completionVtbl.activateCompleted = syscall.NewCallback(completionHandlerActivateCompleted)
	})
	return &completionVtbl
}

func newCompletionHandler(id uintptr) *completionHandlerCOM {
	vtbl := initCompletionHandlerVtbl()
	h := &completionHandlerCOM{
		vtbl:     vtbl,
		refCount: 1,
		id:       id,
	}
	ph := &pinnedCompletionHandler{handler: h}
	ph.pinner.Pin(h)
	ph.pinner.Pin(vtbl)
	handlerRegistry.Store(id, ph)
	return h
}

func completionHandlerQueryInterface(this *completionHandlerCOM, riid *windows.GUID, ppvObject *unsafe.Pointer) uintptr {
	if ppvObject == nil {
		return uintptr(ePointer)
	}
	if riid == nil || this == nil {
		*ppvObject = nil
		return uintptr(eNoInterface)
	}
	guid := *riid
	if guid == iidIUnknown || guid == iidIAgileObject || guid == iidIActivateAudioInterfaceCompletionHandler {
		*ppvObject = unsafe.Pointer(this)
		completionHandlerAddRef(this)
		return uintptr(sOK)
	}
	*ppvObject = nil
	return uintptr(eNoInterface)
}

func completionHandlerAddRef(this *completionHandlerCOM) uintptr {
	if this == nil {
		return 0
	}
	return uintptr(atomic.AddInt32(&this.refCount, 1))
}

func completionHandlerRelease(this *completionHandlerCOM) uintptr {
	if this == nil {
		return 0
	}
	n := atomic.AddInt32(&this.refCount, -1)
	if n == 0 {
		if raw, ok := handlerRegistry.LoadAndDelete(this.id); ok {
			raw.(*pinnedCompletionHandler).pinner.Unpin()
		}
	}
	return uintptr(n)
}

func completionHandlerActivateCompleted(this *completionHandlerCOM, op *iActivateAudioInterfaceAsyncOperation) uintptr {
	if this == nil {
		return uintptr(sOK)
	}
	raw, ok := activationRegistry.LoadAndDelete(this.id)
	if !ok {
		return uintptr(sOK)
	}
	state := raw.(*activationState)
	if op != nil {
		hr, unk, err := op.getActivateResult()
		state.activateHR = hr
		if err != nil {
			state.err = err
		} else if hr == sOK && unk != nil {
			clientPtr, qiErr := unk.queryInterface(&iidIAudioClient)
			unk.release()
			if qiErr != nil {
				state.err = qiErr
			} else {
				state.client = (*iAudioClient)(clientPtr)
			}
		} else if unk != nil {
			unk.release()
		}
	} else {
		state.err = errors.New("wasapi: ActivateCompleted received nil operation")
	}
	close(state.done)
	return uintptr(sOK)
}

func coInitializeMTA() (needUninit bool, err error) {
	if err := procCoInitializeEx.Find(); err != nil {
		return false, err
	}
	r, _, _ := procCoInitializeEx.Call(0, uintptr(coinitMultithreaded))
	switch uint32(r) {
	case sOK, sFalse:
		return true, nil
	case rpcEChangedMode:
		return false, nil
	default:
		return false, hresultError("CoInitializeEx", uint32(r))
	}
}

func coUninitialize() {
	_, _, _ = procCoUninitialize.Call()
}

type hrError struct {
	op string
	hr uint32
}

func (e hrError) Error() string {
	return fmt.Sprintf("wasapi: %s failed: HRESULT(0x%08x)", e.op, e.hr)
}

func hresultError(op string, hr uint32) error {
	return hrError{op: op, hr: hr}
}

func isDeviceInvalidated(hr uint32) bool {
	return hr == audclntErrDeviceInvalidated || hr == audclntErrResourcesInvalidated
}

// --- ProcessLoopback capture lifecycle ---

// ProcessLoopback captures stereo float32 PCM rendered by a Windows process
// tree via WASAPI application loopback and delivers chunks to a callback.
type ProcessLoopback struct {
	pid             uint32
	sampleRate      uint32
	activateTimeout time.Duration
	gainFn          func() float32

	handler atomic.Pointer[Handler]

	stopEvent windows.Handle
	closeOnce sync.Once
	done      chan struct{}
}

// StartProcessLoopback activates and starts a WASAPI process loopback capture
// session. Activation and initialization run synchronously on a dedicated MTA
// OS thread so callers immediately know whether the host Windows version
// supports per-process loopback.
func StartProcessLoopback(opts Options) (*ProcessLoopback, error) {
	if err := procActivateAudioInterfaceAsync.Find(); err != nil {
		return nil, fmt.Errorf("wasapi: ActivateAudioInterfaceAsync unavailable: %w", err)
	}

	pid := opts.ProcessID
	if pid == 0 {
		pid = uint32(os.Getpid())
	}
	sampleRate := opts.SampleRate
	if sampleRate == 0 {
		sampleRate = DefaultSampleRate
	}
	timeout := opts.ActivateTimeout
	if timeout <= 0 {
		timeout = DefaultActivateTimeout
	}

	stopEvent, err := windows.CreateEvent(nil, 1, 0, nil) // manual-reset event
	if err != nil {
		return nil, fmt.Errorf("wasapi: create stop event: %w", err)
	}

	lb := &ProcessLoopback{
		pid:             pid,
		sampleRate:      sampleRate,
		activateTimeout: timeout,
		gainFn:          opts.GainFn,
		stopEvent:       stopEvent,
		done:            make(chan struct{}),
	}
	if opts.Handler != nil {
		lb.SetHandler(opts.Handler)
	}

	initCh := make(chan error, 1)
	go lb.run(initCh)

	if err := <-initCh; err != nil {
		_ = lb.Close()
		return nil, err
	}
	return lb, nil
}

// SetHandler atomically replaces the PCM callback (e.g. when switching tracks).
// Passing nil temporarily suppresses callbacks without stopping capture.
func (l *ProcessLoopback) SetHandler(h Handler) {
	if l == nil {
		return
	}
	if h == nil {
		l.handler.Store(nil)
		return
	}
	fn := h
	l.handler.Store(&fn)
}

// Close stops the loopback capture thread and releases all COM and OS handles.
// It is safe to call multiple times.
func (l *ProcessLoopback) Close() error {
	if l == nil {
		return nil
	}
	l.closeOnce.Do(func() {
		_ = windows.SetEvent(l.stopEvent)
		<-l.done
		_ = windows.CloseHandle(l.stopEvent)
	})
	return nil
}

func (l *ProcessLoopback) invokeHandler(samplesL, samplesR []float32) {
	hp := l.handler.Load()
	if hp == nil || *hp == nil {
		return
	}
	(*hp)(float64(l.sampleRate), samplesL, samplesR)
}

func (l *ProcessLoopback) currentGain() float32 {
	if l.gainFn == nil {
		return 1
	}
	return l.gainFn()
}

func (l *ProcessLoopback) run(initCh chan<- error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer close(l.done)

	needUninit, err := coInitializeMTA()
	if err != nil {
		initCh <- err
		return
	}
	if needUninit {
		defer coUninitialize()
	}

	captureEvent, err := windows.CreateEvent(nil, 0, 0, nil) // auto-reset event
	if err != nil {
		initCh <- fmt.Errorf("wasapi: create capture event: %w", err)
		return
	}
	defer func() { _ = windows.CloseHandle(captureEvent) }()

	audioClient, captureClient, err := l.openSession(captureEvent)
	if err != nil {
		initCh <- err
		return
	}
	initCh <- nil

	var (
		samplesL       []float32
		samplesR       []float32
		silentEmitted  bool
		reconnectDelay = reconnectInitialDelay
		waitHandles    = []windows.Handle{l.stopEvent, captureEvent}
	)

	defer func() {
		closeSession(audioClient, captureClient)
	}()

	for {
		if audioClient == nil {
			res, _ := windows.WaitForSingleObject(l.stopEvent, uint32(reconnectDelay.Milliseconds()))
			if res == windows.WAIT_OBJECT_0 {
				return
			}
			audioClient, captureClient, err = l.openSession(captureEvent)
			if err != nil {
				reconnectDelay = min(reconnectDelay*2, reconnectMaxDelay)
				continue
			}
			reconnectDelay = reconnectInitialDelay
			silentEmitted = false
		}

		waitRes, waitErr := windows.WaitForMultipleObjects(waitHandles, false, captureWaitTimeoutMs)
		if waitErr != nil {
			return
		}

		switch waitRes {
		case windows.WAIT_OBJECT_0:
			return

		case windows.WAIT_OBJECT_0 + 1:
			var invalidated bool
			samplesL, samplesR, invalidated = l.drainPackets(captureClient, samplesL, samplesR)
			if invalidated {
				closeSession(audioClient, captureClient)
				audioClient, captureClient = nil, nil
				if !silentEmitted {
					samplesL, samplesR = FillSilence(silenceEmitFrames, samplesL, samplesR)
					l.invokeHandler(samplesL, samplesR)
					silentEmitted = true
				}
				continue
			}
			silentEmitted = false

		case uint32(windows.WAIT_TIMEOUT):
			// No audio packets arrived during the timeout window (paused,
			// stopped, or silent). Emit one silence frame so downstream spring
			// animation decays smoothly to zero instead of freezing on peaks.
			if !silentEmitted {
				samplesL, samplesR = FillSilence(silenceEmitFrames, samplesL, samplesR)
				l.invokeHandler(samplesL, samplesR)
				silentEmitted = true
			}

		default:
			return
		}
	}
}

func (l *ProcessLoopback) openSession(captureEvent windows.Handle) (*iAudioClient, *iAudioCaptureClient, error) {
	audioClient, err := l.activateAudioClient()
	if err != nil {
		return nil, nil, err
	}

	format := stereoFloat32Format(l.sampleRate)
	flags := audclntStreamFlagsLoopback |
		audclntStreamFlagsEventCallback |
		audclntStreamFlagsAutoConvertPCM |
		audclntStreamFlagsSrcDefaultQuality

	if err := audioClient.initialize(audclntShareModeShared, flags, 0, 0, &format); err != nil {
		audioClient.release()
		return nil, nil, err
	}

	if err := audioClient.setEventHandle(captureEvent); err != nil {
		audioClient.release()
		return nil, nil, err
	}

	svcPtr, err := audioClient.getService(&iidIAudioCaptureClient)
	if err != nil {
		audioClient.release()
		return nil, nil, err
	}
	captureClient := (*iAudioCaptureClient)(svcPtr)

	if err := audioClient.start(); err != nil {
		captureClient.release()
		audioClient.release()
		return nil, nil, err
	}

	return audioClient, captureClient, nil
}

func closeSession(audioClient *iAudioClient, captureClient *iAudioCaptureClient) {
	if audioClient != nil {
		_ = audioClient.stop()
	}
	if captureClient != nil {
		captureClient.release()
	}
	if audioClient != nil {
		audioClient.release()
	}
}

func (l *ProcessLoopback) activateAudioClient() (*iAudioClient, error) {
	devicePath, err := windows.UTF16PtrFromString(virtualAudioDeviceProcessLoopback)
	if err != nil {
		return nil, err
	}

	params := audioClientActivationParams{
		activationType:      audioClientActivationTypeProcessLoopback,
		targetProcessID:     l.pid,
		processLoopbackMode: processLoopbackModeIncludeTargetProcessTree,
	}
	propVar := propVariantBlob{
		vt: vtBlob,
		blob: propBlob{
			cbSize:    uint32(unsafe.Sizeof(params)),
			pBlobData: (*byte)(unsafe.Pointer(&params)),
		},
	}

	id := activationSeq.Add(1)
	state := &activationState{done: make(chan struct{})}
	handler := newCompletionHandler(id)
	activationRegistry.Store(id, state)

	var asyncOp *iActivateAudioInterfaceAsyncOperation
	r, _, _ := procActivateAudioInterfaceAsync.Call(
		uintptr(unsafe.Pointer(devicePath)),
		uintptr(unsafe.Pointer(&iidIAudioClient)),
		uintptr(unsafe.Pointer(&propVar)),
		uintptr(unsafe.Pointer(handler)),
		uintptr(unsafe.Pointer(&asyncOp)),
	)
	runtime.KeepAlive(devicePath)
	runtime.KeepAlive(&params)
	runtime.KeepAlive(&propVar)

	if uint32(r) != sOK {
		activationRegistry.Delete(id)
		completionHandlerRelease(handler)
		return nil, hresultError("ActivateAudioInterfaceAsync", uint32(r))
	}

	timer := time.NewTimer(l.activateTimeout)
	defer timer.Stop()

	var timedOut bool
	select {
	case <-state.done:
	case <-timer.C:
		timedOut = true
	}

	if asyncOp != nil {
		asyncOp.release()
	}
	completionHandlerRelease(handler)

	if timedOut {
		if _, removed := activationRegistry.LoadAndDelete(id); !removed {
			// ActivateCompleted already won the race; wait for it to finish
			// writing state and release any activated IAudioClient so it does
			// not leak.
			<-state.done
			if state.client != nil {
				state.client.release()
			}
		}
		return nil, fmt.Errorf("wasapi: ActivateAudioInterfaceAsync timed out after %v", l.activateTimeout)
	}

	if state.err != nil {
		if state.client != nil {
			state.client.release()
		}
		return nil, state.err
	}
	if state.activateHR != sOK {
		if state.client != nil {
			state.client.release()
		}
		return nil, hresultError("ActivateAudioInterfaceAsync(result)", state.activateHR)
	}
	if state.client == nil {
		return nil, errors.New("wasapi: ActivateAudioInterfaceAsync returned nil IAudioClient")
	}
	return state.client, nil
}

func (l *ProcessLoopback) drainPackets(captureClient *iAudioCaptureClient, samplesL, samplesR []float32) ([]float32, []float32, bool) {
	for {
		packetFrames, hr := captureClient.getNextPacketSize()
		if isDeviceInvalidated(hr) {
			return samplesL, samplesR, true
		}
		if hr != sOK || packetFrames == 0 {
			return samplesL, samplesR, false
		}

		dataPtr, numFrames, flags, hr := captureClient.getBuffer()
		if isDeviceInvalidated(hr) {
			return samplesL, samplesR, true
		}
		if hr == audclntSEmpty || hr != sOK || numFrames == 0 {
			if hr == sOK {
				_ = captureClient.releaseBuffer(numFrames)
			}
			return samplesL, samplesR, false
		}

		frames := int(numFrames)
		if flags&audclntBufferFlagsSilent != 0 || dataPtr == nil {
			samplesL, samplesR = FillSilence(frames, samplesL, samplesR)
		} else {
			interleaved := unsafe.Slice((*float32)(dataPtr), frames*int(DefaultChannels))
			samplesL, samplesR = DeinterleaveFloat32Stereo(interleaved, frames, l.currentGain(), samplesL, samplesR)
		}

		relHR := captureClient.releaseBuffer(numFrames)
		if len(samplesL) > 0 {
			l.invokeHandler(samplesL, samplesR)
		}
		if isDeviceInvalidated(relHR) {
			return samplesL, samplesR, true
		}
	}
}
