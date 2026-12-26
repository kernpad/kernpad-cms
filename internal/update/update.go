// Package update implements an opt-in self-update flow: check a signed JSON
// manifest over HTTPS, download the new binary, verify its SHA-256, and stage
// or install it depending on the platform.
package update

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
	"unicode"
)

// Manifest is the content of <update.url>/latest.json.
type Manifest struct {
	Version     string `json:"version"`
	Notes       string `json:"notes"`
	URL         string `json:"url"`
	Sha256      string `json:"sha256"`
	Size        int64  `json:"size"`
	PublishedAt string `json:"published_at"`
	Signature   string `json:"signature,omitempty"`
}

// signedPayload is the stable byte string covered by Signature. Keeping it
// independent of JSON formatting makes signing and verification unambiguous.
func (m *Manifest) signedPayload() []byte {
	return []byte(fmt.Sprintf("%s\n%s\n%d", m.Version, m.Sha256, m.Size))
}

// VerifySignature checks an Ed25519 signature (base64) over version+sha256+size.
func (m *Manifest) VerifySignature(pubkeyB64 string) error {
	key, err := base64.StdEncoding.DecodeString(strings.TrimSpace(pubkeyB64))
	if err != nil || len(key) != ed25519.PublicKeySize {
		return errors.New("update.pubkey 不是合法的 Ed25519 公钥")
	}
	sig, err := base64.StdEncoding.DecodeString(strings.TrimSpace(m.Signature))
	if err != nil || len(sig) != ed25519.SignatureSize {
		return errors.New("清单缺少合法 signature")
	}
	if !ed25519.Verify(ed25519.PublicKey(key), m.signedPayload(), sig) {
		return errors.New("清单签名校验失败")
	}
	return nil
}

// ErrManual means the new binary was staged but cannot be swapped while the
// process is running (Windows). The caller should tell the operator to stop
// Kernpad, replace the binary, and start it again.
var ErrManual = errors.New("update staged; manual replacement required")

// SplitPubkeys normalizes one or more base64 public key settings (newline,
// comma, semicolon or whitespace separated) into a deduplicated list.
func SplitPubkeys(values ...string) []string {
	var out []string
	seen := map[string]bool{}
	for _, v := range values {
		for _, k := range strings.FieldsFunc(v, func(r rune) bool {
			return unicode.IsSpace(r) || r == ',' || r == ';'
		}) {
			k = strings.TrimSpace(k)
			if k == "" || seen[k] {
				continue
			}
			seen[k] = true
			out = append(out, k)
		}
	}
	return out
}

// CheckURL is Check for an explicit manifest URL (settings update.manifest_url).
// When any public key is supplied the manifest must carry a valid signature
// from at least one configured key (supports key rotation).
func CheckURL(ctx context.Context, client *http.Client, manifestURL, current string, pubkey ...string) (*Manifest, bool, error) {
	u, err := url.Parse(strings.TrimSpace(manifestURL))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") {
		return nil, false, errors.New("manifest url must be http(s)")
	}
	if client == nil {
		client = &http.Client{Timeout: 20 * time.Second}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, false, err
	}
	req.Header.Set("User-Agent", "Kernpad-Updater")
	resp, err := client.Do(req)
	if err != nil {
		return nil, false, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, false, fmt.Errorf("manifest: %s", resp.Status)
	}
	var m Manifest
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&m); err != nil {
		return nil, false, fmt.Errorf("manifest: %w", err)
	}
	if m.Version == "" || m.URL == "" || m.Sha256 == "" {
		return nil, false, errors.New("manifest is missing version/url/sha256")
	}
	if keys := SplitPubkeys(pubkey...); len(keys) > 0 {
		var lastErr error
		ok := false
		for _, k := range keys {
			if err := m.VerifySignature(k); err == nil {
				ok = true
				break
			} else if lastErr == nil {
				lastErr = err
			}
		}
		if !ok {
			if lastErr == nil {
				lastErr = errors.New("清单签名校验失败")
			}
			return nil, false, lastErr
		}
	}
	return &m, CompareVersions(m.Version, current) > 0, nil
}

// Stage downloads the manifest binary into dir and verifies its checksum.
func Stage(ctx context.Context, client *http.Client, m *Manifest, dir string) (string, error) {
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Minute}
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	name := filepath.Base(m.URL)
	if name == "" || name == "." || name == "/" {
		name = "kernpad"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, m.URL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "Kernpad-Updater")
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("download: %s", resp.Status)
	}
	dst := filepath.Join(dir, name)
	tmp := dst + ".part"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h), io.LimitReader(resp.Body, 1<<30))
	cerr := f.Close()
	if err != nil || cerr != nil {
		os.Remove(tmp)
		if err != nil {
			return "", err
		}
		return "", cerr
	}
	if !strings.EqualFold(hex.EncodeToString(h.Sum(nil)), m.Sha256) {
		os.Remove(tmp)
		return "", errors.New("checksum mismatch")
	}
	if m.Size > 0 && n != m.Size {
		os.Remove(tmp)
		return "", fmt.Errorf("size mismatch: got %d want %d", n, m.Size)
	}
	if err := os.Rename(tmp, dst); err != nil {
		os.Remove(tmp)
		return "", err
	}
	return dst, nil
}

// Check fetches latest.json below base and reports whether it is newer than
// current. It never follows non-HTTP(S) URLs.
func Check(ctx context.Context, client *http.Client, base, current string) (*Manifest, bool, error) {
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	if base == "" {
		return nil, false, errors.New("update url is empty")
	}
	u, err := url.Parse(base + "/latest.json")
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") {
		return nil, false, errors.New("update url must be http(s)")
	}
	if client == nil {
		client = &http.Client{Timeout: 20 * time.Second}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, false, err
	}
	req.Header.Set("User-Agent", "Kernpad-Updater")
	resp, err := client.Do(req)
	if err != nil {
		return nil, false, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, false, fmt.Errorf("manifest: %s", resp.Status)
	}
	var m Manifest
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&m); err != nil {
		return nil, false, fmt.Errorf("manifest: %w", err)
	}
	if m.Version == "" || m.URL == "" || m.Sha256 == "" {
		return nil, false, errors.New("manifest is missing version/url/sha256")
	}
	return &m, CompareVersions(m.Version, current) > 0, nil
}

// Download verifies the manifest checksum and writes the binary next to the
// running executable as "<exe>.new". It returns the staged path.
func Download(ctx context.Context, client *http.Client, m *Manifest, target string) (string, error) {
	if client == nil {
		client = &http.Client{Timeout: 5 * time.Minute}
	}
	staged := target + ".new"
	tmp := staged + ".part"

	var offset int64
	if fi, err := os.Stat(tmp); err == nil && fi.Size() > 0 {
		offset = fi.Size()
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, m.URL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "Kernpad-Updater")
	if offset > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", offset))
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	// A server that ignores Range answers 200 with the whole file; start over.
	resuming := offset > 0 && resp.StatusCode == http.StatusPartialContent
	if offset > 0 && !resuming {
		offset = 0
	}
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
		return "", fmt.Errorf("download: %s", resp.Status)
	}

	flags := os.O_CREATE | os.O_WRONLY
	if resuming {
		flags |= os.O_APPEND
	} else {
		flags |= os.O_TRUNC
	}
	f, err := os.OpenFile(tmp, flags, 0o755)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	if resuming {
		// Hash the bytes already on disk so the final digest covers the file.
		if old, err := os.Open(tmp); err == nil {
			_, _ = io.Copy(h, old)
			old.Close()
		} else {
			f.Close()
			os.Remove(tmp)
			return "", err
		}
	}
	n, err := io.Copy(io.MultiWriter(f, h), io.LimitReader(resp.Body, 512<<20))
	cerr := f.Close()
	if err != nil {
		// Keep the partial file so the next attempt can resume.
		return "", err
	}
	if cerr != nil {
		return "", cerr
	}
	total := offset + n
	sum := hex.EncodeToString(h.Sum(nil))
	if !strings.EqualFold(sum, m.Sha256) {
		os.Remove(tmp)
		return "", fmt.Errorf("checksum mismatch: got %s", sum)
	}
	if m.Size > 0 && total != m.Size {
		os.Remove(tmp)
		return "", fmt.Errorf("size mismatch: got %d want %d", total, m.Size)
	}
	if err := os.Rename(tmp, staged); err != nil {
		os.Remove(tmp)
		return "", err
	}
	return staged, nil
}

// Install swaps the staged binary into place. On Windows a running executable
// cannot be replaced, so it returns ErrManual with the staged path.
func Install(staged, target string) error {
	if runtime.GOOS == "windows" {
		return fmt.Errorf("%w: %s", ErrManual, staged)
	}
	backup := target + ".bak"
	_ = os.Remove(backup)
	if err := copyFile(target, backup); err != nil {
		return err
	}
	if err := os.Rename(staged, target); err != nil {
		return err
	}
	return os.Chmod(target, 0o755)
}

// CompareVersions compares dotted numeric versions (1.2.3). A "-suffix" is
// ignored; non-numeric parts compare as 0.
//
// Release epochs: before resetting the public version line to 1.0.0 the
// project used legacy majors 3.x–22.x (including 9.0.0 and 20.x–22.x). Those
// are treated as an older epoch so any legacy install upgrades cleanly to
// the current 1.x+ line instead of being rejected as a downgrade. Within the
// new epoch ordinary numeric ordering applies, e.g. 1.10.0 > 1.9.0 and
// 2.0.0 > 1.99.0.
func CompareVersions(a, b string) int {
	pa := versionParts(a)
	pb := versionParts(b)
	ea := versionEpoch(pa)
	eb := versionEpoch(pb)
	if ea != eb {
		if ea > eb {
			return 1
		}
		return -1
	}
	for i := 0; i < len(pa) || i < len(pb); i++ {
		var x, y int
		if i < len(pa) {
			x = pa[i]
		}
		if i < len(pb) {
			y = pb[i]
		}
		if x != y {
			if x > y {
				return 1
			}
			return -1
		}
	}
	return 0
}

// versionEpoch returns 0 for legacy 3.x–22.x versions and 1 for the reset
// version line (0.x–2.x) and anything above 22.
func versionEpoch(parts []int) int {
	if len(parts) == 0 {
		return 0
	}
	major := parts[0]
	if major >= 3 && major <= 22 {
		return 0
	}
	return 1
}

func versionParts(v string) []int {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	if i := strings.IndexAny(v, "-+"); i >= 0 {
		v = v[:i]
	}
	fields := strings.Split(v, ".")
	out := make([]int, 0, len(fields))
	for _, f := range fields {
		n := 0
		for _, r := range f {
			if r < '0' || r > '9' {
				break
			}
			n = n*10 + int(r-'0')
		}
		out = append(out, n)
	}
	return out
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// ExePath returns the absolute path of the running executable.
func ExePath() (string, error) {
	p, err := os.Executable()
	if err != nil {
		return "", err
	}
	return filepath.Abs(p)
}

const (
	pendingUpdateFile = "update.pending"
	updateStateFile   = "update-state.json"
)

// PendingUpdate is written before a binary swap starts and consumed at the
// next boot. If the process dies between the swap and the health check, the
// next successful boot automatically finalizes the interruption record and
// cleans temporary update files (the startup runtime itself is the liveness
// proof for the new binary).
type PendingUpdate struct {
	Target      string `json:"target,omitempty"`
	Backup      string `json:"backup,omitempty"`
	FromVersion string `json:"from_version,omitempty"`
	ToVersion   string `json:"to_version,omitempty"`
	Staged      string `json:"staged,omitempty"`
	StartedAt   string `json:"started_at,omitempty"`
}

// UpdateRecovery is persisted in <dataDir>/update-state.json.
type UpdateRecovery struct {
	Status         string   `json:"status"`
	Message        string   `json:"message"`
	FromVersion    string   `json:"from_version,omitempty"`
	ToVersion      string   `json:"to_version,omitempty"`
	CurrentVersion string   `json:"current_version,omitempty"`
	Target         string   `json:"target,omitempty"`
	Backup         string   `json:"backup,omitempty"`
	StartedAt      string   `json:"started_at,omitempty"`
	CompletedAt    string   `json:"completed_at"`
	CleanedFiles   []string `json:"cleaned_files,omitempty"`
	RestoredBackup bool     `json:"restored_backup,omitempty"`
}

// PendingUpdatePath returns the marker file path.
func PendingUpdatePath(dataDir string) string { return filepath.Join(dataDir, pendingUpdateFile) }

// UpdateStatePath returns the recovery state file path.
func UpdateStatePath(dataDir string) string { return filepath.Join(dataDir, updateStateFile) }

// WritePending atomically records an in-progress update.
func WritePending(dataDir string, p PendingUpdate) error {
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return err
	}
	if strings.TrimSpace(p.StartedAt) == "" {
		p.StartedAt = time.Now().UTC().Format(time.RFC3339)
	}
	b, err := json.Marshal(p)
	if err != nil {
		return err
	}
	tmp := PendingUpdatePath(dataDir) + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, PendingUpdatePath(dataDir))
}

// ClearPending removes the pending marker.
func ClearPending(dataDir string) { _ = os.Remove(PendingUpdatePath(dataDir)) }

// ReadRecoveryState returns the last persisted recovery record, if any.
func ReadRecoveryState(dataDir string) (*UpdateRecovery, error) {
	b, err := os.ReadFile(UpdateStatePath(dataDir))
	if err != nil {
		return nil, err
	}
	var rec UpdateRecovery
	if err := json.Unmarshal(b, &rec); err != nil {
		return nil, err
	}
	return &rec, nil
}

// RecoverInterruptedUpdate consumes an update.pending marker at process boot.
// A marker with no valid JSON (written by shell installers) is still treated
// as an interrupted update. Temporary .new/.part files next to target are
// removed, a missing target is restored from the backup, and the outcome is
// persisted to update-state.json for the admin panel/ops diagnostics.
func RecoverInterruptedUpdate(dataDir, target, currentVersion string) (*UpdateRecovery, bool, error) {
	raw, err := os.ReadFile(PendingUpdatePath(dataDir))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, false, nil
		}
		return nil, false, err
	}
	var p PendingUpdate
	if jerr := json.Unmarshal(raw, &p); jerr != nil {
		p = PendingUpdate{}
	}
	if p.Target == "" {
		p.Target = target
	}
	if p.Backup == "" && p.Target != "" {
		p.Backup = p.Target + ".bak"
	}
	rec := &UpdateRecovery{
		Status:         "recovered_on_boot",
		Message:        "检测到上次升级被中断；当前程序已成功启动，已自动完成中断判定并清理临时更新文件",
		FromVersion:    p.FromVersion,
		ToVersion:      p.ToVersion,
		CurrentVersion: currentVersion,
		Target:         p.Target,
		Backup:         p.Backup,
		StartedAt:      p.StartedAt,
		CompletedAt:    time.Now().UTC().Format(time.RFC3339),
	}
	// If the target binary is missing but a backup exists, restore it. This is
	// safe even on a running process path on Unix (rename/copy over deleted
	// path); on Windows the live executable path cannot be missing.
	if p.Target != "" {
		if _, statErr := os.Stat(p.Target); os.IsNotExist(statErr) {
			if _, bakErr := os.Stat(p.Backup); bakErr == nil {
				if copyErr := copyFile(p.Backup, p.Target); copyErr == nil {
					_ = os.Chmod(p.Target, 0o755)
					rec.RestoredBackup = true
					rec.Message = "检测到上次升级被中断且程序文件缺失，已从 .bak 自动恢复旧版本"
				}
			}
		}
		candidates := []string{
			p.Target + ".new",
			p.Target + ".new.part",
			p.Target + ".part",
		}
		for _, c := range candidates {
			if _, statErr := os.Stat(c); statErr == nil {
				if os.Remove(c) == nil {
					rec.CleanedFiles = append(rec.CleanedFiles, c)
				}
			}
		}
	}
	_ = os.MkdirAll(dataDir, 0o755)
	if b, merr := json.MarshalIndent(rec, "", "  "); merr == nil {
		tmp := UpdateStatePath(dataDir) + ".tmp"
		if werr := os.WriteFile(tmp, b, 0o644); werr == nil {
			_ = os.Rename(tmp, UpdateStatePath(dataDir))
		} else {
			return rec, true, werr
		}
	}
	_ = os.Remove(PendingUpdatePath(dataDir))
	return rec, true, nil
}
