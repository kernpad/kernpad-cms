// Package textseg builds the search token stream. Chinese text has no spaces,
// so CJK runs are expanded into dictionary words (forward maximum matching)
// plus overlapping bigrams for substring recall; Latin text is lowercased and
// split on punctuation. The result is stored in kp_search_index.tokens with a
// leading and trailing space so LIKE '% token %' is an exact token match.
package textseg

import (
	"regexp"
	"strings"
	"unicode"
)

// builtinWords is a compact built-in Chinese dictionary used for forward
// maximum matching during tokenisation. It intentionally covers common
// writing/website vocabulary so self-hosted search needs no external segmenter.
var builtinWords = func() map[string]struct{} {
	m := map[string]struct{}{}
	for _, w := range strings.Fields(`中华人民共和国 搜索引擎 关键词 数据库 服务器 对象存储 备份恢复 灾难恢复 内容管理 站点设置
	主题模板 插件 文章 页面 评论 分类 标签 归档 作者 管理员 读者 订阅 邮件 通知 搜索 首页 登录 注册 安全 权限 角色
	修订 版本 发布 草稿 审核 媒体 图片 视频 文件 上传 下载 备份 恢复 加密 密钥 证书 域名 缓存 性能 统计 分析 日志
	监控 告警 任务 队列 重试 补偿 清理 计划任务 定时 增量 全量 快照 恢复点 迁移 升级 更新 主题 模板 样式 静态
	资源 国际化 翻译 语言 多语言 自定义字段 表单 市场 发布者 账单 结算 佣金 报告 举报 评分 安装 卸载 启用 禁用
	配置 系统 网络 客户端 浏览器 移动端 响应式 可访问性 无障碍 测试 验证 部署 容器 数据库迁移 分片上传 断点续传
	对象 存储桶 签名 隐私 条款 合规 数据导出 数据删除 验证码 二次验证 密码 会话 登录设备 接口 文档 人工智能
	写作 助手 摘要 标题 润色 续写 中文 分词 检索 索引 同义词 模糊 精确 链接 外部链接 内部链接 友链 导航 菜单
	小工具 侧边栏 页脚 页眉 封面 时间 日期 地点 活动 报名 作品集 产品 教程 指南 关于 联系 反馈 建议 问题
	修复 优化 重构 兼容 标准 开放 平台 开源 社区 贡献 团队 协作 企业 个人 服务 解决方案 技术支持 使用 开始
	快速 简单 轻量 专注 永久 长期 安全可靠`) {
		m[w] = struct{}{}
	}
	return m
}()

// Len returns the number of built-in dictionary words.
func DictionarySize() int { return len(builtinWords) }

var tagRe = regexp.MustCompile(`(?s)<[^>]*>`)
var spaceRe = regexp.MustCompile(`\s+`)

// markdownSyms replaces Markdown/HTML punctuation with spaces so tokens do not
// carry formatting characters.
var markdownSyms = []string{
	"#", " ", "*", " ", "`", " ", ">", " ",
	"[", " ", "]", " ", "(", " ", ")", " ",
	"!", " ", "|", " ", "_", " ", "-", " ",
}

var symbolReplacer = strings.NewReplacer(markdownSyms...)

// Plain converts Markdown/HTML to a plain text lowercase blob.
func Plain(s string) string {
	s = tagRe.ReplaceAllString(s, " ")
	s = symbolReplacer.Replace(s)
	return strings.ToLower(spaceRe.ReplaceAllString(s, " "))
}

// Tokens returns the token list for the given text using the built-in dictionary.
func Tokens(s string) []string { return TokensWithWords(s, nil) }

// TokensWithWords is like Tokens but also uses caller supplied CJK words
// (for example from the search.cjk_dict setting).
func TokensWithWords(s string, extraWords []string) []string {
	extra := make(map[string]struct{}, len(extraWords))
	for _, w := range extraWords {
		w = strings.TrimSpace(w)
		if len([]rune(w)) >= 2 {
			extra[strings.ToLower(w)] = struct{}{}
		}
	}
	s = Plain(s)
	var out []string
	var ascii strings.Builder
	var cjk []rune
	flushASCII := func() {
		w := ascii.String()
		ascii.Reset()
		if len(w) >= 2 {
			out = append(out, w)
		}
	}
	flushCJK := func() {
		// dictionary words (forward maximum matching)
		for i := 0; i < len(cjk); {
			matched := false
			maxL := len(cjk) - i
			if maxL > 8 {
				maxL = 8
			}
			for l := maxL; l >= 2; l-- {
				w := string(cjk[i : i+l])
				if _, ok := builtinWords[w]; ok {
					out = append(out, w)
					i += l
					matched = true
					break
				}
				if _, ok := extra[w]; ok {
					out = append(out, w)
					i += l
					matched = true
					break
				}
			}
			if !matched {
				i++
			}
		}
		// overlapping bigrams for substring recall
		for i := 0; i < len(cjk); i++ {
			if i+1 < len(cjk) {
				out = append(out, string(cjk[i:i+2]))
			} else if len(cjk) == 1 {
				out = append(out, string(cjk[i]))
			}
		}
		cjk = cjk[:0]
	}
	for _, r := range s {
		switch {
		case unicode.Is(unicode.Han, r) || unicode.Is(unicode.Hiragana, r) || unicode.Is(unicode.Katakana, r) || unicode.Is(unicode.Hangul, r):
			flushASCII()
			cjk = append(cjk, r)
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			flushCJK()
			ascii.WriteRune(r)
		default:
			flushASCII()
			flushCJK()
		}
	}
	flushASCII()
	flushCJK()
	return dedupe(out)
}

// Segment returns non-overlapping dictionary words and single characters for
// the CJK runs of s. Latin words are kept as-is. Useful for highlighting and
// debugging custom dictionaries.
func Segment(s string, extraWords []string) []string {
	extra := make(map[string]struct{}, len(extraWords))
	for _, w := range extraWords {
		if len([]rune(strings.TrimSpace(w))) >= 2 {
			extra[strings.ToLower(strings.TrimSpace(w))] = struct{}{}
		}
	}
	s = Plain(s)
	var out []string
	var ascii strings.Builder
	var cjk []rune
	flushASCII := func() {
		if w := ascii.String(); w != "" {
			out = append(out, w)
		}
		ascii.Reset()
	}
	flushCJK := func() {
		for i := 0; i < len(cjk); {
			matched := false
			maxL := len(cjk) - i
			if maxL > 8 {
				maxL = 8
			}
			for l := maxL; l >= 2; l-- {
				w := string(cjk[i : i+l])
				_, ok1 := builtinWords[w]
				_, ok2 := extra[w]
				if ok1 || ok2 {
					out = append(out, w)
					i += l
					matched = true
					break
				}
			}
			if !matched {
				out = append(out, string(cjk[i]))
				i++
			}
		}
		cjk = cjk[:0]
	}
	for _, r := range s {
		switch {
		case unicode.Is(unicode.Han, r) || unicode.Is(unicode.Hiragana, r) || unicode.Is(unicode.Katakana, r) || unicode.Is(unicode.Hangul, r):
			flushASCII()
			cjk = append(cjk, r)
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			flushCJK()
			ascii.WriteRune(r)
		default:
			flushASCII()
			flushCJK()
		}
	}
	flushASCII()
	flushCJK()
	return out
}

func dedupe(in []string) []string {
	seen := make(map[string]struct{}, len(in))
	out := in[:0]
	for _, v := range in {
		if v == "" {
			continue
		}
		if _, ok := seen[v]; ok {
			continue
		}
		seen[v] = struct{}{}
		out = append(out, v)
	}
	return out
}
