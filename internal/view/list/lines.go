package list

import (
	"fmt"
	"slices"
	"strings"

	"github.com/stencil-hq/tern-sdk/go/tern"
	"github.com/stencil-hq/tern-sdk/go/tern/el"
	"github.com/stencil-hq/tern-sdk/go/tern/ui"

	"github.com/theblazehen/tern-multica/internal/app"
	"github.com/theblazehen/tern-multica/internal/domain"
	"github.com/theblazehen/tern-multica/internal/kit"
	"github.com/theblazehen/tern-multica/internal/store/query"
	"github.com/theblazehen/tern-multica/internal/view/list/filter"
)

// The List layout: the web's issue list (list-view.tsx, list-row.tsx) built from kit.GroupHeadWith
// and kit.IssueLine rows in a gapless col (32 px rows, 36 px group bars, no dividers), the
// checkbox in the priority slot (hover, or picked with x), the floating batch bar, the filter chip
// bar and the view header. A narrow master pane (the mail layout's middle list) uses the two-line
// email-style rows.

func init() { app.RegisterStyle("50-list", listCSS) }

// listCSS is the list's own sheet (the kit's rows, chips and group bars come from the theme).
const listCSS = `
.sf-col[data-role='list.lines'] { gap: 0; }
.sf-col[data-role='list.lines'] > .sf-row[data-role='mc.group'] { margin-top: 6px; }
.sf-col[data-role='list.lines'] > .sf-row[data-role='mc.group']:first-child { margin-top: 0; }
.sf-row[data-role='list.switch'] { height: 28px; padding: 0 8px; margin-left: -8px; gap: 6px; border-radius: 8px; transition: background-color 150ms ease; }
.sf-row[data-role='list.switch']:hover { background: var(--mc-hover); }
.sf-row[data-role='list.switch'] > .sf-icon { width: 15px; height: 15px; color: var(--mc-muted); }
.sf-row[data-role='list.switch'] > .sf-icon .ico { width: 15px; height: 15px; }
.sf-row[data-role='list.switch'] > .sf-icon[data-role='list.chev'] { width: 12px; height: 12px; color: var(--mc-faint); }
.sf-row[data-role='list.switch'] > .sf-icon[data-role='list.chev'] .ico { width: 12px; height: 12px; }
.sf-row[data-role='list.head.l'] { min-width: 0; }
.sf.sf-button[data-role='list.filterbtn.on'][data-variant] { color: #fff; background: var(--mc-brand); }
.sf.sf-button[data-role='list.filterbtn.on'][data-variant]:hover { color: #fff; background: rgb(from var(--mc-brand) r g b / 88%); }
.sf.sf-button[data-role='list.filterbtn.on'] .ico { color: #fff; }
.sf-row[data-role='list.more'] { min-height: 30px; padding: 0 16px 0 40px; gap: 8px; border-radius: 6px; font-size: 12.5px; color: var(--mc-muted); transition: background-color 150ms ease; }
.sf-row[data-role='list.more']:hover { background: var(--mc-hover); color: var(--mc-fg); }
.sf-row[data-role='list.more'][data-mark~='cursor'] { box-shadow: inset 0 0 0 1px rgb(from var(--mc-ring) r g b / 60%); }
.sf-row[data-role='list.more'] > .sf-icon { width: 12px; height: 12px; }
.sf-text[data-role='list.foot'] { padding: 2px 16px 0; font-size: 11.5px; color: var(--mc-faint); }
.sf-row[data-role='list.batch'] { gap: 2px; padding: 4px 6px; border-radius: 10px; background: var(--mc-raised);
  box-shadow: 0 0 0 1px var(--mc-line), 0 8px 24px rgb(0 0 0 / 12%), 0 2px 6px rgb(0 0 0 / 6%); }
.sf-row[data-role='list.batch'] > .sf-button { height: 26px; min-height: 26px; padding: 0 8px; font-size: 12.5px; color: var(--mc-fg2); }
.sf-row[data-role='list.batch.n'] { gap: 4px; padding: 0 8px 0 6px; margin-right: 4px; box-shadow: inset -1px 0 0 var(--mc-line); }
.sf-text[data-role='list.batch.t'] { font: 500 13px/18px var(--sans); color: var(--mc-fg); white-space: nowrap; }
.sf-row[data-role='list.batch.n'] > .sf-button { width: 20px; height: 20px; min-height: 20px; padding: 0; color: var(--mc-muted); }
.sf-overlay[data-role='list.batchbar'] .sf-ov-card { width: auto !important; min-width: 0 !important; margin-bottom: 36px; padding: 0 !important; border: 0 !important; background: transparent !important; box-shadow: none !important; }
.sf-overlay[data-role='list.batchbar'] .sf-ov-body { padding: 0 !important; overflow: visible; }
.sf-icon[data-role='list.blocked'] { width: 13px; height: 13px; color: var(--mc-danger); }
.sf-icon[data-role='list.blocked'] .ico { width: 13px; height: 13px; }
.sf-icon[data-role='list.pin'] { width: 12px; height: 12px; color: var(--mc-faint); }
.sf-icon[data-role='list.pin'] .ico { width: 12px; height: 12px; }
.mc-unread { display: inline-block; flex: none; width: 6px; height: 6px; border-radius: 50%; background: var(--mc-brand); }
.sf-row[data-role='list.search'] { min-height: 36px; padding: 0 6px 0 12px; gap: 8px; border-radius: 8px; background: var(--mc-surface); box-shadow: 0 0 0 1px var(--mc-line), 0 1px 2px rgb(0 0 0 / 4%); }
.sf-row[data-role='list.search'] > .sf-icon { width: 15px; height: 15px; color: var(--mc-muted); }
.sf-row[data-role='list.search'] > .sf-icon .ico { width: 15px; height: 15px; }
.sf-row[data-role='list.search'] .sf.sf-input, .sf-row[data-role='list.search'] .sf.sf-input.focused { box-shadow: none !important; background: transparent !important; font-family: var(--sans); font-size: 14px; }
.sf-row[data-role='list.opt'] { min-height: 34px; padding: 0 8px; margin: 0 -8px; border-radius: 6px; transition: background-color 150ms ease; }
.sf-row[data-role='list.opt'].sf-act:hover { background: var(--mc-hover); }
.sf-row[data-role='list.opt'][data-mark~='cursor'] { background: var(--mc-hover); box-shadow: inset 0 0 0 1px rgb(from var(--mc-ring) r g b / 50%); }
.sf-text[data-role='list.opt.k'] { font: 500 12.5px/18px var(--sans); color: var(--mc-muted); white-space: nowrap; }
.sf-row[data-role='list.opt.v'] { min-width: 0; font-size: 13px; color: var(--mc-fg); }
.sf-row[data-role='list.opt.v'] > .sf-icon, .sf-row[data-role='list.opt'] > .sf-icon { width: 12px; height: 12px; color: var(--mc-faint); }
.sf-row[data-role='list.search']:focus-within { box-shadow: 0 0 0 1px var(--mc-ring), 0 0 0 3px rgb(from var(--mc-ring) r g b / 22%); }
`

// Master-pane geometry (css px, measured at 1280x800 and 2560x1440): a master pane is a fixed box
// beside the reading pane, so its rows are budgeted from the pane's real height (Size.PxH, which follows
// the terminal's cell height) rather than a px-per-row guess. masterChromePx is the page header, the scope
// tabs, the paddings and the "1–10 of N rows" foot; barPx a chip bar or the batch bar.
const (
	masterChromePx = 134
	barPx          = 54
	groupPx        = 40
	twoLinePx      = 52
	oneLinePx      = 33
	tableRowPx     = 27
)

// masterBudget is how many rows fill a master pane: the first one a group header when the list is grouped,
// the rest issue rows at pitch px.
func masterBudget(pxh float64, bars int, grouped bool, pitch float64) int {
	px := pxh - masterChromePx - float64(bars*barPx)
	n := 0
	if grouped && px >= groupPx {
		n, px = 1, px-groupPx
	}
	return max(n+int(px/pitch), 6)
}

// rowBudget is how many list rows fit: Size.Rows counts terminal cells (~18 px each in Tern's sans
// surface); the list rows are ~32 px (two-line master rows ~52 px, table rows 24 px). The shell's
// chrome plus our head take ~16 cells standalone, more with the scope tabs on their own row, the chip
// bar or the inline batch bar. With the issue peeked below (Normal) the list keeps ~45%. A master pane
// is budgeted in px (masterBudget).
func (v *View) rowBudget(sz app.Size) int {
	filtered := v.f.Active() > 0 || v.project != ""
	if sz.Master {
		bars := 0
		if filtered {
			bars++
		}
		if len(v.sel) > 0 {
			bars++
		}
		pitch := float64(oneLinePx)
		switch {
		case v.tableMode(sz):
			pitch = tableRowPx
		case narrowMaster(sz):
			pitch = twoLinePx
		}
		return masterBudget(sz.PxH(), bars, v.headers(), pitch)
	}
	chrome := 16
	if !tabsInHead(sz) {
		chrome++
	}
	if filtered {
		chrome += 3
	}
	px := (sz.Rows - chrome) * 18
	pitch := 33
	switch {
	case v.tableMode(sz):
		pitch = 27
	case narrowMaster(sz):
		pitch = 54
	}
	n := px / pitch
	if r, ok := v.cursorRow(); !sz.Master && sz.Density == app.Normal && v.peek && (!ok || r.kind == rowIssue) {
		n = n * 45 / 100
	}
	return max(n, 6)
}

// renderLines draws rows [lo,hi) as web list rows.
func (v *View) renderLines(c *app.Ctx, sz app.Size, lo, hi int, pinned map[string]bool) tern.Element {
	qc := c.Store.QueryContext()
	cc := v.cellContext(c)
	now := c.Store.Now()
	variant := kit.VariantFor(sz)
	two := narrowMaster(sz)
	byStatus := v.disp.Grouping == "status"
	kids := make([]tern.Element, 0, hi-lo)
	for i := lo; i < hi; i++ {
		r := v.rows[i]
		g := &v.groups[r.group]
		cur := r.id == v.cursor
		id := r.id
		sel := func(*tern.Action) { v.cursor, v.lastIdx = id, indexOf(v.rows, id); c.Redraw() }
		switch r.kind {
		case rowGroup:
			kids = append(kids, v.groupLine(c, qc, g, cur, two))
		case rowIssue:
			is := r.issue
			kids = append(kids, kit.IssueLine(qc, is, now, kit.LineOpts{
				Variant: variant, TwoLine: two, Key: r.id,
				Running:    qc.Running[is.ID],
				Selected:   cur,
				Cursor:     cur,
				ShowStatus: !byStatus,
				Pickable:   true,
				Picked:     v.sel[is.ID],
				OnPick:     func(e *tern.Change) { v.setPicked(id, pickValue(e, !v.sel[id])); c.Redraw() },
				Extra:      lineExtras(is, qc, cc, pinned[is.ID]),
				OnClick:    sel,
				OnDblClick: func(*tern.Action) { v.cursor = id; v.activate(c); c.Redraw() },
			}))
		case rowMore:
			kids = append(kids, v.moreLine(c, g, r.id, cur))
		}
	}
	return ui.Col{Common: ui.Common{Key: "issues", Role: "list.lines"}, Gap: ui.GapNone, Children: kids}
}

// pickValue reads a checkbox change (true/false), falling back to def.
func pickValue(e *tern.Change, def bool) bool {
	if e != nil {
		if b, ok := e.Value.(bool); ok {
			return b
		}
	}
	return def
}

// setPicked adds or removes an issue from the selection.
func (v *View) setPicked(id string, on bool) {
	if on {
		v.sel[id] = true
		v.anchor = id
		return
	}
	delete(v.sel, id)
}

// lineExtras are the chips after a row's title (list-row.tsx:150-190): blocked marker, sub-issue
// progress, pull requests, unread dot and the Multica pin.
func lineExtras(is *domain.Issue, qc *query.Context, cc cellCtx, pinned bool) []tern.Element {
	var out []tern.Element
	if is.IsBlocked() {
		out = append(out, ui.Icon{Common: ui.Common{Key: "blk", Role: "list.blocked", Title: "Blocked"}, Name: "slash-circle"})
	}
	if p, ok := cc.progress[is.ID]; ok && p.Total > 0 {
		out = append(out, kit.ProgressChip(p.Done, p.Total))
	}
	for i, pr := range cc.prs[is.ID] {
		if i == 2 {
			out = append(out, kit.Chip(fmt.Sprintf("+%d", len(cc.prs[is.ID])-2), ""))
			break
		}
		out = append(out, kit.Chip(fmt.Sprintf("#%d", pr.Number), "pull"))
	}
	if qc.Unread[is.ID] {
		out = append(out, unreadDot())
	}
	if pinned {
		out = append(out, ui.Icon{Common: ui.Common{Key: "pin", Role: "list.pin", Title: "Pinned to the sidebar"}, Name: "pin"})
	}
	return out
}

// groupLine is a group bar: checkbox (picks the loaded rows of the group), chevron (folds), the
// group's glyph, name, count and the hover "+" (new issue in this status).
func (v *View) groupLine(c *app.Ctx, qc *query.Context, g *grp, cur, compact bool) tern.Element {
	key := g.Key
	ids := make([]string, 0, len(g.Issues))
	all := len(g.Issues) > 0
	for _, is := range g.Issues {
		ids = append(ids, is.ID)
		all = all && v.sel[is.ID]
	}
	o := kit.GroupOpts{Cursor: cur, Pickable: len(ids) > 0, Picked: all,
		OnPick: func(e *tern.Change) {
			on := pickValue(e, !all)
			for _, id := range ids {
				v.setPicked(id, on)
			}
			c.Redraw()
		}}
	var cat domain.StatusCategory
	switch g.Value.Kind {
	case "status":
		cat = filter.StatusCategoryOf(qc, g.Value.Status)
		if !compact {
			status := g.Value.Status
			o.OnAdd = func(*tern.Action) { v.openCreateIn(c, status); c.Redraw() }
		}
	default:
		o.Icon = groupIcon(qc, g)
		o.NoIcon = o.Icon == nil
	}
	return kit.GroupHeadWith(groupRowID(key), cat, g.Title, g.Total, v.collapsed[key], func(*tern.Action) {
		v.collapsed[key] = !v.collapsed[key]
		v.cursor, v.lastIdx = groupRowID(key), indexOf(v.rows, groupRowID(key))
		c.Redraw()
	}, o)
}

// groupIcon is the glyph of a non-status group: the assignee's avatar, a folder for projects, the
// priority icon for priority groups; nil for others.
func groupIcon(qc *query.Context, g *grp) tern.Element {
	switch {
	case g.Value.Actor != nil:
		return kit.Avatar(qc.ActorName(g.Value.Actor.Type, g.Value.Actor.ID), g.Value.Actor.Type, ui.SizeXS)
	case g.Value.Kind == "assignee":
		return ui.Icon{Common: ui.Common{Key: "gi"}, Name: "user"}
	case g.Value.Kind == "project":
		return ui.Icon{Common: ui.Common{Key: "gi"}, Name: "folder"}
	case g.Value.Kind == "label":
		return ui.Icon{Common: ui.Common{Key: "gi"}, Name: "tag"}
	case g.Value.Kind == "parent":
		return ui.Icon{Common: ui.Common{Key: "gi"}, Name: "tree"}
	case g.Value.Kind == "priority":
		if p, ok := strings.CutPrefix(g.Key, "priority:"); ok {
			return kit.PriorityIcon(domain.Priority(p), ui.SizeXS)
		}
	}
	return nil
}

// moreLine is a group's "Show N more" row (the web loads on scroll; we page on request: n / enter).
func (v *View) moreLine(c *app.Ctx, g *grp, id string, cur bool) tern.Element {
	key := g.Key
	mark := ui.Mark("")
	if cur {
		mark = kit.MarkCursor
	}
	return ui.Row{Common: ui.Common{Key: id, Role: "list.more", Mark: mark, Title: "Load the next page of this group (n)",
		OnClick: func(*tern.Action) { v.cursor = id; v.loadMore(c, key); c.Redraw() }}, Gap: ui.GapSM, Align: ui.AlignCenter, Children: []tern.Element{
		ui.Icon{Common: ui.Common{Key: "i"}, Name: ui.IconChev},
		ui.Text{Common: ui.Common{Key: "t"}, Text: fmt.Sprintf("Show %d more", min(pageSize, g.More())), Lines: 1},
		ui.Text{Common: ui.Common{Key: "n", Role: kit.RoleCaption}, Text: fmt.Sprintf("%d not loaded", g.More()), Lines: 1},
	}}
}

// unreadDot is the brand unread dot.
func unreadDot() tern.Element {
	return el.Span{Common: ui.Common{Key: "unread", Title: "Unread activity"}, Class: "mc-unread"}
}

// chipBar is the filter chip bar with the project scope as its first chip.
func (v *View) chipBar(c *app.Ctx) tern.Element {
	var lead []tern.Element
	if v.project != "" {
		name := v.project
		if p := c.Store.QueryContext().Projects[v.project]; p != nil {
			name = p.Title
		}
		lead = append(lead, filter.Chip("f:scope", "folder", "Project", false, nil, name, nil, func(*tern.Action) { v.project = ""; v.resetPosition(); c.Redraw() }))
	}
	return filter.ChipBar(c, &v.f, filter.ChipBarOpts{
		OnOpen:   func(dim string) { v.panel.OpenAt(c, &v.f, v.baseSpec(), dim) },
		OnChange: v.resetPosition,
		Lead:     lead,
	})
}

// batchButtons are the bar's actions for a width: the web toolbar's Status, Priority, Assignee,
// Labels, Project, Due date, then More; narrower bars fold more of them into More.
func batchButtons(sz app.Size) []ui.BarAction {
	switch {
	case narrowMaster(sz):
		return append(slices.Clone(allBatchActions[:1]), moreAction)
	case sz.Density == app.Compact:
		return append(slices.Clone(allBatchActions[:3]), moreAction)
	case sz.Density == app.Wide:
		return append(slices.Clone(allBatchActions[:6]), moreAction)
	}
	return batchBar(sz.Density)
}

// batchRow is the web's batch toolbar (batch-action-toolbar.tsx, CollectionBatchBar): "N selected ×"
// then ghost buttons for the actions; each opens the same picker as its key.
func (v *View) batchRow(c *app.Ctx, sz app.Size) tern.Element {
	kids := []tern.Element{ui.Row{Common: ui.Common{Key: "n", Role: "list.batch.n"}, Gap: ui.GapXS, Align: ui.AlignCenter, Children: []tern.Element{
		ui.Text{Common: ui.Common{Key: "t", Role: "list.batch.t"}, Text: fmt.Sprintf("%d selected", len(v.sel)), Lines: 1},
		ui.Button{Common: ui.Common{Key: "x", Title: "Clear the selection (esc)", OnClick: func(*tern.Action) { v.sel, v.anchor = map[string]bool{}, ""; c.Redraw() }}, Icon: "x", Variant: ui.ButtonQuiet, Size: ui.SizeXS},
	}}}
	for _, b := range batchButtons(sz) {
		act := b.Act
		btn := ui.Button{Common: ui.Common{Key: "a:" + act, Title: b.Text + " (" + strings.Join(b.Keys, " ") + ")", OnClick: func(*tern.Action) { v.startAction(c, act); c.Redraw() }},
			Text: b.Text, Icon: b.Icon, Variant: ui.ButtonQuiet, Size: ui.SizeSM, Keys: b.Keys}
		if act == "more" {
			btn.Text, btn.Keys = "", nil
		}
		kids = append(kids, btn)
	}
	return ui.Row{Common: ui.Common{Key: "batch", Role: "list.batch"}, Gap: ui.GapXS, Align: ui.AlignCenter, Children: kids}
}

// batchInline is the batch bar in the page flow (master panes: a floating bar would cover the
// reading pane); nil without a selection or when it floats.
func (v *View) batchInline(c *app.Ctx, sz app.Size) tern.Element {
	if len(v.sel) == 0 || v.search.active || !sz.Master {
		return nil
	}
	return ui.Row{Common: ui.Common{Key: "batchrow"}, Children: []tern.Element{v.batchRow(c, sz)}}
}

// batchFloat is the floating batch bar (bottom centre, the web's fixed-bottom placement) for the
// overlay layer; nil when inline or nothing is selected.
func (v *View) batchFloat(c *app.Ctx, sz app.Size) tern.Element {
	if len(v.sel) == 0 || v.search.active || v.master || v.tableMode(sz) {
		return nil
	}
	return ui.Overlay{Common: ui.Common{Key: "batchbar", Role: "list.batchbar"}, Anchor: ui.AnchorBottom, Children: []tern.Element{v.batchRow(c, sz)}}
}
