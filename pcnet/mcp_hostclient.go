package main

// Client of the host app's own remote API (RemoteApiServer on 127.0.0.1:8091, Bearer device token), the
// same API the PCDash Remote apps use. The MCP endpoint runs inside the host app, so it calls the API over
// loopback with the token of the "Claude" device that the app adds when "Let Claude control" is turned on.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"time"
)

const (
	hostTimeout     = 30 * time.Second
	maxHostResponse = 1 << 20
)

var (
	actionRe = regexp.MustCompile(`^(wake|sleep|hibernate|shutdown|restart|lock|logoff|abort)$`)
	pcIDRe   = regexp.MustCompile(`^[A-Za-z0-9_-]{1,24}$`)
)

// HostClient calls the host API. base and token are read on every call, so turning the feature off and on
// (a new token) takes effect at once.
type HostClient struct {
	httpClient *http.Client
	base       func() string
	token      func() string
	language   string
}

// NewLoopbackHostClient talks to the host API on 127.0.0.1:port, never through a proxy.
func NewLoopbackHostClient(port func() int, token func() string) *HostClient {
	return &HostClient{
		httpClient: &http.Client{Transport: &http.Transport{Proxy: nil}},
		base: func() string {
			p := port()
			if p <= 0 {
				p = 8091
			}
			return "http://" + net.JoinHostPort("127.0.0.1", strconv.Itoa(p))
		},
		token:    token,
		language: "vi",
	}
}

var errNoToken = errors.New("Claude access is turned off in the PCDash host app")

// HostError is a non-200 answer from the host.
type HostError struct {
	Status int
	Body   string
}

func (e *HostError) Error() string {
	switch e.Status {
	case http.StatusUnauthorized:
		return "the host app refused Claude's device token (was \"Claude\" removed from the paired devices?): turn \"Let Claude control\" off and on again"
	case http.StatusServiceUnavailable:
		return "the host is busy, try again in a moment"
	}
	return fmt.Sprintf("host answered HTTP %d: %s", e.Status, e.Body)
}

func (h *HostClient) do(ctx context.Context, method, path string, q url.Values) ([]byte, error) {
	tok := h.token()
	if tok == "" {
		return nil, errNoToken
	}
	target := h.base() + path
	if len(q) > 0 {
		target += "?" + q.Encode()
	}
	ctx, cancel := context.WithTimeout(ctx, hostTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, target, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	if h.language != "" {
		req.Header.Set("Accept-Language", h.language)
	}
	if method == http.MethodPost {
		req.ContentLength = 0
	}
	resp, err := h.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("the host app's API did not answer (is PCDash host running?): %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxHostResponse))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		b := string(body)
		if len(b) > 200 {
			b = b[:200]
		}
		return nil, &HostError{Status: resp.StatusCode, Body: b}
	}
	return body, nil
}
func pcQuery(pc string) (url.Values, error) {
	q := url.Values{}
	if pc != "" {
		if !pcIDRe.MatchString(pc) {
			return nil, errors.New("invalid pc id: use an id from list_pcs")
		}
		q.Set("pc", pc)
	}
	return q, nil
}

func (h *HostClient) PCs(ctx context.Context) ([]byte, error) {
	return h.do(ctx, http.MethodGet, "/v1/pcs", nil)
}

// Status is the host's quick probe of the PC (TCP ports on the LAN).
type PCStatus struct {
	Online     bool `json:"online"`
	Port       *int `json:"port"`
	RTTMs      int  `json:"rtt_ms"`
	Configured bool `json:"configured"`
}

func (h *HostClient) Status(ctx context.Context, pc string) (*PCStatus, []byte, error) {
	q, err := pcQuery(pc)
	if err != nil {
		return nil, nil, err
	}
	b, err := h.do(ctx, http.MethodGet, "/v1/status", q)
	if err != nil {
		return nil, nil, err
	}
	var s PCStatus
	if err := json.Unmarshal(b, &s); err != nil {
		return nil, b, fmt.Errorf("unexpected status reply: %w", err)
	}
	return &s, b, nil
}

func (h *HostClient) Metrics(ctx context.Context, pc string) ([]byte, error) {
	q, err := pcQuery(pc)
	if err != nil {
		return nil, err
	}
	return h.do(ctx, http.MethodGet, "/v1/metrics", q)
}

func (h *HostClient) History(ctx context.Context, pc string, minutes int) ([]byte, error) {
	q, err := pcQuery(pc)
	if err != nil {
		return nil, err
	}
	if minutes > 0 {
		q.Set("minutes", strconv.Itoa(minutes))
	}
	return h.do(ctx, http.MethodGet, "/v1/history", q)
}

func (h *HostClient) Quota(ctx context.Context, pc string, refresh bool) ([]byte, error) {
	q, err := pcQuery(pc)
	if err != nil {
		return nil, err
	}
	if refresh {
		q.Set("refresh", "1")
	}
	return h.do(ctx, http.MethodGet, "/v1/quota", q)
}

func (h *HostClient) Log(ctx context.Context, limit int) ([]byte, error) {
	q := url.Values{}
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	return h.do(ctx, http.MethodGet, "/v1/log", q)
}

// ActionResult is the host's answer to a power command.
type ActionResult struct {
	OK     bool   `json:"ok"`
	Action string `json:"action"`
	Detail string `json:"detail"`
}

func (h *HostClient) Action(ctx context.Context, pc, action string) (*ActionResult, error) {
	if !actionRe.MatchString(action) {
		return nil, errors.New("unknown action")
	}
	q, err := pcQuery(pc)
	if err != nil {
		return nil, err
	}
	b, err := h.do(ctx, http.MethodPost, "/v1/"+action, q)
	if err != nil {
		return nil, err
	}
	var r ActionResult
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, fmt.Errorf("unexpected reply to %s: %w", action, err)
	}
	return &r, nil
}
