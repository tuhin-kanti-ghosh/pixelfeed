package store

import (
	"context"
	"time"
)

func (s *Store) CreateSession(ctx context.Context, userID int64, tokenHash []byte, expiresAt time.Time, userAgent, ip string) (Session, error) {
	var sess Session
	err := s.pool.QueryRow(ctx,
		`INSERT INTO sessions (user_id, token_hash, expires_at, user_agent, ip)
		 VALUES ($1, $2, $3, $4, NULLIF($5, '')::inet)
		 RETURNING id, user_id, token_hash, expires_at`,
		userID, tokenHash, expiresAt, userAgent, ip,
	).Scan(&sess.ID, &sess.UserID, &sess.TokenHash, &sess.ExpiresAt)
	return sess, mapError(err)
}

func (s *Store) SessionByTokenHash(ctx context.Context, tokenHash []byte) (Session, User, error) {
	var sess Session
	var u User
	err := s.pool.QueryRow(ctx,
		`SELECT s.id, s.user_id, s.token_hash, s.expires_at,
		        u.id, u.username::text, u.email::text, u.password_hash,
		        u.display_name, u.bio, COALESCE(u.avatar_path, ''), u.created_at
		 FROM sessions s
		 JOIN users u ON u.id = s.user_id
		 WHERE s.token_hash = $1 AND s.expires_at > now()`,
		tokenHash,
	).Scan(
		&sess.ID, &sess.UserID, &sess.TokenHash, &sess.ExpiresAt,
		&u.ID, &u.Username, &u.Email, &u.PasswordHash,
		&u.DisplayName, &u.Bio, &u.AvatarPath, &u.CreatedAt,
	)
	if err != nil {
		return Session{}, User{}, mapError(err)
	}
	return sess, u, nil
}

func (s *Store) DeleteSession(ctx context.Context, sessionID int64) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM sessions WHERE id = $1`, sessionID)
	return mapError(err)
}

func (s *Store) DeleteExpiredSessions(ctx context.Context) (int64, error) {
	tag, err := s.pool.Exec(ctx, `DELETE FROM sessions WHERE expires_at <= now()`)
	if err != nil {
		return 0, mapError(err)
	}
	return tag.RowsAffected(), nil
}
