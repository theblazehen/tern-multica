package auth

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

const testJWT = "eyJ.session.jwt"

// fakeAPI is POST /api/tokens (JWT only) and GET /api/me (the minted token only).
type fakeAPI struct {
	*httptest.Server
	mu   sync.Mutex
	name string
	days int
	jwts []string // bearers seen by GET /api/me (the JWT must never be used there)
}

func newFakeAPI(t *testing.T) *fakeAPI {
	f := &fakeAPI{}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		bearer := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/tokens":
			if bearer != testJWT {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"error":"invalid token"}`))
				return
			}
			var req struct {
				Name string `json:"name"`
				Days int    `json:"expires_in_days"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			f.mu.Lock()
			f.name, f.days = req.Name, req.Days
			f.mu.Unlock()
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"id":"p1","token":"mul_minted"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/me":
			f.mu.Lock()
			f.jwts = append(f.jwts, bearer)
			f.mu.Unlock()
			if bearer != "mul_minted" {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"error":"invalid token"}`))
				return
			}
			_, _ = w.Write([]byte(`{"id":"u1","name":"Maya Chen","email":"maya@example.com"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(f.Close)
	return f
}

// callbackOf extracts the cli_callback and cli_state of a login URL.
func callbackOf(t *testing.T, loginURL string) (string, string) {
	t.Helper()
	u, err := url.Parse(loginURL)
	if err != nil {
		t.Fatal(err)
	}
	if u.Path != "/login" {
		t.Fatalf("login path %q", u.Path)
	}
	return u.Query().Get("cli_callback"), u.Query().Get("cli_state")
}

func get(t *testing.T, u string) (int, string) {
	t.Helper()
	resp, err := http.Get(u)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

func TestFlowHappyPath(t *testing.T) {
	api := newFakeAPI(t)
	f, err := Start(context.Background(), Options{ServerURL: api.URL, AppURL: "https://multica.example.com/", Hostname: "devbox"})
	if err != nil {
		t.Fatal(err)
	}
	cb, state := callbackOf(t, f.LoginURL())
	if !strings.HasPrefix(f.LoginURL(), "https://multica.example.com/login?cli_callback=") || f.CallbackHost() != "localhost" ||
		cb != "http://localhost:"+itoa(f.Port())+"/callback" || len(state) != 32 {
		t.Fatalf("login URL %s (callback %s, state %s)", f.LoginURL(), cb, state)
	}
	if time.Until(f.Deadline()) < 4*time.Minute {
		t.Errorf("deadline %v, want ~5 minutes", time.Until(f.Deadline()))
	}
	cbURL := strings.Replace(cb, "localhost", "127.0.0.1", 1) // the listener is tcp4 on 127.0.0.1
	// Rejected callbacks do not end the flow.
	if code, _ := get(t, cbURL+"?state="+state); code != http.StatusBadRequest {
		t.Errorf("missing token: %d", code)
	}
	if code, _ := get(t, cbURL+"?token="+testJWT+"&state=wrong"); code != http.StatusBadRequest {
		t.Errorf("state mismatch: %d", code)
	}
	if code, body := get(t, cbURL+"?token="+testJWT+"&state="+state); code != http.StatusOK || !strings.Contains(body, "Signed in") {
		t.Errorf("callback: %d %s", code, body)
	}
	cred, err := f.Wait(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if cred.Token != "mul_minted" || cred.User.Name != "Maya Chen" || cred.ServerURL != api.URL || cred.AppURL != "https://multica.example.com" {
		t.Errorf("credential %+v", cred)
	}
	api.mu.Lock()
	defer api.mu.Unlock()
	if api.name != "tern-multica (devbox)" || api.days != TokenDays {
		t.Errorf("minted %q for %d days", api.name, api.days)
	}
	for _, b := range api.jwts {
		if b == testJWT {
			t.Error("the session token was used beyond POST /api/tokens")
		}
	}
	// One-shot: the listener is gone after the sign-in.
	if _, err := http.Get(cbURL + "?token=" + testJWT + "&state=" + state); err == nil {
		t.Error("callback still listening after Wait")
	}
}

func TestFlowSecondCallbackRefused(t *testing.T) {
	f, err := Start(context.Background(), Options{ServerURL: "http://127.0.0.1:1", AppURL: "https://multica.example.com"})
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	cb, state := callbackOf(t, f.LoginURL())
	cbURL := strings.Replace(cb, "localhost", "127.0.0.1", 1) + "?token=" + testJWT + "&state=" + state
	if code, _ := get(t, cbURL); code != http.StatusOK {
		t.Fatalf("first: %d", code)
	}
	if code, _ := get(t, cbURL); code != http.StatusConflict {
		t.Errorf("second callback: %d, want 409", code)
	}
}

func TestFlowTimeoutCancelAndErrors(t *testing.T) {
	f, err := Start(context.Background(), Options{ServerURL: "https://api.example", AppURL: "https://app.example", Timeout: 50 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Wait(context.Background()); !errors.Is(err, ErrTimeout) {
		t.Errorf("timeout: %v", err)
	}
	f, _ = Start(context.Background(), Options{ServerURL: "https://api.example", AppURL: "https://app.example"})
	go func() { time.Sleep(30 * time.Millisecond); f.Close() }()
	if _, err := f.Wait(context.Background()); !errors.Is(err, ErrCancelled) {
		t.Errorf("close: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	f, _ = Start(ctx, Options{ServerURL: "https://api.example", AppURL: "https://app.example"})
	cancel()
	if _, err := f.Wait(ctx); !errors.Is(err, context.Canceled) {
		t.Errorf("ctx: %v", err)
	}
	if _, err := Start(context.Background(), Options{ServerURL: "https://api.example", AppURL: "multica.example.com"}); err == nil {
		t.Error("app URL without scheme accepted")
	}
	if _, err := Start(context.Background(), Options{ServerURL: "https://api.example", AppURL: "https://app.example", CallbackHost: "evil.example"}); err == nil {
		t.Error("hostname callback accepted")
	}
	// The server refusing to mint (e.g. a machine credential) fails the sign-in.
	api := newFakeAPI(t)
	f, _ = Start(context.Background(), Options{ServerURL: api.URL, AppURL: "https://app.example"})
	cb, state := callbackOf(t, f.LoginURL())
	get(t, strings.Replace(cb, "localhost", "127.0.0.1", 1)+"?token=not-the-jwt&state="+state)
	if _, err := f.Wait(context.Background()); err == nil || !IsUnauthorized(err) {
		t.Errorf("mint refused: %v", err)
	}
}

func TestVerify(t *testing.T) {
	api := newFakeAPI(t)
	if u, err := Verify(context.Background(), nil, api.URL, "mul_minted"); err != nil || u.Display() != "Maya Chen (maya@example.com)" {
		t.Errorf("verify: %v %v", u, err)
	}
	if _, err := Verify(context.Background(), nil, api.URL, "mul_revoked"); !IsUnauthorized(err) {
		t.Errorf("revoked: %v", err)
	}
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }
