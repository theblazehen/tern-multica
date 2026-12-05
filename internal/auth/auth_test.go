package auth

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/theblazehen/tern-multica/internal/domain"
)

func TestSupportedCallbackHost(t *testing.T) {
	for h, want := range map[string]bool{
		"localhost": true, "127.0.0.1": true, // loopback
		"10.0.0.5": true, "172.16.3.4": true, "172.31.255.1": true, "192.168.1.20": true, // RFC 1918
		"172.32.0.1": false, "8.8.8.8": false, "169.254.1.1": false, // not private
		"example.com": false, "10.evil.com": false, "192.168.attacker.net": false, "my-laptop": false, // hostnames
		"::1": false, "fd00::1": false, "": false, // IPv6 is not accepted for a LAN callback
	} {
		if got := SupportedCallbackHost(h); got != want {
			t.Errorf("SupportedCallbackHost(%q) = %v, want %v", h, got, want)
		}
	}
}

func TestResolveCallbackBinding(t *testing.T) {
	never := func(string) net.IP { t.Fatal("outbound detection should not run"); return nil }
	ip := func(s string) func(string) net.IP { return func(string) net.IP { return net.ParseIP(s).To4() } }
	for _, c := range []struct {
		name, flag, app string
		detect          func(string) net.IP
		host, bind      string
		err             bool
	}{
		{"public app: loopback", "", "https://multica.ai", never, "localhost", "127.0.0.1", false},
		{"hostname app: loopback", "", "https://multica.example.com", never, "localhost", "127.0.0.1", false},
		{"flag loopback", "127.0.0.1", "https://multica.ai", never, "127.0.0.1", "0.0.0.0", false},
		{"flag LAN IP", "192.168.1.20", "https://multica.ai", never, "192.168.1.20", "0.0.0.0", false},
		{"flag hostname rejected", "my-laptop.local", "https://multica.ai", never, "", "", true},
		{"private app, same box", "", "http://192.168.1.10:3000", ip("192.168.1.10"), "localhost", "127.0.0.1", false},
		{"private app, other box", "", "http://192.168.1.10:3000", ip("192.168.1.33"), "192.168.1.33", "0.0.0.0", false},
		{"private app, detection failed", "", "http://10.0.0.2", func(string) net.IP { return nil }, "10.0.0.2", "0.0.0.0", false},
		{"private app, public outbound", "", "http://10.0.0.2", ip("100.64.0.9"), "", "", true},
	} {
		host, bind, err := ResolveCallbackBinding(c.flag, "https://api.example", c.app, c.detect)
		if (err != nil) != c.err || host != c.host || bind != c.bind {
			t.Errorf("%s: got (%q, %q, %v), want (%q, %q, err=%v)", c.name, host, bind, err, c.host, c.bind, c.err)
		}
	}
}

func TestValidateTokenPrefix(t *testing.T) {
	if err := ValidateTokenPrefix("mul_abc"); err != nil {
		t.Errorf("mul_ rejected: %v", err)
	}
	for _, bad := range []string{"", "mat_abc", "abc", "eyJ.a.b", "MUL_abc", " mul_abc"} {
		if ValidateTokenPrefix(bad) == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestSameServer(t *testing.T) {
	if !SameServer("https://API.example.com/", "https://api.example.com") {
		t.Error("trailing slash / host case should not matter")
	}
	for _, p := range [][2]string{{"https://a.example", "https://b.example"}, {"http://a.example", "https://a.example"}, {"", ""}, {"https://a.example", ""}} {
		if SameServer(p[0], p[1]) {
			t.Errorf("SameServer(%q, %q) = true", p[0], p[1])
		}
	}
}

func TestInstructions(t *testing.T) {
	u := "https://multica.example.com/login?cli_callback=x&cli_state=y"
	s := Instructions(u, "localhost", 41234, true, true)
	for _, w := range []string{"If the browser didn't open", u, "ssh -L 41234:127.0.0.1:41234 <user>@<remote-host>", "Waiting for authentication"} {
		if !strings.Contains(s, w) {
			t.Errorf("SSH instructions lack %q:\n%s", w, s)
		}
	}
	if s := Instructions(u, "localhost", 41234, false, false); strings.Contains(s, "ssh -L") || !strings.Contains(s, "Open this link") {
		t.Errorf("local, no browser:\n%s", s)
	}
	if s := Instructions(u, "192.168.1.20", 41234, true, true); !strings.Contains(s, "ALLOW_PRIVATE_CLI_CALLBACK") || strings.Contains(s, "ssh -L") {
		t.Errorf("LAN callback:\n%s", s)
	}
	if !InSSH(func(k string) string { return map[string]string{"SSH_CONNECTION": "1.2.3.4 5 6.7.8.9 22"}[k] }) || InSSH(func(string) string { return "" }) {
		t.Error("InSSH")
	}
}

func TestChooseWorkspace(t *testing.T) {
	nw := domain.Workspace{ID: "w1", Slug: "northwind", Name: "Northwind"}
	nd := domain.Workspace{ID: "w2", Slug: "northwind-design", Name: "Northwind Design"}
	if _, _, err := ChooseWorkspace(nil, "", ""); !errors.Is(err, ErrNoWorkspaces) {
		t.Errorf("none: %v", err)
	}
	if ws, ask, err := ChooseWorkspace([]domain.Workspace{nw}, "", ""); err != nil || ask || ws.ID != "w1" {
		t.Errorf("one: %v %v %v", ws, ask, err)
	}
	if _, ask, err := ChooseWorkspace([]domain.Workspace{nw, nd}, "", ""); err != nil || !ask {
		t.Errorf("several should ask: %v %v", ask, err)
	}
	if ws, ask, err := ChooseWorkspace([]domain.Workspace{nw, nd}, "", "northwind-design"); err != nil || ask || ws.ID != "w2" {
		t.Errorf("by slug: %v %v %v", ws, ask, err)
	}
	if ws, _, err := ChooseWorkspace([]domain.Workspace{nw, nd}, "w1", ""); err != nil || ws.ID != "w1" {
		t.Errorf("by id: %v %v", ws, err)
	}
	if _, _, err := ChooseWorkspace([]domain.Workspace{nw}, "", "nope"); err == nil {
		t.Error("unknown slug accepted")
	}
	if got := NewWorkspaceURL("https://multica.example.com/"); got != "https://multica.example.com/workspaces/new" {
		t.Errorf("NewWorkspaceURL = %q", got)
	}
}

func TestStoreRoundTripAndPermissions(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "cfg", "tern-multica")
	st := Store{Path: filepath.Join(dir, "login.json")}
	if _, err := st.Load(); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing file: %v", err)
	}
	in := Login{ServerURL: "https://multica.example.com/", AppURL: "https://multica.example.com", WorkspaceID: "w1", Token: "mul_secret", UserName: "Maya Chen"}
	if err := st.Save(in); err != nil {
		t.Fatal(err)
	}
	out, err := st.Load()
	if err != nil || out.Token != "mul_secret" || out.ServerURL != "https://multica.example.com" || out.WorkspaceID != "w1" || out.UserName != "Maya Chen" || out.SavedAt.IsZero() {
		t.Fatalf("round trip: %+v %v", out, err)
	}
	if runtime.GOOS != "windows" {
		fi, _ := os.Stat(st.Path)
		di, _ := os.Stat(dir)
		if fi.Mode().Perm() != 0o600 || di.Mode().Perm() != 0o700 {
			t.Errorf("perms: file %v dir %v", fi.Mode().Perm(), di.Mode().Perm())
		}
		// A pre-existing, too-open directory is tightened.
		if err := os.Chmod(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := st.Save(in); err != nil {
			t.Fatal(err)
		}
		if di, _ := os.Stat(dir); di.Mode().Perm() != 0o700 {
			t.Errorf("dir not tightened: %v", di.Mode().Perm())
		}
	}
	// Atomic: no temporary file is left behind, and a second save replaces the first.
	in.WorkspaceID = "w2"
	if err := st.Save(in); err != nil {
		t.Fatal(err)
	}
	ents, _ := os.ReadDir(dir)
	if len(ents) != 1 || ents[0].Name() != "login.json" {
		t.Errorf("dir has %v", ents)
	}
	if out, _ := st.Load(); out.WorkspaceID != "w2" {
		t.Errorf("second save: %+v", out)
	}
	if removed, err := st.Remove(); !removed || err != nil {
		t.Errorf("remove: %v %v", removed, err)
	}
	if removed, err := st.Remove(); removed || err != nil {
		t.Errorf("second remove: %v %v", removed, err)
	}
	// A login without a server is refused (it could not be matched to its server).
	_ = os.WriteFile(st.Path, []byte(`{"token":"mul_x"}`), 0o600)
	if _, err := st.Load(); err == nil {
		t.Error("login without server_url accepted")
	}
}

func TestDefaultPath(t *testing.T) {
	env := func(m map[string]string) func(string) (string, bool) {
		return func(k string) (string, bool) { v, ok := m[k]; return v, ok }
	}
	home, xdg, appdata := t.TempDir(), t.TempDir(), t.TempDir() // absolute on every OS
	// An absolute XDG_CONFIG_HOME wins everywhere, Windows included.
	if got := DefaultPath(env(map[string]string{"XDG_CONFIG_HOME": xdg, "APPDATA": appdata}), home); got != filepath.Join(xdg, "tern-multica", "login.json") {
		t.Errorf("XDG: %s", got)
	}
	// Otherwise (unset or relative): %APPDATA% on Windows, ~/.config elsewhere (macOS too).
	want := filepath.Join(home, ".config", "tern-multica", "login.json")
	if runtime.GOOS == "windows" {
		want = filepath.Join(appdata, "tern-multica", "login.json")
	}
	for _, m := range []map[string]string{{"APPDATA": appdata}, {"XDG_CONFIG_HOME": "relative", "APPDATA": appdata}} {
		if got := DefaultPath(env(m), home); got != want {
			t.Errorf("%v: %s, want %s", m, got, want)
		}
	}
	if got := DefaultPath(env(nil), ""); got != "" {
		t.Errorf("no home: %q", got)
	}
}
