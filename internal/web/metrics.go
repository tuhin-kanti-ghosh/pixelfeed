package web

import (
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
)

type metricKey struct {
	method string
	route  string
	status int
}

type requestMetrics struct {
	counters map[metricKey]uint64
	inFlight atomic.Int64
	muSync   sync.Mutex
}

func newRequestMetrics() *requestMetrics {
	return &requestMetrics{counters: make(map[metricKey]uint64)}
}

func (m *requestMetrics) Record(method, route string, status int) {
	m.muSync.Lock()
	m.counters[metricKey{method: method, route: route, status: status}]++
	m.muSync.Unlock()
}

func (m *requestMetrics) Render() string {
	m.muSync.Lock()
	counters := make(map[metricKey]uint64, len(m.counters))
	for k, v := range m.counters {
		counters[k] = v
	}
	m.muSync.Unlock()

	keys := make([]metricKey, 0, len(counters))
	for k := range counters {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].method != keys[j].method {
			return keys[i].method < keys[j].method
		}
		if keys[i].route != keys[j].route {
			return keys[i].route < keys[j].route
		}
		return keys[i].status < keys[j].status
	})

	var b strings.Builder
	b.WriteString("# HELP pixelfeed_up Whether the app is serving metrics.\n")
	b.WriteString("# TYPE pixelfeed_up gauge\n")
	b.WriteString("pixelfeed_up 1\n")
	b.WriteString("# HELP pixelfeed_http_requests_total Total HTTP requests by method, route, and status.\n")
	b.WriteString("# TYPE pixelfeed_http_requests_total counter\n")
	for _, k := range keys {
		fmt.Fprintf(&b, "pixelfeed_http_requests_total{method=%q,path=%q,status=%q} %d\n",
			k.method, k.route, fmt.Sprint(k.status), counters[k])
	}
	b.WriteString("# HELP pixelfeed_http_requests_in_flight Requests currently being served.\n")
	b.WriteString("# TYPE pixelfeed_http_requests_in_flight gauge\n")
	fmt.Fprintf(&b, "pixelfeed_http_requests_in_flight %d\n", m.inFlight.Load())
	return b.String()
}

func (s *Server) metricsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.metrics.inFlight.Add(1)
		rec := &statusRecorder{ResponseWriter: w}
		next.ServeHTTP(rec, r)
		s.metrics.inFlight.Add(-1)

		status := rec.status
		if status == 0 {
			status = http.StatusOK
		}
		path := r.Pattern
		if path == "" {
			path = "unmatched"
		}
		// Normalize to a stable label like /posts/{id}.
		path = normalizeRoutePattern(path)
		s.metrics.Record(r.Method, path, status)
	})
}

func normalizeRoutePattern(pattern string) string {
	// Patterns look like "GET /posts/{id}" or "/". Keep only the path part.
	if i := strings.Index(pattern, " "); i >= 0 {
		return pattern[i+1:]
	}
	return pattern
}

func (s *Server) handleMetrics(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	_, _ = w.Write([]byte(s.metrics.Render()))
}
