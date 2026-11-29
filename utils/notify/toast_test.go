package notify

import "testing"

func TestEmitToastSkipsInAppSilent(t *testing.T) {
	var calls int
	SetToastHook(func(NotifyContent, ToastLevel) { calls++ })
	t.Cleanup(func() { SetToastHook(nil) })

	emitToast(NotifyContent{Title: "visible"}, ToastInfo)
	emitToast(NotifyContent{Title: "silent", SkipInApp: true}, ToastInfo)

	if calls != 1 {
		t.Fatalf("toast hook calls = %d, want 1 (SkipInApp must be silent)", calls)
	}
}
