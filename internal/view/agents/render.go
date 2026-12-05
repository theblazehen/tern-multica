package agents

import (
	"fmt"
	"strings"
	"time"

	"github.com/stencil-hq/tern-sdk/go/tern"
	"github.com/stencil-hq/tern-sdk/go/tern/el"
	"github.com/stencil-hq/tern-sdk/go/tern/ui"

	"github.com/theblazehen/tern-multica/internal/app"
	"github.com/theblazehen/tern-multica/internal/domain"
	"github.com/theblazehen/tern-multica/internal/kit"
	"github.com/theblazehen/tern-multica/internal/store/query"
)

// The web's Team pages (agents-page.tsx collection grid, agent-detail-page.tsx + agent-properties-panel,
// squads, runtimes-list) as composite kit rows: avatars with presence dots, status chips, an identity
// header, "Now" and "Recent work" cards and a Properties panel (right of the page at Wide, under the
// header otherwise). Styles: agents.css (sheet 50-agents).

func (v *view) Render(c *app.Ctx, sz app.Size) []tern.Element {
	v.mu.Lock()
	defer v.mu.Unlock()
	now := c.Store.Now()
	head := v.head(c, sz)
	avail := availLines(sz)
	v.gridSize = max(3, int(avail/2.1)-2)
	if sz.Density == app.Normal && v.tab != "runtimes" {
		v.gridSize = max(3, int(avail/8)) // the companion keeps the list and shows the selection under it
	}
	var master tern.Element
	var detail func(app.Size, bool, float64) tern.Element
	var count int
	switch v.tab {
	case "squads":
		master, detail, count = v.squads(c, sz, now)
	case "runtimes":
		master, detail, count = v.runtimes(c, sz, now)
	default:
		master, detail, count = v.agents(c, sz, now)
	}
	if count == 0 || detail == nil {
		return page(head, bound(avail, master))
	}
	issue := func() tern.Element {
		return ui.Col{Common: ui.Common{Key: "issue"}, Gap: ui.GapMD, Children: []tern.Element{
			v.crumb(c, v.panel.Ident()), v.panel.Render(c, sz)}}
	}
	switch sz.Density {
	case app.Compact:
		switch {
		case v.issue && v.panel != nil:
			return page(issue())
		case v.detail:
			return page(v.crumb(c, ""), bound(avail, detail(sz, false, avail)))
		}
		return page(head, bound(avail, master))
	case app.Normal:
		if v.issue && v.panel != nil {
			return page(issue())
		}
		return page(head, bound(avail, master, detail(sz, false, avail-gridLines(min(count, v.gridSize)))))
	}
	// Wide: the web's two pages, the collection and the object (Properties on its right).
	switch {
	case v.issue && v.panel != nil:
		half := app.Size{Cols: sz.Cols / 2, Rows: sz.Rows, Density: app.DensityFor(sz.Cols / 2)}
		return []tern.Element{ui.Row{Common: ui.Common{Key: "md"}, Gap: ui.GapLG, Align: ui.AlignStart, Children: []tern.Element{
			ui.Col{Common: ui.Common{Key: "l", Basis: ui.BasisFrac(0.45), Grow: 1}, Gap: ui.GapMD, Children: []tern.Element{v.crumb(c, ""), bound(avail, detail(half, false, avail))}},
			ui.Col{Common: ui.Common{Key: "r", Basis: ui.BasisFrac(0.55), Grow: 1}, Children: []tern.Element{issue()}},
		}}}
	case v.detail:
		return page(v.crumb(c, ""), bound(avail, detail(sz, true, avail)))
	}
	return page(head, bound(avail, master))
}

// page stacks the view's blocks with the web page rhythm.
func page(els ...tern.Element) []tern.Element {
	return []tern.Element{ui.Col{Common: ui.Common{Key: "page", Role: "ag.page"}, Gap: ui.GapMD, Children: els}}
}

// availLines is the height under the page head in sans text lines: Size.Rows counts pty rows, sans
// lines are ~0.9 of them (measured by the board), the head takes ~3.
func availLines(sz app.Size) float64 {
	rows := sz.Rows
	if rows <= 0 {
		rows = 50
	}
	return float64(max(12, rows*9/10-3))
}

// bound keeps a page body inside the pane (the shells do not scroll a full view): it scrolls instead.
func bound(lines float64, els ...tern.Element) tern.Element {
	return ui.Scroll{Common: ui.Common{Key: "body", Role: "ag.scroll", Max: &ui.Bounds{H: ui.Lines(lines)}}, Gap: ui.GapLG, Children: els}
}

// gridLines estimates a grid's height in sans lines (header + 40 px rows).
func gridLines(rows int) float64 { return 2.2 + 2.3*float64(rows) }

// crumb is the web's breadcrumb for drill-in states ("‹ Agents › Atlas › NW-12"); clicking it goes back.
func (v *view) crumb(c *app.Ctx, ident string) tern.Element {
	spans := []ui.Span{kit.Muted("‹ " + kit.Humanize(v.tab))}
	if v.selName != "" {
		spans = append(spans, kit.Muted("  ›  "), kit.Sp(v.selName, ""))
	}
	if ident != "" {
		spans = append(spans, kit.Muted("  ›  "), kit.Sp(ident, ""))
	}
	return ui.Text{Common: ui.Common{Key: "crumb", Role: "ag.crumb", OnClick: func(*tern.Action) {
		v.mu.Lock()
		if v.issue {
			v.issue = false
		} else {
			v.detail = false
		}
		v.mu.Unlock()
		c.Redraw()
	}}, Spans: spans, Lines: 1, Truncate: ui.TruncateEnd}
}

func (v *view) head(c *app.Ctx, sz app.Size) tern.Element {
	agents, _ := c.Store.Agents()
	squads, _ := c.Store.Squads()
	runtimes, _ := c.Store.Runtimes()
	n := map[string]int{"runtimes": len(runtimes)}
	for i := range agents {
		if agents[i].ArchivedAt.IsZero() {
			n["agents"]++
		}
	}
	for i := range squads {
		if squads[i].ArchivedAt.IsZero() {
			n["squads"]++
		}
	}
	items := make([]ui.Tab, len(tabs))
	for i, t := range tabs {
		items[i] = ui.Tab{ID: t, Label: ui.Spans(kit.Sp(kit.Humanize(t), ""), kit.Muted(fmt.Sprintf(" %d", n[t])))}
	}
	sw := ui.Tabs{Common: ui.Common{Key: "tabs", OnSelect: func(ev *tern.Select) {
		v.mu.Lock()
		v.tab, v.detail, v.issue = ev.Item, false, false
		v.mu.Unlock()
		c.Redraw()
	}}, Items: items, Active: v.tab, Variant: ui.TabsSegmented}
	meta := "read-only"
	if sz.Density == app.Compact {
		meta = ""
	}
	return kit.Head("Agents", meta, sw)
}

// ---- collection grid ----

// gcol is one grid column: a fixed width in cells (0 = the growing name column); end right-aligns it.
type gcol struct {
	id, head string
	w        float64
	end      bool
}

func cellBox(key string, w float64, end bool, kids ...tern.Element) tern.Element {
	cm := ui.Common{Key: key, Role: "ag.cell"}
	if w > 0 {
		cm.Min, cm.Max, cm.Shrink = &ui.Bounds{W: ui.Ch(w)}, &ui.Bounds{W: ui.Ch(w)}, new(0.0)
	} else {
		cm.Grow, cm.Basis, cm.Min = 1, ui.BasisFrac(0), &ui.Bounds{W: ui.Ch(0)}
	}
	r := ui.Row{Common: cm, Gap: ui.GapSM, Align: ui.AlignCenter, Children: kids}
	if end {
		r.Justify = ui.JustifyEnd
	}
	return r
}

// txt is one truncating line of grid/property text in a role (ag.val muted 13 px by default).
func txt(key, text, role string) tern.Element {
	if role == "" {
		role = "ag.val"
	}
	return ui.Text{Common: ui.Common{Key: key, Role: role, Title: text, Min: &ui.Bounds{W: ui.Ch(0)}}, Text: text, Lines: 1, Truncate: ui.TruncateEnd}
}

// grid is a collection grid: a caption header and one composite 36 px row per item, windowed around
// the selection with kit.Page; a click selects, a second click (or double click) opens the detail.
func (v *view) grid(c *app.Ctx, sz app.Size, cols []gcol, ids []string, sel string, cells func(i int) map[string][]tern.Element, openable bool) tern.Element {
	head := make([]tern.Element, len(cols))
	for i, gc := range cols {
		head[i] = cellBox(gc.id, gc.w, gc.end, ui.Text{Common: ui.Common{Key: "t", Role: "ag.colhead"}, Text: gc.head, Lines: 1})
	}
	rows := []tern.Element{ui.Row{Common: ui.Common{Key: "cols", Role: "ag.cols"}, Gap: ui.GapMD, Align: ui.AlignCenter, Children: head}}
	lo, hi := kit.Page(max(indexOf(ids, sel), 0), len(ids), max(3, v.gridSize))
	for i := lo; i < hi; i++ {
		cs := cells(i)
		kids := make([]tern.Element, len(cols))
		for j, gc := range cols {
			kids[j] = cellBox(gc.id, gc.w, gc.end, cs[gc.id]...)
		}
		id := ids[i]
		mark := ui.Mark("")
		if id == sel {
			mark = kit.MarkSel
		}
		open := func() {
			if !openable {
				return
			}
			v.detail = true
			if v.tab == "agents" {
				if ts := v.taskIDs(c); len(ts) > 0 && indexOf(ts, v.task) < 0 {
					v.task = ts[0]
				}
			}
		}
		rows = append(rows, ui.Row{Common: ui.Common{Key: "r-" + id, Role: kit.RoleRow, Mark: mark,
			OnClick: func(*tern.Action) {
				v.mu.Lock()
				again := v.sel[v.tab] == id || (v.sel[v.tab] == "" && id == sel)
				v.sel[v.tab], v.issue = id, false
				if again && sz.Density != app.Normal {
					open()
				}
				v.mu.Unlock()
				c.Redraw()
			},
			OnDblClick: func(*tern.Action) {
				v.mu.Lock()
				v.sel[v.tab], v.issue = id, false
				open()
				v.mu.Unlock()
				c.Redraw()
			},
		}, Gap: ui.GapMD, Align: ui.AlignCenter, Children: kids})
	}
	if lo > 0 || hi < len(ids) {
		rows = append(rows, ui.Text{Common: ui.Common{Key: "more", Role: "ag.more"}, Text: fmt.Sprintf("%d–%d of %d · j/k scrolls", lo+1, hi, len(ids)), Lines: 1})
	}
	return ui.Col{Common: ui.Common{Key: "grid-" + v.tab, Role: "ag.grid"}, Gap: ui.GapNone, Children: rows}
}

// ---- agents ----

// presenceTone is an agent's avatar presence dot (agent-presence-indicator.tsx): online success,
// unstable warning, offline a muted dot.
func presenceTone(p presence) ui.Tone {
	switch p.Availability {
	case "online":
		return ui.ToneSuccess
	case "unstable":
		return ui.ToneWarning
	}
	return ui.ToneMuted
}

// statusChip is the agent's status the web way: availability composed with workload ("Working 2" in
// brand, "Online" green, "Unstable" amber, "Offline" muted; "Needs a runtime" when unbound). It returns
// the label and the chip tone (data-t of .ag-st).
func statusChip(r agentRow) (string, string) {
	if !runtimeBound(r.a) {
		return "Needs a runtime", "warning"
	}
	switch r.p.Availability {
	case "online":
		switch r.p.Workload {
		case "working":
			return fmt.Sprintf("Working %d", r.p.Running), "brand"
		case "queued":
			return fmt.Sprintf("Queued %d", r.p.Queued), "brand"
		}
		return "Online", "success"
	case "unstable":
		return "Unstable", "warning"
	case "archived":
		return "Archived", "muted"
	}
	return "Offline", "muted"
}

func chip(text, tone string) tern.Element {
	return el.Span{Common: ui.Common{Title: text}, Class: "ag-st", Attrs: map[string]any{"data-t": tone}, Children: []tern.Element{
		el.Span{Class: "ag-dot"}, el.Span{Class: "ag-st-t", Text: text}}}
}

func icon(name ui.IconName, role string) tern.Element {
	if role == "" {
		role = "ag.ico"
	}
	return ui.Icon{Common: ui.Common{Key: "i-" + string(name), Role: role}, Name: name}
}

// accessIcon is the icon of an access scope (globe for the workspace, lock for owner only).
func accessIcon(scope string) ui.IconName {
	switch scope {
	case "Workspace":
		return ui.IconName("globe")
	case "Owner only":
		return ui.IconName("lock")
	}
	return ui.IconName("users")
}

func agentCols(cols int) []gcol {
	out := []gcol{{id: "name", head: "Agent"}, {id: "status", head: "Status", w: 15}}
	if cols < 84 {
		return out
	}
	if cols >= 130 {
		out = append(out, gcol{id: "owner", head: "Owner", w: 16}, gcol{id: "access", head: "Access", w: 14})
	}
	return append(out, gcol{id: "runtime", head: "Runtime", w: 20}, gcol{id: "last", head: "Last active", w: 15}, gcol{id: "runs", head: "Runs", w: 5, end: true})
}

func (v *view) agents(c *app.Ctx, sz app.Size, now time.Time) (tern.Element, func(app.Size, bool, float64) tern.Element, int) {
	rows, err, ok := agentRows(c, now)
	switch {
	case !ok && err != nil:
		return kit.Failed("agents", err), nil, 0
	case !ok:
		return kit.Loading("agents"), nil, 0
	case len(rows) == 0:
		return kit.Empty("No agents", "Agents are created in the Multica web app; they show up here with their runtime and work."), nil, 0
	}
	q := c.Store.QueryContext()
	ids := make([]string, len(rows))
	for i, r := range rows {
		ids[i] = r.a.ID
	}
	sel := v.pickSel(ids)
	grid := v.grid(c, sz, agentCols(sz.Cols), ids, sel, func(i int) map[string][]tern.Element {
		r := rows[i]
		st, tone := statusChip(r)
		name := []tern.Element{
			kit.AvatarOf(kit.Actor{Name: r.a.Name, Kind: kit.KindAgent, Presence: presenceTone(r.p)}, ui.SizeMD),
			ui.Text{Common: ui.Common{Key: "n", Role: "ag.name", Title: r.a.Name, Shrink: new(0.0), Max: &ui.Bounds{W: ui.Ch(26)}}, Text: r.a.Name, Lines: 1, Truncate: ui.TruncateEnd},
		}
		if r.a.Model != "" {
			name = append(name, txt("m", r.a.Model, "ag.cap"))
		}
		rt := runtimeLabel(r.rt)
		rtRole := "ag.val"
		if !runtimeBound(r.a) {
			rt, rtRole = "—", "ag.faint"
		}
		owner := ownerName(q, r.a.OwnerID)
		return map[string][]tern.Element{
			"name":    name,
			"status":  {chip(st, tone)},
			"owner":   {kit.Avatar(owner, kit.KindMember, ui.SizeXS), txt("o", owner, "")},
			"access":  {icon(accessIcon(accessScope(r.a)), ""), txt("a", accessScope(r.a), "")},
			"runtime": {icon(ui.IconName("server"), ""), txt("r", rt, rtRole)},
			"last":    {txt("l", lastActiveText(r.lastDays), map[bool]string{true: "ag.faint", false: ""}[r.lastDays < 0])},
			"runs":    {txt("n", fmt.Sprint(r.runs), "ag.num")},
		}
	}, true)
	var cur agentRow
	for _, r := range rows {
		if r.a.ID == sel {
			cur = r
			v.selName = r.a.Name
		}
	}
	return grid, func(dsz app.Size, side bool, avail float64) tern.Element {
		return v.agentDetail(c, dsz, cur, now, side, avail)
	}, len(rows)
}

// hero is the identity header's large avatar (the web's 48 px avatar with its presence dot).
func hero(a kit.Actor) tern.Element {
	return el.Span{Class: "ag-hero", Children: []tern.Element{kit.AvatarOf(a, ui.SizeLG)}}
}

// identity is the web's ObjectIdentity: large avatar, the title and one muted line.
func identity(av tern.Element, title, sub string) tern.Element {
	kids := []tern.Element{ui.Text{Common: ui.Common{Key: "t", Role: kit.RoleTitle, Title: title}, Text: title, Lines: 1, Truncate: ui.TruncateEnd}}
	if sub != "" {
		kids = append(kids, ui.Text{Common: ui.Common{Key: "s", Role: "ag.sub", Title: sub}, Text: sub, Lines: 2, Truncate: ui.TruncateEnd})
	}
	return ui.Row{Common: ui.Common{Key: "header", Role: "ag.header"}, Gap: ui.GapMD, Align: ui.AlignCenter, Children: []tern.Element{
		av, ui.Col{Common: ui.Common{Key: "id", Grow: 1, Basis: ui.BasisFrac(0), Min: &ui.Bounds{W: ui.Ch(0)}}, Gap: ui.GapNone, Children: kids}}}
}

// objectPage lays out an object page: the main column, and Properties beside it (side) or under the
// header (otherwise, in two columns when there is room).
func objectPage(key string, sz app.Size, side bool, header tern.Element, props []tern.Element, main ...tern.Element) tern.Element {
	var propsEl tern.Element
	if !side && sz.Density != app.Compact && sz.Cols >= 90 && len(props) > 3 {
		half := (len(props) + 1) / 2
		propsEl = kit.Section("props", "Properties", "", nil, ui.Row{Common: ui.Common{Key: "cols"}, Gap: ui.GapLG, Align: ui.AlignStart, Children: []tern.Element{
			ui.Col{Common: ui.Common{Key: "a", Grow: 1, Basis: ui.BasisFrac(0), Min: &ui.Bounds{W: ui.Ch(0)}}, Gap: ui.GapNone, Children: props[:half]},
			ui.Col{Common: ui.Common{Key: "b", Grow: 1, Basis: ui.BasisFrac(0), Min: &ui.Bounds{W: ui.Ch(0)}}, Gap: ui.GapNone, Children: props[half:]},
		}})
	} else {
		propsEl = kit.Section("props", "Properties", "", nil, props...)
	}
	body := []tern.Element{header}
	if !side {
		body = append(body, propsEl)
	}
	body = append(body, main...)
	col := ui.Col{Common: ui.Common{Key: "main", Grow: 1, Basis: ui.BasisFrac(0), Min: &ui.Bounds{W: ui.Ch(0)}}, Gap: ui.GapLG, Children: body}
	if !side {
		return ui.Col{Common: ui.Common{Key: key, Role: "ag.detail"}, Gap: ui.GapLG, Children: []tern.Element{col}}
	}
	return ui.Row{Common: ui.Common{Key: key, Role: "ag.detail"}, Gap: ui.GapNone, Align: ui.AlignStart, Children: []tern.Element{
		col,
		ui.Col{Common: ui.Common{Key: "side", Role: "ag.side", Min: &ui.Bounds{W: ui.Ch(40)}, Max: &ui.Bounds{W: ui.Ch(40)}, Shrink: new(0.0)}, Gap: ui.GapNone, Children: []tern.Element{propsEl}},
	}}
}

func (v *view) agentDetail(c *app.Ctx, sz app.Size, r agentRow, now time.Time, side bool, avail float64) tern.Element {
	q := c.Store.QueryContext()
	st, tone := statusChip(r)
	sub := r.a.Description
	if sub == "" {
		sub = strings.TrimSpace(orEmpty(r.a.Model) + " · " + runtimeLabel(r.rt))
	}
	header := identity(hero(kit.Actor{Name: r.a.Name, Kind: kit.KindAgent, Presence: presenceTone(r.p)}), r.a.Name, sub)

	props := []tern.Element{
		kit.PropertyRow("status", "Status", nil, chip(st, tone)),
		kit.PropertyRow("load", "Workload", nil, kit.ValueText("v", fmt.Sprintf("%d running · %d queued · %d slots", r.p.Running, r.p.Queued, r.p.Capacity), r.p.Running+r.p.Queued == 0)),
	}
	owner := ownerName(q, r.a.OwnerID)
	props = append(props, kit.PropertyRow("owner", "Owner", nil, kit.Avatar(owner, kit.KindMember, ui.SizeXS), kit.ValueText("v", owner, owner == "—")))
	if r.rt != nil {
		seen := "online"
		dotT := "success"
		if r.rt.Status != "online" {
			seen, dotT = "seen "+when(r.rt.LastSeenAt, now), "muted"
		}
		props = append(props, kit.PropertyRow("runtime", "Runtime", nil, icon(ui.IconName("server"), ""), txt("v", r.rt.DisplayName(), "ag.body"),
			el.Span{Common: ui.Common{Title: seen}, Class: "ag-dot", Attrs: map[string]any{"data-t": dotT}}))
		if r.rt.Provider != "" {
			props = append(props, kit.PropertyRow("prov", "Provider", nil, txt("v", r.rt.Provider, "ag.body")))
		}
		if r.rt.DeviceInfo != "" {
			props = append(props, kit.PropertyRow("device", "Device", nil, txt("v", r.rt.DeviceInfo, "ag.code")))
		}
	} else if !runtimeBound(r.a) {
		props = append(props, kit.PropertyRow("runtime", "Runtime", nil, kit.ValueText("v", "Needs a runtime", true)))
	}
	props = append(props, kit.PropertyRow("model", "Model", nil, txt("v", orDash(r.a.Model), "ag.code")))
	if r.a.ThinkingLevel != "" {
		props = append(props, kit.PropertyRow("think", "Thinking", nil, kit.ValueText("v", kit.Humanize(r.a.ThinkingLevel), false)))
	}
	props = append(props,
		kit.PropertyRow("access", "Access", nil, icon(accessIcon(accessScope(r.a)), ""), kit.ValueText("v", accessScope(r.a), false)),
		kit.PropertyRow("runs", "Runs (30d)", nil, kit.ValueText("v", fmt.Sprint(r.runs), false)),
		kit.PropertyRow("last", "Last active", nil, kit.ValueText("v", lastActiveText(r.lastDays), r.lastDays < 0)),
	)
	var skills []tern.Element
	for _, s := range r.a.Skills {
		if s.Enabled {
			skills = append(skills, kit.Chip(s.Name, ""))
		}
	}
	if len(skills) > 0 {
		props = append(props, kit.PropertyRow("skills", "Skills", nil, skills...))
	}

	active, recent := orderTasks(r.tasks)
	ids := v.taskIDs(c)
	selTask := ""
	if v.detail {
		selTask = v.task
		if indexOf(ids, selTask) < 0 && len(ids) > 0 {
			selTask = ids[0]
		}
	}
	// Height budget: header, Properties when under the header, the Now card, then Recent work gets
	// what is left (rows ~2.4 lines).
	used := 4.5 + 3 + 2.5
	if !side {
		n := float64(len(props))
		if sz.Density != app.Compact && sz.Cols >= 90 {
			n = float64((len(props) + 1) / 2)
		}
		used += 3 + 1.95*n
	}
	nowRows := min(len(active), 6)
	used += 3 + 2.4*float64(max(1, nowRows))
	if r.a.Instructions != "" {
		used += 3
	}
	main := []tern.Element{v.nowSection(c, sz, active, selTask, now, nowRows), v.recentSection(c, sz, recent, selTask, now, max(3, int((avail-used)/2.4)))}
	if r.a.Instructions != "" {
		main = append(main, ui.Section{Common: ui.Common{Key: "ins"}, Head: ui.T("Instructions"), Collapsible: true, Collapsed: true,
			Children: []tern.Element{ui.Scroll{Common: ui.Common{Key: "s", Max: &ui.Bounds{H: ui.Lines(16)}}, Children: []tern.Element{ui.Md{Common: ui.Common{Key: "md"}, Text: r.a.Instructions}}}}})
	}
	return objectPage("agent-"+r.a.ID, sz, side, header, props, main...)
}

func orEmpty(s string) string { return strings.TrimSpace(s) }

// emptyBlock is the web's ObjectSectionEmpty: a dashed rounded block with an icon and one line.
func emptyBlock(key string, ico ui.IconName, text string) tern.Element {
	return ui.Row{Common: ui.Common{Key: key, Role: "ag.empty"}, Gap: ui.GapSM, Align: ui.AlignCenter, Children: []tern.Element{
		icon(ico, ""), ui.Text{Common: ui.Common{Key: "t", Role: "ag.val", Grow: 1, Basis: ui.BasisFrac(0)}, Text: text, Lines: 2}}}
}

// nowSection is the web's "Now N runs" card: the agent's active tasks.
func (v *view) nowSection(c *app.Ctx, sz app.Size, tasks []domain.Task, sel string, now time.Time, size int) tern.Element {
	if len(tasks) == 0 {
		return kit.Section("now", "Now", "", nil, emptyBlock("e", ui.IconName("moon"), "Idle: nothing running or queued."))
	}
	meta := fmt.Sprintf("%d run", len(tasks))
	if len(tasks) > 1 {
		meta += "s"
	}
	return kit.Section("now", "Now", meta, nil, v.taskCard(c, sz, "nowcard", tasks, sel, now, max(1, size)))
}

// recentSection is the web's "Recent work" card: finished tasks, newest first.
func (v *view) recentSection(c *app.Ctx, sz app.Size, tasks []domain.Task, sel string, now time.Time, size int) tern.Element {
	if len(tasks) == 0 {
		return kit.Section("recent", "Recent work", "", nil, emptyBlock("e", ui.IconName("history"), "No finished work in the task snapshot."))
	}
	return kit.Section("recent", "Recent work", fmt.Sprint(len(tasks)), nil, v.taskCard(c, sz, "recentcard", tasks, sel, now, size))
}

// taskCard is a bordered card of task rows, windowed around the cursor.
func (v *view) taskCard(c *app.Ctx, sz app.Size, key string, tasks []domain.Task, sel string, now time.Time, size int) tern.Element {
	cur := 0
	for i, t := range tasks {
		if t.IssueID+"|"+t.ID == sel {
			cur = i
		}
	}
	lo, hi := kit.Page(cur, len(tasks), size)
	rows := make([]tern.Element, 0, hi-lo+1)
	for _, t := range tasks[lo:hi] {
		rows = append(rows, v.taskRow(c, sz, t, sel, now))
	}
	kids := []tern.Element{ui.Col{Common: ui.Common{Key: key, Role: "ag.card"}, Gap: ui.GapNone, Children: rows}}
	if lo > 0 || hi < len(tasks) {
		kids = append(kids, ui.Text{Common: ui.Common{Key: "more", Role: "ag.more"}, Text: fmt.Sprintf("%d–%d of %d · j/k scrolls", lo+1, hi, len(tasks)), Lines: 1})
	}
	return ui.Col{Common: ui.Common{Key: key + "w"}, Gap: ui.GapXS, Children: kids}
}

// taskTone is a task status's glyph/word tone: running brand, queued muted, completed success, failed
// danger.
func taskTone(t domain.Task) string {
	switch {
	case t.Status == "running":
		return "brand"
	case t.Active():
		return "muted"
	case t.Status == "failed":
		return "danger"
	case t.Status == "completed":
		return "success"
	}
	return "muted"
}

// taskRow is the web's recent-work row: status glyph, issue id (caption), title, the status word in its
// tone and when (caption); enter or a second click opens the issue.
func (v *view) taskRow(c *app.Ctx, sz app.Size, t domain.Task, sel string, now time.Time) tern.Element {
	key := t.IssueID + "|" + t.ID
	ident, title := t.IssueIdentifier, t.IssueTitle
	if ident == "" && t.IssueID != "" {
		if is, _ := c.Store.Issue(t.IssueID); is.Identifier != "" {
			ident, title = is.Identifier, is.Title
		}
	}
	if t.ChatSessionID != "" && ident == "" {
		title = "Chat session"
	}
	if title == "" {
		title = "Issue loading…"
	}
	at := t.StartedAt
	if at.IsZero() {
		at = t.CreatedAt
	}
	tone := taskTone(t)
	kids := []tern.Element{el.Span{Common: ui.Common{Title: kit.Humanize(t.Status)}, Class: "ag-run", Attrs: map[string]any{"data-s": tone}}}
	if ident != "" {
		kids = append(kids, ui.Text{Common: ui.Common{Key: "id", Role: "ag.cap", Shrink: new(0.0)}, Text: ident, Lines: 1})
	}
	kids = append(kids, ui.Text{Common: ui.Common{Key: "t", Role: "ag.body", Title: title, Grow: 1, Basis: ui.BasisFrac(0), Min: &ui.Bounds{W: ui.Ch(0)}}, Text: title, Lines: 1, Truncate: ui.TruncateEnd})
	meta := []ui.Span{kit.Sp(kit.Humanize(t.Status), map[string]string{"brand": "accent", "success": "success", "danger": "error", "muted": "muted"}[tone])}
	switch {
	case sz.Density == app.Compact:
		// a 430 px column: the status word and how long, so the title keeps its room
		meta = append(meta, kit.Muted(" · "+kit.Ago(at.Time, now)))
	case t.Active():
		meta = append(meta, kit.Muted(" · started "+when(at, now)))
	default:
		meta = append(meta, kit.Muted(" · "+when(at, now)))
	}
	kids = append(kids, ui.Text{Common: ui.Common{Key: "m", Role: "ag.meta", Shrink: new(0.0)}, Spans: meta, Lines: 1})
	mark := ui.Mark("")
	if key == sel {
		mark = kit.MarkSel
	}
	return ui.Row{Common: ui.Common{Key: "t-" + t.ID, Role: "ag.item", Mark: mark, OnClick: func(*tern.Action) {
		v.mu.Lock()
		again := v.detail && v.task == key
		v.detail, v.task = true, key
		if again {
			v.openTask(c)
		}
		v.mu.Unlock()
		c.Redraw()
	}}, Gap: ui.GapMD, Align: ui.AlignCenter, Children: kids}
}

// ---- squads ----

func squadCols(cols int) []gcol {
	out := []gcol{{id: "name", head: "Squad"}, {id: "leader", head: "Leader", w: 18}}
	if cols < 84 {
		return out
	}
	out = append(out, gcol{id: "members", head: "Members", w: 9, end: true}, gcol{id: "handoff", head: "Handoff", w: 14})
	if cols >= 130 {
		out = append(out, gcol{id: "created", head: "Created", w: 12, end: true})
	}
	return out
}

func (v *view) squads(c *app.Ctx, sz app.Size, now time.Time) (tern.Element, func(app.Size, bool, float64) tern.Element, int) {
	squads, st := c.Store.Squads()
	switch {
	case !st.Loaded && st.Err != nil:
		return kit.Failed("squads", st.Err), nil, 0
	case !st.Loaded:
		return kit.Loading("squads"), nil, 0
	}
	var live []domain.Squad
	for _, s := range squads {
		if s.ArchivedAt.IsZero() {
			live = append(live, s)
		}
	}
	if len(live) == 0 {
		return kit.Empty("No squads", "A squad is a leader agent plus members it hands work to. This workspace has none."), nil, 0
	}
	q := c.Store.QueryContext()
	ids := make([]string, len(live))
	for i, s := range live {
		ids[i] = s.ID
	}
	sel := v.pickSel(ids)
	grid := v.grid(c, sz, squadCols(sz.Cols), ids, sel, func(i int) map[string][]tern.Element {
		s := live[i]
		leader := q.ActorName("agent", s.LeaderID)
		name := []tern.Element{kit.Avatar(s.Name, kit.KindSquad, ui.SizeMD),
			ui.Text{Common: ui.Common{Key: "n", Role: "ag.name", Title: s.Name, Shrink: new(0.0), Max: &ui.Bounds{W: ui.Ch(28)}}, Text: s.Name, Lines: 1, Truncate: ui.TruncateEnd}}
		if s.Description != "" {
			name = append(name, txt("d", s.Description, "ag.cap"))
		}
		return map[string][]tern.Element{
			"name":    name,
			"leader":  {kit.Avatar(leader, kit.KindAgent, ui.SizeXS), txt("l", orDash(leader), "")},
			"members": {txt("m", fmt.Sprint(s.MemberCount), "ag.num")},
			"handoff": {txt("h", kit.Humanize(orDash(s.HandoffMode)), "")},
			"created": {txt("c", s.CreatedAt.Local().Format("2 Jan 2006"), "ag.num")},
		}
	}, true)
	var cur domain.Squad
	for _, s := range live {
		if s.ID == sel {
			cur = s
			v.selName = s.Name
		}
	}
	return grid, func(dsz app.Size, side bool, _ float64) tern.Element { return v.squadDetail(c, dsz, q, cur, side) }, len(live)
}

func (v *view) squadDetail(c *app.Ctx, sz app.Size, q *query.Context, s domain.Squad, side bool) tern.Element {
	sub := s.Description
	if sub == "" {
		sub = fmt.Sprintf("%d members · led by %s", s.MemberCount, orDash(q.ActorName("agent", s.LeaderID)))
	}
	header := identity(el.Span{Class: "ag-hero", Children: []tern.Element{kit.Avatar(s.Name, kit.KindSquad, ui.SizeLG)}}, s.Name, sub)
	leader := q.ActorName("agent", s.LeaderID)
	creator := q.ActorName("member", s.CreatorID)
	props := []tern.Element{
		kit.PropertyRow("leader", "Leader", nil, kit.Avatar(leader, kit.KindAgent, ui.SizeXS), kit.ValueText("v", orDash(leader), leader == "")),
		kit.PropertyRow("handoff", "Handoff", nil, kit.ValueText("v", kit.Humanize(orDash(s.HandoffMode)), s.HandoffMode == "")),
		kit.PropertyRow("members", "Members", nil, kit.ValueText("v", fmt.Sprint(s.MemberCount), false)),
		kit.PropertyRow("creator", "Created by", nil, kit.Avatar(creator, kit.KindMember, ui.SizeXS), kit.ValueText("v", orDash(creator), creator == ""),
			ui.Text{Common: ui.Common{Key: "d", Role: kit.RoleCaption}, Text: s.CreatedAt.Local().Format("2 Jan 2006"), Lines: 1}),
	}
	members, st := c.Store.SquadMembers(s.ID)
	var mem tern.Element
	switch {
	case !st.Loaded && st.Err != nil:
		mem = kit.Failed("members", st.Err)
	case !st.Loaded:
		mem = kit.Loading("members")
	case len(members) == 0:
		mem = emptyBlock("e", ui.IconName("users"), "No members.")
	default:
		rows := make([]tern.Element, len(members))
		for i, m := range members {
			role := kit.Humanize(m.Role)
			if m.MemberID == s.LeaderID {
				role = "Leader"
			}
			name := q.ActorName(m.MemberType, m.MemberID)
			kids := []tern.Element{kit.Avatar(name, m.MemberType, ui.SizeMD),
				ui.Text{Common: ui.Common{Key: "n", Role: "ag.body", Title: name, Grow: 1, Basis: ui.BasisFrac(0), Min: &ui.Bounds{W: ui.Ch(0)}}, Text: orDash(name), Lines: 1, Truncate: ui.TruncateEnd},
				ui.Text{Common: ui.Common{Key: "k", Role: "ag.cap"}, Text: kit.Humanize(m.MemberType), Lines: 1}}
			if role != "" {
				tone := "muted"
				if role == "Leader" {
					tone = "brand"
				}
				kids = append(kids, el.Span{Class: "ag-role", Attrs: map[string]any{"data-t": tone}, Text: role})
			}
			rows[i] = ui.Row{Common: ui.Common{Key: "m-" + m.ID + m.MemberID, Role: "ag.item.static"}, Gap: ui.GapMD, Align: ui.AlignCenter, Children: kids}
		}
		mem = ui.Col{Common: ui.Common{Key: "card", Role: "ag.card"}, Gap: ui.GapNone, Children: rows}
	}
	main := []tern.Element{kit.Section("members", "Members", fmt.Sprint(len(members)), nil, mem)}
	if s.Instructions != "" {
		main = append(main, ui.Section{Common: ui.Common{Key: "ins"}, Head: ui.T("Instructions"), Collapsible: true, Collapsed: true, Children: []tern.Element{ui.Md{Common: ui.Common{Key: "md"}, Text: s.Instructions}}})
	}
	return objectPage("squad-"+s.ID, sz, side, header, props, main...)
}

// ---- runtimes ----

// healthChip words a runtime's health (derive-health.ts) as a status chip.
func healthChip(h string) (string, string) {
	switch h {
	case "online":
		return "Online", "success"
	case "recently_lost":
		return "Recently lost", "warning"
	case "long_offline":
		return "Offline (long)", "muted"
	}
	return "Offline", "muted"
}

func runtimeCols(cols int) []gcol {
	out := []gcol{{id: "name", head: "Name"}, {id: "status", head: "Status", w: 16}}
	if cols < 84 {
		return out
	}
	out = append(out, gcol{id: "provider", head: "CLI", w: 12})
	if cols >= 130 {
		out = append(out, gcol{id: "mode", head: "Mode", w: 10}, gcol{id: "device", head: "Device", w: 22})
	}
	return append(out, gcol{id: "seen", head: "Last seen", w: 12}, gcol{id: "agents", head: "Agents", w: 7, end: true})
}

func (v *view) runtimes(c *app.Ctx, sz app.Size, now time.Time) (tern.Element, func(app.Size, bool, float64) tern.Element, int) {
	rts, st := c.Store.Runtimes()
	switch {
	case !st.Loaded && st.Err != nil:
		return kit.Failed("runtimes", st.Err), nil, 0
	case !st.Loaded:
		return kit.Loading("runtimes"), nil, 0
	case len(rts) == 0:
		return kit.Empty("No runtimes", "A runtime is a machine running the Multica daemon. None is registered."), nil, 0
	}
	agents, _ := c.Store.Agents()
	q := c.Store.QueryContext()
	ids := make([]string, len(rts))
	for i := range rts {
		ids[i] = rts[i].ID
	}
	sel := v.pickSel(ids)
	grid := v.grid(c, sz, runtimeCols(sz.Cols), ids, sel, func(i int) map[string][]tern.Element {
		rt := &rts[i]
		n := 0
		for j := range agents {
			if agents[j].RuntimeID == rt.ID && agents[j].ArchivedAt.IsZero() {
				n++
			}
		}
		h, tone := healthChip(runtimeHealth(rt, now))
		seen := "now"
		if rt.Status != "online" {
			seen = when(rt.LastSeenAt, now)
		}
		ico := ui.IconName("laptop")
		if rt.RuntimeMode == "cloud" {
			ico = ui.IconName("server")
		}
		name := []tern.Element{icon(ico, "ag.ico.lg"),
			ui.Text{Common: ui.Common{Key: "n", Role: "ag.name", Title: rt.DisplayName(), Shrink: new(0.0), Max: &ui.Bounds{W: ui.Ch(30)}}, Text: rt.DisplayName(), Lines: 1, Truncate: ui.TruncateEnd}}
		if o := ownerName(q, rt.OwnerID); o != "—" {
			name = append(name, txt("o", o, "ag.cap"))
		}
		return map[string][]tern.Element{
			"name":     name,
			"status":   {chip(h, tone)},
			"provider": {txt("p", orDash(rt.Provider), "")},
			"mode":     {txt("m", kit.Humanize(orDash(rt.RuntimeMode)), "")},
			"device":   {txt("d", orDash(rt.DeviceInfo), "ag.code")},
			"seen":     {txt("s", seen, "")},
			"agents":   {txt("a", fmt.Sprint(n), "ag.num")},
		}
	}, false)
	return grid, nil, len(rts)
}
