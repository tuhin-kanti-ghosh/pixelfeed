package store_test

import (
	"context"
	"os"
	"testing"

	"pixelfeed/internal/store"
	"pixelfeed/internal/testutil"
	"pixelfeed/migrations"
)

func TestMigrateAndSchemaVersion(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	if err := store.Migrate(dsn, "up"); err != nil {
		t.Fatal(err)
	}
	s := testutil.DB(t)
	v, err := s.SchemaVersion(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if v != migrations.LatestVersion {
		t.Fatalf("version = %d", v)
	}
}
