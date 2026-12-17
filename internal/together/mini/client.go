package mini

import (
	"bufio"
	"context"
	"crypto/cipher"
	"crypto/rand"
	"crypto/rc4"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Music Mini wire constants (public SPKI v0, not account credentials).
// Protocol notes: https://github.com/tabidachinokaze/folium-mod-music-party/blob/b01525f/skills/netease-messaging-and-multiplayer/references/transport-and-mini.md
const publicKey = "MIGfMA0GCSqGSIb3DQEBAQUAA4GNADCBiQKBgQCBxLuL8+xpQSddSnSvPkvNOHdcr5Euqw+kkOSzO/buDMheCfFILRC/v5+nv8BsL7/YZWVpDA8sIBTxfNRqSCu0uLjlbJqT/sMnPT1xxdQrkb1HSnuSyTbZbqaInQ13tBE2SfcAhsQZJJ1hKQSE2QyKOMxQPhP583qcsIhDbdExvwIDAQAB"

// Client owns one short-lived, single-match stream.
type Client struct {
	conn   net.Conn
	reader *bufio.Reader
	mu     sync.Mutex
	writer cipher.StreamWriter
	serial uint16
}

func Dial(ctx context.Context, account, token string) (*Client, error) {
	der, err := base64.StdEncoding.DecodeString(publicKey)
	if err != nil {
		return nil, err
	}
	key, err := x509.ParsePKIXPublicKey(der)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	conn, err := new(net.Dialer).DialContext(ctx, "tcp", "link-music-main.netease.im:8080")
	if err != nil {
		return nil, err
	}
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	c, err := login(conn, key.(*rsa.PublicKey), account, token)
	if ctx.Err() != nil {
		err = ctx.Err()
	}
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	return c, nil
}

func login(conn net.Conn, key *rsa.PublicKey, account, token string) (*Client, error) {
	var secret, uuid [16]byte
	rand.Read(secret[:])
	rand.Read(uuid[:])
	uuid[6] = uuid[6]&15 | 64
	uuid[8] = uuid[8]&63 | 128
	device := fmt.Sprintf("%x-%x-%x-%x-%x", uuid[:4], uuid[4:6], uuid[6:8], uuid[8:10], uuid[10:])
	// The legacy protocol uses independent continuous RC4 streams per direction.
	enc, err := rc4.NewCipher(secret[:])
	if err != nil {
		return nil, err
	}
	dec, err := rc4.NewCipher(secret[:])
	if err != nil {
		return nil, err
	}
	c := &Client{conn: conn, serial: 2, reader: bufio.NewReader(cipher.StreamReader{S: dec, R: conn}), writer: cipher.StreamWriter{S: enc, W: conn}}
	loginFrame := frame(2, 2, 2, properties(
		field{3, "64"}, field{6, "6"}, field{8, "0"}, field{9, "1"},
		field{18, "688ebe2a6a7da3d1125936d9ee8b0966"}, field{19, strings.ToLower(account)},
		field{25, "go-musicfox"}, field{26, device}, field{1000, token},
	))
	plain := append(properties(field{0, string(secret[:])}), loginFrame...)
	body := properties(field{0, "6"}, field{1, "0"}, field{2, "0"}, field{3, "1"}, field{4, "1"}, field{7, "0"})
	for len(plain) > 0 {
		n := min(len(plain), key.Size()-11)
		block, err := rsa.EncryptPKCS1v15(rand.Reader, key, plain[:n])
		if err != nil {
			return nil, err
		}
		body = append(body, block...)
		plain = plain[n:]
	}
	if _, err := conn.Write(frame(1, 5, 1, body)); err != nil {
		return nil, err
	}
	if err := c.expect(1, 5); err != nil {
		return nil, err
	}
	if _, err := c.writer.Write(loginFrame); err != nil {
		return nil, err
	}
	if err := c.expect(2, 2); err != nil {
		return nil, err
	}
	return c, nil
}

func (c *Client) expect(service, command byte) error {
	p, err := readPacket(c.reader)
	if err != nil {
		return err
	}
	if p.service != service || p.command != command || p.status != 200 {
		return fmt.Errorf("Mini login: unexpected %d/%d status %d", p.service, p.command, p.status)
	}
	return nil
}

func (c *Client) send(service, command byte, body []byte) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.serial = c.serial%998 + 1
	_, err := c.writer.Write(frame(service, command, c.serial, body))
	return err
}

func (c *Client) Close() { _ = c.conn.Close() }

// Wait reads multi-room notifications buffered before the match request returned.
func (c *Client) Wait(ctx context.Context, startMillis int64) (string, error) {
	return c.wait(ctx, startMillis, multiNotice, "STRANGER_MULTI_MATCH_WAIT_ACK", "")
}

// WaitDouble waits for an ACK request first, then for success in that exact room.
func (c *Client) WaitDouble(ctx context.Context, startMillis int64, expected string) (string, error) {
	stage := "STRANGER_MATCH_SONG_ACK"
	if expected != "" {
		stage = "STRANGER_MATCH_SONG_SUCCESS"
	}
	return c.wait(ctx, startMillis, doubleNotice, stage, expected)
}

const (
	doubleNotice = "music_listenTogether_match_song"
	multiNotice  = "music_listenTogether_multi_match_song"
)

func (c *Client) wait(ctx context.Context, startMillis int64, channel, stage, expected string) (string, error) {
	stop := context.AfterFunc(ctx, c.Close)
	defer stop()
	done := make(chan struct{})
	defer close(done)
	go func() {
		tick := time.NewTicker(10 * time.Second)
		defer tick.Stop()
		for {
			select {
			case <-done:
				return
			case <-tick.C:
				if c.send(1, 2, nil) != nil {
					c.Close()
					return
				}
			}
		}
	}()
	for {
		p, err := readPacket(c.reader)
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if err != nil {
			return "", err
		}
		for depth := 0; depth < 3 && p.service == 4 && (p.command == 1 || p.command == 2 || p.command == 10 || p.command == 11); depth++ {
			var ack []byte
			p, ack, err = unwrap(p)
			if err != nil {
				return "", err
			}
			if ack != nil {
				if err := c.send(4, 3, ack); err != nil {
					return "", err
				}
			}
		}
		if p.service == 2 && p.command == 5 {
			return "", errors.New("Mini session ended")
		}
		if p.service != 7 || p.command != 3 || p.status != 200 {
			continue
		}
		fields, err := readProperties(p.body)
		if err != nil {
			return "", err
		}
		stamp, err := strconv.ParseInt(string(fields[0]), 10, 64)
		if err != nil || stamp < startMillis {
			continue
		}
		if room, err := matchNotice(fields[5], channel, stage, expected); room != "" || err != nil {
			return room, err
		}
	}
}

// ErrMatchFailed distinguishes a server rejection from a broken connection.
var ErrMatchFailed = errors.New("server reported match failure")

var roomID = regexp.MustCompile(`^[\w-]{1,128}$`)

// Some clients serialize serverExt and its data as JSON strings.
func decodeObject(raw []byte, target any) error {
	if len(raw) > 0 && raw[0] == '"' {
		var text string
		if err := json.Unmarshal(raw, &text); err != nil {
			return err
		}
		raw = []byte(text)
	}
	return json.Unmarshal(raw, target)
}

func matchNotice(content []byte, channel, stage, expected string) (string, error) {
	var envelope struct {
		MsgType   int
		BizType   string
		ServerExt json.RawMessage
	}
	if json.Unmarshal(content, &envelope) != nil || envelope.BizType != channel {
		return "", nil
	}
	if channel == multiNotice && envelope.MsgType != 132 && envelope.MsgType != 133 {
		return "", nil
	}
	var event struct {
		SubType string
		Data    json.RawMessage
	}
	if decodeObject(envelope.ServerExt, &event) != nil {
		return "", invalidFrame
	}
	if (channel == multiNotice && event.SubType == "STRANGER_MULTI_MATCH_FAILED") ||
		(channel == doubleNotice && event.SubType == "STRANGER_MATCH_SONG_FAILED") {
		return "", ErrMatchFailed
	}
	if event.SubType != stage {
		return "", nil
	}
	var data struct{ RoomID string }
	if decodeObject(event.Data, &data) != nil || !roomID.MatchString(data.RoomID) {
		return "", invalidFrame
	}
	if expected != "" && data.RoomID != expected {
		return "", nil
	}
	return data.RoomID, nil
}
