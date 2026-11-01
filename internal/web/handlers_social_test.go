package web

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func postSocial(t *testing.T, client *http.Client, target string, values url.Values, htmx bool) *http.Response {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, target, strings.NewReader(values.Encode()))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if htmx {
		req.Header.Set("HX-Request", "true")
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func commentCount(t *testing.T, srv *Server, postID int64) int {
	t.Helper()
	comments, err := srv.store.Comments(t.Context(), postID, 100)
	if err != nil {
		t.Fatal(err)
	}
	return len(comments)
}

func TestLikeToggleHTMX(t *testing.T) {
	srv, ts := newTestServer(t, testConfig(t))
	alice := createUser(t, srv, "alice", "alice@example.com", "correct horse battery staple", "Alice")
	id := createWebPost(t, srv, alice.ID, "like target")
	client := loginAs(t, ts.URL, "alice", "correct horse battery staple")
	csrf := cookieValue(t, client, ts.URL, "csrf")

	resp := postSocial(t, client, fmt.Sprintf("%s/posts/%d/like", ts.URL, id), url.Values{"csrf_token": {csrf}}, true)
	body := bodyOf(t, resp)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("first status = %d body = %s", resp.StatusCode, body)
	}
	if !strings.Contains(body, "Liked") {
		t.Fatalf("first body missing liked state: %s", body)
	}
	post, err := srv.store.PostByID(t.Context(), id, alice.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !post.LikedByMe || post.LikeCount != 1 {
		t.Fatalf("post after like = %+v", post)
	}

	resp = postSocial(t, client, fmt.Sprintf("%s/posts/%d/like", ts.URL, id), url.Values{"csrf_token": {csrf}}, true)
	body = bodyOf(t, resp)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("second status = %d body = %s", resp.StatusCode, body)
	}
	if strings.Contains(body, "Liked") {
		t.Fatalf("second body still liked: %s", body)
	}
	post, err = srv.store.PostByID(t.Context(), id, alice.ID)
	if err != nil {
		t.Fatal(err)
	}
	if post.LikedByMe || post.LikeCount != 0 {
		t.Fatalf("post after unlike = %+v", post)
	}
}

func TestLikeRequiresLogin(t *testing.T) {
	srv, ts := newTestServer(t, testConfig(t))
	alice := createUser(t, srv, "alice", "alice@example.com", "correct horse battery staple", "Alice")
	id := createWebPost(t, srv, alice.ID, "needs login")
	client := authTestClient(t)
	csrf := testCSRF(t, client, ts.URL, "/explore")

	resp := postSocial(t, client, fmt.Sprintf("%s/posts/%d/like", ts.URL, id), url.Values{"csrf_token": {csrf}}, false)
	resp.Body.Close()
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	if got := resp.Header.Get("Location"); !strings.HasPrefix(got, "/login?next=") {
		t.Fatalf("location = %q", got)
	}
	post, err := srv.store.PostByID(t.Context(), id, 0)
	if err != nil {
		t.Fatal(err)
	}
	if post.LikeCount != 0 {
		t.Fatalf("anonymous like stored: %+v", post)
	}
}

func TestCommentHTMX(t *testing.T) {
	srv, ts := newTestServer(t, testConfig(t))
	alice := createUser(t, srv, "alice", "alice@example.com", "correct horse battery staple", "Alice")
	bob := createUser(t, srv, "bob", "bob@example.com", "correct horse battery staple", "Bob")
	id := createWebPost(t, srv, alice.ID, "comment target")
	client := loginAs(t, ts.URL, "bob", "correct horse battery staple")
	csrf := cookieValue(t, client, ts.URL, "csrf")

	resp := postSocial(t, client, fmt.Sprintf("%s/posts/%d/comments", ts.URL, id), url.Values{
		"csrf_token": {csrf},
		"body":       {"Hello from Bob"},
	}, true)
	body := bodyOf(t, resp)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d body = %s", resp.StatusCode, body)
	}
	if !strings.Contains(body, "Hello from Bob") {
		t.Fatalf("body missing comment: %s", body)
	}
	if strings.Contains(body, ">Hello from Bob</textarea>") {
		t.Fatalf("comment textarea was not reset: %s", body)
	}
	comments, err := srv.store.Comments(t.Context(), id, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(comments) != 1 || comments[0].UserID != bob.ID || comments[0].Body != "Hello from Bob" {
		t.Fatalf("comments = %+v", comments)
	}
}

func TestCommentValidation(t *testing.T) {
	srv, ts := newTestServer(t, testConfig(t))
	alice := createUser(t, srv, "alice", "alice@example.com", "correct horse battery staple", "Alice")
	id := createWebPost(t, srv, alice.ID, "validation target")
	client := loginAs(t, ts.URL, "alice", "correct horse battery staple")
	csrf := cookieValue(t, client, ts.URL, "csrf")

	for _, body := range []string{"", strings.Repeat("x", 1001)} {
		resp := postSocial(t, client, fmt.Sprintf("%s/posts/%d/comments", ts.URL, id), url.Values{
			"csrf_token": {csrf},
			"body":       {body},
		}, true)
		got := bodyOf(t, resp)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("status = %d body = %s", resp.StatusCode, got)
		}
		if !strings.Contains(got, "1-1000") {
			t.Fatalf("body missing validation error: %s", got)
		}
	}
	if got := commentCount(t, srv, id); got != 0 {
		t.Fatalf("invalid comments stored = %d", got)
	}
}

func TestCommentRateLimit(t *testing.T) {
	srv, ts := newTestServer(t, testConfig(t))
	alice := createUser(t, srv, "alice", "alice@example.com", "correct horse battery staple", "Alice")
	id := createWebPost(t, srv, alice.ID, "rate target")
	client := loginAs(t, ts.URL, "alice", "correct horse battery staple")
	csrf := cookieValue(t, client, ts.URL, "csrf")

	values := url.Values{"csrf_token": {csrf}, "body": {"comment"}}
	for i := 0; i < 30; i++ {
		resp := postSocial(t, client, fmt.Sprintf("%s/posts/%d/comments", ts.URL, id), values, true)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("attempt %d status = %d", i+1, resp.StatusCode)
		}
	}
	resp := postSocial(t, client, fmt.Sprintf("%s/posts/%d/comments", ts.URL, id), values, true)
	resp.Body.Close()
	if resp.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("31st status = %d", resp.StatusCode)
	}
	if got := commentCount(t, srv, id); got != 30 {
		t.Fatalf("comments after rate limit = %d", got)
	}
}

func TestFollowToggleHTMX(t *testing.T) {
	srv, ts := newTestServer(t, testConfig(t))
	alice := createUser(t, srv, "alice", "alice@example.com", "correct horse battery staple", "Alice")
	bob := createUser(t, srv, "bob", "bob@example.com", "correct horse battery staple", "Bob")
	client := loginAs(t, ts.URL, "alice", "correct horse battery staple")
	csrf := cookieValue(t, client, ts.URL, "csrf")

	resp := postSocial(t, client, ts.URL+"/users/bob/follow", url.Values{"csrf_token": {csrf}}, true)
	body := bodyOf(t, resp)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("first status = %d body = %s", resp.StatusCode, body)
	}
	if !strings.Contains(body, "Following") {
		t.Fatalf("first body missing following state: %s", body)
	}
	following, err := srv.store.IsFollowing(t.Context(), alice.ID, bob.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !following {
		t.Fatal("follow not stored")
	}
	followers, _, err := srv.store.FollowCounts(t.Context(), bob.ID)
	if err != nil {
		t.Fatal(err)
	}
	if followers != 1 {
		t.Fatalf("followers = %d", followers)
	}

	resp = postSocial(t, client, ts.URL+"/users/bob/follow", url.Values{"csrf_token": {csrf}}, true)
	body = bodyOf(t, resp)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("second status = %d body = %s", resp.StatusCode, body)
	}
	if strings.Contains(body, "Following") {
		t.Fatalf("second body still following: %s", body)
	}
	following, err = srv.store.IsFollowing(t.Context(), alice.ID, bob.ID)
	if err != nil {
		t.Fatal(err)
	}
	if following {
		t.Fatal("unfollow not stored")
	}
	followers, _, err = srv.store.FollowCounts(t.Context(), bob.ID)
	if err != nil {
		t.Fatal(err)
	}
	if followers != 0 {
		t.Fatalf("followers after unfollow = %d", followers)
	}
}

func TestFollowSelfRejected(t *testing.T) {
	srv, ts := newTestServer(t, testConfig(t))
	alice := createUser(t, srv, "alice", "alice@example.com", "correct horse battery staple", "Alice")
	client := loginAs(t, ts.URL, "alice", "correct horse battery staple")
	csrf := cookieValue(t, client, ts.URL, "csrf")

	resp := postSocial(t, client, ts.URL+"/users/alice/follow", url.Values{"csrf_token": {csrf}}, false)
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	following, err := srv.store.IsFollowing(t.Context(), alice.ID, alice.ID)
	if err != nil {
		t.Fatal(err)
	}
	if following {
		t.Fatal("self-follow stored")
	}
}

func TestSocialWithoutHTMX(t *testing.T) {
	srv, ts := newTestServer(t, testConfig(t))
	createUser(t, srv, "alice", "alice@example.com", "correct horse battery staple", "Alice")
	bob := createUser(t, srv, "bob", "bob@example.com", "correct horse battery staple", "Bob")
	id := createWebPost(t, srv, bob.ID, "fallback target")
	client := loginAs(t, ts.URL, "alice", "correct horse battery staple")
	csrf := cookieValue(t, client, ts.URL, "csrf")

	like := postSocial(t, client, fmt.Sprintf("%s/posts/%d/like", ts.URL, id), url.Values{"csrf_token": {csrf}}, false)
	like.Body.Close()
	if like.StatusCode != http.StatusSeeOther || like.Header.Get("Location") != "/" {
		t.Fatalf("like fallback: status = %d location = %q", like.StatusCode, like.Header.Get("Location"))
	}

	comment := postSocial(t, client, fmt.Sprintf("%s/posts/%d/comments", ts.URL, id), url.Values{
		"csrf_token": {csrf},
		"body":       {"Fallback comment"},
	}, false)
	comment.Body.Close()
	wantComment := fmt.Sprintf("/posts/%d#comments", id)
	if comment.StatusCode != http.StatusSeeOther || comment.Header.Get("Location") != wantComment {
		t.Fatalf("comment fallback: status = %d location = %q", comment.StatusCode, comment.Header.Get("Location"))
	}

	follow := postSocial(t, client, ts.URL+"/users/bob/follow", url.Values{"csrf_token": {csrf}}, false)
	follow.Body.Close()
	if follow.StatusCode != http.StatusSeeOther || follow.Header.Get("Location") != "/users/bob" {
		t.Fatalf("follow fallback: status = %d location = %q", follow.StatusCode, follow.Header.Get("Location"))
	}

	_, body := getBody(t, client, fmt.Sprintf("%s/posts/%d", ts.URL, id))
	if !strings.Contains(body, fmt.Sprintf(`hx-post="/posts/%d/comments"`, id)) {
		t.Fatalf("post detail missing comment form: %s", body)
	}
	_, body = getBody(t, client, ts.URL+"/users/bob")
	if !strings.Contains(body, `hx-post="/users/bob/follow"`) || !strings.Contains(body, "Following") {
		t.Fatalf("profile missing follow button: %s", body)
	}
}

func TestSocialCSRF(t *testing.T) {
	srv, ts := newTestServer(t, testConfig(t))
	alice := createUser(t, srv, "alice", "alice@example.com", "correct horse battery staple", "Alice")
	bob := createUser(t, srv, "bob", "bob@example.com", "correct horse battery staple", "Bob")
	id := createWebPost(t, srv, alice.ID, "csrf target")
	client := loginAs(t, ts.URL, "alice", "correct horse battery staple")

	requests := []struct {
		path   string
		values url.Values
	}{
		{fmt.Sprintf("/posts/%d/like", id), url.Values{}},
		{fmt.Sprintf("/posts/%d/comments", id), url.Values{"body": {"csrf comment"}}},
		{"/users/bob/follow", url.Values{}},
	}
	for _, req := range requests {
		resp := postSocial(t, client, ts.URL+req.path, req.values, false)
		resp.Body.Close()
		if resp.StatusCode != http.StatusForbidden {
			t.Fatalf("%s status = %d", req.path, resp.StatusCode)
		}
	}

	post, err := srv.store.PostByID(t.Context(), id, alice.ID)
	if err != nil {
		t.Fatal(err)
	}
	if post.LikeCount != 0 {
		t.Fatalf("csrf bypass like: %+v", post)
	}
	if got := commentCount(t, srv, id); got != 0 {
		t.Fatalf("csrf bypass comment = %d", got)
	}
	following, err := srv.store.IsFollowing(t.Context(), alice.ID, bob.ID)
	if err != nil {
		t.Fatal(err)
	}
	if following {
		t.Fatal("csrf bypass follow")
	}
}
