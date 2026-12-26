package server

import (
	"context"
	"fmt"
	"strings"

	"kernpad/internal/media"
	"kernpad/internal/storage"
)

// deriveMedia generates WebP + thumbnail objects for a directly uploaded file
// and stores them next to the original key (<key>.webp, <key>.thumb.jpg).
func (s *Server) deriveMedia(ctx context.Context, mediaID string) error {
	m, err := s.Store.MediaByID(ctx, mediaID)
	if err != nil {
		return err
	}
	cfg := storage.FromSettings(s.Store.Settings(ctx))
	if !cfg.Ready() {
		return nil
	}
	prefix := strings.Trim(cfg.PathPrefix, "/")
	if prefix != "" && !strings.HasPrefix(m.Path, prefix+"/") {
		return nil
	}
	if media.KindFor(m.Name) != "image" {
		return nil
	}
	data, _, err := cfg.GetObject(ctx, m.Path)
	if err != nil {
		return fmt.Errorf("下载对象失败: %w", err)
	}
	d, err := media.BuildDerivatives(data)
	if err != nil {
		return err
	}
	if err := cfg.PutObject(ctx, m.Path+".webp", "image/webp", d.WebP); err != nil {
		return fmt.Errorf("上传 webp 失败: %w", err)
	}
	if err := cfg.PutObject(ctx, m.Path+".thumb.jpg", "image/jpeg", d.ThumbJPEG); err != nil {
		return fmt.Errorf("上传缩略图失败: %w", err)
	}
	s.Logger.Info("media derived", "media", mediaID, "width", d.Width, "height", d.Height)
	return nil
}
