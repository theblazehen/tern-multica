package gantt

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stencil-hq/tern-sdk/go/tern"

	"github.com/theblazehen/tern-multica/internal/api"
	"github.com/theblazehen/tern-multica/internal/app"
	"github.com/theblazehen/tern-multica/internal/domain"
	"github.com/theblazehen/tern-multica/internal/store"
	"github.com/theblazehen/tern-multica/internal/store/query"
)

func date(s string) domain.Time {
	t, err := domain.ParseTime(s)
	if err != nil {
		panic(err)
	}
	return t
}

func iss(id, status, start, due, parent string) domain.Issue {
	is := domain.Issue{ID: id, Identifier: "NW-" + strings.TrimPrefix(id, "i"), Status: status, ProjectID: new("p")}
	fmt.Sscanf(strings.TrimPrefix(id, "i"), "%d", &is.Number)
	if start != "" {
		is.StartDate = date(start)
	}
	if due != "" {
		is.DueDate = date(due)
	}
	if parent != "" {
		is.ParentIssueID = new(parent)
	}
	return is
}

func TestRowOf(t *testing.T) {
	cases := []struct {
		name           string
		start, due     string
		from, to       string
		single, invert bool
	}{
		{"range", "2026-12-01", "2026-12-09", "2026-12-01", "2026-12-10", false, false},
		{"inverted swaps and flags", "2026-12-09", "2026-12-01", "2026-12-01", "2026-12-10", false, true},
		{"due only is one day", "", "2026-12-11", "2026-12-11", "2026-12-12", true, false},
		{"start only is one day", "2026-12-03", "", "2026-12-03", "2026-12-04", true, false},
	}
	for _, tc := range cases {
		is := iss("i1", "todo", tc.start, tc.due, "")
		r := RowOf(&is)
		if got := r.From.Format("2006-01-02"); got != tc.from {
			t.Errorf("%s: from %s want %s", tc.name, got, tc.from)
		}
		if got := r.To.Format("2006-01-02"); got != tc.to {
			t.Errorf("%s: to %s want %s", tc.name, got, tc.to)
		}
		if r.Single != tc.single || r.Inverted != tc.invert {
			t.Errorf("%s: single=%v inverted=%v", tc.name, r.Single, r.Inverted)
		}
	}
}

func TestUnitStartAndWindow(t *testing.T) {
	thu := time.Date(2026, 12, 3, 13, 42, 0, 0, time.UTC)
	cases := []struct {
		z    Zoom
		want string
	}{{ZoomDay, "2026-12-03"}, {ZoomWeek, "2026-11-30"}, {ZoomMonth, "2026-12-01"}}
	for _, tc := range cases {
		if got := UnitStart(thu, tc.z).Format("2006-01-02"); got != tc.want {
			t.Errorf("%s: %s want %s", tc.z, got, tc.want)
		}
	}
	w := NewWindow(thu, ZoomWeek, 12, 0)
	if got := w.From.Format("2006-01-02"); got != "2026-11-09" { // today's week, 3 weeks in
		t.Errorf("window from %s", got)
	}
	if f := w.Frac(Day(thu)); f < 0.25 || f > 0.34 {
		t.Errorf("today at %.3f, want about a quarter in", f)
	}
	if got := NewWindow(thu, ZoomWeek, 12, 3).From.Format("2006-01-02"); got != "2026-11-30" {
		t.Errorf("pan 3 weeks: %s", got)
	}
}

func TestBuild(t *testing.T) {
	q := query.NewContext(query.Catalog{})
	issues := []domain.Issue{
		iss("i1", "in_progress", "2026-12-01", "2026-12-20", ""), // parent, scheduled
		iss("i2", "todo", "2026-12-05", "2026-12-08", "i1"),
		iss("i3", "todo", "", "2026-12-02", "i1"),
		iss("i4", "done", "2026-11-01", "2026-11-05", ""), // completed
		iss("i5", "todo", "2026-11-20", "", "i9"),         // parent outside the set
		iss("i6", "todo", "", "", ""),                     // unscheduled
		iss("i7", "cancelled", "", "2026-12-01", ""),      // closed
	}
	other := iss("i8", "todo", "2026-12-01", "2026-12-02", "")
	other.ProjectID = new("x")
	issues = append(issues, other)

	groups, hidden := Build(issues, "p", false, false, q)
	if hidden != 2 {
		t.Errorf("hidden %d want 2", hidden)
	}
	var ids []string
	for _, r := range Flat(groups) {
		ids = append(ids, r.Issue.ID)
	}
	if got := strings.Join(ids, ","); got != "i5,i1,i3,i2" { // by start, then number
		t.Errorf("flat order %s", got)
	}

	groups, _ = Build(issues, "p", true, true, q)
	var shape []string
	for _, g := range groups {
		var rs []string
		for _, r := range g.Rows {
			rs = append(rs, fmt.Sprintf("%s%v", r.Issue.ID, map[bool]string{true: "c", false: ""}[r.Child]))
		}
		shape = append(shape, g.Title+":"+strings.Join(rs, " "))
	}
	want := []string{"i9:i5c", "NW-1  :i1 i3c i2c", "No parent:i4 i7"}
	if strings.Join(shape, "|") != strings.Join(want, "|") {
		t.Errorf("groups\n got %q\nwant %q", shape, want)
	}
}

func TestSpanOfAndPlace(t *testing.T) {
	today := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)
	w := NewWindow(today, ZoomDay, 20, 0) // Nov 28 .. Dec 18
	is := iss("i1", "todo", "2026-12-01", "2026-12-05", "")
	sp := spanOf(RowOf(&is), w)
	if sp.Kind != "bar" || sp.A < 0.149 || sp.A > 0.151 || sp.B-sp.A < 0.249 || sp.B-sp.A > 0.251 { // Dec 1 is day 3; 5 of 20 days
		t.Fatalf("bar %+v", sp)
	}
	long := iss("i4", "todo", "2026-11-01", "2027-02-01", "")
	if sp := spanOf(RowOf(&long), w); sp.Kind != "bar" || sp.A != 0 || sp.B != 1 {
		t.Errorf("a bar wider than the window is clamped to it: %+v", sp)
	}
	ms := iss("i2", "in_progress", "", "2026-12-10", "")
	if sp := spanOf(RowOf(&ms), w); sp.Kind != "dia" || sp.A < 0.62 || sp.A > 0.63 { // the middle of Dec 10 (day 12.5 of 20)
		t.Errorf("milestone %+v", sp)
	}
	early := iss("i3", "todo", "2026-10-01", "2026-10-03", "")
	if sp := spanOf(RowOf(&early), w); sp.Kind != "before" {
		t.Errorf("off-window before: %+v", sp)
	}
	late := iss("i5", "todo", "", "2027-03-01", "")
	if sp := spanOf(RowOf(&late), w); sp.Kind != "after" {
		t.Errorf("off-window after: %+v", sp)
	}
	for _, tc := range []struct {
		f       float64
		p, tens string
	}{{0, "0", "0"}, {0.1234, "12", "3"}, {0.9996, "100", "0"}, {1.7, "100", "0"}, {-0.2, "0", "0"}, {0.5, "50", "0"}} {
		a := map[string]any{}
		place(a, "gl", tc.f)
		if a["data-gl"] != tc.p || a["data-glt"] != tc.tens {
			t.Errorf("place(%v) = %v.%v, want %s.%s", tc.f, a["data-gl"], a["data-glt"], tc.p, tc.tens)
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
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		_, a := s.Issues()
		_, b := s.Projects()
		_, c := s.Statuses()
		if a.Loaded && b.Loaded && c.Loaded {
			return &app.Ctx{Store: s}
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("fixture did not load")
	return nil
}

func TestRenderDemoFixture(t *testing.T) {
	c := openFixture(t, "demo")
	v := New()
	for _, cols := range []int{50, 108, 160, 320} {
		for _, vert := range []bool{true, false} {
			v.vertical = &vert
			for _, z := range zooms {
				v.zoom = z
				sz := app.Size{Cols: cols, Rows: 70, Density: app.DensityFor(cols)}
				els := v.Render(c, sz)
				checkKeys(t, fmt.Sprintf("%d/%v/%s", cols, vert, z), tern.Nodes(els).Node())
				out := tern.Plain(tern.View{Main: tern.Nodes(els)}, cols)
				if !strings.Contains(out, "Website relaunch") {
					t.Fatalf("default project should be Website relaunch (most dated open issues):\n%s", out)
				}
			}
		}
	}
	if len(v.rows) < 25 {
		t.Errorf("Website relaunch rows %d", len(v.rows))
	}
}

func TestFirstCurrent(t *testing.T) {
	today := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)
	mk := func(due string) Row { x := iss("i1", "todo", "", due, ""); return RowOf(&x) }
	cases := []struct {
		rows []Row
		want int
	}{
		{[]Row{mk("2026-10-11"), mk("2026-12-03"), mk("2026-12-11")}, 1}, // due today still counts
		{[]Row{mk("2026-10-11"), mk("2026-11-11")}, 0},                   // all past: first row
		{nil, 0},
	}
	for i, tc := range cases {
		if got := FirstCurrent(tc.rows, today); got != tc.want {
			t.Errorf("case %d: %d want %d", i, got, tc.want)
		}
	}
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
	a, b := iss("i1", "todo", "2026-01-01", "", ""), iss("i2", "todo", "2026-01-02", "", "")
	rows := []Row{{Issue: &a}, {Issue: &b}}
	for _, tc := range []struct {
		name  string
		sel   int
		selID string
		peek  string // "" = no peek
		want  string
	}{
		{"selected row", 1, "i2", "", "NW-2"},
		{"index stale, id wins", 0, "i2", "", "NW-2"},
		{"project switched, not re-rendered", 0, "", "", ""},
		{"id no longer in rows", 0, "i7", "", ""},
		{"peek drawer wins", 0, "i1", "NW-9", "NW-9"},
	} {
		v := New()
		v.rows, v.sel, v.selID = rows, tc.sel, tc.selID
		if tc.peek != "" {
			v.peek, v.panel = true, &fakePanel{ident: tc.peek}
		}
		if got := v.Selected(nil); got != tc.want {
			t.Errorf("%s: Selected = %q, want %q", tc.name, got, tc.want)
		}
	}
}
