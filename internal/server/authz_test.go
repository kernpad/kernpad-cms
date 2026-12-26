package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"kernpad/internal/auth"
	"kernpad/internal/model"
)

func TestRequirePermGuards(t *testing.T) {
	s, _ := workflowFixture(t)
	ctx := context.Background()
	author, err := s.Store.UserByUsername(ctx, "writer")
	if err != nil {
		t.Fatal(err)
	}
	editor, err := s.Store.UserByUsername(ctx, "ed2")
	if err != nil {
		t.Fatal(err)
	}
	ok := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) })

	cases := []struct {
		name   string
		perm   string
		user   *model.User
		status int
	}{
		{"author blocked from settings", auth.PermSettingsWrite, author, http.StatusForbidden},
		{"author blocked from users", auth.PermUserManage, author, http.StatusForbidden},
		{"editor allowed to moderate", auth.PermCommentModerate, editor, http.StatusNoContent},
		{"editor blocked from plugins", auth.PermPluginManage, editor, http.StatusForbidden},
	}
	for _, tc := range cases {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/x", nil)
		req = withRoute(req, "", tc.user)
		rec := httptest.NewRecorder()
		s.RequirePerm(tc.perm)(ok).ServeHTTP(rec, req)
		if rec.Code != tc.status {
			t.Fatalf("%s: want %d got %d", tc.name, tc.status, rec.Code)
		}
	}
}
