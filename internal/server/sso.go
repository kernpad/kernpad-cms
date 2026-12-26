package server

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/golang-jwt/jwt/v5"

	"kernpad/internal/auth"
	"kernpad/internal/model"
)

type ssoSettings struct {
	Enabled        bool
	Issuer         string
	ClientID       string
	ClientSecret   string
	Scopes         string
	ButtonLabel    string
	AutoCreate     bool
	DefaultRole    string
	AllowedDomains []string
}

type oidcProvider struct {
	Issuer                string `json:"issuer"`
	AuthorizationEndpoint string `json:"authorization_endpoint"`
	TokenEndpoint         string `json:"token_endpoint"`
	UserinfoEndpoint      string `json:"userinfo_endpoint"`
	JWKSURI               string `json:"jwks_uri"`
}

type oidcJWK struct {
	Kty string `json:"kty"`
	Kid string `json:"kid"`
	Alg string `json:"alg"`
	Use string `json:"use"`
	N   string `json:"n"`
	E   string `json:"e"`
	Crv string `json:"crv"`
	X   string `json:"x"`
	Y   string `json:"y"`
}

func parseListSetting(v string) []string {
	var out []string
	for _, part := range strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == '\n' || r == ';' || r == ' ' }) {
		part = strings.ToLower(strings.TrimSpace(part))
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}

func (s *Server) ssoSettings(ctx context.Context) ssoSettings {
	st := s.Store.Settings(ctx)
	role := strings.TrimSpace(st["sso.default_role"])
	switch role {
	case "editor", "admin", "author":
	default:
		role = "editor"
	}
	return ssoSettings{
		Enabled:        st["sso.enabled"] == "1" && strings.TrimSpace(st["sso.issuer"]) != "" && strings.TrimSpace(st["sso.client_id"]) != "",
		Issuer:         strings.TrimRight(strings.TrimSpace(st["sso.issuer"]), "/"),
		ClientID:       strings.TrimSpace(st["sso.client_id"]),
		ClientSecret:   st["sso.client_secret"],
		Scopes:         strings.TrimSpace(st["sso.scopes"]),
		ButtonLabel:    strings.TrimSpace(st["sso.button_label"]),
		AutoCreate:     st["sso.auto_create"] == "1",
		DefaultRole:    role,
		AllowedDomains: parseListSetting(st["sso.allowed_domains"]),
	}
}

func (s *Server) ssoHTTPClient() *http.Client {
	return &http.Client{Timeout: 12 * time.Second}
}

func (s *Server) ssoDiscover(ctx context.Context, issuer string) (*oidcProvider, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, issuer+"/.well-known/openid-configuration", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := s.ssoHTTPClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("OIDC 发现接口返回 %d", resp.StatusCode)
	}
	var p oidcProvider
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&p); err != nil {
		return nil, err
	}
	if p.AuthorizationEndpoint == "" || p.TokenEndpoint == "" || p.JWKSURI == "" {
		return nil, errors.New("OIDC 发现文档缺少必要字段")
	}
	if p.Issuer == "" {
		p.Issuer = issuer
	}
	return &p, nil
}

func randomSSOToken(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return hex.EncodeToString([]byte(time.Now().String()))
	}
	return hex.EncodeToString(b)
}

func (s *Server) ssoRedirectURI(r *http.Request) string {
	base := strings.TrimRight(s.siteURL(r), "/")
	return base + "/api/v1/sso/callback"
}

// ssoPublicRoutes registers public SSO endpoints.
func (s *Server) ssoPublicRoutes(api chi.Router) {
	api.Get("/sso/status", s.apiSSOStatus)
	api.Get("/sso/start", s.apiSSOStart)
	api.Get("/sso/callback", s.apiSSOCallback)
}

func (s *Server) apiSSOStatus(w http.ResponseWriter, r *http.Request) {
	cfg := s.ssoSettings(r.Context())
	label := cfg.ButtonLabel
	if label == "" {
		label = "使用企业 SSO 登录"
	}
	writeJSON(w, http.StatusOK, map[string]any{"enabled": cfg.Enabled, "label": label})
}

func (s *Server) apiSSOStart(w http.ResponseWriter, r *http.Request) {
	cfg := s.ssoSettings(r.Context())
	if !cfg.Enabled {
		s.ssoErrorPage(w, http.StatusBadRequest, "企业 SSO 未开启或未配置。")
		return
	}
	prov, err := s.ssoDiscover(r.Context(), cfg.Issuer)
	if err != nil {
		s.Logger.Warn("sso discovery failed", "err", err)
		s.ssoErrorPage(w, http.StatusBadGateway, "无法连接企业登录服务，请稍后再试。")
		return
	}
	state := randomSSOToken(24)
	http.SetCookie(w, &http.Cookie{
		Name: "kp_sso_state", Value: state, Path: "/", HttpOnly: true,
		SameSite: http.SameSiteLaxMode, Secure: s.Cfg.CookieSecure, MaxAge: 600,
	})
	scopes := cfg.Scopes
	if scopes == "" {
		scopes = "openid email profile"
	}
	q := url.Values{}
	q.Set("response_type", "code")
	q.Set("client_id", cfg.ClientID)
	q.Set("redirect_uri", s.ssoRedirectURI(r))
	q.Set("scope", scopes)
	q.Set("state", state)
	sep := "?"
	if strings.Contains(prov.AuthorizationEndpoint, "?") {
		sep = "&"
	}
	http.Redirect(w, r, prov.AuthorizationEndpoint+sep+q.Encode(), http.StatusFound)
}

func (s *Server) ssoErrorPage(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = fmt.Fprintf(w, `<!doctype html><html lang="zh-CN"><meta charset="utf-8"><title>SSO 登录失败</title>
<body style="font-family:system-ui,sans-serif;padding:40px;max-width:560px;margin:0 auto;line-height:1.7">
<h2>SSO 登录失败</h2><p>%s</p><p><a href="/admin/login">返回登录页</a></p></body></html>`, htmlEscape(msg))
}

func (s *Server) apiSSOCallback(w http.ResponseWriter, r *http.Request) {
	cfg := s.ssoSettings(r.Context())
	if !cfg.Enabled {
		s.ssoErrorPage(w, http.StatusBadRequest, "企业 SSO 未开启或未配置。")
		return
	}
	stateCookie, err := r.Cookie("kp_sso_state")
	if err != nil || stateCookie.Value == "" || r.URL.Query().Get("state") == "" || stateCookie.Value != r.URL.Query().Get("state") {
		s.ssoErrorPage(w, http.StatusBadRequest, "登录状态已过期或不匹配，请返回重试。")
		return
	}
	http.SetCookie(w, &http.Cookie{Name: "kp_sso_state", Value: "", Path: "/", MaxAge: -1, HttpOnly: true})
	if e := r.URL.Query().Get("error"); e != "" {
		s.ssoErrorPage(w, http.StatusBadRequest, "登录服务拒绝了请求："+e)
		return
	}
	code := strings.TrimSpace(r.URL.Query().Get("code"))
	if code == "" {
		s.ssoErrorPage(w, http.StatusBadRequest, "缺少授权码。")
		return
	}
	prov, err := s.ssoDiscover(r.Context(), cfg.Issuer)
	if err != nil {
		s.Logger.Warn("sso discovery failed", "err", err)
		s.ssoErrorPage(w, http.StatusBadGateway, "无法连接企业登录服务，请稍后再试。")
		return
	}
	tokResp, err := s.ssoExchangeCode(r.Context(), prov, cfg, code, s.ssoRedirectURI(r))
	if err != nil {
		s.Logger.Warn("sso token exchange failed", "err", err)
		s.ssoErrorPage(w, http.StatusBadGateway, "登录令牌交换失败。")
		return
	}
	claims, err := s.ssoVerifyIDToken(r.Context(), prov, cfg, tokResp.IDToken)
	if err != nil {
		s.Logger.Warn("sso id_token verify failed", "err", err)
		s.ssoErrorPage(w, http.StatusUnauthorized, "登录令牌校验失败。")
		return
	}
	email := claimString(claims, "email")
	name := claimString(claims, "name")
	username := claimString(claims, "preferred_username")
	if email == "" && prov.UserinfoEndpoint != "" {
		if info, ierr := s.ssoUserinfo(r.Context(), prov.UserinfoEndpoint, tokResp.AccessToken); ierr == nil {
			for k, v := range info {
				if sv, ok := v.(string); ok {
					switch k {
					case "email":
						if email == "" {
							email = sv
						}
					case "name":
						if name == "" {
							name = sv
						}
					case "preferred_username":
						if username == "" {
							username = sv
						}
					}
				}
			}
		}
	}
	email = strings.ToLower(strings.TrimSpace(email))
	if email == "" {
		s.ssoErrorPage(w, http.StatusForbidden, "企业账号未提供邮箱地址，无法匹配本地账号。")
		return
	}
	if !emailAllowed(email, cfg.AllowedDomains) {
		s.ssoErrorPage(w, http.StatusForbidden, "该邮箱域名不在允许范围内。")
		return
	}
	u, err := s.Store.UserByEmail(r.Context(), email)
	if err != nil {
		if !cfg.AutoCreate {
			s.ssoErrorPage(w, http.StatusForbidden, "本地没有与该邮箱匹配的账号，请联系管理员创建账号。")
			return
		}
		u, err = s.ssoCreateUser(r.Context(), email, username, name, cfg.DefaultRole)
		if err != nil {
			s.Logger.Warn("sso auto create user failed", "err", err)
			s.ssoErrorPage(w, http.StatusInternalServerError, "自动创建账号失败，请联系管理员。")
			return
		}
	} else if u != nil && u.Status != "active" {
		s.ssoErrorPage(w, http.StatusForbidden, "该账号已停用。")
		return
	}
	if u == nil {
		s.ssoErrorPage(w, http.StatusForbidden, "无法匹配本地账号。")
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
	s.audit(r.WithContext(context.WithValue(r.Context(), ctxUser, u)), "login_sso", "user", u.ID, "企业 SSO 登录："+email)
	http.Redirect(w, r, "/admin/", http.StatusFound)
}

type ssoTokenResponse struct {
	IDToken     string `json:"id_token"`
	AccessToken string `json:"access_token"`
}

func (s *Server) ssoExchangeCode(ctx context.Context, prov *oidcProvider, cfg ssoSettings, code, redirectURI string) (*ssoTokenResponse, error) {
	form := url.Values{}
	form.Set("grant_type", "authorization_code")
	form.Set("code", code)
	form.Set("redirect_uri", redirectURI)
	form.Set("client_id", cfg.ClientID)
	form.Set("client_secret", cfg.ClientSecret)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, prov.TokenEndpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	resp, err := s.ssoHTTPClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("token endpoint returned %d", resp.StatusCode)
	}
	var out ssoTokenResponse
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, err
	}
	if out.IDToken == "" {
		return nil, errors.New("缺少 id_token")
	}
	return &out, nil
}

func (s *Server) ssoVerifyIDToken(ctx context.Context, prov *oidcProvider, cfg ssoSettings, raw string) (jwt.MapClaims, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, prov.JWKSURI, nil)
	if err != nil {
		return nil, err
	}
	resp, err := s.ssoHTTPClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("jwks returned %d", resp.StatusCode)
	}
	var set struct {
		Keys []oidcJWK `json:"keys"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&set); err != nil {
		return nil, err
	}
	keyfunc := func(t *jwt.Token) (any, error) {
		kid, _ := t.Header["kid"].(string)
		var first any
		for _, k := range set.Keys {
			if k.Use != "" && k.Use != "sig" {
				continue
			}
			pub, kerr := jwkPublicKey(k)
			if kerr != nil {
				continue
			}
			if first == nil {
				first = pub
			}
			if kid == "" || k.Kid == "" || k.Kid == kid {
				if k.Kid == kid || kid == "" {
					return pub, nil
				}
			}
		}
		if first != nil {
			return first, nil
		}
		return nil, errors.New("未找到匹配的签名公钥")
	}
	claims := jwt.MapClaims{}
	parser := jwt.NewParser(
		jwt.WithValidMethods([]string{"RS256", "RS384", "RS512", "ES256", "ES384", "ES512"}),
		jwt.WithLeeway(60*time.Second),
		jwt.WithExpirationRequired(),
		jwt.WithAudience(cfg.ClientID),
	)
	if prov.Issuer != "" {
		parser = jwt.NewParser(
			jwt.WithValidMethods([]string{"RS256", "RS384", "RS512", "ES256", "ES384", "ES512"}),
			jwt.WithLeeway(60*time.Second),
			jwt.WithExpirationRequired(),
			jwt.WithAudience(cfg.ClientID),
			jwt.WithIssuer(prov.Issuer),
		)
	}
	tok, err := parser.ParseWithClaims(raw, claims, keyfunc)
	if err != nil || !tok.Valid {
		if err != nil {
			return nil, err
		}
		return nil, errors.New("id_token 无效")
	}
	return claims, nil
}

func jwkPublicKey(k oidcJWK) (any, error) {
	switch k.Kty {
	case "RSA":
		nb, err := base64.RawURLEncoding.DecodeString(k.N)
		if err != nil {
			return nil, err
		}
		eb, err := base64.RawURLEncoding.DecodeString(k.E)
		if err != nil {
			return nil, err
		}
		e := 0
		for _, b := range eb {
			e = e<<8 | int(b)
		}
		if e == 0 {
			return nil, errors.New("invalid RSA exponent")
		}
		return &rsa.PublicKey{N: new(big.Int).SetBytes(nb), E: e}, nil
	case "EC":
		var curve elliptic.Curve
		switch k.Crv {
		case "P-256":
			curve = elliptic.P256()
		case "P-384":
			curve = elliptic.P384()
		case "P-521":
			curve = elliptic.P521()
		default:
			return nil, errors.New("unsupported EC curve")
		}
		xb, err := base64.RawURLEncoding.DecodeString(k.X)
		if err != nil {
			return nil, err
		}
		yb, err := base64.RawURLEncoding.DecodeString(k.Y)
		if err != nil {
			return nil, err
		}
		return &ecdsa.PublicKey{Curve: curve, X: new(big.Int).SetBytes(xb), Y: new(big.Int).SetBytes(yb)}, nil
	default:
		return nil, errors.New("unsupported JWK key type")
	}
}

func (s *Server) ssoUserinfo(ctx context.Context, endpoint, accessToken string) (map[string]any, error) {
	if accessToken == "" {
		return nil, errors.New("no access token")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("Accept", "application/json")
	resp, err := s.ssoHTTPClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("userinfo returned %d", resp.StatusCode)
	}
	var out map[string]any
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&out); err != nil {
		return nil, err
	}
	return out, nil
}

func claimString(claims jwt.MapClaims, key string) string {
	v, ok := claims[key]
	if !ok {
		return ""
	}
	s, _ := v.(string)
	return strings.TrimSpace(s)
}

func emailAllowed(email string, domains []string) bool {
	if len(domains) == 0 {
		return true
	}
	at := strings.LastIndex(email, "@")
	if at < 0 {
		return false
	}
	d := strings.ToLower(email[at+1:])
	for _, allowed := range domains {
		allowed = strings.TrimPrefix(allowed, "@")
		if d == allowed {
			return true
		}
	}
	return false
}

func (s *Server) ssoCreateUser(ctx context.Context, email, preferredUsername, displayName, role string) (*model.User, error) {
	if role == "" {
		role = model.RoleEditor
	}
	if displayName == "" {
		displayName = preferredUsername
	}
	if displayName == "" {
		displayName = strings.Split(email, "@")[0]
	}
	baseName := preferredUsername
	if baseName == "" {
		baseName = strings.Split(email, "@")[0]
	}
	var clean strings.Builder
	for _, r := range strings.ToLower(baseName) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '.' || r == '_' || r == '-' {
			clean.WriteRune(r)
		}
	}
	username := clean.String()
	if len(username) < 2 {
		username = "sso-user"
	}
	candidate := username
	for i := 0; i < 20; i++ {
		if existing, err := s.Store.UserByUsername(ctx, candidate); err != nil || existing == nil {
			break
		}
		candidate = fmt.Sprintf("%s-%s", username, randomSSOToken(2))
	}
	pass, err := auth.HashPassword(randomSSOToken(24))
	if err != nil {
		return nil, err
	}
	u := &model.User{
		Username: candidate, Email: email, PasswordHash: pass,
		DisplayName: displayName, Role: role, Status: "active",
	}
	if err := s.Store.CreateUser(ctx, u); err != nil {
		return nil, err
	}
	return u, nil
}
