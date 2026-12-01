package version

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/go-musicfox/go-musicfox/internal/types"
)

func TestCompareVersion(t *testing.T) {
	tests := []struct {
		name  string
		v1    string
		v2    string
		equal bool
		want  bool
	}{
		{name: "patch numbers", v1: "v5.2.10", v2: "v5.2.9", want: true},
		{name: "minor numbers", v1: "v5.10.0", v2: "v5.9.9", want: true},
		{name: "major numbers", v1: "v10.0.0", v2: "v9.9.9", want: true},
		{name: "older release", v1: "v5.2.1", v2: "v5.2.2"},
		{name: "same release", v1: "v5.2.1", v2: "v5.2.1"},
		{name: "equal normalized release", v1: "v5.2.1", v2: "5.2.1", equal: true, want: true},
		{name: "build metadata", v1: "v5.2.1+build.2", v2: "v5.2.1+build.1", equal: true, want: true},
		{name: "release after prerelease", v1: "v5.2.1", v2: "v5.2.1-nightly.20261201.91f7f34", want: true},
		{name: "prerelease before release", v1: "v5.2.1-nightly.20261201.91f7f34", v2: "v5.2.1"},
		{name: "new nightly changelog", v1: "v5.2.1-nightly.20261202.abc1234", v2: "v5.2.1-nightly.20261201.91f7f34", want: true},
		{name: "same nightly storage version", v1: "v5.2.1-nightly.20261201.91f7f34", v2: "v5.2.1-nightly.20261201.91f7f34", equal: true, want: true},
		{name: "older nightly storage version", v1: "v5.2.1-nightly.20261201.91f7f34", v2: "v5.2.1-nightly.20261202.abc1234", equal: true},
		{name: "legacy nightly ordering", v1: "v5.2.1-nightly.20261202030558.abc1234", v2: "v5.2.1-nightly.20261201030558.46565978335.1.91f7f34d", want: true},
		{name: "prerelease numeric identifiers", v1: "v5.2.2-rc.10", v2: "v5.2.2-rc.9", want: true},
		{name: "prerelease numeric before text", v1: "v5.2.2-rc.1", v2: "v5.2.2-rc.beta"},
		{name: "prerelease text after numeric", v1: "v5.2.2-rc.beta", v2: "v5.2.2-rc.1", want: true},
		{name: "prerelease identifier prefix", v1: "v5.2.2-rc.1", v2: "v5.2.2-rc", want: true},
		{name: "dev retains priority", v1: "v5.2.1-dev", v2: "v5.3.0", want: true},
		{name: "release does not replace dev", v1: "v5.3.0", v2: "v5.2.1-dev"},
		{name: "empty previous version", v1: "v5.2.1", want: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := CompareVersion(tt.v1, tt.v2, tt.equal); got != tt.want {
				t.Errorf("CompareVersion(%q, %q, %v) = %v, want %v", tt.v1, tt.v2, tt.equal, got, tt.want)
			}
		})
	}
}

func TestCheckUpdate(t *testing.T) {
	oldClient, oldVersion := http.DefaultClient, types.AppVersion
	t.Cleanup(func() {
		http.DefaultClient = oldClient
		types.AppVersion = oldVersion
	})

	tests := []struct {
		name    string
		current string
		latest  string
		want    bool
	}{
		{name: "nightly does not downgrade to base", current: "v5.2.1-nightly.20261201.91f7f34", latest: "v5.2.1"},
		{name: "nightly sees next stable patch", current: "v5.2.1-nightly.20261201.91f7f34", latest: "v5.2.2", want: true},
		{name: "nightly sees next stable minor", current: "v5.9.0-nightly.20261201.91f7f34", latest: "v5.10.0", want: true},
		{name: "nightly ahead of stable", current: "v5.2.2-nightly.20261201.91f7f34", latest: "v5.2.1"},
		{name: "stable sees next stable patch", current: "v5.2.9", latest: "v5.2.10", want: true},
		{name: "stable already current", current: "v5.2.1", latest: "v5.2.1"},
		{name: "dev does not offer stable", current: "v5.2.1-dev", latest: "v5.3.0"},
		{name: "nightly dev does not offer stable", current: "v5.2.1-nightly.20261201.91f7f34-dev", latest: "v5.3.0"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			types.AppVersion = tt.current
			http.DefaultClient = &http.Client{Transport: updateRoundTripper(func(req *http.Request) (*http.Response, error) {
				if req.URL.String() != types.AppCheckUpdateUrl {
					t.Fatalf("update URL = %q, want %q", req.URL, types.AppCheckUpdateUrl)
				}
				return &http.Response{
					StatusCode: http.StatusOK,
					Body:       io.NopCloser(strings.NewReader(`{"tag_name":"` + tt.latest + `"}`)),
					Header:     make(http.Header),
				}, nil
			})}
			hasUpdate, tag := CheckUpdate()
			if hasUpdate != tt.want || tag != tt.latest {
				t.Fatalf("CheckUpdate() = (%v, %q), want (%v, %q)", hasUpdate, tag, tt.want, tt.latest)
			}
		})
	}
}

type updateRoundTripper func(*http.Request) (*http.Response, error)

func (f updateRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}
