package api

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/theblazehen/tern-multica/internal/auth"
)

// TestDiscoverConfigPrecedence is the precedence matrix per setting: flag > env > tern-multica's own login >
// multica CLI config > default, plus the rule that a saved login is only ever used with its own server.
func TestDiscoverConfigPrecedence(t *testing.T) {
	home := t.TempDir()
	cfgHome := filepath.Join(home, "xdg")
	writeCLI := func(body string) {
		_ = os.MkdirAll(filepath.Join(home, ".multica"), 0o755)
		if err := os.WriteFile(filepath.Join(home, ".multica", "config.json"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	own := auth.Store{Path: filepath.Join(cfgHome, "tern-multica", "login.json")}
	saveOwn := func(l auth.Login) {
		if err := own.Save(l); err != nil {
			t.Fatal(err)
		}
	}
	env := func(m map[string]string) Env {
		m["XDG_CONFIG_HOME"] = cfgHome
		return func(k string) (string, bool) { v, ok := m[k]; return v, ok }
	}
	disc := func(f ConfigFlags, e map[string]string) (Config, error) { return discoverConfig(f, env(e), home) }

	// Nothing at all: the cloud default server and app, and a typed "not signed in".
	c, err := disc(ConfigFlags{}, map[string]string{})
	if !errors.Is(err, ErrNoToken) || c.ServerURL != DefaultServerURL || c.AppURL != auth.CloudAppURL || c.Origin["app_url"] != "default" {
		t.Fatalf("empty: %+v %v", c, err)
	}

	writeCLI(`{"server_url":"https://cli.example","app_url":"https://app.cli.example","workspace_id":"ws-cli","token":"mul_cli"}`)
	c, err = disc(ConfigFlags{}, map[string]string{})
	if err != nil || c.Token != "mul_cli" || c.ServerURL != "https://cli.example" || c.AppURL != "https://app.cli.example" || c.Origin["token"] != "cli-config:"+filepath.Join(home, ".multica", "config.json") {
		t.Fatalf("CLI config fallback: %+v %v", c, err)
	}

	// Own login beats the CLI config, per field.
	saveOwn(auth.Login{ServerURL: "https://own.example", AppURL: "https://app.own.example", WorkspaceID: "ws-own", Token: "mul_own"})
	c, err = disc(ConfigFlags{}, map[string]string{})
	if err != nil || c.Token != "mul_own" || c.ServerURL != "https://own.example" || c.AppURL != "https://app.own.example" || c.WorkspaceID != "ws-own" ||
		c.Origin["token"] != "login:"+own.Path || !c.Saved.Used || c.Saved.Ignored != "" {
		t.Fatalf("own login: %+v %v", c, err)
	}

	// Env beats own login; the env server equal to the saved one keeps the saved login in play.
	c, _ = disc(ConfigFlags{}, map[string]string{"MULTICA_SERVER_URL": "https://own.example/", "MULTICA_WORKSPACE_ID": "ws-env"})
	if c.Token != "mul_own" || c.WorkspaceID != "ws-env" || c.Origin["workspace_id"] != "env" {
		t.Fatalf("env + own login: %+v", c)
	}
	// Flag beats env.
	c, _ = disc(ConfigFlags{WorkspaceID: "ws-flag", AppURL: "https://app.flag.example"}, map[string]string{"MULTICA_WORKSPACE_ID": "ws-env", "MULTICA_APP_URL": "https://app.env.example"})
	if c.WorkspaceID != "ws-flag" || c.AppURL != "https://app.flag.example" {
		t.Fatalf("flag: %+v", c)
	}
	c, _ = disc(ConfigFlags{}, map[string]string{"FRONTEND_ORIGIN": "https://app.origin.example/"})
	if c.AppURL != "https://app.origin.example" || c.Origin["app_url"] != "env" {
		t.Fatalf("FRONTEND_ORIGIN: %+v", c)
	}

	// SAFETY: another server by flag or env ignores the saved login entirely (its token is not sent there).
	for _, e := range []struct {
		f ConfigFlags
		m map[string]string
	}{
		{ConfigFlags{ServerURL: "https://other.example"}, map[string]string{}},
		{ConfigFlags{}, map[string]string{"MULTICA_SERVER_URL": "https://other.example"}},
	} {
		c, _ = disc(e.f, e.m)
		if c.Token == "mul_own" || c.WorkspaceID == "ws-own" || c.AppURL == "https://app.own.example" || c.Saved.Used || c.Saved.Ignored == "" {
			t.Fatalf("different server used the saved login: %+v", c)
		}
		if c.ServerURL != "https://other.example" {
			t.Fatalf("server: %+v", c)
		}
	}

	// Realtime borrowing from the saved login follows the same rule.
	c, _ = disc(ConfigFlags{}, map[string]string{"MULTICA_TOKEN": "mat_task", "MULTICA_WORKSPACE_ID": "ws-own"})
	if c.Token != "mat_task" || c.RealtimeToken != "mul_own" || c.Origin["realtime_token"] != "login:"+own.Path {
		t.Fatalf("realtime from own login: %+v", c)
	}
	c, _ = disc(ConfigFlags{}, map[string]string{"MULTICA_TOKEN": "mat_task", "MULTICA_WORKSPACE_ID": "ws-own", "MULTICA_SERVER_URL": "https://other.example"})
	if c.RealtimeToken == "mul_own" {
		t.Fatalf("borrowed the saved token for another server: %+v", c)
	}

	// A saved login without a workspace: the CLI config's workspace (another server) is not mixed in.
	saveOwn(auth.Login{ServerURL: "https://own.example", Token: "mul_own"})
	c, err = disc(ConfigFlags{}, map[string]string{})
	if !errors.Is(err, ErrNoWorkspace) || c.WorkspaceID != "" || c.Token != "mul_own" {
		t.Fatalf("own login without workspace: %+v %v", c, err)
	}

	// Self-hosted with no app URL anywhere: unknown (asked for, never guessed).
	_ = os.Remove(filepath.Join(home, ".multica", "config.json"))
	saveOwn(auth.Login{ServerURL: "https://own.example", Token: "mul_own", WorkspaceID: "ws-own"})
	c, _ = disc(ConfigFlags{}, map[string]string{})
	if c.AppURL != "" {
		t.Fatalf("app URL guessed: %q", c.AppURL)
	}

	// An unreadable login file is reported, with the rest still resolved.
	_ = os.WriteFile(own.Path, []byte("{"), 0o600)
	c, err = disc(ConfigFlags{}, map[string]string{})
	if err == nil || errors.Is(err, ErrNoToken) || c.ServerURL != DefaultServerURL {
		t.Fatalf("corrupt login: %+v %v", c, err)
	}
}

func TestDescribeOrigin(t *testing.T) {
	for in, want := range map[string]string{"flag": "--token", "env": "MULTICA_TOKEN", "login:/c/l.json": "your saved sign-in (/c/l.json)", "cli-config:/h/.multica/config.json": "the multica CLI config (/h/.multica/config.json)"} {
		if got := DescribeOrigin(in, "MULTICA_TOKEN", "--token"); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
}
