package doctor

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/theblazehen/tern-multica/internal/api"
	"github.com/theblazehen/tern-multica/internal/auth"
)

func fakeMultica(t *testing.T, inboxStatus int) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer mul_good" && r.Header.Get("Authorization") != "Bearer mat_agent" {
			w.WriteHeader(http.StatusUnauthorized)
			w.Write([]byte(`{"error":"invalid token"}`))
			return
		}
		switch r.URL.Path {
		case "/api/me":
			w.Write([]byte(`{"id":"u1","name":"Ada"}`))
		case "/api/workspaces/ws-1":
			w.Write([]byte(`{"id":"ws-1","name":"Lab","issue_prefix":"LAB"}`))
		case "/api/inbox/unread-count":
			w.WriteHeader(inboxStatus)
			if inboxStatus == http.StatusForbidden {
				w.Write([]byte(`{"error":"inbox access requires the runtime owner's verified human trigger"}`))
			} else {
				w.Write([]byte(`{"count":3}`))
			}
		default:
			w.WriteHeader(http.StatusNotFound)
			w.Write([]byte(`{"error":"workspace not found"}`))
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestDoctor(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home) // no multica CLI config fallback
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "cfg"))
	for _, k := range []string{"MULTICA_TOKEN", "MULTICA_SERVER_URL", "MULTICA_WORKSPACE_ID", "MULTICA_WORKSPACE_SLUG", "MULTICA_PROFILE", "MULTICA_REALTIME_TOKEN", "MULTICA_TASK_CONFIG_ROOT", "MULTICA_APP_URL", "FRONTEND_ORIGIN"} {
		t.Setenv(k, "")
	}
	good := fakeMultica(t, http.StatusOK)
	agent := fakeMultica(t, http.StatusForbidden)
	for _, c := range []struct {
		name  string
		f     api.ConfigFlags
		code  int
		wants []string
	}{
		{"no token", api.ConfigFlags{}, ExitConfig, []string{"[FAIL] login         not signed in: run `tern-multica login`", "[FAIL] token", "none found: run `tern-multica login`", "[FAIL] workspace"}},
		{"good", api.ConfigFlags{ServerURL: good.URL, Token: "mul_good", WorkspaceID: "ws-1"}, 0,
			[]string{"[ok  ] login         personal access token from the --token flag", "[ok  ] token         personal access token (mul_) (from --token)", "[ok  ] signed in as  Ada", "Lab (ws-1, prefix LAB)", "[ok  ] inbox/chat", "[warn] realtime", "[warn] tern"}},
		{"bad token", api.ConfigFlags{ServerURL: good.URL, Token: "mul_bad", WorkspaceID: "ws-1"}, 1, []string{"[FAIL] reachability", "Multica rejected the token"}},
		{"wrong workspace", api.ConfigFlags{ServerURL: good.URL, Token: "mul_good", WorkspaceID: "nope"}, 1, []string{"[FAIL] workspace", "Workspace not available"}},
		{"agent token", api.ConfigFlags{ServerURL: agent.URL, Token: "mat_agent", WorkspaceID: "ws-1"}, 0,
			[]string{"[warn] token         agent task token", "[warn] inbox/chat    refused for this token kind", "[warn] realtime      unavailable with an agent task token"}},
		{"unreachable", api.ConfigFlags{ServerURL: "http://127.0.0.1:1", Token: "mul_good", WorkspaceID: "ws-1"}, 1, []string{"[FAIL] reachability", "Can’t reach 127.0.0.1:1"}},
	} {
		var b bytes.Buffer
		code := Run(context.Background(), c.f, &b)
		out := b.String()
		if code != c.code {
			t.Errorf("%s: exit %d, want %d\n%s", c.name, code, c.code, out)
		}
		for _, w := range c.wants {
			if !strings.Contains(out, w) {
				t.Errorf("%s: missing %q in\n%s", c.name, w, out)
			}
		}
		for _, secret := range []string{"mul_good", "mul_bad", "mat_agent"} {
			if strings.Contains(out, secret) {
				t.Errorf("%s: printed the token", c.name)
			}
		}
	}
}

func TestDoctorSavedLogin(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "cfg"))
	for _, k := range []string{"MULTICA_TOKEN", "MULTICA_SERVER_URL", "MULTICA_WORKSPACE_ID", "MULTICA_WORKSPACE_SLUG", "MULTICA_PROFILE", "MULTICA_REALTIME_TOKEN", "MULTICA_TASK_CONFIG_ROOT", "MULTICA_APP_URL", "FRONTEND_ORIGIN"} {
		t.Setenv(k, "")
	}
	good := fakeMultica(t, http.StatusOK)
	st := auth.NewStore()
	if err := st.Save(auth.Login{ServerURL: good.URL, Token: "mul_good", WorkspaceID: "ws-1"}); err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	if code := Run(context.Background(), api.ConfigFlags{}, &b); code != 0 || !strings.Contains(b.String(), "[ok  ] login         personal access token from tern-multica login ("+st.Path+"), saved ") ||
		!strings.Contains(b.String(), "Lab (ws-1, prefix LAB) (from your saved sign-in") || strings.Contains(b.String(), "mul_good") {
		t.Errorf("exit %d:\n%s", code, b.String())
	}
	// Another server asked for: the saved token is not used (nor sent), and doctor says why.
	b.Reset()
	if code := Run(context.Background(), api.ConfigFlags{ServerURL: "http://127.0.0.1:1"}, &b); code != ExitConfig || !strings.Contains(b.String(), "the saved sign-in is not used: saved for "+good.URL+", but --server-url is http://127.0.0.1:1") {
		t.Errorf("exit %d:\n%s", code, b.String())
	}
}

func TestSignInTextAndUsage(t *testing.T) {
	txt := SignInText(errors.New("not signed in to Multica (no token found)"))
	for _, w := range []string{"Sign in with your browser", "  tern-multica login\n", "--no-browser", "tern-multica login --token", "Settings → API tokens", "export MULTICA_TOKEN=mul_…", "multica login", "tern-multica doctor"} {
		if !strings.Contains(txt, w) {
			t.Errorf("sign-in text lacks %q", w)
		}
	}
	if strings.Index(txt, "tern-multica login") > strings.Index(txt, "MULTICA_TOKEN") {
		t.Error("the browser sign-in must come first")
	}
	fs := flag.NewFlagSet("x", flag.ContinueOnError)
	fs.String("shell", "adaptive", "layout")
	var b bytes.Buffer
	Usage(&b, fs)
	for _, w := range []string{"tern-multica login [flags]", "tern-multica logout", "tern-multica doctor", "MULTICA_TOKEN", "-shell", "management", "Keys"} {
		if !strings.Contains(b.String(), w) {
			t.Errorf("usage lacks %q", w)
		}
	}
}
