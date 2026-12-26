package media

import "os/exec"

// FFmpegAvailable reports whether an ffmpeg binary is on PATH. Video
// transcoding is optional and never required for the rest of the media
// pipeline; callers should surface a clear "install ffmpeg" message instead of
// failing silently.
func FFmpegAvailable() bool {
	_, err := exec.LookPath("ffmpeg")
	return err == nil
}
