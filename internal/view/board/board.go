// Package board is the kanban view (id "board"): the web UI's issues board at parity (columns from the
// status catalog / workflow, cards with the web's properties, group-by, swimlanes, hidden columns,
// sub-issues toggle, drops through the move endpoint with the handoff and run confirmations) plus
// two additions: time-in-column ages that turn amber/red for stale started work, and a live spinner
// with Tern-clocked elapsed time on cards whose agent is running.
package board

import (
	"slices"
	"time"

	"github.com/stencil-hq/tern-sdk/go/tern"

	"github.com/theblazehen/tern-multica/internal/app"
	"github.com/theblazehen/tern-multica/internal/domain"
	"github.com/theblazehen/tern-multica/internal/kit"
	"github.com/theblazehen/tern-multica/internal/store"
	"github.com/theblazehen/tern-multica/internal/view/create"
	"github.com/theblazehen/tern-multica/internal/view/list/filter"
)

func init() { app.RegisterView("board", func() app.View { return New() }) }

// Card property keys (view-store.ts CARD_PROPERTY_OPTIONS) and the web defaults.
var cardProps = []struct{ Key, Label string }{
	{"priority", "Priority"}, {"description", "Description"}, {"assignee", "Assignee"},
	{"startDate", "Start date"}, {"dueDate", "Due date"}, {"project", "Project"},
	{"labels", "Labels"}, {"childProgress", "Sub-issue progress"}, {"pullRequests", "Pull requests"},
}

func defaultCardProps() map[string]bool {
	return map[string]bool{"priority": true, "assignee": true, "dueDate": true, "project": true, "childProgress": true}
}

// View is the board.
type View struct {
	// idx indexes the store's issue snapshot (shared and read-only, replaced on change); rebuilt only
	// when the snapshot changes, not on every render (5k issues made it 40% of a board frame).
	idx     map[string]*domain.Issue
	idxSnap *domain.Issue
	idxLen  int
	// display (the web's view-store display for the board)
	grouping string // status|assignee|project|property:<id>
	swim     string // "" | parent | project | assignee
	sortBy   string
	sortDir  string
	showSub  bool
	hidden   []string // collapsed status columns (drawn as chips; web hides ["cancelled"])
	tint     bool     // status-tinted column trays (the web docs' project board) instead of neutral ones
	props    map[string]bool
	propIDs  []string // custom property ids shown on cards

	// filters
	filt      filter.Model
	fpanel    filter.Panel
	search    kit.Line
	searching bool

	// selection
	m      Model
	cur    Cursor
	selID  string
	colOff int // first column of the Normal focus window

	mv    *moveState
	peek  bool
	panel app.IssuePanel
	dlg   *dialog
	pick  *kit.Pick
	pickK string // what the open pick edits
	form  *create.Form

	movedAt map[string]time.Time // local record of moves made here (ages restart)
	pending string               // an Open that arrived before the issues loaded
}

// New builds a board with the web's defaults (grouped by status, sub-issues shown) except that Done
// joins Cancelled as a collapsed column: finished work stays one click away as a chip with its count
// while the trays show the work in flight.
func New() *View {
	d := domain.DefaultDisplay()
	return &View{grouping: "status", sortBy: d.SortBy, sortDir: d.SortDirection, showSub: true,
		hidden: []string{"done", "cancelled"}, props: defaultCardProps(), movedAt: map[string]time.Time{}}
}

func (v *View) ID() string              { return "board" }
func (v *View) Title() string           { return "Board" }
func (v *View) Badge(c *app.Ctx) string { return "" }

// Capturing: text entry, dialogs, pickers, move mode and the peek's own editors own every key.
func (v *View) Capturing() bool {
	return v.searching || v.dlg != nil || v.pick.Open() || v.mv != nil || v.form.Open() || v.fpanel.Capturing() ||
		(v.peek && v.panel != nil && v.panel.Capturing())
}

// Open selects an issue on the board and peeks it. Before the issues have loaded it is remembered and
// applied on the first render with data (a --issue at start-up).
func (v *View) Open(c *app.Ctx, ident string) bool {
	if st, _ := v.compute(c, app.Size{}); !st.Loaded {
		v.pending = ident
		return true
	}
	for l := range v.m.Lanes {
		for col, cell := range v.m.Lanes[l].Cells {
			for r, is := range cell {
				if is.Identifier == ident || is.ID == ident {
					v.cur, v.selID = Cursor{l, col, r}, is.ID
					v.openPeek(c, is)
					return true
				}
			}
		}
	}
	return false
}

// spec is the list query the board renders.
func (v *View) spec() store.ListSpec {
	sub := v.showSub
	sp := store.ListSpec{
		Display:  domain.ViewDisplay{ShowSubIssues: &sub, ViewMode: "board", Grouping: v.grouping, SortBy: v.sortBy, SortDirection: v.sortDir, SwimlaneGrouping: v.swim},
		Grouping: v.grouping,
		Hidden:   []string{}, // collapsed columns keep their cards (counts, drops); see Model.Fold
		Search:   v.search.String(),
	}
	v.filt.Apply(&sp)
	return sp
}

func (v *View) manual() bool { return v.grouping == "status" && v.sortBy == "position" }

// compute refreshes the model from the store and keeps the selection on the same issue.
func (v *View) compute(c *app.Ctx, sz app.Size) (store.State, bool) {
	sp := v.spec()
	res, st := c.Store.List(sp)
	q := c.Store.QueryContext()
	issues, _ := c.Store.Issues()
	if len(issues) == 0 || &issues[0] != v.idxSnap || len(issues) != v.idxLen {
		v.idx = make(map[string]*domain.Issue, len(issues))
		for i := range issues {
			v.idx[issues[i].ID] = &issues[i]
		}
		v.idxSnap, v.idxLen = nil, len(issues)
		if len(issues) > 0 {
			v.idxSnap = &issues[0]
		}
	}
	all := v.idx
	var cols []string
	if v.grouping == "status" {
		for _, g := range res.Groups {
			cols = append(cols, g.Value.Status)
		}
		wfs, _ := c.Store.Workflows()
		cols = StatusColumns(cols, DefaultWorkflow(wfs), len(sp.Query.StatusFilters) > 0)
		if cols == nil {
			cols = []string{}
		}
	}
	v.m = Build(res, all, v.swim, cols, v.manual(), q)
	if v.grouping == "status" {
		v.m.Fold(v.hidden)
	}
	if v.selID != "" {
		if at, ok := v.m.Find(v.selID); ok {
			v.cur = at
		}
	}
	v.cur = v.m.Clamp(v.cur)
	if is := v.m.At(v.cur); is != nil {
		v.selID = is.ID
	}
	return st, st.Loaded
}

func (v *View) selected() *domain.Issue { return v.m.At(v.cur) }

// Selected (app.Selector) is the peek's open issue while the peek drawer is up (the panel may have been
// pointed elsewhere), otherwise the card under the cursor (the card being carried in move mode).
func (v *View) Selected(c *app.Ctx) string {
	if v.peek && v.panel != nil {
		if id := v.panel.Ident(); id != "" {
			return id
		}
	}
	if is := v.selected(); is != nil {
		return is.Identifier
	}
	return ""
}

func (v *View) setCursor(cur Cursor) {
	v.cur = v.m.Clamp(cur)
	if is := v.m.At(v.cur); is != nil {
		v.selID = is.ID
	}
}

// Hints is the legend for the current mode.
func (v *View) Hints(c *app.Ctx) []app.Hint {
	switch {
	case v.form.Open():
		return v.form.Hints(c)
	case v.fpanel.Capturing():
		return v.fpanel.Hints(c)
	case v.dlg != nil:
		return v.dlg.hints()
	case v.pick.Open():
		return []app.Hint{{Keys: "type", What: "filter"}, {Keys: "↑↓", What: "move"}, {Keys: "enter", What: "choose"}, {Keys: "esc", What: "close"}}
	case v.searching:
		return []app.Hint{{Keys: "type", What: "search"}, {Keys: "enter", What: "keep"}, {Keys: "esc", What: "clear"}}
	case v.mv != nil:
		h := []app.Hint{{Keys: "h/l", What: "column"}}
		if len(v.m.Lanes) > 1 {
			h = append(h, app.Hint{Keys: "j/k", What: "lane"})
		}
		if v.manual() {
			h = append(h, app.Hint{Keys: "J/K", What: "slot"})
		}
		return append(h, app.Hint{Keys: "enter", What: "drop"}, app.Hint{Keys: "esc", What: "cancel"})
	case v.peek:
		h := []app.Hint{{Keys: "J/K", What: "prev/next"}, {Keys: "H/L", What: "column"}, {Keys: "esc", What: "close"}}
		if v.panel != nil {
			for _, ph := range v.panel.Hints(c) {
				switch ph.Keys {
				case "J/K", "H/L", "esc": // the peek owns these (web: J/K/H/L step, esc closes)
				default:
					h = append(h, ph)
				}
			}
		}
		return h
	}
	return []app.Hint{
		{Keys: "hjkl", What: "cards"}, {Keys: "enter", What: "peek"}, {Keys: "m", What: "move"}, {Keys: "⇧H/L", What: "move ←→"},
		{Keys: "n", What: "new"}, {Keys: "s", What: "lanes"}, {Keys: "c", What: "collapse"}, {Keys: "f", What: "filter"},
		{Keys: "/", What: "search"}, {Keys: "o", What: "display"},
	}
}

// Key routes a key by mode.
func (v *View) Key(c *app.Ctx, k tern.Key) bool {
	switch {
	case v.form.Open():
		v.form.Key(c, k)
		return true
	case v.fpanel.Capturing():
		v.fpanel.Key(c, k)
		return true
	case v.dlg != nil:
		v.dlgKey(c, k)
		return true
	case v.pick.Open():
		v.pickKey(c, k)
		return true
	case v.searching:
		switch v.search.Key(k) {
		case kit.Submitted:
			v.searching = false
		case kit.Cancelled:
			v.searching = false
			v.search.Clear()
		}
		return true
	case v.mv != nil:
		v.moveKey(c, k)
		return true
	case v.peek:
		return v.peekKey(c, k)
	}
	switch {
	case k.Name == "h" && k.Shift, k.Name == "left" && k.Shift:
		v.stepMove(c, -1)
	case k.Name == "l" && k.Shift, k.Name == "right" && k.Shift:
		v.stepMove(c, 1)
	case k.Name == "h", k.Name == "left":
		v.setCursor(v.m.StepCol(v.cur, -1))
	case k.Name == "l", k.Name == "right":
		v.setCursor(v.m.StepCol(v.cur, 1))
	case k.Name == "j", k.Name == "down":
		v.setCursor(v.m.StepRow(v.cur, 1))
	case k.Name == "k", k.Name == "up":
		v.setCursor(v.m.StepRow(v.cur, -1))
	case k.Name == "g" && k.Shift, k.Name == "end":
		v.setCursor(v.m.Edge(v.cur, 1))
	case k.Name == "g", k.Name == "home":
		v.setCursor(v.m.Edge(v.cur, -1))
	case k.Name == "enter":
		if is := v.selected(); is != nil {
			v.openPeek(c, is)
		}
	case k.Name == "m":
		v.startMove()
	case k.Name == "n":
		v.newIn(c, v.cur.Col, v.cur.Lane)
	case k.Name == "s":
		v.swim = nextSwim(v.swim)
		c.Toast("Swimlanes: "+swimLabel(v.swim), "")
	case k.Name == "b":
		v.toggleHidden("backlog")
	case k.Name == "c" && k.Shift:
		v.hidden = []string{}
	case k.Name == "c":
		if col := v.focusColumn(); col != nil && col.Status != "" {
			v.toggleHidden(col.Status)
		}
	case k.Name == "f":
		v.fpanel.Open(c, &v.filt, v.spec())
	case k.Name == "/":
		v.searching = true
	case k.Name == "o":
		v.openDisplay(c)
	case k.Name == "escape":
		if v.search.Empty() && v.filt.Active() == 0 {
			return false
		}
		v.search.Clear()
		v.filt = filter.Model{}
	default:
		return false
	}
	return true
}

func (v *View) toggleHidden(status string) {
	if i := slices.Index(v.hidden, status); i >= 0 {
		v.hidden = slices.Delete(v.hidden, i, i+1)
	} else {
		v.hidden = append(v.hidden, status)
	}
}

// focusColumn is the column under the cursor, nil when there is none.
func (v *View) focusColumn() *Column {
	if v.cur.Col < 0 || v.cur.Col >= len(v.m.Cols) {
		return nil
	}
	return &v.m.Cols[v.cur.Col]
}

func swimLabel(s string) string {
	switch s {
	case SwimParent:
		return "parent"
	case SwimProject:
		return "project"
	case SwimAssignee:
		return "assignee"
	}
	return "off"
}

// --- peek -----------------------------------------------------------------------------------------

func (v *View) openPeek(c *app.Ctx, is *domain.Issue) {
	if app.NewIssuePanel == nil {
		c.Toast("Issue detail is not available in this build", "warning")
		return
	}
	if v.panel == nil {
		v.panel = app.NewIssuePanel()
	}
	v.peek = true
	v.panel.Open(c, is.Identifier)
}

// peekKey: the panel's editors first, then J/K/H/L stepping through the board as the web peek does,
// esc closes; everything else goes to the panel (its field keys).
func (v *View) peekKey(c *app.Ctx, k tern.Key) bool {
	if v.panel != nil && v.panel.Capturing() {
		v.panel.Key(c, k)
		return true
	}
	step := func(cur Cursor) {
		v.setCursor(cur)
		if is := v.selected(); is != nil {
			v.panel.Open(c, is.Identifier)
		}
	}
	switch {
	case k.Name == "escape":
		v.peek = false
	case k.Shift && (k.Name == "j" || k.Name == "down"):
		step(v.m.StepRow(v.cur, 1))
	case k.Shift && (k.Name == "k" || k.Name == "up"):
		step(v.m.StepRow(v.cur, -1))
	case k.Shift && (k.Name == "h" || k.Name == "left"):
		step(v.nonEmptyCol(-1))
	case k.Shift && (k.Name == "l" || k.Name == "right"):
		step(v.nonEmptyCol(1))
	default:
		if v.panel != nil && v.panel.Key(c, k) {
			return true
		}
		return k.Name != "q" && k.Name != "tab" // let the shell quit / switch views
	}
	return true
}

// nonEmptyCol steps to the nearest column in direction d that has a card in the current lane (or any
// lane), so H/L in the peek always lands on an issue.
func (v *View) nonEmptyCol(d int) Cursor {
	for col := v.cur.Col + d; col >= 0 && col < len(v.m.Cols); col += d {
		if v.m.Cols[col].Folded {
			continue
		}
		if n := len(v.m.Cell(v.cur.Lane, col)); n > 0 {
			return Cursor{v.cur.Lane, col, min(v.cur.Row, n-1)}
		}
		for l := range v.m.Lanes {
			if len(v.m.Cell(l, col)) > 0 {
				return Cursor{l, col, 0}
			}
		}
	}
	return v.cur
}

// --- create ---------------------------------------------------------------------------------------

// newIn opens the create form with the column's (and lane's) values as defaults, as the web column "+".
func (v *View) newIn(c *app.Ctx, col, lane int) {
	if col < 0 || col >= len(v.m.Cols) {
		return
	}
	var d create.Defaults
	fill := func(val domain.TableGroupValue) {
		switch val.Kind {
		case "status":
			d.Status = val.Status
		case "assignee":
			if val.Actor != nil {
				d.AssigneeType, d.AssigneeID = val.Actor.Type, val.Actor.ID
			}
		case "project":
			if val.ProjectID != nil {
				d.ProjectID = *val.ProjectID
			}
		case "parent":
			if val.ParentID != nil {
				d.ParentID = *val.ParentID
			}
		case "property":
			if val.ValueState == "value" {
				d.Properties = map[string]any{val.PropertyID: decodeRaw(val.Value)}
			}
		}
	}
	fill(v.m.Cols[col].Value)
	if lane >= 0 && lane < len(v.m.Lanes) && v.m.Lanes[lane].Key != "all" {
		fill(v.m.Lanes[lane].Value)
	}
	v.form = create.Open(c, d)
	v.form.OnCreated = func(is domain.Issue) {
		v.selID = is.ID
		c.Toast(is.Identifier+" created in "+v.m.Cols[col].Title, "success")
	}
}
