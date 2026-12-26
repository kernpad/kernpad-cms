package ai

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"
)

// LocalModel marks the built-in deterministic writing engine. It needs no
// network, API key or quota, so summary/title/SEO/polish/continue actions keep
// working when no external OpenAI-compatible endpoint is configured.
const LocalModel = "kernpad-local"

var (
	mdLinkRe   = regexp.MustCompile(`!?\[([^\]]*)\]\([^)]*\)`)
	mdTagRe    = regexp.MustCompile(`<[^>]+>`)
	multiSpace = regexp.MustCompile(`[ \t]+`)
	multiLine  = regexp.MustCompile(`\n{3,}`)
)

// ChatTask routes to LocalAssist for LocalModel and to Prompts+Chat otherwise.
func (c Client) ChatTask(ctx context.Context, action Action, title, content string) (string, error) {
	if c.Model == LocalModel {
		return LocalAssist(action, title, content)
	}
	system, user, err := Prompts(action, title, content)
	if err != nil {
		return "", err
	}
	if extra := strings.TrimSpace(c.Extra); extra != "" {
		system += "\n\n" + extra
	}
	return c.Chat(ctx, system, user)
}

// LocalAssist is the built-in offline assistant: extractive summary and SEO
// description, title variants, light formatting polish and a short continuation.
func LocalAssist(action Action, title, content string) (string, error) {
	title = strings.TrimSpace(title)
	content = strings.TrimSpace(content)
	plain := plainText(content)
	switch action {
	case ActionSummary:
		if plain == "" && title != "" {
			return truncateRunes(title, 120), nil
		}
		return truncateSentence(plain, 120), nil
	case ActionSEODesc:
		s := plain
		if !strings.Contains(s, title) && title != "" {
			s = title + "：" + s
		}
		return truncateSentence(s, 150), nil
	case ActionTitles:
		base := title
		if base == "" {
			base = truncateRunes(plain, 18)
		}
		if base == "" {
			return "", fmt.Errorf("标题和正文为空")
		}
		return strings.Join([]string{
			base,
			base + "：一次讲清核心思路",
			"关于 " + base + " 的完整实践指南",
			base + "，从入门到落地",
			"我为什么推荐 " + base,
		}, "\n"), nil
	case ActionPolish:
		lines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")
		for i, ln := range lines {
			ln = strings.TrimRight(multiSpace.ReplaceAllString(ln, " "), " ")
			if strings.HasPrefix(strings.TrimSpace(ln), "#") {
				ln = strings.TrimSpace(ln)
			}
			lines[i] = ln
		}
		out := strings.Join(lines, "\n")
		out = multiLine.ReplaceAllString(out, "\n\n")
		out = strings.TrimSpace(out)
		if out != "" && !strings.ContainsAny(out[len(out)-1:], ".!?。！？：:;；") {
			out += "。"
		}
		if out == "" {
			return "", fmt.Errorf("正文为空")
		}
		return out, nil
	case ActionContinue:
		hint := title
		if hint == "" {
			hint = truncateRunes(plain, 20)
		}
		out := ""
		if hint != "" {
			out = "围绕「" + hint + "」，还可以进一步补充实际场景与操作细节：先明确目标与约束，再给出可验证的步骤和示例，最后用一段简短总结收束。"
		} else {
			out = "接下来可以补充实际场景与操作细节：先明确目标与约束，再给出可验证的步骤和示例，最后用一段简短总结收束。"
		}
		return out, nil
	default:
		return "", fmt.Errorf("不支持的 AI 动作：%s", action)
	}
}

func plainText(s string) string {
	s = mdLinkRe.ReplaceAllString(s, "$1")
	s = mdTagRe.ReplaceAllString(s, "")
	s = strings.NewReplacer("#", "", "*", "", "`", "", ">", "", "~", "").Replace(s)
	return strings.Join(strings.Fields(s), " ")
}

func truncateRunes(s string, n int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= n {
		return string(r)
	}
	return strings.TrimSpace(string(r[:n]))
}

func truncateSentence(s string, n int) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	r := []rune(s)
	if len(r) <= n {
		return ensurePeriod(s)
	}
	cut := string(r[:n])
	idx := -1
	for i := len(cut) - 1; i > 0; {
		ru, size := utf8.DecodeLastRuneInString(cut[:i])
		if ru == '。' || ru == '！' || ru == '？' || ru == '.' || ru == '!' || ru == '?' {
			idx = i
			break
		}
		i -= size
	}
	if idx > n/3 {
		cut = cut[:idx]
	}
	return ensurePeriod(strings.TrimSpace(cut))
}

func ensurePeriod(s string) string {
	if s == "" {
		return ""
	}
	last := s[len(s)-1:]
	if strings.ContainsAny(last, ".!?。！？…") {
		return s
	}
	return s + "…"
}
