//go:build !linux || !(amd64 || arm64 || loong64 || ppc64le || riscv64)

package libmpv

// Probe reports that purego libmpv is unavailable on unsupported platforms.
func Probe() ProbeResult {
	return ProbeResult{
		Ready: false,
		Err:   ErrUnsupported,
	}
}

// Available reports whether purego libmpv is usable on this platform.
func Available() bool {
	return false
}

// NewInstance returns ErrUnsupported on unsupported platforms.
func NewInstance(_ int) (Instance, error) {
	return nil, ErrUnsupported
}
