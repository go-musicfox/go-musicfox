package libmpv

import (
	"runtime"
	"strings"
	"testing"
)

func TestProbeResultSummary(t *testing.T) {
	ok := ProbeResult{Ready: true, Library: "libmpv.so.2"}
	if got := ok.Summary(); !strings.Contains(got, "libmpv.so.2") {
		t.Fatalf("Summary() = %q, want library name", got)
	}

	fail := ProbeResult{Ready: false, Err: ErrUnavailable}
	if got := fail.Summary(); !strings.Contains(got, "unavailable") {
		t.Fatalf("Summary() = %q, want unavailable message", got)
	}
}

func TestUnsupportedPlatformStubReportsUnavailable(t *testing.T) {
	if runtime.GOOS == "linux" && (runtime.GOARCH == "amd64" || runtime.GOARCH == "arm64" || runtime.GOARCH == "loong64" || runtime.GOARCH == "ppc64le" || runtime.GOARCH == "riscv64") {
		t.Skip("64-bit Linux runtime uses real libmpv probe")
	}
	if Available() {
		t.Fatal("Available() = true on unsupported platform")
	}
	if _, err := NewInstance(50); err == nil {
		t.Fatal("NewInstance() succeeded on unsupported platform, want ErrUnsupported")
	}
}
