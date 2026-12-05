// Package cli is the command-line entry of cmd/tern-multica.
package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"runtime/debug"
	"time"

	"github.com/theblazehen/tern-multica/internal/api"
	"github.com/theblazehen/tern-multica/internal/app"
	"github.com/theblazehen/tern-multica/internal/doctor"
	"github.com/theblazehen/tern-multica/internal/signin"
	"github.com/theblazehen/tern-multica/internal/store"
)

// version is the release version, set at build time with
// -ldflags "-X github.com/theblazehen/tern-multica/internal/cli.version=v1.2.3".
var version = "dev"

// Version is the build's version: the ldflags value, else the module version `go install` recorded,
// else "dev".
func Version() string {
	if version != "dev" {
		return version
	}
	if bi, ok := debug.ReadBuildInfo(); ok && bi.Main.Version != "" && bi.Main.Version != "(devel)" {
		return bi.Main.Version
	}
	return version
}

// Main parses flags, opens the store and runs the app. Views and shells must already be registered
// (blank-imported by the caller's main package).
func Main() {
	var o app.Options
	var so store.Options
	fs := flag.NewFlagSet("tern-multica", flag.ExitOnError)
	so.Config.Register(fs)
	callbackHost := fs.String("callback-host", "", "callback host for the in-pane browser sign-in (as `tern-multica login --callback-host`)")
	fs.Var(&so.Source, "source", "data source: live (default) or fixture:<dir>")
	fs.StringVar(&o.Shell, "shell", "adaptive", "layout: "+fmt.Sprint(app.ShellNames()))
	fs.StringVar(&o.Mode, "mode", "auto", "adaptive layout: auto (by pane width: <70 cols compact, <130 companion, else management), compact, companion, management")
	fs.StringVar(&o.View, "view", "", "start on this view (home, window, list, board, gantt, frontier, mine, inbox, projects, views, chat, autopilots, agents); default: list with --issue, else window when a ticket is pinned, else home")
	fs.StringVar(&o.Issue, "issue", "", "open this issue (NW-42) in the --view (default: Issues, with the issue selected)")
	fs.StringVar(&o.Pin, "pin", "", "pin this issue to this Tern window (NW-42)")
	fs.StringVar(&o.Window, "window", "", "window key for pins (default: the Tern pane's identity)")
	fs.BoolVar(&o.Plain, "plain", false, "print plain text once and exit")
	fs.BoolVar(&o.Debug, "debug", false, "toast the measured pane size/density")
	showVersion := fs.Bool("version", false, "print the version and exit")
	fs.Usage = func() { doctor.Usage(os.Stderr, fs) }
	args := os.Args[1:]
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if len(args) > 0 {
		switch args[0] {
		case "version":
			fmt.Println("tern-multica", Version())
			return
		case "login":
			code := newLoginCmd().login(ctx, args[1:])
			stop()
			os.Exit(code)
		case "logout":
			code := newLoginCmd().logout(args[1:])
			stop()
			os.Exit(code)
		}
	}
	doctorCmd := len(args) > 0 && args[0] == "doctor"
	if doctorCmd {
		args = args[1:]
	}
	_ = fs.Parse(args)
	if *showVersion {
		fmt.Println("tern-multica", Version())
		return
	}
	if doctorCmd {
		code := doctor.Run(ctx, so.Config, os.Stdout)
		stop()
		os.Exit(code)
	}
	var st *store.Store
	if so.Source.Kind == api.SourceFixture {
		var err error
		if st, err = store.Open(ctx, so); err != nil {
			fmt.Fprintln(os.Stderr, "tern-multica:", err)
			os.Exit(1)
		}
	} else {
		var code int
		if st, code = openLive(ctx, &so, o.Plain, *callbackHost); st == nil {
			stop()
			os.Exit(code)
		}
	}
	defer st.Close()
	if err := app.Run(ctx, st, o); err != nil {
		fmt.Fprintln(os.Stderr, "tern-multica:", err)
		os.Exit(1)
	}
}

// openLive opens the live store. Missing credentials (api.ErrNoToken, api.ErrNoWorkspace) or a token the
// server rejects (401) open the sign-in page in this pane; once it signs in, the app starts with the new
// login right away. Outside Tern (and with --plain) it prints how to sign in and returns doctor.ExitConfig.
func openLive(ctx context.Context, so *store.Options, plain bool, callbackHost string) (*store.Store, int) {
	for attempt := 0; ; attempt++ {
		err := preflight(ctx, so.Config)
		if err == nil {
			st, oerr := store.Open(ctx, *so)
			if oerr == nil {
				return st, 0
			}
			err = oerr
		}
		if ctx.Err() != nil {
			return nil, 1
		}
		if plain || attempt >= 3 {
			fmt.Fprint(os.Stderr, doctor.SignInText(err))
			return nil, doctor.ExitConfig
		}
		res, serr := signin.Run(ctx, signin.Options{Reason: err, Flags: so.Config, CallbackHost: callbackHost})
		switch {
		case serr == nil:
			so.Config = res.Apply(so.Config)
		case ctx.Err() != nil: // interrupted
			return nil, 1
		case errors.Is(serr, signin.ErrNoTern):
			fmt.Fprint(os.Stderr, doctor.SignInText(err))
			return nil, doctor.ExitConfig
		case errors.Is(serr, signin.ErrClosed):
			return nil, doctor.ExitConfig
		default:
			fmt.Fprintln(os.Stderr, "tern-multica:", serr)
			return nil, doctor.ExitConfig
		}
	}
}

// preflight resolves the config and asks the server who the token is (GET /api/me), so an expired or revoked
// token lands on the sign-in page instead of a workspace full of errors. Only a 401 counts: an unreachable
// server or a slow answer is left to the app, which retries and explains.
func preflight(ctx context.Context, f api.ConfigFlags) error {
	cfg, err := api.DiscoverConfig(f)
	if err != nil {
		return err
	}
	cl, err := api.New(cfg, api.WithRetries(0, 0))
	if err != nil {
		return err
	}
	mctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if _, err := cl.Me(mctx); errors.Is(err, api.ErrUnauthorized) {
		return fmt.Errorf("the token from %s was rejected: %w", api.DescribeOrigin(cfg.Origin["token"], "MULTICA_TOKEN", "--token"), err)
	}
	return nil
}
