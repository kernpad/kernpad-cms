package media

import (
	"fmt"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
)

// CropCache renders a centre-cropped JPEG derivative at the requested size and
// caches it next to the source. Sizes are clamped to a safe range so a hostile
// query string cannot exhaust memory.
func CropCache(src string, w, h int) (string, os.FileInfo, error) {
	if w < 16 {
		w = 16
	}
	if h < 16 {
		h = 16
	}
	if w > 2000 {
		w = 2000
	}
	if h > 2000 {
		h = 2000
	}
	dst := fmt.Sprintf("%s.crop-%dx%d.jpg", src, w, h)
	if st, err := os.Stat(dst); err == nil && st.Size() > 0 {
		if srcInfo, serr := os.Stat(src); serr == nil && st.ModTime().After(srcInfo.ModTime()) {
			return dst, st, nil
		}
	}
	f, err := os.Open(src)
	if err != nil {
		return "", nil, err
	}
	img, err := DecodeImage(f)
	f.Close()
	if err != nil {
		return "", nil, err
	}
	out := centerCrop(img, w, h)
	tmp := dst + ".tmp"
	of, err := os.Create(tmp)
	if err != nil {
		return "", nil, err
	}
	if err := jpeg.Encode(of, out, &jpeg.Options{Quality: 86}); err != nil {
		of.Close()
		os.Remove(tmp)
		return "", nil, err
	}
	if err := of.Close(); err != nil {
		os.Remove(tmp)
		return "", nil, err
	}
	if err := os.Rename(tmp, dst); err != nil {
		os.Remove(tmp)
		return "", nil, err
	}
	st, err := os.Stat(dst)
	if err != nil {
		return "", nil, err
	}
	return filepath.Clean(dst), st, nil
}

var _ = image.Rect
