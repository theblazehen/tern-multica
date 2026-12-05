// Package doctor holds what a stranger meets on the command line: the --help text, the plain-text "how to
// sign in" page printed when no credentials are found outside Tern (inside Tern, internal/signin shows the
// interactive sign-in page), and `tern-multica doctor`, which checks the sign-in (never printing the token),
// the server, the workspace, realtime and Tern's TSP.
package doctor

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/stencil-hq/tern-sdk/go/tern"

	"github.com/theblazehen/tern-multica/internal/api"
	"github.com/theblazehen/tern-multica/internal/auth"
	"github.com/theblazehen/tern-multica/internal/kit"
)

// ExitConfig is the exit code for missing or unusable configuration (no token, no workspace, bad URL).
const ExitConfig = 2

// Usage writes the --help page: what it is, how to sign in, the flags, the modes and the keys.
func Usage(w io.Writer, fs *flag.FlagSet) {
	fmt.Fprint(w, `tern-multica: your Multica workspace (issues, board, inbox, chat, autopilots) drawn by Tern,
next to your coding agent. Talks to the Multica HTTP API only; never touches your agent.

Usage:
  tern-multica [flags]          run inside a Tern pane (e.g. tern split @focused right -- tern-multica)
  tern-multica login [flags]    sign in with your browser and choose a workspace (--help for its flags)
  tern-multica logout           remove the saved sign-in from this machine
  tern-multica doctor [flags]   check sign-in, server, workspace, realtime and Tern (prints, exits)
  tern-multica version          print the version and exit (also --version)
  tern-multica --plain          print one plain-text page and exit (also what happens outside Tern)

Sign in:
  tern-multica login            opens Multica in your browser, saves a personal access token (90 days)
                                and your workspace in `+savedPath()+`.
                                No browser here (SSH)? It prints a link to open anywhere (--no-browser).
                                Started without a sign-in, the app shows the same "Sign in with browser"
                                page in its pane and continues into your workspace.
  Other ways (first match wins per setting):
  1. flags        --token mul_…  --server-url URL  --workspace-id UUID | --workspace-slug SLUG
  2. environment  MULTICA_TOKEN, MULTICA_SERVER_URL, MULTICA_WORKSPACE_ID | MULTICA_WORKSPACE_SLUG
  3. tern-multica login's saved sign-in (used only for the server it was saved for)
  4. multica CLI  ~/.multica/config.json (after `+"`multica login`"+`; --profile NAME or MULTICA_PROFILE
                  picks ~/.multica/profiles/NAME/config.json)
  Server defaults to `+api.DefaultServerURL+`. A personal access token (mul_…) comes from Multica:
  Settings → API tokens. An agent task token (mat_…) works for issues, but the server keeps the
  inbox and chat for people (and an agent has no saved views or pins of its own); realtime then
  falls back to polling.

Layout: one adaptive app; the pane width picks the mode (--mode to force it):
  compact     < 70 columns (a ~430 px column beside the agent): one view, prev/next chips
  companion   70-129 columns (~865 px, or a strip under the agent): tabs + pinned-ticket strip
  management  >= 130 columns (a laptop screen, a monitor): folders | list | reading pane, like a mail client

Keys (always shown in the legend at the bottom): j/k move, enter open, esc back, tab/[ ] switch,
  / search, f filter, p pin a ticket to this window, ? all keys, q quit.

Flags:
`)
	fs.SetOutput(w)
	fs.PrintDefaults()
	fmt.Fprint(w, `
Trouble? Run `+"`tern-multica doctor`"+`. Docs: https://github.com/theblazehen/tern-multica/tree/main/docs
`)
}

// savedPath is where `tern-multica login` saves, for the help text (~ for the home directory).
func savedPath() string {
	p := auth.NewStore().Path
	if home, err := os.UserHomeDir(); err == nil && home != "" && strings.HasPrefix(p, home+string(os.PathSeparator)) {
		p = "~" + p[len(home):]
	}
	return p
}

// SignInText is the plain-text explanation for a startup configuration error (outside Tern, or --plain).
func SignInText(err error) string {
	var b strings.Builder
	fmt.Fprintf(&b, "tern-multica can't start: %v\n\n", err)
	b.WriteString("Sign in with your browser:\n")
	b.WriteString("  tern-multica login\n")
	b.WriteString("then start tern-multica again. No browser here (SSH, a container)? It prints a link to open on any\n")
	b.WriteString("computer (`tern-multica login --no-browser` only prints it).\n\n")
	b.WriteString("Other ways to sign in:\n")
	b.WriteString("  tern-multica login --token   paste a personal access token (mul_…, from Settings → API tokens)\n")
	b.WriteString("  export MULTICA_TOKEN=mul_…  MULTICA_WORKSPACE_SLUG=<slug>  (+ MULTICA_SERVER_URL when self-hosted)\n")
	b.WriteString("  multica login                the multica CLI's ~/.multica/config.json is read as a fallback\n\n")
	b.WriteString("`tern-multica doctor` checks the setup; `tern-multica --help` lists every flag.\n")
	b.WriteString("To look around without an account: tern-multica --source fixture:fixtures/demo (from the source tree).\n")
	return b.String()
}

// check is one doctor line.
type check struct {
	name, status, detail string // status: ok, warn, fail, skip
}

// Run is `tern-multica doctor`: prints each check and returns 0 when the app can work (warnings allowed), 1
// when a required check failed, ExitConfig when configuration is missing. Never prints a token.
func Run(ctx context.Context, f api.ConfigFlags, w io.Writer) int {
	var checks []check
	add := func(name, status, detail string) { checks = append(checks, check{name, status, detail}) }
	defer func() { printChecks(w, checks) }()

	cfg, err := api.DiscoverConfig(f)
	names := map[string][2]string{"server_url": {"MULTICA_SERVER_URL", "--server-url"}, "token": {"MULTICA_TOKEN", "--token"},
		"workspace_id": {"MULTICA_WORKSPACE_ID", "--workspace-id"}, "workspace_slug": {"MULTICA_WORKSPACE_SLUG", "--workspace-slug"}}
	origin := func(k string) string {
		switch o := cfg.Origin[k]; {
		case o == "":
			return ""
		case strings.HasPrefix(o, "login:"):
			return " (from your saved sign-in)" // the login line names the file
		default:
			return " (from " + api.DescribeOrigin(o, names[k][0], names[k][1]) + ")"
		}
	}
	add(loginCheck(cfg))
	add("server", "ok", cfg.ServerURL+origin("server_url"))
	if cfg.Token == "" {
		add("token", "fail", "none found: run `tern-multica login` (or set MULTICA_TOKEN)")
	} else {
		st, note := "ok", ""
		switch api.TokenKind(cfg.Token) {
		case "mul":
			note = "personal access token (mul_)"
		case "mat":
			st, note = "warn", "agent task token (mat_): inbox and chat need a personal access token (mul_); no personal saved views or pins"
		case "jwt":
			note = "session token (JWT)"
		default:
			st, note = "warn", "unrecognised token format"
		}
		add("token", st, note+origin("token"))
	}
	ws := cfg.WorkspaceID
	if ws == "" {
		ws = cfg.WorkspaceSlug
	}
	if ws == "" {
		add("workspace", "fail", "none chosen: run `tern-multica login` to choose one (or set MULTICA_WORKSPACE_SLUG)")
	}
	add(ternCheck(ctx))
	if err != nil {
		if cfg.Token != "" && ws != "" { // the token/workspace lines above already say what is missing
			add("config", "fail", err.Error())
		}
		return ExitConfig
	}
	cl, err := api.New(cfg, api.WithRetries(0, 0))
	if err != nil {
		add("api", "fail", err.Error())
		return ExitConfig
	}
	failed := false
	cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	t0 := time.Now()
	me, err := cl.Me(cctx)
	if err != nil {
		add("reachability", "fail", explain(err))
		return 1
	}
	add("reachability", "ok", fmt.Sprintf("answered in %v", time.Since(t0).Round(time.Millisecond)))
	who := me.Name
	if who == "" {
		who = "(no name)"
	}
	add("signed in as", "ok", who)
	wsp, err := cl.Workspace(cctx)
	if err != nil {
		add("workspace", "fail", ws+origin("workspace_id")+": "+explain(err))
		failed = true
	} else {
		add("workspace", "ok", fmt.Sprintf("%s (%s, prefix %s)%s", wsp.Name, wsp.ID, wsp.IssuePrefix, origin("workspace_id")))
	}
	if _, err := cl.InboxUnreadCount(cctx); err != nil {
		st := "warn"
		if !api.IsHumanOnly(err) {
			st = "fail"
		}
		add("inbox/chat", st, explain(err))
	} else {
		add("inbox/chat", "ok", "available")
	}
	add(realtimeCheck(ctx, cfg))
	if failed {
		return 1
	}
	return 0
}

func explain(err error) string {
	if api.IsHumanOnly(err) {
		return "refused for this token kind (needs a personal access token, mul_)"
	}
	p := kit.Explain(err)
	return p.Title + ". " + p.Fix + " [" + err.Error() + "]"
}

// loginCheck says where the credential comes from (the saved sign-in, the environment, a flag or the multica
// CLI config) and its kind, never the token, and whether a saved sign-in was skipped.
func loginCheck(cfg api.Config) (string, string, string) {
	kind := map[string]string{"mul": "personal access token", "mat": "agent task token", "jwt": "session token"}[api.TokenKind(cfg.Token)]
	if kind == "" {
		kind = "token"
	}
	o := cfg.Origin["token"]
	var detail string
	switch {
	case cfg.Token == "":
		detail = "not signed in: run `tern-multica login`"
		if cfg.Saved.Ignored != "" {
			detail += " (the saved sign-in is not used: " + cfg.Saved.Ignored + ")"
		}
		return "login", "fail", detail
	case strings.HasPrefix(o, "login:"):
		detail = kind + " from tern-multica login (" + cfg.Saved.Path + ")"
		if !cfg.Saved.SavedAt.IsZero() {
			detail += fmt.Sprintf(", saved %s; browser sign-ins last %d days", cfg.Saved.SavedAt.Local().Format("2006-01-02"), auth.TokenDays)
		}
	default:
		detail = kind + " from " + api.DescribeOrigin(o, "the environment (MULTICA_TOKEN)", "the --token flag")
		if cfg.Saved.Used {
			detail += ", which wins over your tern-multica login"
		}
	}
	if cfg.Saved.Ignored != "" {
		return "login", "warn", detail + "; the saved sign-in is not used: " + cfg.Saved.Ignored
	}
	return "login", "ok", detail
}

func ternCheck(ctx context.Context) (string, string, string) {
	s, err := tern.Connect(ctx, tern.Options{App: "tern-multica-doctor"})
	if err != nil {
		if errors.Is(err, tern.ErrUnsupported) {
			return "tern", "warn", "TSP not available here (not a Tern pane, or inside screen/zellij/tmux without @tern-tsp): the app would print plain text and exit"
		}
		return "tern", "fail", err.Error()
	}
	c := s.Caps()
	_ = s.Close()
	return "tern", "ok", fmt.Sprintf("TSP available: %s %s, %d columns", c.Term, c.Ver, c.Cols)
}

func realtimeCheck(ctx context.Context, cfg api.Config) (string, string, string) {
	if api.TokenKind(cfg.Token) == "mat" && cfg.RealtimeToken == "" {
		return "realtime", "warn", "unavailable with an agent task token (mat_); the app polls every 15 s (--realtime-token mul_… enables it)"
	}
	rctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	rt := api.NewRealtime(cfg, api.WithBackoff(time.Hour, time.Hour))
	done := make(chan error, 1)
	go func() { done <- rt.Run(rctx) }()
	for {
		select {
		case ev, ok := <-rt.Events():
			if !ok {
				err := <-done
				if errors.Is(err, api.ErrRealtimeAuth) {
					return "realtime", "warn", "the socket refused the token (" + err.Error() + "); the app polls instead"
				}
				return "realtime", "warn", "no connection in 10 s; the app polls instead"
			}
			switch ev.Type {
			case api.ConnConnected:
				cancel()
				return "realtime", "ok", "websocket connected and authenticated"
			case api.ConnDisconnected:
				cancel()
				return "realtime", "warn", "websocket failed (" + ev.Error + "); the app keeps retrying with backoff"
			}
		case <-rctx.Done():
			return "realtime", "warn", "no answer from /ws in 10 s; the app keeps retrying"
		}
	}
}

func printChecks(w io.Writer, checks []check) {
	mark := map[string]string{"ok": "ok  ", "warn": "warn", "fail": "FAIL", "skip": "skip"}
	fmt.Fprintln(w, "tern-multica doctor")
	for _, c := range checks {
		fmt.Fprintf(w, "  [%s] %-13s %s\n", mark[c.status], c.name, c.detail)
	}
}
