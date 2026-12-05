package autopilots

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
)

// The web's autopilot pages (autopilots-page.tsx collection grid, autopilot-detail-page.tsx object page)
// as composite kit rows: 36 px rows with avatars, glyphs and dots, a header block, bordered cards for the
// runbook, triggers and run history, and a Properties panel (right of the page at Wide, under the header
// otherwise). Styles: autopilots.css (sheet 50-autopilots).

func (v *view) Render(c *app.Ctx, sz app.Size) []tern.Element {
	v.mu.Lock()
	defer v.mu.Unlock()
	all, st := c.Store.Autopilots()
	list := visible(all, v.scope, v.filt, v.by, v.desc)
	head := v.head(c, sz, all, list)
	switch {
	case !st.Loaded && st.Err != nil:
		return page(head, kit.Failed("autopilots", st.Err))
	case !st.Loaded:
		return page(head, kit.Loading("autopilots"))
	case len(all) == 0:
		return page(head, ui.Empty{CommonWithoutTitle: ui.CommonWithoutTitle{Key: "empty"}, Variant: ui.EmptyCenter, Icon: new(ui.IconName("bolt")), Title: ui.T("No autopilots yet"),
			Text:     ui.T("An autopilot runs an agent on a schedule, a webhook or on demand."),
			Children: []tern.Element{v.newButton(c, false)}})
	}
	a := v.selected(c, list)
	if a == nil {
		return page(head, kit.Empty("No autopilots match", fmt.Sprintf("Nothing in “%s” with %d filter(s). F clears filters, s changes scope.", kit.Humanize(v.scope), v.filt.active())))
	}
	now := c.Store.Now()
	issue := func() tern.Element {
		if v.panel == nil {
			return kit.Empty("Issue detail unavailable", "The shared issue panel is not built into this binary.")
		}
		return v.panel.Render(c, sz)
	}
	avail := availLines(sz)
	listRows := min(len(list), max(3, int(avail/2)-2))
	switch sz.Density {
	case app.Compact:
		switch v.focus {
		case onDetail:
			return page(v.crumb(c, a.Title, ""), bound("body", avail, v.detail(c, sz, a, now, false, avail)))
		case onIssue:
			return page(v.crumb(c, a.Title, v.panelIdent()), issue())
		}
		return page(head, bound("body", avail, v.grid(c, sz, list, now, listRows)))
	case app.Normal:
		if v.focus == onIssue {
			return page(v.crumb(c, a.Title, v.panelIdent()), issue())
		}
		// The companion keeps the list and shows the selection's page under it.
		listRows = min(len(list), max(3, int(avail/8)))
		g := v.grid(c, sz, list, now, listRows)
		return page(head, bound("body", avail, g, v.detail(c, sz, a, now, false, avail-gridLines(listRows))))
	}
	// Wide: the web's two pages, the collection and the autopilot (Properties on its right).
	switch v.focus {
	case onIssue:
		half := app.Size{Cols: sz.Cols / 2, Rows: sz.Rows, Density: app.DensityFor(sz.Cols / 2)}
		return []tern.Element{ui.Row{Common: ui.Common{Key: "md"}, Gap: ui.GapLG, Align: ui.AlignStart, Children: []tern.Element{
			ui.Col{Common: ui.Common{Key: "l", Basis: ui.BasisFrac(0.45), Grow: 1}, Gap: ui.GapMD, Children: []tern.Element{v.crumb(c, a.Title, ""), bound("body", avail, v.detail(c, half, a, now, false, avail))}},
			ui.Col{Common: ui.Common{Key: "r", Basis: ui.BasisFrac(0.55), Grow: 1}, Gap: ui.GapSM, Children: []tern.Element{v.crumb(c, a.Title, v.panelIdent()), issue()}},
		}}}
	case onDetail:
		return page(v.crumb(c, a.Title, ""), bound("body", avail, v.detail(c, sz, a, now, true, avail)))
	}
	return page(head, bound("body", avail, v.grid(c, sz, list, now, listRows)))
}

// page stacks the view's blocks with the web page rhythm.
func page(els ...tern.Element) []tern.Element {
	return []tern.Element{ui.Col{Common: ui.Common{Key: "page", Role: "ap.page"}, Gap: ui.GapMD, Children: els}}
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
func bound(key string, lines float64, els ...tern.Element) tern.Element {
	return ui.Scroll{Common: ui.Common{Key: key, Role: "ap.scroll", Max: &ui.Bounds{H: ui.Lines(lines)}}, Gap: ui.GapLG, Children: els}
}

// Line estimates (sans lines of ~18 px) used to size the windows so a page fits without scrolling.
func gridLines(rows int) float64 { return 2.2 + 2.1*float64(rows) }

func (v *view) panelIdent() string {
	if v.panel == nil {
		return ""
	}
	return v.panel.Ident()
}

// crumb is the web's breadcrumb for drill-in states ("Autopilots › Title › NW-12"); clicking it goes back.
func (v *view) crumb(c *app.Ctx, title, ident string) tern.Element {
	spans := []ui.Span{kit.Muted("‹ Autopilots"), kit.Muted("  ›  "), kit.Sp(title, "")}
	if ident != "" {
		spans = append(spans, kit.Muted("  ›  "), kit.Sp(ident, ""))
	}
	return ui.Text{Common: ui.Common{Key: "crumb", Role: "ap.crumb", OnClick: func(*tern.Action) {
		v.mu.Lock()
		if v.focus == onIssue {
			v.focus = onDetail
		} else {
			v.focus = onList
		}
		v.mu.Unlock()
		c.Redraw()
	}}, Spans: spans, Lines: 1, Truncate: ui.TruncateEnd}
}

func (v *view) newButton(c *app.Ctx, iconOnly bool) tern.Element {
	b := ui.Button{Common: ui.Common{Key: "new", OnClick: func(*tern.Action) {
		v.mu.Lock()
		v.openCreate(c)
		v.mu.Unlock()
		c.Redraw()
	}}, Text: "New autopilot", Icon: ui.IconPlus, Keys: []string{"n"}, Variant: ui.ButtonPrimary, Size: ui.SizeSM}
	if iconOnly {
		b.Text, b.Keys, b.Title = "", nil, "New autopilot (n)"
	}
	return b
}

// head is the page header: title, the filter/sort state, the scope switch with counts, New autopilot.
func (v *view) head(c *app.Ctx, sz app.Size, all, list []domain.Autopilot) tern.Element {
	n := map[string]int{"all": len(all)}
	for i := range all {
		n[all[i].Status]++
	}
	meta := ""
	if f := v.filt.active(); f > 0 {
		meta = fmt.Sprintf("%d of %d · %d filter", len(list), len(all), f)
		if f > 1 {
			meta += "s"
		}
	}
	tabs := make([]ui.Tab, len(scopes))
	for i, s := range scopes {
		label := ui.Spans(kit.Sp(kit.Humanize(s), ""), kit.Muted(fmt.Sprintf(" %d", n[s])))
		if sz.Density == app.Compact {
			label = ui.T(kit.Humanize(s))
		}
		tabs[i] = ui.Tab{ID: s, Label: label}
	}
	scope := ui.Tabs{Common: ui.Common{Key: "scope", OnSelect: func(ev *tern.Select) {
		v.mu.Lock()
		v.scope = ev.Item
		v.mu.Unlock()
		c.Redraw()
	}}, Items: tabs, Active: v.scope, Variant: ui.TabsSegmented}
	return kit.Head("Autopilots", meta, scope, v.newButton(c, sz.Density == app.Compact))
}

// ---- the collection grid ----

// gridCol is one column of the list grid: a fixed width in cells (0 = the growing name column).
type gridCol struct {
	id, head string
	w        float64
	sort     sortField
}

// gridCols are the columns that fit cols cells (autopilots-page.tsx: under 672 px only Name and
// Assignee remain; Mode joins on wide pages).
func gridCols(cols int) []gridCol {
	out := []gridCol{{id: "name", head: "Name", sort: sortName}, {id: "who", head: "Assignee", w: 17}}
	if cols < 84 {
		return out
	}
	out = append(out, gridCol{id: "trigger", head: "Trigger", w: 24}, gridCol{id: "last", head: "Last run", w: 11, sort: sortLast},
		gridCol{id: "next", head: "Next run", w: 12, sort: sortNext})
	if cols >= 140 {
		out = append(out, gridCol{id: "mode", head: "Mode", w: 12})
	}
	return out
}

// cell is a fixed-width grid cell (w cells; 0 grows and truncates).
func cell(key string, w float64, kids ...tern.Element) tern.Element {
	cm := ui.Common{Key: key, Role: "ap.cell"}
	if w > 0 {
		cm.Min, cm.Max, cm.Shrink = &ui.Bounds{W: ui.Ch(w)}, &ui.Bounds{W: ui.Ch(w)}, new(0.0)
	} else {
		cm.Grow, cm.Basis, cm.Min = 1, ui.BasisFrac(0), &ui.Bounds{W: ui.Ch(0)}
	}
	return ui.Row{Common: cm, Gap: ui.GapSM, Align: ui.AlignCenter, Children: kids}
}

// cellText is a cell's one-line text in the grid's muted 13 px.
func cellText(key, text, role string) tern.Element {
	if role == "" {
		role = "ap.val"
	}
	return ui.Text{Common: ui.Common{Key: key, Role: role, Title: text, Grow: 1, Basis: ui.BasisFrac(0)}, Text: text, Lines: 1, Truncate: ui.TruncateEnd}
}

// dot is the web's 6 px status dot in a tone (success, danger, warning, brand, muted).
func dot(tone, title string) tern.Element {
	return spanEl("ap-dot", title, map[string]any{"data-t": tone})
}

func (v *view) grid(c *app.Ctx, sz app.Size, list []domain.Autopilot, now time.Time, size int) tern.Element {
	cols := gridCols(sz.Cols)
	q := c.Store.QueryContext()
	head := make([]tern.Element, len(cols))
	for i, gc := range cols {
		text := gc.head
		role := "ap.colhead"
		if gc.sort != "" && gc.sort == v.by {
			text += map[bool]string{true: " ↓", false: " ↑"}[v.desc]
			role = "ap.colhead.on"
		}
		h := ui.Text{Common: ui.Common{Key: "t", Role: role}, Text: text, Lines: 1}
		hc := cell(gc.id, gc.w, h)
		if gc.sort != "" {
			s := gc.sort
			r := hc.(ui.Row)
			r.OnClick = func(*tern.Action) {
				v.mu.Lock()
				if v.by == s {
					v.desc = !v.desc
				} else {
					v.by, v.desc = s, s.defaultDesc()
				}
				v.mu.Unlock()
				c.Redraw()
			}
			hc = r
		}
		head[i] = hc
	}
	rows := []tern.Element{ui.Row{Common: ui.Common{Key: "cols", Role: "ap.cols"}, Gap: ui.GapMD, Align: ui.AlignCenter, Children: head}}
	cur := idx(list, v.sel)
	lo, hi := kit.Page(cur, len(list), size)
	for i := lo; i < hi; i++ {
		a := &list[i]
		kids := make([]tern.Element, len(cols))
		for j, gc := range cols {
			kids[j] = v.gridCell(c, q.ActorName, a, gc, len(cols) == 2, now)
		}
		mark := ui.Mark("")
		if a.ID == v.sel {
			mark = kit.MarkSel
		}
		id := a.ID
		open := func(*tern.Action) {
			v.mu.Lock()
			v.sel, v.row, v.focus = id, "", onDetail
			if rs := v.detailRows(c, id); len(rs) > 0 {
				v.row = rs[0]
			}
			v.mu.Unlock()
			c.Redraw()
		}
		rows = append(rows, ui.Row{Common: ui.Common{Key: "r-" + id, Role: kit.RoleRow, Mark: mark,
			OnClick: func(ev *tern.Action) {
				v.mu.Lock()
				again := v.sel == id
				v.sel, v.row = id, ""
				if v.focus == onIssue {
					v.focus = onDetail
				}
				v.mu.Unlock()
				if again && sz.Density != app.Normal {
					open(ev) // a second click on the selected row opens it where the list hides the detail
					return
				}
				c.Redraw()
			},
			OnDblClick: open,
		}, Gap: ui.GapMD, Align: ui.AlignCenter, Children: kids})
	}
	if lo > 0 || hi < len(list) {
		rows = append(rows, ui.Text{Common: ui.Common{Key: "more", Role: "ap.more"}, Text: fmt.Sprintf("%d–%d of %d · j/k scrolls", lo+1, hi, len(list)), Lines: 1})
	}
	return ui.Col{Common: ui.Common{Key: "grid", Role: "ap.grid"}, Gap: ui.GapNone, Children: rows}
}

func (v *view) gridCell(c *app.Ctx, actorName func(typ, id string) string, a *domain.Autopilot, gc gridCol, narrow bool, now time.Time) tern.Element {
	switch gc.id {
	case "name":
		role := "ap.name"
		kids := []tern.Element{}
		if a.Status != "active" {
			role = "ap.name.off"
		}
		kids = append(kids, cellText("t", a.Title, role))
		if a.Status == "paused" {
			kids = append(kids, pausedChip(a))
		}
		if narrow && !a.LastRunAt.IsZero() {
			kids = append(kids, lastRunDot(a))
		}
		return cell("name", 0, kids...)
	case "who":
		name := actorName(a.AssigneeType, a.AssigneeID)
		return cell("who", gc.w, kit.AvatarOf(kit.Actor{Name: name, Kind: a.AssigneeType, Presence: presence(c, a.AssigneeType, a.AssigneeID)}, ui.SizeSM), cellText("n", name, ""))
	case "trigger":
		kind, text := listTrigger(c, a)
		if kind == "" {
			return cell("trigger", gc.w, cellText("t", text, "ap.faint"))
		}
		return cell("trigger", gc.w, icon(kindIcon(kind), "ap.ico"), cellText("t", text, ""))
	case "last":
		if a.LastRunAt.IsZero() {
			return cell("last", gc.w, cellText("t", "—", "ap.faint"))
		}
		return cell("last", gc.w, lastRunDot(a), cellText("t", agoShort(a.LastRunAt.Time, now), ""))
	case "next":
		if a.NextRunAt.IsZero() || a.Status != "active" {
			return cell("next", gc.w, cellText("t", "—", "ap.faint"))
		}
		return cell("next", gc.w, cellText("t", when(a.NextRunAt, now), ""))
	case "mode":
		return cell("mode", gc.w, cellText("t", modeLabel(a.ExecutionMode), ""))
	}
	return cell(gc.id, gc.w)
}

func lastRunDot(a *domain.Autopilot) tern.Element {
	st := ""
	if a.LastRunStatus != nil {
		st = *a.LastRunStatus
	}
	return dot(runDot(st), "Last run: "+runStatusLabel(st))
}

// pausedChip is the inline paused marker of the name cell (the web's amber pause icon, as a chip).
func pausedChip(a *domain.Autopilot) tern.Element {
	title := "Paused"
	if a.PauseReason != nil && *a.PauseReason != "" {
		title = pauseReasonText(*a.PauseReason)
	}
	return el.Span{Common: ui.Common{Title: title}, Class: "ap-paused", Children: []tern.Element{icon(ui.IconPause, ""), el.Span{Class: "ap-paused-t", Text: "Paused"}}}
}

// pauseReasonText words the server's pause reasons like the web (status.paused_*).
func pauseReasonText(r string) string {
	switch r {
	case "agent_runtime_required":
		return "Paused — the assignee needs a runtime"
	case "project_archived":
		return "Paused — its project is archived"
	}
	return "Paused: " + kit.Humanize(r)
}

// agoShort is the web's timeAgo: "2d ago", "just now".
func agoShort(t, now time.Time) string {
	if now.Sub(t) < time.Minute {
		return "just now"
	}
	return kit.Ago(t, now) + " ago"
}

// ---- detail: the object page ----

// detail is the autopilot's page: header block, Properties (beside the page when side, else under the
// header), runbook card, triggers card and run history. avail is the height it may take (lines): the run
// history window gets what the blocks above leave.
func (v *view) detail(c *app.Ctx, sz app.Size, a *domain.Autopilot, now time.Time, side bool, avail float64) tern.Element {
	d, dst := c.Store.Autopilot(a.ID)
	if dst.Loaded {
		fresh := d.Autopilot // the detail copy is fresher (subscribers, can_write)
		if fresh.LastRunStatus == nil {
			fresh.LastRunStatus = a.LastRunStatus // the server's detail omits the list's last_run_status
		}
		a = &fresh
	}
	compact := sz.Density == app.Compact
	mainCols := sz.Cols
	if side {
		mainCols -= 46
	}
	used := 4.0 // header
	if compact {
		used = 6.5
	}
	main := []tern.Element{v.header(c, sz, a, d.Triggers, dst.Loaded)}
	if a.Status == "paused" && a.PauseReason != nil && *a.PauseReason != "" {
		used += 3.5
		main = append(main, ui.Row{Common: ui.Common{Key: "paused", Role: "ap.banner"}, Gap: ui.GapSM, Align: ui.AlignCenter, Children: []tern.Element{
			icon(ui.IconPause, "ap.ico.warn"),
			ui.Text{Common: ui.Common{Key: "t", Grow: 1, Basis: ui.BasisFrac(0)}, Text: pauseReasonText(*a.PauseReason) + ". Press e to activate it again (asks first).", Lines: 2},
		}})
	}
	props, nprops := v.props(c, sz, a, now, side)
	if !side {
		main = append(main, props)
		if compact || sz.Cols < 90 {
			used += 3 + 1.9*float64(nprops)
		} else {
			used += 3 + 1.9*float64((nprops+1)/2)
		}
	}
	rb, rbLines := v.runbook(a, compact, mainCols, avail)
	main = append(main, rb)
	used += rbLines
	switch {
	case !dst.Loaded && dst.Err != nil:
		main = append(main, kit.Section("triggers", "Triggers", "", nil, kit.Failed("triggers", dst.Err)))
		used += 7
	case !dst.Loaded:
		main = append(main, kit.Section("triggers", "Triggers", "", nil, kit.Loading("triggers")))
		used += 4
	default:
		main = append(main, v.triggers(c, sz, a, d.Triggers, now))
		used += 4 + 2.8*float64(max(1, len(d.Triggers)))
		if strings.HasPrefix(v.row, "t:") && v.focus == onDetail {
			if t := v.trigger(c, a.ID, strings.TrimPrefix(v.row, "t:")); t != nil && t.Kind == "webhook" {
				used += 4.5
			}
		}
	}
	used += 4 // run history head + gaps
	main = append(main, v.runs(c, sz, a, now, max(4, int((avail-used)/2.2))))
	body := ui.Col{Common: ui.Common{Key: "main", Grow: 1, Basis: ui.BasisFrac(0), Min: &ui.Bounds{W: ui.Ch(0)}}, Gap: ui.GapLG, Children: main}
	if !side {
		return ui.Col{Common: ui.Common{Key: "detail-" + a.ID, Role: "ap.detail"}, Gap: ui.GapLG, Children: []tern.Element{body}}
	}
	return ui.Row{Common: ui.Common{Key: "detail-" + a.ID, Role: "ap.detail"}, Gap: ui.GapNone, Align: ui.AlignStart, Children: []tern.Element{
		body,
		ui.Col{Common: ui.Common{Key: "side", Role: "ap.side", Min: &ui.Bounds{W: ui.Ch(40)}, Max: &ui.Bounds{W: ui.Ch(40)}, Shrink: new(0.0)}, Gap: ui.GapNone, Children: []tern.Element{props}},
	}}
}

// header is the web's ObjectIdentity: a rounded muted icon tile, the title and one muted line (trigger
// summary · what each run does), with Edit, Pause/Activate and the primary Run now.
func (v *view) header(c *app.Ctx, sz app.Size, a *domain.Autopilot, ts []domain.AutopilotTrigger, loaded bool) tern.Element {
	q := c.Store.QueryContext()
	kind := ""
	if len(ts) > 0 {
		kind = ts[0].Kind
	} else if !loaded && len(a.TriggerKinds) > 0 {
		kind = a.TriggerKinds[0]
	}
	tile := spanEl("ap-tile", "", nil, icon(kindIcon(kind), ""))
	summary := modeSummary(q.ActorName(a.AssigneeType, a.AssigneeID), a.ExecutionMode)
	if trig := triggersText(ts, loaded, a); trig != "" {
		summary = trig + " · " + summary
	}
	ident := ui.Col{Common: ui.Common{Key: "id", Grow: 1, Basis: ui.BasisFrac(0), Min: &ui.Bounds{W: ui.Ch(0)}}, Gap: ui.GapNone, Children: []tern.Element{
		ui.Text{Common: ui.Common{Key: "t", Role: kit.RoleTitle, Title: a.Title}, Text: a.Title, Lines: 2, Truncate: ui.TruncateEnd},
		ui.Text{Common: ui.Common{Key: "s", Role: "ap.sub", Title: summary}, Text: summary, Lines: 2, Truncate: ui.TruncateEnd},
	}}
	acts := v.actionButtons(c, a)
	if sz.Density == app.Compact {
		return ui.Col{Common: ui.Common{Key: "header", Role: "ap.header"}, Gap: ui.GapMD, Children: []tern.Element{
			ui.Row{Common: ui.Common{Key: "top"}, Gap: ui.GapMD, Align: ui.AlignCenter, Children: []tern.Element{tile, ident}}, acts}}
	}
	return ui.Row{Common: ui.Common{Key: "header", Role: "ap.header"}, Gap: ui.GapMD, Align: ui.AlignCenter, Children: []tern.Element{tile, ident, acts}}
}

// triggersText is the header's trigger summary: the first trigger in words (+N more), "Manual only".
func triggersText(ts []domain.AutopilotTrigger, loaded bool, a *domain.Autopilot) string {
	if !loaded {
		return ""
	}
	if len(ts) == 0 {
		return "Manual only"
	}
	s := triggerSummary(&ts[0])
	if len(ts) > 1 {
		s += fmt.Sprintf(" + %d more", len(ts)-1)
	}
	return s
}

// modeSummary is the web's detail.summary ("Atlas creates an issue each run").
func modeSummary(who, mode string) string {
	if who == "" {
		who = "The agent"
	}
	if mode == "run_only" {
		return who + " runs it without creating an issue"
	}
	return who + " creates an issue each run"
}

func (v *view) actionButtons(c *app.Ctx, a *domain.Autopilot) tern.Element {
	do := func(f func()) func(*tern.Action) {
		return func(*tern.Action) {
			v.mu.Lock()
			f()
			v.mu.Unlock()
			c.Redraw()
		}
	}
	toggle := "Pause"
	ico := ui.IconPause
	if a.Status != "active" {
		toggle, ico = "Activate", ui.IconPlay
	}
	run := ui.Button{Common: ui.Common{Key: "run", OnClick: do(func() { v.askRun(c, a) })}, Text: "Run now", Icon: ui.IconPlay, Keys: []string{"r"}, Variant: ui.ButtonPrimary, Size: ui.SizeSM}
	if a.Status != "active" {
		run.Disabled = ui.Because("Activate the autopilot to run it")
	}
	return ui.Row{Common: ui.Common{Key: "acts", Shrink: new(0.0)}, Gap: ui.GapSM, Align: ui.AlignCenter, Children: []tern.Element{
		ui.Button{Common: ui.Common{Key: "edit", OnClick: do(func() { v.openEdit(c, a) })}, Text: "Edit", Icon: ui.IconName("pen"), Keys: []string{"⇧E"}, Size: ui.SizeSM},
		ui.Button{Common: ui.Common{Key: "toggle", OnClick: do(func() { v.toggleEnabled(c, a) })}, Text: toggle, Icon: ico, Keys: []string{"e"}, Size: ui.SizeSM},
		run,
	}}
}

// props is the Properties panel (autopilot-detail-page.tsx properties): status toggle, agent, output
// mode, issue title, project, next/last run, subscribers, creator. Two columns when it sits under the
// header of a page wide enough.
func (v *view) props(c *app.Ctx, sz app.Size, a *domain.Autopilot, now time.Time, side bool) (tern.Element, int) {
	q := c.Store.QueryContext()
	do := func(f func()) func(*tern.Action) {
		return func(*tern.Action) {
			v.mu.Lock()
			f()
			v.mu.Unlock()
			c.Redraw()
		}
	}
	on := a.Status == "active"
	rows := []tern.Element{
		kit.PropertyRow("status", "Status", do(func() { v.toggleEnabled(c, a) }),
			spanEl("ap-toggle", map[bool]string{true: "Active: e pauses", false: "Paused: e activates (asks first)"}[on], map[string]any{"data-on": map[bool]string{true: "1", false: "0"}[on]}),
			kit.ValueText("v", kit.Humanize(a.Status), false)),
	}
	who := q.ActorName(a.AssigneeType, a.AssigneeID)
	rows = append(rows, kit.PropertyRow("agent", map[bool]string{true: "Squad", false: "Agent"}[a.AssigneeType == "squad"], nil,
		kit.AvatarOf(kit.Actor{Name: who, Kind: a.AssigneeType, Presence: presence(c, a.AssigneeType, a.AssigneeID)}, ui.SizeSM), kit.ValueText("v", orDash(who), who == "")))
	modeIco := ui.IconName("file-plus")
	if a.ExecutionMode == "run_only" {
		modeIco = ui.IconPlay
	}
	rows = append(rows, kit.PropertyRow("mode", "Output mode", nil, icon(modeIco, "ap.ico"), kit.ValueText("v", modeLabel(a.ExecutionMode), false)))
	if a.ExecutionMode == "create_issue" {
		tmpl := deref(a.IssueTitleTemplate)
		if tmpl == "" {
			rows = append(rows, kit.PropertyRow("tmpl", "Issue title", nil, kit.ValueText("v", "Autopilot title", true)))
		} else {
			rows = append(rows, kit.PropertyRow("tmpl", "Issue title", nil, ui.Text{Common: ui.Common{Key: "v", Role: "ap.code", Title: tmpl}, Text: tmpl, Lines: 1, Truncate: ui.TruncateEnd}))
		}
	}
	if a.ProjectID != nil && *a.ProjectID != "" {
		title := "Unavailable project"
		if p := q.Projects[*a.ProjectID]; p != nil {
			title = p.Title
		}
		rows = append(rows, kit.PropertyRow("project", "Project", nil, kit.ProjectChip(title)))
	} else {
		rows = append(rows, kit.PropertyRow("project", "Project", nil, icon(ui.IconFolder, "ap.ico"), kit.ValueText("v", "No project", true)))
	}
	if on && !a.NextRunAt.IsZero() {
		rows = append(rows, kit.PropertyRow("next", "Next run", nil, kit.ValueText("v", when(a.NextRunAt, now), false)))
	} else {
		rows = append(rows, kit.PropertyRow("next", "Next run", nil, kit.ValueText("v", "—", true)))
	}
	if a.LastRunAt.IsZero() {
		rows = append(rows, kit.PropertyRow("last", "Last run", nil, kit.ValueText("v", "Never", true)))
	} else {
		st := deref(a.LastRunStatus)
		val := agoShort(a.LastRunAt.Time, now)
		if l := runStatusLabel(st); l != "" {
			val += " · " + l
		}
		rows = append(rows, kit.PropertyRow("last", "Last run", nil, dot(runDot(st), runStatusLabel(st)), kit.ValueText("v", val, false)))
	}
	if len(a.Subscribers) == 0 {
		rows = append(rows, kit.PropertyRow("subs", "Subscribers", nil, kit.ValueText("v", "None", true)))
	} else {
		actors := make([]kit.Actor, len(a.Subscribers))
		names := make([]string, len(a.Subscribers))
		for i, s := range a.Subscribers {
			actors[i] = kit.Actor{Name: q.ActorName(s.UserType, s.UserID), Kind: s.UserType}
			names[i] = actors[i].Name
		}
		label := names[0]
		if len(names) > 1 {
			label = fmt.Sprintf("%d people", len(names))
		}
		rows = append(rows, kit.PropertyRow("subs", "Subscribers", nil, kit.Avatars(actors, ui.SizeXS, 3), ui.Text{Common: ui.Common{Key: "v", Title: strings.Join(names, ", ")}, Text: label, Lines: 1, Truncate: ui.TruncateEnd}))
	}
	creator := q.ActorName(a.CreatedByType, a.CreatedByID)
	rows = append(rows, kit.PropertyRow("creator", "Created by", nil, kit.Avatar(creator, a.CreatedByType, ui.SizeXS), kit.ValueText("v", orDash(creator), creator == ""),
		ui.Text{Common: ui.Common{Key: "d", Role: kit.RoleCaption}, Text: a.CreatedAt.Local().Format("2 Jan 2006"), Lines: 1}))

	if !side && sz.Density != app.Compact && sz.Cols >= 90 {
		half := (len(rows) + 1) / 2
		return kit.Section("props", "Properties", "", nil, ui.Row{Common: ui.Common{Key: "cols"}, Gap: ui.GapLG, Align: ui.AlignStart, Children: []tern.Element{
			ui.Col{Common: ui.Common{Key: "a", Grow: 1, Basis: ui.BasisFrac(0), Min: &ui.Bounds{W: ui.Ch(0)}}, Gap: ui.GapNone, Children: rows[:half]},
			ui.Col{Common: ui.Common{Key: "b", Grow: 1, Basis: ui.BasisFrac(0), Min: &ui.Bounds{W: ui.Ch(0)}}, Gap: ui.GapNone, Children: rows[half:]},
		}}), len(rows)
	}
	return kit.Section("props", "Properties", "", nil, rows...), len(rows)
}

// runbook is the prompt in a bordered card (ObjectSectionCard) or the dashed "No runbook yet." block,
// with its estimated height in lines. The card scrolls past a cap that leaves the triggers and run
// history room on a short pane (14 lines at most, 8 at Compact).
func (v *view) runbook(a *domain.Autopilot, compact bool, cols int, avail float64) (tern.Element, float64) {
	prompt := strings.TrimSpace(deref(a.Description))
	if prompt == "" {
		return kit.Section("prompt", "Runbook", "", nil, emptyBlock("e", ui.IconName("doc"), "No runbook yet. ⇧E edits the autopilot.")), 5.5
	}
	lines := min(14, max(6, avail/3.2))
	if compact {
		lines = min(lines, 8)
	}
	return kit.Section("prompt", "Runbook", "read by the agent on every run", nil, ui.Col{Common: ui.Common{Key: "card", Role: "ap.card"}, Gap: ui.GapNone, Children: []tern.Element{
		ui.Scroll{Common: ui.Common{Key: "ps", Role: "ap.prose", Max: &ui.Bounds{H: ui.Lines(lines)}}, Children: []tern.Element{ui.Md{Common: ui.Common{Key: "md"}, Text: prompt}}},
	}}), 4.5 + min(lines, proseLines(prompt, cols))
}

// proseLines estimates the height of Markdown text in cols cells, in region lines: wrapped lines (sans
// ~1.05 chars per cell) at Markdown's taller line height, plus paragraph spacing.
func proseLines(s string, cols int) float64 {
	per := max(20, int(float64(cols-6)*1.05))
	n, blank := 0, 0
	for _, l := range strings.Split(s, "\n") {
		if strings.TrimSpace(l) == "" {
			blank++
			continue
		}
		n += max(1, (len([]rune(l))+per-1)/per)
	}
	return float64(n)*1.3 + float64(blank)*0.7
}

// sourceLabel is the web's run_source label.
func sourceLabel(s string) string {
	if s == "api" {
		return "API"
	}
	return kit.Humanize(s)
}

// emptyBlock is the web's ObjectSectionEmpty: a dashed rounded block with an icon and one line.
func emptyBlock(key string, ico ui.IconName, text string, more ...tern.Element) tern.Element {
	kids := append([]tern.Element{icon(ico, "ap.ico"), ui.Text{Common: ui.Common{Key: "t", Role: "ap.val"}, Text: text}}, more...)
	return ui.Row{Common: ui.Common{Key: key, Role: "ap.empty"}, Gap: ui.GapSM, Align: ui.AlignCenter, Wrap: true, Children: kids}
}

func (v *view) triggers(c *app.Ctx, sz app.Size, a *domain.Autopilot, ts []domain.AutopilotTrigger, now time.Time) tern.Element {
	add := ui.Button{Common: ui.Common{Key: "add", OnClick: func(*tern.Action) {
		v.mu.Lock()
		v.openAddTrigger(c, a)
		v.mu.Unlock()
		c.Redraw()
	}}, Text: "Add trigger", Icon: ui.IconPlus, Keys: []string{"t"}, Variant: ui.ButtonQuiet, Size: ui.SizeXS}
	end := []tern.Element{add}
	if len(ts) == 0 {
		return kit.Section("triggers", "Triggers", "0", end, emptyBlock("e", ui.IconClock, "No triggers: it runs only with Run now. Add a schedule or a webhook to run it automatically."))
	}
	items := make([]tern.Element, 0, len(ts))
	for i := range ts {
		items = append(items, v.triggerItem(c, sz, a, &ts[i], now))
	}
	return kit.Section("triggers", "Triggers", fmt.Sprint(len(ts)), end, ui.Col{Common: ui.Common{Key: "card", Role: "ap.card"}, Gap: ui.GapNone, Children: items})
}

// triggerItem is the web's TriggerRow: kind icon, kind (medium), label, the schedule in words, the next
// run (or last fire), edit/delete; the cron fields (mono) or the webhook filters under it; the URL
// field when a webhook trigger is selected.
func (v *view) triggerItem(c *app.Ctx, sz app.Size, a *domain.Autopilot, t *domain.AutopilotTrigger, now time.Time) tern.Element {
	key := "t:" + t.ID
	line := []tern.Element{icon(kindIcon(t.Kind), "ap.ico"), ui.Text{Common: ui.Common{Key: "k", Role: "ap.strong"}, Text: kindLabel(t.Kind), Lines: 1}}
	if l := deref(t.Label); l != "" {
		line = append(line, ui.Text{Common: ui.Common{Key: "l", Role: "ap.val", Title: l, Shrink: new(2.0)}, Text: "(" + l + ")", Lines: 1, Truncate: ui.TruncateEnd})
	}
	if !t.Enabled {
		line = append(line, kit.Chip("Disabled", ""))
	}
	detail, next := "", ""
	switch t.Kind {
	case "schedule":
		detail = triggerSummary(t)
		if t.Enabled && a.Status == "active" && !t.NextRunAt.IsZero() {
			next = "Next " + when(t.NextRunAt, now)
		}
	case "webhook":
		detail = summarizeFilters(t.EventFilters)
		next = "Never fired"
		if !t.LastFiredAt.IsZero() {
			next = "Fired " + agoShort(t.LastFiredAt.Time, now)
		}
	case "api":
		detail = "Deprecated: use Run now or a webhook"
	}
	line = append(line, ui.Text{Common: ui.Common{Key: "d", Role: "ap.val", Title: detail, Grow: 1, Basis: ui.BasisFrac(0), Min: &ui.Bounds{W: ui.Ch(0)}}, Text: detail, Lines: 1, Truncate: ui.TruncateEnd})
	if next != "" && sz.Density != app.Compact {
		line = append(line, ui.Text{Common: ui.Common{Key: "n", Role: kit.RoleCaption}, Text: next, Lines: 1})
	}
	tid := t.ID
	btn := func(k string, ico ui.IconName, title string, f func()) tern.Element {
		return ui.Button{Common: ui.Common{Key: k, Title: title, OnClick: func(*tern.Action) {
			v.mu.Lock()
			v.focus, v.row = onDetail, key
			f()
			v.mu.Unlock()
			c.Redraw()
		}}, Icon: ico, Variant: ui.ButtonQuiet, Size: ui.SizeXS}
	}
	if t.Kind != "api" {
		line = append(line, btn("edit", ui.IconName("pen"), "Edit trigger (enter)", func() { v.editTrigger(c, a.ID, tid) }))
	}
	line = append(line, btn("del", ui.IconTrash, "Delete trigger (d)", func() {
		if tr := v.trigger(c, a.ID, tid); tr != nil {
			v.askDeleteTrigger(c, a, tr)
		}
	}))
	kids := []tern.Element{ui.Row{Common: ui.Common{Key: "l1"}, Gap: ui.GapSM, Align: ui.AlignCenter, Children: line}}
	if t.Kind == "schedule" && t.CronExpression != nil {
		zone, body := splitTZ(*t.CronExpression)
		if zone == "" {
			zone = deref(t.Timezone)
		}
		sub := body
		if zone != "" {
			sub += "   " + zone
		}
		kids = append(kids, ui.Text{Common: ui.Common{Key: "cron", Role: "ap.cron"}, Text: sub, Lines: 1})
	}
	if next != "" && sz.Density == app.Compact {
		kids = append(kids, ui.Text{Common: ui.Common{Key: "n", Role: "ap.cron.sans"}, Text: next, Lines: 1})
	}
	if t.Kind == "webhook" && v.focus == onDetail && v.row == key {
		kids = append(kids, v.urlField(c, t))
	}
	mark := ui.Mark("")
	if v.focus == onDetail && v.row == key {
		mark = kit.MarkSel
	}
	return ui.Col{Common: ui.Common{Key: key, Role: "ap.item", Mark: mark, OnClick: func(*tern.Action) {
		v.mu.Lock()
		v.focus, v.row = onDetail, key
		v.mu.Unlock()
		c.Redraw()
	}, OnDblClick: func(*tern.Action) {
		v.mu.Lock()
		v.focus, v.row = onDetail, key
		v.editTrigger(c, a.ID, tid)
		v.mu.Unlock()
		c.Redraw()
	}}, Gap: ui.GapXS, Children: kids}
}

// urlField shows the selected webhook trigger's URL, masked until revealed (v), with Tern's copy button.
func (v *view) urlField(c *app.Ctx, t *domain.AutopilotTrigger) tern.Element {
	u := webhookURL(c, t)
	if u == "" {
		return ui.Text{Common: ui.Common{Key: "url", Role: "ap.val"}, Text: "No webhook URL on this trigger."}
	}
	shown := u
	if !v.reveal[t.ID] {
		shown = maskURL(u)
	}
	btns := []ui.FieldButton{{Act: "reveal", Text: map[bool]string{true: "Hide", false: "Show"}[v.reveal[t.ID]], Keys: []string{"v"}}}
	if v.reveal[t.ID] {
		btns = append(btns, ui.FieldButton{Act: "copy", Text: "Copy", Icon: ui.IconCopy})
	}
	return ui.Col{Common: ui.Common{Key: "url", Role: "ap.url"}, Gap: ui.GapXS, Children: []tern.Element{
		ui.Input{Common: ui.Common{Key: "u", OnAction: map[string]func(*tern.Action){"reveal": func(*tern.Action) {
			v.mu.Lock()
			v.reveal[t.ID] = !v.reveal[t.ID]
			v.mu.Unlock()
			c.Redraw()
		}}}, Mono: true, Field: ui.Field{Text: shown, Readonly: true, Variant: ui.InputField, Buttons: btns}},
		ui.Text{Common: ui.Common{Key: "h", Role: kit.RoleCaption}, Text: "Anyone with this URL can start a run. ⇧R rotates it; y opens it to copy."},
	}}
}

func (v *view) runs(c *app.Ctx, sz app.Size, a *domain.Autopilot, now time.Time, size int) tern.Element {
	runs, st := c.Store.AutopilotRuns(a.ID)
	section := func(meta string, children ...tern.Element) tern.Element {
		return kit.Section("runs", "Run history", meta, nil, children...)
	}
	switch {
	case !st.Loaded && st.Err != nil:
		return section("", kit.Failed("runs", st.Err))
	case !st.Loaded:
		return section("", kit.Loading("runs"))
	case len(runs) == 0:
		return section("0", emptyBlock("e", ui.IconPlay, "No runs yet. Press", kit.Kbd("r"), ui.Text{Common: ui.Common{Key: "t2", Role: "ap.val"}, Text: "to run now (asks first)."}))
	}
	shown, skipped := splitRuns(runs)
	type item struct {
		id string
		r  *domain.AutopilotRun
	}
	var items []item
	for i := range shown {
		items = append(items, item{"r:" + shown[i].ID, &shown[i]})
	}
	if len(skipped) > 0 {
		items = append(items, item{"skipped", nil})
		if v.skippedOpen {
			for i := range skipped {
				items = append(items, item{"r:" + skipped[i].ID, &skipped[i]})
			}
		}
	}
	cur := 0
	for i, it := range items {
		if it.id == v.row {
			cur = i
		}
	}
	lo, hi := kit.Page(cur, len(items), size)
	rows := make([]tern.Element, 0, hi-lo+1)
	for _, it := range items[lo:hi] {
		if it.r == nil {
			rows = append(rows, v.skippedRow(c, a.ID, skipped, now))
			continue
		}
		rows = append(rows, v.runRow(c, sz, a.ID, it.r, now))
	}
	kids := []tern.Element{ui.Col{Common: ui.Common{Key: "card", Role: "ap.card"}, Gap: ui.GapNone, Children: rows}}
	if lo > 0 || hi < len(items) {
		kids = append(kids, ui.Text{Common: ui.Common{Key: "more", Role: "ap.more"}, Text: fmt.Sprintf("%d–%d of %d · j/k scrolls", lo+1, hi, len(items)), Lines: 1})
	}
	if r := v.run(c, a.ID, strings.TrimPrefix(v.row, "r:")); r != nil && v.focus == onDetail && strings.HasPrefix(v.row, "r:") {
		if el := runResult(r); el != nil {
			kids = append(kids, el)
		}
	}
	return section(fmt.Sprint(len(runs)), kids...)
}

// rowMark is the Mark of a detail row under the cursor.
func (v *view) rowMark(key string) ui.Mark {
	if v.focus == onDetail && v.row == key {
		return kit.MarkSel
	}
	return ""
}

// runRow is the web's RunRow: status glyph, when (caption), the run's issue (id + title) or its failure
// (red) or status, the source and the duration (captions).
func (v *view) runRow(c *app.Ctx, sz app.Size, apID string, r *domain.AutopilotRun, now time.Time) tern.Element {
	key := "r:" + r.ID
	kids := []tern.Element{
		runGlyph(r.Status),
		cell("when", 12, cellText("t", when(r.TriggeredAt, now), "ap.cap")),
	}
	var res []tern.Element
	switch {
	case r.IssueID != nil && *r.IssueID != "":
		ident, title := issueRef(c, *r.IssueID)
		if ident == "" {
			res = []tern.Element{cellText("t", "Issue loading…", "ap.val")}
		} else {
			res = []tern.Element{ui.Text{Common: ui.Common{Key: "id", Role: "ap.cap", Shrink: new(0.0)}, Text: ident, Lines: 1}, cellText("t", title, "ap.body")}
		}
	case r.FailureReason != nil && *r.FailureReason != "":
		res = []tern.Element{cellText("t", *r.FailureReason, map[bool]string{true: "ap.err", false: "ap.val"}[r.Status == "failed"])}
	case len(r.Result) > 0 && string(r.Result) != "null":
		res = []tern.Element{cellText("t", runStatusLabel(r.Status)+" · result (enter)", "ap.body")}
	default:
		res = []tern.Element{cellText("t", runStatusLabel(r.Status), "ap.body")}
	}
	kids = append(kids, cell("res", 0, res...))
	if sz.Density != app.Compact {
		kids = append(kids, cell("src", 9, cellText("t", sourceLabel(r.Source), "ap.cap")))
	}
	took := ""
	switch {
	case !r.CompletedAt.IsZero() && !r.TriggeredAt.IsZero():
		took = kit.Span(r.CompletedAt.Sub(r.TriggeredAt.Time))
	case r.Status == "running":
		took = kit.Span(now.Sub(r.TriggeredAt.Time)) + "…"
	}
	kids = append(kids, cell("took", 7, ui.Text{Common: ui.Common{Key: "t", Role: "ap.cap.end", Grow: 1}, Text: took, Lines: 1}))
	return ui.Row{Common: ui.Common{Key: key, Role: "ap.item", Mark: v.rowMark(key), Title: runStatusLabel(r.Status),
		OnClick: func(*tern.Action) {
			v.mu.Lock()
			again := v.focus == onDetail && v.row == key
			v.focus, v.row = onDetail, key
			if again {
				v.activateRow(c, apID)
			}
			v.mu.Unlock()
			c.Redraw()
		}}, Gap: ui.GapMD, Align: ui.AlignCenter, Children: kids}
}

// skippedRow is the folded group of skipped runs (RunHistoryList's skipped group).
func (v *view) skippedRow(c *app.Ctx, apID string, skipped []domain.AutopilotRun, now time.Time) tern.Element {
	chev := ui.IconChevR
	if v.skippedOpen {
		chev = ui.IconChev
	}
	return ui.Row{Common: ui.Common{Key: "skipped", Role: "ap.item.skip", Mark: v.rowMark("skipped"), OnClick: func(*tern.Action) {
		v.mu.Lock()
		v.focus, v.row = onDetail, "skipped"
		v.skippedOpen = !v.skippedOpen
		v.mu.Unlock()
		c.Redraw()
	}}, Gap: ui.GapMD, Align: ui.AlignCenter, Children: []tern.Element{
		icon(chev, "ap.ico"),
		cell("when", 12, cellText("t", when(skipped[0].TriggeredAt, now), "ap.cap")),
		cell("res", 0, ui.Text{Common: ui.Common{Key: "t", Role: "ap.strong.muted"}, Text: fmt.Sprintf("%d skipped runs", len(skipped)), Lines: 1}),
		icon(ui.IconName("slash-circle"), "ap.ico"),
	}}
}

// runGlyph is a run's status as the web draws it: a colored 16 px status icon (here a ring/disc in the
// run tone; a spinner-like ring while running).
func runGlyph(status string) tern.Element {
	return spanEl("ap-run", runStatusLabel(status), map[string]any{"data-s": runDot(status)})
}

// runResult is the selected run's failure reason or result payload (run_only runs have no issue).
func runResult(r *domain.AutopilotRun) tern.Element {
	var parts []tern.Element
	if r.FailureReason != nil && *r.FailureReason != "" {
		parts = append(parts, ui.Text{Common: ui.Common{Key: "why", Role: map[bool]string{true: "ap.err", false: "ap.val"}[r.Status == "failed"]}, Text: runStatusLabel(r.Status) + ": " + *r.FailureReason})
	}
	if len(r.Result) > 0 && string(r.Result) != "null" {
		parts = append(parts, ui.JSON{Common: ui.Common{Key: "res"}, Value: r.Result})
	}
	if len(parts) == 0 {
		return nil
	}
	return ui.Col{Common: ui.Common{Key: "runres", Role: "ap.card.pad"}, Gap: ui.GapSM, Children: parts}
}
