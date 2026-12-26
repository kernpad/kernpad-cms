package server

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"kernpad/internal/storage"
)

const siteBundleVersion = 1

// isSiteBundleName reports whether name is a full-site tar.gz archive (plain or
// encrypted). The archive holds the database plus media/, themes/, plugins/ and
// the settings encryption key.
func isSiteBundleName(name string) bool {
	return strings.HasSuffix(name, ".tar.gz") || strings.HasSuffix(name, ".tar.gz.enc")
}

// isBackupFileName reports whether name is any recognised backup archive.
func isBackupFileName(name string) bool {
	if isSiteBundleName(name) {
		return true
	}
	for _, ext := range []string{".db", ".db.enc", ".kpjson", ".kpjson.enc"} {
		if strings.HasSuffix(name, ext) {
			return true
		}
	}
	return false
}

type siteBundleManifest struct {
	Version       int       `json:"version"`
	AppVersion    string    `json:"app_version"`
	CreatedAt     time.Time `json:"created_at"`
	Driver        string    `json:"driver"`
	SchemaVersion int       `json:"schema_version"`
	DBFile        string    `json:"db_file"`
	DBBytes       int64     `json:"db_bytes"`
	DBSha256      string    `json:"db_sha256"`
	MediaFiles    int       `json:"media_files"`
	ThemeFiles    int       `json:"theme_files"`
	PluginFiles   int       `json:"plugin_files"`
	S3MediaFiles  int       `json:"s3_media_files,omitempty"`
	HasSettings   bool      `json:"has_settings_key"`
}

type siteFile struct {
	abs string
	arc string
}

func collectSiteFiles(root, prefix string) ([]siteFile, error) {
	var out []siteFile
	info, err := os.Stat(root)
	if err != nil {
		if os.IsNotExist(err) {
			return out, nil
		}
		return nil, err
	}
	if !info.IsDir() {
		return out, nil
	}
	err = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if p == root {
			return nil
		}
		name := d.Name()
		if strings.HasPrefix(name, ".") {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		if d.IsDir() {
			ln := strings.ToLower(name)
			if strings.Contains(ln, "backup") && (prefix == "themes" || prefix == "plugins") {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		out = append(out, siteFile{abs: p, arc: prefix + "/" + filepath.ToSlash(rel)})
		return nil
	})
	sort.Slice(out, func(i, j int) bool { return out[i].arc < out[j].arc })
	return out, err
}

func sha256File(path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

func addTarFile(tw *tar.Writer, path, name string, mode int64) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if mode == 0 {
		mode = 0o644
	}
	hdr := &tar.Header{Name: name, Mode: mode, Size: info.Size(), ModTime: info.ModTime(), Typeflag: tar.TypeReg}
	if err := tw.WriteHeader(hdr); err != nil {
		return err
	}
	_, err = io.Copy(tw, f)
	return err
}

func uniqueBackupName(dir, stem, suffix string) string {
	name := stem + suffix
	for i := 2; ; i++ {
		if _, err := os.Stat(filepath.Join(dir, name)); os.IsNotExist(err) {
			return name
		}
		name = fmt.Sprintf("%s-%d%s", stem, i, suffix)
	}
}

func (s *Server) createSiteBackup(ctx context.Context) (string, int64, bool, error) {
	dir := s.backupDir()
	name, info, encrypted, err := s.buildSiteBackup(ctx, dir, "kernpad-site-")
	if err != nil {
		return "", 0, false, err
	}
	st := s.Store.Settings(ctx)
	s.emit("backup.created", map[string]any{"file": name, "size": info.Size(), "encrypted": encrypted, "site": true})
	if mirror := strings.TrimSpace(st["ops.backup_mirror"]); mirror != "" {
		if dst, err := mirrorBackup(filepath.Join(dir, name), mirror, name); err != nil {
			s.Logger.Warn("backup mirror failed", "dir", mirror, "err", err)
		} else {
			s.emit("backup.mirrored", map[string]any{"file": name, "mirror": dst})
		}
	}
	s.uploadBackupRemote(ctx, filepath.Join(dir, name), name)
	return name, info.Size(), encrypted, nil
}

// buildSiteBackup writes a complete, portable snapshot of the site: database,
// media library, custom themes, plugins and the settings encryption key.
func (s *Server) buildSiteBackup(ctx context.Context, dir, prefix string) (string, os.FileInfo, bool, error) {
	_ = ensureDir(dir)
	stamp := time.Now().Format("20060102-150405")
	suffix := ".tar.gz"
	st := s.Store.Settings(ctx)
	pass := st["ops.backup_passphrase"]
	encrypted := pass != "" && st["ops.backup_encrypt"] != "0"
	if encrypted {
		suffix += ".enc"
	}
	name := uniqueBackupName(dir, prefix+stamp, suffix)
	schema, _ := s.DB.SchemaVersion(ctx)
	driver := string(s.DB.D.Driver)

	var tmpDB, dbArchive string
	if s.DB.IsSQLite() {
		tmpDB = filepath.Join(dir, ".tmp-"+stamp+".site-db.db")
		dbArchive = "database/kernpad.db"
		_ = os.Remove(tmpDB)
		if err := s.DB.BackupTo(ctx, tmpDB); err != nil {
			return "", nil, false, err
		}
	} else {
		tmpDB = filepath.Join(dir, ".tmp-"+stamp+".site-db.kpjson")
		dbArchive = "database/kernpad.kpjson"
		_ = os.Remove(tmpDB)
		f, err := os.Create(tmpDB)
		if err != nil {
			return "", nil, false, err
		}
		gz := gzip.NewWriter(f)
		dumpErr := s.DB.DumpTo(ctx, gz)
		closeErr := gz.Close()
		if err := f.Close(); err == nil && dumpErr == nil {
			dumpErr = closeErr
		}
		if dumpErr != nil {
			_ = os.Remove(tmpDB)
			return "", nil, false, dumpErr
		}
	}
	defer os.Remove(tmpDB)

	dbSum, dbSize, err := sha256File(tmpDB)
	if err != nil {
		return "", nil, false, err
	}
	mediaFiles, err := collectSiteFiles(s.Cfg.MediaDir, "media")
	if err != nil {
		return "", nil, false, err
	}
	themeFiles, err := collectSiteFiles(s.Cfg.ThemeDir, "themes")
	if err != nil {
		return "", nil, false, err
	}
	pluginFiles, err := collectSiteFiles(s.Cfg.PluginDir, "plugins")
	if err != nil {
		return "", nil, false, err
	}
	keyFile := s.Store.SettingsKeyFile()
	hasKey := false
	if keyFile != "" {
		if data, kerr := os.ReadFile(keyFile); kerr == nil && len(data) == 32 {
			hasKey = true
		}
	}
	var s3Objects []storage.ObjectInfo
	maxFileMB, maxObjects, maxTotalGB := 100, 50000, 32
	if v, err := strconv.Atoi(strings.TrimSpace(st["ops.backup_media_max_file_mb"])); err == nil && v > 0 && v <= 4096 {
		maxFileMB = v
	}
	if v, err := strconv.Atoi(strings.TrimSpace(st["ops.backup_media_max_objects"])); err == nil && v > 0 && v <= 1000000 {
		maxObjects = v
	}
	if v, err := strconv.Atoi(strings.TrimSpace(st["ops.backup_media_max_total_gb"])); err == nil && v > 0 && v <= 1024 {
		maxTotalGB = v
	}
	maxFileBytes := int64(maxFileMB) << 20
	maxTotalBytes := int64(maxTotalGB) << 30
	if st["ops.backup_s3_media"] == "1" {
		s3cfg := storage.FromSettings(st)
		if !s3cfg.Ready() {
			return "", nil, false, errors.New("已开启对象存储媒体备份，但对象存储未配置完整")
		}
		prefix := strings.Trim(strings.TrimSpace(s3cfg.PathPrefix), "/")
		if prefix != "" {
			prefix += "/"
		}
		objs, err := s3cfg.ListObjects(ctx, prefix)
		if err != nil {
			return "", nil, false, fmt.Errorf("列出对象存储媒体失败：%w", err)
		}
		var total int64
		for _, obj := range objs {
			if obj.Size > maxFileBytes {
				return "", nil, false, fmt.Errorf("对象存储对象过大（>%dMB）：%s", maxFileMB, obj.Key)
			}
			total += obj.Size
		}
		if len(objs) > maxObjects {
			return "", nil, false, fmt.Errorf("对象存储媒体对象数量超过 %d 限制", maxObjects)
		}
		if total > maxTotalBytes {
			return "", nil, false, fmt.Errorf("对象存储媒体总大小超过 %dGB 限制", maxTotalGB)
		}
		s3Objects = objs
	}
	manifest := siteBundleManifest{
		Version: siteBundleVersion, AppVersion: s.Version, CreatedAt: time.Now().UTC(),
		Driver: driver, SchemaVersion: schema, DBFile: dbArchive, DBBytes: dbSize,
		DBSha256: dbSum, MediaFiles: len(mediaFiles), ThemeFiles: len(themeFiles),
		PluginFiles: len(pluginFiles), S3MediaFiles: len(s3Objects), HasSettings: hasKey,
	}
	manifestJSON, _ := json.MarshalIndent(manifest, "", "  ")

	tmpTar := filepath.Join(dir, ".tmp-"+stamp+".site.tar.gz")
	_ = os.Remove(tmpTar)
	tf, err := os.Create(tmpTar)
	if err != nil {
		return "", nil, false, err
	}
	gz := gzip.NewWriter(tf)
	tw := tar.NewWriter(gz)
	cleanup := func() {
		_ = tw.Close()
		_ = gz.Close()
		_ = tf.Close()
		_ = os.Remove(tmpTar)
	}
	writeBuf := func(name string, data []byte) error {
		hdr := &tar.Header{Name: name, Mode: 0o644, Size: int64(len(data)), ModTime: time.Now(), Typeflag: tar.TypeReg}
		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}
		_, err := tw.Write(data)
		return err
	}
	if err := writeBuf("manifest.json", manifestJSON); err != nil {
		cleanup()
		return "", nil, false, err
	}
	if err := addTarFile(tw, tmpDB, dbArchive, 0o600); err != nil {
		cleanup()
		return "", nil, false, err
	}
	for _, list := range [][]siteFile{mediaFiles, themeFiles, pluginFiles} {
		for _, f := range list {
			if err := addTarFile(tw, f.abs, f.arc, 0o644); err != nil {
				cleanup()
				return "", nil, false, err
			}
		}
	}
	if hasKey {
		if err := addTarFile(tw, keyFile, "settings.key", 0o600); err != nil {
			cleanup()
			return "", nil, false, err
		}
	}
	if len(s3Objects) > 0 {
		s3cfg := storage.FromSettings(st)
		for idx, obj := range s3Objects {
			clean, ok := zipCleanPath(obj.Key)
			if !ok || strings.HasPrefix(clean, "/") {
				cleanup()
				return "", nil, false, fmt.Errorf("对象存储 key 非法：%s", obj.Key)
			}
			rc, _, _, gerr := s3cfg.OpenObject(ctx, obj.Key)
			if gerr != nil {
				cleanup()
				return "", nil, false, fmt.Errorf("下载对象存储媒体 %s 失败：%w", obj.Key, gerr)
			}
			objTmp := filepath.Join(dir, fmt.Sprintf(".tmp-%s-s3-%d", stamp, idx))
			out, cerr := os.Create(objTmp)
			if cerr != nil {
				rc.Close()
				cleanup()
				_ = os.Remove(objTmp)
				return "", nil, false, cerr
			}
			n, copyErr := io.Copy(out, io.LimitReader(rc, maxFileBytes+1))
			closeErr := out.Close()
			rc.Close()
			if copyErr == nil && n > maxFileBytes {
				copyErr = fmt.Errorf("对象存储对象过大（>%dMB）：%s", maxFileMB, obj.Key)
			}
			if copyErr == nil && closeErr != nil {
				copyErr = closeErr
			}
			if copyErr != nil {
				_ = os.Remove(objTmp)
				cleanup()
				return "", nil, false, copyErr
			}
			aerr := addTarFile(tw, objTmp, "s3-media/"+clean, 0o644)
			_ = os.Remove(objTmp)
			if aerr != nil {
				cleanup()
				return "", nil, false, aerr
			}
		}
	}
	if err := tw.Close(); err != nil {
		cleanup()
		return "", nil, false, err
	}
	if err := gz.Close(); err != nil {
		_ = tf.Close()
		_ = os.Remove(tmpTar)
		return "", nil, false, err
	}
	if err := tf.Close(); err != nil {
		_ = os.Remove(tmpTar)
		return "", nil, false, err
	}
	if encrypted {
		if err := encryptFile(tmpTar, filepath.Join(dir, name), pass); err != nil {
			_ = os.Remove(tmpTar)
			return "", nil, false, err
		}
		_ = os.Remove(tmpTar)
	} else if err := os.Rename(tmpTar, filepath.Join(dir, name)); err != nil {
		_ = os.Remove(tmpTar)
		return "", nil, false, err
	}
	info, err := os.Stat(filepath.Join(dir, name))
	if err != nil {
		return "", nil, false, err
	}
	if hasKey {
		if keyData, kerr := os.ReadFile(keyFile); kerr == nil && len(keyData) > 0 {
			_ = os.WriteFile(filepath.Join(dir, name+".settings.key"), keyData, 0o600)
		}
	}
	return name, info, encrypted, nil
}

func previewSiteBundle(path, name, driver string, ver int) (map[string]any, string, string) {
	f, err := os.Open(path)
	if err != nil {
		return nil, "open_failed", err.Error()
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return nil, "bad_backup", "不是有效的整站备份（gzip）"
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	var manifest siteBundleManifest
	found := false
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, "bad_backup", "读取整站备份失败：" + err.Error()
		}
		if hdr.Name == "manifest.json" {
			data, err := io.ReadAll(io.LimitReader(tr, 1<<20))
			if err != nil {
				return nil, "bad_backup", err.Error()
			}
			if err := json.Unmarshal(data, &manifest); err != nil {
				return nil, "bad_backup", "manifest.json 损坏"
			}
			found = true
			break
		}
	}
	if !found || manifest.Version != siteBundleVersion {
		return nil, "bad_backup", "不是有效的 Kernpad 整站备份"
	}
	// Full-site restore converts databases across drivers (SQLite file/dump or
	// logical dump via RestoreFromMigration), so only schema version gates it.
	compatible := manifest.SchemaVersion <= ver
	reason := ""
	if !compatible {
		reason = fmt.Sprintf("备份来自更新版本（结构版本 %d > 当前 %d）；请先升级 Kernpad 再恢复", manifest.SchemaVersion, ver)
	}
	return map[string]any{
		"file": name, "type": "site-bundle", "driver": manifest.Driver,
		"schema": manifest.SchemaVersion, "created_at": manifest.CreatedAt,
		"compatible": compatible, "reason": reason, "will_convert": manifest.Driver != driver,
		"tables": []any{}, "total_rows": 0,
		"site": map[string]any{
			"app_version": manifest.AppVersion, "db_file": manifest.DBFile,
			"media_files": manifest.MediaFiles, "theme_files": manifest.ThemeFiles,
			"plugin_files": manifest.PluginFiles, "has_settings_key": manifest.HasSettings,
		},
	}, "", ""
}

func zipCleanPath(name string) (string, bool) {
	name = strings.ReplaceAll(name, `\`, "/")
	if name == "" || strings.HasPrefix(name, "/") {
		return "", false
	}
	clean := filepath.ToSlash(filepath.Clean(name))
	if clean == "." || strings.HasPrefix(clean, "../") || clean == ".." || strings.Contains(clean, "/../") {
		return "", false
	}
	return clean, true
}

func extractSiteBundle(src, dest string) (*siteBundleManifest, error) {
	f, err := os.Open(src)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return nil, errors.New("不是有效的整站备份（gzip）")
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	var manifest *siteBundleManifest
	var total int64
	files := 0
	if err := os.MkdirAll(dest, 0o755); err != nil {
		return nil, err
	}
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		clean, ok := zipCleanPath(hdr.Name)
		if !ok {
			return nil, fmt.Errorf("备份包含非法路径：%s", hdr.Name)
		}
		allowed := clean == "manifest.json" || clean == "settings.key" ||
			strings.HasPrefix(clean, "database/") || strings.HasPrefix(clean, "media/") ||
			strings.HasPrefix(clean, "themes/") || strings.HasPrefix(clean, "plugins/") ||
			strings.HasPrefix(clean, "s3-media/")
		if !allowed {
			return nil, fmt.Errorf("备份包含未知条目：%s", hdr.Name)
		}
		if hdr.Typeflag == tar.TypeDir {
			continue
		}
		if hdr.Typeflag != tar.TypeReg && hdr.Typeflag != tar.TypeRegA {
			return nil, fmt.Errorf("备份包含不支持的条目类型：%s", hdr.Name)
		}
		if hdr.Size < 0 || hdr.Size > 4<<30 {
			return nil, fmt.Errorf("备份条目过大：%s", hdr.Name)
		}
		total += hdr.Size
		if total > 16<<30 {
			return nil, errors.New("整站备份解压后超过 16GB 限制")
		}
		files++
		if files > 500000 {
			return nil, errors.New("整站备份文件数量超过限制")
		}
		dst := filepath.Join(dest, filepath.FromSlash(clean))
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return nil, err
		}
		out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
		if err != nil {
			return nil, err
		}
		if _, err := io.CopyN(out, tr, hdr.Size); err != nil {
			out.Close()
			return nil, err
		}
		if err := out.Close(); err != nil {
			return nil, err
		}
		if clean == "manifest.json" {
			data, err := os.ReadFile(dst)
			if err != nil {
				return nil, err
			}
			var m siteBundleManifest
			if err := json.Unmarshal(data, &m); err != nil {
				return nil, errors.New("manifest.json 损坏")
			}
			manifest = &m
		}
	}
	if manifest == nil || manifest.Version != siteBundleVersion {
		return nil, errors.New("不是有效的 Kernpad 整站备份")
	}
	return manifest, nil
}

func copyDirTree(src, dst string) error {
	info, err := os.Stat(src)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		in, err := os.Open(src)
		if err != nil {
			return err
		}
		defer in.Close()
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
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
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return err
	}
	entries, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if err := copyDirTree(filepath.Join(src, e.Name()), filepath.Join(dst, e.Name())); err != nil {
			return err
		}
	}
	return nil
}

// replaceDirWithStage moves the current directory aside and installs the staged
// directory in its place. Previous data is kept beside the target with a
// .before-restore-<stamp> suffix for manual recovery.
func replaceDirWithStage(stage, target, stamp string) error {
	if _, err := os.Stat(stage); err != nil {
		return nil // nothing in this section
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	backup := target + ".before-restore-" + stamp
	if _, err := os.Stat(target); err == nil {
		if err := os.Rename(target, backup); err != nil {
			// Cross-device or locked files: copy instead of failing the restore.
			if cerr := copyDirTree(target, backup); cerr == nil {
				_ = os.RemoveAll(target)
			} else {
				return fmt.Errorf("备份当前目录失败：%w", err)
			}
		}
	}
	if err := os.Rename(stage, target); err != nil {
		if cerr := copyDirTree(stage, target); cerr != nil {
			return cerr
		}
	}
	return nil
}

// restoreSiteBackup applies a full-site bundle. The database is restored using
// the existing swap/restore flow; site directories and the settings key are
// applied directly and a restart is scheduled.
func (s *Server) restoreSiteBackup(ctx context.Context, w http.ResponseWriter, r *http.Request, plainPath, displayName string) {
	stamp := time.Now().Format("20060102-150405")
	stage := filepath.Join(s.Cfg.DataDir, "restore-bundle-"+stamp)
	defer os.RemoveAll(stage)
	manifest, err := extractSiteBundle(plainPath, stage)
	if err != nil {
		writeError(w, http.StatusBadRequest, "bad_backup", err.Error())
		return
	}
	dbRel, ok := zipCleanPath(manifest.DBFile)
	if !ok || !strings.HasPrefix(dbRel, "database/") {
		writeError(w, http.StatusBadRequest, "bad_backup", "目录包缺少数据库文件")
		return
	}
	dbArchive := filepath.Join(stage, filepath.FromSlash(dbRel))
	if _, err := os.Stat(dbArchive); err != nil {
		writeError(w, http.StatusBadRequest, "bad_backup", "目录包缺少数据库文件")
		return
	}
	// Keep a copy of the previous settings key if the bundle carries one.
	keyData, keyErr := os.ReadFile(filepath.Join(stage, "settings.key"))
	if keyErr == nil && len(keyData) == 32 {
		if keyFile := s.Store.SettingsKeyFile(); keyFile != "" {
			tmpKey := keyFile + ".restore-tmp"
			if werr := os.WriteFile(tmpKey, keyData, 0o600); werr == nil {
				_ = os.Rename(tmpKey, keyFile)
				_ = s.Store.SetDataDir(s.Cfg.DataDir)
			}
		}
	}
	driver := string(s.DB.D.Driver)
	if manifest.Driver != driver {
		writeError(w, http.StatusBadRequest, "driver_mismatch",
			fmt.Sprintf("整站备份来自 %s，当前数据库是 %s，不能直接恢复。", manifest.Driver, driver))
		return
	}
	pending := ""
	if s.DB.IsSQLite() {
		sqlDB, err := sql.Open("sqlite", dbArchive+"?mode=ro")
		if err != nil {
			writeError(w, http.StatusBadRequest, "bad_backup", "数据库文件无法打开")
			return
		}
		var n int
		err = sqlDB.QueryRow(`SELECT COUNT(*) FROM kp_meta`).Scan(&n)
		sqlDB.Close()
		if err != nil {
			writeError(w, http.StatusBadRequest, "bad_backup", "备份中的数据库不是有效的 Kernpad 数据库")
			return
		}
		restoreDBName := "restore-bundle-" + stamp + ".db"
		if err := copyFile(dbArchive, filepath.Join(s.backupDir(), restoreDBName)); err != nil {
			writeError(w, http.StatusInternalServerError, "restore_failed", "复制数据库失败："+err.Error())
			return
		}
		if err := writeFileAtomic(filepath.Join(s.Cfg.DataDir, "restore.pending"), []byte(restoreDBName), 0o644); err != nil {
			writeError(w, http.StatusInternalServerError, "restore_failed", "无法写入恢复标记")
			return
		}
		pending = restoreDBName
	} else {
		f, err := os.Open(dbArchive)
		if err != nil {
			writeError(w, http.StatusBadRequest, "bad_backup", "无法打开数据库备份")
			return
		}
		gz, err := gzip.NewReader(f)
		if err != nil {
			f.Close()
			writeError(w, http.StatusBadRequest, "bad_backup", "数据库备份损坏："+err.Error())
			return
		}
		_, rerr := s.DB.RestoreFrom(ctx, gz)
		gz.Close()
		f.Close()
		if rerr != nil {
			writeError(w, http.StatusBadRequest, "bad_backup", rerr.Error())
			return
		}
		_ = s.Store.ReloadSettings(ctx)
	}
	applied := []string{}
	for _, pair := range [][2]string{{"media", s.Cfg.MediaDir}, {"themes", s.Cfg.ThemeDir}, {"plugins", s.Cfg.PluginDir}} {
		src := filepath.Join(stage, pair[0])
		if _, err := os.Stat(src); err != nil {
			continue
		}
		if err := replaceDirWithStage(src, pair[1], stamp); err != nil {
			writeError(w, http.StatusInternalServerError, "restore_failed", pair[0]+" 恢复失败："+err.Error())
			return
		}
		applied = append(applied, pair[0])
	}
	s.audit(r, "backup.restore_site", "backup", displayName, "恢复整站备份（数据库/媒体/主题/插件）")
	s.Store.NotifyRoles(ctx, []string{"owner", "admin"}, "backup", "整站备份恢复中",
		displayName+" 已应用，正在重启完成恢复", "/admin/ops?tab=backup")
	restart := false
	mode, restartErr := s.scheduleSelfRestart(s.healthURL())
	if restartErr == nil {
		restart = true
	} else {
		s.Logger.Warn("restore restart helper failed", "err", restartErr)
	}
	msg := "整站备份已应用；请手动重启 Kernpad 使全部恢复生效。"
	if restart {
		msg = "整站备份已应用，正在重启 Kernpad 完成恢复，请稍候刷新页面。"
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok": true, "applied": !restart, "pending": pending, "restart": restart,
		"manifest": manifest, "directories": applied, "message": msg,
	})
	if restart {
		go func() {
			time.Sleep(700 * time.Millisecond)
			if mode == "systemd" {
				os.Exit(1)
			}
			os.Exit(0)
		}()
	}
}

// restoreS3MediaFromStage uploads S3-backed media archived under s3-media/
// back to the configured object store. It returns the number of objects
// uploaded. A bundle without s3-media/ is a no-op.
func (s *Server) restoreS3MediaFromStage(ctx context.Context, stage string) (int, error) {
	root := filepath.Join(stage, "s3-media")
	if _, err := os.Stat(root); err != nil {
		if os.IsNotExist(err) {
			return 0, nil
		}
		return 0, err
	}
	cfg := storage.FromSettings(s.Store.Settings(ctx))
	if !cfg.Ready() {
		return 0, errors.New("备份包含对象存储媒体，但当前对象存储未配置完整")
	}
	count := 0
	err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		key := filepath.ToSlash(rel)
		if key == "" || strings.Contains(key, "..") {
			return fmt.Errorf("对象存储 key 非法：%s", key)
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if info.Size() > 40<<20 {
			return fmt.Errorf("对象存储对象过大（>40MB）：%s", key)
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		contentType := mime.TypeByExtension(filepath.Ext(key))
		if contentType == "" {
			contentType = http.DetectContentType(data)
		}
		if err := cfg.PutObject(ctx, key, contentType, data); err != nil {
			return fmt.Errorf("上传对象存储媒体 %s 失败：%w", key, err)
		}
		count++
		return nil
	})
	return count, err
}
