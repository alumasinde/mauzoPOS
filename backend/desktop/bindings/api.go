package bindings

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"sync"
	"time"
)

// ErrOffline is returned when the API cannot be reached - callers then fall
// back to the local database.
var ErrOffline = errors.New("offline")

// apiError surfaces the server's error payload.
type apiError struct {
	msg    string
	status int
	code   string // the server's machine-readable error code
}

func (e *apiError) Error() string { return e.msg }

// refused reports a definitive rejection of the request itself (4xx other
// than auth, timeouts and rate limits) - retrying the same body cannot help.
func (e *apiError) refused() bool {
	switch e.status {
	case 401, 403, 408, 429:
		return false
	}
	return e.status >= 400 && e.status < 500
}

// request performs one API call; when the device is activated it attaches the
// bearer token. Network failures map to ErrOffline so callers can degrade to
// the local working set.
//
// Cashier-facing calls fail fast while the server is known to be down, so a
// dead network costs the cashier nothing (checkout queues offline at once).
func (a *App) request(method, path string, body any, out any) error {
	return a.do(a.http, true, method, path, body, out)
}

// requestLong is for background work - catalog download, outbox upload: the
// long timeout, and it always tries (a success is also what tells the
// cashier-facing calls that the server is back).
func (a *App) requestLong(method, path string, body any, out any) error {
	return a.do(a.httpLong, false, method, path, body, out)
}

// requestProbe always tries, with the normal timeout (heartbeat).
func (a *App) requestProbe(method, path string, body any, out any) error {
	return a.do(a.http, false, method, path, body, out)
}

func (a *App) do(client *http.Client, fastFail bool, method, path string, body any, out any) error {
	if fastFail && a.link.down() {
		return ErrOffline // the server was unreachable moments ago: fail fast
	}
	var rdr io.Reader
	if body != nil {
		buf, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rdr = bytes.NewReader(buf)
	}
	req, err := http.NewRequestWithContext(a.ctx, method, a.settings.APIBaseURL+path, rdr)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if a.token != "" {
		req.Header.Set("Authorization", "Bearer "+a.token)
	}
	res, err := client.Do(req)
	if err != nil {
		a.link.markDown()
		return ErrOffline
	}
	defer func() { _ = res.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 8<<20))
	if err != nil {
		a.link.markDown()
		return ErrOffline // the connection broke mid-response
	}
	a.link.markUp()
	if res.StatusCode >= 400 {
		var env struct {
			Error struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal(raw, &env) == nil && env.Error.Message != "" {
			return &apiError{msg: env.Error.Message, status: res.StatusCode, code: env.Error.Code}
		}
		return &apiError{msg: fmt.Sprintf("HTTP %d", res.StatusCode), status: res.StatusCode}
	}
	if out == nil || res.StatusCode == http.StatusNoContent {
		return nil
	}
	var env struct {
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		return err
	}
	return json.Unmarshal(env.Data, out)
}

// online reports whether the API is reachable right now. It always probes
// (it is how the till notices the server is back) and updates the fast-fail
// state the other calls use.
func (a *App) online() bool {
	ctx, cancel := context.WithTimeout(a.ctx, probeTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.settings.APIBaseURL+"/readyz", nil)
	if err != nil {
		return false
	}
	res, err := a.http.Do(req)
	if err != nil {
		a.link.markDown()
		return false
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 4096)) // lets the connection be reused
	_ = res.Body.Close()
	a.link.markUp()
	return res.StatusCode == http.StatusOK
}

// Network timing. A till on a dead network must never make the cashier wait
// for a long timeout on every action: connecting gives up after
// dialTimeout, and after one failure every call fails fast (and checkout
// queues offline) for downWindow, until the status probe sees the server.
const (
	dialTimeout  = 3 * time.Second
	probeTimeout = 4 * time.Second
	downWindow   = 20 * time.Second
	longTimeout  = 2 * time.Minute
)

// newHTTPClient builds a client with short connect timeouts and connection
// reuse (one TLS handshake, not one per call).
func newHTTPClient(timeout time.Duration) *http.Client {
	tr := &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           (&net.Dialer{Timeout: dialTimeout, KeepAlive: 30 * time.Second}).DialContext,
		TLSHandshakeTimeout:   5 * time.Second,
		ResponseHeaderTimeout: timeout,
		MaxIdleConns:          8,
		MaxIdleConnsPerHost:   4,
		IdleConnTimeout:       90 * time.Second,
		ForceAttemptHTTP2:     true,
	}
	return &http.Client{Timeout: timeout, Transport: tr}
}

// netState is the till's fast-fail switch (nil-safe: a zero App never
// fails fast).
type netState struct {
	mu    sync.Mutex
	until time.Time
}

func (n *netState) down() bool {
	if n == nil {
		return false
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	return time.Now().Before(n.until)
}

func (n *netState) markDown() {
	if n == nil {
		return
	}
	n.mu.Lock()
	n.until = time.Now().Add(downWindow)
	n.mu.Unlock()
}

func (n *netState) markUp() {
	if n == nil {
		return
	}
	n.mu.Lock()
	n.until = time.Time{}
	n.mu.Unlock()
}

// urlQuery escapes a query parameter.
func urlQuery(v string) string { return url.QueryEscape(v) }
