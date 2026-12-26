package media

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
)

func writeTestPNG(t *testing.T, path string) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 48, 32))
	for y := 0; y < 32; y++ {
		for x := 0; x < 48; x++ {
			img.Set(x, y, color.RGBA{uint8(x * 5), uint8(y * 8), 200, 255})
		}
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
}

func TestEnsureWebPEncodesOnceUnderConcurrency(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "a.png")
	dst := WebPCachePath(src)
	writeTestPNG(t, src)

	atomic.StoreInt64(&webpEncodes, 0)
	var wg sync.WaitGroup
	errs := make(chan error, 12)
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			st, err := EnsureWebP(src, dst)
			if err != nil {
				errs <- err
				return
			}
			if st == nil || st.Size() == 0 {
				errs <- os.ErrInvalid
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent EnsureWebP: %v", err)
	}
	if got := atomic.LoadInt64(&webpEncodes); got != 1 {
		t.Fatalf("encoded %d times, want 1", got)
	}
	if _, err := os.Stat(dst); err != nil {
		t.Fatalf("derivative missing: %v", err)
	}
}

func TestEnsureWebPReusesFreshDerivative(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "b.png")
	dst := WebPCachePath(src)
	writeTestPNG(t, src)
	if _, err := EnsureWebP(src, dst); err != nil {
		t.Fatal(err)
	}
	atomic.StoreInt64(&webpEncodes, 0)
	if _, err := EnsureWebP(src, dst); err != nil {
		t.Fatal(err)
	}
	if got := atomic.LoadInt64(&webpEncodes); got != 0 {
		t.Fatalf("re-encoded fresh derivative %d times", got)
	}
}

func TestWebPSource(t *testing.T) {
	cases := map[string]bool{".jpg": true, ".JPEG": true, ".png": true, ".gif": false, ".webp": false}
	for ext, want := range cases {
		if got := WebPSource("x" + ext); got != want {
			t.Fatalf("WebPSource(%s)=%v want %v", ext, got, want)
		}
	}
}
