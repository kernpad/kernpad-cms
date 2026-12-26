package server

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// SQLite-native WAL point-in-time recovery.
//
// SQLite's automatic WAL checkpointing is disabled for Kernpad's connection
// pool (wal_autocheckpoint(0)); this server archives every complete WAL frame
// after a standalone base snapshot and records transaction commit boundaries
// (frames whose database-size field is non-zero). Restoring copies the base
// snapshot and replays page frames up to a commit boundary, reconstructing the
// database state at that transaction without relying on row-level triggers.
//
// Timestamp granularity is the archive poll interval (50ms); transactions are
// always captured whole and in commit order.

var errPITRWALReset = errors.New("sqlite wal was reset")

const (
	pitrWALPollInterval = 50 * time.Millisecond
	pitrWALMaxBytes     = 32 << 20
	pitrWALRotateAfter  = 15 * time.Minute
)

type pitrWALGeneration struct {
	ID          string `json:"id"`
	BaseFile    string `json:"base_file"`
	ArchiveFile string `json:"archive_file"`
	CommitsFile string `json:"commits_file"`
	BaseTimeMs  int64  `json:"base_time_ms"`
	PageSize    uint32 `json:"page_size"`
	Salt1       uint32 `json:"salt1"`
	Salt2       uint32 `json:"salt2"`
	Frames      int    `json:"frames"`
	Bytes       int64  `json:"bytes"`
	CommitCount int    `json:"commit_count"`
	LastTimeMs  int64  `json:"last_time_ms"`
}

type pitrWALCommit struct {
	Seq      int    `json:"seq"`
	TimeMs   int64  `json:"time_ms"`
	FrameEnd int    `json:"frame_end"`
	DBSize   uint32 `json:"db_size"`
}

type pitrWALState struct {
	Current     string               `json:"current"`
	Generations []*pitrWALGeneration `json:"generations"`
}

func (s *Server) pitrWALDir() string {
	dir := filepath.Join(s.pitrDir(), "wal")
	_ = ensureDir(dir)
	return dir
}

func (s *Server) pitrWALStatePath() string {
	return filepath.Join(s.pitrWALDir(), "state.json")
}

func (s *Server) loadPITRWALStateLocked() error {
	if s.pitrWAL != nil {
		return nil
	}
	b, err := os.ReadFile(s.pitrWALStatePath())
	if err != nil {
		if os.IsNotExist(err) {
			s.pitrWAL = &pitrWALState{}
			return nil
		}
		return err
	}
	var st pitrWALState
	if err := json.Unmarshal(b, &st); err != nil {
		_ = os.Rename(s.pitrWALStatePath(), s.pitrWALStatePath()+".corrupt-"+strconv.FormatInt(time.Now().Unix(), 10))
		s.pitrWAL = &pitrWALState{}
		return nil
	}
	s.pitrWAL = &st
	return nil
}

func (s *Server) savePITRWALStateLocked() error {
	if s.pitrWAL == nil {
		return nil
	}
	b, err := json.MarshalIndent(s.pitrWAL, "", " ")
	if err != nil {
		return err
	}
	tmp := s.pitrWALStatePath() + ".tmp-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.pitrWALStatePath())
}

func (s *Server) pitrWALCurrentLocked() *pitrWALGeneration {
	if s.pitrWAL == nil {
		return nil
	}
	for _, g := range s.pitrWAL.Generations {
		if g != nil && g.ID == s.pitrWAL.Current {
			return g
		}
	}
	return nil
}

// initPITRWAL prepares a fresh base snapshot and begins WAL archiving. It is
// called once at startup and after a full PITR restore, when the restored
// database becomes the new base.
func (s *Server) initPITRWAL(ctx context.Context) error {
	if !s.DB.IsSQLite() {
		return nil
	}
	s.pitrWALMu.Lock()
	defer s.pitrWALMu.Unlock()
	if err := s.loadPITRWALStateLocked(); err != nil {
		return err
	}
	return s.rotatePITRWALLocked(ctx)
}

// rotatePITRWALLocked flushes the WAL and creates a new standalone base
// snapshot. The caller should capture the current WAL before calling when the
// old generation is still needed; at startup the checkpoint itself folds old
// frames into the new base.
func (s *Server) rotatePITRWALLocked(ctx context.Context) error {
	if err := s.loadPITRWALStateLocked(); err != nil {
		return err
	}
	rows, err := s.DB.QueryContext(ctx, `PRAGMA wal_checkpoint(TRUNCATE)`)
	if err != nil {
		return fmt.Errorf("wal checkpoint: %w", err)
	}
	var busy, logPages, checkpointed int
	if rows.Next() {
		err = rows.Scan(&busy, &logPages, &checkpointed)
	}
	if cerr := rows.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return fmt.Errorf("wal checkpoint result: %w", err)
	}
	// With TRUNCATE, logPages > 0 means a reader prevented the reset.
	if busy != 0 || logPages != 0 {
		return fmt.Errorf("wal checkpoint busy (busy=%d log=%d checkpointed=%d)", busy, logPages, checkpointed)
	}
	dir := s.pitrWALDir()
	now := time.Now()
	id := now.Format("20060102-150405") + "-" + idsForFile()
	baseFile := "base-" + id + ".db"
	archiveFile := "wal-" + id + ".bin"
	commitsFile := "commits-" + id + ".jsonl"
	basePath := filepath.Join(dir, baseFile)
	if err := s.DB.SnapshotTo(ctx, basePath); err != nil {
		_ = os.Remove(basePath)
		return fmt.Errorf("create pitr base snapshot: %w", err)
	}
	var pageSize uint32
	if err := s.DB.QueryRowContext(ctx, `PRAGMA page_size`).Scan(&pageSize); err != nil {
		_ = os.Remove(basePath)
		return err
	}
	for _, name := range []string{archiveFile, commitsFile} {
		if f, cerr := os.Create(filepath.Join(dir, name)); cerr == nil {
			_ = f.Close()
		}
	}
	gen := &pitrWALGeneration{
		ID: id, BaseFile: baseFile, ArchiveFile: archiveFile, CommitsFile: commitsFile,
		BaseTimeMs: now.UnixMilli(), PageSize: pageSize,
	}
	s.pitrWAL.Generations = append(s.pitrWAL.Generations, gen)
	s.pitrWAL.Current = id
	if err := s.savePITRWALStateLocked(); err != nil {
		return err
	}
	s.prunePITRWALLocked(ctx)
	return nil
}

// capturePITRWALLocked archives all complete new WAL frames. It returns true
// when the WAL was reset/replaced and a fresh generation is needed.
func (s *Server) capturePITRWALLocked(ctx context.Context) (bool, error) {
	if err := s.loadPITRWALStateLocked(); err != nil {
		return false, err
	}
	gen := s.pitrWALCurrentLocked()
	if gen == nil {
		return false, nil
	}
	walPath := s.Cfg.DBPath + "-wal"
	f, err := os.Open(walPath)
	if err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return false, err
	}
	if info.Size() < 32 {
		return false, nil
	}
	header := make([]byte, 32)
	if _, err := io.ReadFull(f, header); err != nil {
		return false, err
	}
	magic := binary.BigEndian.Uint32(header[0:4])
	if magic != 0x377f0682 && magic != 0x377f0683 {
		return false, fmt.Errorf("unexpected sqlite wal magic 0x%x", magic)
	}
	pageSize := binary.BigEndian.Uint32(header[8:12])
	if pageSize < 512 || pageSize > 65536 || pageSize&(pageSize-1) != 0 {
		return false, fmt.Errorf("unexpected sqlite wal page size %d", pageSize)
	}
	salt1 := binary.BigEndian.Uint32(header[16:20])
	salt2 := binary.BigEndian.Uint32(header[20:24])
	if gen.PageSize == 0 {
		gen.PageSize = pageSize
	} else if gen.PageSize != pageSize {
		return true, nil
	}
	if gen.Salt1 == 0 && gen.Salt2 == 0 {
		gen.Salt1, gen.Salt2 = salt1, salt2
	} else if gen.Salt1 != salt1 || gen.Salt2 != salt2 {
		return true, nil
	}
	frameSize := int64(24 + gen.PageSize)
	archived := int64(gen.Frames) * frameSize
	if info.Size() < 32+archived {
		return true, nil
	}
	avail := int(info.Size()-32-archived) / int(frameSize)
	if avail <= 0 {
		return false, nil
	}
	if _, err := f.Seek(32+archived, io.SeekStart); err != nil {
		return false, err
	}
	raw := make([]byte, avail*int(frameSize))
	if _, err := io.ReadFull(f, raw); err != nil {
		return false, err
	}
	// Only append frames matching the WAL header salt. Every complete frame
	// in a valid WAL carries the same salt pair.
	validFrames := 0
	for i := 0; i < avail; i++ {
		off := i * int(frameSize)
		fs1 := binary.BigEndian.Uint32(raw[off+8 : off+12])
		fs2 := binary.BigEndian.Uint32(raw[off+12 : off+16])
		if fs1 != salt1 || fs2 != salt2 {
			break
		}
		validFrames++
	}
	if validFrames == 0 {
		return false, nil
	}
	archPath := filepath.Join(s.pitrWALDir(), gen.ArchiveFile)
	af, err := os.OpenFile(archPath, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o600)
	if err != nil {
		return false, err
	}
	_, werr := af.Write(raw[:validFrames*int(frameSize)])
	cerr := af.Close()
	if werr != nil {
		return false, werr
	}
	if cerr != nil {
		return false, cerr
	}
	nowMs := time.Now().UnixMilli()
	commitPath := filepath.Join(s.pitrWALDir(), gen.CommitsFile)
	cf, err := os.OpenFile(commitPath, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o600)
	if err != nil {
		return false, err
	}
	for i := 0; i < validFrames; i++ {
		off := i * int(frameSize)
		dbSize := binary.BigEndian.Uint32(raw[off+4 : off+8])
		gen.Frames++
		if dbSize == 0 {
			continue
		}
		gen.CommitCount++
		gen.LastTimeMs = nowMs
		c := pitrWALCommit{Seq: gen.CommitCount, TimeMs: nowMs, FrameEnd: gen.Frames, DBSize: dbSize}
		line, _ := json.Marshal(c)
		if _, err := cf.Write(append(line, '\n')); err != nil {
			cf.Close()
			return false, err
		}
	}
	if cerr := cf.Close(); cerr != nil {
		return false, cerr
	}
	gen.Bytes = int64(gen.Frames) * frameSize
	if err := s.savePITRWALStateLocked(); err != nil {
		return false, err
	}
	_ = ctx
	return false, nil
}

// capturePITRWAL takes a consistent archive step, rotating automatically when
// the WAL was reset by an external checkpoint or process restart.
func (s *Server) capturePITRWAL(ctx context.Context) error {
	s.pitrWALMu.Lock()
	defer s.pitrWALMu.Unlock()
	reset, err := s.capturePITRWALLocked(ctx)
	if err != nil {
		return err
	}
	if reset {
		if err := s.rotatePITRWALLocked(ctx); err != nil {
			return err
		}
		_, err = s.capturePITRWALLocked(ctx)
		return err
	}
	return nil
}

func (s *Server) prunePITRWALLocked(ctx context.Context) {
	if s.pitrWAL == nil {
		return
	}
	hours := 168
	if h, err := strconv.Atoi(s.Store.Settings(ctx)["ops.pitr_journal_keep_hours"]); err == nil && h >= 1 && h <= 2160 {
		hours = h
	}
	cutoff := time.Now().Add(-time.Duration(hours) * time.Hour).UnixMilli()
	dir := s.pitrWALDir()
	gens := s.pitrWAL.Generations
	keep := make([]*pitrWALGeneration, 0, len(gens))
	for i, g := range gens {
		if g == nil {
			continue
		}
		old := g.BaseTimeMs < cutoff || (len(gens) > 100 && i < len(gens)-2)
		if g.ID == s.pitrWAL.Current || !old {
			keep = append(keep, g)
			continue
		}
		_ = os.Remove(filepath.Join(dir, g.BaseFile))
		_ = os.Remove(filepath.Join(dir, g.ArchiveFile))
		_ = os.Remove(filepath.Join(dir, g.CommitsFile))
	}
	if len(keep) != len(gens) {
		s.pitrWAL.Generations = keep
		_ = s.savePITRWALStateLocked()
	}
}

func (s *Server) prunePITRWAL(ctx context.Context) {
	s.pitrWALMu.Lock()
	defer s.pitrWALMu.Unlock()
	if err := s.loadPITRWALStateLocked(); err != nil {
		return
	}
	s.prunePITRWALLocked(ctx)
}

func (s *Server) readPITRWALCommits(gen *pitrWALGeneration) ([]pitrWALCommit, error) {
	if gen == nil {
		return nil, nil
	}
	f, err := os.Open(filepath.Join(s.pitrWALDir(), gen.CommitsFile))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	defer f.Close()
	out := []pitrWALCommit{}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var c pitrWALCommit
		if err := json.Unmarshal([]byte(line), &c); err != nil {
			continue
		}
		out = append(out, c)
	}
	return out, sc.Err()
}

func (s *Server) pitrWALStats(ctx context.Context) map[string]any {
	out := map[string]any{
		"enabled": s.DB.IsSQLite(),
		"mode":    "wal", "rows": 0, "commits": 0, "tables": 0, "generations": 0,
		"base_snapshots": len(s.listPITRSeconds()),
	}
	if !s.DB.IsSQLite() {
		return out
	}
	_ = s.capturePITRWAL(ctx)
	s.pitrWALMu.Lock()
	defer s.pitrWALMu.Unlock()
	if err := s.loadPITRWALStateLocked(); err != nil || s.pitrWAL == nil {
		return out
	}
	var commits, frames int
	var oldest, newest int64
	for _, g := range s.pitrWAL.Generations {
		if g == nil {
			continue
		}
		commits += g.CommitCount
		frames += g.Frames
		if oldest == 0 || g.BaseTimeMs < oldest {
			oldest = g.BaseTimeMs
		}
		t := g.LastTimeMs
		if t == 0 {
			t = g.BaseTimeMs
		}
		if t > newest {
			newest = t
		}
	}
	out["rows"] = commits
	out["commits"] = commits
	out["wal_frames"] = frames
	out["generations"] = len(s.pitrWAL.Generations)
	out["mirror"] = s.pitrWALMirrorStats()
	if oldest > 0 {
		out["oldest"] = time.UnixMilli(oldest).Format(time.RFC3339)
	}
	if newest > 0 {
		out["newest"] = time.UnixMilli(newest).Format(time.RFC3339)
	}
	return out
}

// pitrWALSelect chooses the newest generation whose base predates target and
// returns the committed transactions up to target.
func (s *Server) pitrWALSelect(ctx context.Context, target time.Time) (*pitrWALGeneration, []pitrWALCommit, error) {
	if !s.DB.IsSQLite() {
		return nil, nil, fmt.Errorf("事务日志 PITR 仅支持 SQLite")
	}
	if err := s.capturePITRWAL(ctx); err != nil {
		return nil, nil, err
	}
	s.pitrWALMu.Lock()
	defer s.pitrWALMu.Unlock()
	if err := s.loadPITRWALStateLocked(); err != nil || s.pitrWAL == nil {
		return nil, nil, fmt.Errorf("PITR WAL 状态不可用")
	}
	var chosen *pitrWALGeneration
	for _, g := range s.pitrWAL.Generations {
		if g == nil || g.BaseTimeMs > target.UnixMilli() {
			continue
		}
		if chosen == nil || g.BaseTimeMs > chosen.BaseTimeMs {
			chosen = g
		}
	}
	if chosen == nil {
		return nil, nil, fmt.Errorf("目标时间早于最早可用 WAL 基准快照")
	}
	all, err := s.readPITRWALCommits(chosen)
	if err != nil {
		return nil, nil, err
	}
	selected := make([]pitrWALCommit, 0, len(all))
	for _, c := range all {
		if c.TimeMs <= target.UnixMilli() {
			selected = append(selected, c)
		}
	}
	cp := *chosen
	return &cp, selected, nil
}

// buildPITRWalTemp reconstructs a standalone SQLite database at the last
// transaction commit at or before target.
func (s *Server) buildPITRWalTemp(ctx context.Context, target time.Time) (pitrJournalStatsResult, string, error) {
	gen, commits, err := s.pitrWALSelect(ctx, target)
	if err != nil {
		return pitrJournalStatsResult{}, "", err
	}
	dir := s.pitrWALDir()
	srcBase := filepath.Join(dir, gen.BaseFile)
	tmp, err := os.CreateTemp(s.Cfg.DataDir, "pitr-wal-*.db")
	if err != nil {
		return pitrJournalStatsResult{}, "", err
	}
	tmpPath := tmp.Name()
	tmp.Close()
	if err := copyFileSimple(srcBase, tmpPath); err != nil {
		_ = os.Remove(tmpPath)
		return pitrJournalStatsResult{}, "", err
	}
	if len(commits) > 0 {
		if err := s.applyPITRWALFrames(tmpPath, gen, commits[len(commits)-1].FrameEnd); err != nil {
			_ = os.Remove(tmpPath)
			return pitrJournalStatsResult{}, "", err
		}
	}
	ro, err := sql.Open("sqlite", "file:"+filepath.ToSlash(tmpPath)+"?mode=ro&immutable=1")
	if err != nil {
		_ = os.Remove(tmpPath)
		return pitrJournalStatsResult{}, "", err
	}
	var check string
	err = ro.QueryRowContext(ctx, `PRAGMA quick_check`).Scan(&check)
	ro.Close()
	if err != nil || check != "ok" {
		_ = os.Remove(tmpPath)
		if err == nil {
			err = fmt.Errorf("wal replay quick_check: %s", check)
		}
		return pitrJournalStatsResult{}, "", err
	}
	stats := pitrJournalStatsResult{
		BaseFile:   gen.BaseFile,
		BaseTime:   time.UnixMilli(gen.BaseTimeMs).Format(time.RFC3339),
		TargetTime: target.Format(time.RFC3339),
		Changes:    len(commits),
		Applied:    len(commits),
		Tables:     map[string]int{"wal_transactions": len(commits)},
	}
	n := len(commits)
	if n > 8 {
		commits = commits[n-8:]
	}
	for _, c := range commits {
		stats.Preview = append(stats.Preview, map[string]any{
			"ts":    time.UnixMilli(c.TimeMs).Format(time.RFC3339),
			"table": "wal",
			"op":    "COMMIT",
			"pk":    fmt.Sprintf("#%d / %d pages", c.FrameEnd, c.DBSize),
		})
	}
	sort.Slice(stats.Preview, func(i, j int) bool { return stats.Preview[i]["ts"].(string) > stats.Preview[j]["ts"].(string) })
	return stats, tmpPath, nil
}

func (s *Server) applyPITRWALFrames(dbPath string, gen *pitrWALGeneration, frameEnd int) error {
	if frameEnd <= 0 {
		return nil
	}
	arch, err := os.Open(filepath.Join(s.pitrWALDir(), gen.ArchiveFile))
	if err != nil {
		return err
	}
	defer arch.Close()
	f, err := os.OpenFile(dbPath, os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	var lastDBSize uint32
	for i := 0; i < frameEnd; i++ {
		header := make([]byte, 24)
		if _, err := io.ReadFull(arch, header); err != nil {
			return fmt.Errorf("read wal frame %d header: %w", i+1, err)
		}
		pageNo := binary.BigEndian.Uint32(header[0:4])
		dbSize := binary.BigEndian.Uint32(header[4:8])
		if pageNo == 0 {
			return fmt.Errorf("wal frame %d has invalid page number", i+1)
		}
		page := make([]byte, gen.PageSize)
		if _, err := io.ReadFull(arch, page); err != nil {
			return fmt.Errorf("read wal frame %d page: %w", i+1, err)
		}
		offset := int64(pageNo-1) * int64(gen.PageSize)
		if _, err := f.WriteAt(page, offset); err != nil {
			return err
		}
		if dbSize > 0 {
			lastDBSize = dbSize
		}
	}
	if lastDBSize > 0 {
		if err := f.Truncate(int64(lastDBSize) * int64(gen.PageSize)); err != nil {
			return err
		}
	}
	return nil
}

// runPITRWALCheck runs on a short cadence to keep the WAL archive current and
// bound WAL growth by rotating to a new base snapshot.
func (s *Server) runPITRWALCheck(ctx context.Context) {
	if !s.DB.IsSQLite() {
		return
	}
	if !s.restoreMu.TryLock() {
		return
	}
	defer s.restoreMu.Unlock()
	runCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	s.pitrWALMu.Lock()
	reset, err := s.capturePITRWALLocked(runCtx)
	needRotate := reset
	if err == nil && !needRotate && s.pitrWAL != nil {
		if g := s.pitrWALCurrentLocked(); g != nil {
			if time.Since(time.UnixMilli(g.BaseTimeMs)) >= pitrWALRotateAfter || g.Bytes >= pitrWALMaxBytes {
				needRotate = true
			}
		}
	}
	if err == nil && !needRotate {
		s.prunePITRWALLocked(runCtx)
	}
	s.pitrWALMu.Unlock()
	if needRotate {
		s.pitrWALMu.Lock()
		rerr := s.rotatePITRWALLocked(runCtx)
		if rerr == nil {
			// Capture writes that arrived during VACUUM INTO right away.
			_, _ = s.capturePITRWALLocked(runCtx)
		}
		s.pitrWALMu.Unlock()
		if rerr != nil && s.Logger != nil {
			s.Logger.Debug("pitr wal rotation deferred", "err", rerr)
		}
	}
	if err != nil && err != errPITRWALReset && s.Logger != nil {
		s.Logger.Warn("pitr wal capture failed", "err", err)
	}
}
