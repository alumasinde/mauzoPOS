package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func clientOf(t *testing.T, trusted []string, remote string, headers map[string]string) string {
	t.Helper()
	var got string
	h := ClientIP(trusted)(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { got = r.RemoteAddr }))
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.RemoteAddr = remote
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	h.ServeHTTP(httptest.NewRecorder(), req)
	return got
}

func TestClientIP(t *testing.T) {
	trusted := []string{"172.18.0.0/16", "10.0.0.5"}
	cases := []struct {
		name, remote string
		headers      map[string]string
		want         string
	}{
		{"proxy forwards the client", "172.18.0.3:5000", map[string]string{"X-Forwarded-For": "41.90.1.2"}, "41.90.1.2:0"},
		{"spoofed first hop is skipped", "172.18.0.3:5000",
			map[string]string{"X-Forwarded-For": "1.1.1.1, 41.90.1.2, 10.0.0.5"}, "41.90.1.2:0"},
		{"x-real-ip fallback", "10.0.0.5:80", map[string]string{"X-Real-IP": "197.248.0.9"}, "197.248.0.9:0"},
		{"untrusted peer keeps its address", "41.90.1.2:7000", map[string]string{"X-Forwarded-For": "8.8.8.8"}, "41.90.1.2:7000"},
		{"garbage header is ignored", "172.18.0.3:5000", map[string]string{"X-Forwarded-For": "evil"}, "172.18.0.3:5000"},
	}
	for _, c := range cases {
		if got := clientOf(t, trusted, c.remote, c.headers); got != c.want {
			t.Errorf("%s: got %s want %s", c.name, got, c.want)
		}
	}
	if got := clientOf(t, nil, "172.18.0.3:5000", map[string]string{"X-Forwarded-For": "8.8.8.8"}); got != "172.18.0.3:5000" {
		t.Errorf("no trusted proxies: %s", got)
	}
}
