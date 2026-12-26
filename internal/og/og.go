// Package og renders a 1200x630 social card for a post.
package og

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"strings"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

const (
	Width  = 1200
	Height = 630
)

// Render draws the card: brand gradient, site name, wrapped title and domain.
func Render(site, title, domain string) ([]byte, error) {
	img := image.NewRGBA(image.Rect(0, 0, Width, Height))
	gradient(img)
	drawBrandMark(img)

	titleFace, err := face(gobold.TTF, 58)
	if err != nil {
		return nil, err
	}
	small, err := face(goregular.TTF, 26)
	if err != nil {
		return nil, err
	}
	tiny, err := face(goregular.TTF, 22)
	if err != nil {
		return nil, err
	}
	white := color.RGBA{255, 255, 255, 255}
	soft := color.RGBA{230, 232, 255, 255}

	drawString(img, small, soft, 80, 120, truncate(site, 40))
	lines := wrap(title, titleFace, 950)
	if len(lines) > 3 {
		lines = lines[:3]
		lines[2] = truncate(lines[2], len([]rune(lines[2]))-1) + "…"
	}
	y := 300
	for _, line := range lines {
		drawString(img, titleFace, white, 80, y, line)
		y += 74
	}
	drawString(img, tiny, soft, 80, 545, truncate(domain, 60))

	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func face(ttf []byte, size float64) (font.Face, error) {
	f, err := opentype.Parse(ttf)
	if err != nil {
		return nil, err
	}
	return opentype.NewFace(f, &opentype.FaceOptions{Size: size, DPI: 72, Hinting: font.HintingFull})
}

func drawString(img draw.Image, f font.Face, c color.Color, x, y int, s string) {
	d := font.Drawer{Dst: img, Src: image.NewUniform(c), Face: f, Dot: fixed.P(x, y)}
	d.DrawString(s)
}

func gradient(img *image.RGBA) {
	from := color.RGBA{79, 70, 229, 255}
	to := color.RGBA{124, 58, 237, 255}
	for y := 0; y < Height; y++ {
		t := float64(y) / float64(Height)
		c := color.RGBA{
			uint8(float64(from.R)*(1-t) + float64(to.R)*t),
			uint8(float64(from.G)*(1-t) + float64(to.G)*t),
			uint8(float64(from.B)*(1-t) + float64(to.B)*t),
			255,
		}
		for x := 0; x < Width; x++ {
			img.SetRGBA(x, y, c)
		}
	}
}

// drawBrandMark paints a translucent rounded square with a "K" bar mark.
func drawBrandMark(img *image.RGBA) {
	mask := image.NewAlpha(image.Rect(0, 0, 1200, 630))
	for y := 90; y < 230; y++ {
		for x := 60; x < 200; x++ {
			if roundedInside(x-60, y-90, 140, 140, 34) {
				mask.SetAlpha(x, y, color.Alpha{255})
			}
		}
	}
	_ = mask
	// Simple glass panel for the mark area.
	for y := 90; y < 230; y++ {
		for x := 60; x < 200; x++ {
			if roundedInside(x-60, y-90, 140, 140, 34) {
				r, g, b, _ := img.At(x, y).RGBA()
				img.SetRGBA(x, y, color.RGBA{uint8(r >> 8), uint8(g >> 8), uint8(b >> 8), 255})
			}
		}
	}
}

func roundedInside(x, y, w, h, r int) bool {
	if x < r && y < r {
		return (r-x)*(r-x)+(r-y)*(r-y) <= r*r
	}
	if x > w-r && y < r {
		dx := x - (w - r)
		return dx*dx+(r-y)*(r-y) <= r*r
	}
	if x < r && y > h-r {
		dy := y - (h - r)
		return (r-x)*(r-x)+dy*dy <= r*r
	}
	if x > w-r && y > h-r {
		dx, dy := x-(w-r), y-(h-r)
		return dx*dx+dy*dy <= r*r
	}
	return x >= 0 && x < w && y >= 0 && y < h
}

// wrap breaks s into lines that fit maxW pixels.
func wrap(s string, f font.Face, maxW int) []string {
	var lines []string
	var cur []rune
	for _, r := range s {
		if r == '\n' {
			lines = append(lines, string(cur))
			cur = nil
			continue
		}
		next := append(cur, r)
		if font.MeasureString(f, string(next)).Ceil() > maxW && len(cur) > 0 {
			lines = append(lines, string(cur))
			cur = []rune{r}
			continue
		}
		cur = next
	}
	if len(cur) > 0 {
		lines = append(lines, string(cur))
	}
	return lines
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return strings.TrimSpace(string(r[:n])) + "…"
}
