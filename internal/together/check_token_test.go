package together

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptrace"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	_struct "github.com/go-musicfox/go-musicfox/utils/struct"
)

func TestCheckTokenSlowResponseAndRetry(t *testing.T) {
	for _, test := range []struct {
		name             string
		timeouts, writes int
		wantElapsed      time.Duration
	}{
		{"slow success", 0, 1, 3 * time.Second},
		{"one retry", 1, 1, 8 * time.Second},
		{"both time out", 2, 0, 10 * time.Second},
	} {
		t.Run(test.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				m, _ := roomOperationManager()
				m.multi.checkToken = nil
				m.multi.matchHTTP = newMatchHTTP(nil)
				attempts, writes := 0, 0
				m.multi.matchHTTP.client.Transport = matchTransport(func(r *http.Request) (*http.Response, error) {
					attempts++
					if attempts <= test.timeouts {
						<-r.Context().Done()
						return nil, r.Context().Err()
					}
					time.Sleep(3 * time.Second)
					return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`null([200,0,"fresh"])`))}, nil
				})
				m.multi.request = func(path string, params map[string]string) (float64, []byte) {
					if strings.HasSuffix(path, "/status/get") {
						return 200, roomOperationStatus("room", 12, "101")
					}
					writes++
					if params["checkToken"] != "fresh" {
						t.Fatal("submitted without a valid token")
					}
					return 200, []byte(`{"code":200,"data":{"failedCode":0}}`)
				}
				start := time.Now()
				message, code := m.RequestSkip()
				if elapsed := time.Since(start); elapsed != test.wantElapsed || writes != test.writes || attempts != test.timeouts+test.writes {
					t.Fatalf("elapsed=%v attempts=%d writes=%d", elapsed, attempts, writes)
				}
				if test.writes == 0 {
					if code != CheckTokenUnavailable || message != "获取校验令牌失败，请稍后重试" {
						t.Fatalf("timeout: %q %v", message, code)
					}
				} else if code != _struct.Success {
					t.Fatalf("skip failed: %q %v", message, code)
				}
			})
		})
	}
}

func TestCheckTokenCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	api := multiAPI{matchHTTP: newMatchHTTP(nil)}
	calls := 0
	api.matchHTTP.client.Transport = matchTransport(func(*http.Request) (*http.Response, error) {
		calls++
		cancel()
		return nil, context.DeadlineExceeded
	})
	if _, err := api.token(ctx); !errors.Is(err, context.Canceled) || calls != 1 {
		t.Fatalf("canceled token fetch: %v, attempts=%d", err, calls)
	}
}

func TestCheckTokenFailureDiagnostics(t *testing.T) {
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	for _, stage := range []string{"dns", "connect", "tls", "http", "parse"} {
		t.Run(stage, func(t *testing.T) {
			logs.Reset()
			api := multiAPI{matchHTTP: newMatchHTTP(nil)}
			calls := 0
			api.matchHTTP.client.Transport = matchTransport(func(req *http.Request) (*http.Response, error) {
				calls++
				trace := httptrace.ContextClientTrace(req.Context())
				switch stage {
				case "dns":
					return nil, &net.DNSError{Err: "private-host", IsNotFound: true}
				case "connect":
					trace.ConnectStart("tcp", "private-address")
				case "tls":
					trace.TLSHandshakeStart()
				case "http":
					return &http.Response{StatusCode: 503, Body: http.NoBody}, nil
				case "parse":
					return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("private-body"))}, nil
				}
				return nil, errors.New("private-transport")
			})
			if _, err := api.token(t.Context()); !errors.Is(err, ErrCheckToken) || calls != 1 {
				t.Fatalf("non-timeout failure: %v, attempts=%d", err, calls)
			}
			if !strings.Contains(logs.String(), "stage="+stage) || strings.Contains(logs.String(), "private-") {
				t.Fatal("missing failure stage or exposed private information")
			}
		})
	}
}

func TestCheckTokenFailureStopsQueueActions(t *testing.T) {
	m, _ := roomOperationManager()
	m.multi.checkToken = func() string { return "" }
	m.multi.request = func(string, map[string]string) (float64, []byte) {
		t.Fatal("room request sent without a token")
		return 0, nil
	}
	for name, action := range map[string]func() (string, _struct.ResCode){
		"recommend": func() (string, _struct.ResCode) { return m.RecommendSong(34) },
		"upvote":    func() (string, _struct.ResCode) { return m.UpvoteSong(34, "102") },
		"remove":    func() (string, _struct.ResCode) { return m.RemoveRecommendedSong(34, "102") },
	} {
		if msg, code := action(); code != CheckTokenUnavailable || msg != ErrCheckToken.Error() {
			t.Errorf("%s: %q %v", name, msg, code)
		}
	}
}
