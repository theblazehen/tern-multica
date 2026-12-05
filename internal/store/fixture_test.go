package store

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/theblazehen/tern-multica/internal/api"
	"github.com/theblazehen/tern-multica/internal/domain"
)

// TestDemoFixtureEndToEnd opens fixtures/demo through Open (replay transport + fake realtime)
// and checks reads, the list engine and that a mutation round-trips through the event bus.
func TestDemoFixtureEndToEnd(t *testing.T) {
	dir := filepath.Join("..", "..", "fixtures", "demo")
	if _, err := os.Stat(filepath.Join(dir, "meta.json")); err != nil {
		t.Skip("fixtures/demo not generated")
	}
	src, _ := api.ParseSource("fixture:" + dir)
	s, err := Open(context.Background(), Options{Source: src})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if mode, _ := s.Realtime(); mode != "fixture" {
		t.Fatalf("mode %s", mode)
	}
	if m, ok := s.Fixture(); !ok || !m.Synthetic || m.Banner == "" {
		t.Fatalf("banner: %+v", m)
	}
	changes := s.Subscribe()
	waitFor(t, "issues", func() bool { _, st := s.Issues(); return st.Loaded })
	waitFor(t, "catalogs", func() bool {
		_, a := s.Statuses()
		_, b := s.TaskSnapshot()
		_, c := s.Me()
		_, d := s.Projects()
		_, e := s.Agents()
		return a.Loaded && b.Loaded && c.Loaded && d.Loaded && e.Loaded
	})
	all, _ := s.Issues()
	if len(all) < 250 {
		t.Fatalf("issues %d", len(all))
	}
	res, _ := s.List(ListSpec{Query: domain.ViewQuery{AgentRunningFilter: true}, Grouping: "none"})
	if res.Total < 4 {
		t.Fatalf("running issues %d", res.Total)
	}
	// Server-built lists (table endpoints, served by the replay) agree with the local engine,
	// including per-group counts from the status facet and /groups.
	for _, g := range []string{"status", "assignee"} {
		spec := ListSpec{Grouping: g, Display: domain.ViewDisplay{SortBy: "priority", SortDirection: "asc"}}
		local, _ := s.List(spec)
		server, err := s.ListServer(context.Background(), spec, 100)
		if err != nil {
			t.Fatal(err)
		}
		if local.Total != server.Total || len(local.Groups) != len(server.Groups) {
			t.Fatalf("%s: local %d/%d groups vs server %d/%d", g, local.Total, len(local.Groups), server.Total, len(server.Groups))
		}
		for i := range local.Groups {
			if local.Groups[i].Key != server.Groups[i].Key || local.Groups[i].Count != server.Groups[i].Count {
				t.Fatalf("%s group %d: %s=%d vs %s=%d", g, i, local.Groups[i].Key, local.Groups[i].Count, server.Groups[i].Key, server.Groups[i].Count)
			}
		}
	}
	mine, _ := s.List(ListSpec{Scope: domain.TableScope{Kind: "my", Relation: "assigned"}, Grouping: "status"})
	if mine.Total < 5 {
		t.Fatalf("my issues %d", mine.Total)
	}
	waitFor(t, "inbox", func() bool { _, st := s.Inbox(); return st.Loaded })
	items, _ := s.Inbox()
	if len(items) < 10 {
		t.Fatalf("inbox: %d items", len(items))
	}
	for _, it := range items {
		if it.Archived || it.SnoozedUntil.After(s.Now()) {
			t.Fatalf("archived/snoozed item in active inbox: %+v", it)
		}
	}
	waitFor(t, "chat", func() bool { _, st := s.ChatSessions(); return st.Loaded })
	if ss, _ := s.ChatSessions(); len(ss) < 3 || !ss[0].Pinned {
		t.Fatalf("chat sessions pinned first: %+v", ss)
	}

	// Mutation: optimistic + server-side + event bus all agree.
	var target domain.Issue
	for _, is := range all {
		if is.Identifier == "NW-42" {
			target = is
			break
		}
	}
	if target.Status != "in_review" || target.Title != "Ship the v2 onboarding flow" {
		t.Fatalf("NW-42: %+v", target)
	}
	if _, err := s.SetStatus(context.Background(), target.ID, "done"); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Issue(target.ID)
	if got.Status != "done" {
		t.Fatalf("status %s", got.Status)
	}
	deadline := time.After(3 * time.Second)
	for {
		select {
		case c := <-changes:
			if c.Kind == api.KindIssue {
				goto window
			}
		case <-deadline:
			t.Fatal("no issue change")
		}
	}
window:
	if err := s.Pins().Pin("pane-1", target.Identifier); err != nil {
		t.Fatal(err)
	}
	if p, ok := s.Pins().Get("pane-1"); !ok || p.IssueID != target.ID {
		t.Fatalf("window pin %+v", p)
	}
}
