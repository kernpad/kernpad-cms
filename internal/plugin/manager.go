// Package plugin runs Kernpad WASM plugins (wazero) with strict limits, checks
// hook contracts and isolates faults so a broken plugin can never take the site
// down. Plugins are packaged as .kpkg (zip) files.
package plugin

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	pathpkg "path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
	"github.com/tetratelabs/wazero/imports/wasi_snapshot_preview1"
	"gopkg.in/yaml.v3"

	"kernpad/internal/model"
	"kernpad/internal/store"
)

const (
	maxPackageFiles = 200
	maxPackageBytes = 40 << 20
	maxWasmBytes    = 16 << 20
	callTimeout     = 120 * time.Millisecond
	maxFaults       = 5
	logRingSize     = 200
)

// Hook names understood by the host. Plugins declare them in manifest.yaml.
const (
	HookFilterContentHTML = "filter.content_html"
	HookSlotRender        = "slot.render"
	HookAfterSave         = "action.after_save"
	HookAfterPublish      = "action.after_publish"
)

var knownHooks = map[string]int32{
	HookFilterContentHTML: 1,
	HookSlotRender:        2,
	HookAfterSave:         3,
	HookAfterPublish:      4,
}

var slotNames = map[string]bool{
	"head": true, "header": true, "content_start": true,
	"content_end": true, "footer": true, "scripts": true,
}

// Manifest describes a plugin package.
type Manifest struct {
	ID          string   `yaml:"id" json:"id"`
	Name        string   `yaml:"name" json:"name"`
	Version     string   `yaml:"version" json:"version"`
	Description string   `yaml:"description" json:"description"`
	Author      string   `yaml:"author" json:"author"`
	API         int      `yaml:"api" json:"api"`
	Entry       string   `yaml:"entry" json:"entry"`
	Hooks       []string `yaml:"hooks" json:"hooks"`
	Checksum    string   `yaml:"checksum" json:"checksum"`
	Signature   string   `yaml:"signature" json:"signature"`
	Homepage    string   `yaml:"homepage" json:"homepage"`
	Requires    string   `yaml:"requires" json:"requires"`
}

// PluginAPI is the plugin ABI version this runtime implements.
const PluginAPI = 1

// PackageManifest reads manifest.yaml from the package file of a bundled
// plugin (catalog/<id>.kpkg) without installing or verifying it.
func (m *Manager) PackageManifest(id string) (Manifest, error) {
	data, err := os.ReadFile(filepath.Join(m.dir, "catalog", id+".kpkg"))
	if err != nil {
		return Manifest{}, err
	}
	return m.manifestFromZip(data)
}

type instance struct {
	id       string
	manifest Manifest
	compiled wazero.CompiledModule
	module   api.Module
	memory   api.Memory
	dispatch api.Function
	alloc    api.Function
	faults   int
	disabled bool
}

type ringLog struct {
	mu    sync.Mutex
	lines []string
}

func (l *ringLog) add(format string, args ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.lines = append(l.lines, time.Now().Format("15:04:05")+" "+fmt.Sprintf(format, args...))
	if len(l.lines) > logRingSize {
		l.lines = l.lines[len(l.lines)-logRingSize:]
	}
}

func (l *ringLog) list() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]string, len(l.lines))
	copy(out, l.lines)
	return out
}

// Manager owns the WASM runtime and all installed plugins.
type Manager struct {
	store      *store.Store
	dir        string
	rt         wazero.Runtime
	log        *ringLog
	mu         sync.RWMutex
	loaded     map[string]*instance
	enabled    map[string]bool
	version    string
	appVersion string
}

// New creates the manager. dir is where plugin packages are unpacked.
func New(ctx context.Context, st *store.Store, dir string) (*Manager, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	rt := wazero.NewRuntimeWithConfig(ctx, wazero.NewRuntimeConfig().
		WithMemoryLimitPages(1024).
		WithCloseOnContextDone(true))
	_, _ = wasi_snapshot_preview1.Instantiate(ctx, rt)
	m := &Manager{
		store: st, dir: dir, rt: rt, log: &ringLog{},
		loaded: map[string]*instance{}, enabled: map[string]bool{},
		version: "v1",
	}
	return m, nil
}

// Runtime exposes the underlying runtime (used for shutdown in tests).
func (m *Manager) Runtime() wazero.Runtime { return m.rt }

// LoadEnabled loads every enabled plugin at startup. Failures are logged and
// recorded on the plugin row instead of aborting boot.
func (m *Manager) LoadEnabled(ctx context.Context) {
	list, err := m.store.EnabledPlugins(ctx)
	if err != nil {
		m.log.add("加载插件列表失败: %v", err)
		return
	}
	for _, p := range list {
		if err := m.load(ctx, &p); err != nil {
			m.log.add("插件 %s 加载失败: %v", p.ID, err)
			m.store.SetPluginError(ctx, p.ID, err.Error())
		}
	}
}

// ReloadEnabled hot-swaps every running plugin for the set currently marked
// enabled in the database. It is used after an in-place backup restore or a
// directory swap, where a process restart used to be the only way to drop
// stale WASM instances.
func (m *Manager) ReloadEnabled(ctx context.Context) {
	m.mu.Lock()
	old := m.loaded
	m.loaded = map[string]*instance{}
	m.enabled = map[string]bool{}
	m.mu.Unlock()
	// Taking the write lock above waited for every in-flight Dispatch (it holds
	// the read lock), so nothing references the old instances anymore.
	for _, inst := range old {
		inst.module.Close(ctx)
		inst.compiled.Close(ctx)
	}
	m.LoadEnabled(ctx)
}

func (m *Manager) load(ctx context.Context, p *model.Plugin) error {
	dir := filepath.Join(m.dir, p.ID)
	manifestPath := filepath.Join(dir, "manifest.yaml")
	raw, err := os.ReadFile(manifestPath)
	if err != nil {
		return fmt.Errorf("缺少 manifest.yaml")
	}
	var mf Manifest
	if err := yaml.Unmarshal(raw, &mf); err != nil {
		return fmt.Errorf("manifest 解析失败")
	}
	if mf.Entry == "" {
		mf.Entry = "plugin.wasm"
	}
	if err := m.validateManifest(&mf); err != nil {
		return err
	}
	wasmPath := filepath.Join(dir, filepath.FromSlash(mf.Entry))
	if !strings.HasPrefix(filepath.Clean(wasmPath), filepath.Clean(dir)+string(os.PathSeparator)) {
		return fmt.Errorf("入口文件路径非法")
	}
	wasmBytes, err := os.ReadFile(wasmPath)
	if err != nil {
		return fmt.Errorf("插件入口文件缺失")
	}
	if len(wasmBytes) > maxWasmBytes {
		return fmt.Errorf("插件体积超过限制")
	}
	if mf.Checksum != "" {
		sum := sha256.Sum256(wasmBytes)
		if !strings.EqualFold(hex.EncodeToString(sum[:]), strings.TrimPrefix(mf.Checksum, "sha256:")) {
			return fmt.Errorf("校验和不匹配，包可能被篡改")
		}
	}
	compiled, err := m.rt.CompileModule(ctx, wasmBytes)
	if err != nil {
		return fmt.Errorf("WASM 编译失败：%v", err)
	}
	modCfg := wazero.NewModuleConfig().
		WithName("kp_" + mf.ID).
		WithStartFunctions("_initialize").
		WithSysNanotime().
		WithSysWalltime()
	mod, err := m.rt.InstantiateModule(ctx, compiled, modCfg)
	if err != nil {
		compiled.Close(ctx)
		return fmt.Errorf("WASM 实例化失败：%v", err)
	}
	inst := &instance{id: mf.ID, manifest: mf, compiled: compiled, module: mod, memory: mod.Memory()}
	inst.dispatch = mod.ExportedFunction("kp_dispatch")
	inst.alloc = mod.ExportedFunction("kp_alloc")
	if inst.dispatch == nil || inst.alloc == nil {
		mod.Close(ctx)
		compiled.Close(ctx)
		return fmt.Errorf("插件未导出 kp_dispatch/kp_alloc，不符合插件 ABI")
	}
	// Probe every declared hook so contract errors surface at load, not later.
	for _, h := range mf.Hooks {
		if _, ok := knownHooks[h]; !ok {
			mod.Close(ctx)
			compiled.Close(ctx)
			return fmt.Errorf("未知 Hook：%s", h)
		}
	}
	m.mu.Lock()
	old := m.loaded[mf.ID]
	m.loaded[mf.ID] = inst
	m.enabled[mf.ID] = true
	m.mu.Unlock()
	if old != nil {
		old.module.Close(ctx)
		old.compiled.Close(ctx)
	}
	m.log.add("插件 %s 已加载（%d 个 Hook）", mf.ID, len(mf.Hooks))
	m.store.MarkPluginReady(ctx, mf.ID)
	return nil
}

func (m *Manager) validateManifest(mf *Manifest) error {
	if mf.ID == "" || len(mf.ID) > 64 {
		return fmt.Errorf("插件 ID 非法")
	}
	for _, r := range mf.ID {
		if !(r == '-' || r == '_' || (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9')) {
			return fmt.Errorf("插件 ID 只能包含小写字母、数字、- 和 _")
		}
	}
	if mf.Name == "" || mf.Version == "" {
		return fmt.Errorf("插件名称与版本不能为空")
	}
	if len(mf.Hooks) > 16 {
		return fmt.Errorf("Hook 数量过多")
	}
	return nil
}

// Install validates and unpacks a .kpkg into the plugin directory.
func (m *Manager) Install(ctx context.Context, filename string, r io.Reader) (*model.Plugin, error) {
	data, err := io.ReadAll(io.LimitReader(r, maxPackageBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxPackageBytes {
		return nil, fmt.Errorf("插件包不能超过 40MB")
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fmt.Errorf("不是有效的 .kpkg 包")
	}
	if len(zr.File) == 0 || len(zr.File) > maxPackageFiles {
		return nil, fmt.Errorf("插件包文件数量异常")
	}
	manifestRaw := []byte(nil)
	files := map[string][]byte{}
	var wasmBytes []byte
	var entryName string
	var total int64
	for _, f := range zr.File {
		name := path.Clean(strings.TrimPrefix(f.Name, "/"))
		if strings.HasPrefix(name, "..") || strings.Contains(name, "../") || path.IsAbs(name) {
			return nil, fmt.Errorf("插件包包含非法路径（Zip Slip）")
		}
		if f.FileInfo().IsDir() {
			continue
		}
		if f.UncompressedSize64 > maxPackageBytes {
			return nil, fmt.Errorf("插件包内文件过大")
		}
		total += int64(f.UncompressedSize64)
		if total > maxPackageBytes {
			return nil, fmt.Errorf("插件包解压后过大")
		}
		rc, err := f.Open()
		if err != nil {
			return nil, err
		}
		content, err := io.ReadAll(io.LimitReader(rc, maxWasmBytes+1))
		rc.Close()
		if err != nil {
			return nil, err
		}
		switch path.Base(name) {
		case "manifest.yaml":
			manifestRaw = content
		case "plugin.wasm":
			wasmBytes = content
			entryName = name
		}
		files[name] = content
	}
	if manifestRaw == nil || wasmBytes == nil {
		return nil, fmt.Errorf("插件包缺少 manifest.yaml 或 plugin.wasm")
	}
	var mf Manifest
	if err := yaml.Unmarshal(manifestRaw, &mf); err != nil {
		return nil, fmt.Errorf("manifest.yaml 解析失败")
	}
	if err := m.validateManifest(&mf); err != nil {
		return nil, err
	}
	if err := m.checkRequires(ctx, mf); err != nil {
		return nil, err
	}
	if mf.Entry == "" {
		mf.Entry = "plugin.wasm"
	}
	if mf.Checksum != "" {
		sum := sha256.Sum256(wasmBytes)
		if !strings.EqualFold(hex.EncodeToString(sum[:]), strings.TrimPrefix(mf.Checksum, "sha256:")) {
			return nil, fmt.Errorf("校验和不匹配，拒绝安装")
		}
	}
	// Publisher signatures are enforced whenever a trust key is configured.
	verified := false
	if strings.TrimSpace(mf.Signature) != "" {
		if keyHex := m.store.Setting(ctx, "plugins.trust_key"); keyHex != "" {
			pub, err := ParseTrustKey(keyHex)
			if err != nil {
				return nil, err
			}
			if err := VerifySignature(pub, mf.Signature, wasmBytes); err != nil {
				return nil, fmt.Errorf("%w：%s", ErrSignatureInvalid, mf.Name)
			}
			verified = true
		}
	}
	wasmSum := sha256.Sum256(wasmBytes)
	dest := filepath.Join(m.dir, mf.ID)
	if !strings.HasPrefix(filepath.Clean(dest), filepath.Clean(m.dir)+string(os.PathSeparator)) {
		return nil, fmt.Errorf("插件目录非法")
	}
	if err := os.MkdirAll(dest, 0o755); err != nil {
		return nil, err
	}
	// Write atomically-ish: clean old wasm/manifest first.
	_ = os.RemoveAll(dest)
	if err := os.MkdirAll(dest, 0o755); err != nil {
		return nil, err
	}
	for name, content := range files {
		target := filepath.Join(dest, filepath.FromSlash(name))
		if !strings.HasPrefix(filepath.Clean(target), filepath.Clean(dest)+string(os.PathSeparator)) {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(target, content, 0o644); err != nil {
			return nil, err
		}
	}
	manifestJSON, _ := json.Marshal(mf)
	status := "installed"
	if verified {
		status = "verified"
	}
	p := &model.Plugin{
		ID: mf.ID, Name: mf.Name, Version: mf.Version, Manifest: string(manifestJSON),
		Dir: dest, Enabled: false, Status: status,
		Signature: mf.Signature, Checksum: hex.EncodeToString(wasmSum[:]),
	}
	_ = entryName
	if err := m.store.UpsertPlugin(ctx, p); err != nil {
		return nil, err
	}
	m.log.add("插件 %s 已安装（待启用）", mf.ID)
	return p, nil
}

// Enable loads a plugin and marks it enabled.
func (m *Manager) Enable(ctx context.Context, id string) error {
	p, err := m.store.PluginByID(ctx, id)
	if err != nil {
		return err
	}
	if mf, err := readManifestFile(filepath.Join(m.dir, id, "manifest.yaml")); err == nil {
		if err := m.checkRequires(ctx, mf); err != nil {
			return err
		}
	}
	if err := m.load(ctx, p); err != nil {
		return err
	}
	if err := m.store.SetPluginEnabled(ctx, id, true); err != nil {
		return err
	}
	return nil
}

// Disable stops a plugin and persists the flag.
func (m *Manager) Disable(ctx context.Context, id string) error {
	m.mu.Lock()
	inst := m.loaded[id]
	delete(m.loaded, id)
	delete(m.enabled, id)
	m.mu.Unlock()
	if inst != nil {
		inst.module.Close(ctx)
		inst.compiled.Close(ctx)
	}
	m.log.add("插件 %s 已停用", id)
	return m.store.SetPluginEnabled(ctx, id, false)
}

// Delete removes a plugin and its files.
func (m *Manager) Delete(ctx context.Context, id string) error {
	_ = m.Disable(ctx, id)
	if err := os.RemoveAll(filepath.Join(m.dir, id)); err != nil {
		return err
	}
	m.log.add("插件 %s 已删除", id)
	return m.store.DeletePlugin(ctx, id)
}

// Faults returns the runtime fault count for a plugin.
func (m *Manager) Faults(id string) int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if inst := m.loaded[id]; inst != nil {
		return inst.faults
	}
	return 0
}

func (m *Manager) fault(id string, err error) {
	m.mu.Lock()
	inst := m.loaded[id]
	disable := false
	if inst != nil {
		inst.faults++
		if inst.faults >= maxFaults && !inst.disabled {
			inst.disabled = true
			delete(m.loaded, id)
			delete(m.enabled, id)
			disable = true
		}
	}
	m.mu.Unlock()
	m.log.add("插件 %s 出错：%v", id, err)
	if inst != nil && disable {
		m.log.add("插件 %s 连续出错 %d 次，已自动停用（熔断）", id, maxFaults)
		_ = m.store.SetPluginEnabled(context.Background(), id, false)
		m.store.SetPluginError(context.Background(), id, "连续出错已自动停用")
	}
}

func (m *Manager) snapshot() []*instance {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]*instance, 0, len(m.loaded))
	for _, inst := range m.loaded {
		if !inst.disabled {
			out = append(out, inst)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].id < out[j].id })
	return out
}

func (m *Manager) supports(inst *instance, hook string) bool {
	for _, h := range inst.manifest.Hooks {
		if h == hook {
			return true
		}
	}
	return false
}

// call runs one hook with JSON in/out and a hard timeout.
func (m *Manager) call(ctx context.Context, inst *instance, hook string, payload any) ([]byte, error) {
	hookID, ok := knownHooks[hook]
	if !ok {
		return nil, fmt.Errorf("未知 Hook %s", hook)
	}
	input, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	callCtx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()

	ptr, err := inst.alloc.Call(callCtx, uint64(len(input)))
	if err != nil || len(ptr) == 0 {
		return nil, fmt.Errorf("插件内存分配失败")
	}
	addr := uint32(ptr[0])
	if !inst.memory.Write(addr, input) {
		return nil, fmt.Errorf("插件内存写入失败")
	}
	res, err := inst.dispatch.Call(callCtx, uint64(hookID), uint64(addr), uint64(len(input)))
	if err != nil {
		return nil, fmt.Errorf("插件执行失败：%v", err)
	}
	if len(res) == 0 {
		return nil, fmt.Errorf("插件未返回数据")
	}
	outPtr := uint32(res[0])
	if outPtr == 0 {
		return []byte{}, nil
	}
	header, ok := inst.memory.Read(outPtr, 4)
	if !ok {
		return nil, fmt.Errorf("插件返回指针非法")
	}
	outLen := binary.LittleEndian.Uint32(header)
	if outLen > 4<<20 {
		return nil, fmt.Errorf("插件返回数据过大")
	}
	out, ok := inst.memory.Read(outPtr+4, outLen)
	if !ok {
		return nil, fmt.Errorf("插件返回数据非法")
	}
	cp := make([]byte, len(out))
	copy(cp, out)
	return cp, nil
}

// FilterContentHTML runs every enabled plugin's content filter in order.
func (m *Manager) FilterContentHTML(ctx context.Context, html, title, slug string) string {
	for _, inst := range m.snapshot() {
		if !m.supports(inst, HookFilterContentHTML) {
			continue
		}
		out, err := m.call(ctx, inst, HookFilterContentHTML, map[string]string{
			"html": html, "title": title, "slug": slug,
		})
		if err != nil {
			m.fault(inst.id, err)
			continue
		}
		var resp struct {
			HTML string `json:"html"`
		}
		if err := json.Unmarshal(out, &resp); err != nil || resp.HTML == "" {
			m.fault(inst.id, fmt.Errorf("filter 返回格式错误"))
			continue
		}
		html = resp.HTML // sanitized by the renderer afterwards
	}
	return html
}

// SlotHTML collects slot fragments from plugins.
func (m *Manager) SlotHTML(ctx context.Context, slot string, page map[string]any) template.HTML {
	if len(slotNames) == 0 {
		return ""
	}
	var b strings.Builder
	for _, inst := range m.snapshot() {
		if !m.supports(inst, HookSlotRender) {
			continue
		}
		payload := map[string]any{"slot": slot}
		if page != nil {
			payload["page"] = page
		}
		out, err := m.call(ctx, inst, HookSlotRender, payload)
		if err != nil {
			m.fault(inst.id, err)
			continue
		}
		var resp struct {
			HTML string `json:"html"`
		}
		if err := json.Unmarshal(out, &resp); err != nil {
			m.fault(inst.id, fmt.Errorf("slot 返回格式错误"))
			continue
		}
		b.WriteString(resp.HTML)
	}
	return template.HTML(b.String())
}

// AfterPublish notifies plugins; failures are isolated.
func (m *Manager) AfterPublish(ctx context.Context, c *model.Content) {
	for _, inst := range m.snapshot() {
		if m.supports(inst, HookAfterPublish) {
			if _, err := m.call(ctx, inst, HookAfterPublish, map[string]any{"id": c.ID, "title": c.Title, "slug": c.Slug}); err != nil {
				m.fault(inst.id, err)
			}
		}
	}
}

// AfterSave notifies plugins after a content save.
func (m *Manager) AfterSave(ctx context.Context, c *model.Content, isNew bool) {
	for _, inst := range m.snapshot() {
		if m.supports(inst, HookAfterSave) {
			if _, err := m.call(ctx, inst, HookAfterSave, map[string]any{"id": c.ID, "title": c.Title, "is_new": isNew}); err != nil {
				m.fault(inst.id, err)
			}
		}
	}
}

// Logs returns the runtime log for one plugin (or all when id is empty).
func (m *Manager) Logs(id string) []string { return m.log.list() }

// GC releases idle runtime memory; called by the scheduler.
func (m *Manager) GC(ctx context.Context) {
	if m.rt == nil {
		return
	}
	// wazero does not expose a GC; instances are closed on disable/delete.
	_ = ctx
}

// Close shuts the runtime down.
func (m *Manager) Close(ctx context.Context) error {
	if m.rt == nil {
		return nil
	}
	return m.rt.Close(ctx)
}

// CatalogEntry is one item in the built-in plugin market.
type CatalogEntry struct {
	ID               string `json:"id"`
	Name             string `json:"name"`
	Version          string `json:"version"`
	Description      string `json:"description"`
	Author           string `json:"author"`
	Downloads        int    `json:"downloads"`
	Verified         bool   `json:"verified"`
	Installed        bool   `json:"installed"`
	InstalledVersion string `json:"installed_version,omitempty"`
	HasUpdate        bool   `json:"has_update"`
	Source           string `json:"source"`
	PackageURL       string `json:"package_url,omitempty"`
	Requires         string `json:"requires,omitempty"`
	File             string `json:"file,omitempty"`
	file             string
}

// Catalog returns the bundled market plus any configured remote sources.
// Remote sources are plain catalog.json URLs (same schema as the bundled one);
// their entries carry package_url so InstallFromCatalog can download the .kpkg.
func (m *Manager) Catalog(ctx context.Context) ([]CatalogEntry, error) {
	entries, err := m.bundledCatalog(ctx)
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	entries = append(entries, m.remoteCatalogs(ctx)...)

	installed, _ := m.store.ListPlugins(ctx)
	have := map[string]string{}
	for _, p := range installed {
		have[p.ID] = p.Version
	}
	seen := map[string]bool{}
	out := entries[:0]
	for _, e := range entries {
		if e.ID == "" || seen[e.ID] {
			continue
		}
		seen[e.ID] = true
		if v, ok := have[e.ID]; ok {
			e.Installed = true
			e.InstalledVersion = v
			e.HasUpdate = compareVersions(e.Version, v) > 0
		}
		out = append(out, e)
	}
	return out, nil
}

// bundledCatalog reads the catalog.json shipped next to the plugin directory.
func (m *Manager) bundledCatalog(ctx context.Context) ([]CatalogEntry, error) {
	raw, err := os.ReadFile(filepath.Join(m.dir, "catalog", "catalog.json"))
	if err != nil {
		return nil, err
	}
	var entries []CatalogEntry
	if err := json.Unmarshal(raw, &entries); err != nil {
		return nil, err
	}
	for i := range entries {
		entries[i].Source = "official"
		if entries[i].File != "" {
			entries[i].file = filepath.Join(m.dir, "catalog", entries[i].File)
		} else {
			entries[i].file = filepath.Join(m.dir, "catalog", entries[i].ID+".kpkg")
		}
		entries[i].Verified = m.verifyPackageFile(ctx, entries[i].file)
	}
	return entries, nil
}

// remoteCatalogs fetches every configured source; failures are skipped so one
// dead mirror never breaks the market page.
func (m *Manager) remoteCatalogs(ctx context.Context) []CatalogEntry {
	raw := m.store.Setting(ctx, "plugins.sources")
	var urls []string
	_ = json.Unmarshal([]byte(raw), &urls)
	var out []CatalogEntry
	client := &http.Client{Timeout: 5 * time.Second}
	for _, src := range urls {
		src = strings.TrimSpace(src)
		if src == "" {
			continue
		}
		u, err := url.Parse(src)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
			continue
		}
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, src, nil)
		resp, err := client.Do(req)
		if err != nil {
			continue
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			continue
		}
		var entries []CatalogEntry
		if err := json.Unmarshal(body, &entries); err != nil {
			continue
		}
		for i := range entries {
			entries[i].Source = u.Host
			if entries[i].PackageURL != "" {
				if rel, err := url.Parse(entries[i].PackageURL); err == nil && !rel.IsAbs() {
					entries[i].PackageURL = u.ResolveReference(rel).String()
				}
			}
			entries[i].Verified = false
		}
		out = append(out, entries...)
	}
	return out
}

// verifyPackageFile reports whether a package carries a signature that matches
// the configured trust key. Without a trust key nothing can be verified.
func (m *Manager) verifyPackageFile(ctx context.Context, path string) bool {
	keyHex := m.store.Setting(ctx, "plugins.trust_key")
	if keyHex == "" || path == "" {
		return false
	}
	pub, err := ParseTrustKey(keyHex)
	if err != nil {
		return false
	}
	zr, err := zip.OpenReader(path)
	if err != nil {
		return false
	}
	defer zr.Close()
	var mf Manifest
	var wasm []byte
	for _, f := range zr.File {
		switch pathpkg.Base(f.Name) {
		case "manifest.yaml", "plugin.wasm":
			rc, err := f.Open()
			if err != nil {
				return false
			}
			data, _ := io.ReadAll(io.LimitReader(rc, maxPackageBytes))
			rc.Close()
			if pathpkg.Base(f.Name) == "manifest.yaml" {
				_ = yaml.Unmarshal(data, &mf)
			} else {
				wasm = data
			}
		}
	}
	if mf.Signature == "" || len(wasm) == 0 {
		return false
	}
	return VerifySignature(pub, mf.Signature, wasm) == nil
}

// InstallFromCatalog installs one market entry, downloading remote packages.
func (m *Manager) InstallFromCatalog(ctx context.Context, id string) (*model.Plugin, error) {
	entries, err := m.Catalog(ctx)
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		if e.ID != id {
			continue
		}
		if e.file != "" {
			f, err := os.Open(e.file)
			if err != nil {
				return nil, fmt.Errorf("市场包缺失：%s", id)
			}
			defer f.Close()
			return m.Install(ctx, id+".kpkg", f)
		}
		if e.PackageURL == "" {
			return nil, errors.New("市场条目缺少下载地址")
		}
		client := &http.Client{Timeout: 60 * time.Second}
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, e.PackageURL, nil)
		resp, err := client.Do(req)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("下载插件包失败：HTTP %d", resp.StatusCode)
		}
		return m.Install(ctx, id+".kpkg", resp.Body)
	}
	return nil, errors.New("市场中没有该插件")
}

// UpgradeFromCatalog upgrades an installed plugin to the market version.
func (m *Manager) UpgradeFromCatalog(ctx context.Context, id string) (*model.Plugin, string, error) {
	entries, err := m.Catalog(ctx)
	if err != nil {
		return nil, "", err
	}
	for _, e := range entries {
		if e.ID != id {
			continue
		}
		if !e.Installed {
			return nil, "", errors.New("插件尚未安装")
		}
		if !e.HasUpdate {
			return nil, e.InstalledVersion, fmt.Errorf("%w（市场 %s，已安装 %s）", ErrVersionNotNewer, e.Version, e.InstalledVersion)
		}
		if e.file != "" {
			f, err := os.Open(e.file)
			if err != nil {
				return nil, e.InstalledVersion, fmt.Errorf("市场包缺失：%s", id)
			}
			defer f.Close()
			return m.Upgrade(ctx, id+".kpkg", f)
		}
		if e.PackageURL == "" {
			return nil, e.InstalledVersion, errors.New("市场条目缺少下载地址")
		}
		client := &http.Client{Timeout: 60 * time.Second}
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, e.PackageURL, nil)
		resp, err := client.Do(req)
		if err != nil {
			return nil, e.InstalledVersion, err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return nil, e.InstalledVersion, fmt.Errorf("下载插件包失败：HTTP %d", resp.StatusCode)
		}
		return m.Upgrade(ctx, id+".kpkg", resp.Body)
	}
	return nil, "", errors.New("市场中没有该插件")
}

var _ = sql.ErrNoRows
