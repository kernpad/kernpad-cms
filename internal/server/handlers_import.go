package server

import (
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"

	"kernpad/internal/importer"
	"kernpad/internal/model"
)

// apiContentImportFile imports WXR (WordPress) or CSV exports as drafts.
func (s *Server) apiContentImportFile(w http.ResponseWriter, r *http.Request) {
	format := strings.ToLower(chi.URLParam(r, "format"))
	if format != "wxr" && format != "csv" {
		writeError(w, http.StatusBadRequest, "bad_format", "仅支持 wxr 或 csv")
		return
	}
	if err := r.ParseMultipartForm(20 << 20); err != nil {
		writeError(w, http.StatusBadRequest, "bad_upload", "上传文件过大或格式不正确")
		return
	}
	file, _, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "missing_file", "缺少导入文件")
		return
	}
	defer file.Close()

	drafts, err := importer.Import(format, file)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, "parse_failed", err.Error())
		return
	}
	u := userFrom(r)
	created := 0
	failed := []map[string]string{}
	for _, d := range drafts {
		c := &model.Content{
			Type:       d.Type,
			Title:      d.Title,
			Slug:       d.Slug,
			ContentRaw: d.ContentRaw,
			Excerpt:    d.Excerpt,
			Status:     model.ContentDraft,
			AuthorID:   u.ID,
		}
		if err := s.Store.CreateContent(r.Context(), c); err != nil {
			failed = append(failed, map[string]string{"title": d.Title, "error": err.Error()})
			continue
		}
		created++
	}
	s.audit(r, "content.import", "content", "", "导入 "+format+"，成功 "+itoa(created)+"，失败 "+itoa(len(failed)))
	writeJSON(w, http.StatusOK, map[string]any{
		"format":  format,
		"total":   len(drafts),
		"created": created,
		"failed":  failed,
	})
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}
