package server

import (
	"bytes"
	"compress/flate"
	"context"
	"crypto/x509"
	"database/sql"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/beevik/etree"
	"github.com/go-chi/chi/v5"
	dsig "github.com/russellhaering/goxmldsig"

	"kernpad/internal/store"
)

const (
	samlNSProtocol  = "urn:oasis:names:tc:SAML:2.0:protocol"
	samlNSAssertion = "urn:oasis:names:tc:SAML:2.0:assertion"
	samlNSMetadata  = "urn:oasis:names:tc:SAML:2.0:metadata"
	samlBindPost    = "urn:oasis:names:tc:SAML:2.0:bindings:HTTP-POST"
	samlSubjectMail = "urn:oasis:names:tc:SAML:1.1:nameid-format:emailAddress"
)

type samlConfig struct {
	Enabled          bool
	IdPEntityID      string
	IdPSSOURL        string
	IdPCert          string
	SPEntityID       string
	ACSURL           string
	EmailAttr        string
	NameAttr         string
	UsernameAttr     string
	AutoCreate       bool
	DefaultRole      string
	AllowedDomains   []string
	ButtonLabel      string
	AllowIDPInit     bool
	ClockSkewSeconds int
}

func samlBool(v string) bool { return v == "1" || strings.EqualFold(v, "true") || v == "on" }

func samlSettings(st map[string]string) samlConfig {
	cfg := samlConfig{
		Enabled:          samlBool(st["saml.enabled"]),
		IdPEntityID:      strings.TrimSpace(st["saml.idp_entity_id"]),
		IdPSSOURL:        strings.TrimSpace(st["saml.idp_sso_url"]),
		IdPCert:          strings.TrimSpace(st["saml.idp_cert"]),
		SPEntityID:       strings.TrimSpace(st["saml.sp_entity_id"]),
		ACSURL:           strings.TrimSpace(st["saml.acs_url"]),
		EmailAttr:        strings.TrimSpace(st["saml.email_attr"]),
		NameAttr:         strings.TrimSpace(st["saml.name_attr"]),
		UsernameAttr:     strings.TrimSpace(st["saml.username_attr"]),
		AutoCreate:       samlBool(st["saml.auto_create"]),
		DefaultRole:      strings.TrimSpace(st["saml.default_role"]),
		ButtonLabel:      strings.TrimSpace(st["saml.button_label"]),
		AllowIDPInit:     samlBool(st["saml.allow_idp_initiated"]),
		ClockSkewSeconds: 180,
	}
	if cfg.EmailAttr == "" {
		cfg.EmailAttr = "email"
	}
	if cfg.NameAttr == "" {
		cfg.NameAttr = "name"
	}
	if cfg.UsernameAttr == "" {
		cfg.UsernameAttr = "preferred_username"
	}
	if cfg.DefaultRole == "" {
		cfg.DefaultRole = "editor"
	}
	if cfg.ButtonLabel == "" {
		cfg.ButtonLabel = "使用 SAML SSO 登录"
	}
	if n := atoiSafe(strings.TrimSpace(st["saml.clock_skew_seconds"])); n > 0 && n <= 3600 {
		cfg.ClockSkewSeconds = n
	}
	cfg.AllowedDomains = splitDomains(st["saml.allowed_domains"])
	return cfg
}

func splitDomains(s string) []string {
	var out []string
	for _, d := range strings.FieldsFunc(s, func(r rune) bool {
		return r == ',' || r == '，' || r == ';' || r == '；' || r == '\n' || r == ' ' || r == '\t'
	}) {
		if d = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(d)), "@"); d != "" {
			out = append(out, d)
		}
	}
	return out
}

func (s *Server) samlCfg(ctx context.Context, r *http.Request) samlConfig {
	cfg := samlSettings(s.Store.Settings(ctx))
	base := strings.TrimRight(s.siteURL(r), "/")
	if cfg.SPEntityID == "" {
		cfg.SPEntityID = base + "/api/v1/sso/saml/metadata"
	}
	if cfg.ACSURL == "" {
		cfg.ACSURL = base + "/api/v1/sso/saml/acs"
	}
	return cfg
}

func samlParseCerts(raw string) ([]*x509.Certificate, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, errors.New("未配置 IdP 证书")
	}
	var certs []*x509.Certificate
	rest := []byte(raw)
	for {
		var block *pem.Block
		block, rest = pem.Decode(rest)
		if block == nil {
			break
		}
		if block.Type == "CERTIFICATE" {
			c, err := x509.ParseCertificate(block.Bytes)
			if err != nil {
				return nil, err
			}
			certs = append(certs, c)
		}
	}
	if len(certs) == 0 {
		// Accept a bare base64 DER certificate too.
		clean := strings.Map(func(r rune) rune {
			if r == '\n' || r == '\r' || r == ' ' || r == '\t' {
				return -1
			}
			return r
		}, raw)
		der, err := base64.StdEncoding.DecodeString(clean)
		if err != nil {
			return nil, errors.New("SAML 证书格式不正确（应为 PEM 或 base64 DER）")
		}
		c, err := x509.ParseCertificate(der)
		if err != nil {
			return nil, err
		}
		certs = append(certs, c)
	}
	return certs, nil
}

func samlChild(el *etree.Element, local string) *etree.Element {
	if el == nil {
		return nil
	}
	for _, c := range el.ChildElements() {
		if c.Tag == local {
			return c
		}
	}
	return nil
}

func samlDescendants(el *etree.Element, local string, out *[]*etree.Element) {
	if el == nil {
		return
	}
	for _, c := range el.ChildElements() {
		if c.Tag == local {
			*out = append(*out, c)
		}
		samlDescendants(c, local, out)
	}
}

func samlDesc(el *etree.Element, local string) *etree.Element {
	var out []*etree.Element
	samlDescendants(el, local, &out)
	if len(out) == 0 {
		return nil
	}
	return out[0]
}

func samlHasSignature(el *etree.Element) bool {
	for _, c := range el.ChildElements() {
		if c.Tag == "Signature" {
			return true
		}
	}
	return false
}

func samlParseTime(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, false
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339} {
		if t, err := time.Parse(layout, s); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

type samlIdentity struct {
	Email      string
	Name       string
	Username   string
	NameID     string
	Attributes map[string]string
	Issuer     string
}

// validateSAMLResponse verifies the XML signature, issuer, conditions,
// audience, subject confirmation and extracts the identity attributes.
func validateSAMLResponse(rawXML []byte, cfg samlConfig, expectedRequestID, acsURL string, now time.Time) (*samlIdentity, error) {
	if len(rawXML) == 0 || len(rawXML) > 4<<20 {
		return nil, errors.New("SAML 响应为空或过大")
	}
	certs, err := samlParseCerts(cfg.IdPCert)
	if err != nil {
		return nil, err
	}
	doc := etree.NewDocument()
	if err := doc.ReadFromBytes(rawXML); err != nil {
		return nil, errors.New("SAML 响应不是有效的 XML")
	}
	resp := doc.Root()
	if resp == nil || resp.Tag != "Response" {
		return nil, errors.New("SAML 响应根元素不正确")
	}
	// Only one assertion is accepted; multiple assertions are a wrapping risk.
	var assertions []*etree.Element
	for _, c := range resp.ChildElements() {
		if c.Tag == "Assertion" {
			assertions = append(assertions, c)
		}
	}
	if len(assertions) != 1 {
		return nil, errors.New("SAML 响应中必须且只能包含一个断言")
	}
	rawAssertion := assertions[0]
	vctx := dsig.NewDefaultValidationContext(&dsig.MemoryX509CertificateStore{Roots: certs})
	// Default Id attr is used by most IdPs; make sure signed elements have one.
	var signedAssertion *etree.Element
	var signedResponse *etree.Element
	if samlHasSignature(resp) {
		v, verr := vctx.Validate(resp)
		if verr != nil {
			return nil, fmt.Errorf("SAML 响应签名校验失败：%w", verr)
		}
		signedResponse = v
		// Use the assertion inside the verified response copy.
		for _, c := range signedResponse.ChildElements() {
			if c.Tag == "Assertion" {
				rawAssertion = c
				break
			}
		}
	} else if samlHasSignature(rawAssertion) {
		v, verr := vctx.Validate(rawAssertion)
		if verr != nil {
			return nil, fmt.Errorf("SAML 断言签名校验失败：%w", verr)
		}
		signedAssertion = v
	} else {
		return nil, errors.New("SAML 响应或断言未签名")
	}
	if samlHasSignature(rawAssertion) && signedAssertion == nil && signedResponse == nil {
		v, verr := vctx.Validate(rawAssertion)
		if verr != nil {
			return nil, fmt.Errorf("SAML 断言签名校验失败：%w", verr)
		}
		signedAssertion = v
	}
	assertion := rawAssertion
	if signedAssertion != nil {
		assertion = signedAssertion
	}
	skew := time.Duration(cfg.ClockSkewSeconds) * time.Second
	// Status
	if status := samlChild(resp, "Status"); status != nil {
		if code := samlChild(status, "StatusCode"); code != nil {
			if v := code.SelectAttrValue("Value", ""); v != "" && !strings.HasSuffix(v, ":Success") {
				return nil, fmt.Errorf("IdP 返回失败状态：%s", v)
			}
		}
	}
	// Issuer (Response or Assertion)
	issuer := ""
	if el := samlChild(resp, "Issuer"); el != nil {
		issuer = strings.TrimSpace(el.Text())
	}
	if el := samlChild(assertion, "Issuer"); el != nil {
		issuer = strings.TrimSpace(el.Text())
	}
	if cfg.IdPEntityID != "" && issuer != cfg.IdPEntityID {
		return nil, errors.New("SAML Issuer 与配置的 IdP EntityID 不一致")
	}
	// Conditions: NotBefore/NotOnOrAfter, Audience
	if cond := samlChild(assertion, "Conditions"); cond != nil {
		if nb, ok := samlParseTime(cond.SelectAttrValue("NotBefore", "")); ok && now.Add(skew).Before(nb) {
			return nil, errors.New("SAML 断言尚未生效")
		}
		if na, ok := samlParseTime(cond.SelectAttrValue("NotOnOrAfter", "")); ok && !now.Before(na.Add(skew)) {
			return nil, errors.New("SAML 断言已过期")
		}
		var auds []*etree.Element
		samlDescendants(cond, "Audience", &auds)
		if len(auds) > 0 {
			okAud := false
			for _, a := range auds {
				if strings.TrimSpace(a.Text()) == cfg.SPEntityID {
					okAud = true
				}
			}
			if !okAud {
				return nil, errors.New("SAML Audience 不匹配")
			}
		}
	}
	// Subject confirmation
	nameID := ""
	if subj := samlChild(assertion, "Subject"); subj != nil {
		if nid := samlChild(subj, "NameID"); nid != nil {
			nameID = strings.TrimSpace(nid.Text())
		}
		var scds []*etree.Element
		samlDescendants(subj, "SubjectConfirmationData", &scds)
		if len(scds) > 0 {
			okSCD := false
			for _, scd := range scds {
				recipient := strings.TrimSpace(scd.SelectAttrValue("Recipient", ""))
				inResp := strings.TrimSpace(scd.SelectAttrValue("InResponseTo", ""))
				na, _ := samlParseTime(scd.SelectAttrValue("NotOnOrAfter", ""))
				if recipient != "" && !strings.EqualFold(strings.TrimRight(recipient, "/"), strings.TrimRight(acsURL, "/")) {
					continue
				}
				if !na.IsZero() && !now.Before(na.Add(skew)) {
					continue
				}
				if expectedRequestID != "" {
					if inResp != expectedRequestID {
						continue
					}
				} else if !cfg.AllowIDPInit && inResp != "" {
					continue
				} else if !cfg.AllowIDPInit && inResp == "" {
					continue
				}
				okSCD = true
				break
			}
			if !okSCD {
				return nil, errors.New("SAML 主体确认信息校验失败")
			}
		} else if !cfg.AllowIDPInit && expectedRequestID != "" {
			return nil, errors.New("SAML 断言缺少主体确认信息")
		}
	}
	// Attributes
	attrs := map[string]string{}
	var attrEls []*etree.Element
	samlDescendants(assertion, "Attribute", &attrEls)
	lowerGet := func(names ...string) string {
		for _, n := range names {
			n = strings.ToLower(strings.TrimSpace(n))
			if n == "" {
				continue
			}
			if v, ok := attrs[n]; ok && v != "" {
				return v
			}
			// match local name of URI-style attribute names
			for k, v := range attrs {
				if i := strings.LastIndex(k, "/"); i >= 0 && strings.TrimPrefix(k[i+1:], "urn:oid:") == n && v != "" {
					return v
				}
			}
		}
		return ""
	}
	for _, a := range attrEls {
		name := strings.ToLower(strings.TrimSpace(a.SelectAttrValue("Name", "")))
		friendly := strings.ToLower(strings.TrimSpace(a.SelectAttrValue("FriendlyName", "")))
		val := ""
		if v := samlChild(a, "AttributeValue"); v != nil {
			val = strings.TrimSpace(v.Text())
		}
		if val == "" {
			continue
		}
		if name != "" {
			attrs[name] = val
		}
		if friendly != "" {
			if _, exists := attrs[friendly]; !exists {
				attrs[friendly] = val
			}
		}
	}
	email := strings.ToLower(strings.TrimSpace(lowerGet(cfg.EmailAttr, "email", "mail", "urn:oid:0.9.2342.19200300.100.1.3", "http://schemas.xmlsoap.org/ws/2005/05/identity/claims/emailaddress")))
	if email == "" && strings.Contains(nameID, "@") {
		email = strings.ToLower(nameID)
	}
	if email == "" {
		return nil, errors.New("SAML 断言未提供邮箱")
	}
	name := lowerGet(cfg.NameAttr, "name", "displayName", "cn")
	username := lowerGet(cfg.UsernameAttr, "preferred_username", "username", "uid")
	if displayName, ok := attrs["http://schemas.xmlsoap.org/ws/2005/05/identity/claims/name"]; ok && name == "" {
		name = displayName
	}
	return &samlIdentity{Email: email, Name: name, Username: username, NameID: nameID, Attributes: attrs, Issuer: issuer}, nil
}

func samlMetadataXML(cfg samlConfig) []byte {
	doc := etree.NewDocument()
	root := doc.CreateElement("md:EntityDescriptor")
	root.CreateAttr("xmlns:md", samlNSMetadata)
	root.CreateAttr("entityID", cfg.SPEntityID)
	sp := root.CreateElement("md:SPSSODescriptor")
	sp.CreateAttr("AuthnRequestsSigned", "false")
	sp.CreateAttr("WantAssertionsSigned", "true")
	sp.CreateAttr("protocolSupportEnumeration", samlNSProtocol)
	nif := sp.CreateElement("md:NameIDFormat")
	nif.SetText(samlSubjectMail)
	acs := sp.CreateElement("md:AssertionConsumerService")
	acs.CreateAttr("Binding", samlBindPost)
	acs.CreateAttr("Location", cfg.ACSURL)
	acs.CreateAttr("index", "0")
	acs.CreateAttr("isDefault", "true")
	doc.Indent(2)
	var buf bytes.Buffer
	_, _ = doc.WriteTo(&buf)
	return buf.Bytes()
}

func samlAuthnRequestXML(cfg samlConfig, requestID string, now time.Time) []byte {
	doc := etree.NewDocument()
	root := doc.CreateElement("samlp:AuthnRequest")
	root.CreateAttr("xmlns:samlp", samlNSProtocol)
	root.CreateAttr("xmlns:saml", samlNSAssertion)
	root.CreateAttr("ID", requestID)
	root.CreateAttr("Version", "2.0")
	root.CreateAttr("IssueInstant", now.UTC().Format("2006-01-02T15:04:05Z"))
	root.CreateAttr("Destination", cfg.IdPSSOURL)
	root.CreateAttr("ProtocolBinding", samlBindPost)
	root.CreateAttr("AssertionConsumerServiceURL", cfg.ACSURL)
	iss := root.CreateElement("saml:Issuer")
	iss.SetText(cfg.SPEntityID)
	nip := root.CreateElement("samlp:NameIDPolicy")
	nip.CreateAttr("Format", samlSubjectMail)
	nip.CreateAttr("AllowCreate", "true")
	var buf bytes.Buffer
	_, _ = doc.WriteTo(&buf)
	return buf.Bytes()
}

func samlDeflateBase64(xmlData []byte) (string, error) {
	var buf bytes.Buffer
	zw, err := flate.NewWriter(&buf, flate.DefaultCompression)
	if err != nil {
		return "", err
	}
	if _, err := zw.Write(xmlData); err != nil {
		return "", err
	}
	if err := zw.Close(); err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(buf.Bytes()), nil
}

func (s *Server) samlPublicRoutes(api chi.Router) {
	api.Get("/sso/saml/status", s.apiSAMLStatus)
	api.Get("/sso/saml/metadata", s.apiSAMLMetadata)
	api.Get("/sso/saml/start", s.apiSAMLStart)
	api.Post("/sso/saml/acs", s.apiSAMLACS)
}

func (s *Server) apiSAMLStatus(w http.ResponseWriter, r *http.Request) {
	cfg := s.samlCfg(r.Context(), r)
	writeJSON(w, http.StatusOK, map[string]any{
		"enabled": cfg.Enabled, "label": cfg.ButtonLabel,
		"sp_entity_id": cfg.SPEntityID, "acs_url": cfg.ACSURL,
		"metadata_url": strings.TrimRight(s.siteURL(r), "/") + "/api/v1/sso/saml/metadata",
	})
}

func (s *Server) apiSAMLMetadata(w http.ResponseWriter, r *http.Request) {
	cfg := s.samlCfg(r.Context(), r)
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=600")
	_, _ = w.Write(samlMetadataXML(cfg))
}

func (s *Server) apiSAMLStart(w http.ResponseWriter, r *http.Request) {
	cfg := s.samlCfg(r.Context(), r)
	if !cfg.Enabled || cfg.IdPSSOURL == "" || cfg.IdPCert == "" {
		s.ssoErrorPage(w, http.StatusBadRequest, "SAML SSO 未开启或未配置 IdP 地址/证书。")
		return
	}
	state := randomSSOToken(24)
	reqID := "_" + randomSSOToken(20)
	http.SetCookie(w, &http.Cookie{
		Name: "kp_saml_state", Value: state, Path: "/", HttpOnly: true,
		SameSite: http.SameSiteLaxMode, Secure: s.Cfg.CookieSecure, MaxAge: 600,
	})
	http.SetCookie(w, &http.Cookie{
		Name: "kp_saml_req", Value: reqID, Path: "/", HttpOnly: true,
		SameSite: http.SameSiteLaxMode, Secure: s.Cfg.CookieSecure, MaxAge: 600,
	})
	reqXML := samlAuthnRequestXML(cfg, reqID, time.Now())
	encoded, err := samlDeflateBase64(reqXML)
	if err != nil {
		s.ssoErrorPage(w, http.StatusInternalServerError, "生成 SAML 请求失败。")
		return
	}
	q := url.Values{}
	q.Set("SAMLRequest", encoded)
	q.Set("RelayState", state)
	sep := "?"
	if strings.Contains(cfg.IdPSSOURL, "?") {
		sep = "&"
	}
	http.Redirect(w, r, cfg.IdPSSOURL+sep+q.Encode(), http.StatusFound)
}

func (s *Server) apiSAMLACS(w http.ResponseWriter, r *http.Request) {
	cfg := s.samlCfg(r.Context(), r)
	if !cfg.Enabled {
		s.ssoErrorPage(w, http.StatusBadRequest, "SAML SSO 未开启或未配置。")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4<<20)
	if err := r.ParseForm(); err != nil {
		s.ssoErrorPage(w, http.StatusBadRequest, "SAML 表单解析失败。")
		return
	}
	relayState := strings.TrimSpace(r.PostFormValue("RelayState"))
	samlResponse := strings.TrimSpace(r.PostFormValue("SAMLResponse"))
	if samlResponse == "" {
		s.ssoErrorPage(w, http.StatusBadRequest, "缺少 SAMLResponse。")
		return
	}
	reqID := ""
	if !cfg.AllowIDPInit || relayState != "" {
		stateCookie, err1 := r.Cookie("kp_saml_state")
		reqCookie, err2 := r.Cookie("kp_saml_req")
		if err1 != nil || err2 != nil || stateCookie.Value == "" || relayState == "" || stateCookie.Value != relayState {
			s.ssoErrorPage(w, http.StatusBadRequest, "SAML 登录状态已过期或不匹配，请返回重试。")
			return
		}
		reqID = reqCookie.Value
		http.SetCookie(w, &http.Cookie{Name: "kp_saml_state", Value: "", Path: "/", MaxAge: -1, HttpOnly: true})
		http.SetCookie(w, &http.Cookie{Name: "kp_saml_req", Value: "", Path: "/", MaxAge: -1, HttpOnly: true})
		if !cfg.AllowIDPInit && reqID == "" {
			s.ssoErrorPage(w, http.StatusBadRequest, "缺少 SAML 请求标识。")
			return
		}
	}
	raw, err := base64.StdEncoding.DecodeString(strings.Map(func(r rune) rune {
		if r == ' ' || r == '\n' || r == '\r' || r == '\t' {
			return -1
		}
		return r
	}, samlResponse))
	if err != nil {
		s.ssoErrorPage(w, http.StatusBadRequest, "SAMLResponse 解码失败。")
		return
	}
	ident, err := validateSAMLResponse(raw, cfg, reqID, cfg.ACSURL, time.Now())
	if err != nil {
		s.Logger.Warn("saml validation failed", "err", err)
		s.ssoErrorPage(w, http.StatusUnauthorized, "SAML 校验失败："+err.Error())
		return
	}
	if len(cfg.AllowedDomains) > 0 && !emailAllowed(ident.Email, cfg.AllowedDomains) {
		s.ssoErrorPage(w, http.StatusForbidden, "该邮箱域名不在允许范围内。")
		return
	}
	u, err := s.Store.UserByEmail(r.Context(), ident.Email)
	if err != nil {
		if !errors.Is(err, store.ErrNotFound) && !errors.Is(err, sql.ErrNoRows) {
			s.Logger.Warn("saml user lookup failed", "err", err)
			s.ssoErrorPage(w, http.StatusInternalServerError, "查询本地账号失败。")
			return
		}
		if !cfg.AutoCreate {
			s.ssoErrorPage(w, http.StatusForbidden, "本地没有与该邮箱匹配的账号，请联系管理员创建账号。")
			return
		}
		u, err = s.ssoCreateUser(r.Context(), ident.Email, ident.Username, ident.Name, cfg.DefaultRole)
		if err != nil {
			s.Logger.Warn("saml auto create user failed", "err", err)
			s.ssoErrorPage(w, http.StatusInternalServerError, "自动创建账号失败，请联系管理员。")
			return
		}
	}
	if u.Status != "active" {
		s.ssoErrorPage(w, http.StatusForbidden, "该账号已停用。")
		return
	}
	ip := clientIP(r)
	token, sess, err := s.Store.CreateSession(r.Context(), u.ID, ip, r.UserAgent(), SessionTTL)
	if err != nil {
		s.ssoErrorPage(w, http.StatusInternalServerError, "创建会话失败，请稍后再试。")
		return
	}
	s.redisSessionPut(r.Context(), token, sess, u)
	http.SetCookie(w, &http.Cookie{
		Name: SessionCookie, Value: token, Path: "/", HttpOnly: true,
		SameSite: http.SameSiteLaxMode, Secure: s.Cfg.CookieSecure, MaxAge: int(SessionTTL.Seconds()),
	})
	http.SetCookie(w, &http.Cookie{
		Name: CSRFCookie, Value: sess.CSRF, Path: "/", HttpOnly: false,
		SameSite: http.SameSiteLaxMode, Secure: s.Cfg.CookieSecure, MaxAge: int(SessionTTL.Seconds()),
	})
	s.Store.TouchLogin(r.Context(), u.ID)
	s.audit(r.WithContext(context.WithValue(r.Context(), ctxUser, u)), "login_saml", "user", u.ID, "SAML SSO 登录："+ident.Email)
	http.Redirect(w, r, "/admin/", http.StatusFound)
}
