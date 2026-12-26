package server

import "net/http"

// apiAuditVerify recomputes the audit hash chain and reports the first broken entry.
func (s *Server) apiAuditVerify(w http.ResponseWriter, r *http.Request) {
	checked, legacy, broken, err := s.Store.VerifyAuditChain(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "verify_failed", err.Error())
		return
	}
	resp := map[string]any{
		"ok":        broken == "",
		"checked":   checked,
		"legacy":    legacy,
		"broken_at": broken,
	}
	for k, v := range s.auditAnchorSummary(r.Context()) {
		resp[k] = v
	}
	if broken == "" {
		resp["message"] = "哈希链完整"
	} else {
		resp["message"] = "发现被篡改或断链的记录，从该条起无法校验"
	}
	s.audit(r, "ops.audit_verify", "audit", "", map[bool]string{true: "链完整", false: "链断裂 " + broken}[broken == ""])
	writeJSON(w, http.StatusOK, resp)
}
