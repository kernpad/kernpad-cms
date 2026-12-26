package server

import (
	"bytes"
	"context"
	"crypto/sha256"
	"image"
	"image/color"
	"image/png"
	"math"
	"strings"
	"time"

	"kernpad/internal/media"
	"kernpad/internal/model"
)

// generateCoverPNG paints a deterministic branded abstract cover. The palette
// and orb position derive from the content title/id, so the same article
// always receives a stable image while different articles look distinct.
func generateCoverPNG(seed string) []byte {
	const w, h = 1200, 630
	sum := sha256.Sum256([]byte(seed))
	palettes := [][6]uint8{
		{0x23, 0x14, 0x55, 0x3B, 0x82, 0xF6},
		{0x0F, 0x2B, 0x4D, 0x14, 0xB8, 0xA6},
		{0x3B, 0x14, 0x3D, 0xF9, 0x73, 0x16},
		{0x13, 0x2E, 0x3B, 0x8B, 0x5C, 0xF6},
		{0x2A, 0x1B, 0x4A, 0xEC, 0x48, 0x99},
	}
	// palettes holds 6 bytes per entry (two RGB colors).
	pick := [2][3]uint8{}
	idx := int(sum[0]) % len(palettes)
	pick[0] = [3]uint8{palettes[idx][0], palettes[idx][1], palettes[idx][2]}
	pick[1] = [3]uint8{palettes[idx][3], palettes[idx][4], palettes[idx][5]}
	ax := 760 + float64(int(sum[1])%240)
	ay := 190 + float64(int(sum[2])%220)
	r := 180 + float64(int(sum[3])%70)

	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			t := (float64(x)/w*0.55 + float64(y)/h*0.45)
			c := color.RGBA{
				R: uint8(float64(pick[0][0])*(1-t) + float64(pick[1][0])*t),
				G: uint8(float64(pick[0][1])*(1-t) + float64(pick[1][1])*t),
				B: uint8(float64(pick[0][2])*(1-t) + float64(pick[1][2])*t),
				A: 255,
			}
			dx, dy := float64(x)-ax, float64(y)-ay
			d := math.Hypot(dx, dy)
			glow := math.Max(0, 1-d/(r*2.1))
			c.R = uint8(math.Min(255, float64(c.R)+glow*95))
			c.G = uint8(math.Min(255, float64(c.G)+glow*135))
			c.B = uint8(math.Min(255, float64(c.B)+glow*155))
			// A soft ring around the orb.
			if d > r && d < r+18 {
				c.R = uint8(math.Min(255, float64(c.R)+60))
				c.G = uint8(math.Min(255, float64(c.G)+85))
				c.B = uint8(math.Min(255, float64(c.B)+110))
			}
			// Faint horizontal rules for editorial texture.
			if y > 90 && y < h-90 && (y-90)%42 == 0 && x > 80 && x < 520 {
				c.R = uint8(math.Min(255, float64(c.R)+18))
				c.G = uint8(math.Min(255, float64(c.G)+18))
				c.B = uint8(math.Min(255, float64(c.B)+28))
			}
			img.SetRGBA(x, y, c)
		}
	}
	// Bright rounded-square core in the orb.
	cx, cy := int(ax), int(ay)
	for y := cy - 46; y <= cy+46; y++ {
		for x := cx - 46; x <= cx+46; x++ {
			if x >= 0 && x < w && y >= 0 && y < h {
				img.SetRGBA(x, y, color.RGBA{R: 240, G: 244, B: 255, A: 255})
			}
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

// createCoverMedia stores a generated cover in the media library and returns
// the new media row. It is shared by the editor's "AI 配图" and bulk actions.
func (s *Server) createCoverMedia(ctx context.Context, c *model.Content, userID string) (*model.Media, error) {
	data := generateCoverPNG(c.ID + "|" + c.Title)
	base := slugifyName(c.Title)
	if base == "" {
		base = "cover"
	}
	if len(base) > 40 {
		base = base[:40]
	}
	now := time.Now().Format("2006/01")
	res, err := media.Save(s.Cfg.MediaDir, base+"-cover.png", int64(len(data)), bytes.NewReader(data), now)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(data)
	m := &model.Media{
		Name:      res.Name,
		Path:      res.Rel,
		Mime:      "image/png",
		Size:      int64(len(data)),
		Width:     res.Width,
		Height:    res.Height,
		SHA256:    hexString(sum[:]),
		Alt:       strings.TrimSpace(c.Title),
		CreatedBy: userID,
	}
	if err := s.Store.CreateMedia(ctx, m); err != nil {
		return nil, err
	}
	m.URL = "/media/" + m.Path
	return m, nil
}

func hexString(b []byte) string {
	const hex = "0123456789abcdef"
	out := make([]byte, 0, len(b)*2)
	for _, v := range b {
		out = append(out, hex[v>>4], hex[v&0xf])
	}
	return string(out)
}
