package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

type auditAnchor struct {
	Head      string    `json:"head"`
	Checked   int       `json:"checked"`
	Legacy    int       `json:"legacy"`
	CreatedAt time.Time `json:"created_at"`
	Note      string    `json:"note,omitempty"`
}

func (s *Server) auditAnchorPath() string {
	return filepath.Join(s.Cfg.DataDir, "audit-anchor.json")
}

func (s *Server) loadAuditAnchor() (*auditAnchor, error) {
	buf, err := os.ReadFile(s.auditAnchorPath())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var a auditAnchor
	if err := json.Unmarshal(buf, &a); err != nil {
		return nil, err
	}
	return &a, nil
}

// writeAuditAnchor recomputes the chain and writes an anchor file beside the
// data directory (and into the configured mirror directory when set).
func (s *Server) writeAuditAnchor(ctx context.Context, note string) (*auditAnchor, error) {
	checked, legacy, broken, err := s.Store.VerifyAuditChain(ctx)
	if err != nil {
		return nil, err
	}
	if broken != "" {
		return nil, errors.New("audit chain broken at " + broken + ", refusing to anchor")
	}
	head, err := s.Store.LastAuditHash(ctx)
	if err != nil {
		return nil, err
	}
	a := &auditAnchor{Head: head, Checked: checked, Legacy: legacy, CreatedAt: time.Now().UTC(), Note: note}
	buf, _ := json.MarshalIndent(a, "", "  ")
	tmp := s.auditAnchorPath() + ".tmp"
	if err := os.WriteFile(tmp, buf, 0o600); err != nil {
		return nil, err
	}
	if err := os.Rename(tmp, s.auditAnchorPath()); err != nil {
		_ = os.Remove(tmp)
		return nil, err
	}
	if mirror := s.Store.Setting(ctx, "ops.backup_mirror"); mirror != "" {
		if err := ensureDir(mirror); err == nil {
			_ = os.WriteFile(filepath.Join(mirror, "audit-anchor.json"), buf, 0o600)
		}
	}
	return a, nil
}

// apiAuditAnchorGet returns the saved anchor together with a fresh verification.
func (s *Server) apiAuditAnchorGet(w http.ResponseWriter, r *http.Request) {
	anchor, err := s.loadAuditAnchor()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "read_failed", err.Error())
		return
	}
	checked, legacy, broken, err := s.Store.VerifyAuditChain(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "verify_failed", err.Error())
		return
	}
	head, _ := s.Store.LastAuditHash(r.Context())
	resp := map[string]any{
		"checked":   checked,
		"legacy":    legacy,
		"broken_at": broken,
		"head":      head,
		"anchor":    anchor,
	}
	if anchor == nil {
		resp["state"] = "none"
		resp["message"] = "尚未生成锚定文件"
	} else if broken != "" {
		resp["state"] = "broken"
		resp["message"] = "审计链已断裂"
	} else if head == anchor.Head {
		resp["state"] = "ok"
		resp["message"] = "当前链头与锚定文件一致"
	} else if present, _ := s.Store.ChainAnchorAt(r.Context(), anchor.Checked+anchor.Legacy, anchor.Head); present {
		resp["state"] = "extended"
		resp["message"] = "锚定之后新增了记录，锚定点仍在链上"
	} else {
		resp["state"] = "diverged"
		resp["message"] = "锚定文件中的链头已不在当前链上（历史可能被改写）"
	}
	writeJSON(w, http.StatusOK, resp)
}

// apiAuditAnchorPost creates a fresh anchor from the current chain head.
func (s *Server) apiAuditAnchorPost(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Note string `json:"note"`
	}
	_ = decodeJSON(r, &req)
	a, err := s.writeAuditAnchor(r.Context(), req.Note)
	if err != nil {
		writeError(w, http.StatusBadRequest, "anchor_failed", err.Error())
		return
	}
	s.audit(r, "ops.audit_anchor", "audit", a.Head, "生成审计链锚定")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "anchor": a})
}

// auditAnchorSummary is folded into /ops/audit/verify so one call reports both.
func (s *Server) auditAnchorSummary(ctx context.Context) map[string]any {
	anchor, err := s.loadAuditAnchor()
	if err != nil || anchor == nil {
		return map[string]any{"anchor": nil, "anchor_ok": false}
	}
	head, _ := s.Store.LastAuditHash(ctx)
	ok := head == anchor.Head
	state := "ok"
	if !ok {
		state = "diverged"
		if present, _ := s.Store.ChainAnchorAt(ctx, anchor.Checked+anchor.Legacy, anchor.Head); present {
			ok = true
			state = "extended"
		}
	}
	return map[string]any{
		"anchor":       anchor,
		"anchor_ok":    ok,
		"anchor_state": state,
		"anchor_head":  anchor.Head,
	}
}
