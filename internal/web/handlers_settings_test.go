package web

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func postMultipartFile(t *testing.T, client *http.Client, target, field string, fields map[string]string, filename string, data []byte) *http.Response {
	t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	for k, v := range fields {
		if err := w.WriteField(k, v); err != nil {
			t.Fatal(err)
		}
	}
	if filename != "" {
		part, err := w.CreateFormFile(field, filename)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := part.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}

	req, err := http.NewRequest(http.MethodPost, target, &buf)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", w.FormDataContentType())
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func avatarPath(t *testing.T, srv *Server, userID int64) string {
	t.Helper()
	user, err := srv.store.UserByID(t.Context(), userID)
	if err != nil {
		t.Fatal(err)
	}
	return user.AvatarPath
}

func TestSettingsRequiresLogin(t *testing.T) {
	_, ts := newTestServer(t, testConfig(t))
	resp, _ := getBody(t, authTestClient(t), ts.URL+"/settings/profile")
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	if got := resp.Header.Get("Location"); !strings.HasPrefix(got, "/login?next=") {
		t.Fatalf("location = %q", got)
	}
}

func TestUpdateProfile(t *testing.T) {
	srv, ts := newTestServer(t, testConfig(t))
	alice := createUser(t, srv, "alice", "alice@example.com", "correct horse battery staple", "Alice")
	client := loginAs(t, ts.URL, "alice", "correct horse battery staple")
	csrf := cookieValue(t, client, ts.URL, "csrf")

	resp := postForm(t, client, ts.URL+"/settings/profile", url.Values{
		"csrf_token":   {csrf},
		"display_name": {"Alice Updated"},
		"bio":          {"A small bio."},
	})
	resp.Body.Close()
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	if got := resp.Header.Get("Location"); got != "/settings/profile" {
		t.Fatalf("location = %q", got)
	}

	user, err := srv.store.UserByID(t.Context(), alice.ID)
	if err != nil {
		t.Fatal(err)
	}
	if user.DisplayName != "Alice Updated" || user.Bio != "A small bio." {
		t.Fatalf("user = %+v", user)
	}
}

func TestUpdateProfileValidation(t *testing.T) {
	srv, ts := newTestServer(t, testConfig(t))
	alice := createUser(t, srv, "alice", "alice@example.com", "correct horse battery staple", "Alice")
	client := loginAs(t, ts.URL, "alice", "correct horse battery staple")
	csrf := cookieValue(t, client, ts.URL, "csrf")

	cases := []struct {
		name  string
		value url.Values
		want  string
	}{
		{
			name:  "empty display name",
			value: url.Values{"display_name": {"   "}, "bio": {"ok"}},
			want:  "Display name",
		},
		{
			name:  "long bio",
			value: url.Values{"display_name": {"Alice"}, "bio": {strings.Repeat("x", 161)}},
			want:  "Bio",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			values := url.Values{"csrf_token": {csrf}}
			for k, v := range tc.value {
				values[k] = v
			}
			resp := postForm(t, client, ts.URL+"/settings/profile", values)
			body := bodyOf(t, resp)
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("status = %d body = %s", resp.StatusCode, body)
			}
			if !strings.Contains(body, tc.want) {
				t.Fatalf("body missing %q: %s", tc.want, body)
			}
		})
	}

	user, err := srv.store.UserByID(t.Context(), alice.ID)
	if err != nil {
		t.Fatal(err)
	}
	if user.DisplayName != "Alice" || user.Bio != "" {
		t.Fatalf("profile changed after invalid input: %+v", user)
	}
}

func TestSettingsShowsCurrentValues(t *testing.T) {
	srv, ts := newTestServer(t, testConfig(t))
	alice := createUser(t, srv, "alice", "alice@example.com", "correct horse battery staple", "Alice")
	if err := srv.store.UpdateProfile(t.Context(), alice.ID, "Alice Bio", "Existing bio"); err != nil {
		t.Fatal(err)
	}
	client := loginAs(t, ts.URL, "alice", "correct horse battery staple")

	resp, body := getBody(t, client, ts.URL+"/settings/profile")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	for _, want := range []string{"Alice Bio", "Existing bio", "Upload avatar", "Save profile"} {
		if !strings.Contains(body, want) {
			t.Fatalf("settings missing %q: %s", want, body)
		}
	}
}

func TestAvatarUpload(t *testing.T) {
	srv, ts := newTestServer(t, testConfig(t))
	alice := createUser(t, srv, "alice", "alice@example.com", "correct horse battery staple", "Alice")
	client := loginAs(t, ts.URL, "alice", "correct horse battery staple")
	csrf := cookieValue(t, client, ts.URL, "csrf")

	resp := postMultipartFile(t, client, ts.URL+"/settings/avatar", "avatar", map[string]string{
		"csrf_token": csrf,
	}, "avatar.jpg", testJPEG(t))
	resp.Body.Close()
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	if got := resp.Header.Get("Location"); got != "/settings/profile" {
		t.Fatalf("location = %q", got)
	}

	path := avatarPath(t, srv, alice.ID)
	if !strings.HasPrefix(path, "avatars/") || !strings.HasSuffix(path, ".jpg") {
		t.Fatalf("avatar path = %q", path)
	}
	if _, err := os.Stat(filepath.Join(srv.cfg.MediaDir, filepath.FromSlash(path))); err != nil {
		t.Fatalf("avatar file missing: %v", err)
	}
}

func TestAvatarReplacesOldFile(t *testing.T) {
	srv, ts := newTestServer(t, testConfig(t))
	alice := createUser(t, srv, "alice", "alice@example.com", "correct horse battery staple", "Alice")
	client := loginAs(t, ts.URL, "alice", "correct horse battery staple")
	csrf := cookieValue(t, client, ts.URL, "csrf")

	first := postMultipartFile(t, client, ts.URL+"/settings/avatar", "avatar", map[string]string{
		"csrf_token": csrf,
	}, "avatar.jpg", testJPEG(t))
	first.Body.Close()
	if first.StatusCode != http.StatusSeeOther {
		t.Fatalf("first status = %d", first.StatusCode)
	}
	oldPath := avatarPath(t, srv, alice.ID)

	second := postMultipartFile(t, client, ts.URL+"/settings/avatar", "avatar", map[string]string{
		"csrf_token": csrf,
	}, "avatar.jpg", testJPEG(t))
	second.Body.Close()
	if second.StatusCode != http.StatusSeeOther {
		t.Fatalf("second status = %d", second.StatusCode)
	}
	newPath := avatarPath(t, srv, alice.ID)
	if newPath == oldPath {
		t.Fatalf("avatar path did not change: %q", newPath)
	}
	if _, err := os.Stat(filepath.Join(srv.cfg.MediaDir, filepath.FromSlash(oldPath))); !os.IsNotExist(err) {
		t.Fatalf("old avatar still present: %v", err)
	}
	if _, err := os.Stat(filepath.Join(srv.cfg.MediaDir, filepath.FromSlash(newPath))); err != nil {
		t.Fatalf("new avatar missing: %v", err)
	}
}

func TestAvatarRejectsText(t *testing.T) {
	srv, ts := newTestServer(t, testConfig(t))
	alice := createUser(t, srv, "alice", "alice@example.com", "correct horse battery staple", "Alice")
	client := loginAs(t, ts.URL, "alice", "correct horse battery staple")
	csrf := cookieValue(t, client, ts.URL, "csrf")

	first := postMultipartFile(t, client, ts.URL+"/settings/avatar", "avatar", map[string]string{
		"csrf_token": csrf,
	}, "avatar.jpg", testJPEG(t))
	first.Body.Close()
	oldPath := avatarPath(t, srv, alice.ID)

	resp := postMultipartFile(t, client, ts.URL+"/settings/avatar", "avatar", map[string]string{
		"csrf_token": csrf,
	}, "avatar.jpg", []byte("not an image"))
	body := bodyOf(t, resp)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d body = %s", resp.StatusCode, body)
	}
	if !strings.Contains(body, "JPEG or PNG") {
		t.Fatalf("body missing avatar error: %s", body)
	}
	if got := avatarPath(t, srv, alice.ID); got != oldPath {
		t.Fatalf("avatar changed after rejection: %q", got)
	}
	if _, err := os.Stat(filepath.Join(srv.cfg.MediaDir, filepath.FromSlash(oldPath))); err != nil {
		t.Fatalf("old avatar missing: %v", err)
	}
}
