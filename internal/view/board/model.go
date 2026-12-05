package board

import (
	"cmp"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/stencil-hq/tern-sdk/go/tern/ui"

	"github.com/theblazehen/tern-multica/internal/domain"
	"github.com/theblazehen/tern-multica/internal/store"
	"github.com/theblazehen/tern-multica/internal/store/query"
)

// Swimlane groupings, as the web's swimlane layout (view-store.ts swimlaneGrouping).
const (
	SwimNone     = ""
	SwimParent   = "parent"
	SwimProject  = "project"
	SwimAssignee = "assignee"
)

// swimOrder is the `s` cycle.
var swimOrder = []string{SwimNone, SwimParent, SwimProject, SwimAssignee}

func nextSwim(s string) string {
	i := slices.Index(swimOrder, s)
	return swimOrder[(i+1)%len(swimOrder)]
}

// Column is one board column: a group of the board grouping (status, assignee, project, property).
type Column struct {
	Key    string
	Title  string
	Value  domain.TableGroupValue
	Status string // status key for status columns, "" otherwise
	Cat    string // stored category of a status column (unstarted|started|done|closed)
	Count  int    // cards in the column across every lane
	Folded bool   // a hidden status column: drawn as a collapsed chip, skipped by the cursor
}

// Lane is one swimlane row; with swimlanes off there is a single lane with no title.
type Lane struct {
	Key    string
	Title  string
	Value  domain.TableGroupValue // what dropping into the lane sets (parent / project / assignee)
	Ref    *domain.Issue          // the parent issue of a parent lane, when known
	Pinned bool                   // the "No X" lane, always first
	Cells  [][]*domain.Issue      // per column
	Count  int
}

// Model is the computed board.
type Model struct {
	Cols   []Column
	Lanes  []Lane
	Total  int
	Manual bool // sort is manual (position): drops may reorder within a column
}

// Cursor addresses one card (or an empty cell when Row is 0 and the cell is empty).
type Cursor struct{ Lane, Col, Row int }

// Cell returns the cards at a lane/column, nil when out of range.
func (m *Model) Cell(lane, col int) []*domain.Issue {
	if lane < 0 || lane >= len(m.Lanes) || col < 0 || col >= len(m.Lanes[lane].Cells) {
		return nil
	}
	return m.Lanes[lane].Cells[col]
}

// At returns the card under the cursor, nil on an empty cell.
func (m *Model) At(c Cursor) *domain.Issue {
	cell := m.Cell(c.Lane, c.Col)
	if c.Row < 0 || c.Row >= len(cell) {
		return nil
	}
	return cell[c.Row]
}

// Find locates an issue id.
func (m *Model) Find(id string) (Cursor, bool) {
	for l := range m.Lanes {
		for c, cell := range m.Lanes[l].Cells {
			for r, is := range cell {
				if is.ID == id {
					return Cursor{l, c, r}, true
				}
			}
		}
	}
	return Cursor{}, false
}

// Clamp keeps a cursor inside the model, off folded columns when an open one exists.
func (m *Model) Clamp(c Cursor) Cursor {
	if len(m.Lanes) == 0 || len(m.Cols) == 0 {
		return Cursor{}
	}
	c.Lane = clamp(c.Lane, 0, len(m.Lanes)-1)
	c.Col = m.nearestOpen(clamp(c.Col, 0, len(m.Cols)-1))
	c.Row = clamp(c.Row, 0, max(0, len(m.Cell(c.Lane, c.Col))-1))
	return c
}

func clamp(v, lo, hi int) int { return max(lo, min(v, hi)) }

// Fold marks the status columns in hidden as folded: they keep their cards (counts, drops, move mode)
// but draw as collapsed chips and the cursor skips them.
func (m *Model) Fold(hidden []string) {
	for i := range m.Cols {
		m.Cols[i].Folded = m.Cols[i].Status != "" && slices.Contains(hidden, m.Cols[i].Status)
	}
}

// OpenCols are the indices of the columns that are not folded, in order.
func (m *Model) OpenCols() []int {
	out := make([]int, 0, len(m.Cols))
	for i, c := range m.Cols {
		if !c.Folded {
			out = append(out, i)
		}
	}
	return out
}

// nearestOpen is col, or the closest open column to it (left first), or col when every column is folded.
func (m *Model) nearestOpen(col int) int {
	for d := range len(m.Cols) {
		for _, x := range []int{col - d, col + d} {
			if x >= 0 && x < len(m.Cols) && !m.Cols[x].Folded {
				return x
			}
		}
	}
	return col
}

// StepCol moves the cursor to the next open column left/right, keeping the row where possible.
func (m *Model) StepCol(c Cursor, d int) Cursor {
	for x := c.Col + d; x >= 0 && x < len(m.Cols); x += d {
		if !m.Cols[x].Folded {
			c.Col = x
			break
		}
	}
	return m.Clamp(c)
}

// StepRow moves down/up within a cell; past the edge of a cell it continues into the next lane that has
// cards in the same column (swimlanes), else stays.
func (m *Model) StepRow(c Cursor, d int) Cursor {
	n := len(m.Cell(c.Lane, c.Col))
	if r := c.Row + d; r >= 0 && r < n {
		c.Row = r
		return c
	}
	for l := c.Lane + d; l >= 0 && l < len(m.Lanes); l += d {
		if k := len(m.Cell(l, c.Col)); k > 0 {
			c.Lane = l
			if d > 0 {
				c.Row = 0
			} else {
				c.Row = k - 1
			}
			return c
		}
	}
	return c
}

// Edge jumps to the first (d<0) or last (d>0) card of the column across lanes.
func (m *Model) Edge(c Cursor, d int) Cursor {
	if d < 0 {
		for l := range m.Lanes {
			if len(m.Cell(l, c.Col)) > 0 {
				return Cursor{l, c.Col, 0}
			}
		}
		return c
	}
	for l := len(m.Lanes) - 1; l >= 0; l-- {
		if k := len(m.Cell(l, c.Col)); k > 0 {
			return Cursor{l, c.Col, k - 1}
		}
	}
	return c
}

// StatusColumns orders the visible status keys the way the web does (workflow-columns.ts): with a
// workflow (Default outside a project, the project's own on a project surface) and no explicit status
// filter, the workflow's steps narrowed to the visible set; otherwise the catalog-ordered visible list.
func StatusColumns(visible []string, wf *domain.Workflow, statusFilter bool) []string {
	if wf == nil || statusFilter || len(wf.Steps) == 0 {
		return visible
	}
	var out []string
	for _, s := range wf.Steps {
		if slices.Contains(visible, s.StatusKey) {
			out = append(out, s.StatusKey)
		}
	}
	return out
}

// DefaultWorkflow returns the workspace's Default workflow, nil when unknown.
func DefaultWorkflow(wfs []domain.Workflow) *domain.Workflow {
	for i := range wfs {
		if wfs[i].IsDefault {
			return &wfs[i]
		}
	}
	return nil
}

// IssueWorkflow is the workflow an issue moves under: its project's, else Default.
func IssueWorkflow(wfs []domain.Workflow, is *domain.Issue) *domain.Workflow {
	if pid := is.Project(); pid != "" {
		for i := range wfs {
			if slices.Contains(wfs[i].ProjectIDs, pid) {
				return &wfs[i]
			}
		}
	}
	return DefaultWorkflow(wfs)
}

// WorkflowStep returns the step for a status, nil when the workflow does not list it.
func WorkflowStep(wf *domain.Workflow, status string) *domain.WorkflowStep {
	if wf == nil {
		return nil
	}
	for i := range wf.Steps {
		if wf.Steps[i].StatusKey == status {
			return &wf.Steps[i]
		}
	}
	return nil
}

// HandsOff reports whether entering status hands the issue off (queries.ts stepHandsOff; backlog, done
// and cancelled never hand off).
func HandsOff(wf *domain.Workflow, status string) bool {
	switch status {
	case "backlog", "done", "cancelled":
		return false
	}
	st := WorkflowStep(wf, status)
	return st != nil && st.Handler.Type != "" && st.Handler.Type != "none"
}

// AllowsStatus is workflowAllowsStatus: nil (still loading) allows everything.
func AllowsStatus(wf *domain.Workflow, status string) bool {
	return wf == nil || WorkflowStep(wf, status) != nil
}

// Build turns the store's grouped list into columns and lanes. all maps id → issue (for parent lane
// titles of parents outside the result); cols, when non-nil, is the ordered status column list.
func Build(res store.ListResult, all map[string]*domain.Issue, swim string, cols []string, manual bool, c *query.Context) Model {
	m := Model{Total: res.Total, Manual: manual}
	groups := res.Groups
	if cols != nil {
		byKey := map[string]query.Group{}
		for _, g := range groups {
			byKey[g.Value.Status] = g
		}
		groups = groups[:0:0]
		for _, k := range cols {
			g, ok := byKey[k]
			if !ok {
				g = query.Group{Key: "status:" + k, Title: c.StatusName(k), Value: domain.TableGroupValue{Kind: query.GroupStatus, Status: k}}
			}
			groups = append(groups, g)
		}
	}
	for _, g := range groups {
		col := Column{Key: g.Key, Title: g.Title, Value: g.Value, Status: g.Value.Status}
		if col.Status != "" {
			col.Cat = c.Category(&domain.Issue{Status: col.Status})
		}
		m.Cols = append(m.Cols, col)
	}
	if swim == SwimNone {
		lane := Lane{Key: "all", Cells: make([][]*domain.Issue, len(groups))}
		for i, g := range groups {
			lane.Cells[i] = g.Issues
			lane.Count += len(g.Issues)
			m.Cols[i].Count = len(g.Issues)
		}
		m.Lanes = []Lane{lane}
		return m
	}
	// Parent lanes: an issue that heads a lane is not also a card (swimlane-view.tsx).
	headers := map[string]bool{}
	if swim == SwimParent {
		for _, g := range groups {
			for _, is := range g.Issues {
				if p := is.Parent(); p != "" {
					headers[p] = true
				}
			}
		}
	}
	lanes := map[string]*Lane{}
	var order []string
	for ci, g := range groups {
		for _, is := range g.Issues {
			if headers[is.ID] {
				continue
			}
			key, mk := laneOf(is, swim, all, c)
			l, ok := lanes[key]
			if !ok {
				nl := mk()
				nl.Key = key
				nl.Cells = make([][]*domain.Issue, len(groups))
				l = &nl
				lanes[key] = l
				order = append(order, key)
			}
			l.Cells[ci] = append(l.Cells[ci], is)
			l.Count++
			m.Cols[ci].Count++
		}
	}
	// Lanes come from the cards shown (as the web): a parent gets a lane only while a child is visible.
	out := make([]Lane, 0, len(order))
	for _, k := range order {
		out = append(out, *lanes[k])
	}
	slices.SortStableFunc(out, func(a, b Lane) int {
		if a.Pinned != b.Pinned {
			if a.Pinned {
				return -1
			}
			return 1
		}
		if swim == SwimParent && a.Ref != nil && b.Ref != nil {
			return cmp.Compare(a.Ref.Number, b.Ref.Number)
		}
		return cmp.Compare(strings.ToLower(a.Title), strings.ToLower(b.Title))
	})
	if len(out) == 0 {
		out = []Lane{{Key: "all", Cells: make([][]*domain.Issue, len(groups))}}
	}
	m.Lanes = out
	return m
}

// laneOf returns the lane key of an issue and a constructor for the lane.
func laneOf(is *domain.Issue, swim string, all map[string]*domain.Issue, c *query.Context) (string, func() Lane) {
	switch swim {
	case SwimParent:
		pid := is.Parent()
		if pid == "" {
			return "parent:none", func() Lane {
				return Lane{Title: "No parent", Pinned: true, Value: domain.TableGroupValue{Kind: query.GroupParent}}
			}
		}
		return "parent:" + pid, func() Lane {
			l := Lane{Title: pid, Value: domain.TableGroupValue{Kind: query.GroupParent, ParentID: new(pid)}}
			if p := all[pid]; p != nil {
				l.Title, l.Ref = p.Identifier+"  "+p.Title, p
			}
			return l
		}
	case SwimProject:
		pid := is.Project()
		if pid == "" {
			return "project:none", func() Lane {
				return Lane{Title: "No project", Pinned: true, Value: domain.TableGroupValue{Kind: query.GroupProject}}
			}
		}
		return "project:" + pid, func() Lane {
			title := pid
			if p := c.Projects[pid]; p != nil {
				title = p.Title
			}
			return Lane{Title: title, Value: domain.TableGroupValue{Kind: query.GroupProject, ProjectID: new(pid)}}
		}
	default: // assignee
		typ, id := is.Assignee()
		if typ == "" {
			return "assignee:unassigned", func() Lane {
				return Lane{Title: "No assignee", Pinned: true, Value: domain.TableGroupValue{Kind: query.GroupAssignee}}
			}
		}
		return "assignee:" + typ + ":" + id, func() Lane {
			name := c.ActorName(typ, id)
			if name == "" {
				name = id
			}
			return Lane{Title: name, Value: domain.TableGroupValue{Kind: query.GroupAssignee, Actor: &domain.ActorRef{Type: typ, ID: id}}}
		}
	}
}

// Anchors computes the move endpoint's before_id/after_id for dropping moving into target (the target
// cell's cards in display order, moving excluded). Manual order inserts at slot (getMoveAnchors on the
// dropped order). Otherwise the card keeps its position and lands where that position sorts
// (insertIdByPosition); the neighbours are taken from the position-ordered cell so the server's
// before < after check always holds.
func Anchors(target []*domain.Issue, moving *domain.Issue, slot int, manual bool) (before, after *string) {
	ids := make([]*domain.Issue, 0, len(target)+1)
	for _, is := range target {
		if is.ID != moving.ID {
			ids = append(ids, is)
		}
	}
	if manual {
		slot = clamp(slot, 0, len(ids))
	} else {
		slices.SortStableFunc(ids, func(a, b *domain.Issue) int { return cmp.Compare(a.Position, b.Position) })
		slot = len(ids)
		for i, is := range ids {
			if is.Position > moving.Position {
				slot = i
				break
			}
		}
	}
	if slot > 0 {
		before = new(ids[slot-1].ID)
	}
	if slot < len(ids) {
		after = new(ids[slot].ID)
	}
	return before, after
}

// NewPosition mirrors the server's issueMovePosition for the PUT fallback ("don't start"): midway between
// the anchors, one past a lone before, one short of a lone after, unchanged without anchors.
func NewPosition(current float64, before, after *domain.Issue) float64 {
	switch {
	case before != nil && after != nil:
		return before.Position + (after.Position-before.Position)/2
	case before != nil:
		return before.Position + 1
	case after != nil:
		return after.Position - 1
	}
	return current
}

// Target is what a drop changes, derived from the destination column and lane.
type Target struct {
	Status        *string
	AssigneeSet   bool
	AssigneeType  string // "" with AssigneeSet clears the assignee
	AssigneeID    string
	ProjectSet    bool
	ProjectID     string // "" clears
	ParentSet     bool
	ParentID      string // "" clears
	PropertyID    string // property columns: set after the move
	PropertyValue any    // nil clears
	PropertyBad   bool   // dropping on an "unavailable" property column is refused
}

// Changes reports whether the target changes anything about is.
func (t Target) Changes(is *domain.Issue) bool {
	typ, id := is.Assignee()
	switch {
	case t.Status != nil && *t.Status != is.Status:
	case t.AssigneeSet && (t.AssigneeType != typ || t.AssigneeID != id):
	case t.ProjectSet && t.ProjectID != is.Project():
	case t.ParentSet && t.ParentID != is.Parent():
	case t.PropertyID != "":
	default:
		return false
	}
	return true
}

// TargetFor derives the updates for dropping is into col/lane (drag-utils.ts getMoveUpdates; a lane adds
// its own dimension). Same-key fields are left out so a reorder never writes a status.
func TargetFor(col Column, lane Lane, is *domain.Issue) Target {
	var t Target
	applyValue(&t, col.Value, is)
	if lane.Key != "all" {
		applyValue(&t, lane.Value, is)
	}
	return t
}

func applyValue(t *Target, v domain.TableGroupValue, is *domain.Issue) {
	switch v.Kind {
	case query.GroupStatus:
		if v.Status != is.Status {
			t.Status = new(v.Status)
		}
	case query.GroupAssignee:
		typ, id := "", ""
		if v.Actor != nil {
			typ, id = v.Actor.Type, v.Actor.ID
		}
		if ct, cid := is.Assignee(); ct != typ || cid != id {
			t.AssigneeSet, t.AssigneeType, t.AssigneeID = true, typ, id
		}
	case query.GroupProject:
		pid := ""
		if v.ProjectID != nil {
			pid = *v.ProjectID
		}
		if pid != is.Project() {
			t.ProjectSet, t.ProjectID = true, pid
		}
	case query.GroupParent:
		pid := ""
		if v.ParentID != nil {
			pid = *v.ParentID
		}
		if pid != is.Parent() {
			t.ParentSet, t.ParentID = true, pid
		}
	case query.GroupProperty:
		t.PropertyID = v.PropertyID
		switch v.ValueState {
		case "value":
			t.PropertyValue = decodeRaw(v.Value)
		case "unset":
			t.PropertyValue = nil
		default:
			t.PropertyBad = true
		}
	}
}

func decodeRaw(raw []byte) any {
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return string(raw)
	}
	return v
}

// RunIntent is the web's runConfirmIntent (run-confirm-gate.ts) for a board drop: "assign" when the drop
// gives the issue an agent/squad outside backlog, "promote" when an agent/squad-owned issue leaves backlog
// for a status that is not done/closed. Unknown categories confirm. The target status (not the current
// one) decides "parked" for an assignment, since the move applies both at once.
func RunIntent(is *domain.Issue, t Target, c *query.Context) string {
	status := is.Status
	if t.Status != nil {
		status = *t.Status
	}
	if t.AssigneeSet && (t.AssigneeType == domain.ActorAgent || t.AssigneeType == domain.ActorSquad) && t.AssigneeID != "" && status != "backlog" {
		return "assign"
	}
	owner, _ := is.Assignee()
	if t.AssigneeSet {
		owner = t.AssigneeType
	}
	if t.Status != nil && *t.Status != is.Status && (is.Status == "backlog" || c.Category(is) == "") &&
		(owner == domain.ActorAgent || owner == domain.ActorSquad) && *t.Status != "backlog" {
		switch c.Category(&domain.Issue{Status: *t.Status}) {
		case "done", "closed":
		default:
			return "promote"
		}
	}
	return ""
}

// AgeTone colours time-in-column: only started work (in progress, review, blocked) turns amber past 3
// days and red past 7; queues and finished work age by design and stay muted.
func AgeTone(cat string, d time.Duration) ui.Tone {
	if cat != "started" {
		return ui.ToneMuted
	}
	switch {
	case d >= 7*24*time.Hour:
		return ui.ToneError
	case d >= 3*24*time.Hour:
		return ui.ToneWarning
	}
	return ui.ToneMuted
}

// ColumnAge is how long is has sat in its current status from its timeline (oldest first): the newest
// status_changed entry landing on the current status, else (no status change ever) its creation. exact
// is false when the timeline does not explain the current status (then last activity is used).
func ColumnAge(is *domain.Issue, tl []domain.TimelineEntry, loaded bool) (since time.Time, exact bool) {
	if loaded {
		changed := false
		for i := len(tl) - 1; i >= 0; i-- {
			e := tl[i]
			if e.Action == nil || *e.Action != "status_changed" {
				continue
			}
			changed = true
			if to := detailTo(e.Details); to == is.Status {
				return e.CreatedAt.Time, true
			}
			break
		}
		if !changed {
			return is.CreatedAt.Time, true
		}
	}
	t := is.LastActivityAt.Time
	if t.IsZero() || is.UpdatedAt.After(t) {
		t = is.UpdatedAt.Time
	}
	return t, false
}

func detailTo(raw []byte) string {
	var d struct {
		To string `json:"to"`
	}
	_ = json.Unmarshal(raw, &d)
	return d.To
}
