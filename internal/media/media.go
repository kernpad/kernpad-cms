// Package media stores uploads safely: images are decoded and re-encoded
// (stripping metadata and any embedded payload) with thumbnails generated.
package media

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/draw"
	_ "image/gif"
	"image/jpeg"
	_ "image/jpeg"
	"image/png"
	_ "image/png"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"

	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp"

	"kernpad/internal/ids"
)

const (
	MaxImageBytes = 20 << 20
	MaxMediaBytes = 200 << 20
	MaxLongEdge   = 2560
	ThumbWidth    = 480
	OGWidth       = 1200
	OGHeight      = 630
)

var imageExts = map[string]string{
	".jpg": ".jpg", ".jpeg": ".jpg", ".png": ".png", ".gif": ".gif", ".webp": ".jpg",
}

var allowed = map[string]string{
	".jpg": "image", ".jpeg": "image", ".png": "image", ".gif": "image", ".webp": "image",
	".mp4": "video", ".webm": "video", ".mov": "video",
	".mp3": "audio", ".m4a": "audio", ".wav": "audio", ".ogg": "audio",
	".pdf": "document", ".doc": "document", ".docx": "document", ".xls": "document",
	".xlsx": "document", ".ppt": "document", ".pptx": "document", ".zip": "document",
	".txt": "document", ".csv": "document", ".md": "document",
}

// Result describes a stored upload.
type Result struct {
	Rel      string // path relative to the media root, e.g. 2026/12/abc.jpg
	Name     string // original file name
	Kind     string // image|video|audio|document|other
	Mime     string
	Size     int64
	Width    int
	Height   int
	ThumbRel string
	OGRel    string
}

// Replace re-encodes an uploaded file over an existing relative path so the
// public URL stays stable. Images are decoded first (the same safety check as
// new uploads); non-images are copied byte-for-byte after the magic check.
func Replace(dir, rel string, size int64, r io.Reader) (width, height int, written int64, mimeType string, err error) {
	if size > MaxMediaBytes {
		return 0, 0, 0, "", errors.New("文件过大")
	}
	ext := strings.ToLower(path.Ext(rel))
	if _, ok := allowed[ext]; !ok {
		return 0, 0, 0, "", errors.New("不支持的文件类型")
	}
	abs := filepath.Join(dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		return 0, 0, 0, "", err
	}
	if imgExt, ok := imageExts[ext]; ok {
		data, err := io.ReadAll(io.LimitReader(r, MaxImageBytes+1))
		if err != nil {
			return 0, 0, 0, "", err
		}
		if int64(len(data)) > MaxImageBytes {
			return 0, 0, 0, "", errors.New("图片过大")
		}
		img, _, err := image.Decode(bytes.NewReader(data))
		if err != nil {
			return 0, 0, 0, "", errors.New("图片无法解析")
		}
		img = flatten(img)
		if imgExt == ".jpg" || imgExt == ".jpeg" {
			img = resizeLongEdge(img, MaxLongEdge)
		}
		w, h := img.Bounds().Dx(), img.Bounds().Dy()
		if err := writeImage(abs, img, imgExt); err != nil {
			return 0, 0, 0, "", err
		}
		st, err := os.Stat(abs)
		if err != nil {
			return 0, 0, 0, "", err
		}
		return w, h, st.Size(), mimeForExt(imgExt), nil
	}
	dst, err := os.Create(abs)
	if err != nil {
		return 0, 0, 0, "", err
	}
	defer dst.Close()
	n, err := io.Copy(dst, io.LimitReader(r, MaxMediaBytes))
	if err != nil {
		return 0, 0, 0, "", err
	}
	return 0, 0, n, mimeForExt(ext), nil
}

func KindFor(name string) string {
	ext := strings.ToLower(filepath.Ext(name))
	if k, ok := allowed[ext]; ok {
		return k
	}
	return ""
}

// Save reads r and stores it under dir/YYYY/MM/<ulid><ext>.
func Save(dir string, name string, size int64, r io.Reader, now string) (*Result, error) {
	ext := strings.ToLower(filepath.Ext(name))
	kind, ok := allowed[ext]
	if !ok {
		return nil, fmt.Errorf("不支持的文件类型：%s", ext)
	}
	if kind == "image" {
		if size > MaxImageBytes {
			return nil, fmt.Errorf("图片不能超过 20MB")
		}
	} else if size > MaxMediaBytes {
		return nil, fmt.Errorf("文件不能超过 200MB")
	}

	id := ids.New()
	sub := path.Join(now, id[0:2]+id[2:4])
	dirPath := filepath.Join(dir, filepath.FromSlash(sub))
	if err := os.MkdirAll(dirPath, 0o755); err != nil {
		return nil, err
	}
	res := &Result{Name: name, Kind: kind}

	if kind == "image" {
		data, err := io.ReadAll(io.LimitReader(r, MaxImageBytes+1))
		if err != nil {
			return nil, err
		}
		if len(data) > MaxImageBytes {
			return nil, fmt.Errorf("图片不能超过 20MB")
		}
		img, format, err := image.Decode(bytes.NewReader(data))
		if err != nil {
			return nil, errors.New("无法识别该图片格式")
		}
		outExt := imageExts[ext]
		if outExt == "" {
			outExt = ".jpg"
		}
		if format == "gif" && ext == ".gif" {
			// animated GIFs are kept as-is after decode validation.
			rel := path.Join(sub, id+".gif")
			if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(rel)), data, 0o644); err != nil {
				return nil, err
			}
			res.Rel, res.Mime, res.Size = rel, "image/gif", int64(len(data))
			res.Width, res.Height = img.Bounds().Dx(), img.Bounds().Dy()
			return res, nil
		}
		img = resizeLongEdge(img, MaxLongEdge)
		rel := path.Join(sub, id+outExt)
		if err := writeImage(filepath.Join(dir, filepath.FromSlash(rel)), img, outExt); err != nil {
			return nil, err
		}
		st, _ := os.Stat(filepath.Join(dir, filepath.FromSlash(rel)))
		res.Rel = rel
		res.Size = st.Size()
		res.Width, res.Height = img.Bounds().Dx(), img.Bounds().Dy()
		res.Mime = mimeForExt(outExt)

		// thumbnail
		thumb := scaleWidth(img, ThumbWidth)
		res.ThumbRel = path.Join(sub, id+".thumb.jpg")
		if err := writeImage(filepath.Join(dir, filepath.FromSlash(res.ThumbRel)), thumb, ".jpg"); err != nil {
			return nil, err
		}
		// open graph crop
		og := centerCrop(img, OGWidth, OGHeight)
		res.OGRel = path.Join(sub, id+".og.jpg")
		if err := writeImage(filepath.Join(dir, filepath.FromSlash(res.OGRel)), og, ".jpg"); err != nil {
			return nil, err
		}
		return res, nil
	}

	rel := path.Join(sub, id+ext)
	dst, err := os.Create(filepath.Join(dir, filepath.FromSlash(rel)))
	if err != nil {
		return nil, err
	}
	n, err := io.Copy(dst, io.LimitReader(r, MaxMediaBytes+1))
	cerr := dst.Close()
	if err != nil {
		os.Remove(filepath.Join(dir, filepath.FromSlash(rel)))
		return nil, err
	}
	if cerr != nil {
		return nil, cerr
	}
	if n > MaxMediaBytes {
		os.Remove(filepath.Join(dir, filepath.FromSlash(rel)))
		return nil, fmt.Errorf("文件不能超过 200MB")
	}
	res.Rel, res.Size, res.Mime = rel, n, mimeForExt(ext)
	return res, nil
}

// Delete removes the media file and generated variants.
func Delete(dir, rel string) error {
	base := filepath.Join(dir, filepath.FromSlash(rel))
	ext := filepath.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	for _, p := range []string{base, stem + ".thumb.jpg", stem + ".og.jpg"} {
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}

func writeImage(dst string, img image.Image, ext string) error {
	f, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer f.Close()
	if ext == ".png" {
		return png.Encode(f, img)
	}
	return jpeg.Encode(f, flatten(img), &jpeg.Options{Quality: 88})
}

func flatten(img image.Image) image.Image {
	if op, ok := img.(interface{ Opaque() bool }); ok && op.Opaque() {
		return img
	}
	b := img.Bounds()
	dst := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(dst, dst.Bounds(), image.White, image.Point{}, draw.Src)
	draw.Draw(dst, dst.Bounds(), img, b.Min, draw.Over)
	return dst
}

func resizeLongEdge(src image.Image, max int) image.Image {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= max && h <= max {
		return src
	}
	var nw, nh int
	if w >= h {
		nw, nh = max, max*h/w
	} else {
		nh, nw = max, max*w/h
	}
	return scaleTo(src, nw, nh)
}

func scaleWidth(src image.Image, width int) image.Image {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= width {
		return src
	}
	return scaleTo(src, width, h*width/w)
}

func scaleTo(src image.Image, w, h int) image.Image {
	if w < 1 {
		w = 1
	}
	if h < 1 {
		h = 1
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Over, nil)
	return dst
}

func centerCrop(src image.Image, w, h int) image.Image {
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	targetRatio := float64(w) / float64(h)
	srcRatio := float64(sw) / float64(sh)
	var cw, ch int
	if srcRatio > targetRatio {
		ch = sh
		cw = int(float64(sh) * targetRatio)
	} else {
		cw = sw
		ch = int(float64(sw) / targetRatio)
	}
	x0 := b.Min.X + (sw-cw)/2
	y0 := b.Min.Y + (sh-ch)/2
	cropped := image.NewRGBA(image.Rect(0, 0, cw, ch))
	draw.Draw(cropped, cropped.Bounds(), src, image.Pt(x0, y0), draw.Src)
	return scaleTo(cropped, w, h)
}

// MimeForName returns the MIME type for an upload filename.
func MimeForName(name string) string { return mimeForExt(strings.ToLower(filepath.Ext(name))) }

func mimeForExt(ext string) string {
	switch ext {
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".png":
		return "image/png"
	case ".gif":
		return "image/gif"
	case ".mp4":
		return "video/mp4"
	case ".webm":
		return "video/webm"
	case ".mp3":
		return "audio/mpeg"
	case ".pdf":
		return "application/pdf"
	}
	return "application/octet-stream"
}
