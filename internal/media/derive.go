package media

import (
	"bytes"
	"fmt"
	"image"
	"image/jpeg"
	"io"

	"github.com/HugoSmits86/nativewebp"
)

// Derivative holds the derived object payloads for an uploaded image.
type Derivative struct {
	WebP      []byte
	ThumbJPEG []byte
	Width     int
	Height    int
}

// BuildDerivatives decodes an uploaded image and produces the two objects the
// S3 pipeline stores next to the original: a long-edge WebP and a 960px JPEG
// thumbnail. It is intentionally pure Go so jobs run without libvips/libwebp.
func BuildDerivatives(data []byte) (*Derivative, error) {
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("decode image: %w", err)
	}
	b := img.Bounds()
	d := &Derivative{Width: b.Dx(), Height: b.Dy()}

	webpImg := resizeLongEdge(img, 2560)
	var buf bytes.Buffer
	if err := nativewebp.Encode(&buf, webpImg, nil); err != nil {
		return nil, fmt.Errorf("encode webp: %w", err)
	}
	d.WebP = buf.Bytes()

	thumb := resizeLongEdge(img, 960)
	if on, label := watermarkEnabled(); on {
		thumb = watermark(thumb, label)
	}
	buf.Reset()
	if err := jpeg.Encode(&buf, thumb, &jpeg.Options{Quality: 82}); err != nil {
		return nil, fmt.Errorf("encode thumb: %w", err)
	}
	d.ThumbJPEG = buf.Bytes()
	return d, nil
}

// DecodeImage is a small helper for tests and tools.
func DecodeImage(r io.Reader) (image.Image, error) {
	img, _, err := image.Decode(r)
	return img, err
}
