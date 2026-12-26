// Package installer provides the temporary, token-protected web installer
// available through `kernpad installer` (used by `install.sh web`).
package installer

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"database/sql"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	_ "github.com/go-sql-driver/mysql"
	_ "github.com/jackc/pgx/v5/stdlib"
)

//go:embed ui.html
var uiHTML string

// Options configures the web installer.
type Options struct {
	Addr    string
	Script  string
	Binary  string
	AppDir  string
	Version string
}

// Run starts the browser installer and blocks until interrupted.
func Run(args []string, version string) error {
	fs := flag.NewFlagSet("installer", flag.ContinueOnError)
	fs.SetOutput(os.Stdout)
	addr := fs.String("addr", "0.0.0.0:8090", "网页安装界面监听地址")
	script := fs.String("script", "", "install.sh 路径")
	binary := fs.String("binary", "", "待安装/升级的 Kernpad Linux 二进制")
	appDir := fs.String("app-dir", "/opt/kernpad", "Kernpad 应用目录")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if os.Geteuid() != 0 {
		return errors.New("请使用 root 运行图形安装界面（bash install.sh web 会自动检查）")
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if *binary == "" {
		*binary = exe
	}
	if *script == "" {
		*script = filepath.Join(filepath.Dir(exe), "install.sh")
	}
	scriptPath, err := filepath.Abs(*script)
	if err != nil {
		return err
	}
	binaryPath, err := filepath.Abs(*binary)
	if err != nil {
		return err
	}
	if st, err := os.Stat(scriptPath); err != nil || st.IsDir() {
		return fmt.Errorf("找不到安装脚本：%s（请把 install.sh 放在二进制同目录，或通过 -script 指定）", scriptPath)
	}
	if st, err := os.Stat(binaryPath); err != nil || st.IsDir() {
		return fmt.Errorf("找不到 Kernpad 二进制：%s", binaryPath)
	}
	if !validUnixPath(*appDir) {
		return fmt.Errorf("不安全的 -app-dir：%s", *appDir)
	}

	token := randomHex(16)
	opts := Options{
		Addr:    *addr,
		Script:  scriptPath,
		Binary:  binaryPath,
		AppDir:  strings.TrimRight(*appDir, "/"),
		Version: version,
	}
	if opts.AppDir == "" {
		opts.AppDir = "/opt/kernpad"
	}
	web := newWebInstaller(opts, token)

	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		return fmt.Errorf("监听 %s 失败: %w", *addr, err)
	}
	port := listenerPort(ln.Addr())
	fmt.Printf("\nKernpad 图形安装向导已启动（%s）\n", version)
	fmt.Printf("  安装脚本：%s\n  待安装程序：%s\n  应用目录：%s\n\n", scriptPath, binaryPath, opts.AppDir)
	fmt.Println("请在浏览器打开以下链接（任选一个能访问的地址）：")
	for _, u := range accessURLs(*addr, port, token) {
		fmt.Println("  " + u)
	}
	fmt.Printf("\n如果通过公网 IP 访问，请在宝塔 / 1Panel / 云安全组临时放行 TCP %s；\n", port)
	fmt.Println("安装完成后请回到本终端按 Ctrl+C 关闭图形界面。")

	srv := &http.Server{Handler: web.Handler(), ReadHeaderTimeout: 10 * time.Second}
	errCh := make(chan error, 1)
	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	select {
	case err := <-errCh:
		return err
	case <-stop:
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return srv.Shutdown(ctx)
}

type webInstaller struct {
	opts  Options
	token string
	mu    sync.Mutex
	jobs  map[string]*job
	busy  string
}

type job struct {
	mu         sync.Mutex
	ID         string
	Action     string
	Output     strings.Builder
	Running    bool
	Done       bool
	ExitCode   int
	StartedAt  time.Time
	FinishedAt time.Time
}

type jobWriter struct{ j *job }

func (w jobWriter) Write(p []byte) (int, error) {
	w.j.mu.Lock()
	defer w.j.mu.Unlock()
	w.j.Output.Write(p)
	return len(p), nil
}

type actionRequest struct {
	Action         string `json:"action"`
	Port           int    `json:"port"`
	BaseURL        string `json:"baseUrl"`
	DataDir        string `json:"dataDir"`
	Driver         string `json:"driver"`
	DSN            string `json:"dsn"`
	DBHost         string `json:"dbHost"`
	DBPort         string `json:"dbPort"`
	DBName         string `json:"dbName"`
	DBUser         string `json:"dbUser"`
	DBPass         string `json:"dbPass"`
	KeepBackups    string `json:"keepBackups"`
	BackupSchedule string `json:"backupSchedule"`
	BackupRemote   string `json:"backupRemote"`
	ProxyDomain    string `json:"proxyDomain"`
	ProxyType      string `json:"proxyType"`
	AcmeDomain     string `json:"acmeDomain"`
	AcmeEmail      string `json:"acmeEmail"`
	AcmeWebroot    string `json:"acmeWebroot"`
	AcmeStaging    bool   `json:"acmeStaging"`
}

func newWebInstaller(opts Options, token string) *webInstaller {
	return &webInstaller{opts: opts, token: token, jobs: map[string]*job{}}
}

func (s *webInstaller) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/", s.handleIndex)
	mux.HandleFunc("/api/status", s.handleStatus)
	mux.HandleFunc("/api/action", s.handleAction)
	mux.HandleFunc("/api/job", s.handleJob)
	mux.HandleFunc("/api/preflight", s.handlePreflight)
	mux.HandleFunc("/api/logs/download", s.handleLogDownload)
	mux.HandleFunc("/favicon.ico", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) })
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		mux.ServeHTTP(w, r)
	})
}

func (s *webInstaller) handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	if t := r.URL.Query().Get("token"); t != "" {
		if subtle.ConstantTimeCompare([]byte(t), []byte(s.token)) == 1 {
			http.SetCookie(w, &http.Cookie{
				Name:     "kp_installer",
				Value:    s.token,
				Path:     "/",
				HttpOnly: true,
				SameSite: http.SameSiteStrictMode,
			})
			http.Redirect(w, r, "/", http.StatusFound)
			return
		}
	}
	if !s.authed(r) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'unsafe-inline'; script-src 'unsafe-inline'; base-uri 'none'; frame-ancestors 'none'")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, authHTML)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'unsafe-inline'; script-src 'unsafe-inline'; connect-src 'self'; img-src 'self' data:; base-uri 'none'; frame-ancestors 'none'")
	_, _ = io.WriteString(w, strings.ReplaceAll(uiHTML, "__INSTALLER_TOKEN__", s.token))
}

func (s *webInstaller) authed(r *http.Request) bool {
	c, err := r.Cookie("kp_installer")
	if err != nil {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(c.Value), []byte(s.token)) == 1
}

func (s *webInstaller) handleStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "请使用 GET"})
		return
	}
	if !s.authed(r) {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "未授权"})
		return
	}
	existing := s.existing()
	statusText := s.statusText()
	defaults := map[string]any{"port": 8080, "driver": "sqlite", "baseUrl": "", "dataDir": ""}
	if existing {
		defaults = s.configDefaults()
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"version":    s.opts.Version,
		"script":     s.opts.Script,
		"binary":     s.opts.Binary,
		"appDir":     s.opts.AppDir,
		"existing":   existing,
		"statusText": statusText,
		"defaults":   defaults,
	})
}

// configDefaults reads the minimal connection defaults from an existing
// kernpad.toml so the web installer can show (and reuse in result links) the
// real listening port, base URL and data directory after an upgrade.
func (s *webInstaller) configDefaults() map[string]any {
	out := map[string]any{"port": 8080, "driver": "sqlite", "baseUrl": "", "dataDir": ""}
	b, err := os.ReadFile(filepath.Join(s.opts.AppDir, "kernpad.toml"))
	if err != nil {
		return out
	}
	for _, raw := range strings.Split(string(b), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		value = strings.TrimSpace(value)
		if idx := strings.Index(value, " #"); idx >= 0 {
			value = strings.TrimSpace(value[:idx])
		}
		if strings.HasPrefix(value, "\"") {
			if unquoted, err := strconv.Unquote(value); err == nil {
				value = unquoted
			}
		}
		switch key {
		case "addr":
			if idx := strings.LastIndex(value, ":"); idx >= 0 {
				if p, err := strconv.Atoi(value[idx+1:]); err == nil && p >= 1 && p <= 65535 {
					out["port"] = p
				}
			}
		case "base_url":
			out["baseUrl"] = strings.TrimSpace(value)
		case "data_dir":
			out["dataDir"] = strings.TrimSpace(value)
		case "db_driver":
			switch strings.ToLower(strings.TrimSpace(value)) {
			case "mysql", "mariadb":
				out["driver"] = "mysql"
			case "postgres", "postgresql", "pg":
				out["driver"] = "postgres"
			case "sqlite", "":
				out["driver"] = "sqlite"
			}
		}
	}
	return out
}

func (s *webInstaller) existing() bool {
	for _, p := range []string{
		filepath.Join(s.opts.AppDir, "bin", "kernpad"),
		filepath.Join(s.opts.AppDir, "kernpad"),
		filepath.Join(s.opts.AppDir, "kernpad.toml"),
	} {
		if _, err := os.Stat(p); err == nil {
			return true
		}
	}
	return false
}

func (s *webInstaller) statusText() string {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "bash", s.opts.Script, "status", "--app-dir", s.opts.AppDir)
	cmd.Dir = filepath.Dir(s.opts.Script)
	out, err := cmd.CombinedOutput()
	text := string(out)
	if err != nil && strings.TrimSpace(text) == "" {
		text = "读取状态失败：" + err.Error()
	}
	return text
}

func (s *webInstaller) handleJob(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "请使用 GET"})
		return
	}
	if !s.authed(r) {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "未授权"})
		return
	}
	id := r.URL.Query().Get("id")
	s.mu.Lock()
	j := s.jobs[id]
	s.mu.Unlock()
	if j == nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "找不到任务"})
		return
	}
	writeJSON(w, http.StatusOK, j.snapshot())
}

func (j *job) snapshot() map[string]any {
	j.mu.Lock()
	defer j.mu.Unlock()
	res := map[string]any{
		"id":       j.ID,
		"action":   j.Action,
		"output":   j.Output.String(),
		"running":  j.Running,
		"done":     j.Done,
		"exitCode": j.ExitCode,
	}
	if !j.StartedAt.IsZero() {
		res["startedAt"] = j.StartedAt.Format(time.RFC3339)
	}
	if !j.FinishedAt.IsZero() {
		res["finishedAt"] = j.FinishedAt.Format(time.RFC3339)
	}
	return res
}

func (s *webInstaller) handleAction(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "请使用 POST"})
		return
	}
	if !s.authed(r) {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "未授权"})
		return
	}
	headerToken := r.Header.Get("X-Kernpad-Token")
	if subtle.ConstantTimeCompare([]byte(headerToken), []byte(s.token)) != 1 {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "令牌校验失败，请刷新页面"})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	var req actionRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请求格式错误"})
		return
	}
	if strings.EqualFold(strings.TrimSpace(req.Action), "test-db") {
		msg, err := testDatabaseConnection(&req)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": msg})
		return
	}
	args, action, err := s.buildArgs(req)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	now := time.Now()
	j := &job{ID: randomHex(8), Action: action, Running: true, StartedAt: now}
	s.mu.Lock()
	if s.busy != "" {
		busy := s.busy
		s.mu.Unlock()
		writeJSON(w, http.StatusConflict, map[string]any{"error": "已有任务正在执行，请等待完成", "jobId": busy})
		return
	}
	s.jobs[j.ID] = j
	s.busy = j.ID
	s.mu.Unlock()
	go s.runJob(j, args)
	writeJSON(w, http.StatusAccepted, map[string]any{"jobId": j.ID, "action": action})
}

func (s *webInstaller) runJob(j *job, args []string) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "bash", append([]string{s.opts.Script}, args...)...)
	cmd.Dir = filepath.Dir(s.opts.Script)
	cmd.Env = append(os.Environ(), "TERM=dumb")
	w := jobWriter{j: j}
	cmd.Stdout = w
	cmd.Stderr = w
	err := cmd.Run()
	code := 0
	if err != nil {
		code = 1
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			code = ee.ExitCode()
		}
		_, _ = w.Write([]byte("\n[" + time.Now().Format("15:04:05") + "] 执行失败：" + err.Error() + "\n"))
	}
	j.mu.Lock()
	j.Done = true
	j.Running = false
	j.ExitCode = code
	j.FinishedAt = time.Now()
	j.mu.Unlock()
	s.mu.Lock()
	s.busy = ""
	s.mu.Unlock()
}

func (s *webInstaller) buildArgs(req actionRequest) ([]string, string, error) {
	action := strings.ToLower(strings.TrimSpace(req.Action))
	appDir := s.opts.AppDir
	switch action {
	case "status":
		return []string{"status", "--app-dir", appDir}, action, nil
	case "doctor":
		return []string{"doctor", "--app-dir", appDir}, action, nil
	case "backups":
		return []string{"backups", "--app-dir", appDir}, action, nil
	case "backup":
		return []string{"backup", "--yes", "--app-dir", appDir}, action, nil
	case "verify-backup":
		return []string{"verify-backup", "--app-dir", appDir}, action, nil
	case "rollback":
		return []string{"rollback", "--yes", "--app-dir", appDir}, action, nil
	case "uninstall":
		return []string{"uninstall", "--yes", "--app-dir", appDir}, action, nil
	case "logs":
		return []string{"logs", "--app-dir", appDir, "100"}, action, nil
	case "cert":
		domain := strings.TrimSpace(req.AcmeDomain)
		if domain == "" {
			domain = strings.TrimSpace(req.ProxyDomain)
		}
		if domain == "" || len(domain) > 253 || strings.ContainsAny(domain, " \t\r\n\x00'\"$`;|&<>") {
			return nil, "", errors.New("请填写要申请证书的域名，例如 blog.example.com")
		}
		args := []string{"cert", "--app-dir", appDir, "--acme-domain", domain}
		if email := strings.TrimSpace(req.AcmeEmail); email != "" {
			if len(email) > 254 || strings.ContainsAny(email, " \t\r\n\x00'\"$`;|&<>") {
				return nil, "", errors.New("证书邮箱格式不正确")
			}
			args = append(args, "--acme-email", email)
		}
		if webroot := strings.TrimSpace(req.AcmeWebroot); webroot != "" {
			if !validUnixPath(webroot) {
				return nil, "", errors.New("证书验证目录必须是安全的绝对路径，例如 /var/www/html")
			}
			args = append(args, "--acme-webroot", webroot)
		}
		if req.AcmeStaging {
			args = append(args, "--acme-staging")
		}
		pt := strings.ToLower(strings.TrimSpace(req.ProxyType))
		if pt == "" {
			pt = "nginx"
		}
		if pt != "nginx" && pt != "caddy" {
			return nil, "", errors.New("反向代理类型只能是 nginx 或 caddy")
		}
		args = append(args, "--proxy-type", pt)
		return args, action, nil
	case "install", "plan":
	default:
		return nil, "", errors.New("不支持的操作")
	}
	args := []string{action, "--yes", "--binary", s.opts.Binary, "--app-dir", appDir}
	if keep := strings.TrimSpace(req.KeepBackups); keep != "" {
		n, err := strconv.Atoi(keep)
		if err != nil || n < 0 || n > 10000 {
			return nil, "", errors.New("备份保留数量必须是 0-10000 之间的整数")
		}
		args = append(args, "--keep-backups", strconv.Itoa(n))
	}
	if sched := strings.TrimSpace(req.BackupSchedule); sched != "" {
		if len(sched) > 32 || strings.ContainsAny(sched, " \t\r\n'\"$`\\;|&") {
			return nil, "", errors.New("自动备份计划格式不正确，例如 03:30、hourly、daily 或 off")
		}
		args = append(args, "--backup-schedule", sched)
	}
	if remote := strings.TrimSpace(req.BackupRemote); remote != "" {
		if len(remote) > 300 || strings.ContainsAny(remote, "\r\n\x00") {
			return nil, "", errors.New("远端备份地址格式不正确")
		}
		args = append(args, "--backup-remote", remote)
	}
	if domain := strings.TrimSpace(req.ProxyDomain); domain != "" {
		if len(domain) > 253 || strings.ContainsAny(domain, " \t\r\n\x00'\"$`;|&<>") {
			return nil, "", errors.New("反向代理域名格式不正确，例如 blog.example.com")
		}
		proxyType := strings.ToLower(strings.TrimSpace(req.ProxyType))
		if proxyType == "" {
			proxyType = "nginx"
		}
		if proxyType != "nginx" && proxyType != "caddy" {
			return nil, "", errors.New("反向代理类型只能是 nginx 或 caddy")
		}
		args = append(args, "--proxy-domain", domain, "--proxy-type", proxyType)
	}
	if s.existing() {
		// The shell script detects the existing installation and ignores
		// database/port/base-url options; passing only the binary keeps the
		// upgrade deterministic and the log free of ignored-option warnings.
		return args, action, nil
	}
	port := req.Port
	if port == 0 {
		port = 8080
	}
	if port < 1 || port > 65535 {
		return nil, "", errors.New("端口必须在 1-65535 之间")
	}
	args = append(args, "--port", strconv.Itoa(port))
	if baseURL := strings.TrimSpace(req.BaseURL); baseURL != "" {
		if !strings.HasPrefix(baseURL, "http://") && !strings.HasPrefix(baseURL, "https://") {
			return nil, "", errors.New("站点访问地址需以 http:// 或 https:// 开头")
		}
		if strings.ContainsAny(baseURL, " \t\r\n") {
			return nil, "", errors.New("站点访问地址不能包含空白字符")
		}
		args = append(args, "--base-url", baseURL)
	}
	if dataDir := strings.TrimSpace(req.DataDir); dataDir != "" {
		if !validUnixPath(dataDir) {
			return nil, "", errors.New("数据目录必须是安全的绝对路径，例如 /opt/kernpad/data")
		}
		args = append(args, "--data-dir", dataDir)
	}
	driver := strings.ToLower(strings.TrimSpace(req.Driver))
	if driver == "" {
		driver = "sqlite"
	}
	switch driver {
	case "sqlite":
		return args, action, nil
	case "mysql", "mariadb", "postgres", "postgresql", "pg":
		if driver == "mariadb" {
			driver = "mysql"
		}
		if driver == "postgresql" || driver == "pg" {
			driver = "postgres"
		}
	default:
		return nil, "", errors.New("数据库类型只能是 sqlite、mysql 或 postgres")
	}
	args = append(args, "--driver", driver)
	if dsn := strings.TrimSpace(req.DSN); dsn != "" {
		if strings.ContainsAny(dsn, "\r\n\x00") {
			return nil, "", errors.New("数据库连接串包含非法字符")
		}
		args = append(args, "--dsn", dsn)
		return args, action, nil
	}
	host := strings.TrimSpace(req.DBHost)
	if host == "" {
		host = "127.0.0.1"
	}
	if strings.ContainsAny(host, " \t\r\n\x00") {
		return nil, "", errors.New("数据库主机包含非法字符")
	}
	defPort := "3306"
	if driver == "postgres" {
		defPort = "5432"
	}
	dbPort := strings.TrimSpace(req.DBPort)
	if dbPort == "" {
		dbPort = defPort
	}
	n, err := strconv.Atoi(dbPort)
	if err != nil || n < 1 || n > 65535 {
		return nil, "", errors.New("数据库端口必须在 1-65535 之间")
	}
	name := strings.TrimSpace(req.DBName)
	if name == "" {
		name = "kernpad"
	}
	user := strings.TrimSpace(req.DBUser)
	if user == "" {
		user = "kernpad"
	}
	if strings.ContainsAny(name+user, "\r\n\x00") {
		return nil, "", errors.New("数据库名或用户名包含非法字符")
	}
	if req.DBPass == "" {
		return nil, "", errors.New("使用 MySQL / PostgreSQL 时必须填写数据库密码")
	}
	if strings.ContainsAny(req.DBPass, "\r\n\x00") {
		return nil, "", errors.New("数据库密码包含非法字符")
	}
	args = append(args,
		"--db-host", host, "--db-port", dbPort, "--db-name", name,
		"--db-user", user, "--db-pass", req.DBPass,
	)
	return args, action, nil
}

// testDatabaseConnection performs a real driver-level ping/query against a
// fresh MySQL or PostgreSQL instance so the installer can surface credential
// or network problems before spending time on an install.
func testDatabaseConnection(req *actionRequest) (string, error) {
	driver := strings.ToLower(strings.TrimSpace(req.Driver))
	if driver == "" || driver == "sqlite" {
		return "SQLite 使用本地文件，无需连接测试", nil
	}
	timeout := 5 * time.Second
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	var dsn, kind string
	if dsnRaw := strings.TrimSpace(req.DSN); dsnRaw != "" {
		if strings.ContainsAny(dsnRaw, "\r\n\x00") {
			return "", errors.New("数据库连接串包含非法字符")
		}
		dsn = dsnRaw
	}
	switch driver {
	case "mysql", "mariadb":
		kind = "mysql"
		if dsn == "" {
			host := strings.TrimSpace(req.DBHost)
			if host == "" {
				host = "127.0.0.1"
			}
			port := strings.TrimSpace(req.DBPort)
			if port == "" {
				port = "3306"
			}
			name := strings.TrimSpace(req.DBName)
			if name == "" {
				name = "kernpad"
			}
			user := strings.TrimSpace(req.DBUser)
			if user == "" {
				user = "kernpad"
			}
			if req.DBPass == "" {
				return "", errors.New("请先填写数据库密码")
			}
			dsn = fmt.Sprintf("%s:%s@tcp(%s:%s)/%s?charset=utf8mb4&parseTime=true&timeout=5s", user, req.DBPass, host, port, name)
		}
	case "postgres", "postgresql", "pg":
		kind = "pgx"
		if dsn == "" {
			host := strings.TrimSpace(req.DBHost)
			if host == "" {
				host = "127.0.0.1"
			}
			port := strings.TrimSpace(req.DBPort)
			if port == "" {
				port = "5432"
			}
			name := strings.TrimSpace(req.DBName)
			if name == "" {
				name = "kernpad"
			}
			user := strings.TrimSpace(req.DBUser)
			if user == "" {
				user = "kernpad"
			}
			if req.DBPass == "" {
				return "", errors.New("请先填写数据库密码")
			}
			dsn = fmt.Sprintf("postgres://%s:%s@%s:%s/%s?sslmode=prefer&connect_timeout=5",
				user, req.DBPass, host, port, name)
		}
	default:
		return "", errors.New("数据库类型只能是 sqlite、mysql 或 postgres")
	}
	db, err := sql.Open(kind, dsn)
	if err != nil {
		return "", fmt.Errorf("无法打开数据库连接：%w", err)
	}
	defer db.Close()
	if err := db.PingContext(ctx); err != nil {
		return "", fmt.Errorf("连接数据库失败：%w", err)
	}
	var one int
	if err := db.QueryRowContext(ctx, "SELECT 1").Scan(&one); err != nil {
		return "", fmt.Errorf("数据库查询失败：%w", err)
	}
	return "数据库连接成功，账号密码与库名均可用", nil
}

func (s *webInstaller) handlePreflight(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet || !s.authed(r) {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "未授权"})
		return
	}
	type check struct {
		ID     string `json:"id"`
		Label  string `json:"label"`
		Status string `json:"status"`
		Detail string `json:"detail"`
	}
	checks := []check{}
	if os.Geteuid() == 0 {
		checks = append(checks, check{"root", "管理员权限", "ok", "当前为 root，可写入 systemd 与安装目录"})
	} else {
		checks = append(checks, check{"root", "管理员权限", "fail", "请使用 root 运行 Web 安装器"})
	}
	if _, err := exec.LookPath("bash"); err == nil {
		checks = append(checks, check{"bash", "Bash 与系统脚本", "ok", "已找到 bash"})
	} else {
		checks = append(checks, check{"bash", "Bash 与系统脚本", "fail", "缺少 bash"})
	}
	if _, err := exec.LookPath("systemctl"); err == nil {
		checks = append(checks, check{"systemd", "systemd 服务管理", "ok", "已找到 systemctl"})
	} else {
		checks = append(checks, check{"systemd", "systemd 服务管理", "warn", "未找到 systemctl，本机可能不是 systemd 系统"})
	}
	if dir := s.opts.AppDir; dir != "" {
		parent := filepath.Dir(dir)
		if stat, err := os.Stat(dir); err == nil && stat.IsDir() {
			probe := filepath.Join(dir, ".kp-install-probe")
			if err := os.WriteFile(probe, []byte("ok"), 0o600); err == nil {
				_ = os.Remove(probe)
				checks = append(checks, check{"appdir", "应用目录可写", "ok", dir + " 可正常写入"})
			} else {
				checks = append(checks, check{"appdir", "应用目录可写", "fail", err.Error()})
			}
		} else if st := parent; st != "" {
			if info, err := os.Stat(st); err == nil && info.IsDir() {
				checks = append(checks, check{"appdir", "应用目录", "warn", dir + " 尚未创建，安装时会自动创建"})
			} else {
				checks = append(checks, check{"appdir", "应用目录", "warn", "应用目录父级尚不存在，安装时会自动创建"})
			}
		}
	}
	if script := s.opts.Script; script != "" {
		if st, err := os.Stat(script); err == nil && st.Mode()&0o111 == 0 {
			checks = append(checks, check{"script", "安装脚本", "warn", "脚本不可执行，将以 bash 方式运行"})
		} else if err == nil {
			checks = append(checks, check{"script", "安装脚本", "ok", "已找到安装脚本"})
		} else {
			checks = append(checks, check{"script", "安装脚本", "fail", err.Error()})
		}
	}
	failed := false
	for _, c := range checks {
		if c.Status == "fail" {
			failed = true
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"checks": checks, "ok": !failed})
}

func (s *webInstaller) handleLogDownload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet || !s.authed(r) {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "未授权"})
		return
	}
	path := os.Getenv("KERNPAD_INSTALL_LOG")
	if strings.TrimSpace(path) == "" {
		path = "/var/log/kernpad-install.log"
	}
	data, err := os.ReadFile(path)
	if err != nil {
		http.Error(w, "安装日志暂不可读取："+err.Error(), http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="kernpad-install.log"`)
	_, _ = w.Write(data)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func randomHex(n int) string {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return fmt.Sprintf("%x", time.Now().UnixNano())
	}
	return hex.EncodeToString(buf)
}

func validUnixPath(p string) bool {
	if p == "" || p == "/" || !strings.HasPrefix(p, "/") {
		return false
	}
	if strings.ContainsAny(p, "\x00\r\n") {
		return false
	}
	if strings.Contains(p, "/../") || strings.HasSuffix(p, "/..") {
		return false
	}
	return true
}

func listenerPort(a net.Addr) string {
	if ta, ok := a.(*net.TCPAddr); ok {
		return strconv.Itoa(ta.Port)
	}
	_, port, err := net.SplitHostPort(a.String())
	if err != nil {
		return "8090"
	}
	return port
}

func accessURLs(addr, port, token string) []string {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		host = "0.0.0.0"
	}
	var hosts []string
	if host != "" && host != "0.0.0.0" && host != "::" && host != "[::]" {
		hosts = append(hosts, host)
	} else {
		hosts = append(hosts, "127.0.0.1")
		if ifaces, err := net.Interfaces(); err == nil {
			for _, iface := range ifaces {
				if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
					continue
				}
				addrs, err := iface.Addrs()
				if err != nil {
					continue
				}
				for _, a := range addrs {
					ipNet, ok := a.(*net.IPNet)
					if !ok {
						continue
					}
					ip := ipNet.IP.To4()
					if ip == nil || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
						continue
					}
					hosts = append(hosts, ip.String())
				}
			}
		}
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(hosts))
	for _, h := range hosts {
		if seen[h] {
			continue
		}
		seen[h] = true
		if strings.Contains(h, ":") && !strings.HasPrefix(h, "[") {
			h = "[" + h + "]"
		}
		out = append(out, fmt.Sprintf("http://%s:%s/?token=%s", h, port, token))
	}
	return out
}

const authHTML = `<!doctype html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="color-scheme" content="dark">
<title>Kernpad 图形安装向导 · 需要令牌</title>
<style>
:root{color-scheme:dark;--ink:#f5f2ff;--muted:#a9a1c8;--line:rgba(255,255,255,.12);--mono:ui-monospace,"SFMono-Regular",Menlo,Consolas,monospace;--sans:"Inter","SF Pro Text","Segoe UI","PingFang SC","Microsoft YaHei",sans-serif}
*{box-sizing:border-box}
html,body{margin:0;min-height:100%}
body{min-height:100vh;display:flex;align-items:center;justify-content:center;padding:28px;overflow-x:hidden;color:var(--ink);font-family:var(--sans);
  background:
    radial-gradient(760px 560px at 18% 8%,rgba(107,84,255,.36),transparent 62%),
    radial-gradient(640px 480px at 88% 92%,rgba(48,197,214,.18),transparent 60%),
    radial-gradient(500px 400px at 80% 10%,rgba(184,112,255,.18),transparent 62%),
    linear-gradient(160deg,#17122f 0%,#0f0c22 55%,#0a0818 100%);
}
body::before{content:"";position:fixed;inset:0;pointer-events:none;opacity:.4;
  background-image:radial-gradient(rgba(255,255,255,.16) .7px,transparent .8px);background-size:22px 22px;
  mask-image:linear-gradient(180deg,#000,transparent 74%);-webkit-mask-image:linear-gradient(180deg,#000,transparent 74%);
}
.scene{position:relative;width:100%;max-width:480px}
.rings{position:absolute;left:50%;top:46%;width:540px;height:540px;transform:translate(-50%,-50%);pointer-events:none;opacity:.5;z-index:0}
.rings i{position:absolute;inset:0;border-radius:50%;border:1px solid rgba(178,162,255,.22)}
.rings i:nth-child(2){inset:62px;border-color:rgba(130,226,236,.2);border-style:dashed}
.rings i:nth-child(3){inset:126px;border-color:rgba(178,162,255,.16)}
.card{position:relative;z-index:1;padding:34px 32px 30px;border-radius:28px;background:linear-gradient(165deg,rgba(31,25,64,.86),rgba(15,12,35,.9));border:1px solid rgba(255,255,255,.13);box-shadow:0 36px 90px rgba(0,0,0,.5),inset 0 1px 0 rgba(255,255,255,.12);backdrop-filter:blur(18px)}
.brand{display:flex;align-items:center;gap:12px;margin-bottom:26px}
.mark{width:44px;height:44px;flex:none;border-radius:14px;display:grid;place-items:center;font-weight:800;font-size:21px;color:#fff;
  background:linear-gradient(140deg,#6f5bff,#a26bff 60%,#e2a2ff);box-shadow:0 12px 28px rgba(96,70,255,.45),inset 0 1px 0 rgba(255,255,255,.35)}
.brand-copy{display:flex;flex-direction:column;line-height:1.25}
.brand-copy b{font-size:17px;letter-spacing:.3px}
.brand-copy small{font-size:10px;letter-spacing:.18em;text-transform:uppercase;color:#aaa2cf;margin-top:3px}
.badge{margin-left:auto;display:inline-flex;align-items:center;gap:6px;padding:6px 10px;border-radius:999px;border:1px solid var(--line);background:rgba(255,255,255,.05);font-size:10.5px;color:#c9c2e8;white-space:nowrap}
.badge i{width:6px;height:6px;border-radius:50%;background:#58e2c2;box-shadow:0 0 0 3px rgba(88,226,194,.16)}
.eyebrow{font-size:10px;letter-spacing:.22em;text-transform:uppercase;color:#9d93d2;font-weight:700;margin:0 0 10px}
h1{margin:0 0 10px;font-family:"Noto Serif SC","Songti SC","STSong",Georgia,serif;font-weight:600;font-size:30px;line-height:1.35;letter-spacing:.3px;color:#fbf9ff}
p{margin:0;color:var(--muted);font-size:13px;line-height:1.8}
.field{margin-top:24px}
.field label{display:block;font-size:12px;font-weight:600;color:#d7d1f2;margin-bottom:8px;letter-spacing:.03em}
.input-wrap{position:relative}
input{width:100%;height:50px;padding:0 46px 0 15px;border-radius:14px;border:1px solid rgba(255,255,255,.16);background:rgba(8,6,22,.66);color:#fff;font-size:14px;font-family:var(--mono);outline:none;transition:border-color .16s,box-shadow .16s,background .16s}
input::placeholder{color:#6f688f;font-family:var(--sans)}
input:hover{border-color:rgba(255,255,255,.28)}
input:focus{border-color:#8873ff;background:rgba(8,6,22,.9);box-shadow:0 0 0 4px rgba(120,98,255,.2)}
.input-ic{position:absolute;right:15px;top:50%;transform:translateY(-50%);width:16px;height:16px;color:#8179a6;pointer-events:none}
button{margin-top:14px;width:100%;min-height:50px;border:0;border-radius:14px;display:inline-flex;align-items:center;justify-content:center;gap:8px;
  background:linear-gradient(135deg,#5844f2 0%,#775bff 52%,#a268ff 100%);color:#fff;font-weight:700;font-size:14px;letter-spacing:.02em;cursor:pointer;
  box-shadow:0 16px 34px rgba(88,68,242,.34),inset 0 1px 0 rgba(255,255,255,.24);transition:transform .12s,filter .15s;font-family:var(--sans)}
button:hover{transform:translateY(-1px);filter:brightness(1.07)}
button:active{transform:translateY(0)}
button:focus-visible{outline:2px solid #b6a9ff;outline-offset:3px}
button svg{width:16px;height:16px}
.hint{margin-top:14px;padding-top:14px;border-top:1px solid rgba(255,255,255,.09);display:flex;align-items:flex-start;gap:8px;color:#8f88b0;font-size:11.5px;line-height:1.7}
.hint svg{width:14px;height:14px;flex:none;margin-top:2px;color:#9b8dff}
code{font-family:var(--mono);font-size:11px;color:#d3cbff;background:rgba(123,103,255,.14);border:1px solid rgba(155,138,255,.18);padding:1px 6px;border-radius:6px;word-break:break-all}
.safe{margin-top:18px;display:flex;align-items:center;justify-content:center;gap:7px;color:#77708f;font-size:10.5px;letter-spacing:.04em}
.safe i{width:5px;height:5px;border-radius:50%;background:#4dd6a5}
@media(max-width:480px){
  body{padding:16px}
  .card{padding:26px 20px 22px;border-radius:22px}
  h1{font-size:25px}
  .rings{width:420px;height:420px}
  .badge{display:none}
}
@media(prefers-reduced-motion:reduce){*{transition:none!important;animation:none!important}}
</style>
</head>
<body>
<main class="scene">
  <div class="rings" aria-hidden="true"><i></i><i></i><i></i></div>
  <section class="card" aria-labelledby="authTitle">
    <div class="brand">
      <span class="mark" aria-hidden="true">K</span>
      <span class="brand-copy"><b>Kernpad</b><small>Deployment Studio</small></span>
      <span class="badge"><i></i>临时令牌保护</span>
    </div>
    <p class="eyebrow">Protected access</p>
    <h1 id="authTitle">Kernpad 图形安装向导</h1>
    <p>这是一个仅本次运行有效的受保护页面。请粘贴启动终端里打印的完整链接，或直接输入链接中 <code>token=</code> 后面的令牌。</p>
    <div class="field">
      <label for="t">安装令牌 token</label>
      <div class="input-wrap">
        <input id="t" autocomplete="off" placeholder="粘贴完整链接或安装令牌" autofocus spellcheck="false">
        <svg class="input-ic" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><rect x="4" y="10" width="16" height="10" rx="3"/><path d="M8 10V7a4 4 0 0 1 8 0v3"/></svg>
      </div>
    </div>
    <button type="button" onclick="go()">进入安装界面 <span aria-hidden="true">→</span></button>
    <div class="hint">
      <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><circle cx="12" cy="12" r="9"/><path d="M12 11v5M12 7.5v.5"/></svg>
      <span>安装完成后，在服务器终端按 <code>Ctrl+C</code> 关闭本界面。</span>
    </div>
  </section>
  <div class="safe"><i></i>令牌只保存在当前浏览器标签页 · 不写入磁盘</div>
</main>
<script>
function go(){
  var v=document.getElementById('t').value.trim();
  if(!v){return}
  try{v=new URL(v).searchParams.get('token')||v}catch(e){}
  location.href='/?token='+encodeURIComponent(v);
}
document.getElementById('t').addEventListener('keydown',function(e){if(e.key==='Enter'){go()}});
</script>
</body>
</html>`
