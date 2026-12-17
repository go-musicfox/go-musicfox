package together

import (
	"bufio"
	"compress/zlib"
	"context"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/go-musicfox/netease-music/util"
)

const matchOrigin = "https://music.163.com"

var matchURL, _ = url.Parse(matchOrigin)

// The SDK request helper uses the current global account and logs credentials
// on failures. Pin one private cookie jar for both the attempt and its cleanup.
type matchHTTP struct{ client http.Client }

func newMatchAPI() multiAPI {
	return multiAPI{matchHTTP: newMatchHTTP(util.GetGlobalCookieJar())}
}

func newMatchHTTP(source http.CookieJar) *matchHTTP {
	jar, _ := cookiejar.New(nil)
	if source != nil {
		jar.SetCookies(matchURL, source.Cookies(matchURL))
	}
	cookies := jar.Cookies(matchURL)
	if util.CookieValueByName(cookies, "MUSIC_U", "") != "" {
		device := util.CookieValueByName(cookies, "deviceId", util.CookieValueByName(cookies, "sDeviceId", ""))
		if device == "" {
			device = util.GenerateSDeviceId()
		}
		os := util.CookieValueByName(cookies, "os", "ios")
		version := util.CookieValueByName(cookies, "appver", util.Ternary(os != "pc", "9.0.65", ""))
		jar.SetCookies(matchURL, []*http.Cookie{
			{Name: "os", Value: os}, {Name: "appver", Value: version}, {Name: "deviceId", Value: device},
			{Name: "__remember_me", Value: "true"},
			{Name: "_ntes_nuid", Value: hex.EncodeToString([]byte(util.RandStringRunes(16)))},
		})
	}
	return &matchHTTP{client: http.Client{
		Jar:           jar,
		Transport:     http.DefaultTransport,
		Timeout:       10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

func (h *matchHTTP) request(ctx context.Context, path string, params map[string]string) (int, []byte, error) {
	if h == nil {
		return 0, nil, ErrMatchLogin
	}
	cookies := h.client.Jar.Cookies(matchURL)
	value := func(key, fallback string) string { return util.CookieValueByName(cookies, key, fallback) }
	login := value("MUSIC_U", "")
	if login == "" {
		return 0, nil, ErrMatchLogin
	}
	os := value("os", "")
	version := value("appver", "")
	csrf := value("__csrf", "")
	var encoded map[string]string
	var header map[string]string
	var target string
	if path == matchDoublePath || path == "/api/nuser/account/get" {
		target = matchOrigin + "/weapi/" + strings.TrimPrefix(path, "/api/")
		encoded = util.Weapi(map[string]string{"csrf_token": csrf})
	} else {
		target = matchOrigin + "/eapi/" + strings.TrimPrefix(path, "/api/")
		header = map[string]string{
			"os":          os,
			"appver":      version,
			"__csrf":      csrf,
			"MUSIC_U":     login,
			"osver":       value("osver", "17.4.1"),
			"deviceId":    value("deviceId", ""),
			"versioncode": value("versioncode", "140"),
			"mobilename":  value("mobilename", ""),
			"buildver":    value("buildver", strconv.FormatInt(time.Now().Unix(), 10)),
			"resolution":  value("resolution", "1920x1080"),
			"channel":     value("channel", ""),
			"requestId":   strconv.FormatInt(time.Now().UnixMicro(), 10),
		}
		if a := value("MUSIC_A", ""); a != "" {
			header["MUSIC_A"] = a
		}
		capHint := len(params)
		maxInt := int(^uint(0) >> 1)
		if capHint < 0 || capHint >= maxInt {
			return 0, nil, errMatchResponse
		}
		data := make(map[string]any, capHint+1)
		for key, v := range params {
			data[key] = v
		}
		data["header"] = header
		encoded = util.Eapi(path, data)
	}
	form := make(url.Values, len(encoded))
	for key, v := range encoded {
		form.Set(key, v)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, strings.NewReader(form.Encode()))
	if err != nil {
		return 0, nil, errMatchResponse
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/124.0.0.0 Safari/537.36 Edg/124.0.0.0")
	// EAPI mirrors its encrypted header in music.163.com cookies.
	for key, v := range header {
		if value(key, "") != v {
			req.AddCookie(&http.Cookie{Name: key, Value: v})
		}
	}
	req.Header.Set("Referer", matchOrigin)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("os", os)
	req.Header.Set("appver", version)
	return h.do(req)
}

func (h *matchHTTP) do(req *http.Request) (int, []byte, error) {
	const networkError = "无法连接网易云，请检查网络后重试"
	resp, err := h.client.Do(req)
	if err != nil {
		return 0, nil, matchConnectionError(req.Context(), err, networkError)
	}
	defer resp.Body.Close()
	reader := bufio.NewReader(resp.Body)
	var body io.Reader = reader
	// Some eapi responses carry a zlib stream without a Content-Encoding.
	if prefix, _ := reader.Peek(1); len(prefix) > 0 && prefix[0] == 0x78 {
		z, err := zlib.NewReader(reader)
		if err != nil {
			return 0, nil, errMatchResponse
		}
		defer z.Close()
		body = z
	}
	const limit = 2 << 20
	data, err := io.ReadAll(io.LimitReader(body, limit+1))
	if err != nil {
		return 0, nil, matchConnectionError(req.Context(), err, networkError)
	}
	if len(data) > limit {
		return 0, nil, errMatchResponse
	}
	return resp.StatusCode, data, nil
}

func (api multiAPI) matchToken(ctx context.Context) (string, error) {
	if ctx.Err() != nil {
		return "", matchContextError{ctx.Err()}
	}
	if api.checkToken != nil {
		if token := api.checkToken(); token != "" {
			return token, nil
		}
	} else if api.matchHTTP != nil {
		ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, multiCheckTokenURL, nil)
		req.Header.Set("User-Agent", "Mozilla/5.0")
		code, body, err := api.matchHTTP.do(req)
		if err != nil {
			return "", err
		}
		if match := multiCheckTokenPattern.FindSubmatch(body); code == 200 && len(match) == 3 && string(match[1]) == "200" {
			return string(match[2]), nil
		}
	}
	return "", errors.New("无法获取网易云匹配凭证，请稍后重试")
}
