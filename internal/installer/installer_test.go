package installer

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func testInstaller(t *testing.T) (*webInstaller, string) {
	t.Helper()
	appDir := t.TempDir()
	s := newWebInstaller(Options{
		Script:  "/opt/kernpad-install/install.sh",
		Binary:  "/opt/kernpad-install/kernpad-linux-amd64",
		AppDir:  appDir,
		Version: "1.0.0-test",
	}, "test-token")
	return s, appDir
}

func TestAuthFlow(t *testing.T) {
	s, _ := testInstaller(t)
	h := s.Handler()

	req := httptest.NewRequest(http.MethodGet, "http://installer.local/api/status", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("status without cookie: got %d want 401", w.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "http://installer.local/", nil)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("index without token: got %d want 401", w.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "http://installer.local/?token=wrong", nil)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("index with wrong token: got %d want 401", w.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "http://installer.local/?token=test-token", nil)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusFound {
		t.Fatalf("index with token: got %d want 302", w.Code)
	}
	cookies := w.Result().Cookies()
	if len(cookies) == 0 || cookies[0].Name != "kp_installer" || cookies[0].Value != "test-token" {
		t.Fatalf("missing installer cookie: %+v", cookies)
	}

	req = httptest.NewRequest(http.MethodGet, "http://installer.local/", nil)
	req.AddCookie(cookies[0])
	w = httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("index with cookie: got %d want 200", w.Code)
	}
	body := w.Body.String()
	if !strings.Contains(body, "Kernpad 图形安装向导") || !strings.Contains(body, "test-token") {
		t.Fatalf("index body missing expected content")
	}
	if strings.Contains(body, "__INSTALLER_TOKEN__") {
		t.Fatalf("installer token placeholder was not replaced")
	}
}

func TestActionRequiresTokenHeader(t *testing.T) {
	s, _ := testInstaller(t)
	h := s.Handler()
	req := httptest.NewRequest(http.MethodPost, "http://installer.local/api/action", strings.NewReader(`{"action":"status"}`))
	req.AddCookie(&http.Cookie{Name: "kp_installer", Value: "test-token"})
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusForbidden {
		t.Fatalf("post without header token: got %d want 403", w.Code)
	}
}

func TestBuildArgsFreshSQLite(t *testing.T) {
	s, appDir := testInstaller(t)
	args, action, err := s.buildArgs(actionRequest{Action: "install", Port: 8090, BaseURL: "https://blog.example.com", DataDir: "/srv/kp-data", Driver: "sqlite"})
	if err != nil {
		t.Fatal(err)
	}
	if action != "install" {
		t.Fatalf("action = %q", action)
	}
	joined := strings.Join(args, " ")
	for _, want := range []string{
		"install", "--yes", "--binary", "/opt/kernpad-install/kernpad-linux-amd64",
		"--app-dir", appDir, "--port", "8090", "--base-url", "https://blog.example.com",
		"--data-dir", "/srv/kp-data",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("args %q missing %q", joined, want)
		}
	}
	if strings.Contains(joined, "--driver") {
		t.Errorf("sqlite install should not pass --driver: %s", joined)
	}
}

func TestBuildArgsExistingUpgradeIgnoresSettings(t *testing.T) {
	s, appDir := testInstaller(t)
	// Simulate an existing install on disk for existing().
	if err := os.MkdirAll(appDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(appDir, "kernpad.toml"), []byte("addr = \"127.0.0.1:8080\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	args, _, err := s.buildArgs(actionRequest{Action: "install", Port: 9999, BaseURL: "https://ignored.example.com", Driver: "mysql", DBPass: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(args, " ")
	for _, unwanted := range []string{"--port", "--base-url", "--driver", "--db-pass"} {
		if strings.Contains(joined, unwanted) {
			t.Errorf("existing upgrade should ignore %q: %s", unwanted, joined)
		}
	}
	if !strings.HasPrefix(joined, "install --yes --binary ") || !strings.Contains(joined, "--app-dir") {
		t.Errorf("unexpected args: %s", joined)
	}
}

func TestBuildArgsMySQL(t *testing.T) {
	s, _ := testInstaller(t)
	_, _, err := s.buildArgs(actionRequest{Action: "install", Driver: "mysql"})
	if err == nil || !strings.Contains(err.Error(), "密码") {
		t.Fatalf("mysql without password: err=%v want password error", err)
	}
	args, _, err := s.buildArgs(actionRequest{
		Action: "install", Driver: "mysql", DBHost: "db.local", DBName: "kp",
		DBUser: "u", DBPass: "p@ss", Port: 8080,
	})
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(args, " ")
	for _, want := range []string{"--driver mysql", "--db-host db.local", "--db-port 3306", "--db-name kp", "--db-user u", "--db-pass p@ss"} {
		if !strings.Contains(joined, want) {
			t.Errorf("mysql args %q missing %q", joined, want)
		}
	}
	args, _, err = s.buildArgs(actionRequest{Action: "install", Driver: "postgres", DSN: "postgres://u:p@db:5432/kp"})
	if err != nil {
		t.Fatal(err)
	}
	joined = strings.Join(args, " ")
	for _, want := range []string{"--driver postgres", "--dsn postgres://u:p@db:5432/kp"} {
		if !strings.Contains(joined, want) {
			t.Errorf("postgres dsn args %q missing %q", joined, want)
		}
	}
}

func TestBuildArgsValidationAndOtherActions(t *testing.T) {
	s, appDir := testInstaller(t)
	cases := []actionRequest{
		{Action: "nope"},
		{Action: "install", Port: 70000},
		{Action: "install", BaseURL: "ftp://bad"},
		{Action: "install", DataDir: "relative"},
		{Action: "install", Driver: "oracle"},
		{Action: "install", Driver: "postgres", DBPass: "x", DBPort: "bad"},
	}
	for _, c := range cases {
		if _, _, err := s.buildArgs(c); err == nil {
			t.Errorf("expected error for %+v", c)
		}
	}
	want := map[string]string{
		"status":        "status --app-dir " + appDir,
		"doctor":        "doctor --app-dir " + appDir,
		"backup":        "backup --yes --app-dir " + appDir,
		"verify-backup": "verify-backup --app-dir " + appDir,
		"backups":       "backups --app-dir " + appDir,
		"rollback":      "rollback --yes --app-dir " + appDir,
		"uninstall":     "uninstall --yes --app-dir " + appDir,
	}
	for action, expected := range want {
		args, gotAction, err := s.buildArgs(actionRequest{Action: action})
		if err != nil {
			t.Fatalf("%s: %v", action, err)
		}
		if gotAction != action || strings.Join(args, " ") != expected {
			t.Errorf("%s: got action=%q args=%q want %q", action, gotAction, strings.Join(args, " "), expected)
		}
	}
}

func TestBuildArgsAdvancedOptions(t *testing.T) {
	s, appDir := testInstaller(t)
	args, action, err := s.buildArgs(actionRequest{
		Action:         "install",
		Port:           8080,
		KeepBackups:    "10",
		BackupSchedule: "03:30",
		BackupRemote:   "backup@host.example:/srv/kernpad",
		ProxyDomain:    "blog.example.com",
		ProxyType:      "caddy",
	})
	if err != nil {
		t.Fatal(err)
	}
	if action != "install" {
		t.Fatalf("action = %q", action)
	}
	joined := strings.Join(args, " ")
	for _, want := range []string{
		"--keep-backups 10", "--backup-schedule 03:30",
		"--backup-remote backup@host.example:/srv/kernpad",
		"--proxy-domain blog.example.com", "--proxy-type caddy",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("args %q missing %q", joined, want)
		}
	}

	args, action, err = s.buildArgs(actionRequest{Action: "plan", Port: 8081, KeepBackups: "5"})
	if err != nil || action != "plan" || !strings.HasPrefix(strings.Join(args, " "), "plan --yes --binary ") {
		t.Fatalf("plan args=%q action=%q err=%v", strings.Join(args, " "), action, err)
	}

	// Existing upgrade still accepts advanced options while ignoring fresh-install settings.
	if err := os.WriteFile(filepath.Join(appDir, "kernpad.toml"), []byte("addr = \"127.0.0.1:8080\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	args, _, err = s.buildArgs(actionRequest{
		Action: "install", Port: 9999, KeepBackups: "7", BackupSchedule: "hourly",
		ProxyDomain: "example.com",
	})
	if err != nil {
		t.Fatal(err)
	}
	joined = strings.Join(args, " ")
	for _, want := range []string{"--keep-backups 7", "--backup-schedule hourly", "--proxy-domain example.com", "--proxy-type nginx"} {
		if !strings.Contains(joined, want) {
			t.Errorf("existing args %q missing %q", joined, want)
		}
	}
	for _, unwanted := range []string{"--port", "--base-url", "--driver"} {
		if strings.Contains(joined, unwanted) {
			t.Errorf("existing install should ignore %q: %q", unwanted, joined)
		}
	}

	bad := []actionRequest{
		{Action: "install", KeepBackups: "-1"},
		{Action: "install", KeepBackups: "10001"},
		{Action: "install", BackupSchedule: "03:30; reboot"},
		{Action: "install", BackupRemote: "host\nrm -rf /"},
		{Action: "install", ProxyDomain: "bad domain"},
		{Action: "install", ProxyDomain: "a.com", ProxyType: "apache"},
	}
	for _, c := range bad {
		if _, _, err := s.buildArgs(c); err == nil {
			t.Errorf("expected validation error for %+v", c)
		}
	}
}

func TestIndexContainsAdvancedControls(t *testing.T) {
	s, _ := testInstaller(t)
	h := s.Handler()
	req := httptest.NewRequest(http.MethodGet, "http://installer.local/", nil)
	req.AddCookie(&http.Cookie{Name: "kp_installer", Value: "test-token"})
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("index: got %d want 200", w.Code)
	}
	body := w.Body.String()
	for _, want := range []string{
		`data-action="doctor"`, `data-action="plan"`, `data-action="backup"`,
		`data-action="verify-backup"`, `id="backupSchedule"`, `id="proxyDomain"`,
		`id="backupRemote"`, `keepBackups:`, `proxyType:`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("installer UI missing %q", want)
		}
	}
}

func TestStatusHandlerShape(t *testing.T) {
	s, appDir := testInstaller(t)
	h := s.Handler()
	req := httptest.NewRequest(http.MethodGet, "http://installer.local/api/status", nil)
	req.AddCookie(&http.Cookie{Name: "kp_installer", Value: "test-token"})
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status: got %d want 200", w.Code)
	}
	var resp struct {
		Version  string `json:"version"`
		AppDir   string `json:"appDir"`
		Existing bool   `json:"existing"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Version != "1.0.0-test" || resp.AppDir != appDir || resp.Existing {
		t.Fatalf("unexpected status response: %+v", resp)
	}
}

func TestStatusDefaultsFromExistingConfig(t *testing.T) {
	s, appDir := testInstaller(t)
	config := "addr = \"127.0.0.1:18080\"\ndata_dir = \"/srv/kernpad-data\"\ndb_driver = \"postgres\"\nbase_url = \"https://blog.example.com\"\n"
	if err := os.WriteFile(filepath.Join(appDir, "kernpad.toml"), []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	h := s.Handler()
	req := httptest.NewRequest(http.MethodGet, "http://installer.local/api/status", nil)
	req.AddCookie(&http.Cookie{Name: "kp_installer", Value: "test-token"})
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status: got %d want 200", w.Code)
	}
	var resp struct {
		Existing bool `json:"existing"`
		Defaults struct {
			Port    int    `json:"port"`
			Driver  string `json:"driver"`
			BaseURL string `json:"baseUrl"`
			DataDir string `json:"dataDir"`
		} `json:"defaults"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if !resp.Existing || resp.Defaults.Port != 18080 || resp.Defaults.Driver != "postgres" ||
		resp.Defaults.BaseURL != "https://blog.example.com" || resp.Defaults.DataDir != "/srv/kernpad-data" {
		t.Fatalf("unexpected existing defaults: %+v", resp)
	}
}

func TestStatusDefaultsFallbackWithoutConfig(t *testing.T) {
	s, _ := testInstaller(t)
	d := s.configDefaults()
	if d["port"] != 8080 || d["driver"] != "sqlite" || d["baseUrl"] != "" || d["dataDir"] != "" {
		t.Fatalf("unexpected fallback defaults: %+v", d)
	}
}
