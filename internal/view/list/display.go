package list

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/stencil-hq/tern-sdk/go/tern"
	"github.com/stencil-hq/tern-sdk/go/tern/ui"

	"github.com/theblazehen/tern-multica/internal/app"
	"github.com/theblazehen/tern-multica/internal/domain"
	"github.com/theblazehen/tern-multica/internal/kit"
	"github.com/theblazehen/tern-multica/internal/store/query"
	"github.com/theblazehen/tern-multica/internal/view/list/filter"
)

// Display is the list's display options (K/issues/stores/view-store.ts): the layout (the web's list
// rows or its table), grouping, ordering with direction, sub-issues, hidden statuses for status
// grouping, and the table columns.
type Display struct {
	Mode      string // modeList | modeTable
	Grouping  string
	SortBy    string
	SortDir   string
	SubIssues bool
	Hidden    []string
	Columns   []string
}

// Layouts (the web's view modes this list draws; board and gantt are their own views).
const (
	modeList  = "list"
	modeTable = "table"
)

// defaultColumns are the web table's DEFAULT_TABLE_COLUMNS (the identifier column always leads).
var defaultColumns = []string{"title", "status", "priority", "assignee", "due_date", "labels"}

// systemColumns are TABLE_SYSTEM_COLUMNS minus identifier (always shown).
var systemColumns = []string{"title", "status", "priority", "assignee", "labels", "project", "start_date", "due_date", "created_at", "updated_at", "child_progress", "pull_requests", "creator"}

func defaultDisplay() Display {
	return Display{Mode: modeList, Grouping: "status", SortBy: "updated_at", SortDir: "desc", SubIssues: true, Hidden: []string{"cancelled"}, Columns: slices.Clone(defaultColumns)}
}

// webGrouping reports groupings a saved view can carry (board/list groupings of the web UI).
func webGrouping(g string) bool {
	return g == "status" || g == "assignee" || g == "project" || strings.HasPrefix(g, "property:")
}

// viewDisplay renders the options as a saved view's display blob.
func (d Display) viewDisplay() domain.ViewDisplay {
	mode := d.Mode
	if mode != modeTable {
		mode = modeList
	}
	vd := domain.ViewDisplay{ViewMode: mode, SortBy: d.SortBy, SortDirection: d.SortDir, ShowSubIssues: new(d.SubIssues)}
	if webGrouping(d.Grouping) {
		vd.Grouping = d.Grouping
	}
	if d.Grouping == "none" || webGrouping(d.Grouping) {
		vd.TableGrouping = d.Grouping
	}
	for _, c := range d.Columns {
		vd.TableColumns = append(vd.TableColumns, domain.TableColumn{Key: c})
	}
	return vd
}

// displayFrom reads a saved view's display: a table view's layout and table grouping, else its
// grouping (board and gantt views open as the list).
func displayFrom(vd domain.ViewDisplay) Display {
	vd = vd.WithDefaults()
	d := defaultDisplay()
	d.Grouping = vd.Grouping
	if vd.ViewMode == modeTable {
		d.Mode = modeTable
		if vd.TableGrouping != "" {
			d.Grouping = vd.TableGrouping
		}
	}
	d.SortBy, d.SortDir = vd.SortBy, vd.SortDirection
	if vd.ShowSubIssues != nil {
		d.SubIssues = *vd.ShowSubIssues
	}
	if len(vd.TableColumns) > 0 {
		d.Columns = nil
		for _, c := range vd.TableColumns {
			if c.Key != "identifier" {
				d.Columns = append(d.Columns, c.Key)
			}
		}
	}
	return d
}

// listDisplay is the domain display the store's list spec takes.
func (d Display) listDisplay() domain.ViewDisplay {
	sortBy, dir := d.SortBy, d.SortDir
	if sortBy == "position" && d.Grouping != "status" {
		sortBy, dir = "updated_at", "desc"
	}
	return domain.ViewDisplay{ViewMode: "list", Grouping: d.Grouping, SortBy: sortBy, SortDirection: dir, ShowSubIssues: new(d.SubIssues)}
}

// groupingChoices are the list groupings: the web's plus the companion's priority/label/parent/none.
func groupingChoices(props []domain.PropertyDef) []kit.PickItem {
	items := []kit.PickItem{{ID: "status", Label: "Status"}, {ID: "assignee", Label: "Assignee"}, {ID: "project", Label: "Project"},
		{ID: "priority", Label: "Priority"}, {ID: "label", Label: "Label"}, {ID: "parent", Label: "Parent issue"}, {ID: "none", Label: "No grouping"}}
	for _, p := range props {
		if !p.Archived && (p.Type == domain.PropSelect || p.Type == domain.PropCheckbox) {
			items = append(items, kit.PickItem{ID: "property:" + p.ID, Label: p.Name, Detail: "property"})
		}
	}
	return items
}

// orderingChoices are the order fields (manual only when grouped by status, as on the web).
func orderingChoices(grouping string, props []domain.PropertyDef) []kit.PickItem {
	var items []kit.PickItem
	if grouping == "status" {
		items = append(items, kit.PickItem{ID: "position", Label: "Manual", Detail: "drag order"})
	}
	items = append(items, []kit.PickItem{{ID: "status", Label: "Status"}, {ID: "priority", Label: "Priority"}, {ID: "start_date", Label: "Start date"},
		{ID: "due_date", Label: "Due date"}, {ID: "created_at", Label: "Created"}, {ID: "updated_at", Label: "Updated"}, {ID: "title", Label: "Title"}}...)
	for _, p := range props {
		if !p.Archived {
			items = append(items, kit.PickItem{ID: "property:" + p.ID, Label: p.Name, Detail: "property"})
		}
	}
	return items
}

func columnLabel(key string, qc *query.Context) string {
	switch key {
	case "title":
		return "Title"
	case "status":
		return "Status"
	case "priority":
		return "Priority"
	case "assignee":
		return "Assignee"
	case "labels":
		return "Labels"
	case "project":
		return "Project"
	case "start_date":
		return "Start"
	case "due_date":
		return "Due"
	case "created_at":
		return "Created"
	case "updated_at":
		return "Updated"
	case "pull_requests":
		return "PRs"
	case "child_progress":
		return "Sub-issues"
	case "creator":
		return "Creator"
	}
	if pid, ok := strings.CutPrefix(key, "property:"); ok {
		if def := qc.Properties[pid]; def != nil {
			return def.Name
		}
	}
	return key
}

func orderLabel(field string, qc *query.Context) string {
	if field == "position" {
		return "Manual"
	}
	return columnLabel(field, qc)
}

// tableCols builds the Table layout's columns for a density in the web table's order: the priority
// glyph first when chosen (the theme draws the first column's dot as the priority bars), the
// identifier, the title, then the other picked columns; narrow panes keep fewer (lower priority
// hides first).
func (d Display) tableCols(den app.Density, qc *query.Context) []ui.Column {
	var cols []ui.Column
	if slices.Contains(d.Columns, "priority") {
		cols = append(cols, ui.Column{ID: "priority", Priority: 6})
	}
	cols = append(cols, ui.Column{ID: "id", Head: ui.T("ID"), Priority: 8}, ui.Column{ID: "title", Head: ui.T("Title"), Grow: 1, Priority: 9})
	prio := map[string]float64{"status": 7, "assignee": 5, "due_date": 4, "labels": 3, "updated_at": 4}
	for _, k := range d.Columns {
		if k == "title" || k == "priority" || (den == app.Compact && k != "status") {
			continue
		}
		c := ui.Column{ID: k, Head: ui.T(columnLabel(k, qc)), Priority: prio[k]}
		if c.Priority == 0 {
			c.Priority = 2
		}
		switch k {
		case "created_at", "updated_at", "child_progress", "start_date", "due_date":
			c.Align, c.Mono = ui.AlignEnd, true
		}
		cols = append(cols, c)
	}
	return cols
}

// cellCtx is what issue cells read.
type cellCtx struct {
	qc       *query.Context
	now      time.Time
	progress map[string]domain.ChildProgress
	prs      map[string][]domain.PullRequest
}

// prText is "#99 open, #97 merged" (two at most, then +n).
func prText(prs []domain.PullRequest) string {
	parts := make([]string, 0, 2)
	for i, p := range prs {
		if i == 2 {
			parts = append(parts, fmt.Sprintf("+%d", len(prs)-2))
			break
		}
		parts = append(parts, fmt.Sprintf("#%d %s", p.Number, p.State))
	}
	return strings.Join(parts, ", ")
}

func dateText(t domain.Time, now time.Time) string {
	if t.IsZero() {
		return ""
	}
	if t.Year() == now.Year() {
		return t.Format("Jan 2")
	}
	return t.Format("Jan 2 2006")
}

// issueCells renders an issue's cells for the chosen columns. The title carries the status glyph
// only when no status column shows it.
func issueCells(cols []ui.Column, is *domain.Issue, cc cellCtx) map[string]ui.Cell {
	out := make(map[string]ui.Cell, len(cols))
	status := slices.ContainsFunc(cols, func(c ui.Column) bool { return c.ID == "status" })
	for _, c := range cols {
		out[c.ID] = issueCell(c.ID, is, cc)
	}
	if tc, ok := out["title"].(ui.TextCell); ok && status && tc.Dot != ui.ToneAccent {
		tc.Dot = ""
		out["title"] = tc
	}
	return out
}

func issueCell(key string, is *domain.Issue, cc cellCtx) ui.Cell {
	qc := cc.qc
	switch key {
	case "id":
		return ui.TextCell{Text: ui.Spans(kit.Muted(is.Identifier))}
	case "title":
		dot := kit.StatusDot(is.Category())
		if qc.Running[is.ID] {
			dot = ui.ToneAccent
		}
		spans := []ui.Span{kit.Sp(is.Title, "")}
		if is.IsBlocked() {
			spans = append(spans, kit.Sp("  blocked", "error"))
		}
		if qc.Unread[is.ID] {
			spans = append(spans, kit.Sp("  •", "accent"))
		}
		return ui.TextCell{Text: ui.Spans(spans...), Dot: dot, Title: is.Title}
	case "status":
		return ui.TextCell{Text: ui.T(kit.StatusName(qc, is)), Dot: kit.StatusDot(is.Category())}
	case "priority":
		return ui.TextCell{Text: ui.T(""), Dot: kit.PriorityDot(is.Priority), Title: kit.PriorityName(is.Priority)}
	case "assignee":
		if typ, _ := is.Assignee(); typ == "" {
			return ui.T("")
		}
		return ui.TextCell{Text: ui.T(kit.AssigneeName(qc, is))}
	case "labels":
		var names []string
		if is.Labels != nil {
			for _, l := range *is.Labels {
				names = append(names, l.Name)
			}
		}
		text := strings.Join(names, ", ")
		if len(names) > 2 {
			text = strings.Join(names[:2], ", ") + fmt.Sprintf(" +%d", len(names)-2)
		}
		return ui.TextCell{Text: ui.Spans(kit.Muted(text))}
	case "project":
		if p := qc.Projects[is.Project()]; p != nil {
			return ui.TextCell{Text: ui.Spans(kit.Muted(p.Title))}
		}
		return ui.T("")
	case "start_date":
		return ui.T(dateText(is.StartDate, cc.now))
	case "due_date":
		txt := dateText(is.DueDate, cc.now)
		if !is.DueDate.IsZero() && is.DueDate.Format("2006-01-02") < cc.now.Format("2006-01-02") && is.Category() != domain.CategoryDone && is.Category() != domain.CategoryCancelled {
			return ui.TextCell{Text: ui.Spans(kit.Sp(txt, "error"))}
		}
		return ui.T(txt)
	case "created_at":
		return ui.T(kit.Ago(is.CreatedAt.Time, cc.now))
	case "updated_at":
		return ui.T(kit.Ago(is.UpdatedAt.Time, cc.now))
	case "pull_requests":
		return ui.TextCell{Text: ui.Spans(kit.Muted(prText(cc.prs[is.ID])))}
	case "child_progress":
		if p, ok := cc.progress[is.ID]; ok && p.Total > 0 {
			return ui.T(fmt.Sprintf("%d/%d", p.Done, p.Total))
		}
		return ui.T("")
	case "creator":
		return ui.TextCell{Text: ui.Spans(kit.Muted(qc.ActorName(is.CreatorType, is.CreatorID)))}
	}
	if pid, ok := strings.CutPrefix(key, "property:"); ok {
		return ui.T(propertyText(is, pid, qc))
	}
	return ui.T("")
}

// propertyText renders a custom property value (options by name, actors by name, lists joined).
func propertyText(is *domain.Issue, pid string, qc *query.Context) string {
	raw, ok := is.Properties[pid]
	if !ok {
		return ""
	}
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return string(raw)
	}
	def := qc.Properties[pid]
	one := func(x any) string {
		s, isStr := x.(string)
		if !isStr {
			return fmt.Sprint(x)
		}
		if def != nil {
			for _, o := range def.Config.Options {
				if o.ID == s {
					return o.Name
				}
			}
		}
		if typ, id, ok := strings.Cut(s, ":"); ok {
			if n := qc.ActorName(typ, id); n != "" {
				return n
			}
		}
		return s
	}
	switch x := v.(type) {
	case []any:
		parts := make([]string, 0, len(x))
		for _, e := range x {
			parts = append(parts, one(e))
		}
		return strings.Join(parts, ", ")
	case bool:
		if x {
			return "✓"
		}
		return ""
	}
	return one(v)
}

// ---- display options sheet ----

type displayPanel struct {
	open bool
	cur  int
	pick *kit.Pick
	what string
}

func (p *displayPanel) settings(d Display) []string {
	s := []string{"layout", "grouping", "ordering", "direction", "subissues"}
	if d.Grouping == "status" {
		s = append(s, "hidden")
	}
	if d.Mode == modeTable {
		s = append(s, "columns")
	}
	return append(s, "reset")
}

func (p *displayPanel) hints() []app.Hint {
	if p.pick.Open() {
		if p.pick.Multi {
			return []app.Hint{{Keys: "space", What: "toggle"}, {Keys: "enter", What: "done"}, {Keys: "esc", What: "cancel"}}
		}
		return []app.Hint{{Keys: "enter", What: "pick"}, {Keys: "esc", What: "cancel"}}
	}
	return []app.Hint{{Keys: "j/k", What: "move"}, {Keys: "enter", What: "change"}, {Keys: "esc", What: "done"}}
}

// key edits d; changed reports an edit.
func (p *displayPanel) key(c *app.Ctx, d *Display, k tern.Key) (changed bool) {
	props, _ := c.Store.Properties()
	qc := c.Store.QueryContext()
	if p.pick.Open() {
		ev := p.pick.Key(k)
		if ev != kit.PickChosen {
			return false
		}
		got := p.pick.Chosen()
		p.pick = nil
		switch p.what {
		case "grouping":
			if len(got) == 1 {
				d.Grouping = got[0]
				if d.SortBy == "position" && d.Grouping != "status" {
					d.SortBy, d.SortDir = "updated_at", "desc"
				}
			}
		case "ordering":
			if len(got) == 1 {
				d.SortBy, d.SortDir = got[0], domain.DefaultSortDirection(got[0])
			}
		case "hidden":
			d.Hidden = got
			if d.Hidden == nil {
				d.Hidden = []string{}
			}
		case "columns":
			if len(got) > 0 {
				d.Columns = got
			}
		}
		return true
	}
	set := p.settings(*d)
	switch {
	case k.Name == "escape" || k.Name == "o" || k.Name == "q":
		p.open = false
	case k.Name == "j" || k.Name == "down":
		p.cur = kit.Move(p.cur, len(set), 1)
	case k.Name == "k" || k.Name == "up":
		p.cur = kit.Move(p.cur, len(set), -1)
	case k.Name == "enter" || k.Name == "space" || k.Name == "l" || k.Name == "right":
		return p.activate(c, d, set[kit.Move(p.cur, len(set), 0)], props, qc)
	}
	return false
}

func (p *displayPanel) activate(c *app.Ctx, d *Display, what string, props []domain.PropertyDef, qc *query.Context) bool {
	p.what = what
	switch what {
	case "layout":
		if d.Mode == modeTable {
			d.Mode = modeList
		} else {
			d.Mode = modeTable
		}
		return true
	case "grouping":
		p.pick = kit.OpenPick("Group by", "grouping", groupingChoices(props), false, d.Grouping)
	case "ordering":
		p.pick = kit.OpenPick("Order by", "field", orderingChoices(d.Grouping, props), false, d.SortBy)
	case "direction":
		if d.SortBy == "position" {
			return false
		}
		d.SortDir = map[string]string{"asc": "desc", "desc": "asc"}[d.SortDir]
		return true
	case "subissues":
		d.SubIssues = !d.SubIssues
		return true
	case "hidden":
		var items []kit.PickItem
		for _, k := range qc.StatusOrder() {
			items = append(items, kit.PickItem{ID: k, Label: qc.StatusName(k), Tone: filter.StatusTone(qc, k)})
		}
		p.pick = kit.OpenPick("Hidden statuses", "status", items, true, d.Hidden...)
	case "columns":
		var items []kit.PickItem
		for _, k := range systemColumns {
			items = append(items, kit.PickItem{ID: k, Label: columnLabel(k, qc)})
		}
		for _, pd := range props {
			if !pd.Archived {
				items = append(items, kit.PickItem{ID: "property:" + pd.ID, Label: pd.Name, Detail: "property"})
			}
		}
		p.pick = kit.OpenPick("Columns", "column", items, true, d.Columns...)
	case "reset":
		*d = defaultDisplay()
		return true
	}
	c.Redraw()
	return false
}

func (p *displayPanel) overlay(c *app.Ctx, d *Display, sz app.Size, onChange func()) tern.Element {
	if p.pick.Open() {
		return p.pick.Overlay()
	}
	qc := c.Store.QueryContext()
	props, _ := c.Store.Properties()
	set := p.settings(*d)
	cur := kit.Move(p.cur, len(set), 0)
	value := func(s string) (string, string) {
		switch s {
		case "layout":
			return "Layout", map[bool]string{true: "Table", false: "List"}[d.Mode == modeTable]
		case "grouping":
			for _, it := range groupingChoices(props) {
				if it.ID == d.Grouping {
					return "Group by", it.Label
				}
			}
			return "Group by", d.Grouping
		case "ordering":
			return "Order by", orderLabel(d.SortBy, qc)
		case "direction":
			if d.SortBy == "position" {
				return "Direction", "manual order"
			}
			return "Direction", map[string]string{"asc": "Ascending", "desc": "Descending"}[d.SortDir]
		case "subissues":
			return "Show sub-issues", map[bool]string{true: "On", false: "Off"}[d.SubIssues]
		case "hidden":
			names := make([]string, 0, len(d.Hidden))
			for _, h := range d.Hidden {
				names = append(names, qc.StatusName(h))
			}
			if len(names) == 0 {
				return "Hidden statuses", "none"
			}
			return "Hidden statuses", strings.Join(names, ", ")
		case "columns":
			names := make([]string, 0, len(d.Columns))
			for _, k := range d.Columns {
				names = append(names, columnLabel(k, qc))
			}
			return "Columns", kit.Trunc(strings.Join(names, ", "), 60)
		}
		return "Reset to defaults", ""
	}
	// web display popover (issues-header.tsx: layout toggle, then label / value rows, no dividers)
	kids := make([]tern.Element, 0, len(set)+2)
	for i, s := range set {
		k, val := value(s)
		what := s
		act := func(*tern.Action) {
			p.cur = slices.Index(set, what)
			if p.activate(c, d, what, props, qc) {
				onChange()
			}
			c.Redraw()
		}
		mark := ui.Mark("")
		if i == cur {
			mark = kit.MarkCursor
		}
		var end tern.Element
		switch s {
		case "layout":
			end = ui.Tabs{Common: ui.Common{Key: "lay", OnSelect: func(e *tern.Select) {
				if (e.Item == modeTable) != (d.Mode == modeTable) {
					p.activate(c, d, "layout", props, qc)
					onChange()
				}
				c.Redraw()
			}}, Variant: ui.TabsSegmented, Active: map[bool]string{true: modeTable, false: modeList}[d.Mode == modeTable],
				Items: []ui.Tab{{ID: modeList, Label: ui.T("List")}, {ID: modeTable, Label: ui.T("Table")}}}
			act = nil
		case "reset":
			end = ui.Icon{Common: ui.Common{Key: "i"}, Name: "undo"}
		default:
			end = ui.Row{Common: ui.Common{Key: "v", Role: "list.opt.v"}, Gap: ui.GapXS, Align: ui.AlignCenter, Children: []tern.Element{
				ui.Text{Common: ui.Common{Key: "t"}, Text: val, Lines: 1, Truncate: ui.TruncateEnd},
				ui.Icon{Common: ui.Common{Key: "c"}, Name: ui.IconChevR}}}
		}
		kids = append(kids, ui.Row{Common: ui.Common{Key: s, Role: "list.opt", Mark: mark, OnClick: act}, Justify: ui.JustifyBetween, Align: ui.AlignCenter, Gap: ui.GapMD,
			Children: []tern.Element{ui.Text{Common: ui.Common{Key: "k", Role: "list.opt.k"}, Text: k, Lines: 1}, end}})
	}
	note := "Manual order is available when grouped by status: ctrl-j / ctrl-k move an issue."
	o := ui.Overlay{Common: ui.Common{Key: "display", Role: "list.display"}, Side: ui.SideRight, Variant: ui.OverlayInset, Modal: true, Head: ui.T("Display"), Icon: "sliders",
		Children: []tern.Element{ui.Col{Common: ui.Common{Key: "opts"}, Gap: ui.GapNone, Children: kids},
			ui.Text{Common: ui.Common{Key: "n", Role: kit.RoleCaption}, Text: note}, kit.Legend(p.hints())}}
	switch sz.Density {
	case app.Compact:
		o.Side, o.SizeFrac = ui.SideBottom, 0.7
	case app.Normal:
		o.SizeFrac = 0.5
	default:
		o.SizeFrac = 0.3
	}
	return o
}
