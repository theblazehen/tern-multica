package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Client is the single place every Multica REST call goes through. It is safe for concurrent use.
type Client struct {
	cfg        Config
	base       *url.URL
	hc         *http.Client
	maxRetries int           // retries for 429/503 on idempotent requests
	maxWait    time.Duration // cap for one Retry-After wait
	userAgent  string
	sleep      func(context.Context, time.Duration) error
}

// Option customises a Client.
type Option func(*Client)

// WithTransport swaps the network: fixture.Replay and httptest servers plug in here.
func WithTransport(rt http.RoundTripper) Option {
	return func(c *Client) { c.hc = &http.Client{Transport: rt, Timeout: c.hc.Timeout} }
}

// WithHTTPClient replaces the whole http.Client.
func WithHTTPClient(hc *http.Client) Option { return func(c *Client) { c.hc = hc } }

// WithRetries sets how often a rate-limited (429/503) idempotent request is retried and the
// longest single Retry-After the client is willing to sleep (longer waits return ErrRateLimited).
func WithRetries(n int, maxWait time.Duration) Option {
	return func(c *Client) { c.maxRetries, c.maxWait = n, maxWait }
}

// WithUserAgent sets the User-Agent header.
func WithUserAgent(ua string) Option { return func(c *Client) { c.userAgent = ua } }

// New builds a client. cfg.ServerURL must be an absolute http(s) URL.
func New(cfg Config, opts ...Option) (*Client, error) {
	u, err := url.Parse(strings.TrimRight(cfg.ServerURL, "/"))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("invalid Multica server URL %q", cfg.ServerURL)
	}
	c := &Client{
		cfg:        cfg,
		base:       u,
		hc:         &http.Client{Timeout: 30 * time.Second},
		maxRetries: 2,
		maxWait:    30 * time.Second,
		userAgent:  "tern-multica",
		sleep:      sleepCtx,
	}
	for _, o := range opts {
		o(c)
	}
	return c, nil
}

// Config returns the client's config (the token is still inside; do not log it).
func (c *Client) Config() Config { return c.cfg }

// WorkspaceID is the workspace UUID this client is scoped to ("" when only a slug was given).
func (c *Client) WorkspaceID() string { return c.cfg.WorkspaceID }

// URL resolves an API path (e.g. an attachment download path) against the server.
func (c *Client) URL(path string, q url.Values) string {
	u := *c.base
	u.Path = strings.TrimRight(u.Path, "/") + path
	if len(q) > 0 {
		u.RawQuery = q.Encode()
	}
	return u.String()
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// Do performs one request: body (if non-nil) is JSON-encoded, a 2xx JSON response is decoded
// into out (if non-nil). Non-2xx returns *Error. GET/PUT/DELETE are retried on 429/503 honouring
// Retry-After; POST/PATCH are never retried.
func (c *Client) Do(ctx context.Context, method, path string, q url.Values, body, out any) error {
	return c.DoWithHeaders(ctx, method, path, q, nil, body, out)
}

// DoWithHeaders is Do with extra request headers (e.g. Idempotency-Key).
func (c *Client) DoWithHeaders(ctx context.Context, method, path string, q url.Values, hdr http.Header, body, out any) error {
	var payload []byte
	if body != nil {
		var err error
		if payload, err = json.Marshal(body); err != nil {
			return fmt.Errorf("encode %s %s: %w", method, path, err)
		}
	}
	idempotent := method == http.MethodGet || method == http.MethodPut || method == http.MethodDelete || method == http.MethodHead
	for attempt := 0; ; attempt++ {
		raw, err := c.roundTrip(ctx, method, path, q, hdr, payload)
		if err == nil {
			if out == nil || len(bytes.TrimSpace(raw)) == 0 {
				return nil
			}
			if err := json.Unmarshal(raw, out); err != nil {
				return fmt.Errorf("decode %s %s: %w", method, path, err)
			}
			return nil
		}
		apiErr, ok := err.(*Error)
		if !ok || !idempotent || attempt >= c.maxRetries ||
			(apiErr.Status != http.StatusTooManyRequests && apiErr.Status != http.StatusServiceUnavailable) {
			return err
		}
		wait := apiErr.RetryAfter
		if wait == 0 {
			wait = time.Duration(1<<attempt) * time.Second
		}
		if wait > c.maxWait {
			return err
		}
		if serr := c.sleep(ctx, wait); serr != nil {
			return serr
		}
	}
}

// GetRaw fetches a path and returns the raw 2xx body (the recorder uses this).
func (c *Client) GetRaw(ctx context.Context, path string, q url.Values) ([]byte, error) {
	return c.roundTrip(ctx, http.MethodGet, path, q, nil, nil)
}

func (c *Client) roundTrip(ctx context.Context, method, path string, q url.Values, hdr http.Header, payload []byte) ([]byte, error) {
	var rd io.Reader
	if payload != nil {
		rd = bytes.NewReader(payload)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.URL(path, q), rd)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.cfg.Token)
	if c.cfg.WorkspaceID != "" {
		req.Header.Set("X-Workspace-ID", c.cfg.WorkspaceID)
	} else if c.cfg.WorkspaceSlug != "" {
		req.Header.Set("X-Workspace-Slug", c.cfg.WorkspaceSlug)
	}
	req.Header.Set("Accept", "application/json")
	for k, vs := range hdr {
		for _, v := range vs {
			req.Header.Add(k, v)
		}
	}
	if c.userAgent != "" {
		req.Header.Set("User-Agent", c.userAgent)
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		return nil, fmt.Errorf("multica %s %s: %w", method, path, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return nil, fmt.Errorf("multica %s %s: read body: %w", method, path, err)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, newError(method, path, resp, raw)
	}
	return raw, nil
}

func (c *Client) get(ctx context.Context, path string, q url.Values, out any) error {
	return c.Do(ctx, http.MethodGet, path, q, nil, out)
}
func (c *Client) post(ctx context.Context, path string, body, out any) error {
	return c.Do(ctx, http.MethodPost, path, nil, body, out)
}
func (c *Client) put(ctx context.Context, path string, body, out any) error {
	return c.Do(ctx, http.MethodPut, path, nil, body, out)
}
func (c *Client) patch(ctx context.Context, path string, body, out any) error {
	return c.Do(ctx, http.MethodPatch, path, nil, body, out)
}
func (c *Client) del(ctx context.Context, path string, body, out any) error {
	return c.Do(ctx, http.MethodDelete, path, nil, body, out)
}

// esc escapes one path segment.
func esc(s string) string { return url.PathEscape(s) }
