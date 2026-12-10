package netease

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"testing"

	_struct "github.com/go-musicfox/go-musicfox/utils/struct"
	"github.com/go-musicfox/netease-music/util"
)

const commentTestStaticKey = "ab1d5a430f6bb04a3f01e81ddd72bd916d5ce591248ac128714806d7f8fb1b84"

type commentZeroReader struct{}

func (commentZeroReader) Read(p []byte) (int, error) {
	clear(p)
	return len(p), nil
}

func commentTestAES(t *testing.T, key, data []byte, encrypt bool) []byte {
	t.Helper()
	block, err := aes.NewCipher(key)
	if err != nil {
		t.Fatal(err)
	}
	if encrypt {
		padding := block.BlockSize() - len(data)%block.BlockSize()
		data = append(data, bytes.Repeat([]byte{byte(padding)}, padding)...)
	}
	if len(data) == 0 || len(data)%block.BlockSize() != 0 {
		t.Fatal("invalid encrypted comment payload")
	}
	out := make([]byte, len(data))
	for i := 0; i < len(data); i += block.BlockSize() {
		if encrypt {
			block.Encrypt(out[i:i+block.BlockSize()], data[i:i+block.BlockSize()])
		} else {
			block.Decrypt(out[i:i+block.BlockSize()], data[i:i+block.BlockSize()])
		}
	}
	if !encrypt {
		padding := int(out[len(out)-1])
		if padding < 1 || padding > block.BlockSize() {
			t.Fatal("invalid comment padding")
		}
		out = out[:len(out)-padding]
	}
	return out
}

func commentTestPayload(t *testing.T, request *http.Request, private *ecdh.PrivateKey) url.Values {
	t.Helper()
	if err := request.ParseForm(); err != nil {
		t.Fatal(err)
	}
	decode64 := func(value string, encoding *base64.Encoding) []byte {
		data, err := encoding.DecodeString(value)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	var body []byte
	switch {
	case strings.HasPrefix(request.URL.Path, "/xeapi/"):
		sealed := decode64(request.Form.Get("S"), base64.StdEncoding)
		peer, err := ecdh.X25519().NewPublicKey(sealed[:32])
		if err != nil {
			t.Fatal(err)
		}
		shared, err := private.ECDH(peer)
		if err != nil {
			t.Fatal(err)
		}
		mac := hmac.New(sha256.New, make([]byte, 32))
		mac.Write(shared)
		mac = hmac.New(sha256.New, mac.Sum(nil))
		mac.Write(append(append([]byte{}, sealed[:32]...), 1))
		block, err := aes.NewCipher(mac.Sum(nil)[:16])
		if err != nil {
			t.Fatal(err)
		}
		gcm, err := cipher.NewGCM(block)
		if err != nil {
			t.Fatal(err)
		}
		secret, err := gcm.Open(nil, sealed[32:44], sealed[44:], nil)
		if err != nil {
			t.Fatal(err)
		}
		key := decode64(strings.Split(string(secret), "|")[0], base64.StdEncoding)
		middle := commentTestAES(t, key, decode64(request.Form.Get("C"), base64.RawURLEncoding), false)
		random, rotated := middle[:16], middle[16:]
		rotation := int(random[0]&15) % len(rotated)
		inner := append(append([]byte{}, rotated[len(rotated)-rotation:]...), rotated[:len(rotated)-rotation]...)
		for i := range inner {
			inner[i] ^= random[i&15]
		}
		staticKey, _ := hex.DecodeString(commentTestStaticKey)
		body = commentTestAES(t, staticKey, inner, false)
		var envelope map[string]string
		if err := json.Unmarshal(body, &envelope); err != nil {
			t.Fatal(err)
		}
		values, err := url.ParseQuery(envelope["content"])
		if err != nil {
			t.Fatal(err)
		}
		return values
	case strings.HasPrefix(request.URL.Path, "/eapi/"):
		data, err := hex.DecodeString(request.Form.Get("params"))
		if err != nil {
			t.Fatal(err)
		}
		plain := commentTestAES(t, []byte("e82ckenh8dichen8"), data, false)
		parts := strings.Split(string(plain), "-36cd479b6b5-")
		if len(parts) != 3 {
			t.Fatal("invalid comment EAPI envelope")
		}
		body = []byte(parts[1])
	default:
		// NewLen16Rand uses crypto/rand.Int, so the isolated reader fixes its key.
		body = decode64(request.Form.Get("params"), base64.StdEncoding)
		for _, key := range []string{strings.Repeat("A", 16), "0CoJUm6Qyw8W8jud"} {
			block, err := aes.NewCipher([]byte(key))
			if err != nil {
				t.Fatal(err)
			}
			cipher.NewCBCDecrypter(block, []byte("0102030405060708")).CryptBlocks(body, body)
			body = body[:len(body)-int(body[len(body)-1])]
			if key == strings.Repeat("A", 16) {
				body = decode64(string(body), base64.StdEncoding)
			}
		}
	}
	var data map[string]json.RawMessage
	if err := json.Unmarshal(body, &data); err != nil {
		t.Fatal(err)
	}
	values := make(url.Values)
	for key, raw := range data {
		var value string
		if json.Unmarshal(raw, &value) == nil {
			values.Set(key, value)
		}
	}
	return values
}

func mockCommentRequests(t *testing.T, handle func(*http.Request, url.Values) string) {
	t.Helper()
	previousTransport, previousRandom := http.DefaultTransport, rand.Reader
	previousJar, previousUNM, previousProxy := util.GetGlobalCookieJar(), util.UNMSwitch, util.UNMProxyURL
	jar, _ := cookiejar.New(nil)
	util.SetGlobalCookieJar(jar)
	util.UNMSwitch, util.UNMProxyURL = false, ""
	rand.Reader = commentZeroReader{}
	private, err := ecdh.X25519().NewPrivateKey(bytes.Repeat([]byte{7}, 32))
	if err != nil {
		t.Fatal(err)
	}
	http.DefaultTransport = rankRoundTripper(func(request *http.Request) (*http.Response, error) {
		body := ""
		switch {
		case request.URL.Path == "/api/bsr/sk/get":
			state, _ := json.Marshal(map[string]string{"publicKey": base64.StdEncoding.EncodeToString(private.PublicKey().Bytes()), "sk": "comment-test", "version": "1"})
			key, _ := hex.DecodeString(commentTestStaticKey)
			encrypted := base64.StdEncoding.EncodeToString(commentTestAES(t, key, state, true))
			reply, _ := json.Marshal(map[string]any{"code": 200, "data": map[string]string{"encryptedData": encrypted}})
			body = string(reply)
		case request.URL.Host == "ac.dun.163yun.com":
			body = `null([200,0,"comment-test-token"])`
		default:
			body = handle(request, commentTestPayload(t, request, private))
		}
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: request}, nil
	})
	t.Cleanup(func() {
		http.DefaultTransport, rand.Reader = previousTransport, previousRandom
		util.SetGlobalCookieJar(previousJar)
		util.UNMSwitch, util.UNMProxyURL = previousUNM, previousProxy
	})
}

func TestCommentResourceRequests(t *testing.T) {
	for _, resource := range []struct {
		name   string
		kind   CommentResourceType
		thread string
	}{
		{"podcast", CommentResourcePodcast, "A_DJ_1_3734037247"},
		{"song", CommentResourceSong, "R_SO_4_3734037247"},
	} {
		t.Run(resource.name, func(t *testing.T) {
			for _, fallback := range []bool{false, true} {
				name := "new"
				if fallback {
					name = "legacy-fallback"
				}
				t.Run(name, func(t *testing.T) {
					paths := make(map[string]int)
					mockCommentRequests(t, func(request *http.Request, payload url.Values) string {
						paths[request.URL.Path]++
						if got := payload.Get("threadId"); got != resource.thread {
							t.Fatalf("%s threadId = %q, want %q", request.URL.Path, got, resource.thread)
						}
						if strings.Contains(request.URL.Path, "reply") || strings.Contains(request.URL.Path, "delete") || strings.Contains(request.URL.Path, "comment/like") || strings.Contains(request.URL.Path, "comment/unlike") {
							if payload.Get("commentId") != "123" {
								t.Fatalf("wrong comment target: %v", payload)
							}
						}
						if strings.HasSuffix(request.URL.Path, "/floor/get") && (payload.Get("parentCommentId") != "123" || payload.Get("time") != "cursor") {
							t.Fatalf("wrong floor target: %v", payload)
						}
						if strings.HasSuffix(request.URL.Path, "/add") || strings.HasSuffix(request.URL.Path, "/reply") {
							if payload.Get("content") != "hello" {
								t.Fatalf("wrong comment content: %v", payload)
							}
						}
						if fallback && strings.HasPrefix(request.URL.Path, "/xeapi/") {
							return `{"code":500}`
						}
						return `{"code":200,"data":{"totalCount":1,"comments":[{"commentId":123,"content":"visible"}]}}`
					})
					page, code := FetchComments(resource.kind, 3734037247, CommentSortRecommend, 1, "")
					if code != _struct.Success || len(page.Comments) != 1 || page.Comments[0].Content != "visible" {
						t.Fatalf("comments = %+v, code %v", page, code)
					}
					floor, code := FetchFloorComments(resource.kind, 3734037247, 123, "cursor", 20)
					if code != _struct.Success || len(floor.Comments) != 1 {
						t.Fatalf("floor = %+v, code %v", floor, code)
					}
					for _, operation := range []func() (_struct.ResCode, string){
						func() (_struct.ResCode, string) { return PostComment(resource.kind, 3734037247, "hello") },
						func() (_struct.ResCode, string) { return ReplyComment(resource.kind, 3734037247, 123, "hello") },
						func() (_struct.ResCode, string) { return DeleteComment(resource.kind, 3734037247, 123) },
						func() (_struct.ResCode, string) { return LikeComment(resource.kind, 3734037247, 123, true) },
						func() (_struct.ResCode, string) { return LikeComment(resource.kind, 3734037247, 123, false) },
					} {
						if code, msg := operation(); code != _struct.Success {
							t.Fatalf("comment operation = %v, %q", code, msg)
						}
					}
					for _, path := range []string{"/eapi/v2/resource/comments", "/weapi/resource/comment/floor/get", "/xeapi/resource/comments/add", "/xeapi/v1/resource/comments/reply", "/xeapi/resource/comments/delete", "/weapi/v1/comment/like", "/weapi/v1/comment/unlike"} {
						if paths[path] != 1 {
							t.Errorf("%s requests = %d, want 1", path, paths[path])
						}
					}
					for _, operation := range []string{"add", "reply", "delete"} {
						want := 0
						if fallback {
							want = 1
						}
						if got := paths["/weapi/resource/comments/"+operation]; got != want {
							t.Errorf("legacy %s requests = %d, want %d", operation, got, want)
						}
					}
				})
			}
		})
	}
}
