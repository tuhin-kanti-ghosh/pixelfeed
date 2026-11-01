package store_test

import (
	"context"
	"errors"
	"testing"

	"pixelfeed/internal/store"
	"pixelfeed/internal/testutil"
)

func createTestUser(t *testing.T, s *store.Store, username, email string) store.User {
	t.Helper()
	u, err := s.CreateUser(context.Background(), username, email, "password-hash", "Display "+username)
	if err != nil {
		t.Fatalf("create user %s: %v", username, err)
	}
	return u
}

func TestUserCreateAndLookup(t *testing.T) {
	s := testutil.DB(t)
	ctx := context.Background()

	u, err := s.CreateUser(ctx, "alice", "alice@example.com", "hash", "Alice")
	if err != nil {
		t.Fatal(err)
	}
	if u.ID == 0 || u.Username != "alice" || u.Email != "alice@example.com" || u.PasswordHash != "hash" || u.DisplayName != "Alice" {
		t.Fatalf("unexpected user: %+v", u)
	}
	if u.CreatedAt.IsZero() {
		t.Fatal("created_at is zero")
	}
	if u.AvatarPath != "" || u.Bio != "" {
		t.Fatalf("unexpected optional fields: %+v", u)
	}

	byID, err := s.UserByID(ctx, u.ID)
	if err != nil {
		t.Fatal(err)
	}
	if byID.ID != u.ID {
		t.Fatalf("byID = %+v", byID)
	}
	byName, err := s.UserByUsername(ctx, "ALICE")
	if err != nil {
		t.Fatal(err)
	}
	if byName.ID != u.ID {
		t.Fatalf("byName = %+v", byName)
	}
	byEmail, err := s.UserByEmail(ctx, "ALICE@EXAMPLE.COM")
	if err != nil {
		t.Fatal(err)
	}
	if byEmail.ID != u.ID {
		t.Fatalf("byEmail = %+v", byEmail)
	}

	if _, err := s.UserByID(ctx, 99999); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("unknown id error = %v", err)
	}
	if _, err := s.UserByUsername(ctx, "nobody"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("unknown username error = %v", err)
	}
	if _, err := s.UserByEmail(ctx, "nobody@example.com"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("unknown email error = %v", err)
	}
}

func TestUserDuplicates(t *testing.T) {
	s := testutil.DB(t)
	ctx := context.Background()
	createTestUser(t, s, "alice", "alice@example.com")

	if _, err := s.CreateUser(ctx, "alice", "other@example.com", "hash", "Other"); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("duplicate username error = %v", err)
	}
	if _, err := s.CreateUser(ctx, "other", "alice@example.com", "hash", "Other"); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("duplicate email error = %v", err)
	}
}

func TestUpdateProfile(t *testing.T) {
	s := testutil.DB(t)
	ctx := context.Background()
	u := createTestUser(t, s, "alice", "alice@example.com")

	if err := s.UpdateProfile(ctx, u.ID, "Alice Cooper", "Hello, PixelFeed"); err != nil {
		t.Fatal(err)
	}
	got, err := s.UserByID(ctx, u.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.DisplayName != "Alice Cooper" || got.Bio != "Hello, PixelFeed" {
		t.Fatalf("profile = %+v", got)
	}

	if err := s.UpdateProfile(ctx, 99999, "Nobody", ""); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("unknown user error = %v", err)
	}
}

func TestSetAvatar(t *testing.T) {
	s := testutil.DB(t)
	ctx := context.Background()
	u := createTestUser(t, s, "alice", "alice@example.com")

	old, err := s.SetAvatar(ctx, u.ID, "avatars/one.jpg")
	if err != nil {
		t.Fatal(err)
	}
	if old != "" {
		t.Fatalf("first old path = %q", old)
	}
	old, err = s.SetAvatar(ctx, u.ID, "avatars/two.jpg")
	if err != nil {
		t.Fatal(err)
	}
	if old != "avatars/one.jpg" {
		t.Fatalf("second old path = %q", old)
	}
	got, err := s.UserByID(ctx, u.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.AvatarPath != "avatars/two.jpg" {
		t.Fatalf("avatar path = %q", got.AvatarPath)
	}
}
