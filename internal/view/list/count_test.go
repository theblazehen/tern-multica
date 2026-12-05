package list

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stencil-hq/tern-sdk/go/tern"
	"github.com/stencil-hq/tern-sdk/go/tern/ui"

	"github.com/theblazehen/tern-multica/internal/api"
	"github.com/theblazehen/tern-multica/internal/app"
	"github.com/theblazehen/tern-multica/internal/domain"
	"github.com/theblazehen/tern-multica/internal/store"
)

func openFixture(t *testing.T, name string) *store.Store {
	t.Helper()
	dir := filepath.Join("..", "..", "..", "fixtures", name)
	if _, err := os.Stat(filepath.Join(dir, "meta.json")); err != nil {
		t.Skipf("fixtures/%s missing", name)
	}
	src, err := api.ParseSource("fixture:" + dir)
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(context.Background(), store.Options{Source: src})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	waitUntil(t, "catalogs", func() bool {
		_, a := st.Issues()
		_, b := st.Me()
		_, c := st.Statuses()
		_, d := st.Members()
		_, e := st.Agents()
		_, f := st.Squads()
		_, g := st.Projects()
		_, h := st.TaskSnapshot()
		return a.Loaded && b.Loaded && c.Loaded && d.Loaded && e.Loaded && f.Loaded && g.Loaded && h.Loaded
	})
	return st
}

func waitUntil(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// shown counts the issues the rows hold: loaded issue rows plus what "load more" rows announce.
func shown(v *View) int {
	n := 0
	for _, r := range v.rows {
		switch r.kind {
		case rowIssue:
			n++
		case rowMore:
			n += v.groups[r.group].More()
		}
	}
	return n
}

// TestHeadCountMatchesRows: on the very first frame after data is loaded, the head's "N issues"
// equals the issues the list shows (the bug: the head used the previous frame's total, so My
// issues said "0 issues" over 54 rows), for list and every My issues tab, several groupings and
// a filter, on the demo fixture. The server-paged (live) source must agree.
func TestHeadCountMatchesRows(t *testing.T) {
	for _, fx := range []string{"demo"} {
		st := openFixture(t, fx)
		c := &app.Ctx{Store: st}
		type setup struct {
			kind, rel, grouping string
			filter              func(v *View)
		}
		var cases []setup
		for _, g := range []string{"status", "assignee", "project", "priority", "none"} {
			cases = append(cases, setup{kind: kindList, grouping: g})
			for _, rel := range []string{"assigned", "created", "agents", "all"} {
				cases = append(cases, setup{kind: kindMine, rel: rel, grouping: g})
			}
		}
		cases = append(cases, setup{kind: kindList, grouping: "status", filter: func(v *View) {
			v.f.Set(domain.DimPriority, []string{"high", "medium"})
		}})
		for _, tc := range cases {
			name := fmt.Sprintf("%s/%s/%s/%s", fx, tc.kind, tc.rel, tc.grouping)
			v := newView(tc.kind)
			if tc.rel != "" {
				v.rel = tc.rel
			}
			v.disp.Grouping = tc.grouping
			if tc.filter != nil {
				tc.filter(v)
			}
			sz := app.Size{Cols: 100, Rows: 400, Density: app.Normal}
			els := v.Render(c, sz) // first frame: data is already loaded
			plain := tern.Plain(tern.View{Main: ui.Nodes(els...)}, 140)
			n := shown(v)
			if want := plural(n, "issue"); !strings.Contains(plain, " "+want) {
				t.Errorf("%s: head lacks %q (total %d):\n%s", name, want, v.total, firstLines(plain, 3))
			}
			if v.total != n {
				t.Errorf("%s: total %d, rows show %d", name, v.total, n)
			}
			if res, _ := st.List(v.spec()); res.Total != n {
				t.Errorf("%s: store.List total %d, rows show %d", name, res.Total, n)
			}
			if res, err := st.ListServer(context.Background(), v.spec(), 100); err != nil || res.Total != n {
				t.Errorf("%s: store.ListServer total %d (%v), rows show %d", name, res.Total, err, n)
			}
			var live []grp
			waitUntil(t, name+" live source", func() bool {
				g, loading, err := v.live.get(c, v.spec())
				if err != nil {
					t.Fatalf("%s: live source: %v", name, err)
				}
				live = g
				return !loading
			})
			lt := 0
			for _, g := range live {
				lt += g.Total
			}
			if lt != n {
				t.Errorf("%s: server-paged total %d, local rows %d", name, lt, n)
			}
		}
	}
}

func firstLines(s string, n int) string {
	lines := strings.SplitN(s, "\n", n+1)
	if len(lines) > n {
		lines = lines[:n]
	}
	return strings.Join(lines, "\n")
}
