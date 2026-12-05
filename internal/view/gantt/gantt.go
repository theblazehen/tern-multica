// Package gantt is the project gantt (id "gantt"): the web project page's gantt at parity (rows are the
// project's issues with a start or due date, completed hidden unless asked, a bar from start to due, a
// diamond for a single date, inverted dates flagged, colour by status category, day/week/month zoom
// opening at today, read-only), grouped by parent. Horizontally it is the web's chart (chart.go): a
// label column, a two-band date axis, status-coloured bars, milestone diamonds and a today line placed
// with CSS percentages; vertically (time runs down, issues are columns; the Compact default) bars are
// stacked `meter` parts. `v` flips either way.
package gantt

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/stencil-hq/tern-sdk/go/tern"
	"github.com/stencil-hq/tern-sdk/go/tern/ui"

	"github.com/theblazehen/tern-multica/internal/app"
	"github.com/theblazehen/tern-multica/internal/domain"
	"github.com/theblazehen/tern-multica/internal/kit"
	"github.com/theblazehen/tern-multica/internal/store/query"
)

func init() { app.RegisterView("gantt", func() app.View { return New() }) }

// Geometry estimates (cells / lines); Size.Rows is the pty's rows.
const (
	chrome      = 12 // shell head, tabs, view head, axis, legend, margins
	laneW       = 7  // vertical layout: cells per issue lane
	gutterW     = 8  // vertical layout: the unit label gutter
	sepPart     = 0.015
	laneGapFrac = 0.2
)

// cellsPerUnit is the horizontal width the axis gives one unit at each zoom.
var cellsPerUnit = map[Zoom]int{ZoomDay: 3, ZoomWeek: 6, ZoomMonth: 9}

// vUnits caps the vertical window per zoom (six weeks of days, half a year of weeks, a year and a half
// of months); vChrome is the lines the vertical layout needs besides its unit rows.
var vUnits = map[Zoom]int{ZoomDay: 42, ZoomWeek: 26, ZoomMonth: 18}

// hUnits caps the horizontal window the same way (a monitor would otherwise show most of a year of
// weeks with hairline bars).
var hUnits = map[Zoom]int{ZoomDay: 60, ZoomWeek: 26, ZoomMonth: 12}

const vChrome = 22

// sansLines converts Size.Rows (pty rows, mono) into sans text lines (~0.9 of them, measured).
func sansLines(sz app.Size) int { return max(10, sz.Rows) * 9 / 10 }

// View is the gantt.
type View struct {
	project   string
	zoom      Zoom
	completed bool
	byParent  bool
	vertical  *bool // nil: follow the density (vertical at Compact/Normal)
	pan       int   // units from the today-anchored window
	sel       int   // selected row in Flat order
	selID     string

	rows  []Row
	vert  bool // the layout of the last render (keys follow the picture)
	lastN int  // units in the last window (pan step = a quarter)
	peek  bool
	panel app.IssuePanel
	pick  *kit.Pick
}

// New opens at week zoom, grouped by parent.
func New() *View { return &View{zoom: ZoomWeek, byParent: true} }

func (v *View) ID() string              { return "gantt" }
func (v *View) Title() string           { return "Gantt" }
func (v *View) Badge(c *app.Ctx) string { return "" }
func (v *View) Capturing() bool {
	return v.pick.Open() || (v.peek && v.panel != nil && v.panel.Capturing())
}

func (v *View) isVertical(sz app.Size) bool {
	if v.vertical != nil {
		return *v.vertical
	}
	return sz.Density == app.Compact
}

// Open selects an issue (switching to its project) and peeks it.
func (v *View) Open(c *app.Ctx, ident string) bool {
	is, st := c.Store.Issue(ident)
	if !st.Loaded || !Scheduled(&is) {
		return false
	}
	v.project, v.selID = is.Project(), is.ID
	v.openPeek(c, is.Identifier)
	return true
}

// projectCounts counts scheduled (open, all) issues per project.
func projectCounts(issues []domain.Issue, q *query.Context) (open, all map[string]int) {
	open, all = map[string]int{}, map[string]int{}
	for i := range issues {
		is := &issues[i]
		if !Scheduled(is) {
			continue
		}
		all[is.Project()]++
		if !Completed(is, q) {
			open[is.Project()]++
		}
	}
	return open, all
}

// defaultProject is the project with the most open scheduled issues (ties: title).
func defaultProject(projects []domain.Project, open map[string]int) string {
	best, bestN := "", 0
	for _, p := range projects {
		if n := open[p.ID]; n > bestN || (n == bestN && n > 0 && strings.ToLower(p.Title) < strings.ToLower(titleOf(projects, best))) {
			best, bestN = p.ID, n
		}
	}
	if best == "" && len(projects) > 0 {
		best = projects[0].ID
	}
	return best
}

func titleOf(ps []domain.Project, id string) string {
	for _, p := range ps {
		if p.ID == id {
			return p.Title
		}
	}
	return ""
}

func (v *View) hints(c *app.Ctx, vert bool) []app.Hint {
	if v.pick.Open() {
		return []app.Hint{{Keys: "type", What: "filter"}, {Keys: "↑↓", What: "move"}, {Keys: "enter", What: "choose"}, {Keys: "esc", What: "close"}}
	}
	if v.peek {
		h := []app.Hint{{Keys: "J/K", What: "prev/next"}, {Keys: "esc", What: "close"}}
		if v.panel != nil {
			for _, ph := range v.panel.Hints(c) {
				if ph.Keys != "J/K" && ph.Keys != "esc" { // the peek owns these
					h = append(h, ph)
				}
			}
		}
		return h
	}
	nav := []app.Hint{{Keys: "j/k", What: "issue"}, {Keys: "h/l", What: "pan"}}
	if vert {
		nav = []app.Hint{{Keys: "h/l", What: "issue"}, {Keys: "j/k", What: "pan"}}
	}
	return append(nav, app.Hint{Keys: "enter", What: "peek"}, app.Hint{Keys: "z", What: "zoom"}, app.Hint{Keys: "t", What: "today"}, app.Hint{Keys: "p", What: "project"},
		app.Hint{Keys: "c", What: onOff(v.completed, "hide completed", "show completed")}, app.Hint{Keys: "o", What: onOff(v.byParent, "flat list", "group by parent")}, app.Hint{Keys: "v", What: onOff(vert, "horizontal", "vertical")})
}

// Hints is the legend.
func (v *View) Hints(c *app.Ctx) []app.Hint { return v.hints(c, v.vert) }

func onOff(b bool, on, off string) string {
	if b {
		return on
	}
	return off
}

// Key handles the gantt keys. Navigation follows the picture: in the vertical layout issues run
// across (h/l) and time runs down (j/k).
func (v *View) Key(c *app.Ctx, k tern.Key) bool {
	if v.pick.Open() {
		if v.pick.Key(k) == kit.PickChosen {
			if ch := v.pick.Chosen(); len(ch) > 0 {
				v.project, v.sel, v.selID, v.pan = ch[0], 0, "", 0
			}
		}
		return true
	}
	if v.peek {
		return v.peekKey(c, k)
	}
	vert := v.vert
	step := func(d int) { v.select_(v.sel + d) }
	pan := func(d int) { v.pan += d * max(1, v.lastN/4) }
	switch {
	case k.Name == "j" && !vert, k.Name == "down" && !vert, k.Name == "l" && vert, k.Name == "right" && vert:
		step(1)
	case k.Name == "k" && !vert, k.Name == "up" && !vert, k.Name == "h" && vert, k.Name == "left" && vert:
		step(-1)
	case k.Name == "l" && !vert, k.Name == "right" && !vert, k.Name == "j" && vert, k.Name == "down" && vert:
		pan(1)
	case k.Name == "h" && !vert, k.Name == "left" && !vert, k.Name == "k" && vert, k.Name == "up" && vert:
		pan(-1)
	case k.Name == "g" && k.Shift, k.Name == "end":
		v.select_(len(v.rows) - 1)
	case k.Name == "g", k.Name == "home":
		v.select_(0)
	case k.Name == "enter":
		if v.sel < len(v.rows) {
			v.openPeek(c, v.rows[v.sel].Issue.Identifier)
		}
	case k.Name == "z":
		v.zoom = zooms[(slices.Index(zooms, v.zoom)+1)%len(zooms)]
		v.pan = 0
	case k.Name == "+" || k.Name == "=":
		v.zoom, v.pan = v.zoom.step(-1), 0
	case k.Name == "-":
		v.zoom, v.pan = v.zoom.step(1), 0
	case k.Name == "t":
		v.pan = 0
	case k.Name == "c":
		v.completed = !v.completed
	case k.Name == "o":
		v.byParent = !v.byParent
	case k.Name == "v":
		nv := !vert
		v.vertical = &nv
		v.pan = 0
	case k.Name == "p":
		v.openProjects(c)
	default:
		return false
	}
	return true
}

func (v *View) select_(i int) {
	v.sel = clamp(i, 0, max(0, len(v.rows)-1))
	if v.sel < len(v.rows) {
		v.selID = v.rows[v.sel].Issue.ID
	}
}

// Selected (app.Selector) is the peek's open issue while the peek drawer is up, otherwise the selected
// row. Rows of a previous project (switched but not yet re-rendered) do not count: selID is cleared then.
func (v *View) Selected(c *app.Ctx) string {
	if v.peek && v.panel != nil {
		if id := v.panel.Ident(); id != "" {
			return id
		}
	}
	if v.selID == "" {
		return ""
	}
	if v.sel < len(v.rows) && v.rows[v.sel].Issue.ID == v.selID {
		return v.rows[v.sel].Issue.Identifier
	}
	for _, r := range v.rows {
		if r.Issue.ID == v.selID {
			return r.Issue.Identifier
		}
	}
	return ""
}

func clamp(x, lo, hi int) int { return max(lo, min(x, hi)) }

func (v *View) openProjects(c *app.Ctx) {
	projects, _ := c.Store.Projects()
	issues, _ := c.Store.Issues()
	open, all := projectCounts(issues, c.Store.QueryContext())
	items := make([]kit.PickItem, 0, len(projects))
	for _, p := range projects {
		items = append(items, kit.PickItem{ID: p.ID, Label: p.Title, Detail: fmt.Sprintf("%d scheduled, %d open", all[p.ID], open[p.ID])})
	}
	slices.SortStableFunc(items, func(a, b kit.PickItem) int {
		return strings.Compare(a.Label, b.Label)
	})
	v.pick = kit.OpenPick("Project", "project", items, false, v.project)
}

func (v *View) openPeek(c *app.Ctx, ident string) {
	if app.NewIssuePanel == nil {
		c.Toast("Issue detail is not available in this build", "warning")
		return
	}
	if v.panel == nil {
		v.panel = app.NewIssuePanel()
	}
	v.peek = true
	v.panel.Open(c, ident)
}

func (v *View) peekKey(c *app.Ctx, k tern.Key) bool {
	if v.panel.Capturing() {
		v.panel.Key(c, k)
		return true
	}
	switch {
	case k.Name == "escape":
		v.peek = false
	case k.Shift && (k.Name == "j" || k.Name == "down"):
		v.select_(v.sel + 1)
		v.panel.Open(c, v.rows[v.sel].Issue.Identifier)
	case k.Shift && (k.Name == "k" || k.Name == "up"):
		v.select_(v.sel - 1)
		v.panel.Open(c, v.rows[v.sel].Issue.Identifier)
	default:
		if v.panel.Key(c, k) {
			return true
		}
		return k.Name != "q" && k.Name != "tab"
	}
	return true
}

// Overlay is the project picker or the peek drawer.
func (v *View) Overlay(c *app.Ctx, sz app.Size) tern.Element {
	if v.pick.Open() {
		return v.pick.Overlay()
	}
	if !v.peek || v.panel == nil {
		return nil
	}
	frac := map[app.Density]float64{app.Compact: 1, app.Normal: 0.72, app.Wide: 0.5}[sz.Density]
	inner := app.Size{Cols: int(float64(sz.Cols) * frac), Rows: sz.Rows}
	inner.Density = app.DensityFor(inner.Cols)
	meta := ""
	if v.sel < len(v.rows) {
		meta = fmt.Sprintf("%d of %d scheduled", v.sel+1, len(v.rows))
	}
	drawer := ui.Overlay{Common: ui.Common{Key: "peek"}, Side: ui.SideRight, SizeFrac: frac, Head: ui.T(v.panel.Ident()), Meta: ui.T(meta),
		End:      ui.Button{Common: ui.Common{Key: "close", OnClick: func(*tern.Action) { v.peek = false; c.Redraw() }}, Icon: "x", Variant: ui.ButtonQuiet, Size: ui.SizeSM, Keys: []string{"esc"}},
		Children: []tern.Element{v.panel.Render(c, inner)}}
	if o := v.panel.Overlay(c, inner); o != nil {
		return tern.Nodes{drawer, o}
	}
	return drawer
}

// --- render ---------------------------------------------------------------------------------------

// Render draws the view inside one keyed column (its keys never meet the shell's).
func (v *View) Render(c *app.Ctx, sz app.Size) []tern.Element {
	return []tern.Element{ui.Col{Common: ui.Common{Key: "gantt"}, Gap: ui.GapSM, Children: v.render(c, sz)}}
}

func (v *View) render(c *app.Ctx, sz app.Size) []tern.Element {
	vert := v.isVertical(sz)
	v.vert = vert
	issues, st := c.Store.Issues()
	projects, pst := c.Store.Projects()
	q := c.Store.QueryContext()
	compact := sz.Density == app.Compact
	head := func(meta string) tern.Element {
		if compact {
			return kit.Head("Gantt", meta)
		}
		return kit.Head("Gantt", meta, v.controls(c, sz)...)
	}
	switch {
	case !st.Loaded && st.Err != nil:
		return []tern.Element{head(""), kit.Failed("issues", st.Err)}
	case !pst.Loaded && pst.Err != nil:
		return []tern.Element{head(""), kit.Failed("projects", pst.Err)}
	case !st.Loaded || !pst.Loaded:
		return []tern.Element{head(""), kit.Loading("issues")}
	}
	if v.project == "" || titleOf(projects, v.project) == "" {
		open, _ := projectCounts(issues, q)
		v.project = defaultProject(projects, open)
	}
	groups, hidden := Build(issues, v.project, v.completed, v.byParent, q)
	v.rows = Flat(groups)
	today := Day(c.Store.Now())
	if v.selID != "" {
		for i, r := range v.rows {
			if r.Issue.ID == v.selID {
				v.sel = i
			}
		}
	} else {
		v.sel = FirstCurrent(v.rows, today) // open on the first row that is not already over
	}
	v.select_(v.sel)
	meta := fmt.Sprintf("%s · %d scheduled", titleOf(projects, v.project), len(v.rows))
	if hidden > 0 {
		meta += fmt.Sprintf(" · %d completed hidden", hidden)
	}
	out := []tern.Element{head(meta)}
	if compact { // the controls get their own row in a narrow column
		out = append(out, ui.Row{Common: ui.Common{Key: "zoomrow"}, Gap: ui.GapSM, Justify: ui.JustifyEnd, Align: ui.AlignCenter, Children: v.controls(c, sz)})
	}
	if len(v.rows) == 0 {
		text := "Issues appear here once they have a start or due date. p picks another project."
		if hidden > 0 {
			text = fmt.Sprintf("%d completed issue(s) are hidden: c shows them. p picks another project.", hidden)
		}
		return append(out, kit.Empty("Nothing scheduled in "+titleOf(projects, v.project), text))
	}
	if vert {
		return append(out, v.vertical_(c, sz, groups, q, today)...)
	}
	return append(out, v.horizontal(c, sz, groups, q, today)...)
}

func unitLabel(t time.Time, z Zoom, first bool) string {
	switch z {
	case ZoomMonth:
		if first || t.Month() == time.January {
			return t.Format("Jan 2006")
		}
		return t.Format("Jan")
	case ZoomWeek:
		return t.Format("Jan 2")
	}
	if first || t.Day() == 1 {
		return t.Format("Jan 2")
	}
	return t.Format("2")
}

func rangeText(r Row) string {
	last := r.To.Add(-day)
	if r.Single {
		which := "due "
		if r.Issue.DueDate.IsZero() {
			which = "start "
		}
		return which + r.From.Format("Jan 2")
	}
	return r.From.Format("Jan 2") + "–" + last.Format("Jan 2")
}

// pin keeps every meter's (blank) label/total slots shown so all tracks have the same width (a Tern
// meter quirk: parts meters sometimes un-hide those slots).
var pin = ui.Spans(kit.Sp(" ", ""))

// vertical_ is the narrow layout: time runs down one meter row per unit, issues are columns (a window of
// lanes around the selection with off-screen counts), the selected issue's card underneath.
func (v *View) vertical_(c *app.Ctx, sz app.Size, groups []Group, q *query.Context, today time.Time) []tern.Element {
	fitLanes := max(3, (sz.Cols-gutterW-6)/laneW)
	lo, hi := kit.Page(v.sel, len(v.rows), fitLanes)
	shown := v.rows[lo:hi]
	// group boundaries inside the window get a thin separator
	groupOf := map[string]int{}
	for gi, g := range groups {
		for _, r := range g.Rows {
			groupOf[r.Issue.ID] = gi
		}
	}
	seps := 0
	for i := 1; i < len(shown); i++ {
		if v.byParent && groupOf[shown[i].Issue.ID] != groupOf[shown[i-1].Issue.ID] {
			seps++
		}
	}
	each := (1 - float64(seps)*sepPart) / float64(len(shown))
	// one line per unit, capped per zoom so the window stays a readable span around today
	units := clamp(sansLines(sz)-vChrome, 6, vUnits[v.zoom])
	w := NewWindow(today, v.zoom, units, v.pan)
	v.lastN = units

	heads := []tern.Element{}
	for i, r := range shown {
		if i > 0 && v.byParent && groupOf[r.Issue.ID] != groupOf[shown[i-1].Issue.ID] {
			heads = append(heads, ui.Text{Common: ui.Common{Key: "s" + strconv.Itoa(i), Basis: ui.BasisFrac(sepPart), Shrink: new(0.0)}})
		}
		style := "muted mono"
		if lo+i == v.sel {
			style = "accent mono"
		}
		ri := lo + i
		heads = append(heads, ui.Text{Common: ui.Common{Key: "h" + r.Issue.Identifier, Basis: ui.BasisFrac(each), Shrink: new(1.0), Title: r.Issue.Identifier + " " + r.Issue.Title,
			OnClick: func(*tern.Action) { v.select_(ri); c.Redraw() }}, Truncate: ui.TruncateEnd, Spans: []ui.Span{kit.Sp(r.Issue.Identifier, style)}})
	}
	gut := func(key string, sp ...ui.Span) tern.Element {
		return ui.Text{Common: ui.Common{Key: key, Min: &ui.Bounds{W: ui.Ch(gutterW)}, Max: &ui.Bounds{W: ui.Ch(gutterW)}}, Truncate: ui.TruncateEnd, Spans: sp}
	}
	more := func(n int, s string) []ui.Span {
		if n == 0 {
			return nil
		}
		return []ui.Span{kit.Muted(s)}
	}
	head := ui.Row{Common: ui.Common{Key: "vhead"}, Gap: ui.GapSM, Align: ui.AlignCenter, Children: []tern.Element{
		gut("l", more(lo, fmt.Sprintf("‹%d", lo))...),
		ui.Row{Common: ui.Common{Key: "lanes", Grow: 1, Basis: ui.BasisFrac(0)}, Gap: ui.GapNone, Children: heads},
		ui.Text{Common: ui.Common{Key: "r", Min: &ui.Bounds{W: ui.Ch(4)}}, Spans: more(len(v.rows)-hi, fmt.Sprintf("%d›", len(v.rows)-hi))},
	}}
	var lines []tern.Element
	for u := range units {
		t0, t1 := w.Unit(u), w.Unit(u+1)
		var parts []ui.Part
		for i, r := range shown {
			if i > 0 && v.byParent && groupOf[r.Issue.ID] != groupOf[shown[i-1].Issue.ID] {
				parts = append(parts, ui.Part{Value: sepPart, Token: "track"})
			}
			gap := each * laneGapFrac
			if r.Covers(t0, t1) {
				lbl := r.Issue.Identifier + " " + rangeText(r)
				parts = append(parts, ui.Part{Value: each - gap, Token: Tone(r.Issue, q), Label: lbl, Hatch: r.Single || r.Inverted}, ui.Part{Value: gap, Token: "track"})
			} else {
				parts = append(parts, ui.Part{Value: each, Token: "track"})
			}
		}
		isToday := !today.Before(t0) && today.Before(t1)
		label := unitLabel(t0, v.zoom, u == 0)
		style := "muted"
		if isToday {
			label, style = "today", "accent"
			if v.zoom != ZoomDay {
				label = "▸" + unitLabel(t0, v.zoom, false)
			}
		}
		lines = append(lines, ui.Row{Common: ui.Common{Key: "u" + strconv.Itoa(u)}, Gap: ui.GapSM, Align: ui.AlignCenter, Children: []tern.Element{
			gut("t", kit.Sp(label, style)),
			ui.Meter{Common: ui.Common{Key: "m", Grow: 1, Basis: ui.BasisFrac(0)}, Parts: parts, Size: ui.SizeLG, Label: pin, Total: pin},
			ui.Text{Common: ui.Common{Key: "r", Min: &ui.Bounds{W: ui.Ch(4)}}},
		}})
	}
	out := []tern.Element{head, ui.Col{Common: ui.Common{Key: "slots"}, Gap: ui.GapNone, Children: lines}}
	if v.sel < len(v.rows) {
		out = append(out, v.selCard(c, v.rows[v.sel], q, groups, groupOf))
	}
	return append(out, legend(true))
}

// selCard is the selected issue's summary under the vertical chart.
func (v *View) selCard(c *app.Ctx, r Row, q *query.Context, groups []Group, groupOf map[string]int) tern.Element {
	is := r.Issue
	days := int(r.To.Sub(r.From) / day)
	span := rangeText(r)
	if !r.Single {
		span += fmt.Sprintf(" · %dd", days)
	}
	meta := []ui.Span{kit.StatusSpan(q, is), kit.Muted("  " + span)}
	if r.Inverted {
		meta = append(meta, kit.Sp("  start is after due", "warning"))
	}
	if typ, id := is.Assignee(); typ != "" {
		meta = append(meta, kit.Muted("  · "+q.ActorName(typ, id)))
	}
	kids := []tern.Element{ui.Text{Common: ui.Common{Key: "m"}, Truncate: ui.TruncateEnd, Spans: meta}}
	if g := groups[groupOf[is.ID]]; g.Parent != nil && g.Parent.ID != is.ID {
		kids = append(kids, ui.Text{Common: ui.Common{Key: "p"}, Truncate: ui.TruncateEnd, Spans: []ui.Span{kit.Muted("parent " + g.Title)}})
	}
	return ui.Card{Common: ui.Common{Key: "sel", OnClick: func(*tern.Action) { v.openPeek(c, is.Identifier); c.Redraw() }},
		Head: ui.Spans(kit.Sp(is.Identifier+"  ", "muted mono"), kit.Sp(is.Title, "")), Children: kids}
}
