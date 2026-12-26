package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"kernpad/internal/update"
)

// updateManifestURL returns the configured manifest address.
func (s *Server) updateManifestURL(ctx context.Context) string {
	return strings.TrimSpace(s.Store.Settings(ctx)["update.manifest_url"])
}

// updatePubkey returns the optional Ed25519 public key (base64) used to
// authenticate the manifest.
// updateResolvedURL expands the {channel} placeholder in update.manifest_url.
func (s *Server) updateResolvedURL(ctx context.Context) string {
	return update.ResolveChannelURL(s.updateManifestURL(ctx), s.Store.Settings(ctx)["update.channel"])
}

func (s *Server) updatePubkey(ctx context.Context) string {
	return strings.TrimSpace(s.Store.Settings(ctx)["update.pubkey"])
}

// updatePubkeys collects every configured Ed25519 key (current, previous for
// rotation, and the optional key list) so either an old or a new key verifies.
func (s *Server) updatePubkeys(ctx context.Context) []string {
	st := s.Store.Settings(ctx)
	return update.SplitPubkeys(st["update.pubkey"], st["update.prev_pubkey"], st["update.pubkeys"])
}

// updateApplyAllowed reports whether one-click replace is enabled.
func (s *Server) updateApplyAllowed(ctx context.Context) bool {
	return s.Store.Settings(ctx)["update.allow_apply"] == "1"
}

// checkUpdateTrust enforces the configured update trust policy. By default it
// requires an Ed25519 public key and an HTTPS manifest URL.
func (s *Server) checkUpdateTrust(ctx context.Context) error {
	st := s.Store.Settings(ctx)
	strict := st["update.require_signature"] != "0"
	raw := s.updateResolvedURL(ctx)
	if strict {
		if len(s.updatePubkeys(ctx)) == 0 {
			return errors.New("已开启强制更新签名校验，请先配置 update.pubkey（Ed25519 公钥）")
		}
		if !strings.HasPrefix(strings.ToLower(raw), "https://") {
			return errors.New("强制签名模式下更新清单地址必须使用 HTTPS")
		}
	} else if raw != "" && !strings.HasPrefix(strings.ToLower(raw), "https://") && !strings.HasPrefix(strings.ToLower(raw), "http://") {
		return errors.New("更新清单地址必须是 HTTPS 或 HTTP")
	}
	return nil
}

// apiUpdateCheck reads the manifest and reports whether a newer version exists.
// GET /api/v1/ops/update/check
func (s *Server) apiUpdateCheck(w http.ResponseWriter, r *http.Request) {
	url := s.updateResolvedURL(r.Context())
	if url == "" {
		writeError(w, http.StatusBadRequest, "no_manifest", "未配置 update.manifest_url")
		return
	}
	if err := s.checkUpdateTrust(r.Context()); err != nil {
		writeError(w, http.StatusUnprocessableEntity, "update_trust_required", err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	m, newer, err := update.CheckURL(ctx, nil, url, s.Version, s.updatePubkeys(r.Context())...)
	if err != nil {
		writeError(w, http.StatusBadGateway, "update_check_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"current":   s.Version,
		"latest":    m.Version,
		"available": newer,
		"notes":     m.Notes,
		"url":       m.URL,
		"sha256":    m.Sha256,
		"size":      m.Size,
		"channel":   update.NormalizeChannel(s.Store.Settings(r.Context())["update.channel"]),
	})
}

// apiUpdateStage downloads and verifies the new binary into data/updates/<v>.
// POST /api/v1/ops/update/stage
func (s *Server) apiUpdateStage(w http.ResponseWriter, r *http.Request) {
	url := s.updateResolvedURL(r.Context())
	if url == "" {
		writeError(w, http.StatusBadRequest, "no_manifest", "未配置 update.manifest_url")
		return
	}
	if err := s.checkUpdateTrust(r.Context()); err != nil {
		writeError(w, http.StatusUnprocessableEntity, "update_trust_required", err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Minute)
	defer cancel()
	m, newer, err := update.CheckURL(ctx, nil, url, s.Version, s.updatePubkeys(r.Context())...)
	if err != nil {
		writeError(w, http.StatusBadGateway, "update_check_failed", err.Error())
		return
	}
	if !newer {
		writeError(w, http.StatusConflict, "already_latest", "当前已是最新版本")
		return
	}
	dir := filepath.Join(s.Cfg.DataDir, "updates", m.Version)
	staged, err := update.Stage(ctx, nil, m, dir)
	if err != nil {
		writeError(w, http.StatusBadGateway, "update_download_failed", err.Error())
		return
	}
	s.audit(r, "update.staged", "system", m.Version, staged)
	writeJSON(w, http.StatusOK, map[string]any{
		"file":    filepath.Base(staged),
		"path":    staged,
		"version": m.Version,
		"size":    m.Size,
		"sha256":  m.Sha256,
	})
}

// apiUpdateApply replaces the running binary with a staged file and restarts.
// POST /api/v1/ops/update/apply  {"file": "...", "version": "..."}
func (s *Server) apiUpdateApply(w http.ResponseWriter, r *http.Request) {
	var body struct {
		File    string `json:"file"`
		Version string `json:"version"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body); err != nil || body.File == "" || body.Version == "" {
		writeError(w, http.StatusBadRequest, "bad_request", "缺少 file/version")
		return
	}
	if !s.updateApplyAllowed(r.Context()) {
		writeError(w, http.StatusForbidden, "apply_disabled", "一键替换未开启，请先在设置中打开 update.allow_apply")
		return
	}
	staged := filepath.Join(s.Cfg.DataDir, "updates", filepath.Base(body.Version), filepath.Base(body.File))
	if _, err := os.Stat(staged); err != nil {
		writeError(w, http.StatusNotFound, "staged_missing", "更新包不存在，请重新下载")
		return
	}
	if err := s.checkUpdateTrust(r.Context()); err != nil {
		writeError(w, http.StatusUnprocessableEntity, "update_trust_required", err.Error())
		return
	}
	url := s.updateResolvedURL(r.Context())
	ctx2, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	m, _, err := update.CheckURL(ctx2, nil, url, s.Version, s.updatePubkeys(r.Context())...)
	cancel()
	if err != nil {
		writeError(w, http.StatusBadGateway, "update_check_failed", err.Error())
		return
	}
	data, err := os.ReadFile(staged)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "staged_missing", err.Error())
		return
	}
	sum := sha256.Sum256(data)
	if !strings.EqualFold(hex.EncodeToString(sum[:]), strings.TrimSpace(m.Sha256)) {
		writeError(w, http.StatusUnprocessableEntity, "hash_mismatch", "暂存的更新包与已签名清单的 SHA-256 不一致")
		return
	}
	target, err := update.ExePath()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "exe_path", err.Error())
		return
	}
	// A database backup before every binary swap: if the new build cannot
	// start, the operator still has a consistent dump from the old version.
	if _, _, _, err := s.createBackup(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "backup_failed", "更新前自动备份失败，已中止："+err.Error())
		return
	}
	if err := update.WritePending(s.Cfg.DataDir, update.PendingUpdate{
		Target: target, Backup: target + ".bak", FromVersion: s.Version,
		ToVersion: body.Version, Staged: staged,
	}); err != nil {
		writeError(w, http.StatusInternalServerError, "pending_write_failed", "写入升级中断标记失败，已中止："+err.Error())
		return
	}
	if err := s.scheduleReplace(staged, target, s.healthURL()); err != nil {
		update.ClearPending(s.Cfg.DataDir)
		writeError(w, http.StatusInternalServerError, "apply_failed", err.Error())
		return
	}
	s.audit(r, "update.applied", "system", body.Version, staged)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "restart": true})
	// Give the response time to flush, then exit; the helper waits for the
	// process to disappear before swapping the file.
	go func() {
		time.Sleep(700 * time.Millisecond)
		os.Exit(0)
	}()
}

// apiUpdateRollback restores the previous binary from <exe>.bak and restarts.
// POST /api/v1/ops/update/rollback
func (s *Server) apiUpdateRollback(w http.ResponseWriter, r *http.Request) {
	if !s.updateApplyAllowed(r.Context()) {
		writeError(w, http.StatusForbidden, "apply_disabled", "一键替换未开启，请先在设置中打开 update.allow_apply")
		return
	}
	target, err := update.ExePath()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "exe_path", err.Error())
		return
	}
	bak := target + ".bak"
	if _, err := os.Stat(bak); err != nil {
		writeError(w, http.StatusNotFound, "no_backup", "没有找到上一版本备份（.bak）")
		return
	}
	if err := update.WritePending(s.Cfg.DataDir, update.PendingUpdate{
		Target: target, Backup: bak, FromVersion: s.Version, ToVersion: "rollback",
	}); err != nil {
		writeError(w, http.StatusInternalServerError, "pending_write_failed", "写入升级中断标记失败，已中止："+err.Error())
		return
	}
	if err := s.scheduleReplace(bak, target, s.healthURL()); err != nil {
		update.ClearPending(s.Cfg.DataDir)
		writeError(w, http.StatusInternalServerError, "rollback_failed", err.Error())
		return
	}
	s.audit(r, "update.rollback", "system", "bak", bak)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "restart": true})
	go func() {
		time.Sleep(700 * time.Millisecond)
		os.Exit(0)
	}()
}

// healthURL returns the loopback address used by the replacement watchdog.
func (s *Server) healthURL() string {
	addr := ""
	if s.Cfg != nil {
		addr = s.Cfg.Addr
	}
	return update.HealthURL(addr)
}

// scheduleReplace writes a small helper that waits for this process to exit,
// replaces the executable and starts it again with the same arguments. The
// helper then probes /healthz; if the new build does not answer, it restores
// <exe>.bak and starts the previous binary instead.
func (s *Server) scheduleReplace(staged, target, health string) error {
	args := append([]string{}, os.Args[1:]...)
	cmdline := strings.Join(quoteArgs(appArgs(target, args)), " ")
	if inContainer() && runtime.GOOS != "windows" {
		// Inside a container the helper process cannot outlive PID 1. Swap the
		// binary in place (rename is atomic and works on a running executable)
		// and let the container restart policy relaunch it.
		data, err := os.ReadFile(staged)
		if err != nil {
			return err
		}
		tmpNew := target + ".new"
		if err := os.WriteFile(tmpNew, data, 0o755); err != nil {
			return err
		}
		if err := os.Rename(tmpNew, target); err != nil {
			_ = os.Remove(tmpNew)
			return err
		}
		return nil
	}
	if runtime.GOOS == "windows" {
		bat := filepath.Join(filepath.Dir(staged), "apply.bat")
		var b strings.Builder
		b.WriteString("@echo off\r\n")
		b.WriteString(":wait\r\n")
		fmt.Fprintf(&b, "taskkill /im %q /f >nul 2>&1\r\n", filepath.Base(target))
		b.WriteString("timeout /t 1 /nobreak >nul\r\n")
		fmt.Fprintf(&b, "copy /y %q %q >nul\r\n", staged, target)
		b.WriteString("if errorlevel 1 goto wait\r\n")
		fmt.Fprintf(&b, "start \"\" %s\r\n", cmdline)
		b.WriteString("set tries=0\r\n")
		b.WriteString(":health\r\n")
		b.WriteString("timeout /t 3 /nobreak >nul\r\n")
		fmt.Fprintf(&b, "curl -fsS --max-time 3 %q >nul 2>&1\r\n", health)
		b.WriteString("if not errorlevel 1 goto ok\r\n")
		b.WriteString("set /a tries+=1\r\n")
		b.WriteString("if %tries% lss 4 goto health\r\n")
		// Health check failed: restore the previous binary and start it.
		fmt.Fprintf(&b, "copy /y %q %q >nul\r\n", target+".bak", target)
		fmt.Fprintf(&b, "start \"\" %s\r\n", cmdline)
		b.WriteString(":ok\r\n")
		b.WriteString("del \"%~f0\"\r\n")
		if err := os.WriteFile(bat, []byte(b.String()), 0o755); err != nil {
			return err
		}
		c := exec.Command("cmd", "/c", "start", "/min", bat)
		return c.Start()
	}
	script := filepath.Join(filepath.Dir(staged), "apply.sh")
	var b strings.Builder
	b.WriteString("#!/bin/sh\n")
	b.WriteString("sleep 1\n")
	fmt.Fprintf(&b, "cp -f %q %q\n", staged, target)
	fmt.Fprintf(&b, "chmod 755 %q\n", target)
	fmt.Fprintf(&b, "%s &\n", cmdline)
	b.WriteString("pid=$!\n")
	b.WriteString("ok=0\n")
	b.WriteString("i=0\n")
	b.WriteString("while [ $i -lt 4 ]; do\n")
	b.WriteString("  sleep 3\n")
	fmt.Fprintf(&b, "  if curl -fsS --max-time 3 %q >/dev/null 2>&1; then ok=1; break; fi\n", health)
	b.WriteString("  i=$((i+1))\n")
	b.WriteString("done\n")
	b.WriteString("if [ $ok -eq 0 ]; then\n")
	b.WriteString("  kill $pid 2>/dev/null\n")
	fmt.Fprintf(&b, "  cp -f %q %q\n", target+".bak", target)
	fmt.Fprintf(&b, "  chmod 755 %q\n", target)
	fmt.Fprintf(&b, "  %s &\n", cmdline)
	b.WriteString("fi\n")
	b.WriteString("rm -f \"$0\"\n")
	if err := os.WriteFile(script, []byte(b.String()), 0o755); err != nil {
		return err
	}
	return exec.Command("/bin/sh", script).Start()
}

func appArgs(target string, args []string) []string {
	return append([]string{target}, args...)
}

func quoteArgs(args []string) []string {
	out := make([]string, 0, len(args))
	for _, a := range args {
		if strings.ContainsAny(a, " \t\"") {
			out = append(out, `"`+strings.ReplaceAll(a, `"`, `\"`)+`"`)
			continue
		}
		out = append(out, a)
	}
	return out
}
