package player

import (
	"errors"
	"testing"
	"time"

	"github.com/go-musicfox/go-musicfox/internal/configs"
	"github.com/go-musicfox/go-musicfox/internal/linuxdriver/gstreamer"
	"github.com/go-musicfox/go-musicfox/internal/track"
	"github.com/go-musicfox/go-musicfox/internal/types"
)

type stubFactoryPlayer struct{ name string }

func (*stubFactoryPlayer) Play(URLMusic)                  {}
func (*stubFactoryPlayer) CurMusic() URLMusic             { return URLMusic{} }
func (*stubFactoryPlayer) Pause()                         {}
func (*stubFactoryPlayer) Resume()                        {}
func (*stubFactoryPlayer) Stop()                          {}
func (*stubFactoryPlayer) Toggle()                        {}
func (*stubFactoryPlayer) Seek(time.Duration)             {}
func (*stubFactoryPlayer) PassedTime() time.Duration      { return 0 }
func (*stubFactoryPlayer) PlayedTime() time.Duration      { return 0 }
func (*stubFactoryPlayer) TimeChan() <-chan time.Duration { return nil }
func (*stubFactoryPlayer) State() types.State             { return types.Stopped }
func (*stubFactoryPlayer) StateChan() <-chan types.State  { return nil }
func (*stubFactoryPlayer) Volume() int                    { return 50 }
func (*stubFactoryPlayer) SetVolume(int)                  {}
func (*stubFactoryPlayer) UpVolume()                      {}
func (*stubFactoryPlayer) DownVolume()                    {}
func (*stubFactoryPlayer) Close()                         {}

func preserveEngineSeams(t *testing.T) {
	t.Helper()
	origCfg := configs.AppConfig
	origProbe := gstProbe
	origGst := newGstPlayerForConfig
	origBeep := newBeepPlayerForFactory
	origOsx := newOsxPlayerForFactory
	origWin := newWinMediaForFactory
	t.Cleanup(func() {
		configs.AppConfig = origCfg
		gstProbe = origProbe
		newGstPlayerForConfig = origGst
		newBeepPlayerForFactory = origBeep
		newOsxPlayerForFactory = origOsx
		newWinMediaForFactory = origWin
	})
}

func TestNewPlayerFromConfigExplicitGstreamerFallsBackAndWritesBackEngine(t *testing.T) {
	preserveEngineSeams(t)

	cfg := &configs.Config{}
	cfg.Player.Engine = types.GstPlayer
	configs.AppConfig = cfg

	beep := &stubFactoryPlayer{name: "beep"}
	newBeepPlayerForFactory = func() Player { return beep }
	newGstPlayerForConfig = func(*configs.Config) (Player, error) {
		return nil, errors.New("missing gstreamer plugins")
	}

	got := NewPlayerFromConfig(nil)
	if got != beep {
		t.Fatalf("NewPlayerFromConfig() = %v, want beep fallback", got)
	}
	if cfg.Player.Engine != types.BeepPlayer {
		t.Fatalf("cfg.Player.Engine = %q after fallback, want %q", cfg.Player.Engine, types.BeepPlayer)
	}
}

func TestNewAutoPlayerForOSResolutionAndEngineWriteBack(t *testing.T) {
	preserveEngineSeams(t)

	beep := &stubFactoryPlayer{name: "beep"}
	osx := &stubFactoryPlayer{name: "osx"}
	win := &stubFactoryPlayer{name: "win"}
	gst := &stubFactoryPlayer{name: "gst"}
	newBeepPlayerForFactory = func() Player { return beep }
	newOsxPlayerForFactory = func(*track.Manager) Player { return osx }
	newWinMediaForFactory = func() Player { return win }

	tests := []struct {
		name      string
		goos      string
		probe     gstreamer.ProbeResult
		gstErr    error
		want      Player
		wantEng   string
		gstCalled *bool
	}{
		{
			name:    "linux probe unavailable falls back to beep",
			goos:    "linux",
			probe:   gstreamer.ProbeResult{Ready: false},
			want:    beep,
			wantEng: types.BeepPlayer,
		},
		{
			name:    "linux gstreamer init failure falls back to beep",
			goos:    "linux",
			probe:   gstreamer.ProbeResult{Ready: true},
			gstErr:  errors.New("pipeline init failed"),
			want:    beep,
			wantEng: types.BeepPlayer,
		},
		{
			name:    "linux gstreamer ready selects gstreamer",
			goos:    "linux",
			probe:   gstreamer.ProbeResult{Ready: true},
			want:    gst,
			wantEng: types.GstPlayer,
		},
		{
			name:    "darwin selects osx",
			goos:    "darwin",
			want:    osx,
			wantEng: types.OsxPlayer,
		},
		{
			name:    "windows selects win_media",
			goos:    "windows",
			want:    win,
			wantEng: types.WinMediaPlayer,
		},
		{
			name:    "other os falls back to beep",
			goos:    "freebsd",
			want:    beep,
			wantEng: types.BeepPlayer,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			gstCalled := false
			gstProbe = func() gstreamer.ProbeResult { return tc.probe }
			newGstPlayerForConfig = func(*configs.Config) (Player, error) {
				gstCalled = true
				if tc.gstErr != nil {
					return nil, tc.gstErr
				}
				return gst, nil
			}

			cfg := &configs.Config{}
			cfg.Player.Engine = "auto"
			got := newAutoPlayerForOS(tc.goos, cfg, nil)
			if got != tc.want {
				t.Fatalf("newAutoPlayerForOS(%q) = %v, want %v", tc.goos, got, tc.want)
			}
			if cfg.Player.Engine != tc.wantEng {
				t.Fatalf("cfg.Player.Engine = %q, want %q", cfg.Player.Engine, tc.wantEng)
			}
			if tc.goos != "linux" && gstCalled {
				t.Fatal("gstreamer constructor called on non-linux OS")
			}
			if tc.goos == "linux" && tc.probe.Ready && !gstCalled {
				t.Fatal("gstreamer constructor not called when probe reported ready")
			}
			if tc.goos == "linux" && !tc.probe.Ready && gstCalled {
				t.Fatal("gstreamer constructor called when probe reported unavailable")
			}
		})
	}
}
