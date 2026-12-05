package auth

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
)

// Options configure a browser sign-in.
type Options struct {
	ServerURL string // the Multica API (POST /api/tokens, GET /api/me)
	AppURL    string // the Multica web app (its /login page); not the API
	// CallbackHost is --callback-host: "" lets ResolveCallbackBinding decide (loopback for a public app).
	CallbackHost string
	// HTTPClient talks to the API (default: 30 s timeout).
	HTTPClient *http.Client
	// Hostname names the minted token "tern-multica (<hostname>)" (default os.Hostname()).
	Hostname string
	// Timeout bounds the wait for the browser (default Timeout, 5 minutes).
	Timeout time.Duration
	// DetectOutbound reports this machine's LAN address towards the server (default DetectOutboundIP).
	DetectOutbound func(string) net.IP
}

// User is who a token belongs to, for display.
type User struct {
	Name  string `json:"name"`
	Email string `json:"email"`
}

// Display is "Name (email)", or whichever of the two is known.
func (u User) Display() string {
	switch {
	case u.Name != "" && u.Email != "":
		return u.Name + " (" + u.Email + ")"
	case u.Name != "":
		return u.Name
	case u.Email != "":
		return u.Email
	}
	return "your account"
}

// Credential is the result of a sign-in: a verified personal access token for ServerURL.
type Credential struct {
	ServerURL string
	AppURL    string
	Token     string // mul_…; never print or log it
	User      User
}

// ErrTimeout is a browser sign-in that got no callback in time.
var ErrTimeout = errors.New("timed out waiting for the browser sign-in")

// Flow is one browser sign-in in progress: a listener on this machine waiting for the web app to send the
// browser back with a session token. Start it, show LoginURL (and open it), then Wait.
type Flow struct {
	opts     Options
	loginURL string
	host     string
	port     int
	state    string
	deadline time.Time

	ln  net.Listener
	srv *http.Server

	jwt     chan string
	served  chan error    // Serve failed
	done    chan struct{} // closed by Close
	mu      sync.Mutex
	used    bool
	closing sync.Once
}

// Start binds the callback listener (tcp4, 127.0.0.1:0, or 0.0.0.0:0 for a LAN callback host), makes a random
// state and builds the login URL <app>/login?cli_callback=<http://host:port/callback>&cli_state=<state>. The
// flow ends at Wait's return, on Close, or when ctx is done.
func Start(ctx context.Context, o Options) (*Flow, error) {
	o.ServerURL = strings.TrimRight(strings.TrimSpace(o.ServerURL), "/")
	o.AppURL = strings.TrimRight(strings.TrimSpace(o.AppURL), "/")
	if err := checkHTTPURL("server", o.ServerURL); err != nil {
		return nil, err
	}
	if err := checkHTTPURL("web app", o.AppURL); err != nil {
		return nil, err
	}
	if o.HTTPClient == nil {
		o.HTTPClient = &http.Client{Timeout: 30 * time.Second}
	}
	if o.Timeout <= 0 {
		o.Timeout = Timeout
	}
	if o.DetectOutbound == nil {
		o.DetectOutbound = DetectOutboundIP
	}
	if o.Hostname == "" {
		o.Hostname, _ = os.Hostname()
		if o.Hostname == "" {
			o.Hostname = "unknown"
		}
	}
	host, bind, err := ResolveCallbackBinding(o.CallbackHost, o.ServerURL, o.AppURL, o.DetectOutbound)
	if err != nil {
		return nil, err
	}
	// tcp4: the callback host is localhost or an IPv4 literal, and a bare "tcp" can be IPv6-only on macOS.
	ln, err := net.Listen("tcp4", bind+":0")
	if err != nil {
		return nil, fmt.Errorf("could not start the local sign-in callback server (it receives the browser sign-in); a firewall or another process may be blocking local ports: %w", err)
	}
	sb := make([]byte, 16)
	if _, err := rand.Read(sb); err != nil {
		_ = ln.Close()
		return nil, fmt.Errorf("generate state: %w", err)
	}
	f := &Flow{
		opts: o, host: host, port: ln.Addr().(*net.TCPAddr).Port, state: hex.EncodeToString(sb),
		deadline: time.Now().Add(o.Timeout), ln: ln, jwt: make(chan string, 1), served: make(chan error, 1), done: make(chan struct{}),
	}
	callback := fmt.Sprintf("http://%s:%d/callback", f.host, f.port)
	f.loginURL = fmt.Sprintf("%s/login?cli_callback=%s&cli_state=%s", o.AppURL, url.QueryEscape(callback), url.QueryEscape(f.state))
	mux := http.NewServeMux()
	mux.HandleFunc("/callback", f.callback)
	f.srv = &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	go func() {
		if err := f.srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			select {
			case f.served <- err:
			default:
			}
		}
	}()
	context.AfterFunc(ctx, f.Close)
	return f, nil
}

func checkHTTPURL(what, s string) error {
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("invalid Multica %s URL %q (want http(s)://host)", what, s)
	}
	return nil
}

// callback is the one-shot /callback handler: it needs the token and the matching state, answers with a
// success page and hands the token to Wait. A second valid callback is refused.
func (f *Flow) callback(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	token := q.Get("token")
	if token == "" {
		http.Error(w, "missing token", http.StatusBadRequest)
		return
	}
	if q.Get("state") != f.state {
		http.Error(w, "invalid state parameter", http.StatusBadRequest)
		return
	}
	f.mu.Lock()
	used := f.used
	f.used = true
	f.mu.Unlock()
	if used {
		http.Error(w, "this sign-in was already completed", http.StatusConflict)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(successHTML))
	f.jwt <- token
}

// LoginURL is the web app page to open in a browser.
func (f *Flow) LoginURL() string { return f.loginURL }

// CallbackHost is the host in the callback URL ("localhost", or a LAN IPv4 address).
func (f *Flow) CallbackHost() string { return f.host }

// Port is the callback listener's port (for the SSH tunnel hint).
func (f *Flow) Port() int { return f.port }

// Deadline is when Wait gives up.
func (f *Flow) Deadline() time.Time { return f.deadline }

// ErrCancelled is a sign-in stopped by Close before the browser came back.
var ErrCancelled = errors.New("sign-in cancelled")

// Close stops the listener; a pending Wait returns ErrCancelled.
func (f *Flow) Close() {
	f.closing.Do(func() {
		close(f.done)
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = f.srv.Shutdown(ctx) // lets the success page finish
		_ = f.ln.Close()
	})
}

// Wait blocks until the browser comes back (or the timeout, ctx or Close ends the flow), then exchanges the
// session token for a personal access token named "tern-multica (<hostname>)" valid TokenDays days and
// verifies it with GET /api/me. The session token is dropped afterwards.
func (f *Flow) Wait(ctx context.Context) (Credential, error) {
	defer f.Close()
	timer := time.NewTimer(time.Until(f.deadline))
	defer timer.Stop()
	var jwt string
	select {
	case jwt = <-f.jwt:
	case err := <-f.served:
		return Credential{}, fmt.Errorf("local sign-in server: %w", err)
	case <-timer.C:
		return Credential{}, ErrTimeout
	case <-ctx.Done():
		return Credential{}, ctx.Err()
	case <-f.done:
		select {
		case jwt = <-f.jwt: // the browser won the race with Close
		default:
			if ctx.Err() != nil {
				return Credential{}, ctx.Err()
			}
			return Credential{}, ErrCancelled
		}
	}
	o := f.opts
	tok, err := MintToken(ctx, o.HTTPClient, o.ServerURL, jwt, "tern-multica ("+o.Hostname+")", TokenDays)
	if err != nil {
		return Credential{}, fmt.Errorf("sign-in did not complete: the server could not issue an access token: %w", err)
	}
	u, err := Verify(ctx, o.HTTPClient, o.ServerURL, tok)
	if err != nil {
		return Credential{}, fmt.Errorf("sign-in did not complete: the server did not accept the new token: %w", err)
	}
	return Credential{ServerURL: o.ServerURL, AppURL: o.AppURL, Token: tok, User: u}, nil
}

// StatusError is a non-2xx answer from the Multica API during sign-in.
type StatusError struct {
	Method, Path string
	Status       int
	Message      string
}

func (e *StatusError) Error() string {
	msg := e.Message
	if msg == "" {
		msg = http.StatusText(e.Status)
	}
	return fmt.Sprintf("multica %s %s: %d %s", e.Method, e.Path, e.Status, msg)
}

// Unauthorized reports a 401: the token is missing, expired or revoked.
func (e *StatusError) Unauthorized() bool { return e.Status == http.StatusUnauthorized }

// IsUnauthorized reports whether err is a 401 from the sign-in calls.
func IsUnauthorized(err error) bool {
	var se *StatusError
	return errors.As(err, &se) && se.Unauthorized()
}

// MintToken is POST /api/tokens with the browser session token as the bearer: it creates a personal access
// token (humans only; the server refuses machine credentials).
func MintToken(ctx context.Context, hc *http.Client, serverURL, bearer, name string, days int) (string, error) {
	var out struct {
		Token string `json:"token"`
	}
	if err := call(ctx, hc, http.MethodPost, serverURL, "/api/tokens", bearer, map[string]any{"name": name, "expires_in_days": days}, &out); err != nil {
		return "", err
	}
	if err := ValidateTokenPrefix(out.Token); err != nil {
		return "", fmt.Errorf("unexpected token from POST /api/tokens: %w", err)
	}
	return out.Token, nil
}

// Verify is GET /api/me with token: who it signs in as.
func Verify(ctx context.Context, hc *http.Client, serverURL, token string) (User, error) {
	var u User
	err := call(ctx, hc, http.MethodGet, serverURL, "/api/me", token, nil, &u)
	return u, err
}

func call(ctx context.Context, hc *http.Client, method, serverURL, path, bearer string, body, out any) error {
	if hc == nil {
		hc = &http.Client{Timeout: 30 * time.Second}
	}
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(serverURL, "/")+path, rd)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+bearer)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "tern-multica")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := hc.Do(req)
	if err != nil {
		return fmt.Errorf("multica %s %s: %w", method, path, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return fmt.Errorf("multica %s %s: read body: %w", method, path, err)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		e := &StatusError{Method: method, Path: path, Status: resp.StatusCode}
		var b struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(raw, &b) == nil {
			e.Message = b.Error
		}
		return e
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("decode %s %s: %w", method, path, err)
	}
	return nil
}

// successHTML is the page the browser lands on after the callback.
const successHTML = `<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>tern-multica: signed in</title>
<style>
  :root { color-scheme: light dark; --bg: #f8f8fa; --card: #fff; --line: rgba(0,0,0,.08); --fg: #0f0f12; --fg2: #71717a; --ok: #16a34a; }
  @media (prefers-color-scheme: dark) { :root { --bg: #0b0b0f; --card: #16161d; --line: rgba(255,255,255,.1); --fg: #f5f5f5; --fg2: #a1a1aa; --ok: #22c55e; } }
  body { margin: 0; min-height: 100vh; display: flex; align-items: center; justify-content: center; background: var(--bg); color: var(--fg); font: 14px/1.5 -apple-system, "Segoe UI", Helvetica, Arial, sans-serif; }
  .card { max-width: 380px; padding: 36px 32px; border: 1px solid var(--line); border-radius: 12px; background: var(--card); text-align: center; }
  .ok { width: 48px; height: 48px; margin: 0 auto 20px; border-radius: 50%; display: flex; align-items: center; justify-content: center; color: var(--ok); background: rgb(from var(--ok) r g b / 12%); font-size: 24px; }
  h1 { margin: 0 0 8px; font-size: 20px; font-weight: 600; }
  p { margin: 0; color: var(--fg2); }
</style>
</head>
<body>
  <div class="card">
    <div class="ok">&#10003;</div>
    <h1>Signed in</h1>
    <p>tern-multica is connected to your Multica account. You can close this tab and return to Tern.</p>
  </div>
  <script>setTimeout(function(){window.close()},3000)</script>
</body>
</html>`
