package server

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"math/big"
	"strings"
)

// captchaSVG renders a 4-character captcha as an inline SVG data URI.
func captchaSVG(code string) string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	seed := hex.EncodeToString(b)
	_ = seed
	var sb strings.Builder
	sb.WriteString(`<svg xmlns="http://www.w3.org/2000/svg" width="132" height="46" viewBox="0 0 132 46">`)
	sb.WriteString(`<rect width="132" height="46" rx="8" fill="#eef2ff"/>`)
	for i := 0; i < 5; i++ {
		x1, y1, x2, y2 := randInt(0, 132), randInt(4, 42), randInt(0, 132), randInt(4, 42)
		sb.WriteString(fmt.Sprintf(`<line x1="%d" y1="%d" x2="%d" y2="%d" stroke="#a5b4fc" stroke-width="1.5" opacity="0.7"/>`, x1, y1, x2, y2))
	}
	colors := []string{"#312e81", "#4f46e5", "#7c3aed", "#1d4ed8", "#4338ca"}
	for i, ch := range code {
		x := 16 + i*28
		y := 32 + randInt(-5, 6)
		rot := randInt(-18, 19)
		col := colors[randInt(0, len(colors))]
		sb.WriteString(fmt.Sprintf(`<text x="%d" y="%d" fill="%s" font-family="Georgia,serif" font-size="27" font-weight="700" transform="rotate(%d %d %d)">%c</text>`,
			x, y, col, rot, x, y, ch))
	}
	for i := 0; i < 30; i++ {
		sb.WriteString(fmt.Sprintf(`<circle cx="%d" cy="%d" r="1" fill="#818cf8" opacity="0.6"/>`, randInt(2, 130), randInt(2, 44)))
	}
	sb.WriteString(`</svg>`)
	return sb.String()
}

func randInt(min, max int) int {
	if max <= min {
		return min
	}
	n, err := rand.Int(rand.Reader, big.NewInt(int64(max-min)))
	if err != nil {
		return min
	}
	return min + int(n.Int64())
}
