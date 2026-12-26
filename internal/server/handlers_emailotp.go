package server

import (
	"context"
	"crypto/rand"
	"fmt"
	"math/big"
	"strings"
	"time"

	"kernpad/internal/mailer"
	"kernpad/internal/model"
	"kernpad/internal/store"
)

// loginCodeTTL is how long an emailed one-time code stays valid.
const loginCodeTTL = 10 * time.Minute

func randomLoginCode() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(1000000))
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%06d", n.Int64()), nil
}

func (s *Server) emailOTPEnabled(ctx context.Context, u *model.User) bool {
	if u.Email == "" {
		return false
	}
	return s.Store.Settings(ctx)["security.email_otp"] == "1"
}

func maskEmail(email string) string {
	at := strings.LastIndex(email, "@")
	if at <= 1 {
		return "***"
	}
	return email[:1] + "***" + email[at:]
}

func (s *Server) sendLoginCode(ctx context.Context, u *model.User, code string) error {
	cfg := mailer.FromSettings(s.Store.Settings(ctx))
	if !cfg.Enabled {
		return fmt.Errorf("SMTP 未配置")
	}
	subject := "Kernpad 登录验证码"
	body := fmt.Sprintf("你的 Kernpad 登录验证码是 %s，10 分钟内有效。\n\n如果不是你本人操作，请忽略本邮件并尽快修改密码。", code)
	return s.sendMail(ctx, u.Email, mailer.Message{Subject: subject, Text: body})
}

// verifyEmailCode checks the code against a challenge and burns it on success.
func (s *Server) verifyEmailCode(ctx context.Context, challenge, code string) bool {
	ok, err := s.Store.ConsumeEmailOTP(ctx, challenge, store.HashToken(code))
	return err == nil && ok
}
