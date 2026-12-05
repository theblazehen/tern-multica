package cli

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"golang.org/x/term"

	"github.com/theblazehen/tern-multica/internal/api"
	"github.com/theblazehen/tern-multica/internal/auth"
	"github.com/theblazehen/tern-multica/internal/domain"
)

// loginCmd is `tern-multica login` and `tern-multica logout`, with its streams and seams injectable for tests.
type loginCmd struct {
	in       *bufio.Reader
	out      io.Writer // results and prompts (stderr in production, like the multica CLI)
	getenv   func(string) string
	open     auth.Opener
	store    auth.Store
	hc       *http.Client
	secret   func() (string, error) // reads a token without echo
	hostname string
}

func newLoginCmd() *loginCmd {
	in := bufio.NewReader(os.Stdin)
	return &loginCmd{in: in, out: os.Stderr, getenv: os.Getenv, open: auth.OpenBrowser, store: auth.NewStore(),
		hc: &http.Client{Timeout: 30 * time.Second},
		secret: func() (string, error) {
			fd := int(os.Stdin.Fd())
			if term.IsTerminal(fd) {
				b, err := term.ReadPassword(fd)
				fmt.Fprintln(os.Stderr)
				return string(b), err
			}
			return in.ReadString('\n')
		}}
}

// tokenFlag is --token with an optional value: `--token` alone prompts, `--token=mul_…` and `--token mul_…`
// (the form people type, as with the multica CLI) carry the token.
type tokenFlag struct {
	set bool
	val string
}

func (t *tokenFlag) String() string { return "" }
func (t *tokenFlag) Set(v string) error {
	t.set = true
	if v != "true" {
		t.val = v
	}
	return nil
}
func (t *tokenFlag) IsBoolFlag() bool { return true }

const loginUsage = `Usage: tern-multica login [flags]

Signs in to Multica with your browser, like ` + "`multica login`" + `: a sign-in page opens, and after you sign in
there tern-multica saves a personal access token (valid 90 days) and your workspace in its own config
file. Without a browser here (SSH, a container), open the printed link anywhere; over SSH, forward the
printed port first. --token signs in with a token you already have instead.

Flags:
`

// login runs `tern-multica login`; it returns the exit code.
func (c *loginCmd) login(ctx context.Context, args []string) int {
	fs := flag.NewFlagSet("tern-multica login", flag.ContinueOnError)
	fs.SetOutput(c.out)
	var f api.ConfigFlags
	var tok tokenFlag
	fs.StringVar(&f.ServerURL, "server-url", "", "Multica API base URL (env MULTICA_SERVER_URL; default: the saved login's, the multica CLI's, else "+api.DefaultServerURL+")")
	fs.StringVar(&f.AppURL, "app-url", "", "Multica web app URL, where you sign in (env MULTICA_APP_URL; asked for when unknown)")
	fs.StringVar(&f.WorkspaceID, "workspace-id", "", "use this workspace (UUID) instead of asking")
	fs.StringVar(&f.WorkspaceSlug, "workspace-slug", "", "use this workspace (slug, e.g. northwind) instead of asking")
	fs.StringVar(&f.Profile, "profile", "", "multica CLI profile to read the server and app URL from (env MULTICA_PROFILE)")
	callbackHost := fs.String("callback-host", "", "callback host the browser can reach: localhost (default), 127.0.0.1, or this machine's RFC 1918 LAN IPv4 when the server sets ALLOW_PRIVATE_CLI_CALLBACK=true")
	noBrowser := fs.Bool("no-browser", false, "do not open a browser; print the sign-in link only")
	fs.Var(&tok, "token", "sign in with a personal access token (mul_…) instead of the browser; prompts without echo when no value is given")
	fs.Usage = func() {
		fmt.Fprint(c.out, loginUsage)
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	// `--token mul_…`: the value lands as the first argument; take it and parse the flags after it.
	if rest := fs.Args(); tok.set && tok.val == "" && len(rest) > 0 && !strings.HasPrefix(rest[0], "-") {
		tok.val = rest[0]
		if err := fs.Parse(rest[1:]); err != nil {
			return 2
		}
	}
	if len(fs.Args()) > 0 {
		fmt.Fprintf(c.out, "tern-multica login: unexpected argument %q\n", fs.Args()[0])
		return 2
	}

	cfg, _ := api.DiscoverConfig(api.ConfigFlags{ServerURL: f.ServerURL, AppURL: f.AppURL, Profile: f.Profile})
	server := cfg.ServerURL
	var cred auth.Credential
	if tok.set {
		token := strings.TrimSpace(tok.val)
		if token == "" {
			fmt.Fprint(c.out, "Paste your personal access token (mul_…; input hidden): ")
			s, err := c.secret()
			if err != nil && strings.TrimSpace(s) == "" {
				fmt.Fprintln(c.out, "tern-multica login: no token given")
				return 1
			}
			token = strings.TrimSpace(s)
		}
		if err := auth.ValidateTokenPrefix(token); err != nil {
			fmt.Fprintln(c.out, "tern-multica login:", err)
			return 1
		}
		vctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		u, err := auth.Verify(vctx, c.hc, server, token)
		cancel()
		if err != nil {
			if auth.IsUnauthorized(err) {
				fmt.Fprintln(c.out, "Multica didn't accept that token: make sure it is valid and not expired, then run `tern-multica login --token` again.")
			} else {
				fmt.Fprintln(c.out, "Couldn't check the token with", server+":", err)
			}
			return 1
		}
		cred = auth.Credential{ServerURL: server, AppURL: cfg.AppURL, Token: token, User: u}
	} else {
		appURL := cfg.AppURL
		if appURL == "" {
			var ok bool
			if appURL, ok = c.askAppURL(server); !ok {
				return 1
			}
		}
		fl, err := auth.Start(ctx, auth.Options{ServerURL: server, AppURL: appURL, CallbackHost: *callbackHost, HTTPClient: c.hc, Hostname: c.hostname})
		if err != nil {
			fmt.Fprintln(c.out, "tern-multica login:", err)
			return 1
		}
		opened := !*noBrowser
		if opened {
			fmt.Fprintln(c.out, "Opening your browser to sign in to Multica…")
			if err := c.open(fl.LoginURL()); err != nil {
				fmt.Fprintf(c.out, "Could not open a browser here (%v).\n", err)
			}
		}
		fmt.Fprint(c.out, auth.Instructions(fl.LoginURL(), fl.CallbackHost(), fl.Port(), auth.InSSH(c.getenv), opened))
		cred, err = fl.Wait(ctx)
		switch {
		case err == nil:
		case errors.Is(err, context.Canceled), errors.Is(err, auth.ErrCancelled):
			fmt.Fprintln(c.out, "Sign-in cancelled.")
			return 1
		default:
			fmt.Fprintln(c.out, "tern-multica login:", err)
			return 1
		}
	}
	fmt.Fprintf(c.out, "Signed in as %s on %s.\n", cred.User.Display(), cred.ServerURL)

	code := 0
	ws, err := c.workspace(ctx, cred, f)
	if err != nil && !errors.Is(err, auth.ErrNoWorkspaces) {
		fmt.Fprintln(c.out, "tern-multica login:", err)
		code = 1 // the sign-in is still saved below
	}
	if err := c.store.Save(auth.NewLogin(cred, ws)); err != nil {
		fmt.Fprintln(c.out, "tern-multica login:", err)
		return 1
	}
	switch {
	case ws != nil:
		fmt.Fprintf(c.out, "Workspace: %s (%s).\n", ws.Name, ws.Slug)
	case errors.Is(err, auth.ErrNoWorkspaces):
		fmt.Fprintf(c.out, "Your account has no workspace yet. Create one at %s, then start tern-multica: it asks which workspace to show.\n", auth.NewWorkspaceURL(cred.AppURL))
	default:
		fmt.Fprintln(c.out, "No workspace saved: tern-multica asks for one when it starts (or run `tern-multica login --workspace-slug SLUG`).")
	}
	fmt.Fprintf(c.out, "Saved to %s. The token is valid for %d days; `tern-multica logout` removes it from this machine.\n", c.store.Path, auth.TokenDays)
	for _, k := range []string{"MULTICA_TOKEN", "MULTICA_WORKSPACE_ID", "MULTICA_WORKSPACE_SLUG"} {
		if strings.TrimSpace(c.getenv(k)) != "" {
			fmt.Fprintf(c.out, "Note: %s is set in this environment and wins over the saved sign-in.\n", k)
		}
	}
	return code
}

// askAppURL asks for the web app URL of a server whose app URL nobody configured, suggesting the server URL
// (many deployments serve the web app and /api on one origin). Enter accepts the suggestion.
func (c *loginCmd) askAppURL(server string) (string, bool) {
	fmt.Fprintf(c.out, "tern-multica doesn't know where the web app of %s is (self-hosted?).\n", server)
	for range 3 {
		fmt.Fprintf(c.out, "Multica web app URL, where you open Multica in the browser [%s]: ", server)
		line, err := c.in.ReadString('\n')
		v := strings.TrimRight(strings.TrimSpace(line), "/")
		if v == "" {
			if err != nil {
				fmt.Fprintln(c.out, "\ntern-multica login: no web app URL; pass --app-url https://…")
				return "", false
			}
			v = server
		}
		if u, perr := url.Parse(v); perr == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" {
			return v, true
		}
		fmt.Fprintln(c.out, "That isn't a web address; enter one starting with https:// (or http://).")
	}
	return "", false
}

// workspace lists the account's workspaces (GET /api/workspaces) and picks one: the flag's, the only one, or
// the one the person chooses from a numbered list. nil with auth.ErrNoWorkspaces when there are none.
func (c *loginCmd) workspace(ctx context.Context, cred auth.Credential, f api.ConfigFlags) (*domain.Workspace, error) {
	cl, err := api.New(api.Config{ServerURL: cred.ServerURL, Token: cred.Token}, api.WithHTTPClient(c.hc), api.WithRetries(0, 0))
	if err != nil {
		return nil, err
	}
	wctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	list, err := cl.Workspaces(wctx)
	cancel()
	if err != nil {
		return nil, fmt.Errorf("list workspaces: %w", err)
	}
	ws, ask, err := auth.ChooseWorkspace(list, f.WorkspaceID, f.WorkspaceSlug)
	if err != nil {
		return nil, err
	}
	if !ask {
		return &ws, nil
	}
	fmt.Fprintln(c.out, "Your workspaces:")
	for i, w := range list {
		fmt.Fprintf(c.out, "  %d) %s (%s)\n", i+1, w.Name, w.Slug)
	}
	for range 3 {
		fmt.Fprintf(c.out, "Which workspace should tern-multica show? [1-%d]: ", len(list))
		line, err := c.in.ReadString('\n')
		if n, cerr := strconv.Atoi(strings.TrimSpace(line)); cerr == nil && n >= 1 && n <= len(list) {
			return &list[n-1], nil
		}
		if err != nil {
			fmt.Fprintln(c.out)
			return nil, errors.New("no workspace chosen")
		}
		fmt.Fprintf(c.out, "Enter a number from 1 to %d.\n", len(list))
	}
	return nil, errors.New("no workspace chosen")
}

// logout runs `tern-multica logout`: removes tern-multica's own login file.
func (c *loginCmd) logout(args []string) int {
	if len(args) > 0 {
		if args[0] == "-h" || args[0] == "--help" || args[0] == "-help" {
			fmt.Fprintln(c.out, "Usage: tern-multica logout\n\nRemoves the sign-in saved by `tern-multica login` from this machine.")
			return 0
		}
		fmt.Fprintf(c.out, "tern-multica logout: unexpected argument %q\n", args[0])
		return 2
	}
	removed, err := c.store.Remove()
	if err != nil {
		fmt.Fprintln(c.out, "tern-multica logout:", err)
		return 1
	}
	if !removed {
		fmt.Fprintf(c.out, "Not signed in: there is no saved sign-in at %s.\n", c.store.Path)
	} else {
		fmt.Fprintf(c.out, "Signed out: removed %s.\n", c.store.Path)
		fmt.Fprintf(c.out, "The token itself stays valid until it expires (%d days after sign-in) or you revoke it in Multica: Settings → API tokens.\n", auth.TokenDays)
	}
	cfg, _ := api.DiscoverConfig(api.ConfigFlags{})
	switch o := cfg.Origin["token"]; {
	case o == "env":
		fmt.Fprintln(c.out, "MULTICA_TOKEN is still set in this environment, so tern-multica still signs in with it.")
	case strings.HasPrefix(o, "cli-config:"):
		fmt.Fprintf(c.out, "tern-multica still finds a token in the multica CLI config (%s); `multica auth logout` removes that one.\n", strings.TrimPrefix(o, "cli-config:"))
	}
	return 0
}
