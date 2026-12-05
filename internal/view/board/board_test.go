package board

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stencil-hq/tern-sdk/go/tern"
	"github.com/stencil-hq/tern-sdk/go/tern/ui"

	"github.com/theblazehen/tern-multica/internal/api"
	"github.com/theblazehen/tern-multica/internal/app"
	"github.com/theblazehen/tern-multica/internal/domain"
	"github.com/theblazehen/tern-multica/internal/store"
	"github.com/theblazehen/tern-multica/internal/store/query"
)

func is(id, status string, pos float64) *domain.Issue {
	return &domain.Issue{ID: id, Identifier: "NW-" + id, Status: status, Position: pos}
}

func ids(xs []*domain.Issue) string {
	var s []string
	for _, x := range xs {
		s = append(s, x.ID)
	}
	return strings.Join(s, ",")
}

func str(p *string) string {
	if p == nil {
		return "nil"
	}
	return *p
}

func TestStatusColumns(t *testing.T) {
	wf := &domain.Workflow{Steps: []domain.WorkflowStep{{StatusKey: "todo"}, {StatusKey: "backlog"}, {StatusKey: "done"}}}
	vis := []string{"backlog", "todo", "in_progress", "done"}
	cases := []struct {
		name   string
		wf     *domain.Workflow
		filter bool
		want   string
	}{
		{"no workflow keeps catalog order", nil, false, "backlog,todo,in_progress,done"},
		{"workflow order, narrowed to visible", wf, false, "todo,backlog,done"},
		{"explicit status filter ignores workflow", wf, true, "backlog,todo,in_progress,done"},
	}
	for _, tc := range cases {
		if got := strings.Join(StatusColumns(vis, tc.wf, tc.filter), ","); got != tc.want {
			t.Errorf("%s: %s want %s", tc.name, got, tc.want)
		}
	}
}

func TestAnchors(t *testing.T) {
	a, b, c := is("a", "todo", 1), is("b", "todo", 2), is("c", "todo", 3)
	mv := is("m", "backlog", 2.5)
	cases := []struct {
		name          string
		target        []*domain.Issue
		slot          int
		manual        bool
		before, after string
	}{
		{"manual top", []*domain.Issue{a, b, c}, 0, true, "nil", "a"},
		{"manual middle", []*domain.Issue{a, b, c}, 2, true, "b", "c"},
		{"manual end", []*domain.Issue{a, b, c}, 3, true, "c", "nil"},
		{"manual slot clamps", []*domain.Issue{a}, 9, true, "a", "nil"},
		{"manual into empty", nil, 0, true, "nil", "nil"},
		{"by position (display order ignored)", []*domain.Issue{c, a, b}, 0, false, "b", "c"},
		{"by position, before all", []*domain.Issue{c}, 0, false, "nil", "c"},
		{"moving card excluded", []*domain.Issue{a, mv, c}, 1, true, "a", "c"},
	}
	for _, tc := range cases {
		bf, af := Anchors(tc.target, mv, tc.slot, tc.manual)
		if str(bf) != tc.before || str(af) != tc.after {
			t.Errorf("%s: before %s after %s, want %s %s", tc.name, str(bf), str(af), tc.before, tc.after)
		}
	}
}

func TestNewPosition(t *testing.T) {
	a, b := is("a", "todo", 10), is("b", "todo", 20)
	cases := []struct {
		before, after *domain.Issue
		want          float64
	}{{a, b, 15}, {a, nil, 11}, {nil, b, 19}, {nil, nil, 7}}
	for _, tc := range cases {
		if got := NewPosition(7, tc.before, tc.after); got != tc.want {
			t.Errorf("NewPosition(%v,%v)=%v want %v", tc.before != nil, tc.after != nil, got, tc.want)
		}
	}
}

func TestTargetForAndRunIntent(t *testing.T) {
	q := query.NewContext(query.Catalog{})
	agentOwned := is("x", "backlog", 0)
	agentOwned.AssigneeType, agentOwned.AssigneeID = new("agent"), new("ag1")
	member := is("y", "todo", 0)
	member.AssigneeType, member.AssigneeID = new("member"), new("u1")
	col := func(status string) Column {
		return Column{Value: domain.TableGroupValue{Kind: "status", Status: status}, Status: status}
	}
	all := Lane{Key: "all"}
	agentLane := Lane{Key: "assignee:agent:ag2", Value: domain.TableGroupValue{Kind: "assignee", Actor: &domain.ActorRef{Type: "agent", ID: "ag2"}}}
	noneLane := Lane{Key: "assignee:unassigned", Value: domain.TableGroupValue{Kind: "assignee"}}
	cases := []struct {
		name   string
		is     *domain.Issue
		col    Column
		lane   Lane
		intent string
		change bool
	}{
		{"agent issue leaves backlog → promote", agentOwned, col("todo"), all, "promote", true},
		{"agent issue backlog → done never starts", agentOwned, col("done"), all, "", true},
		{"agent issue stays in backlog column", agentOwned, col("backlog"), all, "", false},
		{"member issue moves freely", member, col("in_progress"), all, "", true},
		{"assign agent outside backlog", member, col("todo"), agentLane, "assign", true},
		{"assign agent into backlog is parked", member, col("backlog"), agentLane, "", true},
		{"unassign only", member, col("todo"), noneLane, "", true},
	}
	for _, tc := range cases {
		tg := TargetFor(tc.col, tc.lane, tc.is)
		if got := RunIntent(tc.is, tg, q); got != tc.intent {
			t.Errorf("%s: intent %q want %q", tc.name, got, tc.intent)
		}
		if got := tg.Changes(tc.is); got != tc.change {
			t.Errorf("%s: changes %v want %v", tc.name, got, tc.change)
		}
	}
	prop := Column{Value: domain.TableGroupValue{Kind: "property", PropertyID: "p1", ValueState: "value", Value: json.RawMessage(`"opt1"`)}}
	if tg := TargetFor(prop, all, member); tg.PropertyID != "p1" || tg.PropertyValue != "opt1" || tg.PropertyBad {
		t.Errorf("property target %+v", tg)
	}
	bad := Column{Value: domain.TableGroupValue{Kind: "property", PropertyID: "p1", ValueState: "unavailable"}}
	if tg := TargetFor(bad, all, member); !tg.PropertyBad {
		t.Errorf("unavailable column must refuse drops")
	}
}

func TestHandsOff(t *testing.T) {
	wf := &domain.Workflow{Steps: []domain.WorkflowStep{
		{StatusKey: "todo", Handler: domain.WorkflowHandler{Type: "none"}},
		{StatusKey: "in_review", Handler: domain.WorkflowHandler{Type: "agent", ID: "a"}},
		{StatusKey: "done", Handler: domain.WorkflowHandler{Type: "member", ID: "u"}},
	}}
	for status, want := range map[string]bool{"todo": false, "in_review": true, "done": false, "blocked": false} {
		if got := HandsOff(wf, status); got != want {
			t.Errorf("HandsOff(%s)=%v", status, got)
		}
	}
	if AllowsStatus(wf, "blocked") || !AllowsStatus(wf, "todo") || !AllowsStatus(nil, "x") {
		t.Errorf("AllowsStatus")
	}
}

func TestAgeToneAndColumnAge(t *testing.T) {
	cases := []struct {
		cat  string
		d    time.Duration
		want ui.Tone
	}{
		{"started", 2 * 24 * time.Hour, ui.ToneMuted},
		{"started", 4 * 24 * time.Hour, ui.ToneWarning},
		{"started", 8 * 24 * time.Hour, ui.ToneError},
		{"unstarted", 30 * 24 * time.Hour, ui.ToneMuted},
	}
	for _, tc := range cases {
		if got := AgeTone(tc.cat, tc.d); got != tc.want {
			t.Errorf("AgeTone(%s,%v)=%s", tc.cat, tc.d, got)
		}
	}
	created := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	entered := time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC)
	x := &domain.Issue{Status: "in_review", CreatedAt: domain.Time{Time: created}, UpdatedAt: domain.Time{Time: entered.Add(48 * time.Hour)}}
	act := "status_changed"
	ev := func(to string, at time.Time) domain.TimelineEntry {
		return domain.TimelineEntry{Action: &act, CreatedAt: domain.Time{Time: at}, Details: json.RawMessage(`{"from":"todo","to":"` + to + `"}`)}
	}
	if s, ok := ColumnAge(x, []domain.TimelineEntry{ev("in_progress", created), ev("in_review", entered)}, true); !ok || !s.Equal(entered) {
		t.Errorf("exact entry: %v %v", s, ok)
	}
	if s, ok := ColumnAge(x, nil, true); !ok || !s.Equal(created) {
		t.Errorf("never changed status: %v %v", s, ok)
	}
	if s, ok := ColumnAge(x, []domain.TimelineEntry{ev("done", entered)}, true); ok || !s.Equal(x.UpdatedAt.Time) {
		t.Errorf("unexplained: %v %v", s, ok)
	}
	if _, ok := ColumnAge(x, nil, false); ok {
		t.Errorf("not loaded must be approximate")
	}
}

func TestBuildSwimlanesAndNavigation(t *testing.T) {
	q := query.NewContext(query.Catalog{})
	parent := is("p", "in_progress", 0)
	parent.Number = 1
	k1, k2 := is("k1", "todo", 1), is("k2", "done", 2)
	k1.ParentIssueID, k2.ParentIssueID = new("p"), new("p")
	solo := is("s", "todo", 3)
	res := store.ListResult{Total: 4, Groups: []query.Group{
		{Key: "status:todo", Value: domain.TableGroupValue{Kind: "status", Status: "todo"}, Issues: []*domain.Issue{k1, solo}},
		{Key: "status:in_progress", Value: domain.TableGroupValue{Kind: "status", Status: "in_progress"}, Issues: []*domain.Issue{parent}},
		{Key: "status:done", Value: domain.TableGroupValue{Kind: "status", Status: "done"}, Issues: []*domain.Issue{k2}},
	}}
	all := map[string]*domain.Issue{"p": parent, "k1": k1, "k2": k2, "s": solo}
	m := Build(res, all, SwimParent, []string{"todo", "in_progress", "done", "blocked"}, false, q)
	if len(m.Cols) != 4 || m.Cols[3].Status != "blocked" || m.Cols[3].Count != 0 {
		t.Fatalf("empty columns must be kept: %+v", m.Cols)
	}
	if len(m.Lanes) != 2 || m.Lanes[0].Title != "No parent" || !strings.HasPrefix(m.Lanes[1].Title, "NW-p") {
		t.Fatalf("lanes %+v", m.Lanes)
	}
	if ids(m.Lanes[0].Cells[0]) != "s" || ids(m.Lanes[1].Cells[0]) != "k1" || ids(m.Lanes[1].Cells[2]) != "k2" {
		t.Errorf("cells wrong")
	}
	if len(m.Lanes[0].Cells[1]) != 0 {
		t.Errorf("a parent heading a lane is not also a card")
	}
	// j from the only card of lane 0 / todo continues into lane 1's todo card
	cur := m.StepRow(Cursor{0, 0, 0}, 1)
	if cur != (Cursor{1, 0, 0}) {
		t.Errorf("StepRow across lanes: %+v", cur)
	}
	if got := m.StepRow(cur, 1); got != cur {
		t.Errorf("StepRow at the end stays: %+v", got)
	}
	if got := m.StepCol(Cursor{1, 0, 0}, 1); got != (Cursor{1, 1, 0}) {
		t.Errorf("StepCol into empty cell: %+v", got)
	}
	if got := m.Edge(Cursor{0, 2, 0}, -1); got != (Cursor{1, 2, 0}) {
		t.Errorf("Edge first: %+v", got)
	}
	flat := Build(res, all, SwimNone, nil, true, q)
	if len(flat.Lanes) != 1 || flat.Cols[0].Count != 2 || !flat.Manual {
		t.Errorf("flat build %+v", flat.Cols)
	}
}

func TestFoldedColumns(t *testing.T) {
	q := query.NewContext(query.Catalog{})
	a, b, c := is("a", "backlog", 1), is("b", "todo", 2), is("c", "done", 3)
	res := store.ListResult{Total: 3, Groups: []query.Group{
		{Key: "status:backlog", Value: domain.TableGroupValue{Kind: "status", Status: "backlog"}, Issues: []*domain.Issue{a}},
		{Key: "status:todo", Value: domain.TableGroupValue{Kind: "status", Status: "todo"}, Issues: []*domain.Issue{b}},
		{Key: "status:done", Value: domain.TableGroupValue{Kind: "status", Status: "done"}, Issues: []*domain.Issue{c}},
	}}
	m := Build(res, nil, SwimNone, []string{"backlog", "todo", "in_progress", "done"}, false, q)
	m.Fold([]string{"todo", "done", "cancelled"})
	if got := fmt.Sprint(m.OpenCols()); got != "[0 2]" {
		t.Fatalf("open columns %s", got)
	}
	if m.Cols[3].Count != 1 || m.Lanes[0].Cells[3][0].ID != "c" {
		t.Errorf("a folded column keeps its cards and count")
	}
	for _, tc := range []struct {
		name string
		got  Cursor
		want Cursor
	}{
		{"l skips a folded column", m.StepCol(Cursor{0, 0, 0}, 1), Cursor{0, 2, 0}},
		{"h skips back", m.StepCol(Cursor{0, 2, 0}, -1), Cursor{0, 0, 0}},
		{"l past the last open column stays", m.StepCol(Cursor{0, 2, 0}, 1), Cursor{0, 2, 0}},
		{"clamp leaves a folded column (left first)", m.Clamp(Cursor{0, 1, 0}), Cursor{0, 0, 0}},
		{"clamp from the folded end", m.Clamp(Cursor{0, 3, 0}), Cursor{0, 2, 0}},
	} {
		if tc.got != tc.want {
			t.Errorf("%s: %+v, want %+v", tc.name, tc.got, tc.want)
		}
	}
	m.Fold([]string{"backlog", "todo", "in_progress", "done"})
	if got := m.Clamp(Cursor{0, 2, 0}); got.Col != 2 {
		t.Errorf("with every column folded the cursor stays: %+v", got)
	}
}

func TestWindow(t *testing.T) {
	cols := func(n int, folded ...int) Model {
		m := Model{Lanes: []Lane{{Key: "all", Cells: make([][]*domain.Issue, n)}}}
		for i := range n {
			m.Cols = append(m.Cols, Column{Status: fmt.Sprint(i), Folded: slices.Contains(folded, i)})
		}
		return m
	}
	for _, tc := range []struct {
		name        string
		m           Model
		cols        int
		d           app.Density
		focus       int
		shown, rail string
	}{
		{"normal: 3 around the focus, the rest in the rail", cols(7, 5, 6), 108, app.Normal, 0, "[0 1 2]", "[3 4 5 6]"},
		{"normal: the window slides to the focus", cols(7, 5, 6), 108, app.Normal, 4, "[2 3 4]", "[0 1 5 6]"},
		{"wide: every open column, folded ones in the rail", cols(7, 5, 6), 320, app.Wide, 0, "[0 1 2 3 4]", "[5 6]"},
		{"wide: nothing folded, everything fits, no rail", cols(5), 320, app.Wide, 0, "[0 1 2 3 4]", "[]"},
		{"wide but narrow: a window beside the rail", cols(7), 140, app.Wide, 6, "[4 5 6]", "[0 1 2 3]"},
	} {
		v := New()
		v.m, v.cur = tc.m, Cursor{0, tc.focus, 0}
		shown, rail := v.window(app.Size{Cols: tc.cols, Density: tc.d})
		if fmt.Sprint(shown) != tc.shown || fmt.Sprint(rail) != tc.rail {
			t.Errorf("%s: shown %v rail %v, want %s %s", tc.name, shown, rail, tc.shown, tc.rail)
		}
	}
}

func TestRingQuarter(t *testing.T) {
	for _, tc := range []struct {
		done, total int
		want        string
	}{{0, 0, "0"}, {0, 5, "0"}, {1, 9, "1"}, {1, 4, "1"}, {2, 4, "2"}, {3, 4, "3"}, {7, 8, "3"}, {4, 4, "4"}, {5, 4, "4"}} {
		if got := ringQuarter(tc.done, tc.total); got != tc.want {
			t.Errorf("ringQuarter(%d, %d) = %s, want %s", tc.done, tc.total, got, tc.want)
		}
	}
}

// checkKeys walks a view tree and fails on duplicate sibling keys (Tern refuses such a frame).
func checkKeys(t *testing.T, path string, n tern.Node) {
	t.Helper()
	seen := map[string]bool{}
	for i, ch := range n.Children {
		if ch == nil {
			continue
		}
		cn := ch.Node()
		k := fmt.Sprint(i)
		if v, ok := cn.Props["key"]; ok {
			k = fmt.Sprint(v)
		}
		if seen[k] {
			t.Errorf("duplicate key %s.%s", path, k)
		}
		seen[k] = true
		checkKeys(t, path+"."+k, cn)
	}
	for name, s := range n.Slots {
		if s != nil {
			checkKeys(t, path+"."+name, s.Node())
		}
	}
}

func openFixture(t *testing.T, name string) *app.Ctx {
	dir := filepath.Join("..", "..", "..", "fixtures", name)
	if _, err := os.Stat(filepath.Join(dir, "meta.json")); err != nil {
		t.Skip("fixture missing")
	}
	src, _ := api.ParseSource("fixture:" + dir)
	s, err := store.Open(context.Background(), store.Options{Source: src, StateDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	waitFor(t, func() bool {
		_, a := s.Issues()
		_, b := s.Statuses()
		_, c := s.Workflows()
		_, d := s.TaskSnapshot()
		_, e := s.Projects()
		return a.Loaded && b.Loaded && c.Loaded && d.Loaded && e.Loaded
	})
	return &app.Ctx{Store: s}
}

func waitFor(t *testing.T, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatal("timeout")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func render(t *testing.T, c *app.Ctx, v *View, cols int) string {
	t.Helper()
	sz := app.Size{Cols: cols, Rows: 70, Density: app.DensityFor(cols)}
	els := v.Render(c, sz)
	checkKeys(t, fmt.Sprint(cols), tern.Nodes(els).Node())
	if o := v.Overlay(c, sz); o != nil {
		checkKeys(t, "layer", o.Node())
	}
	return tern.Plain(tern.View{Main: tern.Nodes(els)}, cols)
}

func TestRenderFixtures(t *testing.T) {
	for _, fx := range []string{"demo"} {
		c := openFixture(t, fx)
		v := New()
		for _, swim := range swimOrder {
			v.swim = swim
			for _, cols := range []int{48, 108, 160, 320} {
				out := render(t, c, v, cols)
				if !strings.Contains(out, "Todo") {
					t.Fatalf("%s %s %d: no Todo column:\n%s", fx, swim, cols, out)
				}
			}
		}
		v.swim = ""
		v.Key(c, tern.Key{Name: "b"})
		render(t, c, v, 320)
		for _, col := range v.m.Cols {
			if want := col.Status == "backlog" || col.Status == "done" || col.Status == "cancelled"; col.Folded != want {
				t.Errorf("%s: %s folded=%v, want %v (b collapses Backlog; Done and Cancelled start collapsed)", fx, col.Status, col.Folded, want)
			}
		}
		if at := v.m.Clamp(Cursor{0, 0, 0}); v.m.Cols[at.Col].Folded {
			t.Errorf("%s: the cursor should skip collapsed columns", fx)
		}
		// f opens the shared filter panel (modal, own overlay); esc closes it
		v.Key(c, tern.Key{Name: "f"})
		if !v.Capturing() || v.Overlay(c, app.Size{Cols: 108, Rows: 70, Density: app.Normal}) == nil {
			t.Errorf("%s: f should open the filter panel", fx)
		}
		render(t, c, v, 108)
		v.Key(c, tern.Key{Name: "escape"})
		// a search narrows every column
		before := v.m.Total
		v.Key(c, tern.Key{Name: "/"})
		for _, r := range "zzzz-no-such-title" {
			v.Key(c, tern.Key{Name: string(r), Text: string(r)})
		}
		v.Key(c, tern.Key{Name: "enter"})
		render(t, c, v, 108)
		if v.m.Total != 0 || before == 0 || len(v.m.Cols) == 0 {
			t.Errorf("%s: search should empty the columns but keep them (total %d → %d, cols %d)", fx, before, v.m.Total, len(v.m.Cols))
		}
		v.Key(c, tern.Key{Name: "escape"})
		render(t, c, v, 108)
		if v.m.Total != before {
			t.Errorf("%s: esc should clear the search", fx)
		}
		// o → Group by → Assignee regroups the columns
		v.Key(c, tern.Key{Name: "o"})
		v.Key(c, tern.Key{Name: "enter"}) // "Group by"
		v.Key(c, tern.Key{Name: "down"})
		v.Key(c, tern.Key{Name: "enter"}) // Assignee
		v.Key(c, tern.Key{Name: "escape"})
		render(t, c, v, 320)
		if v.grouping != "assignee" || len(v.m.Cols) == 0 || v.m.Cols[0].Status != "" {
			t.Errorf("%s: grouping %q", fx, v.grouping)
		}
	}
}

func TestMoveInFixture(t *testing.T) {
	c := openFixture(t, "demo")
	v := New()
	render(t, c, v, 320)
	// find a member-owned or unassigned todo card and move it right with shift+l
	todo := -1
	for i, col := range v.m.Cols {
		if col.Status == "todo" {
			todo = i
		}
	}
	var pick *domain.Issue
	for r, x := range v.m.Cell(0, todo) {
		if typ, _ := x.Assignee(); typ != "agent" && typ != "squad" {
			v.setCursor(Cursor{0, todo, r})
			pick = x
			break
		}
	}
	if pick == nil {
		t.Skip("no member-owned todo card")
	}
	next := v.m.Cols[todo+1].Status
	v.Key(c, tern.Key{Name: "l", Shift: true})
	if v.dlg != nil {
		t.Fatalf("unexpected confirmation for %s", pick.Identifier)
	}
	waitFor(t, func() bool { x, _ := c.Store.Issue(pick.ID); return x.Status == next })
	render(t, c, v, 320)
	if v.selected() == nil || v.selected().ID != pick.ID || v.m.Cols[v.cur.Col].Status != next {
		t.Errorf("selection should follow the moved card into %s", next)
	}

	// an agent-owned backlog card moved out of backlog asks first (run-confirm)
	var agent *domain.Issue
	at := Cursor{}
	for col := range v.m.Cols {
		for r, x := range v.m.Cell(0, col) {
			if typ, _ := x.Assignee(); typ == "agent" && x.Status == "backlog" && col+1 < len(v.m.Cols) {
				agent, at = x, Cursor{0, col, r}
			}
		}
	}
	if agent == nil {
		return
	}
	v.setCursor(at)
	v.Key(c, tern.Key{Name: "m"})
	v.Key(c, tern.Key{Name: "l"})
	v.Key(c, tern.Key{Name: "enter"})
	if v.dlg == nil || v.dlg.kind != dlgRun || v.dlg.intent != "promote" {
		t.Fatalf("expected run-confirm for %s", agent.Identifier)
	}
	render(t, c, v, 108)
	v.Key(c, tern.Key{Name: "d"}) // move, don't start (PUT suppress_run)
	waitFor(t, func() bool { x, _ := c.Store.Issue(agent.ID); return x.Status != "backlog" })
}

// fakePanel is an IssuePanel that only remembers what it was pointed at.
type fakePanel struct{ ident string }

func (p *fakePanel) Open(c *app.Ctx, ident string)                { p.ident = ident }
func (p *fakePanel) Ident() string                                { return p.ident }
func (p *fakePanel) Render(c *app.Ctx, sz app.Size) tern.Element  { return nil }
func (p *fakePanel) Overlay(c *app.Ctx, sz app.Size) tern.Element { return nil }
func (p *fakePanel) Key(c *app.Ctx, k tern.Key) bool              { return false }
func (p *fakePanel) Capturing() bool                              { return false }
func (p *fakePanel) Hints(c *app.Ctx) []app.Hint                  { return nil }

var _ app.Selector = (*View)(nil)

func TestSelected(t *testing.T) {
	m := Model{Lanes: []Lane{{Cells: [][]*domain.Issue{{is("1", "todo", 1), is("2", "todo", 2)}, {}}}}}
	for _, tc := range []struct {
		name  string
		cur   Cursor
		peek  bool
		panel string // "" = no panel
		want  string
	}{
		{"card under cursor", Cursor{0, 0, 1}, false, "", "NW-2"},
		{"empty cell", Cursor{0, 1, 0}, false, "", ""},
		{"closed peek keeps the cursor", Cursor{0, 0, 0}, false, "NW-9", "NW-1"},
		{"peek drawer wins", Cursor{0, 0, 0}, true, "NW-9", "NW-9"},
		{"peek panel with nothing open", Cursor{0, 0, 1}, true, "-", "NW-2"},
	} {
		v := New()
		v.m, v.cur, v.peek = m, tc.cur, tc.peek
		switch tc.panel {
		case "":
		case "-":
			v.panel = &fakePanel{}
		default:
			v.panel = &fakePanel{ident: tc.panel}
		}
		if got := v.Selected(nil); got != tc.want {
			t.Errorf("%s: Selected = %q, want %q", tc.name, got, tc.want)
		}
	}
}
