package media

import (
	"image"
	"image/color"
	"image/draw"
	"sync"

	"golang.org/x/image/font"
	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/math/fixed"
)

var (
	watermarkMu  sync.RWMutex
	watermarkOn  bool
	watermarkTxt = "Kernpad"
)

// SetWatermark configures the thumbnail watermark. Call once at boot.
func SetWatermark(enabled bool, text string) {
	watermarkMu.Lock()
	defer watermarkMu.Unlock()
	watermarkOn = enabled
	if text != "" {
		watermarkTxt = text
	}
}

func watermarkEnabled() (bool, string) {
	watermarkMu.RLock()
	defer watermarkMu.RUnlock()
	return watermarkOn, watermarkTxt
}

// watermark draws a small semi-transparent label at the bottom-right corner.
func watermark(src image.Image, text string) image.Image {
	b := src.Bounds()
	dst := image.NewRGBA(b)
	draw.Draw(dst, b, src, b.Min, draw.Src)

	face := basicfont.Face7x13
	w := font.MeasureString(face, text).Ceil()
	h := face.Metrics().Height.Ceil()
	pad := 10
	x := b.Dx() - w - pad
	y := b.Dy() - h - pad
	if x < 0 || y < 0 {
		return dst
	}
	d := &font.Drawer{
		Dst:  dst,
		Src:  image.NewUniform(color.RGBA{R: 255, G: 255, B: 255, A: 190}),
		Face: face,
		Dot:  fixed.P(x, y+h-face.Metrics().Descent.Ceil()),
	}
	d.DrawString(text)
	return dst
}
