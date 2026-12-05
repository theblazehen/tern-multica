// Package list is the issues list/table view (id "list") and My issues (id "mine"): the web UI's
// list/table surface (packages/views/issues) with scope tabs, built-in and saved views, the full
// filter model (package filter), display options, server search, grouped and collapsible rows with
// paging, selection with every batch action, server pins and "pin to this window". The issue detail
// is the shared app.IssuePanel: drill-in at Compact, below the table at Normal, beside it at Wide;
// at app.Size.Master the list renders alone and a shell's reading pane follows Selected (master.go).
package list

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/stencil-hq/tern-sdk/go/tern"
	"github.com/stencil-hq/tern-sdk/go/tern/ui"

	"github.com/theblazehen/tern-multica/internal/api"
	"github.com/theblazehen/tern-multica/internal/app"
	"github.com/theblazehen/tern-multica/internal/domain"
	"github.com/theblazehen/tern-multica/internal/kit"
	"github.com/theblazehen/tern-multica/internal/store"
	"github.com/theblazehen/tern-multica/internal/store/query"
	"github.com/theblazehen/tern-multica/internal/view/create"
	"github.com/theblazehen/tern-multica/internal/view/list/filter"
)

const (
	kindList = "list"
	kindMine = "mine"
)

func init() {
	app.RegisterView(kindList, func() app.View { return newView(kindList) })
	app.RegisterView(kindMine, func() app.View { return newView(kindMine) })
}

// mineTabs are My issues' relation tabs (K/issues/stores/my-issues-view-store.ts; "agents" is the
// relation "involved", the web's `?scope=agents`).
var mineTabs = []struct{ ID, Label, Relation string }{
	{"assigned", "Assigned", "assigned"}, {"created", "Created", "created"}, {"agents", "My agents", "involved"}, {"all", "All", "any"},
}

// View is one list (all issues or my issues).
type View struct {
	kind    string
	f       filter.Model
	panel   filter.Panel
	disp    Display
	dpanel  displayPanel
	rel     string // mine: assigned|created|agents|all
	project string // project scope ("project:<id>" hand-off or a project-scoped saved view)
	cur     applied

	collapsed map[string]bool
	limits    map[string]int
	live      liveSource

	cursor  string
	lastIdx int
	sel     map[string]bool
	anchor  string

	detail      app.IssuePanel
	detailFocus bool
	peek        bool
	// master: the last render was at Size.Master (a shell's reading pane shows the cursor issue);
	// keys, hints and overlays follow it since they get no Size.
	master bool

	// OnOpen, when set, is called with the identifier on Enter / double-click on an issue in master
	// mode (see SetOnOpen). Without it the reading pane simply follows the cursor.
	OnOpen func(ident string)

	search search
	create *create.Form
	act    actions
	help   bool

	rows   []row
	groups []grp
	total  int
	// counted: total describes the rows on screen (false while the first load is in flight).
	counted bool
}

func newView(kind string) *View {
	v := &View{kind: kind, disp: defaultDisplay(), collapsed: map[string]bool{}, limits: map[string]int{}, sel: map[string]bool{}, peek: true}
	if kind == kindMine {
		v.rel = "assigned"
		v.panel.HideRelation = true
		v.cur = applied{name: "My issues"}
	} else {
		v.cur = applied{ref: BuiltinRef("all_issues"), name: "All issues"}
	}
	v.cur.base = v.definition()
	v.panel.OnChange = v.resetPosition
	return v
}

func (v *View) id() string { return v.kind }

// ID implements app.View.
func (v *View) ID() string { return v.kind }

// Title implements app.View.
func (v *View) Title() string {
	if v.kind == kindMine {
		return "My issues"
	}
	return "Issues"
}

// Badge shows the selection size while selecting.
func (v *View) Badge(*app.Ctx) string {
	if n := len(v.sel); n > 0 {
		return fmt.Sprintf("%d sel", n)
	}
	return ""
}

func (v *View) resetPosition() {
	v.limits = map[string]int{}
}

// baseSpec is the list spec without the filter model (what facet counts apply the model to).
func (v *View) baseSpec() store.ListSpec {
	s := store.ListSpec{Display: v.disp.listDisplay(), Grouping: v.disp.Grouping, Hidden: v.disp.Hidden}
	switch {
	case v.kind == kindMine:
		rel := "assigned"
		for _, t := range mineTabs {
			if t.ID == v.rel {
				rel = t.Relation
			}
		}
		s.Scope = domain.TableScope{Kind: "my", Relation: rel}
	case v.project != "":
		s.Scope = domain.TableScope{Kind: "project", ProjectID: v.project}
	default:
		s.Scope = domain.TableScope{Kind: "workspace"}
	}
	return s
}

func (v *View) spec() store.ListSpec {
	s := v.baseSpec()
	v.f.Apply(&s)
	return s
}

func isLive(c *app.Ctx) bool {
	_, fixture := c.Store.Fixture()
	return !fixture
}

// data returns the groups for spec: server pages when live, the local engine in fixture mode.
func (v *View) data(c *app.Ctx, spec store.ListSpec) ([]grp, bool, error) {
	if isLive(c) {
		return v.live.get(c, spec)
	}
	groups, st := localGroups(c, spec, v.limits)
	return groups, !st.Loaded && st.Err == nil, st.Err
}

func (v *View) cursorRow() (row, bool) {
	if len(v.rows) == 0 {
		return row{}, false
	}
	return v.rows[cursorIndex(v.rows, v.cursor, v.lastIdx)], true
}

func (v *View) cellContext(c *app.Ctx) cellCtx {
	cc := cellCtx{qc: c.Store.QueryContext(), now: c.Store.Now(), progress: map[string]domain.ChildProgress{}, prs: map[string][]domain.PullRequest{}}
	if slices.Contains(v.disp.Columns, "pull_requests") {
		prs, _ := c.Store.WorkspacePullRequests()
		for _, p := range prs {
			cc.prs[p.IssueID] = append(cc.prs[p.IssueID], p)
		}
	}
	if ps, _ := c.Store.ChildProgress(); ps != nil {
		for _, p := range ps {
			cc.progress[p.ParentIssueID] = p
		}
	}
	return cc
}

func (v *View) headers() bool { return v.disp.Grouping != "" && v.disp.Grouping != "none" }

// ---- rendering ----

// Render implements app.View.
func (v *View) Render(c *app.Ctx, sz app.Size) []tern.Element {
	if ref, ok := takePending(v.kind); ok {
		v.applyRef(c, ref)
	}
	v.master = sz.Master
	if sz.Master {
		v.detailFocus = false // the shell's reading pane shows the issue; nothing is embedded here
	}
	if !sz.Master && v.detail == nil && app.NewIssuePanel != nil {
		v.detail = app.NewIssuePanel()
	}
	if !sz.Master && sz.Density == app.Compact && v.detailFocus && v.detail != nil && v.detail.Ident() != "" {
		back := ui.Row{Common: ui.Common{Key: "back"}, Gap: ui.GapSM, Align: ui.AlignCenter, Children: []tern.Element{
			ui.Button{Common: ui.Common{Key: "backb", OnClick: func(*tern.Action) { v.detailFocus = false; c.Redraw() }}, Text: v.cur.name, Icon: "back", Variant: ui.ButtonQuiet, Size: ui.SizeSM, Keys: []string{"esc"}},
		}}
		return []tern.Element{back, v.detail.Render(c, sz)}
	}

	budget := v.rowBudget(sz)

	// The list is computed first: the head's issue count is this frame's, not the previous one's.
	var listEls []tern.Element
	if v.search.active {
		listEls = v.search.render(c, sz, budget, v.openSearchHit(c))
	} else {
		listEls = v.renderList(c, sz, budget)
	}
	out := []tern.Element{v.head(c, sz)}
	if !tabsInHead(sz) {
		out = append(out, ui.Row{Common: ui.Common{Key: "tabsrow"}, Align: ui.AlignCenter, Children: []tern.Element{v.tabs(c)}})
	}
	if bar := v.batchInline(c, sz); bar != nil {
		out = append(out, bar)
	}
	if s := v.chipBar(c); s != nil {
		out = append(out, s)
	}

	var detail tern.Element
	if !sz.Master && (!v.search.active || sz.Density != app.Compact) {
		detail = v.detailEl(c, sz)
	}
	switch {
	case sz.Density == app.Wide && detail != nil:
		listCol := ui.Col{Common: ui.Common{Key: "listcol", Grow: 1, Basis: ui.BasisFrac(0)}, Gap: ui.GapSM, Children: listEls}
		detCol := ui.Col{Common: ui.Common{Key: "detcol", Basis: ui.BasisFrac(0.46)}, Children: []tern.Element{detail}}
		out = append(out, ui.Row{Common: ui.Common{Key: "md"}, Align: ui.AlignStretch, Gap: ui.GapLG, Children: []tern.Element{listCol, detCol}})
	case sz.Density == app.Normal && detail != nil:
		out = append(out, listEls...)
		out = append(out, ui.Rule{Common: ui.Common{Key: "detrule"}}, detail)
	default:
		out = append(out, listEls...)
	}
	return out
}

// detailEl is the embedded issue panel for the cursor issue (Normal: below, Wide: beside).
func (v *View) detailEl(c *app.Ctx, sz app.Size) tern.Element {
	if sz.Density == app.Compact || !v.peek {
		return nil
	}
	ident := v.cursorIdent()
	if ident == "" {
		return nil
	}
	if v.detail == nil {
		return kit.Empty("Issue detail unavailable", "The detail panel is not linked into this build.")
	}
	if v.detail.Ident() != ident && !v.detailFocus {
		v.detail.Open(c, ident)
	}
	dsz := sz
	if sz.Density == app.Wide {
		dsz.Cols = sz.Cols * 46 / 100
		dsz.Density = app.DensityFor(dsz.Cols)
	}
	el := v.detail.Render(c, dsz)
	if v.detailFocus {
		return ui.Col{Common: ui.Common{Key: "detail", Mark: ui.MarkPick}, Children: []tern.Element{el}}
	}
	return ui.Col{Common: ui.Common{Key: "detail"}, Children: []tern.Element{el}}
}

func kitMove(i, n int) int {
	if n == 0 {
		return 0
	}
	if i >= n {
		return n - 1
	}
	if i < 0 {
		return 0
	}
	return i
}

// head is the web's page header (page-header.tsx, issues-header.tsx) as one row: the view
// switcher ("All issues ⌄", v), the issue count, Filter (brand-filled with the active count, f);
// at the end the scope tabs (when wide enough), Display (o) and New issue (c). Compact panes and
// the narrow master fold the labels into icons and move the scope tabs to their own row.
func (v *View) head(c *app.Ctx, sz app.Size) tern.Element {
	title := v.cur.name
	if title == "" {
		title = v.Title()
	}
	narrow := sz.Density == app.Compact
	count := ""
	if !v.search.active && v.counted {
		count = plural(v.total, "issue")
	}
	sw := []tern.Element{ui.Icon{Common: ui.Common{Key: "i"}, Name: viewIcon(v.cur.ref, v.kind)},
		ui.Text{Common: ui.Common{Key: "t", Role: kit.RoleHead + ".title"}, Text: title, Lines: 1, Truncate: ui.TruncateEnd},
		ui.Icon{Common: ui.Common{Key: "chev", Role: "list.chev"}, Name: ui.IconChev}}
	left := []tern.Element{
		ui.Row{Common: ui.Common{Key: "sw", Role: "list.switch", Title: "Switch view (v)", OnClick: func(*tern.Action) { v.openViewPicker(c) }}, Gap: ui.GapXS, Align: ui.AlignCenter, Children: sw},
	}
	if count != "" {
		left = append(left, ui.Text{Common: ui.Common{Key: "n", Role: kit.RoleCaption, Title: plural(v.total, "issue")}, Text: count, Lines: 1})
	}
	nf := v.f.Active()
	ft := "Filter"
	if nf > 0 {
		ft = plural(nf, "filter")
	}
	fb := ui.Button{Common: ui.Common{Key: "bf", Role: "list.filterbtn", Title: "Filter (f)", OnClick: func(*tern.Action) { v.panel.Open(c, &v.f, v.baseSpec()); c.Redraw() }},
		Text: ft, Icon: "funnel", Size: ui.SizeSM, Variant: ui.ButtonQuiet}
	if nf > 0 {
		fb.Common.Role = "list.filterbtn.on"
	}
	if narrow {
		fb.Text = ""
		if nf > 0 {
			fb.Text = fmt.Sprint(nf)
		}
	}
	left = append(left, fb)
	var end []tern.Element
	if v.modified() {
		end = append(end, ui.Button{Common: ui.Common{Key: "save", Title: "This view has unsaved changes: save or update it (w)", OnClick: func(*tern.Action) { v.openSaveMenu(c); c.Redraw() }},
			Text: "Save view", Icon: "save", Size: ui.SizeSM, Variant: ui.ButtonDefault})
		if narrow {
			end[len(end)-1] = ui.Button{Common: ui.Common{Key: "save", Title: "Unsaved changes: save view (w)", OnClick: func(*tern.Action) { v.openSaveMenu(c); c.Redraw() }}, Icon: "save", Size: ui.SizeSM, Variant: ui.ButtonDefault}
		}
	}
	if tabsInHead(sz) {
		end = append(end, v.tabs(c))
	}
	db := ui.Button{Common: ui.Common{Key: "bo", Title: "Display options (o)", OnClick: func(*tern.Action) { v.dpanel.open = true; c.Redraw() }}, Text: "Display", Icon: "sliders", Size: ui.SizeSM, Variant: ui.ButtonQuiet}
	nb := ui.Button{Common: ui.Common{Key: "bc", Title: "New issue (c)", OnClick: func(*tern.Action) { v.openCreate(c); c.Redraw() }}, Icon: "pen", Size: ui.SizeSM, Variant: ui.ButtonQuiet}
	if narrow {
		db.Text = ""
		end = append(end, ui.Button{Common: ui.Common{Key: "bs", Title: "Search (/)", OnClick: func(*tern.Action) { v.search.open(); c.Redraw() }}, Icon: "search", Size: ui.SizeSM, Variant: ui.ButtonQuiet})
	}
	end = append(end, db, nb)
	return ui.Row{Common: ui.Common{Key: "head", Role: kit.RoleHead}, Justify: ui.JustifyBetween, Align: ui.AlignCenter, Gap: ui.GapSM, Children: []tern.Element{
		ui.Row{Common: ui.Common{Key: "l", Role: "list.head.l"}, Gap: ui.GapSM, Align: ui.AlignCenter, Children: left},
		ui.Row{Common: ui.Common{Key: "end"}, Gap: ui.GapXS, Align: ui.AlignCenter, Children: end},
	}}
}

// tabsInHead reports whether head() carries the scope tabs (else they get their own row).
func tabsInHead(sz app.Size) bool { return sz.Density != app.Compact && sz.Cols >= 96 }

// viewIcon is the head icon of the applied view: the web's built-in view icons, layers for saved
// views, the user for My issues.
func viewIcon(ref, kind string) ui.IconName {
	switch {
	case kind == kindMine:
		return "user"
	case ref == BuiltinRef("all_issues") || ref == "":
		return "list-checks"
	case ref == BuiltinRef("my_work"):
		return "user"
	case ref == BuiltinRef("working"):
		return "sparkle"
	case ref == BuiltinRef("subscribed"):
		return "bell"
	}
	return "layers"
}

func (v *View) tabs(c *app.Ctx) tern.Element {
	var items []ui.Tab
	active := ""
	if v.kind == kindMine {
		for _, t := range mineTabs {
			items = append(items, ui.Tab{ID: t.ID, Label: ui.T(t.Label)})
		}
		active = v.rel
	} else {
		for _, s := range filter.Scopes {
			items = append(items, ui.Tab{ID: s.ID, Label: ui.T(s.Label)})
		}
		active = v.f.Scope
		if active == "" {
			active = "all"
		}
	}
	return ui.Tabs{Common: ui.Common{Key: "scope", Title: "Scope (t)", OnSelect: func(e *tern.Select) { v.setTab(e.Item); c.Redraw() }}, Variant: ui.TabsSegmented, Items: items, Active: active}
}

func (v *View) setTab(id string) {
	if v.kind == kindMine {
		v.rel = id
	} else {
		v.f.Scope = id
	}
	v.resetPosition()
}

func (v *View) cycleTab() {
	if v.kind == kindMine {
		for i, t := range mineTabs {
			if t.ID == v.rel {
				v.setTab(mineTabs[(i+1)%len(mineTabs)].ID)
				return
			}
		}
		v.setTab(mineTabs[0].ID)
		return
	}
	for i, s := range filter.Scopes {
		if s.ID == v.f.Scope || (v.f.Scope == "" && s.ID == "all") {
			v.setTab(filter.Scopes[(i+1)%len(filter.Scopes)].ID)
			return
		}
	}
}

func (v *View) renderList(c *app.Ctx, sz app.Size, budget int) []tern.Element {
	spec := v.spec()
	groups, loading, err := v.data(c, spec)
	v.groups = groups
	v.rows = flatten(groups, v.collapsed, v.headers())
	v.total, v.counted = 0, !(loading && len(groups) == 0)
	for i := range groups {
		v.total += groups[i].Total
	}
	// selection keeps only rows still listed
	present := map[string]bool{}
	for _, r := range v.rows {
		if r.kind == rowIssue {
			present[r.id] = true
		}
	}
	for id := range v.sel {
		if !present[id] {
			delete(v.sel, id)
		}
	}
	switch {
	case loading && v.total == 0:
		v.counted = false
		return []tern.Element{kit.Loading("issues")}
	case err != nil && v.total == 0:
		v.counted = false
		return []tern.Element{kit.Failed("issues", err)}
	case v.total == 0 && len(v.rows) == 0 || (v.total == 0 && !v.headers()):
		if v.f.Active() > 0 || v.project != "" {
			return []tern.Element{kit.Empty("No issues match", "Loosen the filters (f) or clear them (F).")}
		}
		if v.kind == kindMine {
			return []tern.Element{kit.Empty("Nothing here yet", "No issues are "+map[string]string{"assigned": "assigned to you", "created": "created by you", "agents": "with your agents", "all": "related to you"}[v.rel]+".")}
		}
		return []tern.Element{kit.Empty("No issues", "This workspace has no issues in this scope yet.")}
	}
	if v.cursor == "" { // start on the first issue rather than a group header
		for i, r := range v.rows {
			if r.kind == rowIssue {
				v.cursor, v.lastIdx = r.id, i
				break
			}
		}
	}
	idx := cursorIndex(v.rows, v.cursor, v.lastIdx)
	v.cursor, v.lastIdx = v.rows[idx].id, idx

	pins, _ := c.Store.ServerPins()
	pinned := map[string]bool{}
	for _, p := range pins {
		if p.ItemType == "issue" {
			pinned[p.ItemID] = true
		}
	}
	lo, hi := kit.Page(idx, len(v.rows), budget)
	var out []tern.Element
	if v.tableMode(sz) {
		out = append(out, v.renderTable(c, sz, lo, hi, pinned, present))
	} else {
		out = append(out, v.renderLines(c, sz, lo, hi, pinned))
	}
	foot := []ui.Span{kit.Muted(fmt.Sprintf("%d–%d of %d rows", lo+1, hi, len(v.rows)))}
	if loading {
		foot = append(foot, kit.Muted(" · refreshing…"))
	}
	if err != nil {
		foot = append(foot, kit.Sp(" · "+err.Error(), "error"))
	}
	if isLive(c) && !narrowMaster(sz) {
		foot = append(foot, kit.Muted(" · server pages of 100"))
	}
	out = append(out, ui.Text{Common: ui.Common{Key: "foot", Role: "list.foot"}, Spans: foot, Lines: 1, Truncate: ui.TruncateEnd})
	return out
}

// tableMode reports the Table layout (display option); a narrow master pane always lists.
func (v *View) tableMode(sz app.Size) bool { return v.disp.Mode == modeTable && !narrowMaster(sz) }

// renderTable is the Table layout (the web's table view): the chosen columns in a ui.Table with the
// web's quiet header (kit.RoleIssuesHead), group rows inline, Tern's checkbox picks and selection bar.
func (v *View) renderTable(c *app.Ctx, sz app.Size, lo, hi int, pinned, present map[string]bool) tern.Element {
	qc := c.Store.QueryContext()
	cc := v.cellContext(c)
	cols := v.disp.tableCols(sz.Density, qc)
	trs := make([]ui.TableRow, 0, hi-lo)
	for _, r := range v.rows[lo:hi] {
		g := &v.groups[r.group]
		switch r.kind {
		case rowGroup:
			chev := "▾"
			if v.collapsed[g.Key] {
				chev = "▸"
			}
			trs = append(trs, ui.TableRow{ID: r.id, Title: "enter / z folds the group", Cells: map[string]ui.Cell{
				"id":    ui.TextCell{Text: ui.Spans(kit.Muted(chev))},
				"title": ui.TextCell{Text: ui.Spans(kit.Sp(g.Title, "strong"), kit.Muted(fmt.Sprintf("  %d", g.Total))), Dot: groupDot(qc, g)},
			}})
		case rowIssue:
			cells := issueCells(cols, r.issue, cc)
			if pinned[r.issue.ID] {
				if tc, ok := cells["title"].(ui.TextCell); ok {
					cells["title"] = ui.TextCell{Text: ui.Spans(kit.Sp(r.issue.Title, ""), kit.Muted("  ◆ pinned")), Dot: tc.Dot, Title: tc.Title}
				}
			}
			trs = append(trs, ui.TableRow{ID: r.id, Cells: cells})
		case rowMore:
			trs = append(trs, ui.TableRow{ID: r.id, Cells: map[string]ui.Cell{
				"title": ui.TextCell{Text: ui.Spans(kit.Sp(fmt.Sprintf("Show %d more", min(pageSize, g.More())), "accent"), kit.Muted(fmt.Sprintf("  %d not loaded · n", g.More())))},
			}})
		}
	}
	tbl := ui.Table{
		Common: ui.Common{Key: "issues", Role: kit.RoleIssuesHead,
			OnSelect: func(e *tern.Select) {
				v.cursor = e.Item
				c.Redraw()
			},
			OnActivate: func(e *tern.Activate) {
				v.cursor = e.Item
				v.activate(c)
				c.Redraw()
			},
			OnChange: func(e *tern.Change) {
				vals, _ := e.Value.([]any)
				next := map[string]bool{}
				for _, x := range vals {
					if s, ok := x.(string); ok && present[s] {
						next[s] = true
					}
				}
				v.sel = next
				c.Redraw()
			},
		},
		Cols:       cols,
		Rows:       trs,
		Selectable: true,
		Selected:   v.cursor,
		Empty:      ui.T("No issues."),
		Multi:      true,
		Picked:     v.pickedIDs(),
	}
	// the table keeps Tern's own selection bar (it shows with any pick) instead of the floating one
	if len(v.sel) > 0 {
		tbl.Bar = batchButtons(sz)
		tbl.Common.OnAction = map[string]func(*tern.Action){}
		for _, b := range tbl.Bar {
			act := b.Act
			tbl.Common.OnAction[act] = func(*tern.Action) { v.startAction(c, act); c.Redraw() }
		}
	}
	return tbl
}

// pickedIDs are the picked issue ids in row order (an empty non-nil list clears Tern's picks).
func (v *View) pickedIDs() []string {
	out := make([]string, 0, len(v.sel))
	for _, r := range v.rows {
		if v.sel[r.id] {
			out = append(out, r.id)
		}
	}
	return out
}

// groupDot is the glyph dot of a table group row: status groups draw their status glyph.
func groupDot(qc *query.Context, g *grp) ui.Tone {
	if g.Value.Kind == "status" {
		return kit.StatusDot(filter.StatusCategoryOf(qc, g.Value.Status))
	}
	return ""
}

// ---- detail / navigation ----

func (v *View) openIssue(c *app.Ctx, ident string, focus bool) {
	if v.detail == nil {
		if app.NewIssuePanel == nil {
			c.Toast("Issue detail is not linked into this build.", "warning")
			return
		}
		v.detail = app.NewIssuePanel()
	}
	v.detail.Open(c, ident)
	v.detailFocus = focus
	v.peek = true
	c.Redraw()
}

// activate runs enter on the cursor row: fold a group, load more, or open the issue.
func (v *View) activate(c *app.Ctx) {
	r, ok := v.cursorRow()
	if !ok {
		return
	}
	g := &v.groups[r.group]
	switch r.kind {
	case rowGroup:
		v.collapsed[g.Key] = !v.collapsed[g.Key]
	case rowMore:
		v.loadMore(c, g.Key)
	case rowIssue:
		if v.master {
			v.openCursor(r.issue.Identifier)
			return
		}
		v.openIssue(c, r.issue.Identifier, true)
	}
}

func (v *View) loadMore(c *app.Ctx, key string) {
	if isLive(c) {
		v.live.loadMore(c, v.spec(), key)
		return
	}
	lim := v.limits[key]
	if lim <= 0 {
		lim = pageSize
	}
	v.limits[key] = lim + pageSize
}

// Open implements app.View: an issue identifier opens it (in master mode: moves the cursor there and
// hands it to the shell's OnOpen); "project:<id>" scopes the list to a project; "view:<id>" /
// "builtin:<key>" apply a view.
func (v *View) Open(c *app.Ctx, ident string) bool {
	switch {
	case strings.HasPrefix(ident, "project:"):
		if v.kind != kindList {
			return false
		}
		v.project = strings.TrimPrefix(ident, "project:")
		v.cur = applied{name: "Project issues"}
		v.cur.base = v.definition()
		v.resetPosition()
		return true
	case strings.HasPrefix(ident, "view:"), strings.HasPrefix(ident, "builtin:"):
		return v.applyRef(c, ident)
	}
	v.cursor = ident
	for _, r := range v.rows {
		if r.kind == rowIssue && (r.issue.Identifier == ident || r.issue.ID == ident) {
			v.cursor = r.id
		}
	}
	if v.master {
		v.openCursor(ident)
		return true
	}
	v.openIssue(c, ident, true)
	return true
}

// Selected implements app.Selector: the issue open in the embedded panel while it has focus (it may
// have navigated to a sub-issue or blocker), else the issue under the search or list cursor. In
// master mode nothing is embedded, so it is always the cursor issue (what the shell's reading pane
// shows).
func (v *View) Selected(*app.Ctx) string {
	if v.detailFocus && v.detail != nil && v.detail.Ident() != "" {
		return v.detail.Ident()
	}
	return v.cursorIdent()
}

// cursorIdent is the identifier under the search cursor (search mode) or the list cursor, "" on a
// group header, a "load more" row or an empty list.
func (v *View) cursorIdent() string {
	if v.search.active {
		res, _, _, _ := v.search.snapshot()
		if len(res) > 0 {
			return res[kitMove(v.search.cur, len(res))].Identifier
		}
		return ""
	}
	if r, ok := v.cursorRow(); ok && r.kind == rowIssue {
		return r.issue.Identifier
	}
	return ""
}

// ---- keys ----

// Capturing implements app.View.
func (v *View) Capturing() bool {
	return v.create.Open() || v.panel.Capturing() || v.dpanel.open || v.act.active() || (v.search.active && v.search.typing) ||
		(v.detailFocus && v.detail != nil && v.detail.Capturing())
}

func keyName(k tern.Key) string {
	if k.Shift && len(k.Name) == 1 {
		return strings.ToUpper(k.Name)
	}
	return k.Name
}

// Key implements app.View.
func (v *View) Key(c *app.Ctx, k tern.Key) bool {
	defer c.Redraw()
	switch {
	case v.create.Open():
		return v.create.Key(c, k)
	case v.act.active():
		v.actionKey(c, k)
		if v.act.kind == "viewmenu" && !v.act.pick.Open() && v.act.conf == nil && v.act.prompt == nil && v.act.copy == nil {
			v.act.reset()
		}
		return true
	case v.panel.IsOpen():
		return v.panel.Key(c, k)
	case v.dpanel.open:
		if v.dpanel.key(c, &v.disp, k) {
			v.resetPosition()
		}
		return true
	case v.detailFocus && v.detail != nil:
		if k.Name == "escape" && !v.detail.Capturing() {
			v.detailFocus = false
			return true
		}
		return v.detail.Key(c, k)
	case v.search.active:
		v.search.key(c, k, v.openSearchHit(c))
		return true
	}
	return v.listKey(c, k)
}

func (v *View) move(delta int) {
	if len(v.rows) == 0 {
		return
	}
	idx := cursorIndex(v.rows, v.cursor, v.lastIdx)
	idx = kitMove(idx+delta, len(v.rows))
	v.cursor, v.lastIdx = v.rows[idx].id, idx
}

func (v *View) listKey(c *app.Ctx, k tern.Key) bool {
	kn := keyName(k)
	if (k.Ctrl || k.Meta) && (k.Name == "j" || k.Name == "k" || k.Name == "down" || k.Name == "up") {
		delta := 1
		if k.Name == "k" || k.Name == "up" {
			delta = -1
		}
		v.manualMove(c, delta)
		return true
	}
	if k.Ctrl && k.Name == "a" {
		for _, id := range issueIDs(v.rows) {
			v.sel[id] = true
		}
		return true
	}
	if k.Ctrl || k.Meta || k.Alt {
		return false
	}
	switch kn {
	case "c":
		v.openCreate(c)
	case "?":
		v.help = !v.help
	case "/":
		v.search.open()
	case "f":
		v.panel.Open(c, &v.f, v.baseSpec())
	case "F":
		v.f.Clear()
		v.project = ""
		v.resetPosition()
	case "o":
		v.dpanel.open = true
	case "v":
		v.openViewPicker(c)
	case "w":
		v.openSaveMenu(c)
	case "t":
		v.cycleTab()
	case "r":
		v.live.refresh()
		c.Store.Invalidate(api.KindIssue, "")
		v.panel.Refresh()
		c.Toast("Refreshing…", "")
	case "j", "down":
		v.move(1)
	case "k", "up":
		v.move(-1)
	case "J", "K":
		from := v.cursor
		if v.anchor == "" {
			v.anchor = from
		}
		if kn == "J" {
			v.move(1)
		} else {
			v.move(-1)
		}
		for _, id := range rangeIDs(v.rows, v.anchor, v.cursor) {
			v.sel[id] = true
		}
	case "g", "home":
		if len(v.rows) > 0 {
			v.cursor, v.lastIdx = v.rows[0].id, 0
		}
	case "G", "end":
		if n := len(v.rows); n > 0 {
			v.cursor, v.lastIdx = v.rows[n-1].id, n-1
		}
	case "x":
		r, ok := v.cursorRow()
		switch {
		case ok && r.kind == rowIssue:
			v.setPicked(r.id, !v.sel[r.id])
		case ok && r.kind == rowGroup: // the group's checkbox: pick (or unpick) its loaded rows
			g := &v.groups[r.group]
			all := len(g.Issues) > 0
			for _, is := range g.Issues {
				all = all && v.sel[is.ID]
			}
			for _, is := range g.Issues {
				v.setPicked(is.ID, !all)
			}
		}
	case "escape":
		if len(v.sel) > 0 {
			v.sel, v.anchor = map[string]bool{}, ""
			return true
		}
		return false
	case "enter":
		if r, ok := v.cursorRow(); ok && r.kind == rowIssue && v.master && v.OnOpen == nil {
			return false // the shell's reading pane already shows it
		}
		v.activate(c)
	case "space":
		if r, ok := v.cursorRow(); ok && r.kind == rowGroup {
			v.activate(c)
		} else if v.master {
			return false // no peek: the shell owns the reading pane
		} else {
			v.peek = !v.peek
		}
	case "z", "left", "right", "h":
		if r, ok := v.cursorRow(); ok && v.headers() {
			key := v.groups[r.group].Key
			switch kn {
			case "left", "h":
				v.collapsed[key] = true
			case "right":
				v.collapsed[key] = false
			default:
				v.collapsed[key] = !v.collapsed[key]
			}
			if v.collapsed[key] {
				v.cursor = groupRowID(key)
			}
		}
	case "n":
		if r, ok := v.cursorRow(); ok {
			v.loadMore(c, v.groups[r.group].Key)
		}
	case ".":
		if len(v.sel) > 0 {
			v.startAction(c, "more")
		} else {
			v.toggleServerPin(c)
		}
	case "b":
		v.toggleWindowPin(c)
	default:
		if act, ok := actionKeys[kn]; ok {
			v.startAction(c, act)
			return true
		}
		return false
	}
	return true
}

// openCreate opens the shared create-issue form (web "C"), pre-filled with the list's project
// scope and, when grouped by status, the cursor's status group.
func (v *View) openCreate(c *app.Ctx) {
	status := ""
	if r, ok := v.cursorRow(); ok && v.groups[r.group].Value.Kind == "status" {
		status = v.groups[r.group].Value.Status
	}
	v.openCreateIn(c, status)
}

// openCreateIn opens the create form in a status (a group bar's "+"; "" = the form's default).
func (v *View) openCreateIn(c *app.Ctx, status string) {
	d := create.Defaults{ProjectID: v.project, Status: status}
	if v.kind == kindMine && v.rel == "assigned" {
		me, _ := c.Store.Me()
		d.AssigneeType, d.AssigneeID = domain.ActorMember, me.ID
	}
	v.create = create.Open(c, d)
	v.create.OnCreated = func(is domain.Issue) {
		v.afterMutation()
		v.cursor = is.ID
		c.Redraw()
	}
}

func (v *View) openViewPicker(c *app.Ctx) {
	v.act.reset()
	v.act.kind = "views"
	v.act.pick = kit.OpenPick("Apply a view", "view", v.viewItems(c), false, v.cur.ref)
	c.Redraw()
}

// manualMove reorders the cursor issue within its status group (manual order only).
func (v *View) manualMove(c *app.Ctx, delta int) {
	if v.disp.SortBy != "position" || v.disp.Grouping != "status" {
		c.Toast("Manual order needs Group by status + Order by manual (o).", "warning")
		return
	}
	r, ok := v.cursorRow()
	if !ok || r.kind != rowIssue {
		return
	}
	g := &v.groups[r.group]
	prev, next, ok := manualNeighbours(g.Issues, r.id, delta)
	if !ok {
		return
	}
	status := r.issue.Status
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		_, err := c.Store.MoveIssue(ctx, r.id, api.MoveRequest{Status: &status, BeforeID: prev, AfterID: next})
		v.afterMutation()
		if err != nil {
			c.Errorf("Move failed: %v", err)
		}
	}()
}

func (v *View) toggleServerPin(c *app.Ctx) {
	r, ok := v.cursorRow()
	if !ok || r.kind != rowIssue {
		return
	}
	pins, _ := c.Store.ServerPins()
	pinned := slices.ContainsFunc(pins, func(p domain.Pin) bool { return p.ItemType == "issue" && p.ItemID == r.id })
	ident := r.issue.Identifier
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		var err error
		if pinned {
			err = c.Store.UnpinServer(ctx, "issue", r.id)
		} else {
			err = c.Store.PinServer(ctx, "issue", r.id)
		}
		switch {
		case err != nil:
			c.Errorf("Pin failed: %v", err)
		case pinned:
			c.Toast("Unpinned "+ident, "success")
		default:
			c.Toast("Pinned "+ident+" to the sidebar", "success")
		}
	}()
}

func (v *View) toggleWindowPin(c *app.Ctx) {
	r, ok := v.cursorRow()
	if !ok || r.kind != rowIssue {
		return
	}
	cur, has := c.Store.Pins().Get(c.Window)
	if has && (cur.IssueID == r.id || cur.Identifier == r.issue.Identifier) {
		if err := c.Store.Pins().Unpin(c.Window); err != nil {
			c.Errorf("Unpin failed: %v", err)
			return
		}
		c.Toast("Unpinned "+r.issue.Identifier+" from this window", "success")
		return
	}
	ident := r.issue.Identifier
	go func() {
		if err := c.Store.Pins().Pin(c.Window, ident); err != nil {
			c.Errorf("Pin failed: %v", err)
			return
		}
		c.Toast("Pinned "+ident+" to this window", "success")
	}()
}

// ---- overlay and hints ----

// Overlay implements app.View.
func (v *View) Overlay(c *app.Ctx, sz app.Size) tern.Element {
	switch {
	case v.create.Open():
		return v.create.Overlay(c, sz)
	case v.act.active():
		if v.act.kind == "views" && v.act.pick.Open() {
			return v.act.pick.Overlay()
		}
		return v.actionOverlay(c, sz)
	case v.panel.IsOpen():
		return v.panel.Overlay(c, sz)
	case v.dpanel.open:
		return v.dpanel.overlay(c, &v.disp, sz, v.resetPosition)
	case v.detail != nil && !v.master && (v.detailFocus || sz.Density != app.Compact):
		if o := v.detail.Overlay(c, sz); o != nil {
			return o
		}
	}
	if !v.detailFocus {
		return v.batchFloat(c, sz)
	}
	return nil
}

// Hints implements app.View.
func (v *View) Hints(c *app.Ctx) []app.Hint {
	switch {
	case v.create.Open():
		return v.create.Hints(c)
	case v.act.active():
		return v.actionHints()
	case v.panel.IsOpen():
		return v.panel.Hints(c)
	case v.dpanel.open:
		return v.dpanel.hints()
	case v.detailFocus && v.detail != nil:
		return append([]app.Hint{{Keys: "esc", What: "back to list"}}, v.detail.Hints(c)...)
	case v.search.active:
		return v.search.hints()
	}
	if len(v.sel) > 0 {
		return []app.Hint{{Keys: "x", What: "toggle"}, {Keys: "J/K", What: "extend"}, {Keys: "s p a l", What: "status prio assignee labels"},
			{Keys: "m d P S u", What: "project dates parent stage props"}, {Keys: "y E D", What: "copy csv delete"}, {Keys: "esc", What: "clear"}}
	}
	h := []app.Hint{{Keys: "j/k", What: "move"}}
	if !v.master || v.OnOpen != nil {
		h = append(h, app.Hint{Keys: "enter", What: "open"})
	}
	h = append(h, app.Hint{Keys: "x", What: "select"}, app.Hint{Keys: "/", What: "search"},
		app.Hint{Keys: "f", What: "filter"}, app.Hint{Keys: "o", What: "display"}, app.Hint{Keys: "v", What: "views"})
	if v.help {
		h = append(h, app.Hint{Keys: "w", What: "save view"}, app.Hint{Keys: "t", What: "scope tab"}, app.Hint{Keys: "F", What: "clear filters"})
		if !v.master {
			h = append(h, app.Hint{Keys: "space", What: "peek"})
		}
		h = append(h, app.Hint{Keys: "z", What: "fold group"}, app.Hint{Keys: "n", What: "load more"},
			app.Hint{Keys: "s p a l m d", What: "edit cursor issue"}, app.Hint{Keys: ".", What: "pin"}, app.Hint{Keys: "b", What: "pin to window"},
			app.Hint{Keys: "ctrl-j/k", What: "manual order"}, app.Hint{Keys: "r", What: "refresh"}, app.Hint{Keys: "?", What: "less"})
	} else {
		h = append(h, app.Hint{Keys: "?", What: "more keys"})
	}
	return h
}
