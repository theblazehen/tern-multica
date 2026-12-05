package signin

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stencil-hq/tern-sdk/go/tern"

	"github.com/theblazehen/tern-multica/internal/api"
	"github.com/theblazehen/tern-multica/internal/auth"
)

const jwt = "eyJ.fake.jwt"

func fakeMultica(t *testing.T, n int) *httptest.Server {
	t.Helper()
	all := []map[string]string{
		{"id": "w1", "name": "Northwind", "slug": "northwind", "issue_prefix": "NW"},
		{"id": "w2", "name": "Northwind Design", "slug": "northwind-design", "issue_prefix": "ND"},
		{"id": "w3", "name": "Northwind Ops", "slug": "northwind-ops", "issue_prefix": "OPS"},
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		bearer := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		ok := bearer == "mul_minted" || bearer == "mul_good"
		switch r.URL.Path {
		case "/login":
			cb := r.URL.Query().Get("cli_callback")
			http.Redirect(w, r, cb+"?token="+jwt+"&state="+url.QueryEscape(r.URL.Query().Get("cli_state")), http.StatusFound)
		case "/api/tokens":
			if bearer != jwt {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"token":"mul_minted"}`))
		case "/api/me":
			if !ok {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_, _ = w.Write([]byte(`{"name":"Maya Chen","email":"maya@example.com"}`))
		case "/api/workspaces":
			if !ok {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_ = json.NewEncoder(w).Encode(all[:n])
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func isolate(t *testing.T) auth.Store {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "cfg"))
	for _, k := range []string{"MULTICA_TOKEN", "MULTICA_SERVER_URL", "MULTICA_WORKSPACE_ID", "MULTICA_WORKSPACE_SLUG", "MULTICA_PROFILE",
		"MULTICA_REALTIME_TOKEN", "MULTICA_TASK_CONFIG_ROOT", "MULTICA_APP_URL", "FRONTEND_ORIGIN"} {
		t.Setenv(k, "")
	}
	return auth.Store{Path: filepath.Join(home, "cfg", "tern-multica", "login.json")}
}

func browse(u string) error {
	resp, err := http.Get(u)
	if err != nil {
		return err
	}
	return resp.Body.Close()
}

// harness runs a model without Tern: finish reports the result.
func harness(t *testing.T, o Options) (*model, <-chan struct{}) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	done := make(chan struct{})
	m := newModel(ctx, o)
	m.finish = func() { close(done) }
	m.begin()
	return m, done
}

func plain(m *model) string { return tern.Plain(m.view(), 100) }

func waitStep(t *testing.T, m *model, s step) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		m.mu.Lock()
		cur := m.step
		m.mu.Unlock()
		if cur == s {
			return
		}
	}
	t.Fatalf("step %d never reached; page:\n%s", s, plain(m))
}

func key(name string) tern.Key { return tern.Key{Name: name} }

func TestBrowserSignInSelfHostedAsksAppURL(t *testing.T) {
	store := isolate(t)
	srv := fakeMultica(t, 1)
	m, done := harness(t, Options{Reason: api.ErrNoToken, Flags: api.ConfigFlags{ServerURL: srv.URL}, Store: store, Open: browse})
	page := plain(m)
	for _, w := range []string{"Sign in to Multica", "Sign in with browser", "Paste a token", "Other ways to sign in", "You’re not signed in yet"} {
		if !strings.Contains(page, w) {
			t.Errorf("choose page lacks %q:\n%s", w, page)
		}
	}
	m.key(key("enter")) // browser is focused by default; the app URL is unknown for a self-hosted server
	if m.step != stepAppURL || !strings.Contains(plain(m), "Where is your Multica web app?") {
		t.Fatalf("step %d:\n%s", m.step, plain(m))
	}
	m.key(key("enter")) // accept the suggestion (the server URL)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatalf("no result:\n%s", plain(m))
	}
	r, ok := m.outcome()
	if !ok || r.Token != "mul_minted" || r.WorkspaceID != "w1" || r.ServerURL != srv.URL {
		t.Fatalf("result %+v", r)
	}
	if lg, err := store.Load(); err != nil || lg.Token != "mul_minted" || lg.WorkspaceID != "w1" || lg.AppURL != srv.URL {
		t.Fatalf("saved %+v %v", lg, err)
	}
	f := r.Apply(api.ConfigFlags{WorkspaceSlug: "old", Profile: "p"})
	if f.Token != "mul_minted" || f.WorkspaceID != "w1" || f.WorkspaceSlug != "" || f.ServerURL != srv.URL || f.Profile != "p" {
		t.Errorf("apply %+v", f)
	}
}

func TestWaitingPageAndCancel(t *testing.T) {
	store := isolate(t)
	m, _ := harness(t, Options{Reason: api.ErrNoToken, Flags: api.ConfigFlags{ServerURL: "https://multica.example.com", AppURL: "https://multica.example.com"},
		Store: store, Open: func(string) error { return auth.ErrNoBrowser }, Getenv: func(k string) string {
			if k == "SSH_CONNECTION" {
				return "203.0.113.5 50000 198.51.100.7 22"
			}
			return ""
		}})
	m.ssh = true
	m.key(key("enter"))
	page := plain(m)
	for _, w := range []string{"Finish signing in in your browser", "https://multica.example.com/login?cli_callback=", "Couldn’t open a browser here", "ssh -L", "left", "Cancel"} {
		if !strings.Contains(page, w) {
			t.Errorf("waiting page lacks %q:\n%s", w, page)
		}
	}
	m.key(key("escape"))
	if m.step != stepChoose || m.flow != nil {
		t.Fatalf("esc did not cancel: step %d", m.step)
	}
	if !m.key(key("j")) || m.cursor != 1 || m.key(key("q")) {
		t.Error("j moves, q closes")
	}
}

func TestPasteTokenAndPickWorkspace(t *testing.T) {
	store := isolate(t)
	srv := fakeMultica(t, 3)
	m, done := harness(t, Options{Reason: errors.New("x"), Flags: api.ConfigFlags{ServerURL: srv.URL, AppURL: srv.URL}, Store: store, Open: browse})
	m.key(key("j"))
	m.key(key("enter"))
	if m.step != stepToken {
		t.Fatalf("step %d", m.step)
	}
	m.token.Set("mat_agent")
	m.key(key("enter"))
	if m.step != stepToken || !strings.Contains(m.err, "mul_") {
		t.Fatalf("mat_ accepted: %q", m.err)
	}
	m.token.Set("mul_revoked")
	m.key(key("enter"))
	waitStep(t, m, stepToken)
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline) && !strings.Contains(plain(m), "didn’t accept"); time.Sleep(5 * time.Millisecond) {
	}
	m.token.Set("mul_good")
	m.key(key("enter"))
	waitStep(t, m, stepWorkspace)
	page := plain(m)
	for _, w := range []string{"Choose a workspace", "Northwind Design", "Northwind Ops", "Maya Chen"} {
		if !strings.Contains(page, w) {
			t.Errorf("picker lacks %q:\n%s", w, page)
		}
	}
	if strings.Contains(page, "mul_good") {
		t.Error("the page shows the token")
	}
	m.key(key("j"))
	m.key(key("j"))
	m.key(key("enter"))
	<-done
	if r, _ := m.outcome(); r.Token != "mul_good" || r.WorkspaceID != "w3" {
		t.Fatalf("result %+v", r)
	}
	if lg, _ := store.Load(); lg.WorkspaceID != "w3" || lg.WorkspaceName != "Northwind Ops" || lg.Token != "mul_good" {
		t.Fatalf("saved %+v", lg)
	}
}

func TestTokenWithoutWorkspaceGoesToPicker(t *testing.T) {
	store := isolate(t)
	srv := fakeMultica(t, 3)
	t.Setenv("MULTICA_TOKEN", "mul_good")
	m, done := harness(t, Options{Reason: api.ErrNoWorkspace, Flags: api.ConfigFlags{ServerURL: srv.URL}, Store: store})
	waitStep(t, m, stepWorkspace)
	m.key(key("enter"))
	<-done
	r, _ := m.outcome()
	if r.Token != "" || r.WorkspaceID != "w1" {
		t.Fatalf("result %+v (the env token must stay the env's)", r)
	}
	lg, err := store.Load()
	if err != nil || lg.Token != "" || lg.WorkspaceID != "w1" || lg.ServerURL != srv.URL {
		t.Fatalf("saved %+v %v (no token may be copied from the environment)", lg, err)
	}
}

func TestNoWorkspaceExplains(t *testing.T) {
	store := isolate(t)
	srv := fakeMultica(t, 0)
	m, _ := harness(t, Options{Reason: api.ErrNoToken, Flags: api.ConfigFlags{ServerURL: srv.URL, AppURL: "https://multica.example.com"}, Store: store})
	m.key(key("t"))
	m.token.Set("mul_good")
	m.key(key("enter"))
	waitStep(t, m, stepNoWorkspace)
	if p := plain(m); !strings.Contains(p, "https://multica.example.com/workspaces/new") || !strings.Contains(p, "check again") {
		t.Errorf("no-workspace page:\n%s", p)
	}
	if lg, _ := store.Load(); lg.Token != "mul_good" || lg.WorkspaceID != "" {
		t.Errorf("sign-in not kept: %+v", lg)
	}
}

func TestReasonTexts(t *testing.T) {
	unauthorized := &api.Error{Status: http.StatusUnauthorized}
	if s, warn := reason(unauthorized); !warn || !strings.Contains(s, "expired or was revoked") {
		t.Errorf("401: %q", s)
	}
	if s, _ := reason(api.ErrNoToken); !strings.Contains(s, "not signed in") {
		t.Errorf("no token: %q", s)
	}
}
