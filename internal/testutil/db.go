package testutil

import (
	"context"
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"pixelfeed/internal/store"
)

func DB(t *testing.T) *store.Store {
	t.Helper()

	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	if err := store.Migrate(dsn, "up"); err != nil {
		t.Fatalf("migrate test database: %v", err)
	}

	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("open test database: %v", err)
	}
	_, err = pool.Exec(ctx, `TRUNCATE sessions, follows, comments, likes, posts, users RESTART IDENTITY CASCADE`)
	pool.Close()
	if err != nil {
		t.Fatalf("truncate test database: %v", err)
	}

	s, err := store.Open(ctx, dsn)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(s.Close)
	return s
}
