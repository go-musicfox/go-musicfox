package app

import "testing"

func TestAddResizeParamForPicUrlPreservesQuery(t *testing.T) {
	if got, want := AddResizeParamForPicUrl("https://x/cover.jpg?token=1", 60), "https://x/cover.jpg?token=1&param=60y60"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	if got, want := AddResizeParamForPicUrl("https://x/cover.jpg", 60), "https://x/cover.jpg?param=60y60"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}
