package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/theblazehen/tern-multica/internal/api"
	"github.com/theblazehen/tern-multica/internal/auth"
)

const fakeJWT = "eyJ.fake.jwt"

// fakeMultica serves the web app's CLI login (302 to the callback with a session token) and the API calls a
// sign-in makes, with n workspaces.
func fakeMultica(t *testing.T, n int) *httptest.Server {
	t.Helper()
	all := []map[string]string{
		{"id": "w1", "name": "Northwind", "slug": "northwind", "issue_prefix": "NW"},
		{"id": "w2", "name": "Northwind Design", "slug": "northwind-design", "issue_prefix": "ND"},
		{"id": "w3", "name": "Northwind Ops", "slug": "northwind-ops", "issue_prefix": "OPS"},
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		bearer := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		switch r.URL.Path {
		case "/login":
			cb, _ := url.Parse(r.URL.Query().Get("cli_callback"))
			if cb == nil || cb.Scheme != "http" || (cb.Hostname() != "localhost" && cb.Hostname() != "127.0.0.1") {
				http.Error(w, "invalid callback", http.StatusBadRequest)
				return
			}
			http.Redirect(w, r, cb.String()+"?token="+fakeJWT+"&state="+url.QueryEscape(r.URL.Query().Get("cli_state")), http.StatusFound)
		case "/api/tokens":
			if bearer != fakeJWT {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"token":"mul_minted"}`))
		case "/api/me":
			if bearer != "mul_minted" && bearer != "mul_good" {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"error":"invalid token"}`))
				return
			}
			_, _ = w.Write([]byte(`{"id":"u1","name":"Maya Chen","email":"maya@example.com"}`))
		case "/api/workspaces":
			if bearer != "mul_minted" && bearer != "mul_good" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_ = json.NewEncoder(w).Encode(all[:n])
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

// syncBuf is an io.Writer safe to read while the command writes.
type syncBuf struct {
	mu sync.Mutex
	b  strings.Builder
}

func (s *syncBuf) Write(p []byte) (int, error) { s.mu.Lock(); defer s.mu.Unlock(); return s.b.Write(p) }
func (s *syncBuf) String() string              { s.mu.Lock(); defer s.mu.Unlock(); return s.b.String() }

// browse is the stand-in browser: it loads the URL and follows the redirects, like a signed-in browser.
func browse(u string) error {
	resp, err := http.Get(u)
	if err != nil {
		return err
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return errors.New(resp.Status)
	}
	return nil
}

func isolate(t *testing.T) auth.Store {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home) // os.UserHomeDir on Windows
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "cfg"))
	for _, k := range []string{"MULTICA_TOKEN", "MULTICA_SERVER_URL", "MULTICA_WORKSPACE_ID", "MULTICA_WORKSPACE_SLUG", "MULTICA_PROFILE",
		"MULTICA_REALTIME_TOKEN", "MULTICA_TASK_CONFIG_ROOT", "MULTICA_APP_URL", "FRONTEND_ORIGIN", "SSH_CONNECTION", "SSH_CLIENT", "SSH_TTY"} {
		t.Setenv(k, "")
	}
	return auth.Store{Path: filepath.Join(home, "cfg", "tern-multica", "login.json")}
}

func newTestCmd(store auth.Store, stdin string, out *syncBuf, open auth.Opener) *loginCmd {
	in := bufio.NewReader(strings.NewReader(stdin))
	return &loginCmd{in: in, out: out, getenv: func(string) string { return "" }, open: open, store: store,
		hc: &http.Client{Timeout: 10 * time.Second}, hostname: "devbox",
		secret: func() (string, error) { return in.ReadString('\n') }}
}

var linkRE = regexp.MustCompile(`https?://\S+/login\?cli_callback=\S+`)

func TestLoginNoBrowserAndWorkspacePrompt(t *testing.T) {
	store := isolate(t)
	srv := fakeMultica(t, 3)
	var out syncBuf
	c := newTestCmd(store, "7\n2\n", &out, func(string) error { t.Error("--no-browser opened a browser"); return nil })
	done := make(chan int)
	go func() {
		done <- c.login(context.Background(), []string{"--no-browser", "--server-url", srv.URL, "--app-url", srv.URL})
	}()
	var link string
	for deadline := time.Now().Add(5 * time.Second); link == "" && time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		link = linkRE.FindString(out.String())
	}
	if link == "" {
		t.Fatalf("no sign-in link in:\n%s", out.String())
	}
	if err := browse(link); err != nil {
		t.Fatal(err)
	}
	if code := <-done; code != 0 {
		t.Fatalf("exit %d:\n%s", code, out.String())
	}
	got := out.String()
	for _, w := range []string{"Open this link in a browser", "Signed in as Maya Chen (maya@example.com)", "1) Northwind (northwind)", "3) Northwind Ops",
		"Enter a number from 1 to 3", "Workspace: Northwind Design (northwind-design)", "valid for 90 days", store.Path} {
		if !strings.Contains(got, w) {
			t.Errorf("output lacks %q:\n%s", w, got)
		}
	}
	for _, secret := range []string{"mul_minted", fakeJWT} {
		if strings.Contains(got, secret) {
			t.Errorf("output shows a credential %q", secret)
		}
	}
	lg, err := store.Load()
	if err != nil || lg.Token != "mul_minted" || lg.WorkspaceID != "w2" || lg.ServerURL != srv.URL || lg.AppURL != srv.URL || lg.UserEmail != "maya@example.com" {
		t.Fatalf("saved %+v %v", lg, err)
	}
}

func TestLoginBrowserAsksAppURLAndNoWorkspace(t *testing.T) {
	store := isolate(t)
	srv := fakeMultica(t, 0)
	var out syncBuf
	opened := 0
	c := newTestCmd(store, "\n", &out, func(u string) error { opened++; go func() { _ = browse(u) }(); return nil })
	if code := c.login(context.Background(), []string{"--server-url", srv.URL}); code != 0 {
		t.Fatalf("exit %d:\n%s", code, out.String())
	}
	got := out.String()
	if opened != 1 || !strings.Contains(got, "Multica web app URL") || !strings.Contains(got, srv.URL+"/workspaces/new") {
		t.Errorf("opened %d:\n%s", opened, got)
	}
	if lg, _ := store.Load(); lg.Token != "mul_minted" || lg.WorkspaceID != "" || lg.AppURL != srv.URL {
		t.Errorf("saved %+v", lg)
	}
	// No answer to the app URL question (stdin closed): never guessed.
	store2 := isolate(t)
	out = syncBuf{}
	c = newTestCmd(store2, "", &out, func(string) error { t.Error("opened without an app URL"); return nil })
	if code := c.login(context.Background(), []string{"--server-url", srv.URL}); code == 0 || !strings.Contains(out.String(), "--app-url") {
		t.Errorf("exit %d:\n%s", code, out.String())
	}
}

func TestLoginToken(t *testing.T) {
	store := isolate(t)
	srv := fakeMultica(t, 1)
	for _, c := range []struct {
		args  []string
		stdin string
		code  int
		want  string
	}{
		{[]string{"--server-url", srv.URL, "--token", "mul_good", "--workspace-slug", "northwind"}, "", 0, "Workspace: Northwind (northwind)"},
		{[]string{"--server-url", srv.URL, "--token=mul_good"}, "", 0, "Workspace: Northwind"},
		{[]string{"--server-url", srv.URL, "--token"}, "mul_good\n", 0, "input hidden"},
		{[]string{"--server-url", srv.URL, "--token", "mat_agent"}, "", 1, "must start with mul_"},
		{[]string{"--server-url", srv.URL, "--token", "mul_revoked"}, "", 1, "didn't accept that token"},
		{[]string{"extra"}, "", 2, "unexpected argument"},
		{[]string{"--server-url", srv.URL, "--token", "mul_good", "--workspace-slug", "nope"}, "", 1, "not a member of a workspace"},
	} {
		var out syncBuf
		cmd := newTestCmd(store, c.stdin, &out, func(string) error { t.Error("token sign-in opened a browser"); return nil })
		if code := cmd.login(context.Background(), c.args); code != c.code || !strings.Contains(out.String(), c.want) {
			t.Errorf("%v: exit %d, want %d with %q:\n%s", c.args, code, c.code, c.want, out.String())
		}
		if strings.Contains(out.String(), "mul_good") {
			t.Errorf("%v: printed the token", c.args)
		}
	}
	if lg, _ := store.Load(); lg.Token != "mul_good" || lg.ServerURL != srv.URL {
		t.Errorf("saved %+v", lg)
	}
}

func TestLogout(t *testing.T) {
	store := isolate(t)
	var out syncBuf
	c := newTestCmd(store, "", &out, nil)
	if code := c.logout(nil); code != 0 || !strings.Contains(out.String(), "Not signed in") {
		t.Errorf("exit %d: %s", code, out.String())
	}
	if err := store.Save(auth.Login{ServerURL: "https://multica.example.com", Token: "mul_x"}); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MULTICA_TOKEN", "mul_env")
	out = syncBuf{}
	c = newTestCmd(store, "", &out, nil)
	if code := c.logout(nil); code != 0 || !strings.Contains(out.String(), "Signed out: removed "+store.Path) ||
		!strings.Contains(out.String(), "Settings → API tokens") || !strings.Contains(out.String(), "MULTICA_TOKEN is still set") {
		t.Errorf("exit %d: %s", code, out.String())
	}
	if _, err := store.Load(); err == nil {
		t.Error("login file still there")
	}
}

// A saved token the server rejects (expired, revoked) is a typed 401 before the app opens, so the pane lands
// on the sign-in page with the reason; a missing workspace is ErrNoWorkspace.
func TestPreflight(t *testing.T) {
	store := isolate(t)
	srv := fakeMultica(t, 1)
	if err := store.Save(auth.Login{ServerURL: srv.URL, Token: "mul_revoked", WorkspaceID: "w1"}); err != nil {
		t.Fatal(err)
	}
	err := preflight(context.Background(), api.ConfigFlags{})
	if !errors.Is(err, api.ErrUnauthorized) || !strings.Contains(err.Error(), "your saved sign-in") {
		t.Fatalf("revoked: %v", err)
	}
	if err := store.Save(auth.Login{ServerURL: srv.URL, Token: "mul_good"}); err != nil {
		t.Fatal(err)
	}
	if err := preflight(context.Background(), api.ConfigFlags{}); !errors.Is(err, api.ErrNoWorkspace) {
		t.Fatalf("no workspace: %v", err)
	}
	if err := preflight(context.Background(), api.ConfigFlags{WorkspaceID: "w1"}); err != nil {
		t.Fatalf("good: %v", err)
	}
}
