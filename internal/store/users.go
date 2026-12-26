package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"kernpad/internal/model"
)

func (s *Store) CountUsers(ctx context.Context) (int, error) {
	var n int
	err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM kp_users`).Scan(&n)
	return n, err
}

func (s *Store) CreateUser(ctx context.Context, u *model.User) error {
	if u.ID == "" {
		u.ID = newID()
	}
	now := time.Now().UTC()
	if u.CreatedAt.IsZero() {
		u.CreatedAt = now
	}
	u.UpdatedAt = now
	_, err := s.DB.ExecContext(ctx, `INSERT INTO kp_users(id,username,email,password_hash,display_name,role,status,avatar_media_id,totp_secret,bio,created_at,updated_at,last_login_at)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		u.ID, u.Username, u.Email, u.PasswordHash, u.DisplayName, u.Role, u.Status,
		nullStr(u.AvatarID), "", u.Bio,
		FormatTime(u.CreatedAt), FormatTime(u.UpdatedAt), nil)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return ErrConflict
		}
		return err
	}
	return nil
}

func scanUser(row interface{ Scan(...any) error }) (*model.User, error) {
	var u model.User
	var created, updated string
	var avatar sql.NullString
	var lastLogin sql.NullString
	if err := row.Scan(&u.ID, &u.Username, &u.Email, &u.PasswordHash, &u.DisplayName, &u.Role, &u.Status,
		&avatar, &u.Bio, &created, &updated, &lastLogin); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	u.AvatarID = avatar.String
	u.CreatedAt = ParseTime(created)
	u.UpdatedAt = ParseTime(updated)
	u.LastLoginAt = ParseTimePtr(lastLogin)
	return &u, nil
}

const userCols = `id,username,email,password_hash,display_name,role,status,avatar_media_id,bio,created_at,updated_at,last_login_at`

// userColsU is userCols qualified for joins.
const userColsU = `u.id,u.username,u.email,u.password_hash,u.display_name,u.role,u.status,u.avatar_media_id,u.bio,u.created_at,u.updated_at,u.last_login_at`

func (s *Store) UserByID(ctx context.Context, id string) (*model.User, error) {
	return scanUser(s.DB.QueryRowContext(ctx, `SELECT `+userCols+` FROM kp_users WHERE id=?`, id))
}

func (s *Store) UserByUsername(ctx context.Context, username string) (*model.User, error) {
	return scanUser(s.DB.QueryRowContext(ctx, `SELECT `+userCols+` FROM kp_users WHERE `+s.DB.D.EqualFoldCol("username")+``, username))
}

func (s *Store) UserByEmail(ctx context.Context, email string) (*model.User, error) {
	return scanUser(s.DB.QueryRowContext(ctx, `SELECT `+userCols+` FROM kp_users WHERE `+s.DB.D.EqualFoldCol("email")+``, email))
}

func (s *Store) ListUsers(ctx context.Context, q string, limit int) ([]model.User, error) {
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	args := []any{}
	where := ""
	if q != "" {
		where = ` WHERE username LIKE ? OR email LIKE ? OR display_name LIKE ?`
		v := "%" + q + "%"
		args = append(args, v, v, v)
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT `+userCols+` FROM kp_users`+where+` ORDER BY created_at ASC LIMIT ?`, append(args, limit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.User
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *u)
	}
	return out, rows.Err()
}

func (s *Store) UpdateUser(ctx context.Context, u *model.User) error {
	u.UpdatedAt = time.Now().UTC()
	res, err := s.DB.ExecContext(ctx, `UPDATE kp_users SET email=?,display_name=?,role=?,status=?,avatar_media_id=?,bio=?,updated_at=? WHERE id=?`,
		u.Email, u.DisplayName, u.Role, u.Status, nullStr(u.AvatarID), u.Bio, FormatTime(u.UpdatedAt), u.ID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) UpdatePassword(ctx context.Context, id, hash string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE kp_users SET password_hash=?, updated_at=? WHERE id=?`, hash, Now(), id)
	return err
}

func (s *Store) TouchLogin(ctx context.Context, id string) {
	_, _ = s.DB.ExecContext(ctx, `UPDATE kp_users SET last_login_at=? WHERE id=?`, Now(), id)
}

func (s *Store) CountSuperAdmins(ctx context.Context) (int, error) {
	var n int
	err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM kp_users WHERE role='super_admin' AND status='active'`).Scan(&n)
	return n, err
}

func (s *Store) DeleteUser(ctx context.Context, id string) error {
	u, err := s.UserByID(ctx, id)
	if err != nil {
		return err
	}
	if u.Role == model.RoleSuperAdmin {
		n, err := s.CountSuperAdmins(ctx)
		if err != nil {
			return err
		}
		if n <= 1 {
			return ErrForbidden
		}
	}
	_, err = s.DB.ExecContext(ctx, `DELETE FROM kp_users WHERE id=?`, id)
	return err
}
