package auth

import (
	"bytes"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestPasswordRoundTrip(t *testing.T) {
	password := "correct horse battery staple"
	hash, err := HashPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	if hash == password {
		t.Fatal("hash equals plaintext")
	}
	if !CheckPassword(hash, password) {
		t.Fatal("correct password rejected")
	}
	if CheckPassword(hash, "wrong password") {
		t.Fatal("wrong password accepted")
	}
}

func TestPasswordRejectsLongInput(t *testing.T) {
	if _, err := HashPassword(strings.Repeat("a", 73)); err == nil {
		t.Fatal("want error for 73-byte password")
	}
}

func TestSessionTokenHash(t *testing.T) {
	token, hash, err := NewSessionToken()
	if err != nil {
		t.Fatal(err)
	}
	if token == "" {
		t.Fatal("empty token")
	}
	if len(hash) != 32 {
		t.Fatalf("hash length = %d", len(hash))
	}
	if !bytes.Equal(hash, HashToken(token)) {
		t.Fatal("HashToken does not match returned hash")
	}
	other, _, err := NewSessionToken()
	if err != nil {
		t.Fatal(err)
	}
	if token == other {
		t.Fatal("tokens repeat")
	}
}

func TestCSRFCompare(t *testing.T) {
	token, err := NewCSRFToken()
	if err != nil {
		t.Fatal(err)
	}
	if !ConstantTimeEqual(token, token) {
		t.Fatal("equal tokens rejected")
	}
	if ConstantTimeEqual(token, token+"x") {
		t.Fatal("different tokens accepted")
	}
	if ConstantTimeEqual("", "") {
		t.Fatal("empty tokens accepted")
	}
	if ConstantTimeEqual("", token) {
		t.Fatal("empty token accepted")
	}
}

func TestLimiterWindow(t *testing.T) {
	now := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	l := NewLimiter(2, time.Minute, clock)

	if !l.Allow("a") {
		t.Fatal("first request denied")
	}
	if !l.Allow("a") {
		t.Fatal("second request denied")
	}
	if l.Allow("a") {
		t.Fatal("third request allowed")
	}
	if !l.Allow("b") {
		t.Fatal("other key denied")
	}

	now = now.Add(time.Minute)
	if !l.Allow("a") {
		t.Fatal("request denied after window")
	}
}

func TestLimiterMapDoesNotGrowForever(t *testing.T) {
	now := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	l := NewLimiter(1, time.Minute, clock)

	for i := 0; i < 10_100; i++ {
		l.Allow(strconv.Itoa(i))
	}
	now = now.Add(2 * time.Minute)
	l.Allow("fresh")
	if len(l.buckets) > 10_000 {
		t.Fatalf("limiter map grew to %d entries", len(l.buckets))
	}
}
