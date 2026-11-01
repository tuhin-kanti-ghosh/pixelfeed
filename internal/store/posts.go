package store

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
)

const postSelect = `SELECT
	p.id, p.user_id, p.caption, p.alt_text, p.image_path, p.thumb_path, p.created_at,
	u.id, u.username::text, u.email::text, u.password_hash, u.display_name, u.bio,
	COALESCE(u.avatar_path, ''), u.created_at,
	(SELECT count(*) FROM likes l WHERE l.post_id = p.id)::int,
	(SELECT count(*) FROM comments c WHERE c.post_id = p.id)::int,
	EXISTS (SELECT 1 FROM likes l WHERE l.post_id = p.id AND l.user_id = $1)
	FROM posts p
	JOIN users u ON u.id = p.user_id`

type rowScanner interface {
	Scan(dest ...any) error
}

func scanPost(row rowScanner) (Post, error) {
	var p Post
	err := row.Scan(
		&p.ID, &p.UserID, &p.Caption, &p.AltText, &p.ImagePath, &p.ThumbPath, &p.CreatedAt,
		&p.Author.ID, &p.Author.Username, &p.Author.Email, &p.Author.PasswordHash,
		&p.Author.DisplayName, &p.Author.Bio, &p.Author.AvatarPath, &p.Author.CreatedAt,
		&p.LikeCount, &p.CommentCount, &p.LikedByMe,
	)
	return p, mapError(err)
}

func scanPosts(rows pgx.Rows) ([]Post, error) {
	defer rows.Close()
	var posts []Post
	for rows.Next() {
		p, err := scanPost(rows)
		if err != nil {
			return nil, err
		}
		posts = append(posts, p)
	}
	return posts, rows.Err()
}

func appendLimit(query string, args []any, limit int) (string, []any) {
	if limit <= 0 {
		limit = 20
	}
	if limit > 100 {
		limit = 100
	}
	return query + fmt.Sprintf(" LIMIT $%d", len(args)+1), append(args, limit)
}

func appendCursor(query string, args []any, cursor Cursor) (string, []any) {
	if cursor.ID == 0 {
		return query, args
	}
	n := len(args) + 1
	query += fmt.Sprintf(" AND (p.created_at, p.id) < ($%d, $%d)", n, n+1)
	return query, append(args, cursor.CreatedAt, cursor.ID)
}

func (s *Store) CreatePost(ctx context.Context, userID int64, caption, altText, imagePath, thumbPath string) (int64, error) {
	var id int64
	err := s.pool.QueryRow(ctx,
		`INSERT INTO posts (user_id, caption, alt_text, image_path, thumb_path)
		 VALUES ($1, $2, $3, $4, $5)
		 RETURNING id`,
		userID, caption, altText, imagePath, thumbPath,
	).Scan(&id)
	return id, mapError(err)
}

func (s *Store) PostByID(ctx context.Context, postID, viewerID int64) (Post, error) {
	return scanPost(s.pool.QueryRow(ctx, postSelect+` WHERE p.id = $2`, viewerID, postID))
}

func (s *Store) DeletePost(ctx context.Context, postID, userID int64) (string, string, error) {
	var imagePath, thumbPath string
	err := s.pool.QueryRow(ctx,
		`DELETE FROM posts WHERE id = $1 AND user_id = $2
		 RETURNING image_path, thumb_path`,
		postID, userID,
	).Scan(&imagePath, &thumbPath)
	return imagePath, thumbPath, mapError(err)
}

func (s *Store) Feed(ctx context.Context, viewerID int64, cursor Cursor, limit int) ([]Post, error) {
	query := postSelect + `
		WHERE (p.user_id = $1 OR EXISTS (
			SELECT 1 FROM follows f
			WHERE f.follower_id = $1 AND f.followee_id = p.user_id
		))`
	args := []any{viewerID}
	query, args = appendCursor(query, args, cursor)
	query += ` ORDER BY p.created_at DESC, p.id DESC`
	query, args = appendLimit(query, args, limit)

	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	return scanPosts(rows)
}

func (s *Store) Explore(ctx context.Context, viewerID int64, cursor Cursor, limit int) ([]Post, error) {
	query := postSelect + ` WHERE TRUE`
	args := []any{viewerID}
	query, args = appendCursor(query, args, cursor)
	query += ` ORDER BY p.created_at DESC, p.id DESC`
	query, args = appendLimit(query, args, limit)

	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	return scanPosts(rows)
}

func (s *Store) CountUserPosts(ctx context.Context, userID int64) (int, error) {
	var count int
	err := s.pool.QueryRow(ctx, `SELECT count(*)::int FROM posts WHERE user_id = $1`, userID).Scan(&count)
	return count, err
}

func (s *Store) UserPosts(ctx context.Context, username string, viewerID int64, cursor Cursor, limit int) ([]Post, error) {
	query := postSelect + ` WHERE u.username = $2`
	args := []any{viewerID, username}
	query, args = appendCursor(query, args, cursor)
	query += ` ORDER BY p.created_at DESC, p.id DESC`
	query, args = appendLimit(query, args, limit)

	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	return scanPosts(rows)
}
