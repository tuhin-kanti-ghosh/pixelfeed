package web

import (
	"errors"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"testing"

	"pixelfeed/internal/auth"
	"pixelfeed/internal/store"
)

func authTestClient(t *testing.T) *http.Client {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	return &http.Client{
		Jar: jar,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

func testCSRF(t *testing.T, client *http.Client, baseURL, path string) string {
	t.Helper()
	resp, err := client.Get(baseURL + path)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	u, err := url.Parse(baseURL)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range client.Jar.Cookies(u) {
		if c.Name == "csrf" {
			return c.Value
		}
	}
	t.Fatal("csrf cookie missing")
	return ""
}

func postForm(t *testing.T, client *http.Client, path string, values url.Values) *http.Response {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, path, strings.NewReader(values.Encode()))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func bodyOf(t *testing.T, resp *http.Response) string {
	t.Helper()
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

func hasCookie(client *http.Client, baseURL, name string) bool {
	u, err := url.Parse(baseURL)
	if err != nil {
		return false
	}
	for _, c := range client.Jar.Cookies(u) {
		if c.Name == name {
			return true
		}
	}
	return false
}

func cookieValue(t *testing.T, client *http.Client, baseURL, name string) string {
	t.Helper()
	u, err := url.Parse(baseURL)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range client.Jar.Cookies(u) {
		if c.Name == name {
			return c.Value
		}
	}
	return ""
}

func createUser(t *testing.T, srv *Server, username, email, password, displayName string) store.User {
	t.Helper()
	hash, err := auth.HashPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	user, err := srv.store.CreateUser(t.Context(), username, email, hash, displayName)
	if err != nil {
		t.Fatal(err)
	}
	return user
}

func TestSignupCreatesSession(t *testing.T) {
	srv, ts := newTestServer(t, testConfig(t))
	client := authTestClient(t)
	csrf := testCSRF(t, client, ts.URL, "/signup")

	resp := postForm(t, client, ts.URL+"/signup", url.Values{
		"csrf_token":   {csrf},
		"username":     {"Alice"},
		"email":        {"Alice@Example.com"},
		"display_name": {"Alice"},
		"password":     {"correct horse battery staple"},
	})
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("status = %d body = %s", resp.StatusCode, bodyOf(t, resp))
	}
	if got := resp.Header.Get("Location"); got != "/" {
		t.Fatalf("location = %q", got)
	}

	user, err := srv.store.UserByUsername(t.Context(), "alice")
	if err != nil {
		t.Fatal(err)
	}
	if user.Email != "alice@example.com" || user.DisplayName != "Alice" {
		t.Fatalf("user = %+v", user)
	}
	if !auth.CheckPassword(user.PasswordHash, "correct horse battery staple") {
		t.Fatal("password not stored")
	}

	token := cookieValue(t, client, ts.URL, "pixelfeed_session")
	if token == "" {
		t.Fatal("session cookie missing")
	}
	session, sessionUser, err := srv.store.SessionByTokenHash(t.Context(), auth.HashToken(token))
	if err != nil {
		t.Fatal(err)
	}
	if session.ID == 0 || sessionUser.ID != user.ID {
		t.Fatalf("session = %+v user = %+v", session, sessionUser)
	}
}

func TestSignupRejectsMissingCSRF(t *testing.T) {
	srv, ts := newTestServer(t, testConfig(t))
	client := authTestClient(t)
	_ = testCSRF(t, client, ts.URL, "/signup")

	resp := postForm(t, client, ts.URL+"/signup", url.Values{
		"username":     {"alice"},
		"email":        {"alice@example.com"},
		"display_name": {"Alice"},
		"password":     {"correct horse battery staple"},
	})
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	if _, err := srv.store.UserByUsername(t.Context(), "alice"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("user created without csrf: %v", err)
	}
}

func TestSignupValidation(t *testing.T) {
	srv, ts := newTestServer(t, testConfig(t))
	client := authTestClient(t)
	csrf := testCSRF(t, client, ts.URL, "/signup")

	if _, err := srv.store.CreateUser(t.Context(), "taken", "taken@example.com", "hash", "Taken"); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name      string
		values    url.Values
		wantError string
	}{
		{
			name: "short password",
			values: url.Values{
				"username":     {"shortpass"},
				"email":        {"short@example.com"},
				"display_name": {"Short"},
				"password":     {"short"},
			},
			wantError: "at least 8",
		},
		{
			name: "bad username",
			values: url.Values{
				"username":     {"no spaces"},
				"email":        {"badname@example.com"},
				"display_name": {"Bad Name"},
				"password":     {"correct horse battery staple"},
			},
			wantError: "letters, numbers",
		},
		{
			name: "duplicate username",
			values: url.Values{
				"username":     {"taken"},
				"email":        {"new@example.com"},
				"display_name": {"Taken Again"},
				"password":     {"correct horse battery staple"},
			},
			wantError: "taken",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			values := url.Values{"csrf_token": {csrf}}
			for k, v := range tc.values {
				values[k] = v
			}
			resp := postForm(t, client, ts.URL+"/signup", values)
			body := bodyOf(t, resp)
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("status = %d body = %s", resp.StatusCode, body)
			}
			if !strings.Contains(body, tc.wantError) {
				t.Fatalf("body missing %q: %s", tc.wantError, body)
			}
			if hasCookie(client, ts.URL, "pixelfeed_session") {
				t.Fatal("session cookie set after validation failure")
			}
		})
	}
}

func TestSignupDisabled(t *testing.T) {
	cfg := testConfig(t)
	cfg.SignupsEnabled = false
	srv, ts := newTestServer(t, cfg)
	client := authTestClient(t)
	csrf := testCSRF(t, client, ts.URL, "/signup")

	resp := postForm(t, client, ts.URL+"/signup", url.Values{
		"csrf_token":   {csrf},
		"username":     {"alice"},
		"email":        {"alice@example.com"},
		"display_name": {"Alice"},
		"password":     {"correct horse battery staple"},
	})
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	if _, err := srv.store.UserByUsername(t.Context(), "alice"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("user created while disabled: %v", err)
	}
}

func TestSignupRateLimit(t *testing.T) {
	_, ts := newTestServer(t, testConfig(t))
	client := authTestClient(t)
	csrf := testCSRF(t, client, ts.URL, "/signup")

	values := url.Values{
		"csrf_token":   {csrf},
		"username":     {"ratelimit"},
		"email":        {"ratelimit@example.com"},
		"display_name": {"Rate Limit"},
		"password":     {"short"},
	}
	for i := 0; i < 10; i++ {
		resp := postForm(t, client, ts.URL+"/signup", values)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("attempt %d status = %d", i+1, resp.StatusCode)
		}
	}
	resp := postForm(t, client, ts.URL+"/signup", values)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("11th status = %d", resp.StatusCode)
	}
}

func TestLoginWrongPasswordIsGeneric(t *testing.T) {
	srv, ts := newTestServer(t, testConfig(t))
	createUser(t, srv, "alice", "alice@example.com", "correct horse battery staple", "Alice")
	client := authTestClient(t)
	csrf := testCSRF(t, client, ts.URL, "/login")

	for _, username := range []string{"alice", "nobody"} {
		resp := postForm(t, client, ts.URL+"/login", url.Values{
			"csrf_token": {csrf},
			"username":   {username},
			"password":   {"wrong password"},
		})
		body := bodyOf(t, resp)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s status = %d", username, resp.StatusCode)
		}
		if !strings.Contains(body, "Invalid username or password") {
			t.Fatalf("%s body = %s", username, body)
		}
		if hasCookie(client, ts.URL, "pixelfeed_session") {
			t.Fatalf("%s session cookie set", username)
		}
	}
}

func TestLoginRateLimit(t *testing.T) {
	_, ts := newTestServer(t, testConfig(t))
	client := authTestClient(t)
	csrf := testCSRF(t, client, ts.URL, "/login")

	values := url.Values{
		"csrf_token": {csrf},
		"username":   {"nobody"},
		"password":   {"wrong password"},
	}
	for i := 0; i < 10; i++ {
		resp := postForm(t, client, ts.URL+"/login", values)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("attempt %d status = %d", i+1, resp.StatusCode)
		}
	}
	resp := postForm(t, client, ts.URL+"/login", values)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("11th status = %d", resp.StatusCode)
	}
}

func TestLogoutClearsSession(t *testing.T) {
	srv, ts := newTestServer(t, testConfig(t))
	createUser(t, srv, "alice", "alice@example.com", "correct horse battery staple", "Alice")
	client := authTestClient(t)
	csrf := testCSRF(t, client, ts.URL, "/login")

	login := postForm(t, client, ts.URL+"/login", url.Values{
		"csrf_token": {csrf},
		"username":   {"alice"},
		"password":   {"correct horse battery staple"},
	})
	login.Body.Close()
	if login.StatusCode != http.StatusSeeOther {
		t.Fatalf("login status = %d", login.StatusCode)
	}
	token := cookieValue(t, client, ts.URL, "pixelfeed_session")
	if token == "" {
		t.Fatal("login did not set session cookie")
	}

	logout := postForm(t, client, ts.URL+"/logout", url.Values{"csrf_token": {csrf}})
	logout.Body.Close()
	if logout.StatusCode != http.StatusSeeOther {
		t.Fatalf("logout status = %d", logout.StatusCode)
	}
	if hasCookie(client, ts.URL, "pixelfeed_session") {
		t.Fatal("session cookie not cleared")
	}
	if _, _, err := srv.store.SessionByTokenHash(t.Context(), auth.HashToken(token)); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("session still valid: %v", err)
	}
}

func TestLoginNextIsLocalOnly(t *testing.T) {
	srv, ts := newTestServer(t, testConfig(t))
	createUser(t, srv, "alice", "alice@example.com", "correct horse battery staple", "Alice")
	client := authTestClient(t)
	csrf := testCSRF(t, client, ts.URL, "/login?next="+url.QueryEscape("https://evil.example/path"))

	resp := postForm(t, client, ts.URL+"/login", url.Values{
		"csrf_token": {csrf},
		"username":   {"alice"},
		"password":   {"correct horse battery staple"},
		"next":       {"https://evil.example/path"},
	})
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	if got := resp.Header.Get("Location"); got != "/" {
		t.Fatalf("location = %q", got)
	}
}
