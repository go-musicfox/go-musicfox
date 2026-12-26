//go:build linux && (amd64 || arm64 || loong64 || ppc64le || riscv64)

// Package gstreamer provides a zero-CGO purego bridge to GStreamer 1.x
// (libgstreamer-1.0.so.0 + libgobject-2.0.so.0 + libglib-2.0.so.0 + optional
// libgstapp-1.0.so.0) for native Linux audio playback.
//
// All shared libraries and C symbols are resolved lazily at runtime with
// purego.Dlopen + Dlsym + RegisterFunc so the binary cross-compiles cleanly
// without GStreamer development headers and degrades gracefully when GStreamer
// or required plugins are not installed on the target machine.
package gstreamer

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"

	"github.com/go-musicfox/go-musicfox/utils/errorx"
)

// GLib fundamental GType constants (G_TYPE_MAKE_FUNDAMENTAL(x) = x << 2).
const (
	gTypeBoolean uintptr = 5 << 2
	gTypeInt64   uintptr = 10 << 2
	gTypeDouble  uintptr = 15 << 2
	gTypeString  uintptr = 16 << 2
)

// GStreamer 1.0 enum constants.
const (
	gstFormatTime int32 = 3

	gstStateChangeFailure int32 = 0

	gstSeekFlagFlush   uint32 = 1 << 0
	gstSeekFlagKeyUnit uint32 = 1 << 2

	gstMessageEOS          uint32 = 1 << 0
	gstMessageError        uint32 = 1 << 1
	gstMessageBuffering    uint32 = 1 << 5
	gstMessageStateChanged uint32 = 1 << 6
	gstMessageStreamStart  uint32 = 1 << 28

	gstBusMessageMask uint32 = gstMessageEOS |
		gstMessageError |
		gstMessageBuffering |
		gstMessageStateChanged |
		gstMessageStreamStart

	gstPadProbeTypeBuffer uint32  = 1 << 4
	gstPadProbeOK         uintptr = 1

	gstMapRead uint32 = 1 << 0

	gstFlowOK       int32 = 0
	gstFlowFlushing int32 = -2

	appsrcChunkSize = 32 * 1024
)

// C ABI structures verified against GStreamer 1.x / GLib 2.x headers.

// gValue is an opaque, 8-byte-aligned buffer strictly larger than sizeof(GValue)
// (24 bytes on 64-bit / 32-bit ARM EABI, 20 bytes on i386). Go never accesses
// fields directly; GLib reads/writes it via g_value_* APIs.
type gValue [4]uint64

type gError struct {
	domain  uint32
	code    int32
	message *byte
}

type gstMiniObject struct {
	gType       uintptr
	refcount    int32
	lockstate   int32
	flags       uint32
	copyFn      uintptr
	disposeFn   uintptr
	freeFn      uintptr
	privUint    uint32
	privPointer uintptr
}

type gstMessage struct {
	miniObject gstMiniObject
	msgType    uint32
	timestamp  uint64
	src        uintptr
}

type gstMapInfo struct {
	memory      uintptr
	flags       uint32
	data        *byte
	size        uintptr
	maxsize     uintptr
	userData    [4]uintptr
	gstReserved [4]uintptr
}

// Bound C symbols resolved via purego.Dlsym.
var (
	// libglib-2.0.so.0
	gGetApplicationName func() *byte
	gSetApplicationName func(name *byte)
	gGetPrgname         func() *byte
	gSetPrgname         func(prgname *byte)
	gFree               func(mem uintptr)
	gErrorFree          func(err uintptr)

	// libgobject-2.0.so.0
	gObjectSetProperty       func(object uintptr, propertyName *byte, value *gValue)
	gValueInit               func(value *gValue, gType uintptr) *gValue
	gValueUnset              func(value *gValue)
	gValueSetString          func(value *gValue, vString *byte)
	gValueSetDouble          func(value *gValue, vDouble float64)
	gValueSetInt64           func(value *gValue, vInt64 int64)
	gValueSetObject          func(value *gValue, vObject uintptr)
	gSignalConnectData       func(instance uintptr, detailedSignal *byte, cHandler, data, destroyData uintptr, connectFlags int32) uintptr
	gSignalHandlerDisconnect func(instance, handlerID uintptr)

	// libgstreamer-1.0.so.0
	gstInitCheck                func(argc, argv uintptr, err **gError) int32
	gstVersion                  func(major, minor, micro, nano *uint32)
	gstElementGetType           func() uintptr
	gstElementFactoryFind       func(name *byte) uintptr
	gstElementFactoryMake       func(factoryName, name *byte) uintptr
	gstElementSetState          func(element uintptr, state int32) int32
	gstElementQueryPosition     func(element uintptr, format int32, cur *int64) int32
	gstElementSeekSimple        func(element uintptr, format int32, seekFlags uint32, seekPos int64) int32
	gstElementGetBus            func(element uintptr) uintptr
	gstElementLink              func(src, dest uintptr) int32
	gstElementGetStaticPad      func(element uintptr, name *byte) uintptr
	gstElementAddPad            func(element, pad uintptr) int32
	gstBinNew                   func(name *byte) uintptr
	gstBinAdd                   func(bin, element uintptr) int32
	gstGhostPadNew              func(name *byte, target uintptr) uintptr
	gstBusTimedPopFiltered      func(bus uintptr, timeout uint64, types uint32) *gstMessage
	gstBusSetFlushing           func(bus uintptr, flushing int32)
	gstMessageParseError        func(message uintptr, gerr **gError, debug **byte)
	gstMessageParseStateChanged func(message uintptr, oldState, newState, pending *int32)
	gstMessageParseBuffering    func(message uintptr, percent *int32)
	gstPadAddProbe              func(pad uintptr, mask uint32, callback, userData, destroyData uintptr) uintptr
	gstPadRemoveProbe           func(pad, id uintptr)
	gstPadProbeInfoGetBuffer    func(info uintptr) uintptr
	gstPadGetCurrentCaps        func(pad uintptr) uintptr
	gstCapsGetStructure         func(caps uintptr, index uint32) uintptr
	gstStructureGetInt          func(structure uintptr, fieldName *byte, value *int32) int32
	gstBufferNewAllocate        func(allocator uintptr, size uintptr, params uintptr) uintptr
	gstBufferFill               func(buffer uintptr, offset uintptr, src *byte, size uintptr) uintptr
	gstBufferMap                func(buffer uintptr, info *gstMapInfo, flags uint32) int32
	gstBufferUnmap              func(buffer uintptr, info *gstMapInfo)
	gstMiniObjectUnref          func(miniObject uintptr)
	gstObjectRef                func(object uintptr) uintptr
	gstObjectRefSink            func(object uintptr) uintptr
	gstObjectUnref              func(object uintptr)
	gstObjectGetName            func(object uintptr) *byte
	gstUtilSetObjectArg         func(object uintptr, name, value *byte)

	// libgstapp-1.0.so.0 (optional, required for appsrc streaming)
	gstAppSrcPushBuffer  func(appsrc, buffer uintptr) int32
	gstAppSrcEndOfStream func(appsrc uintptr) int32
)

var (
	initOnce    sync.Once
	probeCached ProbeResult

	cbOnce           sync.Once
	aboutToFinishCB  uintptr
	padProbeCB       uintptr
	childAddedCB     uintptr
	sourceSetupCB    uintptr
	appsrcSeekDataCB uintptr

	nextHandleID     atomic.Uintptr
	pipelineRegistry sync.Map // uintptr -> *nativePipeline
)

// Probe initializes GStreamer lazily once and checks runtime library and
// plugin completeness without panicking.
func Probe() ProbeResult {
	initOnce.Do(func() {
		probeCached = loadAndProbe()
	})
	return probeCached
}

// Available reports whether GStreamer runtime and required playback plugins
// are usable on this Linux machine.
func Available() bool {
	return Probe().Ready
}

func dlopen(name string, register func(lib uintptr)) bool {
	lib, err := purego.Dlopen(name, purego.RTLD_LAZY|purego.RTLD_GLOBAL)
	if err != nil {
		slog.Debug("gstreamer: dlopen failed", "lib", name, "error", err)
		return false
	}
	register(lib)
	return true
}

func registerSymbol(fptr any, lib uintptr, name string) {
	sym, err := purego.Dlsym(lib, name)
	if err != nil {
		slog.Debug("gstreamer: symbol not found", "symbol", name)
		return
	}
	purego.RegisterFunc(fptr, sym)
}

func loadAndProbe() ProbeResult {
	res := ProbeResult{}

	if !dlopen("libglib-2.0.so.0", registerGLib) {
		res.Err = errors.New("libglib-2.0.so.0 not found")
		return res
	}
	if !dlopen("libgobject-2.0.so.0", registerGObject) {
		res.Err = errors.New("libgobject-2.0.so.0 not found")
		return res
	}
	if !dlopen("libgstreamer-1.0.so.0", registerGStreamer) {
		res.Err = errors.New("libgstreamer-1.0.so.0 not found")
		return res
	}
	// libgstapp is optional (shipped with gst-plugins-base).
	dlopen("libgstapp-1.0.so.0", registerGstApp)

	if missing := missingCoreSymbols(); len(missing) > 0 {
		res.Err = fmt.Errorf("missing required symbols: %s", strings.Join(missing, ", "))
		return res
	}

	if gSetApplicationName != nil && (gGetApplicationName == nil || gGetApplicationName() == nil) {
		gSetApplicationName(cString("go-musicfox"))
	}
	if gSetPrgname != nil && (gGetPrgname == nil || gGetPrgname() == nil) {
		gSetPrgname(cString("go-musicfox"))
	}

	var gerr *gError
	if gstInitCheck(0, 0, &gerr) == 0 {
		msg := readAndFreeGError(gerr)
		if msg == "" {
			msg = "gst_init_check failed"
		}
		res.Err = errors.New(msg)
		return res
	}

	if gstVersion != nil {
		gstVersion(&res.Version.Major, &res.Version.Minor, &res.Version.Micro, &res.Version.Nano)
	}

	// Prefer playbin3 on GStreamer >= 1.20 where gapless/stream-selection is mature.
	if (res.Version.Major > 1 || res.Version.Minor >= 20) && hasFactory("playbin3") {
		res.PlaybinFactory = "playbin3"
	} else if hasFactory("playbin") {
		res.PlaybinFactory = "playbin"
	} else if hasFactory("playbin3") {
		res.PlaybinFactory = "playbin3"
	} else {
		res.Missing = append(res.Missing, "playbin3/playbin")
	}

	switch {
	case hasFactory("autoaudiosink"):
		res.AudioSink = "autoaudiosink"
	case hasFactory("pipewiresink"):
		res.AudioSink = "pipewiresink"
	case hasFactory("pulsesink"):
		res.AudioSink = "pulsesink"
	case hasFactory("alsasink"):
		res.AudioSink = "alsasink"
	default:
		res.Missing = append(res.Missing, "autoaudiosink/pipewiresink/pulsesink/alsasink")
	}

	if !hasAnyFactory("mpg123audiodec", "avdec_mp3", "mad") {
		res.Missing = append(res.Missing, "mp3 decoder (mpg123audiodec/avdec_mp3)")
	}
	if !hasFactory("flacdec") {
		res.Missing = append(res.Missing, "flacdec")
	}

	res.HTTPReady = hasAnyFactory("souphttpsrc", "curlhttpsrc")
	res.AppSrcReady = hasAppSrcSupport() && hasFactory("appsrc")
	if !res.HTTPReady && !res.AppSrcReady {
		res.Missing = append(res.Missing, "http source (souphttpsrc/curlhttpsrc or appsrc)")
	}

	res.SpectrumReady = missingSpectrumSymbols() == 0 &&
		hasFactory("tee") &&
		hasFactory("queue") &&
		hasFactory("audioconvert") &&
		hasFactory("capsfilter") &&
		hasFactory("fakesink")

	if len(res.Missing) == 0 {
		res.Ready = true
	} else {
		res.Err = ErrUnavailable
	}
	return res
}

func registerGLib(lib uintptr) {
	registerSymbol(&gGetApplicationName, lib, "g_get_application_name")
	registerSymbol(&gSetApplicationName, lib, "g_set_application_name")
	registerSymbol(&gGetPrgname, lib, "g_get_prgname")
	registerSymbol(&gSetPrgname, lib, "g_set_prgname")
	registerSymbol(&gFree, lib, "g_free")
	registerSymbol(&gErrorFree, lib, "g_error_free")
}

func registerGObject(lib uintptr) {
	registerSymbol(&gObjectSetProperty, lib, "g_object_set_property")
	registerSymbol(&gValueInit, lib, "g_value_init")
	registerSymbol(&gValueUnset, lib, "g_value_unset")
	registerSymbol(&gValueSetString, lib, "g_value_set_string")
	registerSymbol(&gValueSetDouble, lib, "g_value_set_double")
	registerSymbol(&gValueSetInt64, lib, "g_value_set_int64")
	registerSymbol(&gValueSetObject, lib, "g_value_set_object")
	registerSymbol(&gSignalConnectData, lib, "g_signal_connect_data")
	registerSymbol(&gSignalHandlerDisconnect, lib, "g_signal_handler_disconnect")
}

func registerGStreamer(lib uintptr) {
	registerSymbol(&gstInitCheck, lib, "gst_init_check")
	registerSymbol(&gstVersion, lib, "gst_version")
	registerSymbol(&gstElementGetType, lib, "gst_element_get_type")
	registerSymbol(&gstElementFactoryFind, lib, "gst_element_factory_find")
	registerSymbol(&gstElementFactoryMake, lib, "gst_element_factory_make")
	registerSymbol(&gstElementSetState, lib, "gst_element_set_state")
	registerSymbol(&gstElementQueryPosition, lib, "gst_element_query_position")
	registerSymbol(&gstElementSeekSimple, lib, "gst_element_seek_simple")
	registerSymbol(&gstElementGetBus, lib, "gst_element_get_bus")
	registerSymbol(&gstElementLink, lib, "gst_element_link")
	registerSymbol(&gstElementGetStaticPad, lib, "gst_element_get_static_pad")
	registerSymbol(&gstElementAddPad, lib, "gst_element_add_pad")
	registerSymbol(&gstBinNew, lib, "gst_bin_new")
	registerSymbol(&gstBinAdd, lib, "gst_bin_add")
	registerSymbol(&gstGhostPadNew, lib, "gst_ghost_pad_new")
	registerSymbol(&gstBusTimedPopFiltered, lib, "gst_bus_timed_pop_filtered")
	registerSymbol(&gstBusSetFlushing, lib, "gst_bus_set_flushing")
	registerSymbol(&gstMessageParseError, lib, "gst_message_parse_error")
	registerSymbol(&gstMessageParseStateChanged, lib, "gst_message_parse_state_changed")
	registerSymbol(&gstMessageParseBuffering, lib, "gst_message_parse_buffering")
	registerSymbol(&gstPadAddProbe, lib, "gst_pad_add_probe")
	registerSymbol(&gstPadRemoveProbe, lib, "gst_pad_remove_probe")
	registerSymbol(&gstPadProbeInfoGetBuffer, lib, "gst_pad_probe_info_get_buffer")
	registerSymbol(&gstPadGetCurrentCaps, lib, "gst_pad_get_current_caps")
	registerSymbol(&gstCapsGetStructure, lib, "gst_caps_get_structure")
	registerSymbol(&gstStructureGetInt, lib, "gst_structure_get_int")
	registerSymbol(&gstBufferNewAllocate, lib, "gst_buffer_new_allocate")
	registerSymbol(&gstBufferFill, lib, "gst_buffer_fill")
	registerSymbol(&gstBufferMap, lib, "gst_buffer_map")
	registerSymbol(&gstBufferUnmap, lib, "gst_buffer_unmap")
	registerSymbol(&gstMiniObjectUnref, lib, "gst_mini_object_unref")
	registerSymbol(&gstObjectRef, lib, "gst_object_ref")
	registerSymbol(&gstObjectRefSink, lib, "gst_object_ref_sink")
	registerSymbol(&gstObjectUnref, lib, "gst_object_unref")
	registerSymbol(&gstObjectGetName, lib, "gst_object_get_name")
	registerSymbol(&gstUtilSetObjectArg, lib, "gst_util_set_object_arg")
}

func registerGstApp(lib uintptr) {
	registerSymbol(&gstAppSrcPushBuffer, lib, "gst_app_src_push_buffer")
	registerSymbol(&gstAppSrcEndOfStream, lib, "gst_app_src_end_of_stream")
}

func hasAppSrcSupport() bool {
	return gstAppSrcPushBuffer != nil &&
		gstAppSrcEndOfStream != nil &&
		gstBufferNewAllocate != nil &&
		gstBufferFill != nil &&
		gstObjectRef != nil
}

func missingCoreSymbols() []string {
	var missing []string
	check := func(ok bool, name string) {
		if !ok {
			missing = append(missing, name)
		}
	}
	check(gFree != nil, "g_free")
	check(gErrorFree != nil, "g_error_free")
	check(gObjectSetProperty != nil, "g_object_set_property")
	check(gValueInit != nil, "g_value_init")
	check(gValueUnset != nil, "g_value_unset")
	check(gValueSetString != nil, "g_value_set_string")
	check(gValueSetDouble != nil, "g_value_set_double")
	check(gValueSetInt64 != nil, "g_value_set_int64")
	check(gValueSetObject != nil, "g_value_set_object")
	check(gSignalConnectData != nil, "g_signal_connect_data")
	check(gSignalHandlerDisconnect != nil, "g_signal_handler_disconnect")
	check(gstInitCheck != nil, "gst_init_check")
	check(gstElementGetType != nil, "gst_element_get_type")
	check(gstElementFactoryFind != nil, "gst_element_factory_find")
	check(gstElementFactoryMake != nil, "gst_element_factory_make")
	check(gstElementSetState != nil, "gst_element_set_state")
	check(gstElementQueryPosition != nil, "gst_element_query_position")
	check(gstElementSeekSimple != nil, "gst_element_seek_simple")
	check(gstElementGetBus != nil, "gst_element_get_bus")
	check(gstBusTimedPopFiltered != nil, "gst_bus_timed_pop_filtered")
	check(gstMessageParseError != nil, "gst_message_parse_error")
	check(gstMessageParseStateChanged != nil, "gst_message_parse_state_changed")
	check(gstMessageParseBuffering != nil, "gst_message_parse_buffering")
	check(gstMiniObjectUnref != nil, "gst_mini_object_unref")
	check(gstObjectRef != nil, "gst_object_ref")
	check(gstObjectRefSink != nil, "gst_object_ref_sink")
	check(gstObjectUnref != nil, "gst_object_unref")
	check(gstUtilSetObjectArg != nil, "gst_util_set_object_arg")
	return missing
}

func missingSpectrumSymbols() int {
	n := 0
	for _, ok := range []bool{
		gstElementLink != nil,
		gstElementGetStaticPad != nil,
		gstElementAddPad != nil,
		gstBinNew != nil,
		gstBinAdd != nil,
		gstGhostPadNew != nil,
		gstPadAddProbe != nil,
		gstPadRemoveProbe != nil,
		gstPadProbeInfoGetBuffer != nil,
		gstPadGetCurrentCaps != nil,
		gstCapsGetStructure != nil,
		gstStructureGetInt != nil,
		gstBufferMap != nil,
		gstBufferUnmap != nil,
	} {
		if !ok {
			n++
		}
	}
	return n
}

func hasFactory(name string) bool {
	if gstElementFactoryFind == nil {
		return false
	}
	f := gstElementFactoryFind(cString(name))
	if f == 0 {
		return false
	}
	gstObjectUnref(f)
	return true
}

func hasAnyFactory(names ...string) bool {
	for _, name := range names {
		if hasFactory(name) {
			return true
		}
	}
	return false
}

func ensureCallbacks() {
	cbOnce.Do(func() {
		aboutToFinishCB = purego.NewCallback(func(_, userData uintptr) {
			v, ok := pipelineRegistry.Load(userData)
			if !ok {
				return
			}
			v.(*nativePipeline).handleAboutToFinish()
		})
		padProbeCB = purego.NewCallback(func(pad, info, userData uintptr) uintptr {
			v, ok := pipelineRegistry.Load(userData)
			if !ok {
				return gstPadProbeOK
			}
			v.(*nativePipeline).handlePadBuffer(pad, info)
			return gstPadProbeOK
		})
		childAddedCB = purego.NewCallback(func(_, child, _, _ uintptr) {
			applyStreamPropertiesIfSupported(child)
		})
		sourceSetupCB = purego.NewCallback(func(_, source, userData uintptr) {
			v, ok := pipelineRegistry.Load(userData)
			if !ok {
				return
			}
			v.(*nativePipeline).handleSourceSetup(source)
		})
		appsrcSeekDataCB = purego.NewCallback(func(_ uintptr, offset uint64, userData uintptr) int32 {
			// Note: first arg is GstElement* appsrc, second is guint64 offset.
			return handleAppSrcSeekDispatch(userData, offset)
		})
	})
}

func handleAppSrcSeekDispatch(userData uintptr, offset uint64) int32 {
	v, ok := pipelineRegistry.Load(userData)
	if !ok {
		return 0
	}
	return v.(*nativePipeline).handleAppSrcSeek(offset)
}

func applyStreamPropertiesIfSupported(elem uintptr) {
	if elem == 0 || gstObjectGetName == nil || gstUtilSetObjectArg == nil {
		return
	}
	namePtr := gstObjectGetName(elem)
	name := readAndFreeCString(namePtr)
	if strings.Contains(name, "pulse") || strings.Contains(name, "pipewire") {
		gstUtilSetObjectArg(elem, cString("stream-properties"), cString("props,application.name=go-musicfox,media.role=music"))
	}
}

type appsrcSession struct {
	mu      sync.Mutex
	src     StreamSource
	appsrc  uintptr
	seekID  uintptr
	seekGen atomic.Uint64
	wakeCh  chan struct{}
	stopCh  chan struct{}
	doneCh  chan struct{}
	closed  bool
}

func (s *appsrcSession) stop() {
	s.mu.Lock()
	if s.closed {
		done := s.doneCh
		s.mu.Unlock()
		if done != nil {
			<-done
		}
		return
	}
	s.closed = true
	if s.stopCh != nil {
		close(s.stopCh)
	}
	src := s.src
	appsrc := s.appsrc
	seekID := s.seekID
	done := s.doneCh
	s.seekID = 0
	s.mu.Unlock()

	if appsrc != 0 && seekID != 0 {
		gSignalHandlerDisconnect(appsrc, seekID)
	}
	if src != nil {
		_ = src.Close()
	}
	if done != nil {
		<-done
	}
	if appsrc != 0 {
		gstObjectUnref(appsrc)
	}
}

type nativePipeline struct {
	handleID uintptr

	mu            sync.Mutex
	closed        bool
	playbin       uintptr
	bus           uintptr
	probePad      uintptr
	probeID       uintptr
	atfSigID      uintptr
	sourceSetupID uintptr

	spectrumActive bool
	appsrcReady    bool
	httpURIReady   bool

	cbMu          sync.RWMutex
	aboutToFinish func()
	pcmHandler    PCMHandler

	// appsrc feeder state (separate mutex so source-setup / seek-data callbacks
	// on GStreamer's streaming thread never deadlock with pipeline.mu).
	appMu      sync.Mutex
	pendingSrc StreamSource
	activeFeed *appsrcSession

	// Synthetic bus error channel used by the Go appsrc feeder to surface read
	// failures as BusEventError (triggering player retry) instead of EOS.
	synthErrCh chan BusEvent

	// Streaming-thread PCM extraction state.
	pcmMu      sync.Mutex
	sampleRate atomic.Int32
	channels   atomic.Int32
	bufL       []float32
	bufR       []float32
}

// NewPipeline constructs a GStreamer playbin3/playbin audio playback pipeline.
func NewPipeline(opts PipelineOptions) (Pipeline, error) {
	probe := Probe()
	if !probe.Ready {
		return nil, fmt.Errorf("%w: %s", ErrUnavailable, probe.Summary())
	}

	ensureCallbacks()

	playbin := gstElementFactoryMake(cString(probe.PlaybinFactory), cString("musicfox-playbin"))
	if playbin == 0 {
		return nil, fmt.Errorf("gstreamer: failed to create %s element", probe.PlaybinFactory)
	}
	gstObjectRefSink(playbin)

	// Enable audio and soft-volume only; skip video/subtitle decoding.
	gstUtilSetObjectArg(playbin, cString("flags"), cString("audio+soft-volume"))

	if opts.BufferDuration > 0 {
		setInt64Prop(playbin, "buffer-duration", opts.BufferDuration.Nanoseconds())
	}

	bus := gstElementGetBus(playbin)
	if bus == 0 {
		gstObjectUnref(playbin)
		return nil, errors.New("gstreamer: failed to get pipeline bus")
	}

	p := &nativePipeline{
		handleID:     nextHandleID.Add(1),
		playbin:      playbin,
		bus:          bus,
		appsrcReady:  probe.AppSrcReady,
		httpURIReady: probe.HTTPReady,
		synthErrCh:   make(chan BusEvent, 4),
	}
	pipelineRegistry.Store(p.handleID, p)

	sinkFactory := resolveAudioSinkFactory(opts.AudioSink, probe.AudioSink)
	if opts.EnableSpectrum && probe.SpectrumReady {
		if err := p.attachSpectrumSinkBin(sinkFactory); err != nil {
			slog.Warn("gstreamer: spectrum audio-sink bin setup failed; falling back to plain audio sink", "error", err)
			p.attachPlainAudioSink(sinkFactory)
		}
	} else {
		p.attachPlainAudioSink(sinkFactory)
	}

	p.atfSigID = gSignalConnectData(playbin, cString("about-to-finish"), aboutToFinishCB, p.handleID, 0, 0)
	if p.appsrcReady {
		p.sourceSetupID = gSignalConnectData(playbin, cString("source-setup"), sourceSetupCB, p.handleID, 0, 0)
	}

	return p, nil
}

func resolveAudioSinkFactory(configured, fallback string) string {
	s := strings.TrimSpace(configured)
	if s != "" && s != "auto" && hasFactory(s) {
		return s
	}
	if fallback != "" {
		return fallback
	}
	return "autoaudiosink"
}

func makeAudioSink(factory string) uintptr {
	sink := gstElementFactoryMake(cString(factory), cString("musicfox-audiosink"))
	if sink == 0 {
		return 0
	}
	switch factory {
	case "pulsesink", "pipewiresink":
		gstUtilSetObjectArg(sink, cString("stream-properties"), cString("props,application.name=go-musicfox,media.role=music"))
	case "autoaudiosink":
		// When autoaudiosink dynamically creates pulsesink or pipewiresink,
		// apply desktop mixer metadata (application.name & media.role).
		gSignalConnectData(sink, cString("child-added"), childAddedCB, 0, 0, 0)
	}
	return sink
}

func (p *nativePipeline) attachPlainAudioSink(sinkFactory string) {
	sink := makeAudioSink(sinkFactory)
	if sink == 0 {
		slog.Warn("gstreamer: failed to create audio sink element; keeping playbin default sink", "factory", sinkFactory)
		return
	}
	gstObjectRefSink(sink)
	setElementProp(p.playbin, "audio-sink", sink)
	gstObjectUnref(sink)
}

func (p *nativePipeline) attachSpectrumSinkBin(sinkFactory string) error {
	bin := gstBinNew(cString("musicfox-audio-bin"))
	if bin == 0 {
		return errors.New("failed to create GstBin")
	}
	gstObjectRefSink(bin)

	tee := gstElementFactoryMake(cString("tee"), cString("musicfox-tee"))
	playQueue := gstElementFactoryMake(cString("queue"), cString("musicfox-play-queue"))
	audioSink := makeAudioSink(sinkFactory)
	tapQueue := gstElementFactoryMake(cString("queue"), cString("musicfox-tap-queue"))
	convert := gstElementFactoryMake(cString("audioconvert"), cString("musicfox-tap-convert"))
	capsfilter := gstElementFactoryMake(cString("capsfilter"), cString("musicfox-tap-caps"))
	fakesink := gstElementFactoryMake(cString("fakesink"), cString("musicfox-tap-sink"))

	elems := []uintptr{tee, playQueue, audioSink, tapQueue, convert, capsfilter, fakesink}
	for _, e := range elems {
		if e == 0 {
			for _, created := range elems {
				if created != 0 {
					gstObjectRefSink(created)
					gstObjectUnref(created)
				}
			}
			gstObjectUnref(bin)
			return errors.New("failed to create spectrum bin elements")
		}
	}

	// Never let the spectrum tap stall audio output.
	gstUtilSetObjectArg(tapQueue, cString("leaky"), cString("downstream"))
	gstUtilSetObjectArg(tapQueue, cString("max-size-buffers"), cString("2"))
	gstUtilSetObjectArg(tapQueue, cString("max-size-bytes"), cString("0"))
	gstUtilSetObjectArg(tapQueue, cString("max-size-time"), cString("0"))
	gstUtilSetObjectArg(capsfilter, cString("caps"), cString("audio/x-raw,format=F32LE,layout=interleaved,channels=2"))
	// sync=true aligns spectrum frames with actual audible output time.
	gstUtilSetObjectArg(fakesink, cString("sync"), cString("true"))
	gstUtilSetObjectArg(fakesink, cString("qos"), cString("false"))

	for i, e := range elems {
		if gstBinAdd(bin, e) == 0 {
			for _, rem := range elems[i:] {
				gstObjectRefSink(rem)
				gstObjectUnref(rem)
			}
			gstObjectUnref(bin)
			return errors.New("gst_bin_add failed")
		}
	}

	if gstElementLink(tee, playQueue) == 0 ||
		gstElementLink(playQueue, audioSink) == 0 ||
		gstElementLink(tee, tapQueue) == 0 ||
		gstElementLink(tapQueue, convert) == 0 ||
		gstElementLink(convert, capsfilter) == 0 ||
		gstElementLink(capsfilter, fakesink) == 0 {
		gstObjectUnref(bin)
		return errors.New("failed to link spectrum bin elements")
	}

	teeSinkPad := gstElementGetStaticPad(tee, cString("sink"))
	if teeSinkPad == 0 {
		gstObjectUnref(bin)
		return errors.New("failed to get tee sink pad")
	}
	ghost := gstGhostPadNew(cString("sink"), teeSinkPad)
	gstObjectUnref(teeSinkPad)
	if ghost == 0 {
		gstObjectUnref(bin)
		return errors.New("failed to create ghost pad")
	}
	if gstElementAddPad(bin, ghost) == 0 {
		gstObjectRefSink(ghost)
		gstObjectUnref(ghost)
		gstObjectUnref(bin)
		return errors.New("failed to add ghost pad to bin")
	}

	tapPad := gstElementGetStaticPad(fakesink, cString("sink"))
	if tapPad == 0 {
		gstObjectUnref(bin)
		return errors.New("failed to get fakesink sink pad")
	}
	probeID := gstPadAddProbe(tapPad, gstPadProbeTypeBuffer, padProbeCB, p.handleID, 0)
	if probeID == 0 {
		gstObjectUnref(tapPad)
		gstObjectUnref(bin)
		return errors.New("failed to attach buffer pad probe")
	}

	p.probePad = tapPad
	p.probeID = probeID
	p.spectrumActive = true

	setElementProp(p.playbin, "audio-sink", bin)
	gstObjectUnref(bin)
	return nil
}

func (p *nativePipeline) handleAboutToFinish() {
	p.cbMu.RLock()
	fn := p.aboutToFinish
	p.cbMu.RUnlock()
	if fn != nil {
		fn()
	}
}

func (p *nativePipeline) handleSourceSetup(source uintptr) {
	if source == 0 || !p.appsrcReady {
		return
	}

	p.appMu.Lock()
	if p.pendingSrc == nil {
		p.appMu.Unlock()
		return
	}
	src := p.pendingSrc
	p.pendingSrc = nil
	oldFeed := p.activeFeed
	p.activeFeed = nil

	gstObjectRef(source)
	gstUtilSetObjectArg(source, cString("format"), cString("bytes"))
	gstUtilSetObjectArg(source, cString("block"), cString("true"))
	gstUtilSetObjectArg(source, cString("max-bytes"), cString("262144"))
	if src.Seekable() {
		gstUtilSetObjectArg(source, cString("stream-type"), cString("seekable"))
	} else {
		gstUtilSetObjectArg(source, cString("stream-type"), cString("stream"))
	}
	setInt64Prop(source, "size", src.Size())

	sess := &appsrcSession{
		src:    src,
		appsrc: source,
		wakeCh: make(chan struct{}, 1),
		stopCh: make(chan struct{}),
		doneCh: make(chan struct{}),
	}
	if src.Seekable() {
		sess.seekID = gSignalConnectData(source, cString("seek-data"), appsrcSeekDataCB, p.handleID, 0, 0)
	}
	p.activeFeed = sess
	p.appMu.Unlock()

	if oldFeed != nil {
		errorx.Go(oldFeed.stop)
	}

	errorx.Go(func() {
		p.runAppSrcFeeder(sess)
	})
}

func (p *nativePipeline) runAppSrcFeeder(sess *appsrcSession) {
	defer close(sess.doneCh)
	buf := make([]byte, appsrcChunkSize)

	for {
		select {
		case <-sess.stopCh:
			return
		default:
		}

		sess.mu.Lock()
		if sess.closed {
			sess.mu.Unlock()
			return
		}
		src := sess.src
		appsrc := sess.appsrc
		sess.mu.Unlock()

		gen := sess.seekGen.Load()
		n, err := src.Read(buf)
		if n > 0 {
			gstBuf := gstBufferNewAllocate(0, uintptr(n), 0)
			if gstBuf == 0 {
				slog.Warn("gstreamer: failed to allocate appsrc buffer")
				p.emitSynthError("appsrc buffer allocation failed", "go appsrc feeder")
				return
			}
			gstBufferFill(gstBuf, 0, &buf[0], uintptr(n))
			// gst_app_src_push_buffer takes ownership of gstBuf.
			flow := gstAppSrcPushBuffer(appsrc, gstBuf)
			if flow == gstFlowFlushing {
				// Flushing during seek or state change; wait briefly for seek wake or stop.
				timer := time.NewTimer(5 * time.Millisecond)
				select {
				case <-sess.stopCh:
					timer.Stop()
					return
				case <-sess.wakeCh:
					timer.Stop()
				case <-timer.C:
				}
				continue
			}
			if flow != gstFlowOK {
				// Wait for either shutdown or a subsequent seek that restarts streaming.
				select {
				case <-sess.stopCh:
					return
				case <-sess.wakeCh:
					continue
				}
			}
		}

		if err != nil {
			if sess.seekGen.Load() != gen {
				// Ignore transient error caused by a concurrent seek.
				continue
			}
			if errors.Is(err, io.EOF) {
				_ = gstAppSrcEndOfStream(appsrc)
				// Stay alive so backward seeks after buffered EOF can resume feeding.
				select {
				case <-sess.stopCh:
					return
				case <-sess.wakeCh:
					continue
				}
			}
			select {
			case <-sess.stopCh:
			default:
				slog.Warn("gstreamer: appsrc read error", "error", err)
				p.emitSynthError(fmt.Sprintf("appsrc read error: %v", err), "go appsrc feeder")
			}
			return
		}
	}
}

func (p *nativePipeline) emitSynthError(msg, debugInfo string) {
	select {
	case p.synthErrCh <- BusEvent{
		Kind:       BusEventError,
		ErrMessage: msg,
		DebugInfo:  debugInfo,
	}:
	default:
	}
	// Briefly pulse bus flushing so any goroutine blocked in
	// gst_bus_timed_pop_filtered wakes immediately and picks up synthErrCh.
	if gstBusSetFlushing == nil {
		return
	}
	bus, _, ok := p.acquireBus()
	if !ok {
		return
	}
	defer gstObjectUnref(bus)
	gstBusSetFlushing(bus, 1)
	gstBusSetFlushing(bus, 0)
}

func (p *nativePipeline) handleAppSrcSeek(offset uint64) int32 {
	p.appMu.Lock()
	sess := p.activeFeed
	p.appMu.Unlock()
	if sess == nil {
		return 0
	}

	sess.mu.Lock()
	if sess.closed || sess.src == nil {
		sess.mu.Unlock()
		return 0
	}
	_, err := sess.src.Seek(int64(offset), io.SeekStart)
	if err == nil {
		sess.seekGen.Add(1)
	}
	sess.mu.Unlock()

	if err != nil {
		slog.Warn("gstreamer: appsrc seek failed", "offset", offset, "error", err)
		return 0
	}
	select {
	case sess.wakeCh <- struct{}{}:
	default:
	}
	return 1
}

func (p *nativePipeline) stopAppSrc() {
	p.appMu.Lock()
	pending := p.pendingSrc
	p.pendingSrc = nil
	active := p.activeFeed
	p.activeFeed = nil
	p.appMu.Unlock()

	if pending != nil {
		_ = pending.Close()
	}
	if active != nil {
		active.stop()
	}
}

func (p *nativePipeline) handlePadBuffer(pad, info uintptr) {
	p.cbMu.RLock()
	handler := p.pcmHandler
	p.cbMu.RUnlock()
	if handler == nil {
		return
	}

	buf := gstPadProbeInfoGetBuffer(info)
	if buf == 0 {
		return
	}

	rate := int(p.sampleRate.Load())
	ch := int(p.channels.Load())
	if rate <= 0 || ch <= 0 {
		rate, ch = queryPadAudioCaps(pad)
		if rate > 0 {
			p.sampleRate.Store(int32(rate))
		}
		if ch > 0 {
			p.channels.Store(int32(ch))
		}
	}
	if rate <= 0 {
		rate = 44100
	}
	if ch <= 0 {
		ch = 2
	}

	var mapInfo gstMapInfo
	if gstBufferMap(buf, &mapInfo, gstMapRead) == 0 {
		return
	}
	defer gstBufferUnmap(buf, &mapInfo)

	if mapInfo.data == nil || mapInfo.size == 0 {
		return
	}

	raw := unsafe.Slice(mapInfo.data, int(mapInfo.size))

	p.pcmMu.Lock()
	p.bufL, p.bufR = DeinterleaveF32LE(raw, ch, p.bufL, p.bufR)
	if len(p.bufL) > 0 {
		handler(float64(rate), p.bufL, p.bufR)
	}
	p.pcmMu.Unlock()
}

func queryPadAudioCaps(pad uintptr) (sampleRate, channels int) {
	caps := gstPadGetCurrentCaps(pad)
	if caps == 0 {
		return 0, 0
	}
	defer gstMiniObjectUnref(caps)

	st := gstCapsGetStructure(caps, 0)
	if st == 0 {
		return 0, 0
	}
	var r, c int32
	if gstStructureGetInt(st, cString("rate"), &r) != 0 {
		sampleRate = int(r)
	}
	if gstStructureGetInt(st, cString("channels"), &c) != 0 {
		channels = int(c)
	}
	return sampleRate, channels
}

func (p *nativePipeline) acquirePlaybin() (uintptr, bool) {
	p.mu.Lock()
	if p.closed || p.playbin == 0 {
		p.mu.Unlock()
		return 0, false
	}
	pb := p.playbin
	gstObjectRef(pb)
	p.mu.Unlock()
	return pb, true
}

func (p *nativePipeline) acquireBus() (bus, playbin uintptr, ok bool) {
	p.mu.Lock()
	if p.closed || p.bus == 0 {
		p.mu.Unlock()
		return 0, 0, false
	}
	bus = p.bus
	playbin = p.playbin
	gstObjectRef(bus)
	p.mu.Unlock()
	return bus, playbin, true
}

func (p *nativePipeline) SetURI(uri string) error {
	playbin, ok := p.acquirePlaybin()
	if !ok {
		return errors.New("gstreamer: pipeline closed")
	}
	defer gstObjectUnref(playbin)

	// Clear any unused pending appsrc source if switching back to URI mode.
	p.appMu.Lock()
	if p.pendingSrc != nil {
		_ = p.pendingSrc.Close()
		p.pendingSrc = nil
	}
	p.appMu.Unlock()

	p.sampleRate.Store(0)
	p.channels.Store(0)
	setStringProp(playbin, "uri", uri)
	return nil
}

func (p *nativePipeline) SetAppSrc(src StreamSource) error {
	if !p.appsrcReady {
		if src != nil {
			_ = src.Close()
		}
		return ErrAppSrcUnavailable
	}
	if src == nil {
		return errors.New("gstreamer: nil StreamSource")
	}

	playbin, ok := p.acquirePlaybin()
	if !ok {
		_ = src.Close()
		return errors.New("gstreamer: pipeline closed")
	}
	defer gstObjectUnref(playbin)

	p.appMu.Lock()
	if p.pendingSrc != nil {
		_ = p.pendingSrc.Close()
	}
	p.pendingSrc = src
	p.appMu.Unlock()

	p.sampleRate.Store(0)
	p.channels.Store(0)
	setStringProp(playbin, "uri", "appsrc://")
	return nil
}

func (p *nativePipeline) SetState(state State) error {
	playbin, ok := p.acquirePlaybin()
	if !ok {
		return errors.New("gstreamer: pipeline closed")
	}
	defer gstObjectUnref(playbin)

	ret := gstElementSetState(playbin, int32(state))
	// Transitioning to READY/NULL flushes appsrc and unblocks push_buffer so
	// stopping the feeder goroutine afterward is instant and deadlock-free.
	if state == StateReady || state == StateNull {
		p.stopAppSrc()
	}
	if ret == gstStateChangeFailure {
		return fmt.Errorf("gstreamer: failed to set state to %s", state)
	}
	return nil
}

func (p *nativePipeline) SetVolume(linear float64) error {
	playbin, ok := p.acquirePlaybin()
	if !ok {
		return errors.New("gstreamer: pipeline closed")
	}
	defer gstObjectUnref(playbin)

	if linear < 0 {
		linear = 0
	}
	if linear > 10 {
		linear = 10
	}
	setDoubleProp(playbin, "volume", linear)
	return nil
}

func (p *nativePipeline) QueryPosition() (time.Duration, bool) {
	playbin, ok := p.acquirePlaybin()
	if !ok {
		return 0, false
	}
	defer gstObjectUnref(playbin)

	var posNs int64
	if gstElementQueryPosition(playbin, gstFormatTime, &posNs) == 0 || posNs < 0 {
		return 0, false
	}
	return time.Duration(posNs), true
}

func (p *nativePipeline) Seek(position time.Duration) bool {
	playbin, ok := p.acquirePlaybin()
	if !ok {
		return false
	}
	defer gstObjectUnref(playbin)

	if position < 0 {
		position = 0
	}
	return gstElementSeekSimple(playbin, gstFormatTime, gstSeekFlagFlush|gstSeekFlagKeyUnit, position.Nanoseconds()) != 0
}

func (p *nativePipeline) PollBus(timeout time.Duration) (BusEvent, bool) {
	select {
	case ev := <-p.synthErrCh:
		return ev, true
	default:
	}

	bus, playbin, ok := p.acquireBus()
	if !ok {
		return BusEvent{}, false
	}
	defer gstObjectUnref(bus)

	var timeoutNs uint64
	if timeout > 0 {
		timeoutNs = uint64(timeout.Nanoseconds())
	}
	msg := gstBusTimedPopFiltered(bus, timeoutNs, gstBusMessageMask)
	if msg == nil {
		select {
		case ev := <-p.synthErrCh:
			return ev, true
		default:
			return BusEvent{}, false
		}
	}
	msgPtr := uintptr(unsafe.Pointer(msg))
	defer gstMiniObjectUnref(msgPtr)

	switch msg.msgType {
	case gstMessageEOS:
		return BusEvent{Kind: BusEventEOS}, true

	case gstMessageError:
		var gerr *gError
		var debugPtr *byte
		gstMessageParseError(msgPtr, &gerr, &debugPtr)
		errMsg := readAndFreeGError(gerr)
		debugStr := readAndFreeCString(debugPtr)
		return BusEvent{
			Kind:       BusEventError,
			ErrMessage: errMsg,
			DebugInfo:  debugStr,
		}, true

	case gstMessageStateChanged:
		var oldS, newS, pendingS int32
		gstMessageParseStateChanged(msgPtr, &oldS, &newS, &pendingS)
		return BusEvent{
			Kind:         BusEventStateChanged,
			OldState:     State(oldS),
			NewState:     State(newS),
			PendingState: State(pendingS),
			FromPipeline: msg.src == playbin,
		}, true

	case gstMessageBuffering:
		var pct int32
		gstMessageParseBuffering(msgPtr, &pct)
		return BusEvent{
			Kind:             BusEventBuffering,
			BufferingPercent: int(pct),
		}, true

	case gstMessageStreamStart:
		// Refresh negotiated audio caps for the new stream (e.g. gapless rate switch).
		p.sampleRate.Store(0)
		p.channels.Store(0)
		return BusEvent{Kind: BusEventStreamStart}, true

	default:
		return BusEvent{}, false
	}
}

func (p *nativePipeline) FlushBus() {
	for {
		select {
		case <-p.synthErrCh:
		default:
			goto flushNative
		}
	}
flushNative:
	bus, _, ok := p.acquireBus()
	if !ok {
		return
	}
	defer gstObjectUnref(bus)

	if gstBusSetFlushing != nil {
		// Toggling flushing drains all queued messages and immediately wakes
		// any thread blocked in gst_bus_timed_pop_filtered from the old track.
		gstBusSetFlushing(bus, 1)
		gstBusSetFlushing(bus, 0)
		return
	}
	for {
		msg := gstBusTimedPopFiltered(bus, 0, gstBusMessageMask)
		if msg == nil {
			return
		}
		gstMiniObjectUnref(uintptr(unsafe.Pointer(msg)))
	}
}

func (p *nativePipeline) Wakeup() {
	if gstBusSetFlushing == nil {
		return
	}
	bus, _, ok := p.acquireBus()
	if !ok {
		return
	}
	defer gstObjectUnref(bus)
	gstBusSetFlushing(bus, 1)
}

func (p *nativePipeline) SetAboutToFinish(fn func()) {
	p.cbMu.Lock()
	p.aboutToFinish = fn
	p.cbMu.Unlock()
}

func (p *nativePipeline) SetPCMHandler(fn PCMHandler) {
	p.cbMu.Lock()
	p.pcmHandler = fn
	p.cbMu.Unlock()
}

func (p *nativePipeline) SpectrumAvailable() bool {
	return p.spectrumActive
}

func (p *nativePipeline) AppSrcAvailable() bool {
	return p.appsrcReady
}

func (p *nativePipeline) HTTPURIAvailable() bool {
	return p.httpURIReady
}

func (p *nativePipeline) Close() {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return
	}
	p.closed = true
	playbin := p.playbin
	bus := p.bus
	probePad := p.probePad
	probeID := p.probeID
	atfSigID := p.atfSigID
	sourceSetupID := p.sourceSetupID
	p.playbin = 0
	p.bus = 0
	p.probePad = 0
	p.probeID = 0
	p.atfSigID = 0
	p.sourceSetupID = 0
	p.mu.Unlock()

	p.cbMu.Lock()
	p.aboutToFinish = nil
	p.pcmHandler = nil
	p.cbMu.Unlock()
	pipelineRegistry.Delete(p.handleID)

	if probePad != 0 && probeID != 0 {
		gstPadRemoveProbe(probePad, probeID)
	}
	if probePad != 0 {
		gstObjectUnref(probePad)
	}
	if playbin != 0 {
		if atfSigID != 0 {
			gSignalHandlerDisconnect(playbin, atfSigID)
		}
		if sourceSetupID != 0 {
			gSignalHandlerDisconnect(playbin, sourceSetupID)
		}
		gstElementSetState(playbin, int32(StateNull))
	}
	p.stopAppSrc()
	if bus != 0 {
		gstObjectUnref(bus)
	}
	if playbin != 0 {
		gstObjectUnref(playbin)
	}
}

// Non-variadic GObject property helpers (safe across 64-bit Linux ABIs).

func setStringProp(obj uintptr, name, val string) {
	var gv gValue
	gValueInit(&gv, gTypeString)
	gValueSetString(&gv, cString(val))
	gObjectSetProperty(obj, cString(name), &gv)
	gValueUnset(&gv)
	runtime.KeepAlive(&gv)
}

func setDoubleProp(obj uintptr, name string, val float64) {
	var gv gValue
	gValueInit(&gv, gTypeDouble)
	gValueSetDouble(&gv, val)
	gObjectSetProperty(obj, cString(name), &gv)
	gValueUnset(&gv)
	runtime.KeepAlive(&gv)
}

func setInt64Prop(obj uintptr, name string, val int64) {
	var gv gValue
	gValueInit(&gv, gTypeInt64)
	gValueSetInt64(&gv, val)
	gObjectSetProperty(obj, cString(name), &gv)
	gValueUnset(&gv)
	runtime.KeepAlive(&gv)
}

func setElementProp(obj uintptr, name string, elem uintptr) {
	var gv gValue
	gValueInit(&gv, gstElementGetType())
	gValueSetObject(&gv, elem)
	gObjectSetProperty(obj, cString(name), &gv)
	gValueUnset(&gv)
	runtime.KeepAlive(&gv)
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

func readAndFreeGError(ge *gError) string {
	if ge == nil {
		return ""
	}
	defer gErrorFree(uintptr(unsafe.Pointer(ge)))
	return copyCString(ge.message)
}

func readAndFreeCString(ptr *byte) string {
	if ptr == nil {
		return ""
	}
	defer gFree(uintptr(unsafe.Pointer(ptr)))
	return copyCString(ptr)
}
