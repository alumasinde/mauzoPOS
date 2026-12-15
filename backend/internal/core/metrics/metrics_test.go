package metrics

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
)

func TestMetricsByRoutePattern(t *testing.T) {
	m := New("1.2.3")
	m.Register(Gauge{Name: "mauzo_test_gauge", Help: "x", Collect: func(context.Context) ([]Sample, error) {
		return []Sample{{Labels: map[string]string{"state": `a"b`}, Value: 7}}, nil
	}})
	m.Register(Gauge{Name: "mauzo_broken", Help: "y", Collect: func(context.Context) ([]Sample, error) {
		return nil, errors.New("db down")
	}})
	r := chi.NewRouter()
	r.Use(m.Middleware)
	r.Get("/sales/{id}", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(404) })
	r.Get("/metrics", m.Handler("s3cret").ServeHTTP)
	for _, id := range []string{"1", "2", "3"} {
		r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/sales/"+id, nil))
	}
	r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/nope", nil))

	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("metrics without token: %d", rec.Code)
	}
	req := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	req.Header.Set("Authorization", "Bearer s3cret")
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	body := rec.Body.String()
	for _, want := range []string{
		`http_requests_total{method="GET",route="/sales/{id}",status="4xx"} 3`,
		`route="unmatched"`,
		`http_request_duration_seconds_bucket{le="+Inf",method="GET",route="/sales/{id}"} 3`,
		`mauzo_build_info{version="1.2.3"} 1`,
		`mauzo_test_gauge{state="a\"b"} 7`,
		`mauzo_scrape_errors 1`,
		"# TYPE go_goroutines gauge",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q in\n%s", want, body)
		}
	}
	if strings.Contains(body, `/sales/1"`) {
		t.Error("raw path leaked into labels")
	}
}
