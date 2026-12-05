package store

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"runtime/pprof"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/theblazehen/tern-multica/internal/api"
	"github.com/theblazehen/tern-multica/internal/domain"
	"github.com/theblazehen/tern-multica/internal/store/query"
)

// bigDir is the large generated fixture (go run ./tools/genbig -out out/big); TM_BIG overrides.
func bigDir() string {
	if d := os.Getenv("TM_BIG"); d != "" {
		return d
	}
	return filepath.Join("..", "..", "out", "big")
}

func openLoaded(tb testing.TB, dir string) *Store {
	tb.Helper()
	if _, err := os.Stat(filepath.Join(dir, "meta.json")); err != nil {
		tb.Skipf("fixture %s missing (go run ./tools/genbig)", dir)
	}
	src, _ := api.ParseSource("fixture:" + dir)
	s, err := Open(context.Background(), Options{Source: src, StateDir: tb.TempDir()})
	if err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(s.Close)
	deadline := time.Now().Add(60 * time.Second)
	for {
		_, a := s.Issues()
		_, b := s.Statuses()
		_, c := s.TaskSnapshot()
		_, d := s.Me()
		_, e := s.Projects()
		_, f := s.Agents()
		_, g := s.Members()
		_, h := s.Labels()
		if a.Loaded && b.Loaded && c.Loaded && d.Loaded && e.Loaded && f.Loaded && g.Loaded && h.Loaded {
			return s
		}
		if time.Now().After(deadline) {
			tb.Fatal("timeout loading fixture")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func BenchmarkStoreReads(b *testing.B) {
	s := openLoaded(b, bigDir())
	all, _ := s.Issues()
	b.Logf("%d issues", len(all))
	b.Run("Issues", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			s.Issues()
		}
	})
	b.Run("QueryContext", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			s.QueryContext()
		}
	})
	b.Run("IssueByIdent", func(b *testing.B) {
		ident := all[len(all)/2].Identifier
		b.ReportAllocs()
		for b.Loop() {
			s.Issue(ident)
		}
	})
	b.Run("Children", func(b *testing.B) {
		id := all[len(all)/2].ID
		b.ReportAllocs()
		for b.Loop() {
			s.Children(id)
		}
	})
}

func BenchmarkList(b *testing.B) {
	s := openLoaded(b, bigDir())
	for _, tc := range []struct {
		name string
		spec ListSpec
	}{
		{"status", ListSpec{Grouping: "status"}},
		{"assignee", ListSpec{Grouping: "assignee"}},
		{"project", ListSpec{Grouping: "project"}},
		{"priority", ListSpec{Grouping: "priority"}},
		{"label", ListSpec{Grouping: "label"}},
		{"none/created", ListSpec{Grouping: "none", Display: domain.ViewDisplay{SortBy: "created_at", SortDirection: "desc"}}},
		{"mine", ListSpec{Scope: domain.TableScope{Kind: "my", Relation: "assigned"}, Grouping: "status"}},
		{"search", ListSpec{Grouping: "status", Search: "reconnect"}},
		{"filtered", ListSpec{Grouping: "status", Query: domain.ViewQuery{StatusFilters: []string{"todo", "in_progress"}, PriorityFilters: []string{"urgent", "high"}}}},
	} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				s.List(tc.spec)
			}
		})
	}
}

// BenchmarkComputeListPhases splits List into its steps over a fixed snapshot.
func BenchmarkComputeListPhases(b *testing.B) {
	s := openLoaded(b, bigDir())
	all, _ := s.Issues()
	c := s.QueryContext()
	d := domain.ViewDisplay{}.WithDefaults()
	scope := domain.TableScope{Kind: "workspace"}
	tq := query.Compile(domain.ViewQuery{}, d, scope, "", c)
	b.Run("Filter", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			query.Filter(all, &tq, c)
		}
	})
	for _, g := range []string{"status", "assignee", "label"} {
		b.Run("ComputeList/"+g, func(b *testing.B) { // List without the memo
			b.ReportAllocs()
			for b.Loop() {
				ComputeList(all, ListSpec{Grouping: g}, c)
			}
		})
	}
	members := query.Filter(all, &tq, c)
	b.Run("Sort", func(b *testing.B) {
		b.ReportAllocs()
		buf := make([]*domain.Issue, len(members))
		for b.Loop() {
			copy(buf, members)
			query.Sort(buf, tq.Sort, c)
		}
	})
	for _, g := range []string{"status", "assignee", "label"} {
		b.Run("Group/"+g, func(b *testing.B) {
			gs := query.GroupSpec(g)
			var cols []string
			if gs.Kind == query.GroupStatus {
				cols = query.VisibleStatuses(&tq.Filters, []string{"cancelled"}, c)
			}
			b.ReportAllocs()
			for b.Loop() {
				query.GroupIssues(members, gs, cols, c)
			}
		})
	}
}

// TestSharedSnapshotsInvalidate: Issues() and List() hand out cached results until the next change,
// a change yields fresh ones and never rewrites a snapshot already handed out.
func TestSharedSnapshotsInvalidate(t *testing.T) {
	fs := &fakeServer{issue: domain.Issue{ID: "i1", Identifier: "NW-1", Title: "one", Status: "todo", Revision: 1}}
	s := newTestStore(t, fs)
	waitFor(t, "loaded", func() bool { _, st := s.Issues(); return st.Loaded })
	a1, _ := s.Issues()
	a2, _ := s.Issues()
	spec := ListSpec{Grouping: "none"}
	r1, _ := s.List(spec)
	r2, _ := s.List(spec)
	if &a1[0] != &a2[0] || &r1.Groups[0] != &r2.Groups[0] {
		t.Fatal("unchanged store must return the cached snapshot and list")
	}
	if other, _ := s.List(ListSpec{Grouping: "none", Search: "nomatch"}); other.Total != 0 {
		t.Fatalf("memo keyed by spec: %+v", other)
	}
	if _, err := s.SetStatus(context.Background(), "i1", "done"); err != nil {
		t.Fatal(err)
	}
	a3, _ := s.Issues()
	r3, _ := s.List(spec)
	if a3[0].Status != "done" || r3.Groups[0].Issues[0].Status != "done" {
		t.Fatalf("stale after a write: %s / %s", a3[0].Status, r3.Groups[0].Issues[0].Status)
	}
	if a1[0].Status != "todo" || r1.Groups[0].Issues[0].Status != "todo" {
		t.Fatal("a handed-out snapshot was modified")
	}
}

func TestIdentifierIndex(t *testing.T) {
	var is issueSet
	is.init()
	is.put(domain.Issue{ID: "i1", Identifier: "NW-1"})
	is.put(domain.Issue{ID: "i2", Identifier: "NW-2"})
	is.put(domain.Issue{ID: "i1", Identifier: "NW-7"}) // moved/renumbered
	is.remove("i2")
	for ident, want := range map[string]string{"NW-1": "", "NW-7": "i1", "NW-2": ""} {
		if got := is.byIdent[ident]; got != want {
			t.Errorf("%s: got %q want %q", ident, got, want)
		}
	}
	if all := is.all(); len(all) != 1 || all[0].Identifier != "NW-7" {
		t.Fatalf("all: %+v", all)
	}
	p := func(s string) *string { return &s }
	is.put(domain.Issue{ID: "k1", ParentIssueID: p("i1")})
	is.put(domain.Issue{ID: "k2", ParentIssueID: p("i1")})
	kids := func(parent string) (ids []string) {
		for _, k := range is.children(parent) {
			ids = append(ids, k.ID)
		}
		return ids
	}
	if got := kids("i1"); !slices.Equal(got, []string{"k1", "k2"}) {
		t.Fatalf("children: %v", got)
	}
	is.put(domain.Issue{ID: "k2", ParentIssueID: p("k1")}) // re-parented: the index follows the change
	if a, b := kids("i1"), kids("k1"); !slices.Equal(a, []string{"k1"}) || !slices.Equal(b, []string{"k2"}) {
		t.Fatalf("after re-parent: %v %v", a, b)
	}
}

// TestGoroutinesStable drives the store through many refresh/mutation/event cycles over a
// fixture and checks the goroutine count does not grow, and returns to the baseline after Close.
func TestGoroutinesStable(t *testing.T) {
	dir := filepath.Join("..", "..", "fixtures", "demo")
	base := runtime.NumGoroutine()
	s := openLoaded(t, dir)
	_ = s.Subscribe()
	go func() { // a consumer like the app's redraw loop
		for range s.Subscribe() {
		}
	}()
	all, _ := s.Issues()
	ctx := context.Background()
	statuses := []string{"todo", "in_progress", "in_review", "done"}
	// quiesce waits until in-flight fetches finish (count ≤ want) or 15s pass; returns the count.
	quiesce := func(want int) int {
		deadline := time.Now().Add(15 * time.Second)
		n := runtime.NumGoroutine()
		for n > want && time.Now().Before(deadline) {
			time.Sleep(50 * time.Millisecond)
			n = runtime.NumGoroutine()
		}
		return n
	}
	dump := func() string {
		var sb strings.Builder
		_ = pprof.Lookup("goroutine").WriteTo(&sb, 1)
		return sb.String()
	}
	// Long-lived besides the test's own: the event consumer, two subscriber pumps and our
	// consumer. Anything above that is a fetch in flight, which must finish (no leak).
	steady := base + 4
	var counts []int
	for cycle := range 30 {
		is := all[cycle%len(all)]
		s.Issue(is.ID)
		s.Comments(is.ID)
		s.Timeline(is.ID)
		s.Children(is.ID)
		s.Inbox()
		if _, err := s.SetStatus(ctx, is.ID, statuses[cycle%len(statuses)]); err != nil {
			t.Fatal(err)
		}
		s.refreshIssues(false)
		for _, k := range []api.Kind{KindTaskSnap, api.KindTask, api.KindInbox, api.KindChat, api.KindComment, api.KindTimeline, api.KindAutopilot, KindUnread} {
			s.Invalidate(k, "")
		}
		if cycle%10 == 9 {
			s.InvalidateAll()
			counts = append(counts, quiesce(steady))
		}
	}
	for _, n := range counts {
		if n > steady {
			t.Fatalf("goroutines did not settle to %d after refresh cycles: %v (baseline %d)\n%s", steady, counts, base, dump())
		}
	}
	s.Close()
	if n := quiesce(base); n > base {
		t.Fatalf("goroutines after Close: %d, baseline %d\n%s", n, base, dump())
	}
}
