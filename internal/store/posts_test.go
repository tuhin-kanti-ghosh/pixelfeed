package store_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"pixelfeed/internal/store"
	"pixelfeed/internal/testutil"
)

func createTestPost(t *testing.T, s *store.Store, userID int64, caption string) int64 {
	t.Helper()
	id, err := s.CreatePost(context.Background(), userID, caption, "",
		fmt.Sprintf("posts/%s_display.jpg", caption),
		fmt.Sprintf("posts/%s_thumb.jpg", caption),
	)
	if err != nil {
		t.Fatalf("create post: %v", err)
	}
	return id
}

func TestCreateAndGetPost(t *testing.T) {
	s := testutil.DB(t)
	ctx := context.Background()
	alice := createTestUser(t, s, "alice", "alice@example.com")
	bob := createTestUser(t, s, "bob", "bob@example.com")

	id := createTestPost(t, s, alice.ID, "hello")
	post, err := s.PostByID(ctx, id, 0)
	if err != nil {
		t.Fatal(err)
	}
	if post.ID != id || post.UserID != alice.ID || post.Caption != "hello" {
		t.Fatalf("post = %+v", post)
	}
	if post.Author.ID != alice.ID || post.Author.Username != "alice" {
		t.Fatalf("author = %+v", post.Author)
	}
	if post.LikeCount != 0 || post.CommentCount != 0 || post.LikedByMe {
		t.Fatalf("counts = %+v", post)
	}
	if post.ImagePath == "" || post.ThumbPath == "" || post.CreatedAt.IsZero() {
		t.Fatalf("missing fields: %+v", post)
	}

	liked, count, err := s.ToggleLike(ctx, bob.ID, id)
	if err != nil {
		t.Fatal(err)
	}
	if !liked || count != 1 {
		t.Fatalf("like = %v count = %d", liked, count)
	}
	post, err = s.PostByID(ctx, id, bob.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !post.LikedByMe || post.LikeCount != 1 {
		t.Fatalf("viewer post = %+v", post)
	}
	post, err = s.PostByID(ctx, id, 0)
	if err != nil {
		t.Fatal(err)
	}
	if post.LikedByMe {
		t.Fatal("anonymous viewer marked as liking")
	}

	if _, err := s.PostByID(ctx, 99999, 0); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("unknown post error = %v", err)
	}
}

func TestFeedVisibility(t *testing.T) {
	s := testutil.DB(t)
	ctx := context.Background()
	alice := createTestUser(t, s, "alice", "alice@example.com")
	bob := createTestUser(t, s, "bob", "bob@example.com")
	carol := createTestUser(t, s, "carol", "carol@example.com")

	createTestPost(t, s, alice.ID, "a1")
	createTestPost(t, s, bob.ID, "b1")
	createTestPost(t, s, carol.ID, "c1")
	createTestPost(t, s, bob.ID, "b2")

	if _, err := s.ToggleFollow(ctx, alice.ID, bob.ID); err != nil {
		t.Fatal(err)
	}

	feed, err := s.Feed(ctx, alice.ID, store.Cursor{}, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(feed) != 3 {
		t.Fatalf("feed length = %d", len(feed))
	}
	got := []string{feed[0].Caption, feed[1].Caption, feed[2].Caption}
	want := []string{"b2", "b1", "a1"}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("feed order = %v, want %v", got, want)
		}
	}

	page, err := s.Feed(ctx, alice.ID, store.Cursor{}, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(page) != 2 || page[0].Caption != "b2" || page[1].Caption != "b1" {
		t.Fatalf("first page = %+v", page)
	}
	next, err := s.Feed(ctx, alice.ID, store.Cursor{CreatedAt: page[1].CreatedAt, ID: page[1].ID}, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(next) != 1 || next[0].Caption != "a1" {
		t.Fatalf("second page = %+v", next)
	}

	carolFeed, err := s.Feed(ctx, carol.ID, store.Cursor{}, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(carolFeed) != 1 || carolFeed[0].Caption != "c1" {
		t.Fatalf("carol feed = %+v", carolFeed)
	}
}

func TestExplore(t *testing.T) {
	s := testutil.DB(t)
	ctx := context.Background()
	alice := createTestUser(t, s, "alice", "alice@example.com")
	bob := createTestUser(t, s, "bob", "bob@example.com")

	createTestPost(t, s, alice.ID, "a1")
	bobPost := createTestPost(t, s, bob.ID, "b1")
	if _, _, err := s.ToggleLike(ctx, alice.ID, bobPost); err != nil {
		t.Fatal(err)
	}

	posts, err := s.Explore(ctx, 0, store.Cursor{}, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(posts) != 2 || posts[0].Caption != "b1" || posts[1].Caption != "a1" {
		t.Fatalf("explore = %+v", posts)
	}
	if posts[0].LikedByMe {
		t.Fatal("anonymous viewer marked as liking")
	}

	posts, err = s.Explore(ctx, alice.ID, store.Cursor{}, 10)
	if err != nil {
		t.Fatal(err)
	}
	if !posts[0].LikedByMe || posts[0].LikeCount != 1 {
		t.Fatalf("viewer explore = %+v", posts[0])
	}
}

func TestUserPosts(t *testing.T) {
	s := testutil.DB(t)
	ctx := context.Background()
	alice := createTestUser(t, s, "alice", "alice@example.com")
	bob := createTestUser(t, s, "bob", "bob@example.com")

	createTestPost(t, s, alice.ID, "a1")
	createTestPost(t, s, alice.ID, "a2")
	createTestPost(t, s, bob.ID, "b1")

	posts, err := s.UserPosts(ctx, "ALICE", 0, store.Cursor{}, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(posts) != 2 || posts[0].Caption != "a2" || posts[1].Caption != "a1" {
		t.Fatalf("user posts = %+v", posts)
	}
}

func TestDeletePostAuthorization(t *testing.T) {
	s := testutil.DB(t)
	ctx := context.Background()
	alice := createTestUser(t, s, "alice", "alice@example.com")
	bob := createTestUser(t, s, "bob", "bob@example.com")
	id := createTestPost(t, s, alice.ID, "mine")

	if _, _, err := s.DeletePost(ctx, id, bob.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("other user delete error = %v", err)
	}
	if _, err := s.PostByID(ctx, id, 0); err != nil {
		t.Fatalf("post disappeared: %v", err)
	}

	imagePath, thumbPath, err := s.DeletePost(ctx, id, alice.ID)
	if err != nil {
		t.Fatal(err)
	}
	if imagePath == "" || thumbPath == "" {
		t.Fatalf("paths = %q, %q", imagePath, thumbPath)
	}
	if _, err := s.PostByID(ctx, id, 0); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("post still present: %v", err)
	}
}
