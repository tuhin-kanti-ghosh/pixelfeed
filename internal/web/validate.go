package web

import (
	"net/mail"
	"regexp"
	"strings"
	"unicode/utf8"
)

var usernamePattern = regexp.MustCompile(`^[a-z0-9_.]{3,30}$`)

func ValidUsername(username string) bool {
	return usernamePattern.MatchString(strings.ToLower(strings.TrimSpace(username)))
}

func ValidEmail(email string) bool {
	email = strings.ToLower(strings.TrimSpace(email))
	if !strings.Contains(email, "@") || len(email) > 254 {
		return false
	}
	addr, err := mail.ParseAddress(email)
	return err == nil && addr.Address == email
}

func ValidateSignup(username, email, password, displayName string) map[string]string {
	errs := make(map[string]string)

	if !ValidUsername(username) {
		errs["username"] = "Use 3-30 letters, numbers, dots or underscores."
	}
	if !ValidEmail(email) {
		errs["email"] = "Enter a valid email address."
	}
	if len(password) < 8 {
		errs["password"] = "Password must be at least 8 characters."
	} else if len(password) > 72 {
		errs["password"] = "Password must be 72 bytes or fewer."
	}
	if n := utf8.RuneCountInString(strings.TrimSpace(displayName)); n < 1 || n > 50 {
		errs["display_name"] = "Display name must be 1-50 characters."
	}

	return errs
}

func ValidateProfile(displayName, bio string) map[string]string {
	errs := make(map[string]string)
	if n := utf8.RuneCountInString(strings.TrimSpace(displayName)); n < 1 || n > 50 {
		errs["display_name"] = "Display name must be 1-50 characters."
	}
	if utf8.RuneCountInString(strings.TrimSpace(bio)) > 160 {
		errs["bio"] = "Bio must be 160 characters or fewer."
	}
	return errs
}

func ValidatePost(caption, altText string) map[string]string {
	errs := make(map[string]string)
	if utf8.RuneCountInString(strings.TrimSpace(caption)) > 2200 {
		errs["caption"] = "Caption must be 2200 characters or fewer."
	}
	if utf8.RuneCountInString(strings.TrimSpace(altText)) > 500 {
		errs["alt_text"] = "Alt text must be 500 characters or fewer."
	}
	return errs
}

func ValidateComment(body string) map[string]string {
	errs := make(map[string]string)
	n := utf8.RuneCountInString(strings.TrimSpace(body))
	if n < 1 || n > 1000 {
		errs["body"] = "Comment must be 1-1000 characters."
	}
	return errs
}
