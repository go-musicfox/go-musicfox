package model

// 本文件实现 L3.5 图形层：像素缓冲抽象 + 终端图形协议写器 + 能力探测。
// app 侧生成像素（CPU producer；二期 Vulkan compute 为 GPU producer），
// 协议写器把像素交给终端 GPU 合成。本期只落接口与 kitty RGBA 子集；
// 生产级实现（zstd 压缩、分块、sixel）由 go-musicfox 的 internal/ui/kitty
// 在二期接入。

import (
	"encoding/base64"
	"os"
	"strings"
)

// Pixel 是单个 RGBA 像素。
type Pixel struct {
	R, G, B, A uint8
}

// PixelBuffer 是图形区域的帧缓冲（行优先）。
type PixelBuffer struct {
	Width  int
	Height int
	Pixels []Pixel
}

func NewPixelBuffer(w, h int) *PixelBuffer {
	return &PixelBuffer{Width: w, Height: h, Pixels: make([]Pixel, w*h)}
}

// GraphicWriter 把像素缓冲编码为终端图形协议序列。
type GraphicWriter interface {
	// Capable 返回终端是否支持该图形协议。
	Capable(term string) bool
	// Write 把缓冲编码为协议序列（APC/kitty 或 sixel）。
	Write(buf *PixelBuffer, x, y int) string
}

// GraphicRegion 是带图像内容的区域（Region 的图形变体）。
// PixelBuffer 返回本帧图像；nil 表示本帧无图像内容。
type GraphicRegion interface {
	Region
	PixelBuffer(a *App, m *Main) *PixelBuffer
	Writer() GraphicWriter
}

// KittyGraphics 实现 GraphicWriter：kitty graphics protocol 的 raw RGBA
// 单命令示意子集（q=2 f=32 a=T，base64 传输，单块无压缩）。本写器只作
// 接口示意、未经真实终端验证：q=2 = 抑制响应（不建 image id）；a=T =
// 传输并显示（显示于当前光标处）。定位需要 a=p 放置语义 + x/y 参数，
// 本最小写器不实现，不得据此推断未验证的定位行为——二期由 go-musicfox
// 的 internal/ui/kitty（分块 + zstd + a=t/p 两步传输放置）替换。
type KittyGraphics struct{}

func (k *KittyGraphics) Capable(term string) bool {
	if strings.Contains(term, "kitty") {
		return true
	}
	return os.Getenv("KITTY_WINDOW_ID") != ""
}

// Write 把缓冲编码为单命令 APC 序列（a=T，显示于当前光标处）。
// x/y 参数当前未使用：只有 a=p 放置语义才消费坐标（供二期实现），
// 此处仅按 GraphicWriter 接口形状保留签名。
func (k *KittyGraphics) Write(buf *PixelBuffer, x, y int) string {
	if buf == nil || buf.Width == 0 || buf.Height == 0 {
		return ""
	}
	raw := make([]byte, len(buf.Pixels)*4)
	for i, p := range buf.Pixels {
		raw[i*4+0] = p.R
		raw[i*4+1] = p.G
		raw[i*4+2] = p.B
		raw[i*4+3] = p.A
	}
	// q=2 抑制响应（不建 image id）；f=32 RGBA；s/v 尺寸；a=T 传输并显示
	header := "q=2,f=32,s=" + itoa(buf.Width) + ",v=" + itoa(buf.Height) + ",a=T"
	payload := base64.StdEncoding.EncodeToString(raw)
	return "\x1b_G" + header + ";" + payload + "\x1b\\"
}
