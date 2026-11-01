package store

import (
	"context"
	"strings"
)

const commentSelect = `SELECT
	c.id, c.post_id, c.user_id, c.body, c.created_at,
	u.id, u.username::text, u.email::text, u.password_hash, u.display_name, u.bio,
	COALESCE(u.avatar_path, ''), u.created_at
	FROM comments c
	JOIN users u ON u.id = c.user_id`

func scanComment(row rowScanner) (Comment, error) {
	var c Comment
	err := row.Scan(
		&c.ID, &c.PostID, &c.UserID, &c.Body, &c.CreatedAt,
		&c.Author.ID, &c.Author.Username, &c.Author.Email, &c.Author.PasswordHash,
		&c.Author.DisplayName, &c.Author.Bio, &c.Author.AvatarPath, &c.Author.CreatedAt,
	)
	return c, mapError(err)
}

func (s *Store) ToggleLike(ctx context.Context, userID, postID int64) (bool, int, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return false, 0, err
	}
	defer tx.Rollback(ctx)

	var postExists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM posts WHERE id = $1)`, postID).Scan(&postExists); err != nil {
		return false, 0, err
	}
	if !postExists {
		return false, 0, ErrNotFound
	}

	var liked bool
	if err := tx.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM likes WHERE user_id = $1 AND post_id = $2)`,
		userID, postID,
	).Scan(&liked); err != nil {
		return false, 0, err
	}

	if liked {
		_, err = tx.Exec(ctx, `DELETE FROM likes WHERE user_id = $1 AND post_id = $2`, userID, postID)
	} else {
		_, err = tx.Exec(ctx,
			`INSERT INTO likes (user_id, post_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`,
			userID, postID,
		)
	}
	if err != nil {
		return false, 0, mapError(err)
	}

	var count int
	if err := tx.QueryRow(ctx, `SELECT count(*)::int FROM likes WHERE post_id = $1`, postID).Scan(&count); err != nil {
		return false, 0, err
	}
	if err := tx.Commit(ctx); err != nil {
		return false, 0, err
	}
	return !liked, count, nil
}

func (s *Store) AddComment(ctx context.Context, postID, userID int64, body string) (Comment, error) {
	var id int64
	err := s.pool.QueryRow(ctx,
		`INSERT INTO comments (post_id, user_id, body) VALUES ($1, $2, $3) RETURNING id`,
		postID, userID, body,
	).Scan(&id)
	if err != nil {
		return Comment{}, mapError(err)
	}
	return scanComment(s.pool.QueryRow(ctx, commentSelect+` WHERE c.id = $1`, id))
}

func (s *Store) Comments(ctx context.Context, postID int64, limit int) ([]Comment, error) {
	if limit <= 0 {
		limit = 100
	}
	if limit > 100 {
		limit = 100
	}
	rows, err := s.pool.Query(ctx, `SELECT
		c.id, c.post_id, c.user_id, c.body, c.created_at,
		u.id, u.username::text, u.email::text, u.password_hash, u.display_name, u.bio,
		COALESCE(u.avatar_path, ''), u.created_at
		FROM (
			SELECT id, post_id, user_id, body, created_at
			FROM comments
			WHERE post_id = $1
			ORDER BY created_at DESC, id DESC
			LIMIT $2
		) c
		JOIN users u ON u.id = c.user_id
		ORDER BY c.created_at ASC, c.id ASC`, postID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var comments []Comment
	for rows.Next() {
		c, err := scanComment(rows)
		if err != nil {
			return nil, err
		}
		comments = append(comments, c)
	}
	return comments, rows.Err()
}

func (s *Store) ToggleFollow(ctx context.Context, followerID, followeeID int64) (bool, error) {
	if followerID == followeeID {
		return false, ErrInvalid
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx)

	var followerExists, followeeExists bool
	if err := tx.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM users WHERE id = $1),
		        EXISTS (SELECT 1 FROM users WHERE id = $2)`,
		followerID, followeeID,
	).Scan(&followerExists, &followeeExists); err != nil {
		return false, err
	}
	if !followerExists || !followeeExists {
		return false, ErrNotFound
	}

	var following bool
	if err := tx.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM follows WHERE follower_id = $1 AND followee_id = $2)`,
		followerID, followeeID,
	).Scan(&following); err != nil {
		return false, err
	}

	if following {
		_, err = tx.Exec(ctx, `DELETE FROM follows WHERE follower_id = $1 AND followee_id = $2`, followerID, followeeID)
	} else {
		_, err = tx.Exec(ctx,
			`INSERT INTO follows (follower_id, followee_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`,
			followerID, followeeID,
		)
	}
	if err != nil {
		return false, mapError(err)
	}
	if err := tx.Commit(ctx); err != nil {
		return false, err
	}
	return !following, nil
}

func (s *Store) FollowCounts(ctx context.Context, userID int64) (int, int, error) {
	var followers, following int
	err := s.pool.QueryRow(ctx,
		`SELECT (SELECT count(*)::int FROM follows WHERE followee_id = $1),
		        (SELECT count(*)::int FROM follows WHERE follower_id = $1)`,
		userID,
	).Scan(&followers, &following)
	return followers, following, err
}

func (s *Store) IsFollowing(ctx context.Context, followerID, followeeID int64) (bool, error) {
	if followerID == 0 || followerID == followeeID {
		return false, nil
	}
	var following bool
	err := s.pool.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM follows WHERE follower_id = $1 AND followee_id = $2)`,
		followerID, followeeID,
	).Scan(&following)
	return following, err
}

func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

func (s *Store) SearchUsers(ctx context.Context, q string, limit int) ([]User, error) {
	q = strings.TrimSpace(q)
	if q == "" {
		return nil, nil
	}
	if limit <= 0 {
		limit = 20
	}
	if limit > 50 {
		limit = 50
	}
	pattern := "%" + escapeLike(q) + "%"
	rows, err := s.pool.Query(ctx,
		`SELECT `+userColumns+`
		 FROM users
		 WHERE username ILIKE $1 ESCAPE '\' OR display_name ILIKE $1 ESCAPE '\'
		 ORDER BY username
		 LIMIT $2`,
		pattern, limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var users []User
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		users = append(users, u)
	}
	return users, rows.Err()
}
