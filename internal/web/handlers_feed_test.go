package web

import (
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"
)

func createWebPost(t *testing.T, srv *Server, userID int64, caption string) int64 {
	t.Helper()
	n := time.Now().UnixNano()
	id, err := srv.store.CreatePost(t.Context(), userID, caption, "",
		fmt.Sprintf("posts/%d_display.jpg", n),
		fmt.Sprintf("posts/%d_thumb.jpg", n),
	)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func loginAs(t *testing.T, tsURL, username, password string) *http.Client {
	t.Helper()
	client := authTestClient(t)
	csrf := testCSRF(t, client, tsURL, "/login")
	resp := postForm(t, client, tsURL+"/login", url.Values{
		"csrf_token": {csrf},
		"username":   {username},
		"password":   {password},
	})
	resp.Body.Close()
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("login status = %d", resp.StatusCode)
	}
	return client
}

func TestHomeLoggedOutShowsLanding(t *testing.T) {
	_, ts := newTestServer(t, testConfig(t))
	resp, body := getBody(t, ts.Client(), ts.URL+"/")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	if !strings.Contains(body, "Create an account") {
		t.Fatalf("body missing signup CTA: %s", body)
	}
	if strings.Contains(body, "<h1>Your feed</h1>") {
		t.Fatalf("logged-out home rendered feed: %s", body)
	}
}

func TestHomeLoggedInShowsFollowingFeed(t *testing.T) {
	srv, ts := newTestServer(t, testConfig(t))
	alice := createUser(t, srv, "alice", "alice@example.com", "correct horse battery staple", "Alice")
	bob := createUser(t, srv, "bob", "bob@example.com", "correct horse battery staple", "Bob")
	carol := createUser(t, srv, "carol", "carol@example.com", "correct horse battery staple", "Carol")
	createWebPost(t, srv, bob.ID, "b-photo")
	createWebPost(t, srv, carol.ID, "c-photo")
	if _, err := srv.store.ToggleFollow(t.Context(), alice.ID, bob.ID); err != nil {
		t.Fatal(err)
	}

	client := loginAs(t, ts.URL, "alice", "correct horse battery staple")
	_, body := getBody(t, client, ts.URL+"/")
	if !strings.Contains(body, "b-photo") {
		t.Fatalf("feed missing followed post: %s", body)
	}
	if strings.Contains(body, "c-photo") {
		t.Fatalf("feed leaked unfollowed post: %s", body)
	}
}

func TestExploreIsPublic(t *testing.T) {
	srv, ts := newTestServer(t, testConfig(t))
	alice := createUser(t, srv, "alice", "alice@example.com", "correct horse battery staple", "Alice")
	createWebPost(t, srv, alice.ID, "public-a")
	createWebPost(t, srv, alice.ID, "public-b")

	resp, body := getBody(t, ts.Client(), ts.URL+"/explore")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	for _, caption := range []string{"public-a", "public-b"} {
		if !strings.Contains(body, caption) {
			t.Fatalf("explore missing %q", caption)
		}
	}
}

func TestSearchUsers(t *testing.T) {
	srv, ts := newTestServer(t, testConfig(t))
	createUser(t, srv, "alice", "alice@example.com", "correct horse battery staple", "Alice")
	createUser(t, srv, "bob", "bob@example.com", "correct horse battery staple", "Bob")

	resp, body := getBody(t, ts.Client(), ts.URL+"/search?q=ali")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	if !strings.Contains(body, "alice") {
		t.Fatalf("search missing alice: %s", body)
	}
	if strings.Contains(body, "bob") {
		t.Fatalf("search included bob: %s", body)
	}

	_, body = getBody(t, ts.Client(), ts.URL+"/search?q="+url.QueryEscape("%"))
	if strings.Contains(body, "alice") || strings.Contains(body, "bob") {
		t.Fatalf("wildcard search matched users: %s", body)
	}
	if !strings.Contains(body, "No people found") {
		t.Fatalf("wildcard search missing empty state: %s", body)
	}
}

func TestProfile(t *testing.T) {
	srv, ts := newTestServer(t, testConfig(t))
	alice := createUser(t, srv, "alice", "alice@example.com", "correct horse battery staple", "Alice")
	bob := createUser(t, srv, "bob", "bob@example.com", "correct horse battery staple", "Bob")
	createWebPost(t, srv, alice.ID, "alice-one")
	createWebPost(t, srv, alice.ID, "alice-two")
	if _, err := srv.store.ToggleFollow(t.Context(), bob.ID, alice.ID); err != nil {
		t.Fatal(err)
	}

	resp, body := getBody(t, ts.Client(), ts.URL+"/users/alice")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	for _, want := range []string{"Alice", "@alice", "<strong>2</strong> posts", "<strong>1</strong> follower", "alice-one"} {
		if !strings.Contains(body, want) {
			t.Fatalf("profile missing %q: %s", want, body)
		}
	}
}

func TestProfileNotFound(t *testing.T) {
	_, ts := newTestServer(t, testConfig(t))
	resp, body := getBody(t, ts.Client(), ts.URL+"/users/nobody")
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	if !strings.Contains(body, "Page not found") {
		t.Fatalf("body = %s", body)
	}
}

func TestFeedPagination(t *testing.T) {
	srv, ts := newTestServer(t, testConfig(t))
	alice := createUser(t, srv, "alice", "alice@example.com", "correct horse battery staple", "Alice")
	for i := 0; i < 21; i++ {
		createWebPost(t, srv, alice.ID, fmt.Sprintf("post-%02d", i))
	}

	client := loginAs(t, ts.URL, "alice", "correct horse battery staple")
	resp, body := getBody(t, client, ts.URL+"/")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	if got := strings.Count(body, `class="post-card"`); got != 20 {
		t.Fatalf("first page cards = %d", got)
	}
	re := regexp.MustCompile(`href="([^"]*cursor=[^"]+)"`)
	match := re.FindStringSubmatch(body)
	if match == nil {
		t.Fatal("next cursor link missing")
	}
	next := ts.URL + match[1]
	_, body = getBody(t, client, next)
	if got := strings.Count(body, `class="post-card"`); got != 1 {
		t.Fatalf("second page cards = %d", got)
	}
	if !strings.Contains(body, "post-00") {
		t.Fatalf("second page missing oldest post: %s", body)
	}
	if strings.Contains(body, "post-20") {
		t.Fatalf("second page repeated newest post")
	}
}

func TestFeedInvalidCursor(t *testing.T) {
	srv, ts := newTestServer(t, testConfig(t))
	createUser(t, srv, "alice", "alice@example.com", "correct horse battery staple", "Alice")
	client := loginAs(t, ts.URL, "alice", "correct horse battery staple")
	resp, _ := getBody(t, client, ts.URL+"/?cursor=not-a-cursor")
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d", resp.StatusCode)
	}
}
