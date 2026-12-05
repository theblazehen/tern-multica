// Command record captures a read-only fixture of a live Multica workspace:
//
//	go build -o bin/tern-multica-record ./cmd/tern-multica/record
//	bin/tern-multica-record -out fixtures/recorded
//
// Credentials come from the same discovery as the app (flags, MULTICA_* env, multica CLI config).
// Only GET requests are made. The token is never printed.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"slices"
	"time"

	"github.com/theblazehen/tern-multica/internal/api"
	"github.com/theblazehen/tern-multica/internal/fixture"
)

func main() {
	var flags api.ConfigFlags
	fs := flag.NewFlagSet("record", flag.ExitOnError)
	flags.Register(fs)
	out := fs.String("out", "fixtures/recorded", "fixture directory to write")
	name := fs.String("name", "recorded", "fixture name stored in meta.json")
	detail := fs.Int("detail", 40, "issues (most recently active) to record full detail for")
	runs := fs.Int("transcripts", 6, "recent runs to record message transcripts for")
	probe := fs.Duration("ws-probe", 0, "instead of recording, connect to /ws read-only for this long and print event types")
	_ = fs.Parse(os.Args[1:])

	cfg, err := api.DiscoverConfig(flags)
	if err != nil {
		fmt.Fprintln(os.Stderr, "record:", err)
		os.Exit(2)
	}
	fmt.Fprintf(os.Stderr, "record: %s\n", cfg)
	client, err := api.New(cfg, api.WithUserAgent("tern-multica-record"))
	if err != nil {
		fmt.Fprintln(os.Stderr, "record:", err)
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if *probe > 0 {
		os.Exit(wsProbe(ctx, cfg, *probe))
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	rec := &fixture.Recorder{Client: client, Dir: *out, Name: *name, DetailIssues: *detail, TranscriptRuns: *runs,
		Log: func(format string, args ...any) { fmt.Fprintf(os.Stderr, format+"\n", args...) }}
	meta, err := rec.Record(ctx)
	if err != nil {
		fmt.Fprintln(os.Stderr, "record:", err)
		os.Exit(1)
	}
	for _, n := range meta.Notes {
		fmt.Fprintln(os.Stderr, "note:", n)
	}
	fmt.Fprintf(os.Stderr, "record: wrote %s (token kind %s)\n", *out, meta.TokenKind)
}

// wsProbe connects the realtime client and prints what arrives (types and payload keys only).
func wsProbe(ctx context.Context, cfg api.Config, d time.Duration) int {
	ctx, cancel := context.WithTimeout(ctx, d)
	defer cancel()
	rt := api.NewRealtime(cfg)
	url, _ := rt.WSURL()
	fmt.Fprintf(os.Stderr, "ws-probe: %s\n", url)
	done := make(chan error, 1)
	go func() { done <- rt.Run(ctx) }()
	n := 0
	for ev := range rt.Events() {
		n++
		var keys []string
		var m map[string]json.RawMessage
		if json.Unmarshal(ev.Payload, &m) == nil {
			for k := range m {
				keys = append(keys, k)
			}
			slices.Sort(keys)
		}
		fmt.Fprintf(os.Stderr, "ws-probe: %s kind=%s actor=%s keys=%v %s\n", ev.Type, ev.Kind(), ev.ActorType, keys, ev.Error)
	}
	err := <-done
	state, last := rt.State()
	fmt.Fprintf(os.Stderr, "ws-probe: %d events, state=%s run=%v last=%v\n", n, state, err, last)
	if errors.Is(err, api.ErrRealtimeAuth) {
		return 1
	}
	return 0
}
