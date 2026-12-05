// Package doctor holds what a stranger meets before the app works: the --help text, the full-screen
// "how to sign in" page shown when no credentials are found, and `tern-multica doctor`, which checks
// the server, the token kind (never the token), the workspace, realtime and Tern's TSP.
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
	"github.com/stencil-hq/tern-sdk/go/tern/ui"

	"github.com/theblazehen/tern-multica/internal/api"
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
  tern-multica doctor [flags]   check server, token kind, workspace, realtime and Tern (prints, exits)
  tern-multica version          print the version and exit (also --version)
  tern-multica --plain          print one plain-text page and exit (also what happens outside Tern)

Sign in (first match wins per setting):
  1. flags        --token mul_…  --server-url URL  --workspace-id UUID | --workspace-slug SLUG
  2. environment  MULTICA_TOKEN, MULTICA_SERVER_URL, MULTICA_WORKSPACE_ID | MULTICA_WORKSPACE_SLUG
  3. multica CLI  ~/.multica/config.json (after `+"`multica login`"+`; --profile NAME or MULTICA_PROFILE
                  picks ~/.multica/profiles/NAME/config.json)
  Server defaults to `+api.DefaultServerURL+`. Create a personal access token (mul_…) in Multica:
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

// SignInText is the plain-text explanation for a startup configuration error.
func SignInText(err error) string {
	var b strings.Builder
	fmt.Fprintf(&b, "tern-multica can't start: %v\n\n", err)
	b.WriteString("Sign in with a Multica personal access token:\n")
	b.WriteString("  1. In Multica, open Settings → API tokens and create a token (it starts with mul_).\n")
	b.WriteString("  2. Tell tern-multica, any one of:\n")
	b.WriteString("       export MULTICA_TOKEN=mul_…  MULTICA_WORKSPACE_ID=<uuid>  (MULTICA_SERVER_URL for self-hosted)\n")
	b.WriteString("       tern-multica --token mul_… --workspace-id <uuid> [--server-url https://…]\n")
	b.WriteString("       multica login   (the multica CLI's ~/.multica/config.json is read as a fallback)\n")
	b.WriteString("  3. Start it again. `tern-multica doctor` checks the setup; `tern-multica --help` lists every flag.\n")
	b.WriteString("  To look around without an account: tern-multica --source fixture:fixtures/demo (from the source tree).\n")
	return b.String()
}

// signInView is the same page for Tern: a card with the steps as code chips.
func signInView(err error) tern.View {
	code := func(s string) ui.Span { return ui.Span{T: s, S: "code"} }
	plain := func(s string) ui.Span { return ui.Span{T: s} }
	line := func(key string, spans ...ui.Span) tern.Element {
		return ui.Text{Common: ui.Common{Key: key}, Wrap: ui.WrapWord, Spans: spans}
	}
	steps := ui.Col{Common: ui.Common{Key: "steps"}, Gap: ui.GapSM, Children: []tern.Element{
		line("s1", ui.Span{T: "1  ", S: "strong"}, plain("In Multica, open "), ui.Span{T: "Settings → API tokens", S: "strong"}, plain(" and create a personal access token (it starts with "), code("mul_"), plain(").")),
		line("s2", ui.Span{T: "2  ", S: "strong"}, plain("Give it to tern-multica, any one of:")),
		line("w1", plain("     "), code("export MULTICA_TOKEN=mul_… MULTICA_WORKSPACE_ID=<uuid>"), ui.Span{T: "  (+ MULTICA_SERVER_URL when self-hosted)", S: "muted"}),
		line("w2", plain("     "), code("tern-multica --token mul_… --workspace-id <uuid>")),
		line("w3", plain("     "), code("multica login"), ui.Span{T: "  the multica CLI's ~/.multica/config.json is read as a fallback (--profile NAME)", S: "muted"}),
		line("s3", ui.Span{T: "3  ", S: "strong"}, plain("Start this pane again. "), code("tern-multica doctor"), plain(" checks the setup.")),
	}}
	card := ui.Card{Common: ui.Common{Key: "signin", Tone: ui.ToneWarning, Max: &ui.Bounds{W: ui.Ch(96)}},
		Head: ui.Spans(ui.Span{T: "Sign in to Multica", S: "title strong"}),
		Children: []tern.Element{
			line("why", plain("tern-multica shows your Multica workspace next to your agent. It needs a token and a workspace to talk to the Multica API.")),
			steps,
			line("err", ui.Span{T: "Why it stopped: " + err.Error(), S: "muted"}),
			line("try", ui.Span{T: "No account at hand? From the source tree: ", S: "muted"}, code("tern-multica --source fixture:fixtures/demo"), ui.Span{T: " (demo data).", S: "muted"}),
			line("quit", ui.Span{T: "q", S: "key"}, ui.Span{T: " closes this page.", S: "muted"}),
		}}
	return tern.View{Main: ui.Col{Common: ui.Common{Key: "page"}, Gap: ui.GapLG, Children: []tern.Element{card}}}
}

// StartupFailed explains a startup error (usually: no credentials) and returns the exit code. Inside Tern
// it draws a full-screen sign-in page until q/Esc/Enter (exit code still ExitConfig, so scripts notice);
// outside Tern it prints the same text to stderr.
func StartupFailed(ctx context.Context, err error) int {
	s, cerr := tern.Connect(ctx, tern.Options{App: "tern-multica"})
	if cerr != nil {
		fmt.Fprint(os.Stderr, SignInText(err))
		return ExitConfig
	}
	defer s.Close()
	sf, oerr := s.Open(tern.SurfaceOptions{Mode: tern.Screen, Title: "Multica: sign in", Font: tern.FontSans, Closable: true})
	if oerr != nil {
		_ = s.Close()
		fmt.Fprint(os.Stderr, SignInText(err))
		return ExitConfig
	}
	view := signInView(err)
	_ = sf.Render(view)
	_ = s.Run(ctx, func(in tern.Input) error {
		switch ev := in.(type) {
		case tern.Key:
			if ev.Name == "q" || ev.Name == "esc" || ev.Name == "escape" || ev.Name == "enter" || (ev.Ctrl && (ev.Name == "c" || ev.Name == "d")) {
				return tern.ErrStop
			}
		case *tern.Resize:
			_ = sf.Render(view)
		}
		return nil
	})
	return ExitConfig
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
	origin := func(k string) string {
		if o := cfg.Origin[k]; o != "" {
			return " (from " + o + ")"
		}
		return ""
	}
	add("server", "ok", cfg.ServerURL+origin("server_url"))
	if cfg.Token == "" {
		add("token", "fail", "none found: set MULTICA_TOKEN, pass --token or run `multica login`")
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
		add("workspace", "fail", "none: set MULTICA_WORKSPACE_ID or MULTICA_WORKSPACE_SLUG (or --workspace-id)")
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
