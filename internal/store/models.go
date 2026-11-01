package store

import "time"

type User struct {
	ID           int64
	Username     string
	Email        string
	PasswordHash string
	DisplayName  string
	Bio          string
	AvatarPath   string
	CreatedAt    time.Time
}

type Session struct {
	ID        int64
	UserID    int64
	TokenHash []byte
	ExpiresAt time.Time
}

type Post struct {
	ID           int64
	UserID       int64
	Caption      string
	AltText      string
	ImagePath    string
	ThumbPath    string
	CreatedAt    time.Time
	Author       User
	LikeCount    int
	CommentCount int
	LikedByMe    bool
}

type Comment struct {
	ID        int64
	PostID    int64
	UserID    int64
	Body      string
	CreatedAt time.Time
	Author    User
}
