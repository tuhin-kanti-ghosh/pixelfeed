package web

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"io/fs"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"pixelfeed/internal/store"
)

func testJPEG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 200, 200))
	for y := 0; y < 200; y++ {
		for x := 0; x < 200; x++ {
			img.Set(x, y, color.RGBA{R: uint8(x), G: uint8(y), B: 180, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 80}); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func postMultipart(t *testing.T, client *http.Client, target string, fields map[string]string, filename string, data []byte) *http.Response {
	t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	for k, v := range fields {
		if err := w.WriteField(k, v); err != nil {
			t.Fatal(err)
		}
	}
	if filename != "" {
		part, err := w.CreateFormFile("image", filename)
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

func writeWebPostFiles(t *testing.T, srv *Server, post store.Post) {
	t.Helper()
	for _, rel := range []string{post.ImagePath, post.ThumbPath} {
		full := filepath.Join(srv.cfg.MediaDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte("image"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func mediaFileCount(t *testing.T, root string) int {
	t.Helper()
	count := 0
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !entry.IsDir() {
			count++
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return count
}

func TestNewPostRequiresLogin(t *testing.T) {
	_, ts := newTestServer(t, testConfig(t))
	resp, _ := getBody(t, authTestClient(t), ts.URL+"/posts/new")
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	if got := resp.Header.Get("Location"); !strings.HasPrefix(got, "/login?next=") {
		t.Fatalf("location = %q", got)
	}
}

func TestCreatePost(t *testing.T) {
	srv, ts := newTestServer(t, testConfig(t))
	createUser(t, srv, "alice", "alice@example.com", "correct horse battery staple", "Alice")
	client := loginAs(t, ts.URL, "alice", "correct horse battery staple")
	csrf := cookieValue(t, client, ts.URL, "csrf")

	resp := postMultipart(t, client, ts.URL+"/posts/new", map[string]string{
		"csrf_token": csrf,
		"caption":    "A test frame",
		"alt_text":   "A blue and green square",
	}, "photo.jpg", testJPEG(t))
	body := bodyOf(t, resp)
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("status = %d body = %s", resp.StatusCode, body)
	}

	re := regexp.MustCompile(`^/posts/(\d+)$`)
	match := re.FindStringSubmatch(resp.Header.Get("Location"))
	if match == nil {
		t.Fatalf("location = %q", resp.Header.Get("Location"))
	}
	id, _ := strconv.ParseInt(match[1], 10, 64)
	post, err := srv.store.PostByID(t.Context(), id, 0)
	if err != nil {
		t.Fatal(err)
	}
	if post.Caption != "A test frame" || post.AltText != "A blue and green square" {
		t.Fatalf("post = %+v", post)
	}
	for _, rel := range []string{post.ImagePath, post.ThumbPath} {
		if _, err := os.Stat(filepath.Join(srv.cfg.MediaDir, filepath.FromSlash(rel))); err != nil {
			t.Fatalf("missing media file %s: %v", rel, err)
		}
	}
}

func TestCreatePostRejectsText(t *testing.T) {
	srv, ts := newTestServer(t, testConfig(t))
	createUser(t, srv, "alice", "alice@example.com", "correct horse battery staple", "Alice")
	client := loginAs(t, ts.URL, "alice", "correct horse battery staple")
	csrf := cookieValue(t, client, ts.URL, "csrf")

	resp := postMultipart(t, client, ts.URL+"/posts/new", map[string]string{
		"csrf_token": csrf,
		"caption":    "Not an image",
	}, "photo.jpg", []byte("not an image"))
	body := bodyOf(t, resp)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d body = %s", resp.StatusCode, body)
	}
	if !strings.Contains(body, "JPEG or PNG") {
		t.Fatalf("body missing image error: %s", body)
	}
	posts, err := srv.store.Explore(t.Context(), 0, store.Cursor{}, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(posts) != 0 {
		t.Fatalf("post created from text: %+v", posts)
	}
	if got := mediaFileCount(t, srv.cfg.MediaDir); got != 0 {
		t.Fatalf("media files created = %d", got)
	}
}

func TestCreatePostRejectsLargeFile(t *testing.T) {
	srv, ts := newTestServer(t, testConfig(t))
	createUser(t, srv, "alice", "alice@example.com", "correct horse battery staple", "Alice")
	client := loginAs(t, ts.URL, "alice", "correct horse battery staple")
	csrf := cookieValue(t, client, ts.URL, "csrf")

	resp := postMultipart(t, client, ts.URL+"/posts/new", map[string]string{
		"csrf_token": csrf,
		"caption":    "Too big",
	}, "big.jpg", bytes.Repeat([]byte("a"), (8<<20)+1))
	body := bodyOf(t, resp)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d body = %s", resp.StatusCode, body)
	}
	if !strings.Contains(body, "JPEG or PNG") {
		t.Fatalf("body missing image error: %s", body)
	}
	posts, err := srv.store.Explore(t.Context(), 0, store.Cursor{}, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(posts) != 0 {
		t.Fatalf("oversize post created: %+v", posts)
	}
	if got := mediaFileCount(t, srv.cfg.MediaDir); got != 0 {
		t.Fatalf("media files created = %d", got)
	}
}

func TestCreatePostRateLimit(t *testing.T) {
	srv, ts := newTestServer(t, testConfig(t))
	createUser(t, srv, "alice", "alice@example.com", "correct horse battery staple", "Alice")
	client := loginAs(t, ts.URL, "alice", "correct horse battery staple")
	csrf := cookieValue(t, client, ts.URL, "csrf")

	fields := map[string]string{"csrf_token": csrf, "caption": "nope"}
	for i := 0; i < 30; i++ {
		resp := postMultipart(t, client, ts.URL+"/posts/new", fields, "photo.jpg", []byte("not an image"))
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("attempt %d status = %d", i+1, resp.StatusCode)
		}
	}
	resp := postMultipart(t, client, ts.URL+"/posts/new", fields, "photo.jpg", []byte("not an image"))
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("31st status = %d", resp.StatusCode)
	}
	posts, err := srv.store.Explore(t.Context(), 0, store.Cursor{}, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(posts) != 0 {
		t.Fatalf("rate-limited post created: %+v", posts)
	}
}

func TestPostDetailIsPublic(t *testing.T) {
	srv, ts := newTestServer(t, testConfig(t))
	alice := createUser(t, srv, "alice", "alice@example.com", "correct horse battery staple", "Alice")
	id := createWebPost(t, srv, alice.ID, "A public caption")
	if _, err := srv.store.AddComment(t.Context(), id, alice.ID, "A public comment"); err != nil {
		t.Fatal(err)
	}

	resp, body := getBody(t, ts.Client(), fmt.Sprintf("%s/posts/%d", ts.URL, id))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	for _, want := range []string{"A public caption", "Alice", "@alice", "A public comment"} {
		if !strings.Contains(body, want) {
			t.Fatalf("detail missing %q: %s", want, body)
		}
	}
}

func TestDeletePostOwner(t *testing.T) {
	srv, ts := newTestServer(t, testConfig(t))
	alice := createUser(t, srv, "alice", "alice@example.com", "correct horse battery staple", "Alice")
	id := createWebPost(t, srv, alice.ID, "delete me")
	post, err := srv.store.PostByID(t.Context(), id, 0)
	if err != nil {
		t.Fatal(err)
	}
	writeWebPostFiles(t, srv, post)

	client := loginAs(t, ts.URL, "alice", "correct horse battery staple")
	csrf := cookieValue(t, client, ts.URL, "csrf")
	resp := postForm(t, client, fmt.Sprintf("%s/posts/%d/delete", ts.URL, id), url.Values{"csrf_token": {csrf}})
	resp.Body.Close()
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	if got := resp.Header.Get("Location"); got != "/users/alice" {
		t.Fatalf("location = %q", got)
	}
	if _, err := srv.store.PostByID(t.Context(), id, 0); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("post still present: %v", err)
	}
	for _, rel := range []string{post.ImagePath, post.ThumbPath} {
		if _, err := os.Stat(filepath.Join(srv.cfg.MediaDir, filepath.FromSlash(rel))); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("media file %s still present: %v", rel, err)
		}
	}
}

func TestDeletePostOtherUserForbidden(t *testing.T) {
	srv, ts := newTestServer(t, testConfig(t))
	alice := createUser(t, srv, "alice", "alice@example.com", "correct horse battery staple", "Alice")
	createUser(t, srv, "bob", "bob@example.com", "correct horse battery staple", "Bob")
	id := createWebPost(t, srv, alice.ID, "not yours")
	post, err := srv.store.PostByID(t.Context(), id, 0)
	if err != nil {
		t.Fatal(err)
	}
	writeWebPostFiles(t, srv, post)

	client := loginAs(t, ts.URL, "bob", "correct horse battery staple")
	csrf := cookieValue(t, client, ts.URL, "csrf")
	resp := postForm(t, client, fmt.Sprintf("%s/posts/%d/delete", ts.URL, id), url.Values{"csrf_token": {csrf}})
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	if _, err := srv.store.PostByID(t.Context(), id, 0); err != nil {
		t.Fatalf("post disappeared: %v", err)
	}
	for _, rel := range []string{post.ImagePath, post.ThumbPath} {
		if _, err := os.Stat(filepath.Join(srv.cfg.MediaDir, filepath.FromSlash(rel))); err != nil {
			t.Fatalf("media file %s missing: %v", rel, err)
		}
	}
}
