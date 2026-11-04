package web

import (
	"net/http"
	"strings"
	"testing"
)

func TestMetrics(t *testing.T) {
	_, ts := newTestServer(t, testConfig(t))

	resp, _ := getBody(t, ts.Client(), ts.URL+"/explore")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("explore status = %d", resp.StatusCode)
	}

	resp, body := getBody(t, ts.Client(), ts.URL+"/metrics")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("metrics status = %d", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/plain") {
		t.Fatalf("content type = %q", ct)
	}
	for _, want := range []string{
		"pixelfeed_up 1",
		`pixelfeed_http_requests_total{method="GET",path="/explore",status="200"} 1`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("metrics missing %q:\n%s", want, body)
		}
	}
}
