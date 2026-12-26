package server

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"kernpad/internal/media"
	"kernpad/internal/model"
)

// enqueueTranscode schedules a video transcode for a freshly uploaded file.
// Only local files are handled; object-storage uploads are skipped by design.
func (s *Server) enqueueTranscode(ctx context.Context, m *model.Media) {
	if m == nil || media.KindFor(m.Name) != "video" || s.Store == nil {
		return
	}
	st := s.Store.Settings(ctx)
	if st["media.transcode"] != "1" {
		return
	}
	if _, err := s.Store.CreateJob(ctx, "media.transcode", map[string]any{"id": m.ID}, time.Now().UTC()); err != nil {
		s.Logger.Warn("enqueue transcode failed", "media", m.ID, "err", err)
	}
}

// transcodeMedia runs one ffmpeg pass and swaps the media row to the 720p file.
func (s *Server) transcodeMedia(ctx context.Context, id string) error {
	m, err := s.Store.MediaByID(ctx, id)
	if err != nil {
		return fmt.Errorf("读取媒体失败：%w", err)
	}
	if media.KindFor(m.Name) != "video" {
		return errors.New("不是视频文件")
	}
	if !media.FFmpegAvailable() {
		return errors.New("ffmpeg 未安装：请先安装 ffmpeg 并确保在 PATH 中")
	}
	src := filepath.Join(s.Cfg.MediaDir, filepath.FromSlash(m.Path))
	res, err := media.TranscodeVideo(ctx, src)
	if err != nil {
		return err
	}
	rel, err := filepath.Rel(s.Cfg.MediaDir, res.Video)
	if err != nil {
		return fmt.Errorf("转码产物路径异常：%w", err)
	}
	rel = filepath.ToSlash(rel)
	if err := s.Store.UpdateMediaPath(ctx, m.ID, rel, res.Bytes, "video/mp4"); err != nil {
		return fmt.Errorf("更新媒体记录失败：%w", err)
	}
	s.Logger.Info("video transcoded", "media", m.ID, "path", rel, "bytes", res.Bytes, "cover", res.Cover)
	return nil
}
