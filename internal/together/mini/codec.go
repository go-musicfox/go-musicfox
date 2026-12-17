// Package mini receives song match notifications from the music Mini service.
package mini

import (
	"bufio"
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"errors"
	"io"
)

const maxFrame = 1 << 20

var invalidFrame = errors.New("invalid Mini frame")

type field struct {
	id    uint64
	value string
}

func properties(fields ...field) []byte {
	b := binary.AppendUvarint(nil, uint64(len(fields)))
	for _, f := range fields {
		b = binary.AppendUvarint(b, f.id)
		b = binary.AppendUvarint(b, uint64(len(f.value)))
		b = append(b, f.value...)
	}
	return b
}

func readProperties(b []byte) (map[uint64][]byte, error) {
	count, n := binary.Uvarint(b)
	if n <= 0 || count > 256 {
		return nil, invalidFrame
	}
	b = b[n:]
	fields := make(map[uint64][]byte, count)
	for range count {
		id, n := binary.Uvarint(b)
		if n <= 0 || fields[id] != nil {
			return nil, invalidFrame
		}
		b = b[n:]
		size, n := binary.Uvarint(b)
		if n <= 0 || size > uint64(len(b)-n) {
			return nil, invalidFrame
		}
		b = b[n:]
		fields[id], b = b[:size], b[size:]
	}
	if len(b) != 0 {
		return nil, invalidFrame
	}
	return fields, nil
}

func frame(service, command byte, serial uint16, body []byte) []byte {
	b := make([]byte, 0, len(body)+5+binary.MaxVarintLen32)
	b = binary.AppendUvarint(b, uint64(5+len(body)))
	b = append(b, service, command)
	b = binary.LittleEndian.AppendUint16(b, serial)
	b = append(b, 0)
	return append(b, body...)
}

type packet struct {
	service, command byte
	status           uint16
	body             []byte
}

func readPacket(r *bufio.Reader) (packet, error) {
	n, err := binary.ReadUvarint(r)
	if err != nil {
		return packet{}, err
	}
	if n < 5 || n > maxFrame {
		return packet{}, invalidFrame
	}
	b := make([]byte, n)
	if _, err := io.ReadFull(r, b); err != nil {
		return packet{}, err
	}
	return decode(b)
}

func decode(b []byte) (packet, error) {
	if len(b) < 5 {
		return packet{}, invalidFrame
	}
	p := packet{b[0], b[1], 200, b[5:]}
	if b[4]&2 != 0 {
		if len(p.body) < 2 {
			return packet{}, invalidFrame
		}
		p.status = binary.LittleEndian.Uint16(p.body)
		p.body = p.body[2:]
	}
	if b[4]&1 != 0 {
		if len(p.body) < 4 {
			return packet{}, invalidFrame
		}
		n := int64(binary.LittleEndian.Uint32(p.body))
		if n > maxFrame {
			return packet{}, invalidFrame
		}
		z, err := zlib.NewReader(bytes.NewReader(p.body[4:]))
		if err != nil {
			return packet{}, err
		}
		defer z.Close()
		p.body, err = io.ReadAll(io.LimitReader(z, n+1))
		if err != nil || int64(len(p.body)) != n {
			return packet{}, invalidFrame
		}
	}
	return p, nil
}

// The embedded size can be zero. The outer frame bounds the payload.
func unwrap(p packet) (packet, []byte, error) {
	if len(p.body) < 9 {
		return packet{}, nil, invalidFrame
	}
	_, n := binary.Uvarint(p.body[8:])
	if n <= 0 {
		return packet{}, nil, invalidFrame
	}
	inner := p.body[8+n:]
	msg, err := decode(inner)
	if err != nil || msg.service != 7 || msg.command != 3 || int64(binary.LittleEndian.Uint64(p.body)) <= 0 {
		return msg, nil, err
	}
	// Echo the delivery ID and inner header with the receipt serial.
	serial := uint16(1)
	if p.command == 2 {
		serial = 0
	}
	binary.LittleEndian.PutUint16(inner[2:], serial)
	return msg, p.body[:8+n+5+int(inner[4]&2)], nil
}
