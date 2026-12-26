package installer

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBuildArgsCert(t *testing.T) {
	s, appDir := testInstaller(t)
	args, action, err := s.buildArgs(actionRequest{
		Action: "cert", AcmeDomain: "blog.example.com", AcmeEmail: "ops@example.com",
		AcmeWebroot: "/var/www/html", AcmeStaging: true, ProxyType: "caddy",
	})
	if err != nil {
		t.Fatal(err)
	}
	if action != "cert" {
		t.Fatalf("action = %q", action)
	}
	joined := strings.Join(args, " ")
	for _, want := range []string{
		"cert --app-dir " + appDir, "--acme-domain blog.example.com",
		"--acme-email ops@example.com", "--acme-webroot /var/www/html",
		"--acme-staging", "--proxy-type caddy",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("args %q missing %q", joined, want)
		}
	}
	for _, bad := range []actionRequest{
		{Action: "cert"},
		{Action: "cert", AcmeDomain: "bad domain"},
		{Action: "cert", AcmeDomain: "blog.example.com", AcmeEmail: "bad\nmail"},
		{Action: "cert", AcmeDomain: "blog.example.com", AcmeWebroot: "relative"},
		{Action: "cert", AcmeDomain: "blog.example.com", ProxyType: "apache"},
	} {
		if _, _, err := s.buildArgs(bad); err == nil {
			t.Errorf("expected cert validation error for %+v", bad)
		}
	}
}

func TestInstallerUIExposesDeploymentControls(t *testing.T) {
	s, _ := testInstaller(t)
	req := httptest.NewRequest(http.MethodGet, "http://installer.local/", nil)
	req.AddCookie(&http.Cookie{Name: "kp_installer", Value: "test-token"})
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("index: got %d", w.Code)
	}
	body := w.Body.String()
	for _, want := range []string{
		`id="btnCert"`, `id="btnPreflight"`, `id="btnTestDb"`,
		`id="acmeDomain"`, `/api/logs/download`, `test-db`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("installer UI missing %q", want)
		}
	}
}

func TestInstallerPreflightAndLogDownload(t *testing.T) {
	s, _ := testInstaller(t)
	h := s.Handler()

	unauth := httptest.NewRecorder()
	h.ServeHTTP(unauth, httptest.NewRequest(http.MethodGet, "http://installer.local/api/preflight", nil))
	if unauth.Code != http.StatusUnauthorized {
		t.Fatalf("preflight without auth: got %d", unauth.Code)
	}

	req := httptest.NewRequest(http.MethodGet, "http://installer.local/api/preflight", nil)
	req.AddCookie(&http.Cookie{Name: "kp_installer", Value: "test-token"})
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"checks"`) {
		t.Fatalf("preflight: %d %s", w.Code, w.Body.String())
	}

	logPath := filepath.Join(t.TempDir(), "install.log")
	if err := os.WriteFile(logPath, []byte("line-1\nline-2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("KERNPAD_INSTALL_LOG", logPath)
	req = httptest.NewRequest(http.MethodGet, "http://installer.local/api/logs/download", nil)
	req.AddCookie(&http.Cookie{Name: "kp_installer", Value: "test-token"})
	w = httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusOK || w.Body.String() != "line-1\nline-2\n" {
		t.Fatalf("log download: %d %q", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Header().Get("Content-Disposition"), "kernpad-install.log") {
		t.Fatalf("log download missing attachment header: %q", w.Header().Get("Content-Disposition"))
	}
}
