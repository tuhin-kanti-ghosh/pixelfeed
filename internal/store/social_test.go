package store_test

import (
	"context"
	"errors"
	"testing"

	"pixelfeed/internal/store"
	"pixelfeed/internal/testutil"
)

func TestToggleLike(t *testing.T) {
	s := testutil.DB(t)
	ctx := context.Background()
	alice := createTestUser(t, s, "alice", "alice@example.com")
	bob := createTestUser(t, s, "bob", "bob@example.com")
	postID := createTestPost(t, s, alice.ID, "like me")

	liked, count, err := s.ToggleLike(ctx, bob.ID, postID)
	if err != nil {
		t.Fatal(err)
	}
	if !liked || count != 1 {
		t.Fatalf("first toggle = %v, %d", liked, count)
	}
	post, err := s.PostByID(ctx, postID, bob.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !post.LikedByMe || post.LikeCount != 1 {
		t.Fatalf("post after like = %+v", post)
	}

	liked, count, err = s.ToggleLike(ctx, bob.ID, postID)
	if err != nil {
		t.Fatal(err)
	}
	if liked || count != 0 {
		t.Fatalf("second toggle = %v, %d", liked, count)
	}
	post, err = s.PostByID(ctx, postID, bob.ID)
	if err != nil {
		t.Fatal(err)
	}
	if post.LikedByMe || post.LikeCount != 0 {
		t.Fatalf("post after unlike = %+v", post)
	}

	if _, _, err := s.ToggleLike(ctx, bob.ID, 99999); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("unknown post error = %v", err)
	}
}

func TestAddAndListComments(t *testing.T) {
	s := testutil.DB(t)
	ctx := context.Background()
	alice := createTestUser(t, s, "alice", "alice@example.com")
	bob := createTestUser(t, s, "bob", "bob@example.com")
	carol := createTestUser(t, s, "carol", "carol@example.com")
	postID := createTestPost(t, s, alice.ID, "comments")

	one, err := s.AddComment(ctx, postID, bob.ID, "one")
	if err != nil {
		t.Fatal(err)
	}
	if one.ID == 0 || one.Author.Username != "bob" || one.Body != "one" {
		t.Fatalf("comment = %+v", one)
	}
	if _, err := s.AddComment(ctx, postID, carol.ID, "two"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddComment(ctx, postID, bob.ID, "three"); err != nil {
		t.Fatal(err)
	}

	comments, err := s.Comments(ctx, postID, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(comments) != 2 || comments[0].Body != "two" || comments[1].Body != "three" {
		t.Fatalf("limited comments = %+v", comments)
	}
	if comments[0].Author.Username != "carol" || comments[1].Author.Username != "bob" {
		t.Fatalf("comment authors = %+v", comments)
	}

	comments, err = s.Comments(ctx, postID, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(comments) != 3 || comments[0].Body != "one" || comments[1].Body != "two" || comments[2].Body != "three" {
		t.Fatalf("comments = %+v", comments)
	}

	post, err := s.PostByID(ctx, postID, 0)
	if err != nil {
		t.Fatal(err)
	}
	if post.CommentCount != 3 {
		t.Fatalf("comment count = %d", post.CommentCount)
	}

	if _, err := s.AddComment(ctx, 99999, bob.ID, "nope"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("unknown post comment error = %v", err)
	}
}

func TestToggleFollow(t *testing.T) {
	s := testutil.DB(t)
	ctx := context.Background()
	alice := createTestUser(t, s, "alice", "alice@example.com")
	bob := createTestUser(t, s, "bob", "bob@example.com")

	following, err := s.ToggleFollow(ctx, alice.ID, bob.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !following {
		t.Fatal("first follow returned false")
	}
	ok, err := s.IsFollowing(ctx, alice.ID, bob.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !ok {
		t.Fatal("IsFollowing false after follow")
	}
	followers, followingCount, err := s.FollowCounts(ctx, bob.ID)
	if err != nil {
		t.Fatal(err)
	}
	if followers != 1 || followingCount != 0 {
		t.Fatalf("bob counts = %d, %d", followers, followingCount)
	}
	followers, followingCount, err = s.FollowCounts(ctx, alice.ID)
	if err != nil {
		t.Fatal(err)
	}
	if followers != 0 || followingCount != 1 {
		t.Fatalf("alice counts = %d, %d", followers, followingCount)
	}

	following, err = s.ToggleFollow(ctx, alice.ID, bob.ID)
	if err != nil {
		t.Fatal(err)
	}
	if following {
		t.Fatal("second follow returned true")
	}
	if _, err := s.ToggleFollow(ctx, alice.ID, alice.ID); !errors.Is(err, store.ErrInvalid) {
		t.Fatalf("self follow error = %v", err)
	}
	if _, err := s.ToggleFollow(ctx, alice.ID, 99999); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("unknown follow error = %v", err)
	}
}

func TestSearchUsersEscapesWildcards(t *testing.T) {
	s := testutil.DB(t)
	ctx := context.Background()
	createTestUser(t, s, "alice", "alice@example.com")
	createTestUser(t, s, "bob", "bob@example.com")

	users, err := s.SearchUsers(ctx, "ali", 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(users) != 1 || users[0].Username != "alice" {
		t.Fatalf("username search = %+v", users)
	}
	users, err = s.SearchUsers(ctx, "isplay alice", 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(users) != 1 || users[0].Username != "alice" {
		t.Fatalf("display search = %+v", users)
	}
	for _, q := range []string{"%", "_"} {
		users, err = s.SearchUsers(ctx, q, 20)
		if err != nil {
			t.Fatal(err)
		}
		if len(users) != 0 {
			t.Fatalf("search %q matched %+v", q, users)
		}
	}
}
