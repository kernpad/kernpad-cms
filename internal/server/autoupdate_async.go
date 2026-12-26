package server

import (
	"context"
	"errors"
	"fmt"
	"time"

	"kernpad/internal/model"
	"kernpad/internal/plugin"
)

// AutoUpdateItem is one plugin's outcome in a run.
type AutoUpdateItem struct {
	ID     string `json:"id"`
	Result string `json:"result"`
	Detail string `json:"detail"`
}

// AutoUpdateState is the observable progress of one auto-update run.
type AutoUpdateState struct {
	Running    bool             `json:"running"`
	Total      int              `json:"total"`
	Done       int              `json:"done"`
	Current    string           `json:"current"`
	Results    []AutoUpdateItem `json:"results"`
	Error      string           `json:"error"`
	StartedAt  string           `json:"started_at"`
	FinishedAt string           `json:"finished_at"`
}

// AutoUpdateSummary reports what one synchronous auto-update pass did.
type AutoUpdateSummary struct {
	Checked    int `json:"checked"`
	Upgraded   int `json:"upgraded"`
	Failed     int `json:"failed"`
	RolledBack int `json:"rolled_back"`
	Skipped    int `json:"skipped"`
}

func (s *Server) autoStateSnapshot() AutoUpdateState {
	s.autoMu.Lock()
	defer s.autoMu.Unlock()
	st := s.autoState
	st.Results = append([]AutoUpdateItem(nil), st.Results...)
	return st
}

// autoTargets returns enabled plugins that have a newer catalog package.
func (s *Server) autoTargets(ctx context.Context) ([]plugin.CatalogEntry, map[string]bool, map[string]string, error) {
	cat, err := s.Plugins.Catalog(ctx)
	if err != nil {
		return nil, nil, nil, err
	}
	installed, err := s.Store.ListPlugins(ctx)
	if err != nil {
		return nil, nil, nil, err
	}
	enabled := map[string]bool{}
	current := map[string]string{}
	for _, p := range installed {
		enabled[p.ID] = p.Enabled
		current[p.ID] = p.Version
	}
	var out []plugin.CatalogEntry
	for _, item := range cat {
		if item.HasUpdate && item.Installed && enabled[item.ID] {
			out = append(out, item)
		}
	}
	return out, enabled, current, nil
}

// autoUpgradeOne upgrades (and rolls back) a single plugin.
func (s *Server) autoUpgradeOne(ctx context.Context, item plugin.CatalogEntry, wasEnabled bool, prev string) (result, detail string) {
	if compatible, _, reason := s.candidateCompat(ctx, item); !compatible {
		s.Logger.Info("plugin auto-update skipped (incompatible)", "id", item.ID, "reason", reason, "have", s.Version)
		_ = s.Store.Audit(ctx, &model.Audit{
			Username: "system", Action: "plugin.autoupdate.skipped",
			ObjectType: "plugin", ObjectID: item.ID,
			Detail: truncateRunes("已跳过升级："+reason, 300),
		})
		return "skipped", reason
	}
	p, from, err := s.Plugins.UpgradeFromCatalog(ctx, item.ID)
	if err != nil {
		s.Logger.Warn("plugin auto-update failed", "id", item.ID, "err", err)
		_ = s.Store.Audit(ctx, &model.Audit{
			Username: "system", Action: "plugin.autoupdate.failed",
			ObjectType: "plugin", ObjectID: item.ID,
			Detail: truncateRunes(err.Error(), 500),
		})
		rb, rerr := s.Plugins.Rollback(ctx, item.ID)
		if rerr == nil && rb != nil {
			restored := "启用状态未恢复"
			if wasEnabled {
				if eerr := s.Plugins.Enable(ctx, item.ID); eerr == nil {
					restored = "已恢复启用"
				} else {
					restored = "恢复启用失败：" + eerr.Error()
				}
			}
			detail = fmt.Sprintf("升级 %s 失败，已回滚到 v%s（%s）；原因：%s", prev, rb.Version, restored, truncateRunes(err.Error(), 260))
			_ = s.Store.Audit(ctx, &model.Audit{
				Username: "system", Action: "plugin.autoupdate.rollback",
				ObjectType: "plugin", ObjectID: item.ID, Detail: detail,
			})
			return "rolled_back", detail
		}
		s.Logger.Warn("plugin auto-update rollback failed", "id", item.ID, "err", rerr)
		_ = s.Store.Audit(ctx, &model.Audit{
			Username: "system", Action: "plugin.autoupdate.failed",
			ObjectType: "plugin", ObjectID: item.ID,
			Detail: truncateRunes("回滚也失败："+fmt.Sprint(rerr), 500),
		})
		return "failed", "回滚失败：" + fmt.Sprint(rerr)
	}
	s.Logger.Info("plugin auto-updated", "id", p.ID, "from", from, "to", p.Version)
	_ = s.Store.Audit(ctx, &model.Audit{
		Username: "system", Action: "plugin.autoupdate",
		ObjectType: "plugin", ObjectID: p.ID,
		Detail: "自动更新：" + from + " → " + p.Version,
	})
	return "upgraded", from + " → " + p.Version
}

// startAutoUpdate runs the pass in the background and records progress.
// Returns false when another run (async or worker) holds the lock.
func (s *Server) startAutoUpdate(ctx context.Context) (bool, string) {
	if !s.autoRunMu.TryLock() {
		return false, "自动更新正在执行"
	}
	s.autoMu.Lock()
	s.autoRunning = true
	s.autoState = AutoUpdateState{Running: true, StartedAt: time.Now().Format(time.RFC3339)}
	s.autoMu.Unlock()
	started := time.Now()
	_ = s.Store.Audit(ctx, &model.Audit{
		Username: "system", Action: "plugin.autoupdate.run",
		ObjectType: "plugin", ObjectID: "*", Detail: "开始异步自动更新",
	})

	targets, enabled, current, err := s.autoTargets(ctx)
	if err != nil {
		s.autoRunMu.Unlock()
		s.autoMu.Lock()
		s.autoRunning = false
		s.autoState.Running = false
		s.autoState.Error = err.Error()
		s.autoState.FinishedAt = time.Now().Format(time.RFC3339)
		s.autoMu.Unlock()
		return false, err.Error()
	}
	s.autoMu.Lock()
	s.autoState.Total = len(targets)
	s.autoMu.Unlock()

	go func() {
		defer s.autoRunMu.Unlock()
		bg, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		defer func() {
			s.autoMu.Lock()
			total := s.autoState.Total
			upgraded := countResult(s.autoState.Results, "upgraded")
			rolled := countResult(s.autoState.Results, "rolled_back")
			failed := countResult(s.autoState.Results, "failed")
			skipped := countResult(s.autoState.Results, "skipped")
			runErr := s.autoState.Error
			results := append([]AutoUpdateItem(nil), s.autoState.Results...)
			summary := fmt.Sprintf("完成：共 %d，升级 %d，回滚 %d，失败 %d，跳过 %d", total, upgraded, rolled, failed, skipped)
			s.autoRunning = false
			s.autoState.Running = false
			s.autoState.Current = ""
			s.autoState.FinishedAt = time.Now().Format(time.RFC3339)
			s.autoMu.Unlock()
			_ = s.Store.Audit(context.Background(), &model.Audit{
				Username: "system", Action: "plugin.autoupdate.run",
				ObjectType: "plugin", ObjectID: "*", Detail: summary,
			})
			status := "done"
			if runErr != "" {
				status = "failed"
			}
			_, _ = s.Store.RecordFinishedJob(context.Background(), "plugin.autoupdate", map[string]any{
				"total": total, "upgraded": upgraded, "rolled_back": rolled,
				"failed": failed, "skipped": skipped, "results": results, "error": runErr,
			}, status, runErr, started)
		}()
		for _, item := range targets {
			s.autoMu.Lock()
			s.autoState.Current = item.ID
			s.autoMu.Unlock()
			res, detail := s.autoUpgradeOne(bg, item, enabled[item.ID], current[item.ID])
			s.autoMu.Lock()
			s.autoState.Done++
			s.autoState.Results = append(s.autoState.Results, AutoUpdateItem{ID: item.ID, Result: res, Detail: detail})
			s.autoMu.Unlock()
			s.Logger.Info("auto-update item", "id", item.ID, "result", res)
		}
	}()
	return true, ""
}

// runPluginAutoUpdateLocked is the synchronous pass; it returns
// ErrAutoUpdateBusy when another run holds the lock.
func (s *Server) runPluginAutoUpdateLocked(ctx context.Context) (AutoUpdateSummary, error) {
	var sum AutoUpdateSummary
	if !s.autoRunMu.TryLock() {
		return sum, errors.New("自动更新正在执行")
	}
	defer s.autoRunMu.Unlock()
	return s.runPluginAutoUpdateInner(ctx), nil
}

func (s *Server) runPluginAutoUpdateInner(ctx context.Context) AutoUpdateSummary {
	var sum AutoUpdateSummary
	if s.Plugins == nil || s.Store.Settings(ctx)["plugins.auto_update"] != "1" {
		return sum
	}
	targets, enabled, current, err := s.autoTargets(ctx)
	if err != nil {
		return sum
	}
	for _, item := range targets {
		sum.Checked++
		res, _ := s.autoUpgradeOne(ctx, item, enabled[item.ID], current[item.ID])
		switch res {
		case "upgraded":
			sum.Upgraded++
		case "rolled_back":
			sum.RolledBack++
		case "failed":
			sum.Failed++
		case "skipped":
			sum.Skipped++
		}
	}
	return sum
}

// runPluginAutoUpdate is used by the scheduler; a busy run is skipped.
func (s *Server) runPluginAutoUpdate(ctx context.Context) AutoUpdateSummary {
	sum, _ := s.runPluginAutoUpdateLocked(ctx)
	return sum
}

func countResult(results []AutoUpdateItem, want string) int {
	n := 0
	for _, item := range results {
		if item.Result == want {
			n++
		}
	}
	return n
}
