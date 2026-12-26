package server

import (
	"context"
	"fmt"
	"net"
	"net/url"
	"strings"
)

// ErrOutboundBlocked is returned when an outbound request targets a private
// address and the site has not opted in to private egress.
var ErrOutboundBlocked = fmt.Errorf("目标地址位于内网或回环地址，已在「设置 → 安全」中默认禁止")

// privateIP reports whether ip is loopback, link-local, private, ULA,
// unspecified or multicast — the ranges most often abused for SSRF.
func privateIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsMulticast() || ip.IsUnspecified() || ip.IsPrivate() {
		return true
	}
	if v4 := ip.To4(); v4 != nil && v4[0] == 169 && v4[1] == 254 {
		return true
	}
	return false
}

// allowPrivateEgress reports whether the site explicitly allows outbound
// requests to private/loopback addresses (webhooks to LAN, local MinIO, ...).
func (s *Server) allowPrivateEgress(ctx context.Context) bool {
	return s.Store.Settings(ctx)["security.allow_private_outbound"] == "1"
}

// checkOutbound validates a user-supplied URL before the server issues a
// request to it. It resolves every A/AAAA record and blocks the request if any
// of them points at a private address.
func (s *Server) checkOutbound(ctx context.Context, raw string) error {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return fmt.Errorf("地址为空")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("地址格式无效")
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return fmt.Errorf("只支持 http/https 地址")
	}
	host := u.Hostname()
	if host == "" {
		return fmt.Errorf("地址缺少主机名")
	}
	if strings.EqualFold(host, "localhost") || strings.HasSuffix(strings.ToLower(host), ".localhost") {
		if s.allowPrivateEgress(ctx) {
			return nil
		}
		return ErrOutboundBlocked
	}
	ips, err := net.DefaultResolver.LookupIP(ctx, "ip", host)
	if err != nil {
		return fmt.Errorf("域名解析失败：%v", err)
	}
	if len(ips) == 0 {
		return fmt.Errorf("域名没有可用地址")
	}
	if s.allowPrivateEgress(ctx) {
		return nil
	}
	for _, ip := range ips {
		if privateIP(ip) {
			return ErrOutboundBlocked
		}
	}
	return nil
}

// validateOutboundSettings rejects storage endpoints / market sources that
// resolve to private addresses unless the request explicitly enables private
// egress in the same save.
func (s *Server) validateOutboundSettings(ctx context.Context, clean map[string]string) error {
	if clean["security.allow_private_outbound"] == "1" {
		return nil
	}
	if clean["storage.driver"] == "s3" {
		if ep := strings.TrimSpace(clean["storage.endpoint"]); ep != "" {
			if err := s.checkOutbound(ctx, ep); err != nil {
				return fmt.Errorf("存储 Endpoint 不可用：%v", err)
			}
		}
	}
	if src := strings.TrimSpace(clean["market.theme_index"]); src != "" && strings.HasPrefix(src, "http") {
		if err := s.checkOutbound(ctx, src); err != nil {
			return fmt.Errorf("主题市场地址不可用：%v", err)
		}
	}
	return nil
}
