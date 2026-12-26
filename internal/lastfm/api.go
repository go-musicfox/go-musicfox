package lastfm

import (
	"crypto/md5"
	"encoding/hex"
	"encoding/xml"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"sort"
	"strings"

	"github.com/pkg/errors"
	lastfmgo "github.com/shkh/lastfm-go"
	"github.com/skratchdot/open-golang/open"

	"github.com/go-musicfox/go-musicfox/internal/configs"
	"github.com/go-musicfox/go-musicfox/internal/storage"
	"github.com/go-musicfox/go-musicfox/internal/types"
	"github.com/go-musicfox/go-musicfox/utils/slogx"
)

type AuthInvalid struct {
	error
}

var (
	available     = true
	lastfmApiBase = "https://ws.audioscrobbler.com/2.0/"
)

// IsAvailable lastfm 功能可用性
func IsAvailable() bool {
	return available
}

type Client struct {
	api        *lastfmgo.Api
	user       *storage.LastfmUser
	Tracker    *Tracker
	needAuth   bool
	apiAccount *storage.LastfmApiAccount
}

func NewClient() *Client {
	client := &Client{
		user:       &storage.LastfmUser{},
		needAuth:   true,
		apiAccount: &storage.LastfmApiAccount{},
	}
	client.apiAccount.InitFromStorage()
	client.Tracker = NewTracker(client)

	key, secret := client.getAPIKey()
	if IsAvailable() {
		client.api = lastfmgo.New(key, secret)
		client.user.InitFromStorage() // 获取lastfm用户信息
		if client.user.ApiKey == key && client.user.SessionKey != "" {
			client.SetSession(client.user.SessionKey)
			client.needAuth = false
		}
	} else {
		err := errors.New("lastfm 当前不可用，请检查 lastfm key 或 secret")
		_, _ = client.errorHandle(err)
	}
	return client
}

func (c *Client) getAPIKey() (key, secret string) {
	switch {
	case c.apiAccount.Key != "" && c.apiAccount.Secret != "":
		return c.apiAccount.Key, c.apiAccount.Secret
	case configs.AppConfig.Reporter.Lastfm.Key != "" && configs.AppConfig.Reporter.Lastfm.Secret != "":
		return configs.AppConfig.Reporter.Lastfm.Key, configs.AppConfig.Reporter.Lastfm.Secret
	case types.LastfmKey != "" && types.LastfmSecret != "":
		return types.LastfmKey, types.LastfmSecret
	default:
		available = false
		return
	}
}

func (c *Client) errorHandle(e error) (bool, error) {
	if e == nil {
		return false, nil
	}
	var lastfmErr *lastfmgo.LastfmError
	if errors.As(e, &lastfmErr) {
		switch lastfmErr.Code {
		case 9: // invalid session key
			c.needAuth = true
			return true, AuthInvalid{lastfmErr}
		case 11, 16: // server error
			return true, e
		case 10, 26: // API key error
			available = false
			return true, e
		default:
			slog.Error("Lastfm request failed", slogx.Error(lastfmErr))
			return false, e
		}
	}
	var networkErr *url.Error
	if errors.As(e, &networkErr) {
		return true, e
	}
	slog.Error("Lastfm other err", slogx.Error(e))
	return false, e
}

func (c *Client) GetAuthUrlWithToken() (token, url string, err error) {
	if c.api == nil {
		return "", "", errors.New("lastfm key或secret为空")
	}
	token, err = c.api.GetToken()
	if _, err = c.errorHandle(err); err != nil {
		return
	}

	key, _ := c.getAPIKey()
	url = fmt.Sprintf(types.LastfmAuthUrl, key, token)
	return
}

func (c *Client) Login(username, password string) (sessionKey, userName string, err error) {
	sessionKey, userName, err = c.authSession("auth.getmobilesession", map[string]string{
		"username": username,
		"password": password,
	})
	if _, err = c.errorHandle(err); err != nil {
		return
	}
	c.SetSession(sessionKey)
	return
}

func (c *Client) SetSession(session string) {
	if c.api != nil {
		c.needAuth = false
		c.api.SetSession(session)
	}
}

func (c *Client) GetSession(token string) (sessionKey, userName string, err error) {
	sessionKey, userName, err = c.authSession("auth.getsession", map[string]string{
		"token": token,
	})
	if _, err = c.errorHandle(err); err != nil {
		return
	}
	c.SetSession(sessionKey)
	return
}

// lastfmAPISignature computes the Last.fm API request signature (api_sig).
// Last.fm's protocol mandates MD5 over the sorted request parameters followed
// by the shared secret, so the digest cannot be swapped for another algorithm.
// It signs the request and is not used to store credentials.
func lastfmAPISignature(params map[string]string, secret string) string {
	keys := make([]string, 0, len(params))
	for k := range params {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	var signing strings.Builder
	for _, k := range keys {
		signing.WriteString(k)
		signing.WriteString(params[k])
	}
	signing.WriteString(secret)

	// MD5 is required by the Last.fm api_sig protocol; not credential storage.
	// codeql[go/weak-sensitive-data-hashing]
	sum := md5.Sum([]byte(signing.String()))
	return hex.EncodeToString(sum[:])
}

// authSession calls a Pro-free auth method and returns the username from its
// session payload, avoiding user.getInfo which requires the API key owner to
// have an active Pro subscription.
func (c *Client) authSession(method string, args map[string]string) (sessionKey, userName string, err error) {
	key, secret := c.getAPIKey()
	if key == "" || secret == "" {
		return "", "", errors.New("lastfm key或secret为空")
	}

	params := make(map[string]string, len(args)+2)
	for k, v := range args {
		params[k] = v
	}
	params["method"] = method
	params["api_key"] = key

	form := url.Values{}
	for k, v := range params {
		form.Set(k, v)
	}
	form.Set("api_sig", lastfmAPISignature(params, secret))

	resp, err := http.PostForm(lastfmApiBase, form)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 == 5 {
		return "", "", &lastfmgo.LastfmError{Code: resp.StatusCode, Message: resp.Status}
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", "", err
	}

	var result struct {
		Status string `xml:"status,attr"`
		Error  struct {
			Code    int    `xml:"code,attr"`
			Message string `xml:",chardata"`
		} `xml:"error"`
		Session struct {
			Name string `xml:"name"`
			Key  string `xml:"key"`
		} `xml:"session"`
	}
	if err = xml.Unmarshal(body, &result); err != nil {
		return "", "", err
	}
	if result.Status != "ok" {
		return "", "", &lastfmgo.LastfmError{
			Code:    result.Error.Code,
			Message: strings.TrimSpace(result.Error.Message),
		}
	}
	return result.Session.Key, result.Session.Name, nil
}

func (c *Client) Close() {
	c.Tracker.close()
}

func (c *Client) NeedAuth() bool {
	if c.needAuth {
		return true
	}
	if c.user.SessionKey == "" {
		return true
	}
	return false
}

func (c *Client) OpenUserHomePage() {
	homepage := "https://www.last.fm"
	switch {
	case c.user.Url != "":
		homepage = c.user.Url
	case c.user.Name != "":
		homepage = "https://www.last.fm/user/" + url.PathEscape(c.user.Name)
	}
	_ = open.Start(homepage)
}

func (c *Client) InitUserInfo(user *storage.LastfmUser) {
	c.needAuth = false
	key, _ := c.getAPIKey()
	user.ApiKey = key
	c.user = user
	c.user.Store()
}

func (c *Client) ClearUserInfo() {
	c.user = &storage.LastfmUser{}
	c.user.Clear()
}

func (c *Client) UserName() string {
	if c.user != nil {
		return c.user.Name
	}
	return ""
}

func (c *Client) SetApiAccount(key, secret string) {
	c.apiAccount = &storage.LastfmApiAccount{Key: key, Secret: secret}
	c.apiAccount.Store()
	c.api = lastfmgo.New(key, secret)
	available = true // 更新状态
}

func (c *Client) GetApiAccount() (key, secret string) {
	return c.apiAccount.Key, c.apiAccount.Secret
}

func (c *Client) ClearApiAccount() {
	c.apiAccount = &storage.LastfmApiAccount{}
	c.apiAccount.Clear()
	_, _ = c.getAPIKey() // 刷新状态
}
