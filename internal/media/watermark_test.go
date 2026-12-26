package media

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"
)

func pngSample(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{R: uint8(x % 255), G: uint8(y % 255), B: 120, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestWatermarkChangesThumb(t *testing.T) {
	src := pngSample(t, 400, 300)
	SetWatermark(false, "Kernpad")
	plain, err := BuildDerivatives(src)
	if err != nil {
		t.Fatal(err)
	}
	SetWatermark(true, "Kernpad")
	defer SetWatermark(false, "Kernpad")
	marked, err := BuildDerivatives(src)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(plain.ThumbJPEG, marked.ThumbJPEG) {
		t.Fatal("watermark did not change thumbnail bytes")
	}
	if len(marked.ThumbJPEG) == 0 || len(marked.WebP) == 0 {
		t.Fatal("derivatives missing")
	}
}
