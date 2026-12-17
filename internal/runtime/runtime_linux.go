//go:build linux

package runtime

import (
	goruntime "runtime"

	"github.com/go-musicfox/go-musicfox/utils/errorx"
)

// init locks the main goroutine to the OS main thread in the app child
// process.  WebKitGTK 2.54 requires WebKit to be initialized from that
// thread, and main() hands it to the GTK login service.  The wrapper process
// must stay unlocked.
func init() {
	if errorx.IsChildProcess() {
		goruntime.LockOSThread()
	}
}
