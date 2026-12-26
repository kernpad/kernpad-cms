package server

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"kernpad/internal/storage"
)

// runPITRWALMirror copies WAL PITR generations to the configured off-site
// backup mirror directory and, when backup.remote=1, to the S3-compatible
// bucket. This addresses the single-host failure boundary of the local archive:
// the primary WAL files still live under data/backups/pitr/wal, while a copy
// is continuously shipped to `ops.backup_mirror/pitr/wal/` and/or
// `<backup.prefix>/pitr/wal/` in object storage.
func (s *Server) runPITRWALMirror(ctx context.Context) {
	if !s.DB.IsSQLite() {
		return
	}
	st := s.Store.Settings(ctx)
	mirrorDir := strings.TrimSpace(st["ops.backup_mirror"])
	cfg := storage.FromSettings(st)
	useS3 := st["backup.remote"] == "1" && cfg.Ready()
	if mirrorDir == "" && !useS3 {
		return
	}
	interval := 30
	if v, err := strconv.Atoi(strings.TrimSpace(st["ops.pitr_wal_mirror_seconds"])); err == nil && v >= 5 && v <= 3600 {
		interval = v
	}
	s.pitrMirrorMu.Lock()
	last := s.pitrMirrorAt
	s.pitrMirrorMu.Unlock()
	if !last.IsZero() && time.Since(last) < time.Duration(interval)*time.Second {
		return
	}
	if err := s.mirrorPITRWAL(ctx, mirrorDir, cfg, useS3, st); err != nil {
		s.pitrMirrorMu.Lock()
		s.pitrMirrorErr = err.Error()
		s.pitrMirrorMu.Unlock()
		if s.Logger != nil {
			s.Logger.Warn("pitr wal mirror failed", "err", err)
		}
		return
	}
}

func (s *Server) mirrorPITRWAL(ctx context.Context, mirrorDir string, cfg storage.Config, useS3 bool, st map[string]string) error {
	_ = s.capturePITRWAL(ctx)
	s.pitrWALMu.Lock()
	if err := s.loadPITRWALStateLocked(); err != nil {
		s.pitrWALMu.Unlock()
		return err
	}
	files := []string{"state.json"}
	if s.pitrWAL != nil {
		for _, g := range s.pitrWAL.Generations {
			if g == nil {
				continue
			}
			files = append(files, g.BaseFile, g.ArchiveFile, g.CommitsFile)
		}
	}
	s.pitrWALMu.Unlock()

	s.pitrMirrorMu.Lock()
	if s.pitrMirrorSeen == nil {
		s.pitrMirrorSeen = map[string]string{}
	}
	s.pitrMirrorMu.Unlock()
	prefix := strings.Trim(strings.TrimSpace(st["backup.prefix"]), "/")
	if prefix == "" {
		prefix = "backups/kernpad"
	}
	var firstErr error
	copied := 0
	for _, name := range files {
		if strings.ContainsAny(name, `/\`) || name == "" {
			continue
		}
		src := filepath.Join(s.pitrWALDir(), name)
		info, err := os.Stat(src)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		stamp := strconv.FormatInt(info.Size(), 10) + ":" + strconv.FormatInt(info.ModTime().UnixNano(), 10)
		s.pitrMirrorMu.Lock()
		seen := s.pitrMirrorSeen[name]
		s.pitrMirrorMu.Unlock()
		if seen == stamp {
			continue
		}
		if mirrorDir != "" {
			if _, err := mirrorBackup(src, filepath.Join(mirrorDir, "pitr", "wal"), name); err != nil {
				if firstErr == nil {
					firstErr = fmt.Errorf("local mirror %s: %w", name, err)
				}
				continue
			}
		}
		if useS3 {
			key := prefix + "/pitr/wal/" + name
			if err := cfg.PutFile(ctx, key, "application/octet-stream", src); err != nil {
				if firstErr == nil {
					firstErr = fmt.Errorf("s3 mirror %s: %w", name, err)
				}
				continue
			}
		}
		s.pitrMirrorMu.Lock()
		if s.pitrMirrorSeen == nil {
			s.pitrMirrorSeen = map[string]string{}
		}
		s.pitrMirrorSeen[name] = stamp
		s.pitrMirrorMu.Unlock()
		copied++
	}
	if firstErr != nil {
		return firstErr
	}
	s.pitrMirrorMu.Lock()
	s.pitrMirrorAt = time.Now()
	s.pitrMirrorErr = ""
	s.pitrMirrorCount += copied
	s.pitrMirrorMu.Unlock()
	return nil
}

func (s *Server) pitrWALMirrorStats() map[string]any {
	st := s.Store.Settings(context.Background())
	mirrorDir := strings.TrimSpace(st["ops.backup_mirror"])
	cfg := storage.FromSettings(st)
	useS3 := st["backup.remote"] == "1" && cfg.Ready()
	s.pitrMirrorMu.Lock()
	defer s.pitrMirrorMu.Unlock()
	out := map[string]any{
		"enabled":    mirrorDir != "" || useS3,
		"directory":  mirrorDir,
		"s3":         useS3,
		"files":      s.pitrMirrorCount,
		"last_error": s.pitrMirrorErr,
	}
	if !s.pitrMirrorAt.IsZero() {
		out["last_success"] = s.pitrMirrorAt.Format(time.RFC3339)
	}
	return out
}
