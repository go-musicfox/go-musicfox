//go:build !linux || !(amd64 || arm64 || loong64 || ppc64le || riscv64)

package gstreamer

// Probe reports that GStreamer is unavailable on unsupported platforms.
func Probe() ProbeResult {
	return ProbeResult{
		Ready: false,
		Err:   ErrUnsupported,
	}
}

// Available reports whether GStreamer is usable on the current platform.
func Available() bool {
	return false
}

// NewPipeline returns ErrUnsupported on unsupported platforms.
func NewPipeline(_ PipelineOptions) (Pipeline, error) {
	return nil, ErrUnsupported
}
