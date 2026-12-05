package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/theblazehen/tern-multica/internal/api"
	"github.com/theblazehen/tern-multica/internal/auth"
	"github.com/theblazehen/tern-multica/internal/fixture"
)

func newTestServer(t *testing.T, workspaces int, allowPrivate bool) (*server, *httptest.Server) {
	t.Helper()
	rp, err := fixture.Load("../../fixtures/demo")
	if err != nil {
		t.Fatal(err)
	}
	s := newServer(rp, "mul_static", "ok", "ok")
	s.workspaces, s.allowPrivate = workspaces, allowPrivate
	srv := httptest.NewServer(s.mux())
	t.Cleanup(srv.Close)
	return s, srv
}

// TestBrowserFlowAgainstFakeServer runs auth.Flow end to end: a stand-in browser (an HTTP client following
// redirects) loads the login URL, the fake web app sends it to the callback with a session token, the flow
// mints a personal token and verifies it; that token then lists workspaces and reads the workspace.
func TestBrowserFlowAgainstFakeServer(t *testing.T) {
	s, srv := newTestServer(t, 3, false)
	f, err := auth.Start(context.Background(), auth.Options{ServerURL: srv.URL, AppURL: srv.URL, Hostname: "devbox"})
	if err != nil {
		t.Fatal(err)
	}
	browser := func(u string) error {
		resp, err := http.Get(u)
		if err != nil {
			return err
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Errorf("browser ended on %s", resp.Status)
		}
		return nil
	}
	if err := browser(f.LoginURL()); err != nil {
		t.Fatal(err)
	}
	cred, err := f.Wait(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if api.TokenKind(cred.Token) != "mul" || cred.User.Name != "Maya Chen" || !s.accepts(cred.Token) {
		t.Fatalf("credential: kind %s user %+v", api.TokenKind(cred.Token), cred.User)
	}
	cl, err := api.New(api.Config{ServerURL: srv.URL, Token: cred.Token}, api.WithRetries(0, 0))
	if err != nil {
		t.Fatal(err)
	}
	list, err := cl.Workspaces(context.Background())
	if err != nil || len(list) != 3 || list[0].ID != s.wsID || list[1].Name != "Northwind Design" {
		t.Fatalf("workspaces: %+v %v", list, err)
	}
	ws, ask, err := auth.ChooseWorkspace(list, "", "")
	if err != nil || !ask || ws.ID != "" {
		t.Fatalf("three workspaces must be a question: %v %v", ask, err)
	}
	cl, _ = api.New(api.Config{ServerURL: srv.URL, Token: cred.Token, WorkspaceID: s.wsID}, api.WithRetries(0, 0))
	if w, err := cl.Workspace(context.Background()); err != nil || w.Name != "Northwind" {
		t.Fatalf("workspace with the minted token: %+v %v", w, err)
	}
	// Any other token is still refused (-token mul_static is set).
	cl, _ = api.New(api.Config{ServerURL: srv.URL, Token: "mul_other", WorkspaceID: s.wsID}, api.WithRetries(0, 0))
	if _, err := cl.Me(context.Background()); err == nil {
		t.Error("an unknown token was accepted")
	}
}

func TestFakeWebLoginValidatesCallback(t *testing.T) {
	_, srv := newTestServer(t, 1, false)
	noFollow := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	try := func(cb string) int {
		resp, err := noFollow.Get(srv.URL + "/login?cli_state=s1&cli_callback=" + url.QueryEscape(cb))
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		return resp.StatusCode
	}
	for cb, want := range map[string]int{
		"http://localhost:5555/callback":      http.StatusFound,
		"http://127.0.0.1:5555/callback":      http.StatusFound,
		"http://[::1]:5555/callback":          http.StatusFound,
		"https://localhost:5555/callback":     http.StatusBadRequest, // http only
		"http://evil.example/callback":        http.StatusBadRequest, // hostnames never
		"http://10.evil.example/callback":     http.StatusBadRequest,
		"http://192.168.1.20:5555/callback":   http.StatusBadRequest, // private IPs only when allowed
		"http://user:pw@localhost:5/callback": http.StatusBadRequest,
	} {
		if got := try(cb); got != want {
			t.Errorf("%s: %d, want %d", cb, got, want)
		}
	}
	_, srv = newTestServer(t, 1, true)
	if got := try("http://192.168.1.20:5555/callback"); got != http.StatusFound {
		t.Errorf("RFC 1918 with private callbacks allowed: %d", got)
	}
	if got := try("http://192.168.01.20:5555/callback"); got != http.StatusBadRequest {
		t.Errorf("non-strict IPv4: %d", got)
	}
	// POST /api/tokens needs the session token.
	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/tokens", nil)
	req.Header.Set("Authorization", "Bearer mul_static")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("tokens with a PAT: %d", resp.StatusCode)
	}
}
