package media

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// TranscodeResult describes the outputs of one video transcode.
type TranscodeResult struct {
	Video string // absolute path of the 720p mp4
	Cover string // absolute path of the jpg cover (may be empty)
	Bytes int64
}

// TranscodeVideo converts src to a 720p H.264 mp4 and grabs a cover frame.
// It requires ffmpeg on PATH; callers should check FFmpegAvailable first
// (this function returns a friendly error otherwise).
func TranscodeVideo(ctx context.Context, src string) (TranscodeResult, error) {
	if !FFmpegAvailable() {
		return TranscodeResult{}, fmt.Errorf("ffmpeg 未安装：请先安装 ffmpeg 并确保在 PATH 中")
	}
	base := strings.TrimSuffix(src, filepath.Ext(src))
	out := base + ".720.mp4"
	cover := base + ".cover.jpg"

	ctx, cancel := context.WithTimeout(ctx, 20*time.Minute)
	defer cancel()

	videoArgs := []string{
		"-y", "-hide_banner", "-loglevel", "error",
		"-i", src,
		"-vf", "scale='min(1280,iw)':-2",
		"-c:v", "libx264", "-preset", "veryfast", "-crf", "23",
		"-c:a", "aac", "-b:a", "128k",
		"-movflags", "+faststart",
		out,
	}
	if b, err := exec.CommandContext(ctx, "ffmpeg", videoArgs...).CombinedOutput(); err != nil {
		return TranscodeResult{}, fmt.Errorf("ffmpeg 转码失败: %v: %s", err, tail(string(b), 400))
	}

	// Cover frame: first second (or the first frame for very short clips).
	coverArgs := []string{
		"-y", "-hide_banner", "-loglevel", "error",
		"-ss", "00:00:01", "-i", src,
		"-frames:v", "1", "-vf", "scale='min(1280,iw)':-2", "-q:v", "3",
		cover,
	}
	if b, err := exec.CommandContext(ctx, "ffmpeg", coverArgs...).CombinedOutput(); err != nil {
		_ = os.Remove(cover)
		cover = ""
		_ = b // cover is best effort; video is the deliverable
	}

	st, err := os.Stat(out)
	if err != nil {
		return TranscodeResult{}, fmt.Errorf("转码产物不可读: %w", err)
	}
	return TranscodeResult{Video: out, Cover: cover, Bytes: st.Size()}, nil
}

func tail(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) <= n {
		return s
	}
	return "…" + s[len(s)-n:]
}
