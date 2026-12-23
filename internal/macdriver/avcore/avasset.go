//go:build darwin

package avcore

import (
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"

	"github.com/go-musicfox/go-musicfox/internal/macdriver/core"
)

func init() {
	importFramework()
	class_AVAsset = objc.GetClass("AVAsset")
	class_AVURLAsset = objc.GetClass("AVURLAsset")
}

var (
	class_AVAsset    objc.Class
	class_AVURLAsset objc.Class

	avMediaTypeAudio = sync.OnceValue(func() core.NSString {
		return avFoundationString("AVMediaTypeAudio")
	})
	preciseTimingKey = sync.OnceValue(func() core.NSString {
		return avFoundationString("AVURLAssetPreferPreciseDurationAndTimingKey")
	})
)

var (
	sel_URL                 = objc.RegisterName("URL")
	sel_URLAssetWithOptions = objc.RegisterName("URLAssetWithURL:options:")
	sel_tracksWithMediaType = objc.RegisterName("tracksWithMediaType:")
)

type AVAsset struct {
	core.NSObject
}

func AVURLAssetWithPreciseTiming(url core.NSURL) (asset AVAsset) {
	options := core.NSMutableDictionary_initWithCapacity(1)
	defer options.Release()
	options.SetValueForKey(preciseTimingKey(), core.NSNumber_numberWithBool(true).NSObject)
	asset.SetObjcID(objc.ID(class_AVURLAsset).Send(sel_URLAssetWithOptions, url.ID, options.ID))
	return asset
}

func (i AVAsset) URL() (url core.NSURL) {
	url.SetObjcID(i.Send(sel_URL))
	return
}

func (i AVAsset) AudioTracks() []AVAssetTrack {
	if i.ID == 0 {
		return nil
	}
	tracksID := i.Send(sel_tracksWithMediaType, avMediaTypeAudio().ID)
	tracks := core.NSArray{NSObject: core.NSObject{ID: tracksID}}
	count := tracks.Count()
	if count == 0 {
		return nil
	}
	audioTracks := make([]AVAssetTrack, 0, count)
	for index := uint(0); index < count; index++ {
		audioTracks = append(audioTracks, AVAssetTrack{NSObject: tracks.ObjectAtIndex(index)})
	}
	return audioTracks
}

func avFoundationString(name string) (value core.NSString) {
	symbol, err := purego.Dlsym(avFoundationLib, name)
	if err != nil {
		panic(err)
	}
	value.SetObjcID(*(*objc.ID)(unsafe.Pointer(symbol)))
	return value
}
