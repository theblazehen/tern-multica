package list

import (
	"slices"
	"testing"

	"github.com/stencil-hq/tern-sdk/go/tern"
	"github.com/stencil-hq/tern-sdk/go/tern/ui"

	"github.com/theblazehen/tern-multica/internal/app"
	"github.com/theblazehen/tern-multica/internal/domain"
	"github.com/theblazehen/tern-multica/internal/store/query"
)

// TestMasterBudget pins the master pane's rows to what the measured panes hold without clipping: the 1280x800 tablet's
// list pane (43 rows, 688 px) holds the group header and 9 two-line rows (an 11th would cut the foot by a
// pixel), a monitor's (83 rows) 23; a chip bar costs a row.
func TestMasterBudget(t *testing.T) {
	for _, tc := range []struct {
		rows, bars int
		grouped    bool
		pitch      float64
		want       int
	}{
		{43, 0, true, twoLinePx, 10},
		{83, 0, true, twoLinePx, 23},
		{43, 1, true, twoLinePx, 9},
		{43, 0, false, twoLinePx, 10},
		{83, 0, true, oneLinePx, 35},
		{10, 0, true, twoLinePx, 6}, // never fewer than 6
	} {
		if got := masterBudget(app.Size{Rows: tc.rows}.PxH(), tc.bars, tc.grouped, tc.pitch); got != tc.want {
			t.Errorf("rows=%d bars=%d grouped=%v pitch=%v: %d, want %d", tc.rows, tc.bars, tc.grouped, tc.pitch, got, tc.want)
		}
	}
}

func TestTableModeRoundTripAndColumns(t *testing.T) {
	d := Display{Mode: modeTable, Grouping: "none", SortBy: "updated_at", SortDir: "desc", SubIssues: true, Columns: []string{"status", "title", "priority", "assignee"}}
	back := displayFrom(d.viewDisplay())
	if back.Mode != modeTable || back.Grouping != "none" {
		t.Fatalf("table view round trip: %+v", back)
	}
	if got := displayFrom(domain.ViewDisplay{ViewMode: "board", Grouping: "status"}); got.Mode != modeList {
		t.Fatalf("a board view opens as the list layout, got %q", got.Mode)
	}
	var ids []string
	for _, c := range d.tableCols(app.Normal, &query.Context{}) {
		ids = append(ids, c.ID)
	}
	// the priority glyph leads (the theme draws the first column's dot as the bars), then id, title
	if want := []string{"priority", "id", "title", "status", "assignee"}; !slices.Equal(ids, want) {
		t.Fatalf("table columns %v, want %v", ids, want)
	}
	ids = nil
	for _, c := range d.tableCols(app.Compact, &query.Context{}) {
		ids = append(ids, c.ID)
	}
	if want := []string{"priority", "id", "title", "status"}; !slices.Equal(ids, want) {
		t.Fatalf("compact table columns %v, want %v", ids, want)
	}
	// the title's status glyph moves into the status column when that column shows
	cells := issueCells([]ui.Column{{ID: "title"}, {ID: "status"}}, iss("1", "todo"), cellCtx{qc: &query.Context{}})
	if tc := cells["title"].(ui.TextCell); tc.Dot != "" {
		t.Errorf("title dot %q with a status column, want none", tc.Dot)
	}
	cells = issueCells([]ui.Column{{ID: "title"}}, iss("1", "todo"), cellCtx{qc: &query.Context{}})
	if tc := cells["title"].(ui.TextCell); tc.Dot == "" {
		t.Error("title without a status column lost its status glyph")
	}
}

func TestBatchButtonsFoldByWidth(t *testing.T) {
	acts := func(sz app.Size) []string {
		var out []string
		for _, b := range batchButtons(sz) {
			out = append(out, b.Act)
		}
		return out
	}
	cases := []struct {
		sz   app.Size
		want []string
	}{
		{app.Size{Cols: 50, Density: app.Compact, Master: true}, []string{"status", "more"}},
		{app.Size{Cols: 54, Density: app.Compact}, []string{"status", "priority", "assignee", "more"}},
		{app.Size{Cols: 200, Density: app.Wide}, []string{"status", "priority", "assignee", "labels", "project", "dates", "more"}},
	}
	for _, tc := range cases {
		if got := acts(tc.sz); !slices.Equal(got, tc.want) {
			t.Errorf("%+v: %v, want %v", tc.sz, got, tc.want)
		}
	}
}

// TestPickKeys: x toggles the cursor issue; x on a group bar picks every loaded row of the group,
// and again unpicks them (the web's group checkbox); escape clears.
func TestPickKeys(t *testing.T) {
	v := newView(kindList)
	v.groups = []grp{{Key: "status:todo", Value: domain.TableGroupValue{Kind: "status", Status: "todo"}, Issues: []*domain.Issue{iss("1", "todo"), iss("2", "todo")}, Total: 2},
		{Key: "status:done", Value: domain.TableGroupValue{Kind: "status", Status: "done"}, Issues: []*domain.Issue{iss("3", "done")}, Total: 1}}
	v.rows = flatten(v.groups, map[string]bool{}, true)
	c := &app.Ctx{}
	key := func(name string) { v.listKey(c, tern.Key{Name: name}) }
	v.cursor = "2"
	key("x")
	if !v.sel["2"] || len(v.sel) != 1 {
		t.Fatalf("x on an issue: %v", v.sel)
	}
	v.cursor = groupRowID("status:todo")
	key("x")
	if !v.sel["1"] || !v.sel["2"] || v.sel["3"] {
		t.Fatalf("x on a group picks its rows only: %v", v.sel)
	}
	key("x")
	if len(v.sel) != 0 {
		t.Fatalf("x on a fully picked group unpicks it: %v", v.sel)
	}
	v.cursor = "3"
	key("x")
	key("escape")
	if len(v.sel) != 0 {
		t.Fatalf("escape keeps %v", v.sel)
	}
}
