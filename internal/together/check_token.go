package together

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptrace"
	"regexp"
	"sync/atomic"
	"time"
)

const multiCheckTokenURL = "https://ac.dun.163yun.com/v3/b?pn=YD00000558929251"

var (
	ErrCheckToken          = errors.New("获取校验令牌失败，请稍后重试")
	multiCheckTokenPattern = regexp.MustCompile(`null\(\[(\d+),\d+,"([^"]+)"\]\)`)
)

// Retry only the read-only token GET, never a room mutation. Use the match
// transport when present, but never send account cookies to the token host.
func (api multiAPI) token(ctx context.Context) (string, error) {
	if ctx.Err() != nil {
		return "", matchContextError{ctx.Err()}
	}
	if api.checkToken != nil {
		if token := api.checkToken(); token != "" {
			return token, nil
		}
		return "", ErrCheckToken
	}
	client := http.Client{
		Timeout:       5 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	if api.matchHTTP != nil {
		client.Transport = api.matchHTTP.client.Transport
	}
	for attempt := 1; ; attempt++ {
		start := time.Now()
		token, stage, code, err := requestCheckToken(ctx, &client)
		if ctx.Err() != nil {
			return "", matchContextError{ctx.Err()}
		}
		if err == nil {
			return token, nil
		}
		var netErr net.Error
		timedOut := errors.As(err, &netErr) && netErr.Timeout()
		retry := timedOut && attempt == 1
		// Transport errors can include URLs, proxy credentials or response text.
		slog.Warn("together check token", "stage", stage, "code", code, "timeout", timedOut,
			"attempt", attempt, "retry", retry, "elapsed", time.Since(start))
		if !retry {
			return "", ErrCheckToken
		}
	}
}

func requestCheckToken(ctx context.Context, client *http.Client) (token, stage string, code int, err error) {
	// A deadline error alone does not identify which network phase timed out.
	// Trace callbacks may overlap when the transport races multiple addresses.
	var phase atomic.Value
	phase.Store("request")
	trace := &httptrace.ClientTrace{
		DNSStart:          func(httptrace.DNSStartInfo) { phase.Store("dns") },
		ConnectStart:      func(_, _ string) { phase.Store("connect") },
		TLSHandshakeStart: func() { phase.Store("tls") },
		GotConn:           func(httptrace.GotConnInfo) { phase.Store("response") },
	}
	req, err := http.NewRequestWithContext(httptrace.WithClientTrace(ctx, trace), http.MethodGet, multiCheckTokenURL, nil)
	if err != nil {
		return "", "request", 0, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0")
	resp, err := client.Do(req)
	if err != nil {
		var dns *net.DNSError
		var cert *tls.CertificateVerificationError
		switch {
		case errors.As(err, &dns):
			return "", "dns", 0, err
		case errors.As(err, &cert):
			return "", "tls", 0, err
		}
		return "", phase.Load().(string), 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", "http", resp.StatusCode, ErrCheckToken
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if err != nil {
		return "", "read", resp.StatusCode, err
	}
	match := multiCheckTokenPattern.FindSubmatch(body)
	if len(match) != 3 || string(match[1]) != "200" {
		return "", "parse", resp.StatusCode, ErrCheckToken
	}
	return string(match[2]), "", resp.StatusCode, nil
}
