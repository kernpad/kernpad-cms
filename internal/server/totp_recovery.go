package server

import (
	"net/http"
	"strings"
	"time"

	"kernpad/internal/auth"
	"kernpad/internal/store"
)

// apiTOTPRecoveryRegenerate replaces all recovery codes after confirming the
// account password and a current TOTP code or an existing recovery code.
func (s *Server) apiTOTPRecoveryRegenerate(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	var req struct {
		Password string `json:"password"`
		Code     string `json:"code"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "请求格式不正确")
		return
	}
	if !auth.VerifyPassword(u.PasswordHash, req.Password) {
		writeError(w, http.StatusForbidden, "invalid_password", "当前密码不正确")
		return
	}
	secret, err := s.Store.UserTOTPSecret(r.Context(), u.ID)
	if err != nil || secret == "" || strings.HasPrefix(secret, "pending:") {
		writeError(w, http.StatusBadRequest, "not_enabled", "二次验证尚未开启")
		return
	}
	code := strings.TrimSpace(req.Code)
	ok := code != "" && auth.VerifyTOTP(secret, code, time.Now())
	if !ok && code != "" {
		ok, _ = s.Store.UseRecoveryCode(r.Context(), u.ID, store.HashToken(normalizeRecovery(code)))
	}
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_code", "验证码或恢复码不正确")
		return
	}
	codes := auth.GenerateRecoveryCodes(10)
	hashes := make([]string, 0, len(codes))
	for _, c := range codes {
		hashes = append(hashes, store.HashToken(normalizeRecovery(c)))
	}
	if err := s.Store.ReplaceRecoveryCodes(r.Context(), u.ID, hashes); err != nil {
		writeError(w, http.StatusInternalServerError, "recovery_failed", "生成恢复码失败")
		return
	}
	s.audit(r, "totp_recovery_regenerate", "user", u.ID, "重新生成恢复码")
	writeJSON(w, http.StatusOK, map[string]any{
		"enabled":        true,
		"recovery_codes": codes,
		"count":          len(codes),
		"message":        "旧恢复码已全部失效，请保存新的恢复码",
	})
}
