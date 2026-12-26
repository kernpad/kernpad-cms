package server

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"kernpad/internal/config"
	"kernpad/internal/db"
	"kernpad/internal/model"
	"kernpad/internal/store"
)

// TestAPIAutoUpdateRunConflict locks the run mutex and expects the HTTP layer
// to answer 409 auto_update_running instead of starting a second pass.
func TestAPIAutoUpdateRunConflict(t *testing.T) {
	database, err := db.Open(db.SQLite, filepath.Join(t.TempDir(), "a.db"), "")
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	st := store.New(database)
	ctx := context.Background()
	if err := st.SetSettings(ctx, map[string]string{"plugins.auto_update": "1"}); err != nil {
		t.Fatal(err)
	}
	u := &model.User{Username: "admin", Email: "a@test.local", Role: model.RoleSuperAdmin, Status: "active"}
	s := &Server{Store: st, Logger: slog.Default(), Cfg: &config.Config{}}

	s.autoRunMu.Lock()
	req := withRoute(httptest.NewRequest(http.MethodPost, "/api/v1/plugins/autoupdate/run?async=1", nil), "", u)
	rec := httptest.NewRecorder()
	s.apiPluginAutoUpdateRun(rec, req)
	s.autoRunMu.Unlock()

	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, want 409 (body %s)", rec.Code, rec.Body.String())
	}
	var body struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.Error.Code != "auto_update_running" {
		t.Fatalf("code = %q", body.Error.Code)
	}
}
