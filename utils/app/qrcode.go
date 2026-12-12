package app

import (
	"bytes"
	"path/filepath"

	"github.com/mdp/qrterminal/v3"
	"github.com/skip2/go-qrcode"

	"github.com/go-musicfox/go-musicfox/internal/symbol"
)

func GenQRCode(filename, content string) (path string, buffer bytes.Buffer, err error) {
	localDir := RuntimeDir()
	path = filepath.Join(localDir, filename)
	if err = qrcode.WriteFile(content, qrcode.Medium, 256, path); err != nil {
		return "", bytes.Buffer{}, err
	}
	return path, QRCodeView(content), nil
}

// QRCodeView renders QR modules with the currently active symbol set.
func QRCodeView(content string) (buffer bytes.Buffer) {
	config := qrterminal.Config{
		Level:          qrterminal.L,
		Writer:         &buffer,
		HalfBlocks:     symbol.CurrentPreset() != symbol.ASCII,
		QuietZone:      4,
		BlackChar:      symbol.Get(symbol.QRBlank),
		WhiteChar:      symbol.Get(symbol.QRFull),
		BlackWhiteChar: symbol.Get(symbol.QRLower),
		WhiteBlackChar: symbol.Get(symbol.QRUpper),
	}
	if symbol.CurrentPreset() == symbol.ASCII {
		config.BlackChar = symbol.Get(symbol.QRDark)
		config.WhiteChar = symbol.Get(symbol.QRLight)
	}
	qrterminal.GenerateWithConfig(content, config)
	return buffer
}
