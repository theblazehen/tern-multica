// Package views is the views directory (id "views"): built-in and saved issue views with the web's
// all / built-in / mine / shared tabs (V/issue-views/all-views-page.tsx), stars (the sidebar
// preference, K/issue-views/sidebar-views.ts), apply into the list or My issues, and view
// management (rename, duplicate, visibility, copy link, delete) where allowed. A fifth tab lists the
// Multica pins (issues, projects, views) with unpin and reorder.
package views

import (
	"context"
	"errors"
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
	"github.com/theblazehen/tern-multica/internal/view/list"
	"github.com/theblazehen/tern-multica/internal/view/list/filter"
)

func init() { app.RegisterView("views", func() app.View { return &View{tab: "all"} }) }

var tabs = []struct{ ID, Label string }{{"all", "All"}, {"builtin", "Built-in"}, {"mine", "Mine"}, {"shared", "Shared"}, {"pins", "Pins"}}

// entry is one directory row: a built-in or a saved view.
type entry struct {
	ref     string
	name    string
	builtin bool
	view    *domain.IssueView
	query   domain.ViewQuery
	display domain.ViewDisplay
}

// View is the directory.
type View struct {
	tab    string
	cursor string
	pick   *kit.Pick
	prompt *kit.Line
	pErr   string
	conf   *struct {
		title, text string
		run         func()
	}
	copyText string
	target   *domain.IssueView
}

// ID implements app.View.
func (v *View) ID() string { return "views" }

// Title implements app.View.
func (v *View) Title() string { return "Views" }

// Badge implements app.View.
func (v *View) Badge(c *app.Ctx) string { return "" }

// Capturing implements app.View.
func (v *View) Capturing() bool {
	return v.pick.Open() || v.prompt != nil || v.conf != nil || v.copyText != ""
}

// Open implements app.View: "view:<id>" / "builtin:<key>" move the cursor there; "tab:<id>" (all,
// builtin, mine, shared, pins) switches the directory tab.
func (v *View) Open(c *app.Ctx, ident string) bool {
	if strings.HasPrefix(ident, "view:") || strings.HasPrefix(ident, "builtin:") {
		v.tab, v.cursor = "all", ident
		return true
	}
	if id, ok := strings.CutPrefix(ident, "tab:"); ok {
		for _, t := range tabs {
			if t.ID == id {
				if v.tab != id {
					v.tab, v.cursor = id, ""
				}
				return true
			}
		}
	}
	return false
}

// Layout implements app.Paned: the directory fills the content area (its card is a view definition,
// not an issue, so a reading pane has nothing to show for it).
func (v *View) Layout() app.PaneLayout { return app.PaneFull }

// entries lists the directory rows of the active tab (built-ins first, then saved views by name).
func entries(c *app.Ctx, tab string) ([]entry, store.State) {
	me, _ := c.Store.Me()
	views, st := c.Store.Views()
	var out []entry
	if tab == "all" || tab == "builtin" {
		for _, b := range domain.BuiltinViews {
			out = append(out, entry{ref: list.BuiltinRef(b.ID), name: b.Name, builtin: true, query: b.Query, display: domain.DefaultDisplay()})
		}
	}
	if tab == "builtin" {
		return out, store.State{Loaded: true}
	}
	saved := slices.Clone(views)
	slices.SortStableFunc(saved, func(a, b domain.IssueView) int {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	for i := range saved {
		sv := &saved[i]
		switch tab {
		case "mine":
			if sv.OwnerID != me.ID {
				continue
			}
		case "shared":
			if sv.Visibility != "workspace" {
				continue
			}
		}
		q, d, _ := sv.Definition()
		out = append(out, entry{ref: list.SavedRef(sv.ID), name: sv.Name, view: sv, query: q, display: d})
	}
	return out, st
}

// starOrder is the stored star order, or the web's default before the first write: the built-ins,
// the viewer's own views, then views pinned under the old Pinned section.
func starOrder(c *app.Ctx) []string {
	order, stored, _ := c.Store.StarredViews()
	if stored {
		return order
	}
	var ids []string
	for _, b := range domain.BuiltinViews {
		ids = append(ids, list.BuiltinRef(b.ID))
	}
	me, _ := c.Store.Me()
	views, _ := c.Store.Views()
	for _, sv := range views {
		if sv.OwnerID == me.ID {
			ids = append(ids, list.SavedRef(sv.ID))
		}
	}
	pins, _ := c.Store.ServerPins()
	for _, p := range pins {
		if p.ItemType == "view" && !slices.Contains(ids, list.SavedRef(p.ItemID)) {
			ids = append(ids, list.SavedRef(p.ItemID))
		}
	}
	return ids
}

func location(c *app.Ctx, e entry) string {
	if e.builtin {
		return "Issues"
	}
	switch e.view.ScopeType {
	case "my":
		return "My issues"
	case "project":
		if e.view.ScopeID != nil {
			if p := c.Store.QueryContext().Projects[*e.view.ScopeID]; p != nil {
				return "Project · " + p.Title
			}
		}
		return "Project"
	}
	return "Issues"
}

func ownerName(c *app.Ctx, id string) string {
	members, _ := c.Store.Members()
	for _, m := range members {
		if m.UserID == id {
			return m.Name
		}
	}
	if n := c.Store.QueryContext().ActorName(domain.ActorAgent, id); n != "" {
		return n
	}
	return "someone"
}

func cursorIndex(ids []string, cur string) int {
	if i := slices.Index(ids, cur); i >= 0 {
		return i
	}
	return 0
}

// Render implements app.View.
func (v *View) Render(c *app.Ctx, sz app.Size) []tern.Element {
	var items []ui.Tab
	for _, t := range tabs {
		items = append(items, ui.Tab{ID: t.ID, Label: ui.T(t.Label)})
	}
	nav := ui.Tabs{Common: ui.Common{Key: "dirtabs", OnSelect: func(e *tern.Select) { v.tab, v.cursor = e.Item, ""; c.Redraw() }}, Variant: ui.TabsSegmented, Items: items, Active: v.tab}
	if v.tab == "pins" {
		return append([]tern.Element{kit.Head("Pins", "issues, projects and views pinned in Multica"), nav}, v.renderPins(c, sz)...)
	}
	es, st := entries(c, v.tab)
	out := []tern.Element{kit.Head("Views", plural(len(es), "view")), nav}
	switch {
	case st.Err != nil && len(es) == 0:
		return append(out, kit.Failed("saved views", st.Err))
	case !st.Loaded && len(es) == 0:
		return append(out, kit.Loading("views"))
	case len(es) == 0:
		text := map[string]string{"mine": "You have not saved a view yet: in Issues, filter and press w to save.", "shared": "No view is shared with the workspace."}[v.tab]
		return append(out, kit.Empty("No views", text))
	}
	stars := starOrder(c)
	refs := make([]string, len(es))
	for i, e := range es {
		refs[i] = e.ref
	}
	cur := cursorIndex(refs, v.cursor)
	v.cursor = refs[cur]
	grid := v.grid(c, sz, es, stars)
	card := v.card(c, es[cur], slices.Contains(stars, es[cur].ref))
	if sz.Density == app.Wide && sz.Cols >= 200 {
		return append(out, ui.Row{Common: ui.Common{Key: "md"}, Align: ui.AlignStart, Gap: ui.GapLG, Children: []tern.Element{
			ui.Col{Common: ui.Common{Key: "l", Grow: 1, Basis: ui.BasisFrac(0)}, Children: []tern.Element{grid}}, ui.Col{Common: ui.Common{Key: "r", Basis: ui.BasisFrac(0.4)}, Children: []tern.Element{card}}}})
	}
	return append(out, grid, card)
}

// gridCol is one column of the directory grid (the web's CollectionList): a fixed width in cells,
// shown from a density on.
type gridCol struct {
	id, head string
	ch       float64
	from     app.Density
}

var gridCols = []gridCol{
	{"where", "Location", 16, app.Normal}, {"n", "Filters", 7, app.Wide}, {"vis", "Visibility", 11, app.Normal}, {"owner", "Owner", 14, app.Wide},
}

// densityRank orders densities (Compact < Normal < Wide).
func densityRank(d app.Density) int {
	return map[app.Density]int{app.Compact: 0, app.Normal: 1, app.Wide: 2}[d]
}

// grid is the directory as the web's collection list (all-views-page.tsx): a quiet caption header,
// then 34 px rows of icon + name, location, filters, visibility, owner and the star at the end; hover
// and the selected row fill like the issue list. Narrow panes keep name and star.
func (v *View) grid(c *app.Ctx, sz app.Size, es []entry, stars []string) tern.Element {
	cols := []gridCol{}
	for _, gc := range gridCols {
		if densityRank(sz.Density) >= densityRank(gc.from) {
			cols = append(cols, gc)
		}
	}
	cell := func(key string, gc gridCol, text string, role string) tern.Element {
		w := &ui.Bounds{W: ui.Ch(gc.ch)}
		return ui.Text{Common: ui.Common{Key: key, Role: role, Min: w, Max: w, Title: text}, Text: text, Lines: 1, Truncate: ui.TruncateEnd}
	}
	head := []tern.Element{ui.Text{Common: ui.Common{Key: "name", Grow: 1, Basis: ui.BasisFrac(0)}, Text: "Name", Lines: 1}}
	for _, gc := range cols {
		head = append(head, cell(gc.id, gc, gc.head, ""))
	}
	head = append(head, ui.Text{Common: ui.Common{Key: "star", Min: &ui.Bounds{W: ui.Ch(3)}}, Text: ""})
	rows := []tern.Element{ui.Row{Common: ui.Common{Key: "head", Role: "views.head"}, Gap: ui.GapMD, Align: ui.AlignCenter, Children: head}}
	for _, e := range es {
		ref := e.ref
		vis, owner := "Built-in", "—"
		if e.view != nil {
			vis = map[string]string{"private": "Private", "workspace": "Shared"}[e.view.Visibility]
			owner = ownerName(c, e.view.OwnerID)
		}
		m := filter.Model{Query: e.query}
		n := "—"
		if a := m.Active(); a > 0 {
			n = fmt.Sprint(a)
		}
		vals := map[string]string{"where": location(c, e), "n": n, "vis": vis, "owner": owner}
		kids := []tern.Element{ui.Row{Common: ui.Common{Key: "name", Grow: 1, Basis: ui.BasisFrac(0)}, Gap: ui.GapSM, Align: ui.AlignCenter, Children: []tern.Element{
			ui.Icon{Common: ui.Common{Key: "i"}, Name: entryIcon(e)},
			ui.Text{Common: ui.Common{Key: "t", Title: e.name}, Text: e.name, Lines: 1, Truncate: ui.TruncateEnd}}}}
		for _, gc := range cols {
			kids = append(kids, cell(gc.id, gc, vals[gc.id], "views.cell"))
		}
		starred := slices.Contains(stars, ref)
		star := ui.Text{Common: ui.Common{Key: "star", Role: "views.star", Min: &ui.Bounds{W: ui.Ch(3)}, Title: map[bool]string{true: "Unstar (s)", false: "Star: show in the sidebar (s)"}[starred],
			OnClick: func(*tern.Action) { v.toggleStar(c, ref); c.Redraw() }}, Spans: []ui.Span{kit.Sp(map[bool]string{true: "★", false: "☆"}[starred], map[bool]string{true: "warning", false: "dim"}[starred])}}
		kids = append(kids, star)
		mark := ui.Mark("")
		if ref == v.cursor {
			mark = kit.MarkSel
		}
		rows = append(rows, ui.Row{Common: ui.Common{Key: "v:" + ref, Role: "views.row", Mark: mark,
			OnClick:    func(*tern.Action) { v.cursor = ref; c.Redraw() },
			OnDblClick: func(*tern.Action) { v.cursor = ref; v.apply(c, es); c.Redraw() }}, Gap: ui.GapMD, Align: ui.AlignCenter, Children: kids})
	}
	return ui.Col{Common: ui.Common{Key: "views", Role: "views.grid"}, Gap: ui.GapNone, Children: rows}
}

// entryIcon is a directory row's icon: the web's built-in view icons, layers for saved views.
func entryIcon(e entry) ui.IconName {
	switch e.ref {
	case list.BuiltinRef("all_issues"):
		return "list-checks"
	case list.BuiltinRef("my_work"):
		return "user"
	case list.BuiltinRef("working"):
		return "sparkle"
	case list.BuiltinRef("subscribed"):
		return "bell"
	}
	return "layers"
}

// card is the selected view's definition and its actions.
func (v *View) card(c *app.Ctx, e entry, starred bool) tern.Element {
	cat := filter.CatalogFrom(c.Store)
	m := filter.Model{Query: e.query}
	summary := filter.SummaryText(&m, cat)
	if summary == "" {
		summary = "No filters"
	}
	d := e.display.WithDefaults()
	grouping := d.Grouping
	if d.ViewMode == "table" {
		grouping = d.TableGrouping
	}
	viewMode := func(e entry, d domain.ViewDisplay) string {
		if e.builtin {
			return "List"
		}
		return kit.Humanize(d.ViewMode) + " (opens in the list)"
	}
	pairs := []ui.Pair{
		{K: ui.T("Filters"), V: ui.T(summary)},
		{K: ui.T("Shows"), V: ui.T(fmt.Sprintf("%s · grouped by %s · ordered by %s %s", viewMode(e, d), grouping, strings.ReplaceAll(d.SortBy, "_", " "), d.SortDirection))},
		{K: ui.T("Location"), V: ui.T(location(c, e))},
	}
	if e.view != nil {
		pairs = append(pairs, ui.Pair{K: ui.T("Owner"), V: ui.T(ownerName(c, e.view.OwnerID))},
			ui.Pair{K: ui.T("Updated"), V: ui.T(kit.Ago(e.view.UpdatedAt.Time, c.Store.Now()) + fmt.Sprintf(" ago · revision %d", e.view.Revision))})
	}
	starLabel := "Star"
	if starred {
		starLabel = "Unstar"
	}
	btns := []tern.Element{
		ui.Button{Common: ui.Common{Key: "apply", OnClick: func(*tern.Action) { v.applyEntry(c, e) }}, Text: "Open", Variant: ui.ButtonPrimary, Size: ui.SizeSM, Keys: []string{"enter"}},
		ui.Button{Common: ui.Common{Key: "star", OnClick: func(*tern.Action) { v.toggleStar(c, e.ref) }}, Text: starLabel, Size: ui.SizeSM, Keys: []string{"s"}},
	}
	if e.view != nil {
		btns = append(btns, ui.Button{Common: ui.Common{Key: "pin", OnClick: func(*tern.Action) { v.togglePin(c, e.view) }}, Text: "Pin", Icon: "pin", Size: ui.SizeSM, Keys: []string{"."}})
		if list.CanManage(c, e.view) {
			btns = append(btns, ui.Button{Common: ui.Common{Key: "mgr", OnClick: func(*tern.Action) { v.openMenu(c, e.view) }}, Text: "Manage", Size: ui.SizeSM, Variant: ui.ButtonQuiet, Keys: []string{"m"}})
		} else {
			btns = append(btns, ui.Button{Common: ui.Common{Key: "mgr", OnClick: func(*tern.Action) { v.openMenu(c, e.view) }}, Text: "Duplicate / link", Size: ui.SizeSM, Variant: ui.ButtonQuiet, Keys: []string{"m"}})
		}
	}
	meta := "Built-in view"
	if e.view != nil {
		meta = map[string]string{"private": "Private view", "workspace": "Shared view"}[e.view.Visibility]
	}
	return ui.Card{Common: ui.Common{Key: "card"}, Head: ui.T(e.name), Meta: ui.Spans(kit.Muted(meta)),
		End: ui.Row{Common: ui.Common{Key: "act"}, Gap: ui.GapSM, Wrap: true, Children: btns}, Children: []tern.Element{ui.KV{Common: ui.Common{Key: "kv"}, Items: pairs}}}
}

func (v *View) apply(c *app.Ctx, es []entry) {
	for _, e := range es {
		if e.ref == v.cursor {
			v.applyEntry(c, e)
		}
	}
}

func (v *View) applyEntry(c *app.Ctx, e entry) {
	target := "list"
	if e.view != nil {
		target = list.TargetFor(e.view)
	}
	list.ApplyView(c, target, e.ref)
}

func (v *View) toggleStar(c *app.Ctx, ref string) {
	order := starOrder(c)
	next := slices.DeleteFunc(slices.Clone(order), func(x string) bool { return x == ref })
	on := len(next) == len(order)
	if on {
		next = append(next, ref)
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if err := c.Store.SetStarredViews(ctx, next); err != nil {
			c.Errorf("Star failed: %v", err)
			return
		}
		c.Toast(map[bool]string{true: "Starred", false: "Unstarred"}[on], "success")
	}()
}

func (v *View) togglePin(c *app.Ctx, sv *domain.IssueView) {
	pins, _ := c.Store.ServerPins()
	pinned := slices.ContainsFunc(pins, func(p domain.Pin) bool { return p.ItemType == "view" && p.ItemID == sv.ID })
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		var err error
		if pinned {
			err = c.Store.UnpinServer(ctx, "view", sv.ID)
		} else {
			err = c.Store.PinServer(ctx, "view", sv.ID)
		}
		if err != nil {
			c.Errorf("Pin failed: %v", err)
			return
		}
		c.Toast(map[bool]string{true: "Unpinned “" + sv.Name + "”", false: "Pinned “" + sv.Name + "”"}[pinned], "success")
	}()
}

func (v *View) openMenu(c *app.Ctx, sv *domain.IssueView) {
	v.target = sv
	var items []kit.PickItem
	if list.CanManage(c, sv) {
		other := map[string]string{"private": "Share with the workspace", "workspace": "Make private"}[sv.Visibility]
		items = append(items, kit.PickItem{ID: "rename", Label: "Rename…"}, kit.PickItem{ID: "visibility", Label: other})
	}
	items = append(items, kit.PickItem{ID: "duplicate", Label: "Duplicate"}, kit.PickItem{ID: "link", Label: "Copy link"})
	if list.CanManage(c, sv) {
		items = append(items, kit.PickItem{ID: "delete", Label: "Delete…"})
	}
	v.pick = kit.OpenPick("“"+sv.Name+"”", "action", items, false)
	c.Redraw()
}

func (v *View) write(c *app.Ctx, done string, call func(ctx context.Context) error) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if err := call(ctx); err != nil {
			if strings.Contains(err.Error(), "revision") {
				c.Errorf("Someone changed this view meanwhile; try again.")
				return
			}
			c.Errorf("%v", err)
			return
		}
		c.Toast(done, "success")
	}()
}

func (v *View) menuPicked(c *app.Ctx, choice string) {
	sv := v.target
	if sv == nil {
		return
	}
	switch choice {
	case "rename":
		v.prompt, v.pErr = kit.NewLine(sv.Name, false), ""
	case "visibility":
		vis := map[string]string{"private": "workspace", "workspace": "private"}[sv.Visibility]
		id, rev := sv.ID, sv.Revision
		v.write(c, "Visibility → "+vis, func(ctx context.Context) error {
			_, err := c.Store.UpdateView(ctx, id, api.UpdateViewRequest{Visibility: &vis, ExpectedRevision: rev})
			return err
		})
	case "duplicate":
		q, d, err := sv.Definition()
		if err != nil {
			c.Errorf("%v", err)
			return
		}
		req := api.CreateViewRequest{Name: sv.Name + " (copy)", ScopeType: sv.ScopeType, ScopeID: sv.ScopeID, ScopeVariant: sv.ScopeVariant, Visibility: "private", Query: q, Display: d}
		v.write(c, "Duplicated “"+sv.Name+"”", func(ctx context.Context) error {
			nv, err := c.Store.CreateView(ctx, req)
			if err == nil {
				v.cursor = list.SavedRef(nv.ID)
			}
			return err
		})
	case "link":
		v.copyText = list.ViewLink(c, sv)
	case "delete":
		id, name := sv.ID, sv.Name
		v.conf = &struct {
			title, text string
			run         func()
		}{"Delete “" + name + "”?", "The view is removed for everyone it is shared with. Issues are not touched.", func() {
			v.write(c, "Deleted “"+name+"”", func(ctx context.Context) error { return c.Store.DeleteView(ctx, id) })
		}}
	}
}

// ---- pins ----

type pinRow struct {
	pin   domain.Pin
	label string
	kind  string
	ident string // issue pins: the issue identifier (NW-42) when the issue is loaded
}

func pinRows(c *app.Ctx) ([]pinRow, store.State) {
	pins, st := c.Store.ServerPins()
	sorted := slices.Clone(pins)
	slices.SortStableFunc(sorted, func(a, b domain.Pin) int {
		switch {
		case a.Position < b.Position:
			return -1
		case a.Position > b.Position:
			return 1
		}
		return 0
	})
	qc := c.Store.QueryContext()
	views, _ := c.Store.Views()
	issues, _ := c.Store.Issues()
	var out []pinRow
	for _, p := range sorted {
		r := pinRow{pin: p, kind: p.ItemType, label: p.ItemID}
		switch p.ItemType {
		case "issue":
			for i := range issues {
				if issues[i].ID == p.ItemID {
					r.label = issues[i].Identifier + " " + issues[i].Title
					r.ident = issues[i].Identifier
				}
			}
		case "project":
			if pr := qc.Projects[p.ItemID]; pr != nil {
				r.label = pr.Title
			}
		case "view":
			for _, sv := range views {
				if sv.ID == p.ItemID {
					r.label = sv.Name
				}
			}
		}
		out = append(out, r)
	}
	return out, st
}

// Selected implements app.Selector: views carry no issue, so only an issue pin under the cursor on
// the Pins tab selects one.
func (v *View) Selected(c *app.Ctx) string {
	if v.tab != "pins" {
		return ""
	}
	rs, _ := pinRows(c)
	return selectedPin(rs, v.cursor)
}

// selectedPin is the issue under the pins cursor (identifier, else the pinned uuid while the issue
// is not loaded), "" for project/view pins or no pins.
func selectedPin(rs []pinRow, cursor string) string {
	if len(rs) == 0 {
		return ""
	}
	ids := make([]string, len(rs))
	for i, r := range rs {
		ids[i] = r.pin.ID
	}
	r := rs[cursorIndex(ids, cursor)]
	if r.kind != "issue" {
		return ""
	}
	if r.ident != "" {
		return r.ident
	}
	return r.pin.ItemID
}

// movePin returns pin ids with the one at i moved by delta (reorder).
func movePin(ids []string, i, delta int) ([]string, bool) {
	j := i + delta
	if i < 0 || i >= len(ids) || j < 0 || j >= len(ids) {
		return ids, false
	}
	out := slices.Clone(ids)
	out[i], out[j] = out[j], out[i]
	return out, true
}

func (v *View) renderPins(c *app.Ctx, sz app.Size) []tern.Element {
	rs, st := pinRows(c)
	switch {
	case st.Err != nil && len(rs) == 0:
		if api.IsHumanOnly(st.Err) || errors.Is(st.Err, api.ErrForbidden) {
			return []tern.Element{kit.Empty("Pins need a human session", "Multica lists pins only for a person, or while their triggered run is live: "+st.Err.Error())}
		}
		return []tern.Element{kit.Failed("pins", st.Err)}
	case !st.Loaded && len(rs) == 0:
		return []tern.Element{kit.Loading("pins")}
	case len(rs) == 0:
		return []tern.Element{kit.Empty("Nothing pinned", "Pin an issue from Issues (.) or a view here (.); pins show in Multica's sidebar.")}
	}
	ids := make([]string, len(rs))
	for i, r := range rs {
		ids[i] = r.pin.ID
	}
	cur := cursorIndex(ids, v.cursor)
	v.cursor = ids[cur]
	w := func(n float64) *ui.Bounds { return &ui.Bounds{W: ui.Ch(n)} }
	rows := []tern.Element{ui.Row{Common: ui.Common{Key: "head", Role: "views.head"}, Gap: ui.GapMD, Align: ui.AlignCenter, Children: []tern.Element{
		ui.Text{Common: ui.Common{Key: "name", Grow: 1, Basis: ui.BasisFrac(0)}, Text: "Pinned", Lines: 1},
		ui.Text{Common: ui.Common{Key: "kind", Min: w(10), Max: w(10)}, Text: "Type", Lines: 1},
		ui.Text{Common: ui.Common{Key: "at", Min: w(9), Max: w(9)}, Text: "Since", Lines: 1}}}}
	for _, r := range rs {
		id := r.pin.ID
		icon := map[string]ui.IconName{"issue": "doc", "project": "folder", "view": "layers"}[r.kind]
		mark := ui.Mark("")
		if id == v.cursor {
			mark = kit.MarkSel
		}
		rows = append(rows, ui.Row{Common: ui.Common{Key: "p:" + id, Role: "views.row", Mark: mark,
			OnClick:    func(*tern.Action) { v.cursor = id; c.Redraw() },
			OnDblClick: func(*tern.Action) { v.cursor = id; v.openPin(c); c.Redraw() }}, Gap: ui.GapMD, Align: ui.AlignCenter, Children: []tern.Element{
			ui.Row{Common: ui.Common{Key: "name", Grow: 1, Basis: ui.BasisFrac(0)}, Gap: ui.GapSM, Align: ui.AlignCenter, Children: []tern.Element{
				ui.Icon{Common: ui.Common{Key: "i"}, Name: icon},
				ui.Text{Common: ui.Common{Key: "t", Title: r.label}, Text: r.label, Lines: 1, Truncate: ui.TruncateEnd}}},
			ui.Text{Common: ui.Common{Key: "kind", Role: "views.cell", Min: w(10), Max: w(10)}, Text: kit.Humanize(r.kind), Lines: 1},
			ui.Text{Common: ui.Common{Key: "at", Role: "views.cell", Min: w(9), Max: w(9)}, Text: kit.Ago(r.pin.CreatedAt.Time, c.Store.Now()) + " ago", Lines: 1},
		}})
	}
	return []tern.Element{ui.Col{Common: ui.Common{Key: "pins", Role: "views.grid"}, Gap: ui.GapNone, Children: rows},
		ui.Text{Common: ui.Common{Key: "pn", Role: kit.RoleCaption}, Text: "Order is Multica's sidebar order: J/K move the pin, x unpins."}}
}

func (v *View) openPin(c *app.Ctx) {
	rs, _ := pinRows(c)
	for _, r := range rs {
		if r.pin.ID != v.cursor {
			continue
		}
		switch r.kind {
		case "issue":
			c.Navigate("list", r.pin.ItemID)
		case "project":
			c.Navigate("list", "project:"+r.pin.ItemID)
		case "view":
			views, _ := c.Store.Views()
			for i := range views {
				if views[i].ID == r.pin.ItemID {
					list.ApplyView(c, list.TargetFor(&views[i]), list.SavedRef(r.pin.ItemID))
				}
			}
		}
	}
}

func (v *View) pinKey(c *app.Ctx, k tern.Key) bool {
	rs, _ := pinRows(c)
	ids := make([]string, len(rs))
	for i, r := range rs {
		ids[i] = r.pin.ID
	}
	cur := cursorIndex(ids, v.cursor)
	switch {
	case k.Name == "j" && k.Shift, k.Name == "k" && k.Shift:
		delta := 1
		if k.Name == "k" {
			delta = -1
		}
		next, ok := movePin(ids, cur, delta)
		if !ok {
			return true
		}
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			if err := c.Store.ReorderPins(ctx, next); err != nil {
				c.Errorf("Reorder failed: %v", err)
			}
		}()
	case k.Name == "j" || k.Name == "down":
		if len(ids) > 0 {
			v.cursor = ids[kitMove(cur+1, len(ids))]
		}
	case k.Name == "k" || k.Name == "up":
		if len(ids) > 0 {
			v.cursor = ids[kitMove(cur-1, len(ids))]
		}
	case k.Name == "enter":
		v.openPin(c)
	case k.Name == "x" || k.Name == "delete":
		if len(rs) == 0 {
			return true
		}
		p := rs[cur].pin
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			if err := c.Store.UnpinServer(ctx, p.ItemType, p.ItemID); err != nil {
				c.Errorf("Unpin failed: %v", err)
				return
			}
			c.Toast("Unpinned", "success")
		}()
	default:
		return false
	}
	return true
}

func kitMove(i, n int) int {
	if i >= n {
		i = n - 1
	}
	if i < 0 {
		i = 0
	}
	return i
}

// ---- keys, overlay, hints ----

// Key implements app.View.
func (v *View) Key(c *app.Ctx, k tern.Key) bool {
	defer c.Redraw()
	switch {
	case v.conf != nil:
		if k.Name == "enter" {
			run := v.conf.run
			v.conf = nil
			run()
		} else if k.Name == "escape" {
			v.conf = nil
		}
		return true
	case v.copyText != "":
		if k.Name == "escape" || k.Name == "enter" {
			v.copyText = ""
		}
		return true
	case v.prompt != nil:
		switch v.prompt.Key(k) {
		case kit.Cancelled:
			v.prompt = nil
		case kit.Submitted:
			name := strings.TrimSpace(v.prompt.String())
			if name == "" {
				v.pErr = "Give the view a name."
				return true
			}
			sv := v.target
			v.prompt = nil
			id, rev := sv.ID, sv.Revision
			v.write(c, "Renamed to “"+name+"”", func(ctx context.Context) error {
				_, err := c.Store.UpdateView(ctx, id, api.UpdateViewRequest{Name: &name, ExpectedRevision: rev})
				return err
			})
		}
		return true
	case v.pick.Open():
		if v.pick.Key(k) == kit.PickChosen {
			got := v.pick.Chosen()
			v.pick = nil
			if len(got) == 1 {
				v.menuPicked(c, got[0])
			}
		}
		return true
	}
	if k.Name == "t" {
		for i, t := range tabs {
			if t.ID == v.tab {
				v.tab, v.cursor = tabs[(i+1)%len(tabs)].ID, ""
				break
			}
		}
		return true
	}
	if v.tab == "pins" {
		return v.pinKey(c, k)
	}
	es, _ := entries(c, v.tab)
	refs := make([]string, len(es))
	for i, e := range es {
		refs[i] = e.ref
	}
	cur := cursorIndex(refs, v.cursor)
	switch k.Name {
	case "j", "down":
		if len(refs) > 0 {
			v.cursor = refs[kitMove(cur+1, len(refs))]
		}
	case "k", "up":
		if len(refs) > 0 {
			v.cursor = refs[kitMove(cur-1, len(refs))]
		}
	case "enter":
		v.apply(c, es)
	case "s":
		if len(es) > 0 {
			v.toggleStar(c, es[cur].ref)
		}
	case ".":
		if len(es) > 0 && es[cur].view != nil {
			v.togglePin(c, es[cur].view)
		}
	case "m":
		if len(es) > 0 && es[cur].view != nil {
			v.openMenu(c, es[cur].view)
		}
	default:
		return false
	}
	return true
}

// Overlay implements app.View.
func (v *View) Overlay(c *app.Ctx, sz app.Size) tern.Element {
	sheet := func(key, head string, kids []tern.Element) tern.Element {
		o := ui.Overlay{Common: ui.Common{Key: key}, Modal: true, Head: ui.T(head), Size: ui.SizeMD, Children: kids}
		if sz.Density == app.Compact {
			o.Side, o.SizeFrac, o.Size = ui.SideBottom, 0.5, ""
		}
		return o
	}
	switch {
	case v.pick.Open():
		return v.pick.Overlay()
	case v.conf != nil:
		return sheet("confirm", v.conf.title, []tern.Element{ui.Text{Common: ui.Common{Key: "t"}, Text: v.conf.text}, kit.Legend(v.Hints(c))})
	case v.copyText != "":
		f := ui.Field{Text: v.copyText, Readonly: true, Buttons: []ui.FieldButton{{Act: "copy", Text: "Copy", Icon: "copy"}}}
		return sheet("copy", "Link", []tern.Element{ui.Input{Common: ui.Common{Key: "l"}, Field: f}, kit.Legend(v.Hints(c))})
	case v.prompt != nil:
		kids := []tern.Element{v.prompt.Node("name", "View name")}
		if v.pErr != "" {
			kids = append(kids, ui.Text{Common: ui.Common{Key: "e"}, Spans: []ui.Span{kit.Sp(v.pErr, "error")}})
		}
		return sheet("rename", "Rename view", append(kids, kit.Legend(v.Hints(c))))
	}
	return nil
}

// Hints implements app.View.
func (v *View) Hints(c *app.Ctx) []app.Hint {
	switch {
	case v.conf != nil:
		return []app.Hint{{Keys: "enter", What: "delete"}, {Keys: "esc", What: "cancel"}}
	case v.copyText != "":
		return []app.Hint{{Keys: "Copy", What: "button copies"}, {Keys: "esc", What: "close"}}
	case v.prompt != nil:
		return []app.Hint{{Keys: "enter", What: "rename"}, {Keys: "esc", What: "cancel"}}
	case v.pick.Open():
		return []app.Hint{{Keys: "↑↓", What: "move"}, {Keys: "enter", What: "pick"}, {Keys: "esc", What: "cancel"}}
	case v.tab == "pins":
		return []app.Hint{{Keys: "j/k", What: "move"}, {Keys: "enter", What: "open"}, {Keys: "J/K", What: "reorder"}, {Keys: "x", What: "unpin"}, {Keys: "t", What: "tab"}}
	}
	h := []app.Hint{{Keys: "j/k", What: "move"}, {Keys: "enter", What: "open"}, {Keys: "s", What: "star"}}
	// Pin and manage act on saved views only; a built-in view under the cursor takes neither.
	es, _ := entries(c, v.tab)
	refs := make([]string, len(es))
	for i, e := range es {
		refs[i] = e.ref
	}
	if cur := cursorIndex(refs, v.cursor); cur < len(es) && es[cur].view != nil {
		h = append(h, app.Hint{Keys: ".", What: "pin"}, app.Hint{Keys: "m", What: "manage"})
	}
	return append(h, app.Hint{Keys: "t", What: "tab"})
}

func plural(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}
