package store

import (
	"context"

	"github.com/jackc/pgx/v5"
)

const userColumns = `id, username::text, email::text, password_hash, display_name, bio, COALESCE(avatar_path, ''), created_at`

func scanUser(row pgx.Row) (User, error) {
	var u User
	err := row.Scan(
		&u.ID, &u.Username, &u.Email, &u.PasswordHash,
		&u.DisplayName, &u.Bio, &u.AvatarPath, &u.CreatedAt,
	)
	return u, mapError(err)
}

func (s *Store) CreateUser(ctx context.Context, username, email, passwordHash, displayName string) (User, error) {
	u, err := scanUser(s.pool.QueryRow(ctx,
		`INSERT INTO users (username, email, password_hash, display_name)
		 VALUES ($1, $2, $3, $4)
		 RETURNING `+userColumns,
		username, email, passwordHash, displayName,
	))
	return u, mapError(err)
}

func (s *Store) UserByID(ctx context.Context, id int64) (User, error) {
	return scanUser(s.pool.QueryRow(ctx,
		`SELECT `+userColumns+` FROM users WHERE id = $1`, id,
	))
}

func (s *Store) UserByUsername(ctx context.Context, username string) (User, error) {
	return scanUser(s.pool.QueryRow(ctx,
		`SELECT `+userColumns+` FROM users WHERE username = $1`, username,
	))
}

func (s *Store) UserByEmail(ctx context.Context, email string) (User, error) {
	return scanUser(s.pool.QueryRow(ctx,
		`SELECT `+userColumns+` FROM users WHERE email = $1`, email,
	))
}

func (s *Store) UpdateProfile(ctx context.Context, userID int64, displayName, bio string) error {
	tag, err := s.pool.Exec(ctx,
		`UPDATE users SET display_name = $2, bio = $3 WHERE id = $1`,
		userID, displayName, bio,
	)
	if err != nil {
		return mapError(err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) SetAvatar(ctx context.Context, userID int64, avatarPath string) (string, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx)

	var oldPath string
	err = tx.QueryRow(ctx,
		`SELECT COALESCE(avatar_path, '') FROM users WHERE id = $1 FOR UPDATE`, userID,
	).Scan(&oldPath)
	if err != nil {
		return "", mapError(err)
	}
	if _, err := tx.Exec(ctx,
		`UPDATE users SET avatar_path = NULLIF($2, '') WHERE id = $1`, userID, avatarPath,
	); err != nil {
		return "", mapError(err)
	}
	if err := tx.Commit(ctx); err != nil {
		return "", err
	}
	return oldPath, nil
}
