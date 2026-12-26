package server

import (
	"net/http"
	"strconv"
)

// apiChineseIndexStatus reports the driver and inverted-index state for the
// Chinese search setup UI.
func (s *Server) apiChineseIndexStatus(w http.ResponseWriter, r *http.Request) {
	st := s.Store.Settings(r.Context())
	driver := string(s.DB.D.Driver)
	var contentCount, indexCount, tokenContent, tokenRows int
	_ = s.DB.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM kp_content WHERE deleted_at IS NULL`).Scan(&contentCount)
	_ = s.DB.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM kp_search_index`).Scan(&indexCount)
	_ = s.DB.QueryRowContext(r.Context(), `SELECT COUNT(DISTINCT content_id) FROM kp_search_tokens`).Scan(&tokenContent)
	_ = s.DB.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM kp_search_tokens`).Scan(&tokenRows)
	writeJSON(w, http.StatusOK, map[string]any{
		"driver":          driver,
		"mysql_ngram":     st["search.mysql_ngram"] == "1",
		"pg_trgm":         st["search.pg_trgm"] == "1",
		"content_count":   contentCount,
		"index_count":     indexCount,
		"token_content":   tokenContent,
		"token_rows":      tokenRows,
		"needs_rebuild":   tokenContent < indexCount || indexCount < contentCount,
		"mode":            "portable-token-index",
		"supports_native": driver == "mysql" || driver == "postgres",
		"note":            "中文检索使用可移植 token 倒排索引（kp_search_tokens），不依赖 MySQL ngram 分词器或 PostgreSQL pg_trgm 扩展；在 MySQL/PostgreSQL 下设置 search.mysql_ngram=1 或 search.pg_trgm=1 可启用该索引路径。",
	})
}

// apiChineseIndexApply rebuilds the portable search index after upgrades or
// bulk imports. CJK recall then works identically across SQLite/MySQL/PG.
func (s *Server) apiChineseIndexApply(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Rebuild bool `json:"rebuild"`
	}
	_ = decodeJSON(r, &req)
	indexed, tokens, err := s.Store.RebuildSearchTokens(r.Context())
	if err != nil {
		storeErr(w, err)
		return
	}
	s.audit(r, "search.chinese_index_rebuild", "settings", "", "content="+strconv.Itoa(indexed))
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":            true,
		"indexed":       indexed,
		"tokens":        tokens,
		"driver":        string(s.DB.D.Driver),
		"mode":          "portable-token-index",
		"needs_rebuild": false,
	})
}
