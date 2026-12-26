package server

import (
	"context"
	"net"
	"strings"
	"time"

	"kernpad/internal/mailer"
	"kernpad/internal/media"
	"kernpad/internal/storage"
)

// dependencyCheck is one row in the admin dependency self-check panel. It never
// exposes secrets and clearly separates required built-ins from optional
// integrations, so an operator can see what is unavailable and why.
type dependencyCheck struct {
	Key        string `json:"key"`
	Name       string `json:"name"`
	Status     string `json:"status"` // ok | configured | unavailable | not_configured
	Detail     string `json:"detail"`
	Impact     string `json:"impact"`
	Setup      string `json:"setup"`
	Required   bool   `json:"required"`
	Configured bool   `json:"configured"`
}

func (s *Server) dependencyChecks(ctx context.Context) []dependencyCheck {
	st := s.Store.Settings(ctx)
	out := make([]dependencyCheck, 0, 10)
	add := func(d dependencyCheck) { out = append(out, d) }

	// Database: always required.
	dbOK := s.DB != nil && s.DB.PingContext(ctx) == nil
	driver := "SQLite"
	if s.DB != nil && !s.DB.IsSQLite() {
		driver = strings.ToUpper(s.Cfg.DBDriver)
	}
	add(dependencyCheck{Key: "database", Name: "数据库", Required: true, Configured: true,
		Status: boolStatus(dbOK, "ok", "unavailable"),
		Detail: choose(dbOK, "已连接 "+driver, "连接失败"),
		Impact: "必需组件；不可用时站点无法读写数据。", Setup: "检查配置中的数据库连接与文件权限。"})

	// Object storage: local by default, S3 optional.
	sc := storage.FromSettings(st)
	switch {
	case sc.Enabled() && sc.Ready():
		add(dependencyCheck{Key: "storage", Name: "对象存储", Configured: true, Status: "configured",
			Detail: "S3 兼容存储已配置", Impact: "媒体上传可直传对象存储。", Setup: "如上传失败，请检查 Bucket、CORS 与公网域名。"})
	case sc.Enabled():
		add(dependencyCheck{Key: "storage", Name: "对象存储", Configured: true, Status: "unavailable",
			Detail: "已选择 S3，但 Endpoint / Bucket / 密钥 / 公开地址不完整", Impact: "直传不可用，媒体可能无法保存。", Setup: "补全设置 → 存储配置，或切回本地存储。"})
	default:
		add(dependencyCheck{Key: "storage", Name: "对象存储", Configured: false, Status: "ok",
			Detail: "使用内置本地存储", Impact: "无需外部服务，媒体写入本地磁盘。", Setup: "可选：设置 → 存储中改为 S3。"})
	}

	// Mail.
	mc := mailer.FromSettings(st)
	switch {
	case mc.Ready():
		add(dependencyCheck{Key: "smtp", Name: "邮件 SMTP", Configured: true, Status: "configured",
			Detail: "SMTP 已配置（" + mc.Host + "）", Impact: "验证码、通知与订阅邮件可发送。", Setup: "可在设置 → 邮件中发送测试邮件验证连通性。"})
	case mc.Enabled:
		add(dependencyCheck{Key: "smtp", Name: "邮件 SMTP", Configured: true, Status: "unavailable",
			Detail: "邮件已开启，但缺少服务器或发件人", Impact: "外发邮件会失败；站内功能不受影响。", Setup: "补全 mail.host 与 mail.from。"})
	default:
		add(dependencyCheck{Key: "smtp", Name: "邮件 SMTP", Configured: false, Status: "not_configured",
			Detail: "未配置（可选）", Impact: "验证码、通知邮件不可用；站内功能正常。", Setup: "设置 → 邮件中填写 SMTP。"})
	}

	// Search.
	if strings.TrimSpace(st["search.meili_host"]) != "" {
		add(dependencyCheck{Key: "search", Name: "搜索 Meilisearch", Configured: true, Status: "configured",
			Detail: "已配置外部 Meilisearch", Impact: "外部全文搜索可用；失败时可回退内置搜索。", Setup: "如搜索异常，检查 Meili 地址与 API Key。"})
	} else {
		add(dependencyCheck{Key: "search", Name: "搜索 Meilisearch", Configured: false, Status: "ok",
			Detail: "使用内置数据库搜索", Impact: "无需外部服务，中英文搜索可用。", Setup: "可选：设置 → 搜索中接入 Meilisearch。"})
	}

	// Redis.
	rc := redisConfigFromSettings(st)
	if redisConfigured(rc) && (st["cache.backend"] == "redis" || st["session.backend"] == "redis") {
		rs := s.redisStatus(ctx)
		connected, _ := rs["connected"].(bool)
		detail := "Redis 已配置并连接"
		if !connected {
			detail = "Redis 已配置但连接失败"
			if e, ok := rs["error"].(string); ok && e != "" {
				detail += "：" + e
			}
		}
		add(dependencyCheck{Key: "redis", Name: "Redis 缓存", Configured: true,
			Status: boolStatus(connected, "configured", "unavailable"), Detail: detail,
			Impact: "不可用时自动回退数据库会话与内存缓存。", Setup: "检查 cache.redis_addr 与密码。"})
	} else {
		add(dependencyCheck{Key: "redis", Name: "Redis 缓存", Configured: false, Status: "ok",
			Detail: "使用内置内存/数据库缓存", Impact: "单实例无需 Redis；多实例建议启用。", Setup: "可选：设置 → 性能/缓存中启用 Redis。"})
	}

	// SSO / OIDC.
	if st["sso.enabled"] == "1" && strings.TrimSpace(st["sso.issuer"]) != "" && strings.TrimSpace(st["sso.client_id"]) != "" {
		add(dependencyCheck{Key: "oidc", Name: "企业单点登录 OIDC", Configured: true, Status: "configured",
			Detail: "OIDC 已配置", Impact: "支持第三方身份登录；不可用时密码登录仍可用。", Setup: "检查 issuer、client_id 与回调地址。"})
	} else {
		add(dependencyCheck{Key: "oidc", Name: "企业单点登录 OIDC", Configured: false, Status: "not_configured",
			Detail: "未配置（可选）", Impact: "仅本地账号登录可用。", Setup: "设置 → 安全/SSO 中配置 OIDC。"})
	}

	// FFmpeg.
	ff := media.FFmpegAvailable()
	add(dependencyCheck{Key: "ffmpeg", Name: "FFmpeg 媒体处理", Configured: ff,
		Status: boolStatus(ff, "ok", "not_configured"), Detail: boolText(ff, "已检测到 ffmpeg", "未安装 ffmpeg"),
		Impact: "不影响上传与发布；视频转码/探测会降级。", Setup: "apt install ffmpeg（可选）。"})

	// ClamAV.
	clam := strings.TrimSpace(st["security.clamav_addr"])
	clamOK := false
	clamDetail := "未配置（可选）"
	if clam != "" {
		conn, err := net.DialTimeout("tcp", clam, 800*time.Millisecond)
		if err == nil {
			_ = conn.Close()
			clamOK = true
			clamDetail = "ClamAV 已配置且端口可达"
		} else {
			clamDetail = "ClamAV 已配置但不可达：" + err.Error()
		}
	}
	add(dependencyCheck{Key: "clamav", Name: "ClamAV 病毒扫描", Configured: clam != "",
		Status: choose3(clam == "", "not_configured", boolStatus(clamOK, "configured", "unavailable")), Detail: clamDetail,
		Impact: "不影响写作发布；上传安全扫描会关闭。", Setup: "设置 → 安全中填写 ClamAV 地址。"})

	// AI.
	aiClient, aiOK := s.aiClient(ctx)
	switch {
	case !aiOK:
		add(dependencyCheck{Key: "ai", Name: "AI 助手", Configured: false, Status: "unavailable",
			Detail: "AI 已被显式关闭", Impact: "编辑器中的 AI 辅助不可用。", Setup: "设置 → AI 中重新开启。"})
	case aiClient.Model == "kernpad-local":
		add(dependencyCheck{Key: "ai", Name: "AI 助手", Configured: true, Status: "ok",
			Detail: "使用内置本地引擎（无需密钥）", Impact: "摘要、SEO、标题、润色、续写可用；封面为本地算法生成。", Setup: "可选：填写外部 OpenAI 兼容模型以提升生成质量。"})
	default:
		add(dependencyCheck{Key: "ai", Name: "AI 助手", Configured: true, Status: "configured",
			Detail: "已配置外部模型（" + aiClient.Model + "）", Impact: "生成质量取决于外部服务与额度；失败时可在设置启用本地兜底。", Setup: "检查 API Key、模型名与网络。"})
	}

	return out
}

func boolStatus(ok bool, yes, no string) string {
	if ok {
		return yes
	}
	return no
}

func choose(ok bool, yes, no string) string {
	if ok {
		return yes
	}
	return no
}

func choose3(cond bool, a, b string) string {
	if cond {
		return a
	}
	return b
}

func boolText(ok bool, yes, no string) string {
	if ok {
		return yes
	}
	return no
}
