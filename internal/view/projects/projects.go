package projects

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/stencil-hq/tern-sdk/go/tern"
	"github.com/stencil-hq/tern-sdk/go/tern/el"
	"github.com/stencil-hq/tern-sdk/go/tern/ui"

	"github.com/theblazehen/tern-multica/internal/api"
	"github.com/theblazehen/tern-multica/internal/app"
	"github.com/theblazehen/tern-multica/internal/domain"
	"github.com/theblazehen/tern-multica/internal/kit"
	"github.com/theblazehen/tern-multica/internal/store/query"
)

func init() { app.RegisterView("projects", func() app.View { return New() }) }

// Detail tabs.
const (
	tabOverview = "overview"
	tabIssues   = "issues"
	tabActivity = "activity"
)

var tabs = []string{tabOverview, tabIssues, tabActivity}

// View is the projects page.
type View struct {
	scope     Scope
	search    kit.Line
	searching bool
	filters   Filters
	sortField string
	desc      bool
	cursor    string // selected project id (list)

	detail    string // open project id, "" = the list
	tab       string
	issueCur  string // selected issue identifier in the Issues tab
	panel     app.IssuePanel
	panelOpen bool
	folded    map[string]bool // status groups folded in the Issues tab

	pick    *kit.Pick
	pickFor string // filter | sort | status | priority | lead
	line    *kit.Line
	lineFor string // new | rename
	confirm string // archive | restore (acts on target)
	target  string // project id the pick/line/confirm acts on
}

// New returns the projects view on the all scope sorted by last activity, as the web opens it.
func New() *View {
	return &View{scope: ScopeAll, sortField: "last_activity", desc: true, tab: tabOverview}
}

func (*View) ID() string    { return "projects" }
func (*View) Title() string { return "Projects" }

// Badge counts active projects.
func (v *View) Badge(c *app.Ctx) string {
	ps, st := c.Store.AllProjects()
	if !st.Loaded {
		return ""
	}
	if n := ScopeCounts(ps)[ScopeActive]; n > 0 {
		return fmt.Sprint(n)
	}
	return ""
}

func (v *View) Capturing() bool {
	return v.searching || v.pick.Open() || v.line != nil || v.confirm != "" || (v.panelOpen && v.panel != nil && v.panel.Capturing())
}

// Open shows a project's detail: ident is a project id, "project:<id>" or a project title.
func (v *View) Open(c *app.Ctx, ident string) bool {
	ident = strings.TrimPrefix(ident, "project:")
	ps, _ := c.Store.AllProjects()
	for i := range ps {
		if ps[i].ID == ident || strings.EqualFold(ps[i].Title, ident) {
			v.openDetail(ps[i].ID)
			return true
		}
	}
	return false
}

func (v *View) openDetail(id string) {
	v.detail, v.cursor, v.tab, v.issueCur, v.panelOpen, v.folded = id, id, tabOverview, "", false, nil
}

func (v *View) project(c *app.Ctx, id string) *domain.Project {
	ps, _ := c.Store.AllProjects()
	for i := range ps {
		if ps[i].ID == id {
			return &ps[i]
		}
	}
	return nil
}

func (v *View) visible(c *app.Ctx) ([]*domain.Project, []domain.Project) {
	ps, _ := c.Store.AllProjects()
	return Visible(ps, v.scope, v.search.String(), v.filters, v.sortField, v.desc), ps
}

func (v *View) selected(xs []*domain.Project) *domain.Project {
	if len(xs) == 0 {
		return nil
	}
	for _, p := range xs {
		if p.ID == v.cursor {
			return p
		}
	}
	v.cursor = xs[0].ID
	return xs[0]
}

// ---- render: list ----

func (v *View) Render(c *app.Ctx, sz app.Size) []tern.Element {
	ps, st := c.Store.AllProjects()
	switch {
	case !st.Loaded && st.Err != nil:
		return []tern.Element{v.head(c, nil, 0, sz), kit.Failed("projects", st.Err)}
	case !st.Loaded:
		return []tern.Element{v.head(c, nil, 0, sz), kit.Loading("projects")}
	}
	if v.detail != "" {
		if p := v.project(c, v.detail); p != nil {
			return v.renderDetail(c, sz, p)
		}
		v.detail = ""
	}
	q := c.Store.QueryContext()
	xs := Visible(ps, v.scope, v.search.String(), v.filters, v.sortField, v.desc)
	sel := v.selected(xs)
	out := []tern.Element{v.head(c, ps, len(xs), sz)}
	if len(ps) == 0 {
		return append(out, ui.Empty{CommonWithoutTitle: ui.CommonWithoutTitle{Key: "none"}, Variant: ui.EmptyCenter, Icon: new(ui.IconName("folder")),
			Title: ui.T("No projects yet"), Text: ui.T("Projects group issues toward a goal. n creates one.")})
	}
	beside := sideBeside(sz) && sel != nil
	width := listWidth(sz, beside)
	t := tierFor(sz.Density, width)
	cols := listColumns(t, width, v.scope == ScopeArchived)
	// Lines left for rows: the shell's chrome, the head and the column header, and at Normal the card under
	// the list.
	lines := sz.Rows - 14
	if sz.Density == app.Normal && sel != nil {
		lines -= 14
	}
	list := v.list(c, q, xs, sel, sz, cols, t, rowBudget(lines, 6))
	switch {
	case beside:
		out = append(out, ui.Row{Common: ui.Common{Key: "md"}, Gap: ui.GapLG, Align: ui.AlignStart, Children: []tern.Element{
			ui.Col{Common: ui.Common{Key: "list", Grow: 1, Basis: ui.BasisFrac(0)}, Children: []tern.Element{list}},
			v.side(c, q, sel, sz),
		}})
	case sz.Density != app.Compact && sel != nil:
		out = append(out, list, v.card(c, q, sel))
	default:
		out = append(out, list)
	}
	return out
}

// head is the web's 48 px page header: "Projects" and the count, the scope tabs, quiet icon buttons (search,
// filter, sort) and the one primary action, New project. Compact puts the scope tabs on their own line.
func (v *View) head(c *app.Ctx, ps []domain.Project, shown int, sz app.Size) tern.Element {
	compact := sz.Density == app.Compact
	counts := ScopeCounts(ps)
	items := make([]ui.Tab, len(Scopes))
	for i, s := range Scopes {
		items[i] = ui.Tab{ID: string(s), Label: ui.Spans(kit.Sp(s.Label()+" ", ""), kit.Muted(fmt.Sprint(counts[s])))}
	}
	scopes := ui.Tabs{Common: ui.Common{Key: "scope", OnSelect: func(ev *tern.Select) { v.scope = Scope(ev.Item); c.Redraw() }}, Items: items, Active: string(v.scope), Variant: ui.TabsSegmented}

	meta := ""
	if ps != nil {
		meta = fmt.Sprint(shown)
		if total := counts[v.scope]; shown != total {
			meta = fmt.Sprintf("%d of %d", shown, total)
		}
	}
	left := []tern.Element{ui.Text{Common: ui.Common{Key: "t", Role: kit.RoleHead + ".title"}, Text: "Projects", Lines: 1}}
	if meta != "" {
		left = append(left, ui.Text{Common: ui.Common{Key: "n", Role: kit.RoleCaption}, Text: meta, Lines: 1})
	}
	if !compact {
		left = append(left, ui.Row{Common: ui.Common{Key: "sp", Min: &ui.Bounds{W: ui.Ch(0.5)}}}, scopes)
	}

	arrow := "↑"
	if v.desc {
		arrow = "↓"
	}
	var tools []tern.Element
	if v.searching || !v.search.Empty() {
		w := ui.Ch(28)
		if compact {
			w = ui.Ch(19)
		}
		tools = append(tools, ui.Row{Common: ui.Common{Key: "q", Role: roleSearch, Min: &ui.Bounds{W: w}, Max: &ui.Bounds{W: w}}, Children: []tern.Element{v.search.Node("q", "Search titles")}})
	} else {
		tools = append(tools, ui.Button{Common: ui.Common{Key: "s", Title: "Search titles (/)", OnClick: func(*tern.Action) { v.searching = true; c.Redraw() }}, Icon: "search", Variant: ui.ButtonQuiet, Size: ui.SizeSM})
	}
	filter := ui.Button{Common: ui.Common{Key: "f", Title: "Filter (f)", OnClick: func(*tern.Action) { v.openFilter(c); c.Redraw() }}, Icon: "funnel", Variant: ui.ButtonQuiet, Size: ui.SizeSM, On: v.filters.Count() > 0}
	if n := v.filters.Count(); n > 0 {
		filter.Text = fmt.Sprint(n)
	}
	sortBtn := ui.Button{Common: ui.Common{Key: "o", Title: "Sort: " + SortLabel(v.sortField) + " " + arrow + " (o, ⇧O reverses)", OnClick: func(*tern.Action) { v.openSort(); c.Redraw() }}, Icon: "sort-x", Variant: ui.ButtonQuiet, Size: ui.SizeSM}
	if sz.Density == app.Wide {
		sortBtn.Text = SortLabel(v.sortField) + " " + arrow
	}
	tools = append(tools, filter, sortBtn)
	newBtn := ui.Button{Common: ui.Common{Key: "n", Title: "New project (n)", OnClick: func(*tern.Action) { v.startLine("new", "", ""); c.Redraw() }}, Icon: "plus", Variant: ui.ButtonPrimary, Size: ui.SizeSM}
	if !compact {
		newBtn.Text = "New project"
	}
	tools = append(tools, newBtn)

	row := ui.Row{Common: ui.Common{Key: "head", Role: kit.RoleHead}, Justify: ui.JustifyBetween, Align: ui.AlignCenter, Gap: ui.GapSM, Children: []tern.Element{
		ui.Row{Common: ui.Common{Key: "l", Grow: 1, Basis: ui.BasisFrac(0)}, Gap: ui.GapSM, Align: ui.AlignCenter, Children: left},
		ui.Row{Common: ui.Common{Key: "end"}, Gap: ui.GapXS, Align: ui.AlignCenter, Children: tools},
	}}
	if !compact {
		return row
	}
	return ui.Col{Common: ui.Common{Key: "heads"}, Gap: ui.GapXS, Children: []tern.Element{row, scopes}}
}

func leadName(q *query.Context, p *domain.Project) string {
	if LeadKey(p) == "" {
		return ""
	}
	return q.ActorName(*p.LeadType, *p.LeadID)
}

func dateText(t domain.Time) string {
	if t.IsZero() {
		return "—"
	}
	return t.Format("Jan 2")
}

// longDate is a property date: "Dec 8, 2026"; "" when unset.
func longDate(t domain.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format("Jan 2, 2006")
}

// agoShort is the web's compact relative time for list cells: "now", "12m", "3h", "6d", "5w", then the date
// ("Mar 4", with the year when it is not this year). "" for a zero time.
func agoShort(t, now time.Time) string {
	if t.IsZero() {
		return ""
	}
	d := now.Sub(t)
	switch {
	case d < time.Minute:
		return "now"
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d/time.Minute))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh", int(d/time.Hour))
	case d < 7*24*time.Hour:
		return fmt.Sprintf("%dd", int(d/(24*time.Hour)))
	case d < 5*7*24*time.Hour:
		return fmt.Sprintf("%dw", int(d/(7*24*time.Hour)))
	case t.Year() == now.Year():
		return t.Format("Jan 2")
	}
	return t.Format("Jan 2 2006")
}

// list is the collection grid: a quiet header (Normal/Wide; a click sorts) over the windowed rows.
func (v *View) list(c *app.Ctx, q *query.Context, xs []*domain.Project, sel *domain.Project, sz app.Size, cols []column, t tier, budget int) tern.Element {
	now := c.Store.Now()
	var kids []tern.Element
	if t != tierCompact {
		kids = append(kids, v.colHead(c, cols))
	}
	if len(xs) == 0 {
		title, text := "No projects match", "Nothing in this scope matches the search and filters."
		var act tern.Element
		switch {
		case v.scope == ScopeArchived && v.filters.Count() == 0 && v.search.Empty():
			title, text = "No archived projects", "Archived projects leave the list; ⇧A on a project archives it."
		case v.filters.Count() > 0 || !v.search.Empty():
			act = ui.Button{Common: ui.Common{Key: "clear", OnClick: func(*tern.Action) { v.filters = Filters{}; v.search.Clear(); v.searching = false; c.Redraw() }}, Text: "Clear search and filters", Variant: ui.ButtonDefault, Size: ui.SizeSM}
		default:
			text = "No project is " + strings.ToLower(v.scope.Label()) + " right now."
		}
		empty := ui.Empty{CommonWithoutTitle: ui.CommonWithoutTitle{Key: "empty"}, Variant: ui.EmptyCenter, Icon: new(ui.IconName("folder")), Title: ui.T(title), Text: ui.T(text)}
		if act != nil {
			empty.Children = []tern.Element{act}
		}
		return ui.Col{Common: ui.Common{Key: "plist", Role: roleList}, Gap: ui.GapNone, Children: append(kids, empty)}
	}
	idx := slices.IndexFunc(xs, func(p *domain.Project) bool { return sel != nil && p.ID == sel.ID })
	lo, hi := kit.Page(max(idx, 0), len(xs), budget)
	for _, p := range xs[lo:hi] {
		kids = append(kids, v.row(c, q, p, cols, t, sel != nil && p.ID == sel.ID, now))
	}
	if lo > 0 || hi < len(xs) {
		kids = append(kids, ui.Row{Common: ui.Common{Key: "win"}, Justify: ui.JustifyEnd, Children: []tern.Element{
			ui.Text{Common: ui.Common{Key: "t", Role: kit.RoleCaption}, Text: fmt.Sprintf("%d–%d of %d · j/k scrolls", lo+1, hi, len(xs)), Lines: 1}}})
	}
	return ui.Col{Common: ui.Common{Key: "plist", Role: roleList}, Gap: ui.GapNone, Children: kids}
}

// colHead is the header row: caption-muted labels aligned with the cells; a click sorts by that column
// (again: reverses), and the active sort shows its arrow.
func (v *View) colHead(c *app.Ctx, cols []column) tern.Element {
	cell := func(key, label, field string, w float64, end bool) tern.Element {
		on := field != "" && field == v.sortField
		if on {
			if v.desc {
				label += " ↓"
			} else {
				label += " ↑"
			}
		}
		r := ui.Row{Common: ui.Common{Key: key, Role: roleHC}, Align: ui.AlignCenter, Children: []tern.Element{ui.Text{Common: ui.Common{Key: "t"}, Text: label, Lines: 1}}}
		if w > 0 {
			r.Min, r.Max = &ui.Bounds{W: ui.Ch(w)}, &ui.Bounds{W: ui.Ch(w)}
		} else {
			r.Grow, r.Basis = 1, ui.BasisFrac(0)
		}
		if end {
			r.Justify = ui.JustifyEnd
		}
		if on {
			r.Mark = "on"
		}
		if field != "" {
			r.Title = "Sort by " + strings.ToLower(SortLabel(field))
			r.OnClick = func(*tern.Action) { v.sortBy(field); c.Redraw() }
		}
		return r
	}
	kids := []tern.Element{el.Span{Class: "pj-ico"}, cell("name", "Name", "name", 0, false)}
	for _, col := range cols {
		kids = append(kids, cell(col.ID, col.Head, col.Sort, col.W, col.End))
	}
	return ui.Row{Common: ui.Common{Key: "cols", Role: roleCols}, Gap: ui.GapMD, Align: ui.AlignCenter, Children: kids}
}

// sortBy is a header click: a new field sorts in its default direction, the active one reverses.
func (v *View) sortBy(field string) {
	if field == v.sortField {
		v.desc = !v.desc
		return
	}
	v.sortField, v.desc = field, DefaultDesc(field)
}

// row is one project: glyph, title (grows, truncates), then the tier's cells. A click selects; a click on
// the selected row (or a double click) opens it.
func (v *View) row(c *app.Ctx, q *query.Context, p *domain.Project, cols []column, t tier, selected bool, now time.Time) tern.Element {
	name := ui.Text{Common: ui.Common{Key: "t", Role: roleName, Grow: 1, Basis: ui.BasisFrac(0), Title: p.Title}, Text: p.Title, Lines: 1, Truncate: ui.TruncateEnd}
	if Archived(p) {
		name.Role, name.Text, name.Spans = "", "", []ui.Span{kit.Muted(p.Title)}
	}
	kids := []tern.Element{projectGlyph(p, false), name}
	for _, col := range cols {
		kids = append(kids, v.cell(q, p, col, t, now))
	}
	id := p.ID
	mark := ui.Mark("")
	if selected {
		mark = kit.MarkSel
	}
	return ui.Row{Common: ui.Common{Key: p.ID, Role: kit.RoleRow, Mark: mark,
		OnClick: func(*tern.Action) {
			if v.cursor == id {
				v.openDetail(id)
			} else {
				v.cursor = id
			}
			c.Redraw()
		},
		OnDblClick: func(*tern.Action) { v.openDetail(id); c.Redraw() }},
		Gap: ui.GapMD, Align: ui.AlignCenter, Children: kids}
}

// cell is one fixed-width cell of a row.
func (v *View) cell(q *query.Context, p *domain.Project, col column, t tier, now time.Time) tern.Element {
	caption := func(key, text, title string) tern.Element {
		return ui.Text{Common: ui.Common{Key: key, Role: kit.RoleCaption, Title: title}, Text: text, Lines: 1}
	}
	faint := func() tern.Element {
		return ui.Text{Common: ui.Common{Key: "none", Role: kit.RoleCaption}, Spans: []ui.Span{kit.Sp("—", "dim")}, Lines: 1}
	}
	var kids []tern.Element
	switch col.ID {
	case colStatus:
		kids = []tern.Element{statusChip(p.Status)}
	case colPriority:
		kids = []tern.Element{kit.PriorityIcon(p.Priority, ui.SizeSM)}
		if t == tierWide {
			kids = append(kids, ui.Text{Common: ui.Common{Key: "p", Role: kit.RoleCaption}, Text: kit.PriorityName(p.Priority), Lines: 1})
		}
	case colProgress:
		pr := Progress(p)
		if pr.Scope <= 0 {
			kids = []tern.Element{faint()}
			break
		}
		size := ""
		if t == tierCompact {
			size = "s"
		}
		kids = []tern.Element{progressBar(pr, size), caption("pct", pctText(pr), progressTitle(pr))}
		if t == tierWide {
			kids = append(kids, ui.Text{Common: ui.Common{Key: "n", Role: kit.RoleCaption}, Spans: []ui.Span{kit.Sp(doneText(pr), "dim")}, Lines: 1})
		}
	case colLead:
		if LeadKey(p) == "" {
			break
		}
		kids = []tern.Element{kit.ActorAvatar(q, *p.LeadType, *p.LeadID, ui.SizeSM)}
		if t == tierWide {
			kids = append(kids, ui.Text{Common: ui.Common{Key: "n"}, Text: leadName(q, p), Lines: 1, Truncate: ui.TruncateEnd})
		}
	case colStart:
		if p.StartDate.IsZero() {
			kids = []tern.Element{faint()}
		} else {
			kids = []tern.Element{caption("d", dateText(p.StartDate), "Starts "+longDate(p.StartDate))}
		}
	case colDue:
		switch {
		case p.DueDate.IsZero():
			kids = []tern.Element{faint()}
		case closed(p.Status):
			kids = []tern.Element{caption("d", dateText(p.DueDate), "Due "+longDate(p.DueDate))}
		default:
			kids = []tern.Element{kit.DueText(p.DueDate.Time, now)}
		}
	case colActivity:
		at := LastActivity(p)
		kids = []tern.Element{caption("a", agoShort(at, now), "Last activity "+at.Local().Format("Mon Jan 2 2006, 15:04"))}
	case colIssues:
		kids = []tern.Element{caption("i", fmt.Sprint(p.IssueCount), fmt.Sprintf("%d issues, %d done", p.IssueCount, p.DoneCount))}
	case colArchived:
		kids = []tern.Element{caption("x", agoShort(p.ArchivedAt.Time, now), "Archived "+longDate(p.ArchivedAt))}
	}
	if len(kids) == 0 { // Tern drops an empty row's width bounds: keep the cell with an invisible child
		kids = []tern.Element{el.Span{Class: "pj-void"}}
	}
	var j ui.Justify
	if col.End {
		j = ui.JustifyEnd
	}
	w := &ui.Bounds{W: ui.Ch(col.W)}
	return ui.Row{Common: ui.Common{Key: col.ID, Role: roleCell, Min: w, Max: w}, Gap: ui.GapXS, Align: ui.AlignCenter, Justify: j, Children: kids}
}

func orDash(s string) string {
	if s == "" {
		return "—"
	}
	return s
}

// card is the selected project under the list (Normal): its head with the one primary action (Open), the
// progress bar, the properties in two columns, and the description's first lines.
func (v *View) card(c *app.Ctx, q *query.Context, p *domain.Project) tern.Element {
	rows := v.propRows(c, q, p, false)
	half := (len(rows) + 1) / 2
	kids := []tern.Element{v.sideHead(c, p), v.progressLine(p),
		ui.Row{Common: ui.Common{Key: "props"}, Gap: ui.GapLG, Align: ui.AlignStart, Children: []tern.Element{
			ui.Col{Common: ui.Common{Key: "a", Grow: 1, Basis: ui.BasisFrac(0)}, Gap: ui.GapNone, Children: rows[:half]},
			ui.Col{Common: ui.Common{Key: "b", Grow: 1, Basis: ui.BasisFrac(0)}, Gap: ui.GapNone, Children: rows[half:]},
		}},
	}
	if d := strings.TrimSpace(deref(p.Description)); d != "" {
		kids = append(kids, ui.Text{Common: ui.Common{Key: "desc"}, Spans: []ui.Span{kit.Muted(gist(d))}, Lines: 2, Wrap: ui.WrapWord, Truncate: ui.TruncateEnd})
	}
	return ui.Col{Common: ui.Common{Key: "card", Role: roleCard}, Gap: ui.GapMD, Children: kids}
}

// side is the selected project beside the list (Wide): the web's properties panel.
func (v *View) side(c *app.Ctx, q *query.Context, p *domain.Project, sz app.Size) tern.Element {
	kids := []tern.Element{v.sideHead(c, p), v.progressLine(p), kit.Section("props", "Properties", "", nil, v.propRows(c, q, p, false)...)}
	if d := strings.TrimSpace(deref(p.Description)); d != "" {
		kids = append(kids, kit.Section("desc", "Description", "", nil,
			ui.Text{Common: ui.Common{Key: "d"}, Spans: []ui.Span{kit.Muted(gist(d))}, Lines: 6, Wrap: ui.WrapWord, Truncate: ui.TruncateEnd}))
	}
	w := &ui.Bounds{W: ui.Ch(sideW)}
	return ui.Col{Common: ui.Common{Key: "side", Role: roleSide, Min: w, Max: w}, Gap: ui.GapMD, Children: kids}
}

// sideHead is the selected project's title with Open (the one primary action).
func (v *View) sideHead(c *app.Ctx, p *domain.Project) tern.Element {
	id := p.ID
	open := ui.Button{Common: ui.Common{Key: "open", Title: "Open the project (enter)", OnClick: func(*tern.Action) { v.openDetail(id); c.Redraw() }}, Text: "Open", Variant: ui.ButtonPrimary, Size: ui.SizeSM}
	return ui.Row{Common: ui.Common{Key: "sh"}, Gap: ui.GapSM, Align: ui.AlignCenter, Children: []tern.Element{
		projectGlyph(p, false),
		ui.Text{Common: ui.Common{Key: "t", Role: kit.RoleHeading, Grow: 1, Basis: ui.BasisFrac(0), Title: p.Title}, Text: p.Title, Lines: 1, Truncate: ui.TruncateEnd},
		open,
	}}
}

// progressLine is the full-width progress bar with "42% · 5 of 12 done".
func (v *View) progressLine(p *domain.Project) tern.Element {
	pr := Progress(p)
	text := "No issues yet"
	if pr.Scope > 0 {
		text = fmt.Sprintf("%s · %d of %d done", pctText(pr), pr.Completed, pr.Scope)
	}
	return ui.Row{Common: ui.Common{Key: "prog"}, Gap: ui.GapSM, Align: ui.AlignCenter, Children: []tern.Element{
		progressBar(pr, "l"),
		ui.Text{Common: ui.Common{Key: "t", Role: kit.RoleCaption}, Text: text, Lines: 1},
	}}
}

// gist is a description flattened to one paragraph of plain words (markdown marks, links and table pipes
// dropped) for the card's three-line preview.
func gist(md string) string {
	var words []string
	for _, line := range strings.Split(md, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "|") || strings.HasPrefix(line, "```") || strings.Trim(line, "-=*_ ") == "" {
			continue
		}
		line = strings.TrimLeft(line, "#>*-+ ")
		words = append(words, strings.Fields(line)...)
	}
	s := strings.Join(words, " ")
	r := strings.NewReplacer("**", "", "__", "", "`", "")
	return linkRe.ReplaceAllString(r.Replace(s), "$1")
}

var linkRe = regexp.MustCompile(`\[([^\]]*)\]\([^)]*\)`)

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// propRows are the web's properties panel (project-properties.tsx) as kit.PropertyRow rows: status, priority
// and lead open their pickers on a click; all adds the detail page's extra facts.
func (v *View) propRows(c *app.Ctx, q *query.Context, p *domain.Project, all bool) []tern.Element {
	now := c.Store.Now()
	edit := func(what string) func(*tern.Action) {
		return func(*tern.Action) { v.openEdit(c, p, what); c.Redraw() }
	}
	date := func(key string, t domain.Time) tern.Element {
		if t.IsZero() {
			return kit.ValueText(key, "None", true)
		}
		return kit.ValueText(key, longDate(t), false)
	}
	lead := []tern.Element{kit.ValueText("v", "No lead", true)}
	if LeadKey(p) != "" {
		lead = []tern.Element{kit.ActorAvatar(q, *p.LeadType, *p.LeadID, ui.SizeSM), kit.ValueText("v", leadName(q, p), false)}
	}
	issues := []tern.Element{kit.ValueText("v", fmt.Sprint(p.IssueCount), false)}
	if p.IssueCount > 0 {
		issues = append(issues, kit.ValueText("d", fmt.Sprintf("%d done", p.DoneCount), true))
	}
	rows := []tern.Element{
		kit.PropertyRow("status", "Status", edit("status"), statusValue(p.Status)),
		kit.PropertyRow("priority", "Priority", edit("priority"), kit.PriorityIcon(p.Priority, ui.SizeSM), kit.ValueText("v", kit.PriorityName(p.Priority), p.Priority == domain.PriorityNone || p.Priority == "")),
		kit.PropertyRow("lead", "Lead", edit("lead"), lead...),
		kit.PropertyRow("start", "Start date", nil, date("v", p.StartDate)),
		kit.PropertyRow("due", "Due date", nil, date("v", p.DueDate)),
		kit.PropertyRow("issues", "Issues", nil, issues...),
		kit.PropertyRow("act", "Last activity", nil, kit.ValueText("v", agoShort(LastActivity(p), now)+" ago", false)),
	}
	if !all {
		return rows
	}
	vis := p.Visibility
	if vis == "" {
		vis = "workspace"
	}
	created := ui.Text{Common: ui.Common{Key: "v"}, Text: longDate(p.CreatedAt), Lines: 1}
	if p.CreatorType != nil && p.CreatorID != nil {
		created.Title = "Created by " + q.ActorName(*p.CreatorType, *p.CreatorID)
	}
	rows = append(rows,
		kit.PropertyRow("vis", "Access", nil, kit.ValueText("v", kit.Humanize(vis), false)),
		kit.PropertyRow("res", "Resources", nil, kit.ValueText("v", fmt.Sprint(p.ResourceCount), p.ResourceCount == 0)),
		kit.PropertyRow("created", "Created", nil, created),
	)
	if Archived(p) {
		rows = append(rows, kit.PropertyRow("arch", "Archived", nil, ui.Text{Common: ui.Common{Key: "v"}, Spans: []ui.Span{kit.Sp(agoShort(p.ArchivedAt.Time, now)+" ago", "warning")}, Lines: 1}))
	}
	return rows
}

// statusValue is a status property value: the status dot and its name (the web's property trigger).
func statusValue(s string) tern.Element {
	return el.Span{Class: "pj-st", Attrs: map[string]any{"data-s": s, "data-plain": true}, Text: StatusLabel(s)}
}

// ---- overlays ----

func (v *View) Overlay(c *app.Ctx, sz app.Size) tern.Element {
	switch {
	case v.pick.Open():
		return v.pick.Overlay()
	case v.line != nil:
		head, verb := "New project", "Create"
		if v.lineFor == "rename" {
			head, verb = "Rename project", "Rename"
		}
		return ui.Overlay{Common: ui.Common{Key: "line"}, Anchor: ui.AnchorCenter, Modal: true, Size: ui.SizeMD, Head: ui.T(head), Icon: "folder-plus",
			Children: []tern.Element{v.line.Node("title", "Project title")},
			Foot: ui.Row{Common: ui.Common{Key: "foot"}, Gap: ui.GapSM, Justify: ui.JustifyEnd, Children: []tern.Element{
				ui.Button{Common: ui.Common{Key: "cancel", OnClick: func(*tern.Action) { v.line = nil; c.Redraw() }}, Text: "Cancel", Keys: []string{"esc"}, Variant: ui.ButtonQuiet},
				ui.Button{Common: ui.Common{Key: "ok", OnClick: func(*tern.Action) { v.submitLine(c) }}, Text: verb, Keys: []string{"enter"}, Variant: ui.ButtonPrimary},
			}}}
	case v.confirm != "":
		p := v.project(c, v.target)
		if p == nil {
			v.confirm = ""
			return nil
		}
		head, text, verb, variant := "Archive "+p.Title+"?", "Archived projects leave the list and their autopilots stop; restore brings it back.", "Archive", ui.ButtonDanger
		if v.confirm == "restore" {
			head, text, verb, variant = "Restore "+p.Title+"?", "It returns to the project list with its issues.", "Restore", ui.ButtonPrimary
		}
		return ui.Overlay{Common: ui.Common{Key: "confirm", Tone: ui.ToneWarning}, Anchor: ui.AnchorBottom, Modal: true, Size: ui.SizeMD, Head: ui.T(head), Icon: "folder-minus",
			Children: []tern.Element{ui.Text{Common: ui.Common{Key: "t"}, Spans: []ui.Span{kit.Muted(text)}, Wrap: ui.WrapWord}},
			Foot: ui.Row{Common: ui.Common{Key: "foot"}, Gap: ui.GapSM, Justify: ui.JustifyEnd, Children: []tern.Element{
				ui.Button{Common: ui.Common{Key: "cancel", OnClick: func(*tern.Action) { v.confirm = ""; c.Redraw() }}, Text: "Cancel", Keys: []string{"esc"}, Variant: ui.ButtonQuiet},
				ui.Button{Common: ui.Common{Key: "ok", OnClick: func(*tern.Action) { v.doConfirm(c) }}, Text: verb, Keys: []string{"enter"}, Variant: variant},
			}}}
	case v.panelOpen && v.panel != nil:
		return v.panel.Overlay(c, sz)
	}
	return nil
}

func (v *View) openFilter(c *app.Ctx) {
	ps, _ := c.Store.AllProjects()
	q := c.Store.QueryContext()
	var items []kit.PickItem
	var cur []string
	for _, s := range Statuses {
		items = append(items, kit.PickItem{ID: "status:" + s, Label: StatusLabel(s), Detail: "status", Tone: statusTone(s)})
	}
	for _, p := range domain.Priorities {
		items = append(items, kit.PickItem{ID: "priority:" + string(p), Label: kit.Humanize(string(p)), Detail: "priority"})
	}
	seen := map[string]bool{}
	for i := range ps {
		if k := LeadKey(&ps[i]); k != "" && !seen[k] {
			seen[k] = true
			items = append(items, kit.PickItem{ID: "lead:" + k, Label: orDash(leadName(q, &ps[i])), Detail: "lead"})
		}
	}
	for _, s := range v.filters.Statuses {
		cur = append(cur, "status:"+s)
	}
	for _, s := range v.filters.Priorities {
		cur = append(cur, "priority:"+s)
	}
	for _, s := range v.filters.Leads {
		cur = append(cur, "lead:"+s)
	}
	v.pick, v.pickFor = kit.OpenPick("Filter projects", "value", items, true, cur...), "filter"
}

func (v *View) openSort() {
	items := make([]kit.PickItem, len(SortFields))
	for i, f := range SortFields {
		dir := "ascending"
		if DefaultDesc(f) {
			dir = "descending"
		}
		items[i] = kit.PickItem{ID: f, Label: SortLabel(f), Detail: dir + " by default"}
	}
	v.pick, v.pickFor = kit.OpenPick("Sort projects by", "field", items, false, v.sortField), "sort"
}

func (v *View) openEdit(c *app.Ctx, p *domain.Project, what string) {
	v.target = p.ID
	var items []kit.PickItem
	cur := ""
	switch what {
	case "status":
		for _, s := range Statuses {
			items = append(items, kit.PickItem{ID: s, Label: StatusLabel(s), Tone: statusTone(s)})
		}
		cur = p.Status
	case "priority":
		for _, pr := range domain.Priorities {
			g, _ := kit.PriorityMark(pr)
			items = append(items, kit.PickItem{ID: string(pr), Label: kit.Humanize(string(pr)), Detail: g})
		}
		cur = string(p.Priority)
	case "lead":
		items = append(items, kit.PickItem{ID: "none", Label: "No lead"})
		members, _ := c.Store.Members()
		for _, m := range members {
			items = append(items, kit.PickItem{ID: domain.ActorMember + ":" + m.UserID, Label: m.Name, Detail: "member · " + m.Role})
		}
		agents, _ := c.Store.Agents()
		for _, a := range agents {
			if a.ArchivedAt.IsZero() {
				items = append(items, kit.PickItem{ID: domain.ActorAgent + ":" + a.ID, Label: a.Name, Detail: "agent"})
			}
		}
		cur = LeadKey(p)
	}
	v.pick, v.pickFor = kit.OpenPick("Set "+what, what, items, false, cur), what
}

func (v *View) pickChosen(c *app.Ctx) {
	ch := v.pick.Chosen()
	switch v.pickFor {
	case "filter":
		var f Filters
		for _, id := range ch {
			kind, val, _ := strings.Cut(id, ":")
			switch kind {
			case "status":
				f.Statuses = append(f.Statuses, val)
			case "priority":
				f.Priorities = append(f.Priorities, val)
			case "lead":
				f.Leads = append(f.Leads, val)
			}
		}
		v.filters = f
	case "sort":
		if len(ch) == 1 {
			if ch[0] == v.sortField {
				v.desc = !v.desc
			} else {
				v.sortField, v.desc = ch[0], DefaultDesc(ch[0])
			}
		}
	case "status", "priority", "lead":
		if len(ch) != 1 {
			return
		}
		u := api.ProjectUpdate{}
		label := ch[0]
		switch v.pickFor {
		case "status":
			u.Status, label = api.Set(ch[0]), StatusLabel(ch[0])
		case "priority":
			u.Priority, label = api.Set(ch[0]), kit.Humanize(ch[0])
		case "lead":
			if ch[0] == "none" {
				u.LeadType, u.LeadID, label = api.Clear[string](), api.Clear[string](), "no lead"
			} else {
				typ, id, _ := strings.Cut(ch[0], ":")
				u.LeadType, u.LeadID = api.Set(typ), api.Set(id)
				label = c.Store.QueryContext().ActorName(typ, id)
			}
		}
		v.update(c, v.target, u, fmt.Sprintf("%s → %s", v.pickFor, label))
	}
}

// update runs a project write off the input goroutine.
func (v *View) update(c *app.Ctx, id string, u api.ProjectUpdate, what string) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if _, err := c.Store.UpdateProject(ctx, id, u); err != nil {
			c.Errorf("Couldn’t set %s: %v", what, err)
			return
		}
		c.Toast("Project "+what, "success")
	}()
}

func (v *View) startLine(what, target, text string) {
	v.line, v.lineFor, v.target = kit.NewLine(text, false), what, target
}

func (v *View) submitLine(c *app.Ctx) {
	if v.line == nil || v.line.Empty() {
		return
	}
	title := strings.TrimSpace(v.line.String())
	what, target := v.lineFor, v.target
	v.line = nil
	if what == "rename" {
		v.update(c, target, api.ProjectUpdate{Title: api.Set(title)}, "renamed to "+title)
		c.Redraw()
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		p, err := c.Store.CreateProject(ctx, api.CreateProjectRequest{Title: title, Status: domain.ProjectPlanned, Priority: string(domain.PriorityNone)})
		if err != nil {
			c.Errorf("Couldn’t create %s: %v", title, err)
			return
		}
		v.cursor = p.ID
		c.Toast("Created "+p.Title, "success")
	}()
	c.Redraw()
}

func (v *View) doConfirm(c *app.Ctx) {
	act, id := v.confirm, v.target
	v.confirm = ""
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		var p domain.Project
		var err error
		if act == "restore" {
			p, err = c.Store.RestoreProject(ctx, id)
		} else {
			p, err = c.Store.ArchiveProject(ctx, id)
		}
		if err != nil {
			c.Errorf("Couldn’t %s: %v", act, err)
			return
		}
		verb := "Archived "
		if act == "restore" {
			verb = "Restored "
		}
		c.Toast(verb+p.Title, "success")
	}()
	c.Redraw()
}

func (v *View) askArchive(p *domain.Project) {
	v.target = p.ID
	v.confirm = "archive"
	if Archived(p) {
		v.confirm = "restore"
	}
}

// ---- keys ----

func (v *View) Key(c *app.Ctx, k tern.Key) bool {
	switch {
	case v.pick.Open():
		if v.pick.Key(k) == kit.PickChosen {
			v.pickChosen(c)
		}
		return true
	case v.line != nil:
		switch v.line.Key(k) {
		case kit.Cancelled:
			v.line = nil
		case kit.Submitted:
			v.submitLine(c)
		}
		return true
	case v.confirm != "":
		switch k.Name {
		case "escape":
			v.confirm = ""
		case "enter":
			v.doConfirm(c)
		}
		return true
	case v.searching:
		switch v.search.Key(k) {
		case kit.Cancelled:
			v.search.Clear()
			v.searching = false
		case kit.Submitted:
			v.searching = false
		case kit.Ignored:
			if k.Name == "down" || k.Name == "up" {
				v.searching = false
				return v.Key(c, k)
			}
		}
		return true
	}
	if v.detail != "" {
		return v.keyDetail(c, k)
	}
	xs, _ := v.visible(c)
	sel := v.selected(xs)
	idx := slices.IndexFunc(xs, func(p *domain.Project) bool { return sel != nil && p.ID == sel.ID })
	move := func(i int) {
		if len(xs) > 0 {
			v.cursor = xs[kit.Move(i, len(xs), 0)].ID
		}
	}
	switch {
	case k.Name == "j" || k.Name == "down":
		move(idx + 1)
	case k.Name == "k" || k.Name == "up":
		move(idx - 1)
	case k.Name == "g" && !k.Shift:
		move(0)
	case k.Name == "g" && k.Shift:
		move(len(xs) - 1)
	case k.Name == "enter" && sel != nil:
		v.openDetail(sel.ID)
	case k.Name == "/":
		v.searching = true
	case k.Name == "f":
		v.openFilter(c)
	case k.Name == "x" && v.filters.Count() > 0:
		v.filters = Filters{}
	case k.Name == "o" && !k.Shift:
		v.openSort()
	case k.Name == "o" && k.Shift:
		v.desc = !v.desc
	case k.Name == "s" && !k.Shift:
		v.scope = Scopes[(slices.Index(Scopes, v.scope)+1)%len(Scopes)]
	case k.Name == "s" && k.Shift:
		v.scope = Scopes[(slices.Index(Scopes, v.scope)+len(Scopes)-1)%len(Scopes)]
	case k.Name == "n":
		v.startLine("new", "", "")
	case k.Name == "a" && k.Shift && sel != nil:
		v.askArchive(sel)
	default:
		return false
	}
	return true
}

func (v *View) Hints(c *app.Ctx) []app.Hint {
	switch {
	case v.pick.Open():
		h := []app.Hint{{Keys: "type", What: "filter"}, {Keys: "↑↓", What: "move"}}
		if v.pick.Multi {
			h = append(h, app.Hint{Keys: "space", What: "toggle"}, app.Hint{Keys: "enter", What: "apply"})
		} else {
			h = append(h, app.Hint{Keys: "enter", What: "pick"})
		}
		return append(h, app.Hint{Keys: "esc", What: "cancel"})
	case v.line != nil:
		return []app.Hint{{Keys: "enter", What: "save"}, {Keys: "esc", What: "cancel"}}
	case v.confirm != "":
		return []app.Hint{{Keys: "enter", What: "confirm"}, {Keys: "esc", What: "cancel"}}
	case v.searching:
		return []app.Hint{{Keys: "type", What: "search titles"}, {Keys: "enter", What: "done"}, {Keys: "esc", What: "clear"}}
	case v.detail != "":
		return v.detailHints(c)
	}
	h := []app.Hint{{Keys: "j/k", What: "move"}, {Keys: "enter", What: "open"}, {Keys: "s", What: "scope"}, {Keys: "/", What: "search"},
		{Keys: "f", What: "filter"}, {Keys: "o", What: "sort"}, {Keys: "⇧O", What: "reverse"}, {Keys: "n", What: "new"}, {Keys: "⇧A", What: "archive/restore"}}
	if v.filters.Count() > 0 {
		h = append(h, app.Hint{Keys: "x", What: "clear filters"})
	}
	return h
}
