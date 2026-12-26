package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"kernpad/internal/model"
)

func TestSettingsMaskSecrets(t *testing.T) {
	s, author := workflowFixture(t)
	ctx := context.Background()
	if err := s.Store.SetSettings(ctx, map[string]string{
		"storage.secret_key": "real-secret",
		"ai.api_key":         "sk-real",
		"site.title":         "Kernpad",
	}); err != nil {
		t.Fatal(err)
	}
	admin := &model.User{Username: "root", Role: model.RoleSuperAdmin, Status: "active"}
	if err := s.Store.CreateUser(ctx, admin); err != nil {
		t.Fatal(err)
	}

	get := func(u *model.User) map[string]string {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/settings", nil)
		req = withRoute(req, "", u)
		rec := httptest.NewRecorder()
		s.apiSettingsGet(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("get settings: %d", rec.Code)
		}
		var out struct {
			Settings map[string]string `json:"settings"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out.Settings
	}

	asAuthor := get(author)
	if asAuthor["storage.secret_key"] != maskedSettingValue || asAuthor["ai.api_key"] != maskedSettingValue {
		t.Fatalf("author should see masked secrets, got %q / %q", asAuthor["storage.secret_key"], asAuthor["ai.api_key"])
	}
	if asAuthor["site.title"] != "Kernpad" {
		t.Fatalf("non-secret setting should stay readable")
	}
	asAdmin := get(admin)
	if asAdmin["storage.secret_key"] != "real-secret" {
		t.Fatalf("admin should see the real secret, got %q", asAdmin["storage.secret_key"])
	}

	// A masked round-trip must not overwrite the stored secret.
	body := `{"settings":{"storage.secret_key":"` + maskedSettingValue + `","site.title":"Kernpad 2"}}`
	req := httptest.NewRequest(http.MethodPut, "/api/v1/settings", strings.NewReader(body))
	req = withRoute(req, "", admin)
	rec := httptest.NewRecorder()
	s.apiSettingsPut(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("put settings: %d %s", rec.Code, rec.Body.String())
	}
	st := s.Store.Settings(ctx)
	if st["storage.secret_key"] != "real-secret" {
		t.Fatalf("masked value must not overwrite secret, got %q", st["storage.secret_key"])
	}
	if st["site.title"] != "Kernpad 2" {
		t.Fatalf("normal setting should update")
	}
}
