package web

import (
	"strings"
	"testing"
)

func TestValidateSignup(t *testing.T) {
	cases := []struct {
		name    string
		user    string
		email   string
		pass    string
		display string
		field   string
	}{
		{name: "valid", user: "alice_1", email: "alice@example.com", pass: "password123", display: "Alice"},
		{name: "valid uppercase normalizes", user: "Alice_1", email: "ALICE@EXAMPLE.COM", pass: "password123", display: "Alice"},
		{name: "username short", user: "ab", email: "alice@example.com", pass: "password123", display: "Alice", field: "username"},
		{name: "username chars", user: "alice!", email: "alice@example.com", pass: "password123", display: "Alice", field: "username"},
		{name: "username long", user: strings.Repeat("a", 31), email: "alice@example.com", pass: "password123", display: "Alice", field: "username"},
		{name: "email invalid", user: "alice_1", email: "not-an-email", pass: "password123", display: "Alice", field: "email"},
		{name: "email display form", user: "alice_1", email: "Alice <alice@example.com>", pass: "password123", display: "Alice", field: "email"},
		{name: "password short", user: "alice_1", email: "alice@example.com", pass: "short12", display: "Alice", field: "password"},
		{name: "password long", user: "alice_1", email: "alice@example.com", pass: strings.Repeat("a", 73), display: "Alice", field: "password"},
		{name: "display empty", user: "alice_1", email: "alice@example.com", pass: "password123", display: "   ", field: "display_name"},
		{name: "display long", user: "alice_1", email: "alice@example.com", pass: "password123", display: strings.Repeat("a", 51), field: "display_name"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			errs := ValidateSignup(tc.user, tc.email, tc.pass, tc.display)
			if tc.field == "" {
				if len(errs) != 0 {
					t.Fatalf("unexpected errors: %v", errs)
				}
				return
			}
			if _, ok := errs[tc.field]; !ok {
				t.Fatalf("missing error for %s: %v", tc.field, errs)
			}
		})
	}
}

func TestValidateProfile(t *testing.T) {
	if errs := ValidateProfile("Alice", strings.Repeat("a", 160)); len(errs) != 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
	if _, ok := ValidateProfile("", "")["display_name"]; !ok {
		t.Fatal("missing display name error")
	}
	if _, ok := ValidateProfile("Alice", strings.Repeat("a", 161))["bio"]; !ok {
		t.Fatal("missing bio error")
	}
}

func TestValidatePost(t *testing.T) {
	if errs := ValidatePost(strings.Repeat("a", 2200), strings.Repeat("b", 500)); len(errs) != 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
	if _, ok := ValidatePost(strings.Repeat("a", 2201), "")["caption"]; !ok {
		t.Fatal("missing caption error")
	}
	if _, ok := ValidatePost("", strings.Repeat("b", 501))["alt_text"]; !ok {
		t.Fatal("missing alt text error")
	}
}

func TestValidateCommentRunes(t *testing.T) {
	if errs := ValidateComment(strings.Repeat("😀", 1000)); len(errs) != 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
	if _, ok := ValidateComment(strings.Repeat("😀", 1001))["body"]; !ok {
		t.Fatal("missing body error")
	}
	if _, ok := ValidateComment("   ")["body"]; !ok {
		t.Fatal("missing empty body error")
	}
}
