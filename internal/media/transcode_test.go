package media

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestTranscodeRequiresFFmpeg(t *testing.T) {
	if FFmpegAvailable() {
		t.Skip("ffmpeg is installed; error path not applicable")
	}
	_, err := TranscodeVideo(context.Background(), filepath.Join(t.TempDir(), "a.mp4"))
	if err == nil || !strings.Contains(err.Error(), "ffmpeg") {
		t.Fatalf("want ffmpeg error, got %v", err)
	}
}

func TestTranscodeRealVideo(t *testing.T) {
	if !FFmpegAvailable() {
		t.Skip("ffmpeg not installed")
	}
	dir := t.TempDir()
	src := filepath.Join(dir, "clip.mp4")
	// One second of testsrc, generated with ffmpeg itself.
	cmd := exec.Command("ffmpeg", "-y", "-f", "lavfi", "-i", "testsrc=size=320x240:rate=15", "-t", "1", src)
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Skipf("cannot synthesize fixture: %v %s", err, b)
	}
	res, err := TranscodeVideo(context.Background(), src)
	if err != nil {
		t.Fatalf("transcode: %v", err)
	}
	if fi, err := os.Stat(res.Video); err != nil || fi.Size() == 0 {
		t.Fatalf("video output missing: %v", err)
	}
}
