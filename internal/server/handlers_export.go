package server

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"fmt"
	"net/http"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"kernpad/internal/markdown"
	"kernpad/internal/model"
	"kernpad/internal/store"
)

// apiContentExport streams selected (or all) content as CSV or a Markdown zip.
// GET /api/v1/content/export?ids=a,b&format=md|csv
func (s *Server) apiContentExport(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	format := r.URL.Query().Get("format")
	if format == "" {
		format = "md"
	}
	ids := strings.Split(strings.TrimSpace(r.URL.Query().Get("ids")), ",")
	var items []*model.Content
	if len(ids) == 1 && ids[0] == "" {
		page, _, err := s.Store.ListContent(r.Context(), store.ContentFilter{Page: 1, Size: 1000})
		if err != nil {
			writeError(w, http.StatusInternalServerError, "db_error", err.Error())
			return
		}
		items = page
	} else {
		if len(ids) > 1000 {
			writeError(w, http.StatusBadRequest, "too_many", "一次最多导出 1000 条")
			return
		}
		for _, id := range ids {
			c, err := s.Store.ContentByID(r.Context(), id)
			if err != nil {
				continue
			}
			if !s.canEdit(r, c) {
				continue
			}
			items = append(items, c)
		}
	}
	if len(items) == 0 {
		writeError(w, http.StatusBadRequest, "empty", "没有可导出的内容")
		return
	}
	_ = u
	stamp := timeStamp()
	s.audit(r, "content.export", format, fmt.Sprintf("%d", len(items)), "导出内容 "+format)

	switch format {
	case "csv":
		var buf bytes.Buffer
		buf.WriteString("\ufeff") // Excel 友好 BOM
		cw := csv.NewWriter(&buf)
		_ = cw.Write([]string{"id", "type", "status", "title", "slug", "excerpt", "categories", "tags", "created_at", "updated_at"})
		for _, c := range items {
			_ = cw.Write([]string{c.ID, c.Type, c.Status, c.Title, c.Slug, c.Excerpt, joinTax(c.Categories), joinTax(c.Tags), c.CreatedAt.Format("2006-01-02 15:04"), c.UpdatedAt.Format("2006-01-02 15:04")})
		}
		cw.Flush()
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="kernpad-content-`+stamp+`.csv"`)
		_, _ = w.Write(buf.Bytes())
	default:
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		seen := map[string]int{}
		for _, c := range items {
			name := sanitizeFileName(c.Slug)
			if name == "" {
				name = "content-" + c.ID
			}
			seen[name]++
			if seen[name] > 1 {
				name = fmt.Sprintf("%s-%d", name, seen[name])
			}
			f, err := zw.Create(name + ".md")
			if err != nil {
				continue
			}
			_, _ = f.Write([]byte(renderExportMarkdown(c)))
		}
		_ = zw.Close()
		w.Header().Set("Content-Type", "application/zip")
		w.Header().Set("Content-Disposition", `attachment; filename="kernpad-content-`+stamp+`.zip"`)
		_, _ = w.Write(buf.Bytes())
	}
}

// apiContentImport accepts .md / .markdown / .txt / .csv uploads and creates
// drafts. Slugs are de-duplicated by the store; nothing is published.
func (s *Server) apiContentImport(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		writeError(w, http.StatusBadRequest, "bad_upload", "请上传 Markdown 或 CSV 文件")
		return
	}
	files := r.MultipartForm.File["files"]
	if len(files) == 0 {
		files = r.MultipartForm.File["file"]
	}
	if len(files) == 0 {
		writeError(w, http.StatusBadRequest, "files_required", "没有收到文件")
		return
	}
	if len(files) > 100 {
		writeError(w, http.StatusBadRequest, "too_many", "一次最多导入 100 个文件")
		return
	}
	imported, skipped := 0, 0
	var errs []string
	for _, fh := range files {
		ext := strings.ToLower(filepath.Ext(fh.Filename))
		f, err := fh.Open()
		if err != nil {
			errs = append(errs, fh.Filename+": 无法读取")
			continue
		}
		data := make([]byte, 0, fh.Size)
		buf := make([]byte, 32*1024)
		for {
			n, rerr := f.Read(buf)
			data = append(data, buf[:n]...)
			if rerr != nil {
				break
			}
		}
		f.Close()
		var items []*model.Content
		switch ext {
		case ".csv":
			items = parseImportCSV(data)
		case ".md", ".markdown", ".txt":
			items = []*model.Content{parseImportMarkdown(string(data), fh.Filename)}
		default:
			errs = append(errs, fh.Filename+": 仅支持 .md/.markdown/.txt/.csv")
			continue
		}
		for _, c := range items {
			if c == nil || strings.TrimSpace(c.Title) == "" {
				skipped++
				continue
			}
			if strings.TrimSpace(c.Slug) == "" {
				c.Slug = slugifyName(c.Title)
			}
			c.AuthorID = u.ID
			c.Status = model.ContentDraft
			if c.Type == "" {
				c.Type = "post"
			}
			c.ContentHTML = markdown.Render(c.ContentRaw)
			if err := s.Store.CreateContent(r.Context(), c); err != nil {
				skipped++
				errs = append(errs, c.Title+": "+err.Error())
				continue
			}
			s.Store.Reindex(r.Context(), c)
			imported++
		}
	}
	s.audit(r, "content.import", "", fmt.Sprintf("%d", imported), "导入内容 "+fmt.Sprint(imported)+" 条")
	writeJSON(w, http.StatusOK, map[string]any{"imported": imported, "skipped": skipped, "errors": errs})
}

func joinTax(ts []model.Taxonomy) string {
	names := make([]string, 0, len(ts))
	for _, t := range ts {
		names = append(names, t.Name)
	}
	sort.Strings(names)
	return strings.Join(names, ", ")
}

func renderExportMarkdown(c *model.Content) string {
	var b strings.Builder
	b.WriteString("---\n")
	fmt.Fprintf(&b, "title: %q\n", c.Title)
	fmt.Fprintf(&b, "slug: %s\n", c.Slug)
	fmt.Fprintf(&b, "type: %s\n", c.Type)
	fmt.Fprintf(&b, "status: draft\n")
	if c.Excerpt != "" {
		fmt.Fprintf(&b, "excerpt: %q\n", c.Excerpt)
	}
	if v := joinTax(c.Categories); v != "" {
		fmt.Fprintf(&b, "categories: %s\n", v)
	}
	if v := joinTax(c.Tags); v != "" {
		fmt.Fprintf(&b, "tags: %s\n", v)
	}
	b.WriteString("---\n\n")
	b.WriteString(c.ContentRaw)
	b.WriteString("\n")
	return b.String()
}

func parseImportMarkdown(raw, filename string) *model.Content {
	c := &model.Content{}
	body := raw
	if strings.HasPrefix(strings.TrimSpace(raw), "---") {
		trimmed := strings.TrimSpace(raw)
		rest := strings.TrimPrefix(trimmed, "---")
		if idx := strings.Index(rest, "\n---"); idx >= 0 {
			front := rest[:idx]
			body = strings.TrimPrefix(rest[idx+4:], "\n")
			for _, line := range strings.Split(front, "\n") {
				kv := strings.SplitN(line, ":", 2)
				if len(kv) != 2 {
					continue
				}
				key, val := strings.TrimSpace(kv[0]), strings.TrimSpace(kv[1])
				val = strings.Trim(val, `"'`)
				switch key {
				case "title":
					c.Title = val
				case "slug":
					c.Slug = val
				case "type":
					if val == "page" {
						c.Type = "page"
					}
				case "excerpt", "description":
					c.Excerpt = val
				case "categories", "category":
					c.Categories = taxonomiesFromNames("category", val)
				case "tags", "tag":
					c.Tags = taxonomiesFromNames("tag", val)
				}
			}
		}
	}
	if c.Title == "" {
		for _, line := range strings.Split(body, "\n") {
			if strings.HasPrefix(strings.TrimSpace(line), "# ") {
				c.Title = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "# "))
				break
			}
		}
	}
	if c.Title == "" {
		c.Title = strings.TrimSuffix(filepath.Base(filename), filepath.Ext(filename))
	}
	c.ContentRaw = strings.TrimSpace(body)
	return c
}

func parseImportCSV(data []byte) []*model.Content {
	rdr := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(data, []byte("\ufeff"))))
	rdr.FieldsPerRecord = -1
	rows, err := rdr.ReadAll()
	if err != nil || len(rows) < 2 {
		return nil
	}
	head := map[string]int{}
	for i, h := range rows[0] {
		head[strings.ToLower(strings.TrimSpace(h))] = i
	}
	cell := func(row []string, keys ...string) string {
		for _, k := range keys {
			if i, ok := head[k]; ok && i < len(row) {
				return strings.TrimSpace(row[i])
			}
		}
		return ""
	}
	var out []*model.Content
	for _, row := range rows[1:] {
		title := cell(row, "title", "标题")
		if title == "" {
			continue
		}
		c := &model.Content{Title: title, Slug: cell(row, "slug"), Excerpt: cell(row, "excerpt", "摘要"), ContentRaw: cell(row, "content", "content_raw", "正文")}
		c.Categories = taxonomiesFromNames("category", cell(row, "categories", "category", "分类"))
		c.Tags = taxonomiesFromNames("tag", cell(row, "tags", "tag", "标签"))
		out = append(out, c)
	}
	return out
}

func taxonomiesFromNames(kind, raw string) []model.Taxonomy {
	var out []model.Taxonomy
	for _, name := range strings.FieldsFunc(raw, func(r rune) bool { return r == ',' || r == ';' || r == '，' || r == '；' }) {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		out = append(out, model.Taxonomy{Kind: kind, Name: name})
	}
	return out
}

func sanitizeFileName(s string) string {
	s = strings.TrimSpace(s)
	repl := strings.NewReplacer("/", "-", "\\", "-", ":", "-", "*", "-", "?", "-", "\"", "-", "<", "-", ">", "-", "|", "-")
	s = repl.Replace(s)
	s = strings.Trim(s, ". ")
	if len([]rune(s)) > 80 {
		s = string([]rune(s)[:80])
	}
	return s
}

func timeStamp() string {
	return time.Now().Format("20060102-150405")
}
