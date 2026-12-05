package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
)

// ErrRealtimeAuth is returned (and the client stops reconnecting) when the server rejects the
// token on /ws. Agent task tokens (mat_…) are always rejected: /ws accepts only personal access
// tokens (mul_…) or session JWTs.
var ErrRealtimeAuth = errors.New("multica realtime: authentication rejected")

// Realtime is a reconnecting client for the server's /ws endpoint. Protocol: dial
// /ws?workspace_id=<uuid> (or workspace_slug), send {"type":"auth","payload":{"token":…}} as the
// first frame, expect {"type":"auth_ack"}; the server then pushes workspace, user and private
// member events automatically (no subscribe needed) and pings every 54 s.
type Realtime struct {
	cfg       Config
	token     string
	hc        *http.Client
	events    chan Event
	minDelay  time.Duration
	maxDelay  time.Duration
	authWait  time.Duration
	pingEvery time.Duration

	mu    sync.Mutex
	state string
	err   error
}

// RealtimeOption customises Realtime.
type RealtimeOption func(*Realtime)

// WithRealtimeHTTPClient sets the HTTP client used for the upgrade (tests use httptest's).
func WithRealtimeHTTPClient(hc *http.Client) RealtimeOption { return func(r *Realtime) { r.hc = hc } }

// WithBackoff sets the reconnect delay range (default 1s doubling to 30s, ±20% jitter, as the web client).
func WithBackoff(min, max time.Duration) RealtimeOption {
	return func(r *Realtime) { r.minDelay, r.maxDelay = min, max }
}

// WithRealtimeToken overrides the token sent in the auth frame (e.g. a mul_ PAT when the REST
// token is an agent task token).
func WithRealtimeToken(tok string) RealtimeOption { return func(r *Realtime) { r.token = tok } }

// NewRealtime builds the client; call Run to connect. Events() is buffered (1024); when the
// consumer falls behind, the oldest undelivered event is dropped and a ConnConnected resync
// marker is queued so the consumer refetches.
func NewRealtime(cfg Config, opts ...RealtimeOption) *Realtime {
	r := &Realtime{
		cfg: cfg, token: cfg.Token, hc: http.DefaultClient, events: make(chan Event, 1024),
		minDelay: time.Second, maxDelay: 30 * time.Second, authWait: 10 * time.Second,
		pingEvery: 25 * time.Second, state: "idle",
	}
	if cfg.RealtimeToken != "" {
		r.token = cfg.RealtimeToken
	}
	for _, o := range opts {
		o(r)
	}
	return r
}

// Events streams server events plus ConnConnected/ConnDisconnected markers.
func (r *Realtime) Events() <-chan Event { return r.events }

// State returns "idle", "connecting", "connected", "reconnecting" or "stopped", and the last error.
func (r *Realtime) State() (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.state, r.err
}

func (r *Realtime) setState(s string, err error) {
	r.mu.Lock()
	r.state, r.err = s, err
	r.mu.Unlock()
}

// WSURL derives the websocket URL from the server URL: http→ws, https→wss, path /ws.
func (r *Realtime) WSURL() (string, error) {
	u, err := url.Parse(r.cfg.ServerURL)
	if err != nil {
		return "", err
	}
	switch u.Scheme {
	case "https":
		u.Scheme = "wss"
	case "http":
		u.Scheme = "ws"
	default:
		return "", fmt.Errorf("realtime: unsupported scheme %q", u.Scheme)
	}
	u.Path = strings.TrimRight(u.Path, "/") + "/ws"
	q := url.Values{}
	if r.cfg.WorkspaceID != "" {
		q.Set("workspace_id", r.cfg.WorkspaceID)
	} else {
		q.Set("workspace_slug", r.cfg.WorkspaceSlug)
	}
	q.Set("client_platform", "tern-multica")
	u.RawQuery = q.Encode()
	return u.String(), nil
}

// Run connects and keeps reconnecting with backoff until ctx is done or auth is rejected.
// It closes Events() when it returns.
func (r *Realtime) Run(ctx context.Context) error {
	defer close(r.events)
	if TokenKind(r.token) == "mat" {
		r.setState("stopped", ErrRealtimeAuth)
		return fmt.Errorf("%w: agent task tokens (mat_) cannot use /ws; provide a personal access token (mul_)", ErrRealtimeAuth)
	}
	attempt := 0
	for {
		if attempt == 0 {
			r.setState("connecting", nil)
		} else {
			r.setState("reconnecting", r.err)
		}
		authed, err := r.session(ctx)
		if ctx.Err() != nil {
			r.setState("stopped", nil)
			return ctx.Err()
		}
		if errors.Is(err, ErrRealtimeAuth) {
			r.setState("stopped", err)
			return err
		}
		if authed {
			attempt = 0
		}
		// Also on a failed dial/auth before any ack, so the UI says "reconnecting" (with why)
		// instead of implying a live connection that never came up.
		r.emit(Event{Type: ConnDisconnected, Error: errString(err)})
		r.setState("reconnecting", err)
		delay := r.backoff(attempt)
		attempt++
		t := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			t.Stop()
			r.setState("stopped", nil)
			return ctx.Err()
		case <-t.C:
		}
	}
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// backoff is min(min*2^attempt, max) ±20%.
func (r *Realtime) backoff(attempt int) time.Duration {
	d := r.minDelay
	for i := 0; i < attempt && d < r.maxDelay; i++ {
		d *= 2
	}
	if d > r.maxDelay {
		d = r.maxDelay
	}
	j := 0.8 + 0.4*rand.Float64()
	return time.Duration(float64(d) * j)
}

func (r *Realtime) emit(e Event) {
	select {
	case r.events <- e:
		return
	default:
	}
	// Consumer is behind: drop the oldest event and ask for a resync.
	select {
	case <-r.events:
	default:
	}
	select {
	case r.events <- Event{Type: ConnConnected, Error: "event buffer overflow; resync"}:
	default:
	}
}

// session runs one connection; authed reports whether auth_ack was received.
func (r *Realtime) session(ctx context.Context) (authed bool, err error) {
	wsURL, err := r.WSURL()
	if err != nil {
		return false, err
	}
	conn, resp, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{HTTPClient: r.hc})
	if err != nil {
		if resp != nil && (resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden) {
			return false, fmt.Errorf("%w: upgrade %d", ErrRealtimeAuth, resp.StatusCode)
		}
		return false, fmt.Errorf("realtime dial: %w", err)
	}
	defer conn.CloseNow()
	conn.SetReadLimit(8 << 20)

	auth, _ := json.Marshal(map[string]any{"type": "auth", "payload": map[string]string{"token": r.token}})
	wctx, cancel := context.WithTimeout(ctx, r.authWait)
	err = conn.Write(wctx, websocket.MessageText, auth)
	cancel()
	if err != nil {
		return false, fmt.Errorf("realtime auth write: %w", err)
	}
	actx, cancel := context.WithTimeout(ctx, r.authWait)
	_, data, err := conn.Read(actx)
	cancel()
	if err != nil {
		return false, fmt.Errorf("realtime auth read: %w", err)
	}
	var first Event
	if err := json.Unmarshal(data, &first); err != nil {
		return false, fmt.Errorf("realtime auth: bad frame: %w", err)
	}
	if first.Type != "auth_ack" {
		if first.Error != "" {
			return false, fmt.Errorf("%w: %s", ErrRealtimeAuth, first.Error)
		}
		return false, fmt.Errorf("realtime auth: unexpected frame %q", first.Type)
	}
	r.setState("connected", nil)
	r.emit(Event{Type: ConnConnected})

	// App-level keepalive so dead TCP connections are noticed between server pings;
	// control-frame pongs are answered by the library while Read is pending.
	sctx, stop := context.WithCancel(ctx)
	defer stop()
	go func() {
		t := time.NewTicker(r.pingEvery)
		defer t.Stop()
		for {
			select {
			case <-sctx.Done():
				return
			case <-t.C:
				pctx, c := context.WithTimeout(sctx, 10*time.Second)
				_ = conn.Write(pctx, websocket.MessageText, []byte(`{"type":"ping"}`))
				c()
			}
		}
	}()
	for {
		_, data, err := conn.Read(ctx)
		if err != nil {
			return true, err
		}
		ev, ok := ParseFrame(data)
		if !ok {
			continue
		}
		r.emit(ev)
	}
}

// ParseFrame decodes one server frame; control frames (pong, *_ack) are filtered out.
func ParseFrame(data []byte) (Event, bool) {
	var ev Event
	if err := json.Unmarshal(data, &ev); err != nil {
		return Event{}, false
	}
	switch ev.Type {
	case "", "pong", "auth_ack", "subscribe_ack", "unsubscribe_ack", "subscribe_error", "unsubscribe_error":
		return Event{}, false
	}
	return ev, true
}
