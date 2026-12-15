package etims

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"
)

// KRA OSCU base URLs (OSCU specification v2.0).
const (
	SandboxURL    = "https://etims-api-sbx.kra.go.ke/etims-api"
	ProductionURL = "https://etims-api.kra.go.ke/etims-api"
)

// Result codes the integration acts on (OSCU spec §4.17/4.18).
const (
	ResultOK          = "000"
	ResultNoData      = "001"
	ResultNoHeader    = "900"
	ResultBadDevice   = "901"
	ResultInstalled   = "902"
	ResultOnlyOSCU    = "903"
	ResultParamError  = "910"
	ResultDuplicate   = "994"
	ResultServerError = "999"
)

// callTimeout bounds one KRA call. KRA's own guidance is to resend on
// timeout; an unanswered call is treated as "outcome unknown".
const callTimeout = 20 * time.Second

// Envelope is every OSCU response.
type Envelope struct {
	ResultCd  string          `json:"resultCd"`
	ResultMsg string          `json:"resultMsg"`
	ResultDt  string          `json:"resultDt"`
	Data      json.RawMessage `json:"data"`
}

// Kind classifies an outcome for the queue.
type Kind int

const (
	// Accepted means KRA processed the request (000, or 001 for searches).
	Accepted Kind = iota
	// Unknown means no reliable answer (network, timeout, 5xx, 999). The same
	// request must be sent again - for an invoice, with the same number.
	Unknown
	// Duplicate means KRA already holds this invoice number (994).
	Duplicate
	// DeviceProblem means the device/communication key is not valid (900-903).
	DeviceProblem
	// Rejected means KRA refused the data; resending the same body cannot help.
	Rejected
)

// Error is a failed OSCU call.
type Error struct {
	Kind Kind
	Code string // KRA result code, "" for transport failures
	Msg  string
}

func (e *Error) Error() string {
	if e.Code != "" {
		return fmt.Sprintf("KRA %s: %s", e.Code, e.Msg)
	}
	return e.Msg
}

// KindOf returns the classification of err (Accepted for nil).
func KindOf(err error) Kind {
	if err == nil {
		return Accepted
	}
	var e *Error
	if errors.As(err, &e) {
		return e.Kind
	}
	return Unknown
}

// Client talks to one OSCU endpoint.
type Client struct {
	base string
	http *http.Client
}

// NewClient builds a client for a base URL.
func NewClient(base string) *Client {
	tr := &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           (&net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: callTimeout,
		MaxIdleConnsPerHost:   4,
		IdleConnTimeout:       90 * time.Second,
	}
	return &Client{base: strings.TrimRight(base, "/"), http: &http.Client{Timeout: callTimeout, Transport: tr}}
}

// Auth is the device identity sent with every call after initialisation.
type Auth struct {
	TIN    string
	BhfID  string
	CmcKey string
}

// Call posts body to /path and decodes data into out. The device identity
// is sent both as headers (what KRA's servers read; "900 no header
// information" otherwise) and in the body (what the specification lists).
// The returned envelope is the raw answer, kept for the audit trail.
func (c *Client) Call(ctx context.Context, path string, a Auth, body map[string]any, out any) (Envelope, []byte, error) {
	if body == nil {
		body = map[string]any{}
	}
	body["tin"], body["bhfId"] = a.TIN, a.BhfID
	if a.CmcKey != "" {
		body["cmcKey"] = a.CmcKey
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return Envelope{}, nil, &Error{Kind: Rejected, Msg: "encode request: " + err.Error()}
	}
	// The call gets its own timeout: a caller giving up (a till that stopped
	// waiting) must not cut a request KRA may already be processing.
	cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), callTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(cctx, http.MethodPost, c.base+"/"+strings.TrimLeft(path, "/"), bytes.NewReader(raw))
	if err != nil {
		return Envelope{}, raw, &Error{Kind: Rejected, Msg: err.Error()}
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("tin", a.TIN)
	req.Header.Set("bhfId", a.BhfID)
	if a.CmcKey != "" {
		req.Header.Set("cmcKey", a.CmcKey)
	}
	res, err := c.http.Do(req)
	if err != nil {
		return Envelope{}, raw, &Error{Kind: Unknown, Msg: "KRA eTIMS unreachable: " + err.Error()}
	}
	defer func() { _ = res.Body.Close() }()
	respBody, err := io.ReadAll(io.LimitReader(res.Body, 32<<20))
	if err != nil {
		return Envelope{}, raw, &Error{Kind: Unknown, Msg: "reading KRA response: " + err.Error()}
	}
	var env Envelope
	if jerr := json.Unmarshal(respBody, &env); jerr != nil || env.ResultCd == "" {
		if res.StatusCode >= 500 || res.StatusCode == 429 {
			return env, raw, &Error{Kind: Unknown, Msg: fmt.Sprintf("KRA eTIMS returned HTTP %d", res.StatusCode)}
		}
		return env, raw, &Error{Kind: Unknown, Msg: fmt.Sprintf("unexpected KRA response (HTTP %d): %.200s", res.StatusCode, respBody)}
	}
	if kerr := classify(env); kerr != nil {
		return env, raw, kerr
	}
	if out != nil && len(env.Data) > 0 && string(env.Data) != "null" {
		if err := json.Unmarshal(env.Data, out); err != nil {
			return env, raw, &Error{Kind: Unknown, Code: env.ResultCd, Msg: "decoding KRA data: " + err.Error()}
		}
	}
	return env, raw, nil
}

func classify(env Envelope) error {
	msg := strings.TrimSpace(env.ResultMsg)
	if msg == "" {
		msg = "no message"
	}
	switch env.ResultCd {
	case ResultOK, ResultNoData:
		return nil
	case ResultDuplicate:
		return &Error{Kind: Duplicate, Code: env.ResultCd, Msg: msg}
	case ResultNoHeader, ResultBadDevice, ResultInstalled, ResultOnlyOSCU:
		return &Error{Kind: DeviceProblem, Code: env.ResultCd, Msg: msg}
	case ResultServerError, "", "894", "896", "899":
		return &Error{Kind: Unknown, Code: env.ResultCd, Msg: msg}
	}
	return &Error{Kind: Rejected, Code: env.ResultCd, Msg: msg}
}
