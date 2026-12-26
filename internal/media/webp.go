package media

import (
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/HugoSmits86/nativewebp"
)

// WebPCachePath returns the derivative path for a source image. The derivative
// lives beside the original with a .webp suffix so a stale one is easy to
// detect and replace.
func WebPCachePath(src string) string {
	return src + ".webp"
}

// WebPSource reports whether the file extension is one we can transcode.
func WebPSource(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".jpg", ".jpeg", ".png":
		return true
	}
	return false
}

// webpFlight coalesces concurrent transcodes of the same derivative. A burst of
// first visits (for example a feed reader hitting a post) must not encode the
// same image N times.
type webpFlight struct {
	done chan struct{}
	st   os.FileInfo
	err  error
}

var (
	flights     sync.Map // dst -> *webpFlight
	flightMu    sync.Mutex
	webpEncodes int64 // test hook: number of actual encode attempts
)

// EnsureWebP transcodes src into a WebP derivative at dst when missing or
// older than the source. Encoding is pure Go (VP8L), so no system libwebp is
// required at runtime. Concurrent callers for one dst share a single encode.
func EnsureWebP(src, dst string) (os.FileInfo, error) {
	if st, ok := freshWebP(src, dst); ok {
		return st, nil
	}
	flightMu.Lock()
	if v, ok := flights.Load(dst); ok {
		f := v.(*webpFlight)
		flightMu.Unlock()
		<-f.done
		if f.err == nil {
			if st, ok := freshWebP(src, dst); ok {
				return st, nil
			}
		}
		return f.st, f.err
	}
	f := &webpFlight{done: make(chan struct{})}
	flights.Store(dst, f)
	flightMu.Unlock()

	f.st, f.err = ensureWebPLocked(src, dst)
	flights.Delete(dst)
	close(f.done)
	return f.st, f.err
}

// freshWebP reports a usable derivative that is not older than its source.
func freshWebP(src, dst string) (os.FileInfo, bool) {
	st, err := os.Stat(dst)
	if err != nil {
		return nil, false
	}
	si, serr := os.Stat(src)
	if serr != nil || st.ModTime().Before(si.ModTime()) {
		return nil, false
	}
	return st, true
}

func ensureWebPLocked(src, dst string) (os.FileInfo, error) {
	if st, ok := freshWebP(src, dst); ok {
		return st, nil
	}
	atomic.AddInt64(&webpEncodes, 1)
	f, err := os.Open(src)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	img, _, err := image.Decode(f)
	if err != nil {
		return nil, fmt.Errorf("解码图片失败: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return nil, err
	}
	tmp := dst + ".tmp-" + fmt.Sprint(time.Now().UnixNano())
	out, err := os.Create(tmp)
	if err != nil {
		return nil, err
	}
	encErr := nativewebp.Encode(out, img, nil)
	closeErr := out.Close()
	if encErr != nil {
		os.Remove(tmp)
		return nil, encErr
	}
	if closeErr != nil {
		os.Remove(tmp)
		return nil, closeErr
	}
	if err := os.Rename(tmp, dst); err != nil {
		os.Remove(tmp)
		return nil, err
	}
	return os.Stat(dst)
}
