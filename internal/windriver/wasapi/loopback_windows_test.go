//go:build windows

package wasapi

import (
	"testing"
	"unsafe"
)

func TestCOMStructLayouts(t *testing.T) {
	if got := unsafe.Sizeof(audioClientActivationParams{}); got != 12 {
		t.Fatalf("sizeof(audioClientActivationParams) = %d, want 12", got)
	}
	if got := unsafe.Sizeof(waveFormatExtensible{}); got != 40 {
		t.Fatalf("sizeof(waveFormatExtensible) = %d, want 40", got)
	}
	if unsafe.Sizeof(uintptr(0)) == 8 {
		if got := unsafe.Sizeof(propVariantBlob{}); got != 24 {
			t.Fatalf("sizeof(propVariantBlob) on 64-bit = %d, want 24", got)
		}
		if off := unsafe.Offsetof(propVariantBlob{}.blob); off != 8 {
			t.Fatalf("offsetof(propVariantBlob.blob) = %d, want 8", off)
		}
		if off := unsafe.Offsetof(propBlob{}.pBlobData); off != 8 {
			t.Fatalf("offsetof(propBlob.pBlobData) on 64-bit = %d, want 8", off)
		}
	}
}

func TestStereoFloat32Format(t *testing.T) {
	wf := stereoFloat32Format(48000)
	if wf.wFormatTag != waveFormatTagExtensible {
		t.Fatalf("wFormatTag = 0x%x, want 0x%x", wf.wFormatTag, waveFormatTagExtensible)
	}
	if wf.nChannels != 2 || wf.wBitsPerSample != 32 || wf.nBlockAlign != 8 {
		t.Fatalf("unexpected channels/bits/align: %+v", wf)
	}
	if wf.nAvgBytesPerSec != 48000*8 {
		t.Fatalf("nAvgBytesPerSec = %d, want %d", wf.nAvgBytesPerSec, 48000*8)
	}
	if wf.cbSize != 22 || wf.validBits != 32 || wf.subFormat != ksDataFormatSubtypeIEEEFloat {
		t.Fatalf("unexpected extensible header: %+v", wf)
	}
}
