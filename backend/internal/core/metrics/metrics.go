// Package metrics serves Prometheus-format metrics for the API: HTTP traffic
// by route, database pool, Go runtime and gauges the app registers (sync
// backlog). It is written against the plain text exposition format, so it
// needs no client library.
package metrics

import (
	"context"
	"crypto/subtle"
	"fmt"
	"io"
	"math"
	"net/http"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/go-chi/chi/v5"
	chimw "github.com/go-chi/chi/v5/middleware"
)

// Buckets are the request-duration histogram bounds, in seconds.
var Buckets = []float64{0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10}

// Sample is one value of a gauge collected at scrape time.
type Sample struct {
	Labels map[string]string
	Value  float64
}

// Gauge is collected when /metrics is scraped.
type Gauge struct {
	Name, Help string
	Collect    func(ctx context.Context) ([]Sample, error)
}

type reqKey struct{ method, route, status string }
type durKey struct{ method, route string }

type histogram struct {
	counts []uint64 // per bucket, cumulative at write time
	sum    float64
	n      uint64
}

// Registry holds the metrics of one process.
type Registry struct {
	version  string
	started  time.Time
	inFlight atomic.Int64

	mu       sync.Mutex
	requests map[reqKey]uint64
	duration map[durKey]*histogram
	gauges   []Gauge
}

// New returns an empty registry for a build version.
func New(version string) *Registry {
	return &Registry{version: version, started: time.Now(),
		requests: map[reqKey]uint64{}, duration: map[durKey]*histogram{}}
}

// Register adds a scrape-time gauge.
func (m *Registry) Register(g Gauge) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.gauges = append(m.gauges, g)
}

// Middleware records every request by method, route pattern and status
// class. The route is chi's pattern (/api/v1/t/sales/{id}), never the raw
// path, so ids cannot blow up the number of series.
func (m *Registry) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		m.inFlight.Add(1)
		ww := chimw.NewWrapResponseWriter(w, r.ProtoMajor)
		defer func() {
			m.inFlight.Add(-1)
			status := ww.Status()
			if status == 0 {
				status = http.StatusOK
			}
			route := "unmatched"
			if rc := chi.RouteContext(r.Context()); rc != nil && rc.RoutePattern() != "" {
				route = rc.RoutePattern()
			}
			m.observe(r.Method, route, status, time.Since(start))
		}()
		next.ServeHTTP(ww, r)
	})
}

func (m *Registry) observe(method, route string, status int, d time.Duration) {
	class := strconv.Itoa(status/100) + "xx"
	m.mu.Lock()
	defer m.mu.Unlock()
	m.requests[reqKey{method, route, class}]++
	k := durKey{method, route}
	h := m.duration[k]
	if h == nil {
		h = &histogram{counts: make([]uint64, len(Buckets))}
		m.duration[k] = h
	}
	secs := d.Seconds()
	for i, b := range Buckets {
		if secs <= b {
			h.counts[i]++
		}
	}
	h.sum += secs
	h.n++
}

// Handler serves /metrics. With a token set, the scraper must send
// "Authorization: Bearer <token>".
func (m *Registry) Handler(token string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if token != "" {
			got := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
			if subtle.ConstantTimeCompare([]byte(got), []byte(token)) != 1 {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
		}
		w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		defer cancel()
		m.Write(ctx, w)
	})
}

// Write renders every metric in the text exposition format.
func (m *Registry) Write(ctx context.Context, w io.Writer) {
	p := &printer{w: w}

	p.head("mauzo_build_info", "Build version of the running API.", "gauge")
	p.line("mauzo_build_info", map[string]string{"version": m.version}, 1)
	p.head("process_start_time_seconds", "Start time of the process since the Unix epoch.", "gauge")
	p.line("process_start_time_seconds", nil, float64(m.started.Unix()))

	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	p.head("go_goroutines", "Number of goroutines.", "gauge")
	p.line("go_goroutines", nil, float64(runtime.NumGoroutine()))
	p.head("go_memstats_heap_alloc_bytes", "Bytes of allocated heap objects.", "gauge")
	p.line("go_memstats_heap_alloc_bytes", nil, float64(ms.HeapAlloc))
	p.head("go_memstats_sys_bytes", "Bytes obtained from the OS.", "gauge")
	p.line("go_memstats_sys_bytes", nil, float64(ms.Sys))
	p.head("go_gc_cycles_total", "Completed GC cycles.", "counter")
	p.line("go_gc_cycles_total", nil, float64(ms.NumGC))

	p.head("http_requests_in_flight", "Requests being served.", "gauge")
	p.line("http_requests_in_flight", nil, float64(m.inFlight.Load()))

	m.mu.Lock()
	reqs := make([]reqKey, 0, len(m.requests))
	for k := range m.requests {
		reqs = append(reqs, k)
	}
	sort.Slice(reqs, func(i, j int) bool {
		a, b := reqs[i], reqs[j]
		return a.route+a.method+a.status < b.route+b.method+b.status
	})
	p.head("http_requests_total", "HTTP requests by method, route and status class.", "counter")
	for _, k := range reqs {
		p.line("http_requests_total", map[string]string{"method": k.method, "route": k.route, "status": k.status},
			float64(m.requests[k]))
	}
	durs := make([]durKey, 0, len(m.duration))
	for k := range m.duration {
		durs = append(durs, k)
	}
	sort.Slice(durs, func(i, j int) bool { return durs[i].route+durs[i].method < durs[j].route+durs[j].method })
	p.head("http_request_duration_seconds", "HTTP request latency by method and route.", "histogram")
	for _, k := range durs {
		h := m.duration[k]
		for i, b := range Buckets {
			p.line("http_request_duration_seconds_bucket",
				map[string]string{"method": k.method, "route": k.route, "le": fmtFloat(b)}, float64(h.counts[i]))
		}
		p.line("http_request_duration_seconds_bucket",
			map[string]string{"method": k.method, "route": k.route, "le": "+Inf"}, float64(h.n))
		p.line("http_request_duration_seconds_sum", map[string]string{"method": k.method, "route": k.route}, h.sum)
		p.line("http_request_duration_seconds_count", map[string]string{"method": k.method, "route": k.route}, float64(h.n))
	}
	gauges := append([]Gauge(nil), m.gauges...)
	m.mu.Unlock()

	for _, g := range gauges {
		samples, err := g.Collect(ctx)
		p.head(g.Name, g.Help, "gauge")
		if err != nil {
			p.failed++ // a failed collector drops its samples; the scrape still succeeds
			continue
		}
		for _, s := range samples {
			p.line(g.Name, s.Labels, s.Value)
		}
	}
	p.head("mauzo_scrape_errors", "Collectors that failed in this scrape.", "gauge")
	p.line("mauzo_scrape_errors", nil, float64(p.failed))
}

type printer struct {
	w      io.Writer
	failed int
}

func (p *printer) head(name, help, kind string) {
	_, _ = fmt.Fprintf(p.w, "# HELP %s %s\n# TYPE %s %s\n", name, help, name, kind)
}

func (p *printer) line(name string, labels map[string]string, v float64) {
	if len(labels) == 0 {
		_, _ = fmt.Fprintf(p.w, "%s %s\n", name, fmtFloat(v))
		return
	}
	keys := make([]string, 0, len(labels))
	for k := range labels {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, len(keys))
	for i, k := range keys {
		parts[i] = k + `="` + escape(labels[k]) + `"`
	}
	_, _ = fmt.Fprintf(p.w, "%s{%s} %s\n", name, strings.Join(parts, ","), fmtFloat(v))
}

func escape(s string) string {
	return strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`).Replace(s)
}

func fmtFloat(v float64) string {
	switch {
	case math.IsInf(v, 1):
		return "+Inf"
	case math.IsNaN(v):
		return "NaN"
	}
	return strconv.FormatFloat(v, 'g', -1, 64)
}
