package together

import (
	"bytes"
	"compress/zlib"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"testing"
)

type matchTransport func(*http.Request) (*http.Response, error)

func (f matchTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestMatchHTTPPinsLoginAndScopesCookies(t *testing.T) {
	jar, _ := cookiejar.New(nil)
	origin, _ := url.Parse(matchOrigin)
	jar.SetCookies(origin, []*http.Cookie{{Name: "MUSIC_U", Value: "original"}})
	api := multiAPI{matchHTTP: newMatchHTTP(jar)}
	jar.SetCookies(origin, []*http.Cookie{{Name: "MUSIC_U", Value: "new-login"}})
	api.matchHTTP.client.Transport = matchTransport(func(req *http.Request) (*http.Response, error) {
		if req.URL.String() == multiCheckTokenURL {
			if req.Method != http.MethodGet || req.Header.Get("Cookie") != "" {
				t.Fatal("login cookie leaked to checkToken host")
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`null([200,1,"fixture"])`))}, nil
		}
		login, err := req.Cookie("MUSIC_U")
		if req.Method != http.MethodPost || req.URL.Scheme != "https" || req.URL.Host != "music.163.com" || err != nil || login.Value != "original" {
			t.Fatal("request sent outside original music session")
		}
		if err := req.ParseForm(); err != nil || req.PostForm.Get("params") == "" {
			t.Fatalf("invalid form: %v", err)
		}
		var data string
		switch req.URL.Path {
		case "/weapi/listen/together/status/get":
			if req.PostForm.Get("encSecKey") == "" {
				t.Fatal("missing weapi key")
			}
			data = `{"inRoom":false}`
		case "/eapi/listen/together/multi/match/status/get":
			data = `{}`
		case "/eapi/listen/together/multi/match/exit":
			data = `{"success":true}`
		default:
			t.Fatalf("unexpected request to %s", req.URL)
		}
		var body bytes.Buffer
		z := zlib.NewWriter(&body)
		_, _ = io.WriteString(z, `{"code":200,"data":`+data+`}`)
		if err := z.Close(); err != nil {
			t.Fatal(err)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(&body)}, nil
	})
	if err := api.matchPreflight(t.Context()); err != nil {
		t.Fatal(err)
	}
	if token, err := api.matchToken(t.Context()); err != nil || token != "fixture" {
		t.Fatalf("check token: %v", err)
	}
	if err := api.exitMatch("matched"); err != nil {
		t.Fatal(err)
	}
}

func TestMatchHTTPRejectsRedirectAndPropagatesCancellation(t *testing.T) {
	jar, _ := cookiejar.New(nil)
	origin, _ := url.Parse(matchOrigin)
	api := multiAPI{matchHTTP: newMatchHTTP(jar)}
	api.matchHTTP.client.Transport = matchTransport(func(*http.Request) (*http.Response, error) {
		t.Fatal("sent a request without a login")
		return nil, nil
	})
	if _, _, err := api.runMatch(t.Context(), 7, KindMulti); !errors.Is(err, ErrMatchLogin) {
		t.Fatalf("missing login: %v", err)
	}
	jar.SetCookies(origin, []*http.Cookie{{Name: "MUSIC_U", Value: "fixture"}})
	api.matchHTTP = newMatchHTTP(jar)
	api.matchHTTP.client.Transport = matchTransport(func(req *http.Request) (*http.Response, error) {
		if req.URL.Host != "music.163.com" {
			t.Fatal("followed redirect with authenticated form")
		}
		return &http.Response{StatusCode: 307, Header: http.Header{"Location": {"https://example.org/"}}, Body: http.NoBody}, nil
	})
	if err := api.matchPreflight(t.Context()); err == nil {
		t.Fatal("accepted redirected preflight")
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	api.matchHTTP.client.Transport = matchTransport(func(req *http.Request) (*http.Response, error) {
		cancel()
		if !errors.Is(req.Context().Err(), context.Canceled) {
			t.Fatal("HTTP request not bound to match context")
		}
		return nil, req.Context().Err()
	})
	if err := api.matchPreflight(ctx); !errors.Is(err, context.Canceled) || strings.Contains(err.Error(), "https") {
		t.Fatalf("cancellation: %v", err)
	}
}
