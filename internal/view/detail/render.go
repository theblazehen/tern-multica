package detail

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/stencil-hq/tern-sdk/go/tern"
	"github.com/stencil-hq/tern-sdk/go/tern/ui"

	"github.com/theblazehen/tern-multica/internal/api"
	"github.com/theblazehen/tern-multica/internal/app"
	"github.com/theblazehen/tern-multica/internal/domain"
	"github.com/theblazehen/tern-multica/internal/kit"
)

// failed is a section's error state: a 404 (the resource does not exist for this issue, or a fixture did
// not record it) is a quiet line; anything else is the error card.
func failed(what string, err error) tern.Element {
	if errors.Is(err, api.ErrNotFound) {
		return quiet("unavailable", "No "+what+" available (404).")
	}
	return kit.Failed(what, err)
}

// quiet is a muted caption line (empty states inside sections).
func quiet(key, text string) tern.Element {
	return ui.Text{Common: ui.Common{Key: key, Role: kit.RoleCaption}, Text: text, Wrap: ui.WrapWord}
}

// Render draws the panel the way the web's issue page looks. Normal/Wide: a reading column (breadcrumb,
// large title, description, sub-issues, Activity with comment cards and the composer docked under it)
// beside a fixed-width side panel (Properties, relations, pull requests, deliverables, execution log,
// subscribers, metadata). Compact: one column with a section jump row; the composer ends the column.
func (p *Panel) Render(c *app.Ctx, sz app.Size) tern.Element {
	if p.ref == "" {
		return kit.Empty("No issue selected", "Pick an issue to see its fields, description, comments and runs.")
	}
	v, ok := p.load(c)
	if !ok {
		if v.st.Err != nil {
			return kit.Failed("issue "+p.ref, v.st.Err)
		}
		return kit.Loading("issue " + p.ref)
	}
	// Warm what the editors read but the page may not render, so the first status picker already has the
	// workflow steps (order, "hands off") and the first assignee picker its squads.
	c.Store.Workflows()
	c.Store.Squads()
	p.sz = sz
	if sz.Density == app.Compact && !p.folded {
		p.folded = true
		for _, s := range compactFolded {
			p.collapsed[s] = true
		}
	}
	panes := layout(sz.Density)
	p.order = p.order[:0]
	for _, pn := range panes {
		p.order = append(p.order, pn...)
	}
	if !slices.Contains(p.order, p.focus) {
		p.focus = p.order[0]
	}
	// the cursor marks drawn during this render read the previous render's items (same ids, same order)
	p.prev, p.items = p.items, map[string][]item{}
	first := len(p.prev) == 0

	var out tern.Element
	if len(panes) == 1 {
		kids := []tern.Element{p.head(c, v, sz), p.jumpRow(c, v)}
		for _, id := range panes[0] {
			if el := p.section(c, v, id, sz); el != nil {
				kids = append(kids, el)
			}
		}
		kids = append(kids, p.composerBox(c, v, sz), p.createdLine(v))
		out = ui.Col{Common: ui.Common{Key: "issue-" + v.is.ID, Role: "mc.dt.page"}, Gap: ui.GapSM, Children: kids}
	} else {
		main := []tern.Element{p.head(c, v, sz)}
		for _, id := range panes[0] {
			if el := p.section(c, v, id, sz); el != nil {
				main = append(main, el)
			}
		}
		main = append(main, p.composerBox(c, v, sz))
		var side []tern.Element
		for _, id := range panes[1] {
			if el := p.section(c, v, id, sz); el != nil {
				side = append(side, el)
			}
		}
		side = append(side, p.createdLine(v))
		sideW, mainMax := 40.0, 112.0 // the web's 320 px properties panel; its reading column caps at ~896 px
		if sz.Density == app.Wide {
			sideW = 44
		}
		out = ui.Row{Common: ui.Common{Key: "issue-" + v.is.ID, Role: "mc.dt.page"}, Gap: ui.GapLG, Align: ui.AlignStart, Justify: ui.JustifyBetween, Children: []tern.Element{
			ui.Col{Common: ui.Common{Key: "main", Role: "mc.dt.main", Grow: 1, Basis: ui.BasisFrac(0), Max: &ui.Bounds{W: ui.Ch(mainMax)}}, Gap: ui.GapLG, Children: main},
			ui.Col{Common: ui.Common{Key: "side", Role: "mc.dt.side", Min: &ui.Bounds{W: ui.Ch(sideW)}, Max: &ui.Bounds{W: ui.Ch(sideW)}}, Gap: ui.GapNone, Children: side},
		}}
	}
	if first && len(p.items) > 0 {
		c.Redraw() // draw the keyboard cursor, which needs one render's items
	}
	return out
}

// head is the breadcrumb (project › identifier, live/demo markers) over the large title. A host that
// draws its own page header (SetEmbeddedHeader) keeps only the back button and the markers.
func (p *Panel) head(c *app.Ctx, v view, sz app.Size) tern.Element {
	is := &v.is
	var crumb []tern.Element
	if len(p.history) > 0 {
		prev := p.history[len(p.history)-1]
		crumb = append(crumb, ui.Button{Common: ui.Common{Key: "back", Title: "Back to " + prev + " (backspace)", OnClick: func(*tern.Action) { p.back(c) }},
			Text: prev, Icon: "arrow-left", Variant: ui.ButtonQuiet, Size: ui.SizeSM})
	}
	if !p.embedded {
		if pr := v.q.Projects[is.Project()]; pr != nil {
			crumb = append(crumb, ui.Icon{Common: ui.Common{Key: "pi", Role: "mc.dt.crumbicon"}, Name: "folder"},
				ui.Text{Common: ui.Common{Key: "proj", Role: kit.RoleCaption, Title: "Project (P)", OnClick: func(*tern.Action) { p.editProject(c); c.Redraw() }}, Text: pr.Title, Lines: 1, Truncate: ui.TruncateEnd},
				ui.Icon{Common: ui.Common{Key: "sep", Role: "mc.dt.crumbicon"}, Name: "chev-r"})
		}
		crumb = append(crumb, ui.Text{Common: ui.Common{Key: "ident", Role: "mc.dt.ident"}, Text: is.Identifier, Lines: 1})
	}
	end := []tern.Element{}
	if v.q.Running[is.ID] {
		live := ui.Row{Common: ui.Common{Key: "live", Role: "mc.dt.live", Title: "An agent is working on it"}, Gap: ui.GapXS, Align: ui.AlignCenter, Children: []tern.Element{
			el2("dot", "mc-live", ""), ui.Text{Common: ui.Common{Key: "t", Role: kit.RoleCaption}, Text: "Working", Lines: 1}}}
		if len(crumb) > 0 {
			crumb = append(crumb, live)
		} else {
			end = append(end, live)
		}
	}
	if is.Synthetic {
		end = append(end, kit.Badge("syn", "demo", ui.ToneWarning))
	}
	if v.st.Loading {
		end = append(end, ui.Spinner{Common: ui.Common{Key: "spin"}})
	}
	role := kit.RoleDisplay
	if sz.Density == app.Compact {
		role = kit.RoleTitle
	}
	title := ui.Text{Common: ui.Common{Key: "title", Role: role, Title: "Rename (t)", OnClick: func(*tern.Action) { p.editTitle(c); c.Redraw() }}, Text: is.Title, Wrap: ui.WrapWord}
	if len(crumb) == 0 { // embedded with nothing to show above the title: the markers sit beside it
		if len(end) == 0 {
			return ui.Col{Common: ui.Common{Key: "head", Role: "mc.dt.head"}, Children: []tern.Element{title}}
		}
		title.Grow, title.Basis = 1, ui.BasisFrac(0)
		return ui.Row{Common: ui.Common{Key: "head", Role: "mc.dt.head"}, Gap: ui.GapSM, Align: ui.AlignStart, Children: []tern.Element{
			title, ui.Row{Common: ui.Common{Key: "end", Role: "mc.dt.marks"}, Gap: ui.GapSM, Align: ui.AlignCenter, Children: end}}}
	}
	crumb = append(crumb, ui.Row{Common: ui.Common{Key: "end", Grow: 1}, Gap: ui.GapSM, Align: ui.AlignCenter, Justify: ui.JustifyEnd, Children: end})
	return ui.Col{Common: ui.Common{Key: "head", Role: "mc.dt.head"}, Gap: ui.GapSM, Children: []tern.Element{
		ui.Row{Common: ui.Common{Key: "crumb", Role: "mc.dt.crumb"}, Gap: ui.GapXS, Align: ui.AlignCenter, Children: crumb}, title}}
}

// SetEmbeddedHeader tells the panel its host draws the page header (project › identifier) above it: the
// panel then skips its own breadcrumb and keeps the title, markers and everything below. Hosts call it
// through an interface assertion (interface{ SetEmbeddedHeader(bool) }).
func (p *Panel) SetEmbeddedHeader(on bool) { p.embedded = on }

func priorityName(pr domain.Priority) string { return kit.PriorityName(pr) }

func shortID(id string) string {
	if len(id) > 8 {
		return id[len(id)-8:]
	}
	return id
}

// ---- section frame, rows, cursor ----

// section renders one section, registering its selectable items.
func (p *Panel) section(c *app.Ctx, v view, id string, sz app.Size) tern.Element {
	var (
		kids  []tern.Element
		items []item
		count string
		end   []tern.Element
	)
	switch id {
	case secProps:
		kids, items = p.renderProps(c, v)
	case secDesc:
		kids, items = p.renderDesc(c, v)
	case secSubs:
		kids, items, count, end = p.renderSubs(c, v, sz)
	case secRel:
		kids, items, count = p.renderRelations(c, v)
	case secPRs:
		kids, items, count = p.renderPRs(c, v)
	case secActivity:
		kids, items, count, end = p.renderActivity(c, v, sz)
	case secRuns:
		kids, items, count, end = p.renderRuns(c, v)
	case secFiles:
		kids, items, count = p.renderFiles(c, v)
	case secPeople:
		kids, items, count = p.renderPeople(c, v)
	case secMeta:
		kids, items = p.renderMeta(c, v)
	}
	p.items[id] = items
	single := sz.Density == app.Compact
	if !single && (id == secDesc || (id == secSubs && count == "")) {
		// the web shows the description bare and, with no sub-issues, only "Add sub-issues"
		return ui.Col{Common: ui.Common{Key: "sec-" + id, Role: "mc.dt.bare"}, Gap: ui.GapSM, Children: kids}
	}
	main := !single && (id == secSubs || id == secActivity)
	return p.block(c, id, sectionTitle[id], count, end, !main, main, kids)
}

// block is a section the web way: a title row (title, a small chevron when it folds, a muted count and
// controls at the end) over its body; a folded section keeps only the title row. big = a reading-column
// title ("Activity"); otherwise the side panel's smaller semibold title.
func (p *Panel) block(c *app.Ctx, id, title, count string, end []tern.Element, foldable, big bool, body []tern.Element) tern.Element {
	folded := foldable && p.collapsed[id]
	role := "mc.dt.sechead"
	if big {
		role = kit.RoleHeading
	}
	head := []tern.Element{ui.Text{Common: ui.Common{Key: "t", Role: role}, Text: title, Lines: 1}}
	if count != "" {
		head = append(head, ui.Text{Common: ui.Common{Key: "n", Role: kit.RoleCaption}, Text: count, Lines: 1})
	}
	if foldable {
		chev := ui.IconChev
		if folded {
			chev = ui.IconChevR
		}
		head = append(head, ui.Icon{Common: ui.Common{Key: "chev", Role: "mc.dt.chev"}, Name: chev})
	}
	head = append(head, ui.Row{Common: ui.Common{Key: "end", Grow: 1}, Gap: ui.GapXS, Align: ui.AlignCenter, Justify: ui.JustifyEnd, Children: end})
	hr := ui.Row{Common: ui.Common{Key: "head", Role: kit.RoleSection + ".head"}, Gap: ui.GapSM, Align: ui.AlignCenter, Children: head}
	if foldable {
		hr.Title = "Fold (z)"
		hr.OnClick = func(*tern.Action) { p.collapsed[id] = !p.collapsed[id]; p.focus = id; c.Redraw() }
	}
	kids := []tern.Element{hr}
	if !folded {
		kids = append(kids, ui.Col{Common: ui.Common{Key: "body", Role: "mc.dt.secbody"}, Gap: ui.GapNone, Children: body})
	}
	sec := ui.Col{Common: ui.Common{Key: "sec-" + id, Role: kit.RoleSection}, Gap: ui.GapNone, Children: kids}
	if folded {
		sec.Mark = "folded"
	}
	return sec
}

// curID is the id of the selected item of a section ("" when none): the latest items, or while a render
// is building them, the previous render's.
func (p *Panel) curID(sec string) string {
	it, ok := p.items[sec]
	if !ok {
		it = p.prev[sec]
	}
	if len(it) == 0 {
		return ""
	}
	return it[clampMove(p.cur[sec], len(it), 0)].id
}

// isCur reports whether id is the keyboard cursor (the selected item of the focused section).
// The cursor shows once the panel has had a key (a host's reading pane that never gets keys shows none).
func (p *Panel) isCur(sec, id string) bool { return p.active && p.focus == sec && p.curID(sec) == id }

// click selects an item with the pointer and runs its action (one click acts, as on the web).
func (p *Panel) click(c *app.Ctx, sec, id string) {
	if p.st.top() != nil { // a modal owns the pointer (a double click's second press, a stale event)
		return
	}
	for i, it := range p.items[sec] {
		if it.id == id {
			p.focus, p.cur[sec] = sec, i
			if it.act != nil {
				it.act(c)
			}
			return
		}
	}
}

// row is one selectable line of a section: the web's hover fill; the keyboard cursor draws a 1 px ring.
func (p *Panel) row(c *app.Ctx, sec, id, title string, kids ...tern.Element) ui.Row {
	r := ui.Row{Common: ui.Common{Key: id, Role: kit.RoleRow, Title: title, OnClick: func(*tern.Action) { p.click(c, sec, id); c.Redraw() }},
		Gap: ui.GapSM, Align: ui.AlignCenter, Children: kids}
	if p.isCur(sec, id) {
		r.Mark = kit.MarkCursor
	}
	return r
}

// addRow is the web's quiet "+ Add …" line.
func (p *Panel) addRow(c *app.Ctx, sec, id, text string) tern.Element {
	r := p.row(c, sec, id, "", ui.Icon{Common: ui.Common{Key: "i", Role: "mc.dt.addicon"}, Name: "plus"},
		ui.Text{Common: ui.Common{Key: "t", Role: "mc.dt.add"}, Text: text, Lines: 1})
	r.Role = "mc.dt.addrow"
	return r
}

// grow is a row's main text: takes the room left, one line, cut at the end.
func grow(key, text string) tern.Element {
	return ui.Text{Common: ui.Common{Key: key, Grow: 1, Basis: ui.BasisFrac(0), Title: text}, Text: text, Lines: 1, Truncate: ui.TruncateEnd}
}

func caption(key, text string) tern.Element {
	return ui.Text{Common: ui.Common{Key: key, Role: kit.RoleCaption}, Text: text, Lines: 1}
}

// el2 is a bare classed span (live dot and similar CSS-drawn marks).
func el2(key, class, title string) tern.Element {
	return elSpan{key: key, class: class, title: title}.el()
}

// createdLine is the web's closing caption of the side panel: "Created by Maya Chen · Oct 11".
func (p *Panel) createdLine(v view) tern.Element {
	creator := v.q.ActorName(v.is.CreatorType, v.is.CreatorID)
	if creator == "" {
		creator = kit.Humanize(v.is.CreatorType)
	}
	sp := []ui.Span{kit.Muted("Created by "), kit.Sp(creator, ""), kit.Muted(" · " + shortDate(v.is.CreatedAt, v))}
	if !v.is.UpdatedAt.IsZero() {
		sp = append(sp, kit.Muted(" · updated "+ago(v.is.UpdatedAt.Time, v.now)))
	}
	return ui.Text{Common: ui.Common{Key: "created", Role: "mc.dt.created", Title: v.is.CreatedAt.Format("2006-01-02 15:04")}, Spans: sp, Wrap: ui.WrapWord}
}

// shortDate is "Oct 11" (with the year when it is not this year).
func shortDate(t domain.Time, v view) string {
	if t.IsZero() {
		return "—"
	}
	if t.Year() != v.now.Year() {
		return t.Format("Jan 2, 2006")
	}
	return t.Format("Jan 2")
}

// jumpRow is the compact column's section jump: one chip per section (with its count); a chip opens its
// section and folds the others so it sits right here, in view.
func (p *Panel) jumpRow(c *app.Ctx, v view) tern.Element {
	chip := func(key, label, title string, on bool, do func()) tern.Element {
		t := ui.Text{Common: ui.Common{Key: key, Role: "mc.dt.jumpchip", Title: title, OnClick: func(*tern.Action) { do(); c.Redraw() }}, Text: label, Lines: 1}
		if on {
			t.Mark = "on"
		}
		return t
	}
	chips := []tern.Element{chip("j-all", "All", "Every section (the compact defaults)", !p.jumped, p.unjump)}
	for _, id := range p.order {
		label := jumpLabel[id]
		if label == "" {
			continue
		}
		id := id
		chips = append(chips, chip("j-"+id, label, "Show only "+sectionTitle[id]+" (g)", p.jumped && p.focus == id, func() { p.jump(id) }))
	}
	return ui.Row{Common: ui.Common{Key: "jump", Role: "mc.dt.jump"}, Gap: ui.GapXS, Align: ui.AlignCenter, Wrap: true, Children: chips}
}

var jumpLabel = map[string]string{secSubs: "Sub-issues", secRel: "Relations", secPRs: "PRs", secFiles: "Files", secRuns: "Runs", secActivity: "Activity"}

// jump focuses a section; in the compact column it also folds every other section so the chosen one
// sits right under the jump row (Tern cannot scroll a node into view).
func (p *Panel) jump(sec string) {
	p.setFocus(sec)
	if p.sz.Density != app.Compact {
		return
	}
	for _, s := range p.order {
		p.collapsed[s] = s != sec
	}
	p.jumped = true
}

// unjump restores the compact defaults (every section open but the long tail).
func (p *Panel) unjump() {
	for _, s := range p.order {
		p.collapsed[s] = slices.Contains(compactFolded, s)
	}
	p.jumped = false
}

// ---- properties ----

func (p *Panel) renderProps(c *app.Ctx, v view) ([]tern.Element, []item) {
	is := &v.is
	var rows []tern.Element
	var items []item
	add := func(id, label, title string, act func(*app.Ctx), value ...tern.Element) {
		items = append(items, item{id: id, act: act})
		var click func(*tern.Action)
		if act != nil {
			click = func(*tern.Action) { p.click(c, secProps, id); c.Redraw() }
		}
		r := kit.PropertyRow(id, label, click, value...).(ui.Row)
		r.Title = title
		if p.isCur(secProps, id) {
			r.Mark = kit.MarkCursor
		}
		rows = append(rows, r)
	}
	muted := func(text string) tern.Element { return kit.ValueText("v", text, true) }
	add("status", "Status", "Status (s)", p.editStatus, inline(kit.IssueStatusIcon(v.q, is, ui.SizeSM, v.q.Running[is.ID]), kit.ValueText("v", kit.StatusName(v.q, is), false)))
	add("priority", "Priority", "Priority (p or !)", p.editPriority, inline(kit.PriorityIcon(is.Priority, ui.SizeSM), kit.ValueText("v", priorityName(is.Priority), is.Priority == "" || is.Priority == domain.PriorityNone)))
	if typ, id := is.Assignee(); typ != "" {
		name := v.q.ActorName(typ, id)
		if name == "" {
			name = kit.Humanize(typ) + " " + shortID(id)
		}
		val := []tern.Element{kit.Avatar(name, typ, ui.SizeSM), kit.ValueText("v", name, false)}
		if v.q.Running[is.ID] {
			val = append(val, kit.Chip("Working", "sparkle"))
		}
		add("assignee", "Assignee", "Assignee (a)", p.editAssignee, inline(val...))
	} else {
		add("assignee", "Assignee", "Assignee (a)", p.editAssignee, ui.Icon{Common: ui.Common{Key: "i", Role: "mc.dt.valicon"}, Name: "user"}, muted("Unassigned"))
	}
	if pr := v.q.Projects[is.Project()]; pr != nil {
		add("project", "Project", "Project (P)", p.editProject, inline(ui.Icon{Common: ui.Common{Key: "i", Role: "mc.dt.valicon"}, Name: "folder"}, kit.ValueText("v", pr.Title, false)))
	} else {
		add("project", "Project", "Project (P)", p.editProject, inline(ui.Icon{Common: ui.Common{Key: "i", Role: "mc.dt.valicon"}, Name: "folder"}, muted("No project")))
	}
	if ls := kit.IssueLabels(is); len(ls) > 0 {
		add("labels", "Labels", "Labels (l)", p.editLabels, kit.LabelChips(ls, 0)...)
	} else {
		add("labels", "Labels", "Labels (l)", p.editLabels, ui.Icon{Common: ui.Common{Key: "i", Role: "mc.dt.valicon"}, Name: "tag"}, muted("Add labels"))
	}
	if pid := is.Parent(); pid != "" {
		if pi, _ := c.Store.Issue(pid); pi.ID != "" {
			add("parent", "Parent", "Parent issue (e)", p.editParent, inline(kit.IssueStatusIcon(v.q, &pi, ui.SizeXS, false), caption("id", pi.Identifier), kit.ValueText("v", pi.Title, false)))
		} else {
			add("parent", "Parent", "Parent issue (e)", p.editParent, caption("id", shortID(pid)))
		}
		st := muted("No stage")
		if is.Stage != nil {
			st = kit.ValueText("v", "Stage "+strconv.Itoa(*is.Stage), false)
		}
		add("stage", "Stage", "Stage among the parent's sub-issues", p.editStage, st)
	} else {
		add("parent", "Parent", "Parent issue (e)", p.editParent, muted("None"))
	}
	add("start", "Start date", "Start date (e)", func(c *app.Ctx) { p.editDate(c, "start") }, dateValue(is.StartDate, v, false))
	add("due", "Due date", "Due date (d)", func(c *app.Ctx) { p.editDate(c, "due") }, dateValue(is.DueDate, v, !is.Category().Closed()))
	defs, _ := c.Store.Properties()
	defs = slices.Clone(defs)
	sort.SliceStable(defs, func(i, j int) bool { return defs[i].Position < defs[j].Position })
	for i := range defs {
		def := defs[i]
		if def.Archived || !def.ArchivedAt.IsZero() {
			continue
		}
		text := propDisplay(v.q, &def, is.Properties[def.ID])
		val := kit.ValueText("v", text, text == "—")
		if !propKnown(def.Type) {
			add("prop:"+def.ID, def.Name, def.Name+" ("+def.Type+", read-only here)", func(c *app.Ctx) {
				c.Toast(def.Name+": property type "+def.Type+" is not editable here", "warning")
			}, val, caption("ro", "read-only"))
			continue
		}
		add("prop:"+def.ID, def.Name, def.Name, func(c *app.Ctx) { p.editProperty(c, def) }, val)
	}
	// properties set on the issue whose definition is unknown (archived or newer kinds): read-only
	keys := make([]string, 0, len(is.Properties))
	for k := range is.Properties {
		if !slices.ContainsFunc(defs, func(d domain.PropertyDef) bool { return d.ID == k }) {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	for _, k := range keys {
		add("prop:"+k, "Property "+shortID(k), "No definition: read-only", nil, kit.ValueText("v", kit.Trunc(string(is.Properties[k]), 40), false), caption("ro", "read-only"))
	}
	return rows, items
}

// dateValue is a date property value: "Dec 8" (year when not this year), red when overdue, muted "None".
func dateValue(t domain.Time, v view, overdue bool) tern.Element {
	if t.IsZero() {
		return ui.Row{Common: ui.Common{Key: "d"}, Gap: ui.GapSM, Align: ui.AlignCenter, Children: []tern.Element{
			ui.Icon{Common: ui.Common{Key: "i", Role: "mc.dt.valicon"}, Name: "clock"}, kit.ValueText("v", "None", true)}}
	}
	f := "Jan 2"
	if t.Year() != v.now.Year() {
		f = "Jan 2, 2006"
	}
	style := ""
	if overdue && t.Format("2006-01-02") < v.q.Today() {
		style = "error"
	}
	return ui.Row{Common: ui.Common{Key: "d"}, Gap: ui.GapSM, Align: ui.AlignCenter, Children: []tern.Element{
		ui.Icon{Common: ui.Common{Key: "i", Role: "mc.dt.valicon"}, Name: "clock"},
		ui.Text{Common: ui.Common{Key: "v", Title: t.Format("Monday 2006-01-02")}, Spans: []ui.Span{kit.Sp(t.Format(f), style)}, Lines: 1}}}
}

// ---- description ----

func (p *Panel) renderDesc(c *app.Ctx, v view) ([]tern.Element, []item) {
	items := []item{{id: "edit-desc", act: p.editDescription}}
	var kids []tern.Element
	if d := strings.TrimSpace(v.is.Desc()); d != "" {
		kids = append(kids, ui.Md{Common: ui.Common{Key: "md", Role: "mc.dt.prose"}, Text: webMarkdown(d)})
	} else {
		kids = append(kids, ui.Text{Common: ui.Common{Key: "none", Role: "mc.dt.placeholder", OnClick: func(*tern.Action) { p.editDescription(c); c.Redraw() }},
			Text: "Add description…"})
	}
	tools := []tern.Element{}
	if len(v.is.Reactions) > 0 {
		tools = append(tools, reactionChips("react", issueReactions(v.is.Reactions))...)
	}
	tools = append(tools, ui.Button{Common: ui.Common{Key: "edit", Title: "Edit the description (D)", OnClick: func(*tern.Action) { p.click(c, secDesc, "edit-desc"); c.Redraw() }},
		Text: "Edit", Icon: "pen", Keys: []string{"D"}, Variant: ui.ButtonQuiet, Size: ui.SizeSM, On: p.isCur(secDesc, "edit-desc")})
	kids = append(kids, ui.Row{Common: ui.Common{Key: "tools", Role: "mc.dt.tools"}, Gap: ui.GapXS, Align: ui.AlignCenter, Wrap: true, Children: tools})
	return kids, items
}

func issueReactions(rs []domain.IssueReaction) []ui.Reaction {
	var order []string
	n := map[string]int{}
	for _, r := range rs {
		if n[r.Emoji] == 0 {
			order = append(order, r.Emoji)
		}
		n[r.Emoji]++
	}
	out := make([]ui.Reaction, len(order))
	for i, e := range order {
		out[i] = ui.Reaction{Text: e, Count: n[e]}
	}
	return out
}

func commentReactions(rs []domain.Reaction, me string) []ui.Reaction {
	var order []string
	n := map[string]int{}
	mine := map[string]bool{}
	for _, r := range rs {
		if n[r.Emoji] == 0 {
			order = append(order, r.Emoji)
		}
		n[r.Emoji]++
		if r.ActorID == me {
			mine[r.Emoji] = true
		}
	}
	out := make([]ui.Reaction, len(order))
	for i, e := range order {
		out[i] = ui.Reaction{Text: e, Count: n[e], On: mine[e]}
	}
	return out
}

// reactionChips are the web's reaction pills (emoji + count; the viewer's own reaction highlighted).
func reactionChips(key string, rs []ui.Reaction) []tern.Element {
	out := make([]tern.Element, 0, len(rs))
	for i, r := range rs {
		cls := "mc-dt-react"
		if r.On {
			cls += " on"
		}
		out = append(out, elSpan{key: key + strconv.Itoa(i), class: cls, text: r.Text + " " + strconv.Itoa(r.Count)}.el())
	}
	return out
}

// ---- sub-issues ----

func (p *Panel) renderSubs(c *app.Ctx, v view, sz app.Size) ([]tern.Element, []item, string, []tern.Element) {
	kids, st := c.Store.Children(v.is.ID)
	var out []tern.Element
	var items []item
	if !st.Loaded && st.Err == nil {
		return []tern.Element{kit.Loading("sub-issues")}, nil, "", nil
	}
	if st.Err != nil && len(kids) == 0 {
		return []tern.Element{failed("sub-issues", st.Err)}, nil, "", nil
	}
	groups, done, total := groupChildren(v.q, kids)
	count := ""
	var end []tern.Element
	if total > 0 {
		count = strconv.Itoa(total)
		end = append(end, kit.ProgressChip(done, total))
	}
	variant := kit.VariantCompact
	if sz.Density == app.Wide {
		variant = kit.VariantNormal
	}
	staged := len(groups) > 1 || (len(groups) == 1 && groups[0].Stage != 0)
	for _, g := range groups {
		if staged {
			name := "No stage"
			if g.Stage != 0 {
				name = "Stage " + strconv.Itoa(g.Stage)
			}
			out = append(out, ui.Text{Common: ui.Common{Key: "stage" + strconv.Itoa(g.Stage), Role: "mc.dt.substage"},
				Spans: []ui.Span{kit.Sp(name, ""), kit.Muted(fmt.Sprintf("  %d/%d", g.Done, g.Total))}, Lines: 1})
		}
		for _, ch := range g.Issues {
			ch := ch
			items = append(items, item{id: ch.Identifier, act: func(c *app.Ctx) { p.drill(c, ch.Identifier) }})
			out = append(out, kit.IssueLine(v.q, &ch, v.now, kit.LineOpts{Variant: variant, ShowStatus: true, Running: v.q.Running[ch.ID],
				Cursor: p.isCur(secSubs, ch.Identifier), OnClick: func(*tern.Action) { p.click(c, secSubs, ch.Identifier); c.Redraw() }}))
		}
	}
	items = append(items, item{id: "new-sub", act: p.newSubIssue})
	label := "Add sub-issue"
	if total == 0 {
		label = "Add sub-issues"
	}
	out = append(out, p.addRow(c, secSubs, "new-sub", label))
	return out, items, count, end
}

// ---- relations ----

func (p *Panel) renderRelations(c *app.Ctx, v view) ([]tern.Element, []item, string) {
	is := &v.is
	var out []tern.Element
	var items []item
	n := 0
	block := func(title, key string, refs []domain.IssueBlocker, remove func(c *app.Ctx, ref domain.IssueBlocker)) {
		if len(refs) == 0 {
			return
		}
		out = append(out, ui.Text{Common: ui.Common{Key: key + "-h", Role: "mc.dt.substage"}, Text: title, Lines: 1})
		for _, r := range refs {
			r := r
			id := key + ":" + r.ID
			var rm func(*app.Ctx)
			if remove != nil {
				rm = func(c *app.Ctx) { remove(c, r) }
			}
			items = append(items, item{id: id, act: func(c *app.Ctx) { p.relationMenu(c, r.IssueRef, rm) }})
			cat := (&domain.Issue{Status: r.Status}).Category()
			if r.Closed && cat != domain.CategoryCancelled {
				cat = domain.CategoryDone
			}
			kids := []tern.Element{kit.StatusIcon(cat, ui.SizeXS), caption("id", r.Identifier), grow("t", r.Title)}
			if r.Via != "" && r.Via != "direct" {
				kids = append(kids, caption("via", "via "+r.Via))
			}
			out = append(out, p.row(c, secRel, id, r.Identifier+" "+r.Title, kids...))
			n++
		}
	}
	block("Blocked by", "blocked", is.BlockedBy, p.removeBlocker)
	if is.Blocking != nil {
		block("Blocking", "blocking", *is.Blocking, p.removeBlocking)
	}
	if is.DuplicateOf != nil {
		block("Duplicate of", "dupof", []domain.IssueBlocker{{IssueRef: *is.DuplicateOf}}, func(c *app.Ctx, _ domain.IssueBlocker) { p.unmarkDuplicate(c) })
	}
	if dups := p.duplicates(c, v); len(dups) > 0 {
		refs := make([]domain.IssueBlocker, len(dups))
		for i, d := range dups {
			refs[i] = domain.IssueBlocker{IssueRef: domain.IssueRef{ID: d.ID, Identifier: d.Identifier, Title: d.Title, Status: d.Status}, Closed: d.Category().Closed()}
		}
		block("Duplicates", "dups", refs, p.unmarkDuplicateOf)
	}
	items = append(items, item{id: "add-rel", act: p.addRelationMenu})
	out = append(out, p.addRow(c, secRel, "add-rel", "Add relation"))
	count := ""
	if n > 0 {
		count = strconv.Itoa(n)
	}
	return out, items, count
}

// addRelationMenu asks which relation to add (the web's "Add relation" menu).
func (p *Panel) addRelationMenu(c *app.Ctx) {
	p.st.push(newChoice(&p.st, "Add relation", "", "", []option{
		{ID: "add-blocked", Label: "Blocked by…", Detail: "an issue this one waits for"},
		{ID: "add-blocking", Label: "Blocking…", Detail: "an issue that waits for this one"},
		{ID: "mark-dup", Label: "Duplicate of…", Detail: "cancels this issue"},
		{ID: "cancel", Label: "Cancel"},
	}, func(id string) {
		if id != "cancel" {
			p.addRelation(c, id)
		}
	}))
}

// ---- pull requests ----

func (p *Panel) renderPRs(c *app.Ctx, v view) ([]tern.Element, []item, string) {
	prs, st := c.Store.PullRequests(v.is.ID)
	var out []tern.Element
	var items []item
	if !st.Loaded {
		if st.Err != nil {
			return []tern.Element{failed("pull requests", st.Err)}, nil, ""
		}
		return []tern.Element{kit.Loading("pull requests")}, nil, ""
	}
	for _, pr := range prs.PullRequests {
		pr := pr
		state, tone := prState(&pr)
		icon := ui.IconName("pull")
		if state == "merged" {
			icon = "merge"
		}
		kids := []tern.Element{ui.Icon{Common: ui.Common{Key: "i", Tone: tone, Title: state}, Name: icon}, caption("n", "#"+strconv.Itoa(pr.Number)), grow("t", pr.Title)}
		if pr.ChecksTotal > 0 {
			ck := strconv.Itoa(pr.ChecksPassed) + "/" + strconv.Itoa(pr.ChecksTotal)
			ic, ct := ui.IconName("check"), ui.ToneSuccess
			switch deref(pr.ChecksConclusion) {
			case "failed":
				ic, ct = "x", ui.ToneError
			case "pending":
				ic, ct = "clock", ui.TonePending
			}
			kids = append(kids, ui.Icon{Common: ui.Common{Key: "ck", Tone: ct, Title: "checks " + ck}, Name: ic}, caption("ckn", ck))
		}
		if pr.Additions+pr.Deletions > 0 {
			kids = append(kids, ui.Text{Common: ui.Common{Key: "diff", Role: kit.RoleCaption}, Spans: []ui.Span{kit.Sp("+"+strconv.Itoa(pr.Additions), "ins"), kit.Sp(" −"+strconv.Itoa(pr.Deletions), "del")}, Lines: 1})
		}
		if m := deref(pr.Mergeable); (m == "conflicting" || m == "dirty") && pr.State == "open" {
			kids = append(kids, kit.Badge("mg", "conflicts", ui.ToneWarning))
		} else {
			kids = append(kids, kit.Badge("st", state, tone))
		}
		r := p.row(c, secPRs, pr.ID, pr.RepoOwner+"/"+pr.RepoName+" · "+pr.HTMLURL, kids...)
		r.Href = pr.HTMLURL
		items = append(items, item{id: pr.ID, act: func(c *app.Ctx) { p.prMenu(c, pr) }})
		out = append(out, r)
	}
	if len(prs.PullRequests) == 0 {
		out = append(out, quiet("none", "No linked pull requests."))
	}
	ac := prs.AutoComplete
	acText := "Auto-complete off"
	if !ac.IssueDisabled && ac.WorkspaceEnabled {
		acText = "Auto-complete on"
		if ac.TargetStatus != "" {
			acText += " → " + v.q.StatusName(ac.TargetStatus)
		}
	}
	if ac.State != "" && ac.State != "none" {
		acText += " (" + strings.ReplaceAll(ac.State, "_", " ") + ")"
	}
	if !ac.WorkspaceEnabled {
		acText = "Auto-complete disabled for the workspace"
	}
	items = append(items, item{id: "link-pr", act: p.linkPR}, item{id: "autocomplete", act: func(c *app.Ctx) { p.toggleAutoComplete(c, prs.AutoComplete) }})
	out = append(out, p.addRow(c, secPRs, "link-pr", "Link pull request"))
	acRow := p.row(c, secPRs, "autocomplete", "Mark the issue done when its PRs merge", ui.Icon{Common: ui.Common{Key: "i", Role: "mc.dt.addicon"}, Name: "merge"},
		ui.Text{Common: ui.Common{Key: "t", Role: "mc.dt.add"}, Text: acText, Lines: 1, Truncate: ui.TruncateEnd})
	acRow.Role = "mc.dt.addrow"
	out = append(out, acRow)
	count := ""
	if n := len(prs.PullRequests); n > 0 {
		count = strconv.Itoa(n)
	}
	return out, items, count
}

// prState is the PR verdict (K/github/pull-request-status.ts precedence: merged > closed > draft > checks
// failing > conflicts > open).
func prState(pr *domain.PullRequest) (string, ui.Tone) {
	switch {
	case pr.State == "merged" || !pr.MergedAt.IsZero():
		return "merged", ui.ToneSuccess
	case pr.State == "closed":
		return "closed", ui.ToneMuted
	case pr.State == "draft":
		return "draft", ui.ToneMuted
	case deref(pr.ChecksConclusion) == "failed":
		return "checks failing", ui.ToneError
	case deref(pr.Mergeable) == "conflicting":
		return "conflicts", ui.ToneWarning
	}
	return pr.State, ui.ToneAccent
}

// ---- execution log: runs (read-only) ----

func (p *Panel) renderRuns(c *app.Ctx, v view) ([]tern.Element, []item, string, []tern.Element) {
	runs, st := c.Store.TaskRuns(v.is.ID)
	var out, end []tern.Element
	if u, ust := c.Store.Usage(v.is.ID); ust.Loaded && u.TaskCount > 0 {
		tip := humanCount(u.TotalInputTokens) + " in · " + humanCount(u.TotalOutputTokens) + " out"
		if u.TotalCacheReadTokens > 0 {
			tip += " · " + humanCount(u.TotalCacheReadTokens) + " cached"
		}
		tip += fmt.Sprintf(" · %d runs", u.TaskCount)
		if u.UnreportedTaskCount > 0 {
			tip += fmt.Sprintf(" (%d unreported)", u.UnreportedTaskCount)
		}
		total := humanCount(u.TotalInputTokens+u.TotalOutputTokens) + " tok"
		if u.CostUSDTicks > 0 {
			total = fmt.Sprintf("$%.2f", u.CostUSD())
		}
		end = append(end, ui.Text{Common: ui.Common{Key: "usage", Role: "mc.dt.cost", Title: "Usage: " + tip}, Text: total, Lines: 1})
	}
	if !st.Loaded {
		if st.Err != nil {
			return []tern.Element{failed("runs", st.Err)}, nil, "", end
		}
		return []tern.Element{kit.Loading("runs")}, nil, "", end
	}
	var items []item
	for i, t := range runs {
		if i == runCap && capped(len(runs), runCap) && !p.allRuns {
			break
		}
		t := t
		name := v.q.ActorName(domain.ActorAgent, t.AgentID)
		if name == "" {
			name = "agent " + shortID(t.AgentID)
		}
		when := t.StartedAt.Time
		if when.IsZero() {
			when = t.CreatedAt.Time
		}
		what := kit.Humanize(t.Status) + " run"
		if t.TriggerSummary != nil && *t.TriggerSummary != "" {
			what = plainText(*t.TriggerSummary)
		}
		tip := name + " · " + kit.Humanize(t.Status)
		if !t.StartedAt.IsZero() && !t.CompletedAt.IsZero() {
			tip += " · " + kit.Span(t.CompletedAt.Sub(t.StartedAt.Time))
		}
		if n := runTokens(&t); n > 0 {
			tip += " · " + humanCount(n) + " tok"
		}
		if t.Error != nil && *t.Error != "" {
			tip += " · " + kit.Trunc(*t.Error, 120)
		}
		kids := []tern.Element{kit.Avatar(name, domain.ActorAgent, ui.SizeXS), grow("t", what), runGlyph(t.Status)}
		if cost, ok := runCost(&t); ok {
			kids = append(kids, ui.Text{Common: ui.Common{Key: "cost", Role: "mc.dt.cost"}, Text: fmt.Sprintf("$%.2f", cost), Lines: 1})
		} else {
			kids = append(kids, caption("ago", kit.Ago(when, v.now)))
		}
		items = append(items, item{id: t.ID, act: func(c *app.Ctx) { p.openTranscript(c, t, name) }})
		out = append(out, p.row(c, secRuns, t.ID, tip+" · enter: transcript", kids...))
	}
	if len(runs) == 0 {
		out = append(out, quiet("none", "No agent runs on this issue."))
	}
	if capped(len(runs), runCap) {
		items = append(items, item{id: "more-runs", act: func(*app.Ctx) { p.allRuns = !p.allRuns }})
		out = append(out, p.addRow(c, secRuns, "more-runs", moreText(p.allRuns, len(runs), "runs")))
	}
	count := ""
	if len(runs) > 0 {
		count = strconv.Itoa(len(runs))
	}
	return out, items, count, end
}

// runGlyph is a run's status as the web's small circled icon: check (completed), × (failed), a live dot
// (running), a clock (queued).
func runGlyph(status string) tern.Element {
	switch status {
	case domain.TaskRunning, domain.TaskDispatched:
		return el2("st", "mc-live", "Running")
	case domain.TaskCompleted:
		return ui.Icon{Common: ui.Common{Key: "st", Tone: ui.ToneSuccess, Title: "Completed"}, Name: "check"}
	case domain.TaskFailed:
		return ui.Icon{Common: ui.Common{Key: "st", Tone: ui.ToneError, Title: "Failed"}, Name: "x"}
	case domain.TaskQueued, domain.TaskDeferred, domain.TaskWaitingLocal:
		return ui.Icon{Common: ui.Common{Key: "st", Tone: ui.TonePending, Title: kit.Humanize(status)}, Name: "clock"}
	}
	return ui.Icon{Common: ui.Common{Key: "st", Tone: ui.ToneMuted, Title: kit.Humanize(status)}, Name: "minus"}
}

func runTone(status string) ui.Tone {
	switch status {
	case domain.TaskRunning, domain.TaskDispatched:
		return ui.ToneAccent
	case domain.TaskQueued, domain.TaskDeferred, domain.TaskWaitingLocal:
		return ui.TonePending
	case domain.TaskCompleted:
		return ui.ToneSuccess
	case domain.TaskFailed:
		return ui.ToneError
	}
	return ui.ToneMuted
}

// ---- deliverables: attachments ----

func (p *Panel) renderFiles(c *app.Ctx, v view) ([]tern.Element, []item, string) {
	list, st := c.Store.Attachments(v.is.ID)
	seen := map[string]bool{}
	var all []domain.Attachment
	for _, a := range append(slices.Clone(v.is.Attachments), list...) {
		if !seen[a.ID] {
			seen[a.ID] = true
			all = append(all, a)
		}
	}
	if len(all) == 0 {
		if !st.Loaded && st.Err == nil {
			return []tern.Element{kit.Loading("deliverables")}, nil, ""
		}
		if st.Err != nil {
			return []tern.Element{failed("attachments", st.Err)}, nil, ""
		}
		return []tern.Element{quiet("none", "No deliverables or attachments.")}, nil, ""
	}
	var out []tern.Element
	var items []item
	for i, a := range all {
		if i == fileCap && capped(len(all), fileCap) && !p.allFiles {
			break
		}
		a := a
		url := a.DownloadURL
		if fresh, ok := p.freshURL(a.ID); ok {
			url = fresh
		}
		if url == "" {
			url = c.Store.Client().AttachmentDownloadURL(a.ID)
		}
		where := "issue"
		if a.CommentID != nil {
			where = "comment"
		}
		icon := ui.IconName("file")
		switch {
		case strings.HasPrefix(a.ContentType, "image/"):
			icon = "file-image"
		case a.ContentType == "application/pdf":
			icon = "file-pdf"
		case strings.Contains(a.ContentType, "zip") || strings.Contains(a.ContentType, "tar") || strings.Contains(a.ContentType, "gzip"):
			icon = "box"
		}
		r := p.row(c, secFiles, a.ID, a.Filename+" · "+a.ContentType+" · from the "+where+" · "+kit.Ago(a.CreatedAt.Time, v.now)+" ago · enter: fresh link",
			ui.Icon{Common: ui.Common{Key: "i", Role: "mc.dt.valicon"}, Name: icon}, grow("t", a.Filename), caption("sz", humanBytes(a.SizeBytes)))
		r.Href = url
		items = append(items, item{id: a.ID, act: func(c *app.Ctx) { p.refreshAttachment(c, a) }})
		out = append(out, r)
	}
	if capped(len(all), fileCap) {
		items = append(items, item{id: "more-files", act: func(*app.Ctx) { p.allFiles = !p.allFiles }})
		out = append(out, p.addRow(c, secFiles, "more-files", moreText(p.allFiles, len(all), "files")))
	}
	return out, items, strconv.Itoa(len(all))
}

// side lists show their first few rows; a row at the end shows the rest.
const (
	runCap  = 6
	fileCap = 8
)

// capped reports whether a list of n rows folds to its first limit rows (only when that hides 3 or more).
func capped(n, limit int) bool { return n > limit+2 }

func moreText(all bool, n int, noun string) string {
	if all {
		return "Show fewer"
	}
	return "Show all " + strconv.Itoa(n) + " " + noun
}

// ---- subscribers ----

func (p *Panel) renderPeople(c *app.Ctx, v view) ([]tern.Element, []item, string) {
	subs, err, ok := p.subscribers(c, v)
	if !ok {
		if err != nil {
			return []tern.Element{failed("subscribers", err)}, nil, ""
		}
		return []tern.Element{kit.Loading("subscribers")}, nil, ""
	}
	mine := p.subscribed(c, v, subs)
	verb := "Subscribe"
	if mine {
		verb = "Unsubscribe"
	}
	items := []item{{id: "toggle-sub", act: func(c *app.Ctx) { p.setSubscribed(c, v, !mine) }}}
	tog := p.row(c, secPeople, "toggle-sub", "Get notified about this issue", ui.Icon{Common: ui.Common{Key: "i", Role: "mc.dt.addicon"}, Name: "bell"},
		ui.Text{Common: ui.Common{Key: "t", Role: "mc.dt.add"}, Text: verb, Lines: 1})
	tog.Role = "mc.dt.addrow"
	var out []tern.Element
	for _, s := range subs {
		name := v.q.ActorName(s.UserType, s.UserID)
		if name == "" {
			name = kit.Humanize(s.UserType) + " " + shortID(s.UserID)
		}
		if s.UserID == v.me.ID {
			name += " (you)"
		}
		id := s.UserType + ":" + s.UserID
		items = append(items, item{id: id})
		out = append(out, p.row(c, secPeople, id, "", kit.Avatar(name, s.UserType, ui.SizeXS), grow("t", name), caption("why", kit.Humanize(s.Reason))))
	}
	count := ""
	if len(subs) > 0 {
		count = strconv.Itoa(len(subs))
	}
	return append(out, tog), items, count
}

// inline keeps a property value on one line (its last text truncates instead of wrapping).
func inline(kids ...tern.Element) tern.Element {
	return ui.Row{Common: ui.Common{Key: "in", Grow: 1, Basis: ui.BasisFrac(0)}, Gap: ui.GapSM, Align: ui.AlignCenter, Children: kids}
}

// subscribed reports whether the viewer follows the issue (the optimistic copy flips before the refetch).
func (p *Panel) subscribed(c *app.Ctx, v view, subs []domain.Subscriber) bool {
	if ids, st := c.Store.SubscribedIssueIDs(); st.Loaded {
		return slices.Contains(ids, v.is.ID)
	}
	return slices.ContainsFunc(subs, func(s domain.Subscriber) bool { return s.UserID == v.me.ID })
}

// ---- metadata (read-only) ----

func (p *Panel) renderMeta(c *app.Ctx, v view) ([]tern.Element, []item) {
	keys := make([]string, 0, len(v.is.Metadata))
	for k := range v.is.Metadata {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var rows []tern.Element
	var items []item
	add := func(id, label, value string) {
		items = append(items, item{id: id})
		r := kit.PropertyRow(id, label, nil, kit.ValueText("v", value, false)).(ui.Row)
		r.Title = label + ": " + value
		if p.isCur(secMeta, id) {
			r.Mark = kit.MarkCursor
		}
		rows = append(rows, r)
	}
	for _, k := range keys {
		val := ""
		switch x := v.is.Metadata[k].(type) {
		case string:
			val = x
		default:
			b, _ := json.Marshal(x)
			val = string(b)
		}
		add("m:"+k, k, kit.Trunc(val, 200))
	}
	add("id", "Issue id", v.is.ID)
	add("rev", "Revision", strconv.FormatInt(v.is.Revision, 10))
	add("upd", "Updated", v.is.UpdatedAt.Format("2006-01-02 15:04")+" ("+kit.Ago(v.is.UpdatedAt.Time, v.now)+" ago)")
	return rows, items
}
