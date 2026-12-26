// Command kernpad runs the Kernpad CMS: a single-binary, SQLite-backed blog
// and content system with a server-rendered public site and a Vue admin.
package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/tls"
	"database/sql"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/crypto/acme/autocert"

	kernpad "kernpad"
	"kernpad/internal/auth"
	"kernpad/internal/config"
	"kernpad/internal/db"
	"kernpad/internal/installer"
	"kernpad/internal/logring"
	"kernpad/internal/media"
	"kernpad/internal/plugin"
	"kernpad/internal/render"
	"kernpad/internal/server"
	"kernpad/internal/storage"
	"kernpad/internal/store"
	"kernpad/internal/theme"
	"kernpad/internal/update"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "installer" {
		if err := installer.Run(os.Args[2:], kernpad.Version); err != nil {
			fmt.Fprintln(os.Stderr, "安装界面错误:", err)
			os.Exit(1)
		}
		return
	}
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "启动失败:", err)
		os.Exit(1)
	}
}

func run() error {
	var (
		configPath = flag.String("config", "kernpad.toml", "配置文件路径")
		addr       = flag.String("addr", "", "监听地址，例如 127.0.0.1:8080（覆盖配置）")
		showVer    = flag.Bool("version", false, "打印版本号后退出")
		openPage   = flag.Bool("open", false, "open the site in the default browser after start")
		migrateDB  = flag.String("migrate-db", "", "将 .kpjson 逻辑备份跨数据库导入到当前数据库配置后退出")
		reusePort  = flag.Bool("reuseport", false, "启用 SO_REUSEPORT（Linux，用于零停机并行切换）")
	)
	flag.Parse()
	if *showVer {
		fmt.Println("Kernpad", kernpad.Version)
		return nil
	}

	loaded := config.Load(*configPath)
	cfg := &loaded
	if *addr != "" {
		cfg.Addr = *addr
	}
	if cfg.Env == "" {
		cfg.Env = "production"
	}
	applyDefaults(cfg)
	for _, dir := range []string{cfg.DataDir, cfg.MediaDir, cfg.PluginDir, cfg.BackupDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("无法创建目录 %s: %w", dir, err)
		}
	}
	// Bootstrap logger: settings that live in the database (log level, ACME,
	// backup schedule) are applied after the store opens, so early messages
	// go to stdout only.
	bootLogger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	if exe, exeErr := update.ExePath(); exeErr == nil {
		if rec, recovered, recErr := update.RecoverInterruptedUpdate(cfg.DataDir, exe, kernpad.Version); recErr != nil {
			bootLogger.Warn("检查升级中断状态失败", "err", recErr)
		} else if recovered && rec != nil {
			bootLogger.Warn("检测到上次升级中断，已自动完成处理",
				"status", rec.Status, "message", rec.Message, "restored_backup", rec.RestoredBackup,
				"current_version", rec.CurrentVersion, "cleaned_files", rec.CleanedFiles)
		}
	}

	// A pending restore recorded by the admin panel is applied before the
	// database is opened, so the swap cannot race live connections.
	if err := applyPendingRestore(cfg, bootLogger); err != nil {
		bootLogger.Warn("恢复备份失败，继续使用当前数据库", "err", err)
	}

	driver, err := db.ParseDriver(cfg.DBDriver)
	if err != nil {
		return err
	}
	database, err := db.Open(driver, cfg.DBPath, cfg.DSN)
	if err != nil {
		return fmt.Errorf("打开数据库: %w", err)
	}
	defer database.Close()
	if *migrateDB != "" {
		if err := migrateDatabase(*migrateDB, database); err != nil {
			return fmt.Errorf("数据库迁移失败: %w", err)
		}
		return nil
	}
	st := store.New(database)
	if err := st.SetDataDir(cfg.DataDir); err != nil {
		return fmt.Errorf("加载设置加密密钥: %w", err)
	}
	_ = auth.SetOverrides(st.Settings(context.Background())["auth.role_perms"])
	_ = auth.SetCustomRoles(st.Settings(context.Background())["auth.custom_roles"])
	wm := st.Settings(context.Background())
	media.SetWatermark(wm["media.watermark"] == "1", wm["media.watermark_text"])
	if setCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second); cancel != nil {
		if cfg := storage.FromSettings(st.Settings(setCtx)); cfg.Enabled() && cfg.Ready() {
			st.MediaBaseURL = cfg.BaseURL()
		}
		cancel()
	}

	// Database-backed runtime settings override the file for logging and
	// automatic HTTPS; they are read once at boot.
	applyRuntimeSettings(cfg, st.Settings(context.Background()))
	if cfg.LogFile == "" {
		cfg.LogFile = filepath.Join(cfg.DataDir, "logs", "kernpad.log")
	}
	logSink := io.Writer(os.Stdout)
	if logFile, err := logring.NewRotatingFile(cfg.LogFile, cfg.LogMaxMB, cfg.LogKeep); err == nil {
		defer logFile.Close()
		logSink = io.MultiWriter(os.Stdout, logFile)
	} else {
		fmt.Fprintln(os.Stderr, "open log file failed, logging to stdout only:", err)
	}
	ring := logring.New(newSlogHandler(cfg.LogLevel, logSink), 400)
	logger := slog.New(ring)
	slog.SetDefault(logger)

	set, err := theme.Load(embeddedThemes(), cfg.ThemeDir)
	if err != nil {
		return fmt.Errorf("加载主题: %w", err)
	}
	if err := kernpad.DeployBundledPlugins(cfg.PluginDir); err != nil {
		logger.Warn("内置插件目录写入失败", "err", err)
	}
	if err := kernpad.DeployBundledMarket(cfg.DataDir); err != nil {
		logger.Warn("内置主题市场写入失败", "err", err)
	}
	plugins, err := plugin.New(context.Background(), st, cfg.PluginDir)
	if err != nil {
		logger.Warn("插件运行时不可用，已禁用插件", "err", err)
		plugins = nil
	}
	if plugins != nil {
		plugins.SetAppVersion(kernpad.Version)
		defer plugins.Close(context.Background())
		plugins.LoadEnabled(context.Background())
	}

	srv := server.New(cfg, database, st, set, plugins,
		mustSub(kernpad.FS, "web"), mustSub(kernpad.FS, "assets"), mustSub(kernpad.FS, "themes"),
		logger, kernpad.Version)
	if srv.LogRing == nil {
		srv.LogRing = ring.Lines
	}

	if landingFS, err := fs.Sub(kernpad.FS, "landing"); err == nil {
		if ls, err := render.LoadLanding(landingFS); err == nil {
			srv.Landing = ls
		} else {
			logger.Warn("落地页模板加载失败", "err", err)
		}
	}

	workCtx, workCancel := context.WithCancel(context.Background())
	defer workCancel()
	srv.StartWorkers(workCtx)
	go func() {
		if n, err := st.RebuildAllMediaRefs(workCtx); err != nil {
			logger.Warn("media refs backfill failed", "err", err)
		} else {
			logger.Info("media refs backfilled", "contents", n)
		}
	}()

	httpServer := &http.Server{
		Addr:              cfg.Addr,
		Handler:           srv,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       600 * time.Second,
		WriteTimeout:      600 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	logger.Info("Kernpad 已启动", "addr", cfg.Addr, "data", cfg.DataDir, "env", cfg.Env, "version", kernpad.Version)
	if *openPage {
		go openWhenReady(cfg, logger)
	}
	if !st.Installed(context.Background()) {
		logger.Info("尚未安装，请在浏览器打开 /install 完成初始化", "url", "http://"+displayAddr(cfg.Addr)+"/install")
	}

	errCh := make(chan error, 1)
	go func() {
		ln, err := listenAddr(cfg.Addr, *reusePort)
		if err != nil {
			errCh <- err
			return
		}
		if cfg.ACMEDomain != "" {
			// Automatic HTTPS: HTTP-01 challenge on :80, certificate in
			// data/acme so renewals survive restarts.
			cache := autocert.DirCache(filepath.Join(cfg.DataDir, "acme"))
			m := &autocert.Manager{
				Prompt:     autocert.AcceptTOS,
				HostPolicy: autocert.HostWhitelist(cfg.ACMEDomain),
				Cache:      cache,
				Email:      cfg.ACMEEmail,
			}
			go func() { _ = http.ListenAndServe(":80", m.HTTPHandler(nil)) }()
			httpServer.TLSConfig = &tls.Config{
				GetCertificate: m.GetCertificate,
				NextProtos:     []string{"h2", "http/1.1"},
				MinVersion:     tls.VersionTLS12,
			}
			logger.Info("ACME 已启用", "domain", cfg.ACMEDomain, "addr", cfg.Addr)
			if err := httpServer.ServeTLS(ln, "", ""); err != nil && !errors.Is(err, http.ErrServerClosed) {
				errCh <- err
			}
			return
		}
		if err := httpServer.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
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

	logger.Info("正在关闭…")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return httpServer.Shutdown(ctx)
}

// migrateDatabase imports a gzip-compressed .kpjson logical backup into the
// configured target database, accepting dumps created by another driver.
func migrateDatabase(path string, database *db.DB) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var reader io.Reader = bytes.NewReader(raw)
	if len(raw) >= 2 && raw[0] == 0x1f && raw[1] == 0x8b {
		gz, err := gzip.NewReader(bytes.NewReader(raw))
		if err != nil {
			return err
		}
		defer gz.Close()
		reader = gz
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	dump, err := database.RestoreFromMigration(ctx, reader)
	if err != nil {
		return err
	}
	rows := 0
	for _, t := range dump.Tables {
		rows += len(t.Rows)
	}
	fmt.Printf("迁移完成：%d 张表，%d 行数据，来源驱动 %s，结构版本 %d\n", len(dump.Tables), rows, dump.Driver, dump.SchemaVersion)
	return nil
}

func applyDefaults(cfg *config.Config) {
	if cfg.Addr == "" {
		cfg.Addr = "127.0.0.1:8080"
	}
	if cfg.DataDir == "" {
		cfg.DataDir = "data"
	}
	if cfg.DBPath == "" {
		cfg.DBPath = filepath.Join(cfg.DataDir, "kernpad.db")
	}
	if cfg.MediaDir == "" {
		cfg.MediaDir = filepath.Join(cfg.DataDir, "media")
	}
	if cfg.ThemeDir == "" {
		cfg.ThemeDir = "themes"
	}
	if cfg.PluginDir == "" {
		cfg.PluginDir = filepath.Join(cfg.DataDir, "plugins")
	}
	if cfg.BackupDir == "" {
		cfg.BackupDir = filepath.Join(cfg.DataDir, "backups")
	}
	if cfg.LogLevel == "" {
		cfg.LogLevel = "info"
	}
	if cfg.Secret == "" {
		cfg.Secret = randomSecret()
	}
}

// applyRuntimeSettings lets the admin panel tune logging and automatic HTTPS
// without editing the config file; values are read once at startup.
func applyRuntimeSettings(cfg *config.Config, set map[string]string) {
	if v := strings.TrimSpace(set["log.level"]); v != "" {
		cfg.LogLevel = v
	}
	if v := strings.TrimSpace(set["log.file"]); v != "" {
		cfg.LogFile = v
	}
	if v, err := strconv.Atoi(strings.TrimSpace(set["log.max_mb"])); err == nil && v > 0 {
		cfg.LogMaxMB = v
	}
	if v, err := strconv.Atoi(strings.TrimSpace(set["log.keep"])); err == nil && v >= 0 {
		cfg.LogKeep = v
	}
	if v := strings.TrimSpace(set["acme.domain"]); v != "" {
		cfg.ACMEDomain = v
		if cfg.ACMEEmail == "" {
			cfg.ACMEEmail = strings.TrimSpace(set["acme.email"])
		}
	}
}

func randomSecret() string {
	buf := make([]byte, 32)
	f, err := os.Open("/dev/urandom")
	if err == nil {
		defer f.Close()
		if _, err := io.ReadFull(f, buf); err == nil {
			return fmt.Sprintf("%x", buf)
		}
	}
	return fmt.Sprintf("%d", time.Now().UnixNano())
}

func embeddedThemes() fs.FS {
	sub, err := fs.Sub(kernpad.FS, "themes")
	if err != nil {
		return nil
	}
	return sub
}

func newSlogHandler(level string, w io.Writer) slog.Handler {
	var lv slog.Level
	switch strings.ToLower(level) {
	case "debug":
		lv = slog.LevelDebug
	case "warn":
		lv = slog.LevelWarn
	case "error":
		lv = slog.LevelError
	default:
		lv = slog.LevelInfo
	}
	return slog.NewTextHandler(w, &slog.HandlerOptions{Level: lv})
}

func displayAddr(addr string) string {
	if strings.HasPrefix(addr, ":") {
		return "127.0.0.1" + addr
	}
	if strings.HasPrefix(addr, "0.0.0.0:") {
		return "127.0.0.1:" + strings.TrimPrefix(addr, "0.0.0.0:")
	}
	return addr
}

// applyPendingRestore swaps in a backup created by the admin restore action.
func applyPendingRestore(cfg *config.Config, logger *slog.Logger) error {
	marker := filepath.Join(cfg.DataDir, "restore.pending")
	data, err := os.ReadFile(marker)
	if err != nil {
		return nil
	}
	name := strings.TrimSpace(string(data))
	if name == "" || strings.Contains(name, "..") || strings.ContainsAny(name, `/\`) {
		_ = os.Remove(marker)
		return errors.New("恢复标记内容不合法")
	}
	dir := cfg.BackupDir
	if dir == "" {
		dir = filepath.Join(cfg.DataDir, "backups")
	}
	src := filepath.Join(dir, name)
	if _, err := os.Stat(src); err != nil {
		_ = os.Remove(marker)
		return fmt.Errorf("备份文件不存在: %s", name)
	}
	// Validate the candidate database before touching the live file. A corrupt
	// snapshot must leave the running database untouched and be isolated so the
	// restore can be retried or rolled back.
	ro, err := sql.Open("sqlite", "file:"+src+"?mode=ro&immutable=1")
	if err == nil {
		var n int
		verr := ro.QueryRow(`SELECT COUNT(*) FROM kp_meta`).Scan(&n)
		if verr == nil {
			var qc string
			_ = ro.QueryRow(`PRAGMA quick_check(1)`).Scan(&qc)
			if qc != "" && qc != "ok" {
				verr = fmt.Errorf("quick_check: %s", qc)
			}
		}
		_ = ro.Close()
		if verr != nil {
			bad := src + ".failed-" + time.Now().Format("20060102-150405")
			_ = os.Rename(src, bad)
			_ = os.Remove(marker)
			updateRestoreRecord(cfg, "failed", "备份验证失败，保留当前数据库："+verr.Error())
			return fmt.Errorf("恢复前校验失败，保留当前数据库: %w", verr)
		}
	} else {
		_ = os.Remove(marker)
		return fmt.Errorf("无法校验恢复备份: %w", err)
	}
	tmp := cfg.DBPath + ".restore"
	if err := copyFile(src, tmp); err != nil {
		return err
	}
	// keep one generation of the previous database for manual recovery
	if _, err := os.Stat(cfg.DBPath); err == nil {
		_ = copyFile(cfg.DBPath, cfg.DBPath+".before-restore")
	}
	if err := os.Rename(tmp, cfg.DBPath); err != nil {
		return err
	}
	// Drop the previous database's WAL/SHM sidecars: leaving them behind lets
	// SQLite replay newer frames on top of the restored file, silently undoing
	// the restore (observed during the v1.1 acceptance run).
	for _, suffix := range []string{"-wal", "-shm"} {
		if err := os.Remove(cfg.DBPath + suffix); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	// Decrypted temporary backups are single use.
	if strings.HasPrefix(name, "restore-") {
		_ = os.Remove(src)
	}
	_ = os.Remove(marker)
	updateRestoreRecord(cfg, "applied", "恢复已在启动时验证并生效")
	logger.Info("已从备份恢复数据库", "file", name)
	return nil
}

// updateRestoreRecord updates data/restore.last.json status after a pending
// restore is applied (or rejected) during startup.
func updateRestoreRecord(cfg *config.Config, status, message string) {
	path := filepath.Join(cfg.DataDir, "restore.last.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var rec map[string]any
	if json.Unmarshal(raw, &rec) != nil {
		return
	}
	rec["status"] = status
	rec["message"] = message
	rec["updated_at"] = time.Now().UTC().Format(time.RFC3339)
	if data, err := json.MarshalIndent(rec, "", "  "); err == nil {
		_ = os.WriteFile(path, data, 0o600)
	}
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// mustSub returns a sub-tree of an embed.FS; embed paths are compile-time
// constants, so a missing directory is a programming error.
func mustSub(fsys fs.FS, dir string) fs.FS {
	sub, err := fs.Sub(fsys, dir)
	if err != nil {
		panic("embed 目录缺失: " + dir)
	}
	return sub
}

// openWhenReady waits for the local health endpoint and then opens the site in
// the default browser. It is used by the Windows installer / start.bat so a
// double-click lands on the site instead of a console window.
func openWhenReady(cfg *config.Config, logger *slog.Logger) {
	scheme := "http"
	if cfg.ACMEDomain != "" {
		scheme = "https"
	}
	url := scheme + "://" + displayAddr(cfg.Addr) + "/"
	health := "http://" + displayAddr(cfg.Addr) + "/healthz"
	client := &http.Client{Timeout: 2 * time.Second}
	for i := 0; i < 40; i++ {
		if resp, err := client.Get(health); err == nil {
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				break
			}
		}
		time.Sleep(250 * time.Millisecond)
	}
	if err := launchBrowser(url); err != nil {
		logger.Warn("could not open browser", "err", err, "url", url)
	}
}

// launchBrowser opens url with the platform's default handler.
func launchBrowser(url string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	case "darwin":
		cmd = exec.Command("open", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	return cmd.Start()
}
