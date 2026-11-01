package web

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"pixelfeed/internal/config"
	"pixelfeed/internal/media"
	"pixelfeed/internal/testutil"
)

func testConfig(t *testing.T) config.Config {
	t.Helper()
	return config.Config{
		AppEnv:         "development",
		BaseURL:        "http://example.com",
		ListenAddr:     ":0",
		DatabaseURL:    "unused",
		MediaDir:       t.TempDir(),
		MaxUploadBytes: 8 << 20,
		SessionTTL:     time.Hour,
		LogLevel:       slog.LevelError,
		SignupsEnabled: true,
	}
}

func newTestServer(t *testing.T, cfg config.Config) (*Server, *httptest.Server) {
	t.Helper()
	st := testutil.DB(t)
	mp := media.New(cfg.MediaDir, cfg.MaxUploadBytes)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv, err := New(cfg, st, mp, logger)
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return srv, ts
}

func getBody(t *testing.T, client *http.Client, url string) (*http.Response, string) {
	t.Helper()
	resp, err := client.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp, string(body)
}

func TestLanding(t *testing.T) {
	_, ts := newTestServer(t, testConfig(t))
	resp, body := getBody(t, ts.Client(), ts.URL+"/")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	if !strings.Contains(body, "PixelFeed") {
		t.Fatalf("body missing wordmark: %s", body)
	}
	var csrf *http.Cookie
	for _, c := range resp.Cookies() {
		if c.Name == "csrf" {
			csrf = c
		}
	}
	if csrf == nil || csrf.Value == "" {
		t.Fatal("csrf cookie missing")
	}
}

func TestHealthz(t *testing.T) {
	_, ts := newTestServer(t, testConfig(t))
	resp, body := getBody(t, ts.Client(), ts.URL+"/healthz")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d body = %s", resp.StatusCode, body)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Fatalf("content type = %q", ct)
	}
	if !strings.Contains(body, `"status":"ok"`) {
		t.Fatalf("body = %s", body)
	}
}

func TestSecurityHeaders(t *testing.T) {
	_, ts := newTestServer(t, testConfig(t))
	resp, _ := getBody(t, ts.Client(), ts.URL+"/")
	for _, name := range []string{
		"X-Content-Type-Options",
		"Referrer-Policy",
		"X-Frame-Options",
		"Content-Security-Policy",
	} {
		if resp.Header.Get(name) == "" {
			t.Fatalf("missing %s", name)
		}
	}
}

func TestNotFound(t *testing.T) {
	_, ts := newTestServer(t, testConfig(t))
	resp, body := getBody(t, ts.Client(), ts.URL+"/nope")
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	if !strings.Contains(body, "Page not found") {
		t.Fatalf("body = %s", body)
	}
}

func TestStaticAsset(t *testing.T) {
	_, ts := newTestServer(t, testConfig(t))
	resp, body := getBody(t, ts.Client(), ts.URL+"/static/app.css")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/css") {
		t.Fatalf("content type = %q", ct)
	}
	if strings.TrimSpace(body) == "" {
		t.Fatal("empty css")
	}
}

func TestStaticDirectoryListingDisabled(t *testing.T) {
	_, ts := newTestServer(t, testConfig(t))
	resp, _ := getBody(t, ts.Client(), ts.URL+"/static/")
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status = %d", resp.StatusCode)
	}
}

func TestProdCookieNames(t *testing.T) {
	cfg := testConfig(t)
	cfg.AppEnv = "production"
	cfg.BaseURL = "https://example.com"
	_, ts := newTestServer(t, cfg)

	if got := csrfCookieName(cfg); got != "__Host-csrf" {
		t.Fatalf("csrf cookie = %q", got)
	}
	if got := sessionCookieName(cfg); got != "__Host-pixelfeed" {
		t.Fatalf("session cookie = %q", got)
	}

	resp, _ := getBody(t, ts.Client(), ts.URL+"/")
	var csrf *http.Cookie
	for _, c := range resp.Cookies() {
		if c.Name == "__Host-csrf" {
			csrf = c
		}
	}
	if csrf == nil {
		t.Fatal("production csrf cookie missing")
	}
	if !csrf.Secure {
		t.Fatal("production csrf cookie is not Secure")
	}
}

func TestCSRFRejectsPost(t *testing.T) {
	_, ts := newTestServer(t, testConfig(t))
	resp, err := ts.Client().Post(ts.URL+"/logout", "application/x-www-form-urlencoded", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("status = %d", resp.StatusCode)
	}
}
