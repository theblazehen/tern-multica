// Package cli is the command-line entry of cmd/tern-multica.
package cli

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"runtime/debug"

	"github.com/theblazehen/tern-multica/internal/api"
	"github.com/theblazehen/tern-multica/internal/app"
	"github.com/theblazehen/tern-multica/internal/doctor"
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
	if len(args) > 0 && args[0] == "version" {
		fmt.Println("tern-multica", Version())
		return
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

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if doctorCmd {
		code := doctor.Run(ctx, so.Config, os.Stdout)
		stop()
		os.Exit(code)
	}
	st, err := store.Open(ctx, so)
	if err != nil {
		if so.Source.Kind == api.SourceFixture {
			fmt.Fprintln(os.Stderr, "tern-multica:", err)
			os.Exit(1)
		}
		code := doctor.StartupFailed(ctx, err) // no or unusable credentials: explain how to sign in
		stop()
		os.Exit(code)
	}
	defer st.Close()
	if err := app.Run(ctx, st, o); err != nil {
		fmt.Fprintln(os.Stderr, "tern-multica:", err)
		os.Exit(1)
	}
}
