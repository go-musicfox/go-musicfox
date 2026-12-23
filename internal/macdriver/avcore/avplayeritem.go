//go:build darwin

package avcore

import (
	"unsafe"

	"github.com/ebitengine/purego/objc"

	"github.com/go-musicfox/go-musicfox/internal/macdriver/core"
)

func init() {
	importFramework()
	class_AVPlayerItem = objc.GetClass("AVPlayerItem")
}

var (
	class_AVPlayerItem objc.Class
)

var (
	sel_playerItemWithURL   = objc.RegisterName("playerItemWithURL:")
	sel_playerItemWithAsset = objc.RegisterName("playerItemWithAsset:")
	sel_asset               = objc.RegisterName("asset")
	sel_duration            = objc.RegisterName("duration")
	sel_setAudioMix         = objc.RegisterName("setAudioMix:")
	sel_status              = objc.RegisterName("status")
	sel_error               = objc.RegisterName("error")
	sel_code                = objc.RegisterName("code")
	sel_domain              = objc.RegisterName("domain")
)

type AVPlayerItem struct {
	core.NSObject
}

func AVPlayerItem_playerItemWithURL(url core.NSURL) (item AVPlayerItem) {
	item.SetObjcID(objc.ID(class_AVPlayerItem).Send(sel_playerItemWithURL, url.ID))
	return item
}

// Estimated seeks can report the target time while decoding a different frame.
func AVPlayerItemWithPreciseTiming(url core.NSURL) (item AVPlayerItem) {
	asset := AVURLAssetWithPreciseTiming(url)
	item.SetObjcID(objc.ID(class_AVPlayerItem).Send(sel_playerItemWithAsset, asset.ID))
	return item
}

// AttachAudioTap configures an AVAudioMix for the first audio track and
// transfers the tap's creation reference to the audio mix.
func (i AVPlayerItem) AttachAudioTap(tap *AudioTap) bool {
	if i.ID == 0 || tap == nil {
		return false
	}
	tracks := i.Asset().AudioTracks()
	if len(tracks) == 0 {
		return false
	}
	parameters := AVMutableAudioMixInputParameters_audioMixInputParametersWithTrack(tracks[0])
	if parameters.ID == 0 {
		return false
	}
	parameters.SetAudioTapProcessor(tap)
	mix := AVMutableAudioMix_audioMix()
	if mix.ID == 0 {
		return false
	}
	mix.SetInputParameters(core.NSArray_arrayWithObject(parameters.NSObject))
	i.Send(sel_setAudioMix, mix.ID)
	tap.Close()
	return true
}

func (i AVPlayerItem) Failed() bool {
	const failed = 2 // AVPlayerItemStatusFailed
	return i.Send(sel_status) == failed
}

func (i AVPlayerItem) ErrorInfo() (string, int) {
	err := i.Send(sel_error)
	if err == 0 {
		return "", 0
	}
	var domain core.NSString
	domain.SetObjcID(err.Send(sel_domain))
	return domain.String(), int(err.Send(sel_code))
}

func (i AVPlayerItem) Asset() (asset AVAsset) {
	asset.SetObjcID(i.Send(sel_asset))
	return
}

func (i AVPlayerItem) Duration() (time CMTime) {
	sig := core.NSMethodSignature_instanceMethodSignatureForSelector(objc.ID(class_AVPlayerItem), sel_duration)
	inv := core.NSInvocation_invocationWithMethodSignature(sig)
	inv.SetSelector(sel_duration)
	inv.InvokeWithTarget(i.ID)
	inv.GetReturnValue(unsafe.Pointer(&time))
	return
}
