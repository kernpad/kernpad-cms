package server

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// errPITRRestoreBusy is returned when a live restore is in progress; the
// second-level snapshot worker simply skips that tick.
var errPITRRestoreBusy = errors.New("restore in progress")

func (s *Server) pitrSecondDir() string {
	dir := filepath.Join(s.pitrDir(), "seconds")
	_ = ensureDir(dir)
	return dir
}

func (s *Server) pitrSecondConfig(ctx context.Context) (enabled bool, interval time.Duration, keep int, keepFor time.Duration) {
	st := s.Store.Settings(ctx)
	enabled = s.DB.IsSQLite() && st["ops.pitr_second_enabled"] != "0"
	secs, _ := strconv.Atoi(strings.TrimSpace(st["ops.pitr_second_interval_seconds"]))
	if secs < 1 {
		secs = 1
	}
	if secs > 60 {
		secs = 60
	}
	interval = time.Duration(secs) * time.Second
	keep, _ = strconv.Atoi(strings.TrimSpace(st["ops.pitr_second_keep"]))
	if keep <= 0 {
		keep = 90
	}
	if keep < 5 {
		keep = 5
	}
	if keep > 3600 {
		keep = 3600
	}
	minutes, _ := strconv.Atoi(strings.TrimSpace(st["ops.pitr_second_keep_minutes"]))
	if minutes <= 0 {
		minutes = 5
	}
	if minutes > 1440 {
		minutes = 1440
	}
	keepFor = time.Duration(minutes) * time.Minute
	return
}

type pitrSecondItem struct {
	File      string    `json:"file"`
	Size      int64     `json:"size"`
	CreatedAt time.Time `json:"created_at"`
}

func (s *Server) listPITRSeconds() []pitrSecondItem {
	dir := s.pitrSecondDir()
	entries, err := os.ReadDir(dir)
	if err != nil {
		return []pitrSecondItem{}
	}
	out := make([]pitrSecondItem, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".db") || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		at := info.ModTime()
		stem := strings.TrimSuffix(strings.TrimPrefix(e.Name(), "pitr-second-"), ".db")
		if t, perr := time.ParseInLocation("20060102-150405.000", stem, time.Local); perr == nil {
			at = t
		}
		out = append(out, pitrSecondItem{File: e.Name(), Size: info.Size(), CreatedAt: at})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out
}

func (s *Server) prunePITRSeconds(ctx context.Context, dir string) {
	_, _, keep, keepFor := s.pitrSecondConfig(ctx)
	items := s.listPITRSeconds()
	cutoff := time.Now().Add(-keepFor)
	for i, it := range items {
		if i < keep && it.CreatedAt.After(cutoff) {
			continue
		}
		_ = os.Remove(filepath.Join(dir, it.File))
	}
}

// runPITRSecondSnapshot creates one consistent SQLite snapshot without
// blocking normal readers (VACUUM INTO) and atomically publishes it under a
// millisecond-stamped name. Only one snapshot is kept per interval and the
// ring is bounded by both count and age.
func (s *Server) runPITRSecondSnapshot(ctx context.Context) (string, int64, error) {
	enabled, interval, _, _ := s.pitrSecondConfig(ctx)
	if !enabled {
		return "", 0, errors.New("秒级 PITR 已关闭或当前不是 SQLite")
	}
	if !s.restoreMu.TryLock() {
		return "", 0, errPITRRestoreBusy
	}
	defer s.restoreMu.Unlock()
	dir := s.pitrSecondDir()
	now := time.Now()
	name := "pitr-second-" + now.Format("20060102-150405.000") + ".db"
	tmp := filepath.Join(dir, ".tmp-"+idsForFile())
	if err := s.DB.BackupTo(ctx, tmp); err != nil {
		_ = os.Remove(tmp)
		return "", 0, err
	}
	final := filepath.Join(dir, name)
	if err := os.Rename(tmp, final); err != nil {
		_ = os.Remove(tmp)
		return "", 0, err
	}
	_ = s.Store.SetSettings(ctx, map[string]string{
		"ops.pitr_second_last":      now.Format(time.RFC3339),
		"ops.pitr_second_last_file": name,
	})
	s.prunePITRSeconds(ctx, dir)
	info, _ := os.Stat(final)
	var size int64
	if info != nil {
		size = info.Size()
	}
	_ = interval
	return name, size, nil
}

// runPITRSecondWorker checks once per second and snapshots according to the
// configured interval. It is leader-guarded through the caller loop so every
// multi-instance replica does not write the same database concurrently.
func (s *Server) runPITRSecondCheck(ctx context.Context) {
	enabled, interval, _, _ := s.pitrSecondConfig(ctx)
	if !enabled || !s.leaderAllowed(ctx) {
		return
	}
	st := s.Store.Settings(ctx)
	if last, err := time.Parse(time.RFC3339, strings.TrimSpace(st["ops.pitr_second_last"])); err == nil && time.Since(last) < interval {
		return
	}
	runCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if _, _, err := s.runPITRSecondSnapshot(runCtx); err != nil && !errors.Is(err, errPITRRestoreBusy) && s.Logger != nil {
		s.Logger.Warn("second-level pitr snapshot failed", "err", err)
	}
}

func idsForFile() string {
	return strconv.FormatInt(time.Now().UnixNano(), 36)
}
