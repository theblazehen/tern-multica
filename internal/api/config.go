package api

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// DefaultServerURL is the Multica cloud API, the same default the multica CLI uses.
const DefaultServerURL = "https://api.multica.ai"

// Config is everything the REST and realtime clients need to reach one workspace.
// Token is a credential: never print or log it (String redacts it).
type Config struct {
	ServerURL     string
	Token         string
	WorkspaceID   string
	WorkspaceSlug string
	// RealtimeToken is a personal access token (mul_) for /ws when Token is an agent task token
	// (mat_), which /ws rejects. Discovery fills it from the multica CLI config when available.
	RealtimeToken string
	// Origin records where each field came from ("flag", "env", "cli-config:<path>", "default"),
	// for diagnostics without revealing values.
	Origin map[string]string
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

// ConfigFlags are the command-line overrides; empty fields fall through to env, then the CLI config.
type ConfigFlags struct {
	ServerURL     string
	Token         string
	WorkspaceID   string
	WorkspaceSlug string
	Profile       string // multica CLI profile name (~/.multica/profiles/<name>/config.json)
	RealtimeToken string // personal access token for /ws when Token is an agent task token
}

// Register adds --server-url, --token, --workspace-id, --workspace-slug and --profile to fs.
func (f *ConfigFlags) Register(fs *flag.FlagSet) {
	fs.StringVar(&f.ServerURL, "server-url", "", "Multica API base URL (env MULTICA_SERVER_URL)")
	fs.StringVar(&f.Token, "token", "", "personal access token (env MULTICA_TOKEN); prefer the env var")
	fs.StringVar(&f.WorkspaceID, "workspace-id", "", "workspace UUID (env MULTICA_WORKSPACE_ID)")
	fs.StringVar(&f.WorkspaceSlug, "workspace-slug", "", "workspace slug (env MULTICA_WORKSPACE_SLUG)")
	fs.StringVar(&f.Profile, "profile", "", "multica CLI profile to read credentials from (env MULTICA_PROFILE)")
	fs.StringVar(&f.RealtimeToken, "realtime-token", "", "personal access token (mul_) for /ws when the main token is an agent task token (env MULTICA_REALTIME_TOKEN)")
}

// cliConfig mirrors the subset of the multica CLI's config.json we read
// (server/internal/cli/config.go CLIConfig).
type cliConfig struct {
	ServerURL   string `json:"server_url"`
	WorkspaceID string `json:"workspace_id"`
	Token       string `json:"token"`
}

// Env is the environment lookup used by discovery (os.LookupEnv in production).
type Env func(string) (string, bool)

// DiscoverConfig resolves the config per field: flags, then env (MULTICA_TOKEN,
// MULTICA_SERVER_URL, MULTICA_WORKSPACE_ID, MULTICA_WORKSPACE_SLUG), then the multica CLI's
// config file (read-only; see cliConfigPaths), then DefaultServerURL. When the token is an agent
// task token (mat_) the CLI config's PAT, if any, becomes RealtimeToken. --profile or
// MULTICA_PROFILE (ours; the CLI itself only has --profile) select a named CLI profile.
func DiscoverConfig(f ConfigFlags) (Config, error) {
	home, _ := os.UserHomeDir()
	return discoverConfig(f, os.LookupEnv, home)
}

func discoverConfig(f ConfigFlags, env Env, home string) (Config, error) {
	c := Config{Origin: map[string]string{}}
	pick := func(name string, dst *string, flagVal, envKey string) {
		if flagVal != "" {
			*dst, c.Origin[name] = flagVal, "flag"
			return
		}
		if v, ok := env(envKey); ok && strings.TrimSpace(v) != "" {
			*dst, c.Origin[name] = strings.TrimSpace(v), "env"
		}
	}
	pick("server_url", &c.ServerURL, f.ServerURL, "MULTICA_SERVER_URL")
	pick("token", &c.Token, f.Token, "MULTICA_TOKEN")
	pick("workspace_id", &c.WorkspaceID, f.WorkspaceID, "MULTICA_WORKSPACE_ID")
	pick("workspace_slug", &c.WorkspaceSlug, f.WorkspaceSlug, "MULTICA_WORKSPACE_SLUG")
	pick("realtime_token", &c.RealtimeToken, f.RealtimeToken, "MULTICA_REALTIME_TOKEN")

	if c.ServerURL == "" || c.Token == "" || (c.WorkspaceID == "" && c.WorkspaceSlug == "") || TokenKind(c.Token) == "mat" {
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
				return c, fmt.Errorf("read multica CLI config %s: %w", path, err)
			}
			src := "cli-config:" + path
			fill := func(name string, dst *string, v string) {
				if *dst == "" && v != "" {
					*dst, c.Origin[name] = v, src
				}
			}
			fill("server_url", &c.ServerURL, cc.ServerURL)
			fill("token", &c.Token, cc.Token)
			if c.WorkspaceSlug == "" {
				fill("workspace_id", &c.WorkspaceID, cc.WorkspaceID)
			}
			// An agent task token cannot open /ws; borrow the CLI's PAT for realtime only,
			// and only when it is for the same workspace.
			if c.RealtimeToken == "" && TokenKind(c.Token) == "mat" && TokenKind(cc.Token) == "mul" &&
				(cc.WorkspaceID == "" || c.WorkspaceID == "" || cc.WorkspaceID == c.WorkspaceID) {
				c.RealtimeToken, c.Origin["realtime_token"] = cc.Token, src
			}
			break
		}
	}
	if c.ServerURL == "" {
		c.ServerURL, c.Origin["server_url"] = DefaultServerURL, "default"
	}
	c.ServerURL = strings.TrimRight(c.ServerURL, "/")
	if c.Token == "" {
		return c, errors.New("no Multica token: set MULTICA_TOKEN, pass --token, or log in with the multica CLI")
	}
	if c.WorkspaceID == "" && c.WorkspaceSlug == "" {
		return c, errors.New("no Multica workspace: set MULTICA_WORKSPACE_ID or MULTICA_WORKSPACE_SLUG")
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
