package store_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"pixelfeed/internal/store"
	"pixelfeed/internal/testutil"
)

func TestSessionCreateAndLookup(t *testing.T) {
	s := testutil.DB(t)
	ctx := context.Background()
	u := createTestUser(t, s, "alice", "alice@example.com")

	hash := []byte{1, 2, 3, 4}
	expires := time.Now().Add(time.Hour).Truncate(time.Second)
	sess, err := s.CreateSession(ctx, u.ID, hash, expires, "test-agent", "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	if sess.ID == 0 || sess.UserID != u.ID || !sess.ExpiresAt.Equal(expires) {
		t.Fatalf("session = %+v", sess)
	}

	got, gotUser, err := s.SessionByTokenHash(ctx, hash)
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != sess.ID || got.UserID != u.ID || gotUser.ID != u.ID {
		t.Fatalf("lookup = %+v, user = %+v", got, gotUser)
	}
	if gotUser.Username != "alice" {
		t.Fatalf("user = %+v", gotUser)
	}

	if _, _, err := s.SessionByTokenHash(ctx, []byte{9, 9}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("unknown session error = %v", err)
	}
}

func TestSessionEmptyIP(t *testing.T) {
	s := testutil.DB(t)
	ctx := context.Background()
	u := createTestUser(t, s, "alice", "alice@example.com")

	if _, err := s.CreateSession(ctx, u.ID, []byte{1}, time.Now().Add(time.Hour), "", ""); err != nil {
		t.Fatal(err)
	}
}

func TestDeleteSession(t *testing.T) {
	s := testutil.DB(t)
	ctx := context.Background()
	u := createTestUser(t, s, "alice", "alice@example.com")

	sess, err := s.CreateSession(ctx, u.ID, []byte{1}, time.Now().Add(time.Hour), "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteSession(ctx, sess.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.SessionByTokenHash(ctx, []byte{1}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("deleted session lookup error = %v", err)
	}
	if err := s.DeleteSession(ctx, sess.ID); err != nil {
		t.Fatalf("second delete = %v", err)
	}
}

func TestDeleteExpiredSessions(t *testing.T) {
	s := testutil.DB(t)
	ctx := context.Background()
	u := createTestUser(t, s, "alice", "alice@example.com")

	expired, err := s.CreateSession(ctx, u.ID, []byte{1}, time.Now().Add(-time.Minute), "", "")
	if err != nil {
		t.Fatal(err)
	}
	valid, err := s.CreateSession(ctx, u.ID, []byte{2}, time.Now().Add(time.Hour), "", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.SessionByTokenHash(ctx, expired.TokenHash); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("expired lookup error = %v", err)
	}

	n, err := s.DeleteExpiredSessions(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("deleted = %d, want 1", n)
	}
	if _, _, err := s.SessionByTokenHash(ctx, valid.TokenHash); err != nil {
		t.Fatalf("valid session lost: %v", err)
	}
}
