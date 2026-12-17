package mini

import (
	"bufio"
	"bytes"
	"compress/zlib"
	"context"
	"crypto/cipher"
	"crypto/rand"
	"crypto/rc4"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"testing"
	"time"
)

func TestMiniMatchStream(t *testing.T) {
	der, err := base64.StdEncoding.DecodeString(publicKey)
	if err != nil {
		t.Fatal(err)
	}
	if key, err := x509.ParsePKIXPublicKey(der); err != nil || key.(*rsa.PublicKey).Size() != 128 {
		t.Fatal("invalid music Mini public key")
	}
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	client, server := net.Pipe()
	defer client.Close()
	defer server.Close()
	if err := server.SetDeadline(time.Now().Add(3 * time.Second)); err != nil {
		t.Fatal(err)
	}
	result := make(chan error, 1)
	go func() {
		defer client.Close()
		c, err := login(client, &key.PublicKey, "USER", "fixture")
		if err == nil {
			var room string
			room, err = c.Wait(t.Context(), 100)
			if err == nil && room != "new_room" {
				err = errors.New("accepted the wrong room")
			}
		}
		result <- err
	}()
	p, err := readPacket(bufio.NewReader(server))
	if err != nil || p.service != 1 || p.command != 5 {
		t.Fatalf("handshake: %v", err)
	}
	var plain []byte
	// Six one-byte key/value pairs precede the encrypted handshake.
	for blocks := p.body[19:]; len(blocks) > 0; blocks = blocks[key.Size():] {
		block, err := rsa.DecryptPKCS1v15(rand.Reader, key, blocks[:key.Size()])
		if err != nil {
			t.Fatal(err)
		}
		plain = append(plain, block...)
	}
	secret := plain[3:19]
	enc, _ := rc4.NewCipher(secret)
	dec, _ := rc4.NewCipher(secret)
	w := cipher.StreamWriter{S: enc, W: server}
	reader := bufio.NewReader(cipher.StreamReader{S: dec, R: server})
	if _, err := w.Write([]byte{7, 1, 5, 1, 0, 2, 200, 0}); err != nil {
		t.Fatal(err)
	}
	loginBytes := make([]byte, len(plain)-19)
	if _, err := io.ReadFull(reader, loginBytes); err != nil || !bytes.Equal(plain[19:], loginBytes) {
		t.Fatalf("login frame differs from handshake: %v", err)
	}
	if _, err := w.Write([]byte{5, 2, 2, 2, 0, 0}); err != nil {
		t.Fatal(err)
	}
	old := frame(7, 3, 1, properties(field{0, "99"}, field{5, `{"msgType":132,"bizType":"music_listenTogether_multi_match_song","serverExt":{"subType":"STRANGER_MULTI_MATCH_FAILED"}}`}))
	notice := `{"msgType":133,"bizType":"music_listenTogether_multi_match_song","serverExt":"{\"subType\":\"STRANGER_MULTI_MATCH_WAIT_ACK\",\"data\":{\"roomId\":\"new_room\"}}"}`
	props := properties(field{0, "100"}, field{5, notice})
	var compressed bytes.Buffer
	z := zlib.NewWriter(&compressed)
	_, _ = z.Write(props)
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	body := []byte{42, 0, 0, 0, 0, 0, 0, 0, 0, 7, 3, 99, 0, 1}
	body = binary.LittleEndian.AppendUint32(body, uint32(len(props)))
	frames := append(old, frame(4, 2, 1, append(body, compressed.Bytes()...))...)
	for _, part := range [][]byte{frames[:1], frames[1:]} {
		if _, err := w.Write(part); err != nil {
			t.Fatal(err)
		}
	}
	ack, err := readPacket(reader)
	if err != nil || ack.service != 4 || ack.command != 3 || !bytes.Equal(ack.body, []byte{42, 0, 0, 0, 0, 0, 0, 0, 0, 7, 3, 0, 0, 1}) {
		t.Fatalf("bad delivery receipt: %v %v", ack, err)
	}
	if err := <-result; err != nil {
		t.Fatal(err)
	}
}

func TestMiniRejectsInvalidFramesAndUnrelatedNotices(t *testing.T) {
	for _, b := range [][]byte{{0}, {0xff, 0xff, 0xff, 0x01}, {5, 7, 3, 1, 0, 2}, {9, 7, 3, 1, 0, 1, 1, 0, 16, 0}} {
		if _, err := readPacket(bufio.NewReader(bytes.NewReader(b))); err == nil {
			t.Errorf("accepted malformed packet %x", b)
		}
	}
	if room, err := matchNotice([]byte(`{"msgType":133,"bizType":"invite","serverExt":{"subType":"STRANGER_MULTI_MATCH_WAIT_ACK","data":{"roomId":"other"}}}`), multiNotice, "STRANGER_MULTI_MATCH_WAIT_ACK", ""); room != "" || err != nil {
		t.Fatal("invite interrupted matching")
	}
	if room, err := matchNotice([]byte(`{"msgType":132,"bizType":"music_listenTogether_multi_match_song","serverExt":{"subType":"STRANGER_MULTI_MATCH_FAILED"}}`), multiNotice, "STRANGER_MULTI_MATCH_WAIT_ACK", ""); room != "" || !errors.Is(err, ErrMatchFailed) {
		t.Fatal("missed match failure")
	}
}

func TestMiniDoubleMatchStages(t *testing.T) {
	client, server := net.Pipe()
	defer client.Close()
	defer server.Close()
	c := Client{conn: client, reader: bufio.NewReader(client)}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	go func() {
		defer server.Close()
		for i, payload := range []string{
			`{"bizType":"music_listenTogether_match_song","serverExt":{"subType":"STRANGER_MATCH_SONG_FAILED"}}`,
			`{"msgType":132,"bizType":"music_listenTogether_multi_match_song","serverExt":{"subType":"STRANGER_MULTI_MATCH_FAILED"}}`,
			`{"bizType":"music_listenTogether_match_song","serverExt":{"subType":"STRANGER_MATCH_SONG_SUCCESS","data":{"roomId":"early"}}}`,
			`{"bizType":"music_listenTogether_match_song","serverExt":"{\"subType\":\"STRANGER_MATCH_SONG_ACK\",\"data\":{\"roomId\":\"pair\"}}"}`,
			`{"bizType":"music_listenTogether_match_song","serverExt":{"subType":"STRANGER_MATCH_SONG_ACK","data":{"roomId":"pair"}}}`,
			`{"bizType":"music_listenTogether_match_song","serverExt":{"subType":"STRANGER_MATCH_SONG_SUCCESS","data":{"roomId":"other"}}}`,
			`{"bizType":"music_listenTogether_match_song","serverExt":{"subType":"STRANGER_MATCH_SONG_SUCCESS","data":{"roomId":"pair"}}}`,
			`{"bizType":"music_listenTogether_match_song","serverExt":{"subType":"STRANGER_MATCH_SONG_FAILED"}}`,
		} {
			stamp := "100"
			if i == 0 {
				stamp = "99"
			}
			if _, err := server.Write(frame(7, 3, 1, properties(field{0, stamp}, field{5, payload}))); err != nil {
				return
			}
		}
	}()
	for _, expected := range []string{"", "pair"} {
		if room, err := c.WaitDouble(ctx, 100, expected); err != nil || room != "pair" {
			t.Fatalf("stage %q: room=%q err=%v", expected, room, err)
		}
	}
	if _, err := c.WaitDouble(ctx, 100, ""); !errors.Is(err, ErrMatchFailed) {
		t.Fatalf("missing failure notice: %v", err)
	}
}

func TestMiniCancelInterruptsRead(t *testing.T) {
	client, server := net.Pipe()
	defer server.Close()
	defer client.Close()
	c := Client{conn: client, reader: bufio.NewReader(client)}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := c.Wait(ctx, 1); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation: %v", err)
	}
}
