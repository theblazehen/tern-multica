package api

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/theblazehen/tern-multica/internal/auth"
)

// DefaultServerURL is the Multica cloud API, the same default the multica CLI uses.
const DefaultServerURL = auth.CloudServerURL

// Sentinel configuration errors from DiscoverConfig; match with errors.Is.
var (
	ErrNoToken     = errors.New("not signed in to Multica (no token found)")
	ErrNoWorkspace = errors.New("no Multica workspace chosen")
)

// Config is everything the REST and realtime clients need to reach one workspace.
// Token is a credential: never print or log it (String redacts it).
type Config struct {
	ServerURL     string
	Token         string
	WorkspaceID   string
	WorkspaceSlug string
	// RealtimeToken is a personal access token (mul_) for /ws when Token is an agent task token
	// (mat_), which /ws rejects. Discovery fills it from the saved login or the multica CLI config.
	RealtimeToken string
	// AppURL is the Multica web app (its /login page starts a browser sign-in); not the API.
	// Empty when unknown (a self-hosted server with no app URL configured anywhere).
	AppURL string
	// Origin records where each field came from ("flag", "env", "login:<path>",
	// "cli-config:<path>", "default"), for diagnostics without revealing values.
	Origin map[string]string
	// Saved describes tern-multica's own login file (`tern-multica login`), for doctor.
	Saved SavedLogin
}

// SavedLogin is what discovery found in tern-multica's own login file.
type SavedLogin struct {
	Path      string // the file (may not exist)
	Found     bool   // the file exists and parsed
	Used      bool   // it supplied at least one setting
	ServerURL string // the server it was saved for
	// Ignored is why a found login was not used (another server was asked for), "" otherwise.
	Ignored string
	SavedAt time.Time // when it was saved (zero if unknown)
}

// String renders the config with the token redacted.
func (c Config) String() string {
	tok := "<none>"
	if c.Token != "" {
		tok = TokenKind(c.Token) + "…(redacted)"
	}
	if c.RealtimeToken != "" {
		tok += " realtime_token=" + TokenKind(c.RealtimeToken) + "…(redacted)"
	}
	return fmt.Sprintf("server=%s workspace_id=%s workspace_slug=%s token=%s", c.ServerURL, c.WorkspaceID, c.WorkspaceSlug, tok)
}

// TokenKind returns the token's prefix class: "mul" (personal access token), "mat" (agent task
// token), "jwt" or "unknown". Only the class is ever shown, never the value.
func TokenKind(tok string) string {
	switch {
	case strings.HasPrefix(tok, "mul_"):
		return "mul"
	case strings.HasPrefix(tok, "mat_"):
		return "mat"
	case strings.Count(tok, ".") == 2:
		return "jwt"
	}
	return "unknown"
}

// DescribeOrigin names a Config.Origin value in words for messages ("MULTICA_TOKEN", "your saved sign-in
// (~/.config/tern-multica/login.json)", …); envName and flagName name the setting's variable and flag.
func DescribeOrigin(origin, envName, flagName string) string {
	switch {
	case origin == "flag":
		return flagName
	case origin == "env":
		return envName
	case origin == "default":
		return "the default"
	case strings.HasPrefix(origin, "login:"):
		return "your saved sign-in (" + strings.TrimPrefix(origin, "login:") + ")"
	case strings.HasPrefix(origin, "cli-config:"):
		return "the multica CLI config (" + strings.TrimPrefix(origin, "cli-config:") + ")"
	}
	return origin
}

// ConfigFlags are the command-line overrides; empty fields fall through to env, then tern-multica's own
// login, then the multica CLI config.
type ConfigFlags struct {
	ServerURL     string
	AppURL        string // the Multica web app, for browser sign-in
	Token         string
	WorkspaceID   string
	WorkspaceSlug string
	Profile       string // multica CLI profile name (~/.multica/profiles/<name>/config.json)
	RealtimeToken string // personal access token for /ws when Token is an agent task token
}

// Register adds --server-url, --app-url, --token, --workspace-id, --workspace-slug, --profile and
// --realtime-token to fs.
func (f *ConfigFlags) Register(fs *flag.FlagSet) {
	fs.StringVar(&f.ServerURL, "server-url", "", "Multica API base URL (env MULTICA_SERVER_URL)")
	fs.StringVar(&f.AppURL, "app-url", "", "Multica web app URL, where browser sign-in happens (env MULTICA_APP_URL)")
	fs.StringVar(&f.Token, "token", "", "personal access token (env MULTICA_TOKEN); `tern-multica login` is easier")
	fs.StringVar(&f.WorkspaceID, "workspace-id", "", "workspace UUID (env MULTICA_WORKSPACE_ID)")
	fs.StringVar(&f.WorkspaceSlug, "workspace-slug", "", "workspace slug (env MULTICA_WORKSPACE_SLUG)")
	fs.StringVar(&f.Profile, "profile", "", "multica CLI profile to read credentials from (env MULTICA_PROFILE)")
	fs.StringVar(&f.RealtimeToken, "realtime-token", "", "personal access token (mul_) for /ws when the main token is an agent task token (env MULTICA_REALTIME_TOKEN)")
}

// cliConfig mirrors the subset of the multica CLI's config.json we read
// (server/internal/cli/config.go CLIConfig).
type cliConfig struct {
	ServerURL   string `json:"server_url"`
	AppURL      string `json:"app_url"`
	WorkspaceID string `json:"workspace_id"`
	Token       string `json:"token"`
}

// Env is the environment lookup used by discovery (os.LookupEnv in production).
type Env func(string) (string, bool)

// DiscoverConfig resolves the config per field: flags, then env (MULTICA_TOKEN, MULTICA_SERVER_URL,
// MULTICA_WORKSPACE_ID, MULTICA_WORKSPACE_SLUG, MULTICA_APP_URL or FRONTEND_ORIGIN), then tern-multica's own
// login (auth.DefaultPath, written by `tern-multica login`), then the multica CLI's config file (read-only;
// see cliConfigPaths), then DefaultServerURL (and its web app). The saved login is used only when no other
// server was asked for by flag or env: a token is never sent to a server it was not issued by. When the
// token is an agent task token (mat_), a personal token (mul_) from the saved login or the CLI config
// becomes RealtimeToken. --profile or MULTICA_PROFILE (ours; the CLI itself only has --profile) select a
// named CLI profile. Missing credentials return ErrNoToken or ErrNoWorkspace (wrapped) with the partial
// config.
func DiscoverConfig(f ConfigFlags) (Config, error) {
	home, _ := os.UserHomeDir()
	return discoverConfig(f, os.LookupEnv, home)
}

func discoverConfig(f ConfigFlags, env Env, home string) (Config, error) {
	c := Config{Origin: map[string]string{}}
	pick := func(name string, dst *string, flagVal string, envKeys ...string) {
		if flagVal != "" {
			*dst, c.Origin[name] = flagVal, "flag"
			return
		}
		for _, k := range envKeys {
			if v, ok := env(k); ok && strings.TrimSpace(v) != "" {
				*dst, c.Origin[name] = strings.TrimSpace(v), "env"
				return
			}
		}
	}
	pick("server_url", &c.ServerURL, f.ServerURL, "MULTICA_SERVER_URL")
	pick("app_url", &c.AppURL, f.AppURL, "MULTICA_APP_URL", "FRONTEND_ORIGIN")
	pick("token", &c.Token, f.Token, "MULTICA_TOKEN")
	pick("workspace_id", &c.WorkspaceID, f.WorkspaceID, "MULTICA_WORKSPACE_ID")
	pick("workspace_slug", &c.WorkspaceSlug, f.WorkspaceSlug, "MULTICA_WORKSPACE_SLUG")
	pick("realtime_token", &c.RealtimeToken, f.RealtimeToken, "MULTICA_REALTIME_TOKEN")
	fillFrom := func(src string) func(name string, dst *string, v string) {
		return func(name string, dst *string, v string) {
			if *dst == "" && v != "" {
				*dst, c.Origin[name] = v, src
			}
		}
	}
	// A mat_ token cannot open /ws: borrow a personal token for realtime only, for the same workspace.
	borrow := func(tok, wsID, src string) {
		if c.RealtimeToken == "" && TokenKind(c.Token) == "mat" && TokenKind(tok) == "mul" &&
			(wsID == "" || c.WorkspaceID == "" || wsID == c.WorkspaceID) {
			c.RealtimeToken, c.Origin["realtime_token"] = tok, src
		}
	}

	// An unreadable file is reported after the rest is resolved, so callers still get the server and app URL.
	var fileErr error

	// tern-multica's own login: only for its own server.
	c.Saved.Path = auth.DefaultPath(env, home)
	lg, err := auth.Store{Path: c.Saved.Path}.Load()
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		fileErr = fmt.Errorf("read tern-multica login %s: %w", c.Saved.Path, err)
	default:
		c.Saved.Found, c.Saved.ServerURL, c.Saved.SavedAt = true, lg.ServerURL, lg.SavedAt
		if c.ServerURL != "" && !auth.SameServer(c.ServerURL, lg.ServerURL) {
			by := "MULTICA_SERVER_URL"
			if c.Origin["server_url"] == "flag" {
				by = "--server-url"
			}
			c.Saved.Ignored = "saved for " + lg.ServerURL + ", but " + by + " is " + strings.TrimRight(c.ServerURL, "/")
			break
		}
		c.Saved.Used = true
		fill := fillFrom("login:" + c.Saved.Path)
		fill("server_url", &c.ServerURL, lg.ServerURL)
		fill("app_url", &c.AppURL, lg.AppURL)
		fill("token", &c.Token, lg.Token)
		if c.WorkspaceSlug == "" {
			fill("workspace_id", &c.WorkspaceID, lg.WorkspaceID)
		}
		borrow(lg.Token, lg.WorkspaceID, "login:"+c.Saved.Path)
	}
	ownToken := strings.HasPrefix(c.Origin["token"], "login:")

	if c.ServerURL == "" || c.Token == "" || (c.WorkspaceID == "" && c.WorkspaceSlug == "") || c.AppURL == "" || TokenKind(c.Token) == "mat" {
		profile := f.Profile
		if profile == "" {
			profile, _ = env("MULTICA_PROFILE")
		}
		for _, path := range cliConfigPaths(env, home, strings.TrimSpace(profile)) {
			cc, err := readCLIConfig(path)
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err != nil {
				if fileErr == nil {
					fileErr = fmt.Errorf("read multica CLI config %s: %w", path, err)
				}
				break
			}
			src := "cli-config:" + path
			fill := fillFrom(src)
			fill("server_url", &c.ServerURL, cc.ServerURL)
			sameServer := cc.ServerURL == "" || auth.SameServer(cc.ServerURL, c.ServerURL)
			fill("token", &c.Token, cc.Token)
			if c.WorkspaceSlug == "" && (!ownToken || sameServer) {
				fill("workspace_id", &c.WorkspaceID, cc.WorkspaceID)
			}
			if sameServer {
				fill("app_url", &c.AppURL, cc.AppURL)
			}
			borrow(cc.Token, cc.WorkspaceID, src)
			break
		}
	}
	if c.ServerURL == "" {
		c.ServerURL, c.Origin["server_url"] = DefaultServerURL, "default"
	}
	c.ServerURL = strings.TrimRight(c.ServerURL, "/")
	if c.AppURL == "" && auth.SameServer(c.ServerURL, auth.CloudServerURL) {
		c.AppURL, c.Origin["app_url"] = auth.CloudAppURL, "default"
	}
	c.AppURL = strings.TrimRight(c.AppURL, "/")
	if fileErr != nil {
		return c, fileErr
	}
	if c.Token == "" {
		return c, fmt.Errorf("%w: run `tern-multica login`, or set MULTICA_TOKEN", ErrNoToken)
	}
	if c.WorkspaceID == "" && c.WorkspaceSlug == "" {
		return c, fmt.Errorf("%w: run `tern-multica login` to choose one, or set MULTICA_WORKSPACE_SLUG", ErrNoWorkspace)
	}
	return c, nil
}

// cliConfigPaths lists the multica CLI config files to try, first existing wins:
// $MULTICA_TASK_CONFIG_ROOT[/profiles/<p>]/config.json (daemon-managed task), then
// ~/.multica[/profiles/<p>]/config.json.
func cliConfigPaths(env Env, home, profile string) []string {
	var out []string
	if root, ok := env("MULTICA_TASK_CONFIG_ROOT"); ok && filepath.IsAbs(strings.TrimSpace(root)) {
		root = filepath.Clean(strings.TrimSpace(root))
		if profile == "" {
			out = append(out, filepath.Join(root, "config.json"))
		} else {
			out = append(out, filepath.Join(root, "profiles", profile, "config.json"))
		}
	}
	if home != "" {
		if profile == "" {
			out = append(out, filepath.Join(home, ".multica", "config.json"))
		} else {
			out = append(out, filepath.Join(home, ".multica", "profiles", profile, "config.json"))
		}
	}
	return out
}

func readCLIConfig(path string) (cliConfig, error) {
	var cc cliConfig
	b, err := os.ReadFile(path)
	if err != nil {
		return cc, err
	}
	if err := json.Unmarshal(b, &cc); err != nil {
		return cc, fmt.Errorf("parse: %w", err)
	}
	return cc, nil
}

// SourceKind selects where data comes from.
type SourceKind int

const (
	SourceLive SourceKind = iota
	SourceFixture
)

// Source is the parsed --source flag: "live" or "fixture:<dir>".
type Source struct {
	Kind SourceKind
	Dir  string // fixture directory for SourceFixture
}

func (s Source) String() string {
	if s.Kind == SourceFixture {
		return "fixture:" + s.Dir
	}
	return "live"
}

// ParseSource parses "live" (also the empty string) or "fixture:<dir>".
func ParseSource(s string) (Source, error) {
	s = strings.TrimSpace(s)
	switch {
	case s == "" || s == "live":
		return Source{Kind: SourceLive}, nil
	case strings.HasPrefix(s, "fixture:"):
		dir := strings.TrimPrefix(s, "fixture:")
		if dir == "" {
			return Source{}, errors.New("--source fixture:<dir> needs a directory")
		}
		return Source{Kind: SourceFixture, Dir: dir}, nil
	}
	return Source{}, fmt.Errorf("invalid --source %q: want live or fixture:<dir>", s)
}

// RegisterSourceFlag adds --source (default live) to fs.
func RegisterSourceFlag(fs *flag.FlagSet) *Source {
	s := &Source{Kind: SourceLive}
	fs.Var(s, "source", "data source: live (default) or fixture:<dir>")
	return s
}

// Set implements flag.Value so a Source can be bound directly: fs.Var(&src, "source", ...).
func (s *Source) Set(v string) error {
	p, err := ParseSource(v)
	if err != nil {
		return err
	}
	*s = p
	return nil
}
