package store_test

import (
	"testing"
	"time"

	"pixelfeed/internal/store"
)

func TestCursorRoundTrip(t *testing.T) {
	c := store.Cursor{
		CreatedAt: time.Date(2026, 11, 1, 12, 34, 56, 789000000, time.UTC),
		ID:        42,
	}
	got, err := store.DecodeCursor(store.EncodeCursor(c))
	if err != nil {
		t.Fatal(err)
	}
	if !got.CreatedAt.Equal(c.CreatedAt) || got.ID != c.ID {
		t.Fatalf("cursor = %+v, want %+v", got, c)
	}
}

func TestCursorEmpty(t *testing.T) {
	got, err := store.DecodeCursor("")
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != 0 || !got.CreatedAt.IsZero() {
		t.Fatalf("cursor = %+v, want zero", got)
	}
}

func TestCursorRejectsGarbage(t *testing.T) {
	for _, raw := range []string{"nope", "bm90LWEtdGltZXwx", "MjAyNi0xMS0wMXxub3QtaW50", "MjAyNi0xMS0wMXww"} {
		if _, err := store.DecodeCursor(raw); err == nil {
			t.Fatalf("DecodeCursor(%q) accepted garbage", raw)
		}
	}
}
