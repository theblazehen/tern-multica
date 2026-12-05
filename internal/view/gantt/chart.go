package gantt

import (
	"fmt"
	"math"
	"strconv"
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

// The horizontal chart is the web's gantt-view.tsx drawn with plain nodes: a label column (status and
// priority glyphs, id, title, avatar), a two-band date axis and one track per row in which the bar,
// milestone diamond and today line are absolutely placed. Tern has no inline styles, so positions are
// quantized to 0.1% and carried as data-* pairs that the sheet turns into percentages (ganttCSS).

// Label column widths (cells) and the chart's row pitch in sans lines (32 px rows).
const (
	labelCompact = 24
	labelNormal  = 40
	labelWide    = 58
	rowLines     = 1.8
)

func init() { app.RegisterStyle("50-gantt", ganttCSS()) }

// place sets a quantized position pair: data-<name> whole percent, data-<name>t tenths.
func place(attrs map[string]any, name string, f float64) {
	pm := int(math.Round(math.Max(0, math.Min(1, f)) * 1000))
	attrs["data-"+name] = strconv.Itoa(pm / 10)
	attrs["data-"+name+"t"] = strconv.Itoa(pm % 10)
}

// span is where a row draws inside the window.
type span struct {
	Kind string  // "bar", "dia" (single date), "before" / "after" (entirely outside the window)
	A, B float64 // window fractions, clamped to [0, 1] (a diamond uses A)
}

// spanOf places a row in the window: a bar clamped to it, a diamond at the middle of its day, or the side
// of the window it lies beyond.
func spanOf(r Row, w Window) span {
	a, b := w.Frac(r.From), w.Frac(r.To)
	switch {
	case b <= 0:
		return span{Kind: "before"}
	case a >= 1:
		return span{Kind: "after"}
	case r.Single:
		return span{Kind: "dia", A: math.Max(0, math.Min(1, (a+b)/2))}
	}
	return span{Kind: "bar", A: math.Max(a, 0), B: math.Min(b, 1)}
}

// labelW is the label column for the size.
func labelW(sz app.Size) int {
	switch sz.Density {
	case app.Wide:
		return labelWide
	case app.Compact:
		return labelCompact
	}
	return labelNormal
}

// controls are the head's switches (the web toolbar): show completed, and the zoom.
func (v *View) controls(c *app.Ctx, sz app.Size) []tern.Element {
	text := "Show completed"
	if sz.Density == app.Compact {
		text = "Completed"
	}
	return []tern.Element{
		ui.Button{Common: ui.Common{Key: "done", Title: "Show completed issues (c)", OnClick: func(*tern.Action) { v.completed = !v.completed; c.Redraw() }},
			Text: text, Variant: ui.ButtonQuiet, Size: ui.SizeSM, On: v.completed},
		ui.Tabs{Common: ui.Common{Key: "zoom", OnSelect: func(ev *tern.Select) { v.zoom, v.pan = Zoom(ev.Item), 0; c.Redraw() }},
			Items: []ui.Tab{{ID: "day", Label: ui.T("Day")}, {ID: "week", Label: ui.T("Week")}, {ID: "month", Label: ui.T("Month")}}, Active: string(v.zoom), Variant: ui.TabsSegmented},
	}
}

// bandLabel is the axis' upper band at a boundary: the month (with the year in January or first), or the
// year at month zoom.
func bandLabel(t time.Time, z Zoom, first bool) string {
	if z == ZoomMonth {
		return t.Format("2006")
	}
	if first || t.Month() == time.January {
		return t.Format("January 2006")
	}
	return t.Format("January")
}

// unitTick is the axis' lower band: the day of month (day and week zoom) or the month name.
func unitTick(t time.Time, z Zoom) string {
	if z == ZoomMonth {
		return t.Format("Jan")
	}
	return strconv.Itoa(t.Day())
}

// bandStart reports whether unit i starts a new upper-band period (a month; a year at month zoom).
func bandStart(w Window, i int) bool {
	t, prev := w.Unit(i), w.Unit(i-1)
	if w.Zoom == ZoomMonth {
		return t.Year() != prev.Year()
	}
	return t.Month() != prev.Month()
}

// axis is the date header: "Issue" over the label column; months (years) above, units below, unit
// gridlines and the today mark.
func (v *View) axis(w Window, track, lw int, today time.Time) tern.Element {
	n := w.N
	cells := float64(track) / float64(n) // cells per unit
	every := max(1, int(math.Ceil(4/cells)))
	if w.Zoom == ZoomMonth {
		every = max(1, int(math.Ceil(5/cells)))
	}
	unit := map[string]any{}
	place(unit, "gw", 1/float64(n))
	var kids []tern.Element
	lastBand := -1e9
	for i := range n {
		t := w.Unit(i)
		f := float64(i) / float64(n)
		if i == 0 || bandStart(w, i) {
			// the first band label yields to a boundary close after it
			if i > 0 || !closeBoundary(w, cells) {
				if (f-lastBand)*float64(track) >= 10 {
					a := map[string]any{"data-b": "band"}
					place(a, "gl", f)
					kids = append(kids, el.Span{Common: ui.Common{Key: "b" + strconv.Itoa(i)}, Class: "pg-tick", Attrs: a, Text: bandLabel(t, w.Zoom, i == 0)})
					lastBand = f
				}
			}
		}
		now := !today.Before(t) && today.Before(w.Unit(i+1))
		if i%every != 0 && !now {
			continue
		}
		if !now && every > 1 && containsToday(w, i, every, today) {
			continue // the today tick stands in for its neighbour
		}
		a := map[string]any{"data-b": "unit"}
		if now {
			a["data-now"] = "1"
		}
		place(a, "gl", f)
		kids = append(kids, el.Span{Common: ui.Common{Key: "u" + strconv.Itoa(i)}, Class: "pg-tick", Attrs: a, Text: unitTick(t, w.Zoom)})
	}
	if f := w.Frac(today.Add(day / 2)); f > 0 && f < 1 {
		a := map[string]any{}
		place(a, "gl", f)
		kids = append(kids, el.Div{Common: ui.Common{Key: "today"}, Class: "pg-now", Attrs: a})
	}
	return ui.Row{Common: ui.Common{Key: "axis", Role: "mc.gantt.axis"}, Align: ui.AlignStretch, Children: []tern.Element{
		ui.Row{Common: ui.Common{Key: "l", Role: "mc.gantt.label", Min: &ui.Bounds{W: ui.Ch(float64(lw))}, Max: &ui.Bounds{W: ui.Ch(float64(lw))}}, Align: ui.AlignEnd,
			Children: []tern.Element{ui.Text{Common: ui.Common{Key: "t", Role: kit.RoleMicro}, Text: "Issue", Lines: 1}}},
		el.Div{Common: ui.Common{Key: "scale"}, Class: "pg-axis", Attrs: unit, Children: kids},
	}}
}

// closeBoundary reports whether the window's first upper-band boundary comes within ~10 cells of its
// start (then the start label would collide with it).
func closeBoundary(w Window, cells float64) bool {
	for i := 1; i < w.N; i++ {
		if bandStart(w, i) {
			return float64(i)*cells < 10
		}
	}
	return false
}

// containsToday reports whether the unit tick at i shares its label slot with today's unit.
func containsToday(w Window, i, every int, today time.Time) bool {
	for j := max(0, i-every+1); j < i+every && j < w.N; j++ {
		if j != i && !today.Before(w.Unit(j)) && today.Before(w.Unit(j+1)) {
			return true
		}
	}
	return false
}

// barClass is the web's bar colour key (STATUS_BAR_BG) for an issue.
func barClass(is *domain.Issue, q *query.Context) string {
	switch c := q.Category(is); c {
	case "started", "done", "closed":
		return c
	}
	return "unstarted"
}

// chartRow is one issue: the label cell and its track.
func (v *View) chartRow(c *app.Ctx, q *query.Context, ri int, r Row, w Window, track, lw int, today time.Time, wide bool) tern.Element {
	is := r.Issue
	label := []tern.Element{
		kit.IssueStatusIcon(q, is, ui.SizeSM, false),
		kit.PriorityIcon(is.Priority, ui.SizeSM),
		ui.Text{Common: ui.Common{Key: "id", Role: kit.RoleCaption, Min: &ui.Bounds{W: ui.Ch(7)}}, Text: is.Identifier, Lines: 1},
		ui.Text{Common: ui.Common{Key: "t", Grow: 1, Basis: ui.BasisFrac(0)}, Text: is.Title, Lines: 1, Truncate: ui.TruncateEnd},
	}
	if wide { // no project icon: the chart shows one project
		if typ, id := is.Assignee(); typ != "" {
			label = append(label, kit.Avatar(q.ActorName(typ, id), typ, ui.SizeSM))
		}
	}
	role := "mc.gantt.label"
	if r.Child {
		role += ".child"
	}
	var marks []tern.Element
	if f := w.Frac(today.Add(day / 2)); f > 0 && f < 1 {
		a := map[string]any{}
		place(a, "gl", f)
		marks = append(marks, el.Div{Common: ui.Common{Key: "now"}, Class: "pg-now", Attrs: a})
	}
	tip := is.Identifier + " " + is.Title + " · " + rangeText(r)
	if r.Inverted {
		tip += " · the start date is after the due date"
	}
	cls := barClass(is, q)
	sp := spanOf(r, w)
	switch sp.Kind {
	case "bar":
		a := map[string]any{"data-c": cls}
		place(a, "gl", sp.A)
		place(a, "gw", sp.B-sp.A)
		if r.Inverted {
			a["data-inv"] = "1"
		}
		text := ""
		if (sp.B-sp.A)*float64(track) >= 9 {
			text, a["data-txt"] = is.Title, "1"
		}
		marks = append(marks, el.Div{Common: ui.Common{Key: "bar", Title: tip}, Class: "pg-bar", Attrs: a, Text: text})
	case "dia":
		a := map[string]any{"data-c": cls}
		place(a, "gl", sp.A)
		marks = append(marks, el.Div{Common: ui.Common{Key: "dia", Title: tip}, Class: "pg-dia", Attrs: a})
	default:
		side, text := "l", "‹ "+rangeText(r)
		if sp.Kind == "after" {
			side, text = "r", rangeText(r)+" ›"
		}
		marks = append(marks, el.Span{Common: ui.Common{Key: "off", Title: tip}, Class: "pg-off", Attrs: map[string]any{"data-side": side}, Text: text})
	}
	unit := map[string]any{}
	place(unit, "gw", 1/float64(w.N))
	rowC := ui.Common{Key: "r" + is.Identifier, Role: "mc.gantt.row", Title: tip,
		OnClick:    func(*tern.Action) { v.select_(ri); c.Redraw() },
		OnDblClick: func(*tern.Action) { v.select_(ri); v.openPeek(c, is.Identifier); c.Redraw() }}
	if ri == v.sel {
		rowC.Mark = kit.MarkSel
	}
	return ui.Row{Common: rowC, Align: ui.AlignStretch, Children: []tern.Element{
		ui.Row{Common: ui.Common{Key: "l", Role: role, Min: &ui.Bounds{W: ui.Ch(float64(lw))}, Max: &ui.Bounds{W: ui.Ch(float64(lw))}}, Gap: ui.GapSM, Align: ui.AlignCenter, Children: label},
		el.Div{Common: ui.Common{Key: "track"}, Class: "pg-track", Attrs: unit, Children: marks},
	}}
}

// groupHead is a parent group's header: the parent's status glyph, title, identifier and row count.
func groupHead(g *Group, count int) tern.Element {
	kids := []tern.Element{}
	name := "No parent"
	if g.Parent != nil {
		kids = append(kids, kit.StatusIcon(g.Parent.Category(), ui.SizeXS))
		name = g.Parent.Title
	}
	kids = append(kids, ui.Text{Common: ui.Common{Key: "name", Role: "mc.group.name", Grow: 0}, Text: name, Lines: 1, Truncate: ui.TruncateEnd})
	if g.Parent != nil {
		kids = append(kids, kit.Chip(g.Parent.Identifier, ""))
	}
	kids = append(kids, ui.Text{Common: ui.Common{Key: "n", Role: kit.RoleCaption}, Text: strconv.Itoa(count), Lines: 1})
	return ui.Row{Common: ui.Common{Key: "g" + groupKey(g), Role: kit.RoleGroup}, Gap: ui.GapSM, Align: ui.AlignCenter, Children: kids}
}

func groupKey(g *Group) string {
	if g.Parent != nil {
		return g.Parent.Identifier
	}
	return "none"
}

// horizontal is the chart: axis, group heads and rows (windowed around the selection), legend.
func (v *View) horizontal(c *app.Ctx, sz app.Size, groups []Group, q *query.Context, today time.Time) []tern.Element {
	lw := labelW(sz)
	track := max(20, sz.Cols-lw-4)
	n := clamp(track/cellsPerUnit[v.zoom], 4, hUnits[v.zoom])
	w := NewWindow(today, v.zoom, n, v.pan)
	v.lastN = n

	type item struct {
		head  *Group
		row   int // index in v.rows, -1 for a head
		count int
	}
	var items []item
	idx := 0
	for gi := range groups {
		g := &groups[gi]
		if v.byParent && (len(groups) > 1 || g.Parent != nil) {
			items = append(items, item{head: g, row: -1, count: len(g.Rows)})
		}
		for range g.Rows {
			items = append(items, item{row: idx})
			idx++
		}
	}
	selItem := 0
	for i, it := range items {
		if it.row == v.sel {
			selItem = i
		}
	}
	fit := max(4, int(float64(sansLines(sz)-chrome)/rowLines))
	lo, hi := kit.Page(selItem, len(items), fit)
	rows := []tern.Element{v.axis(w, track, lw, today)}
	if lo > 0 {
		rows = append(rows, more("up", fmt.Sprintf("↑ %d more", lo)))
	}
	for _, it := range items[lo:hi] {
		if it.head != nil {
			rows = append(rows, groupHead(it.head, it.count))
			continue
		}
		rows = append(rows, v.chartRow(c, q, it.row, v.rows[it.row], w, track, lw, today, sz.Density != app.Compact))
	}
	if hi < len(items) {
		rows = append(rows, more("down", fmt.Sprintf("↓ %d more", len(items)-hi)))
	}
	return []tern.Element{ui.Col{Common: ui.Common{Key: "chart", Role: "mc.gantt"}, Gap: ui.GapNone, Children: rows}, legend(false)}
}

func more(key, text string) tern.Element {
	return ui.Text{Common: ui.Common{Key: key, Role: "mc.gantt.more"}, Text: text, Lines: 1}
}

// legend explains the colours and marks (the web needs none: it has tooltips; ours stay visible).
func legend(vertical bool) tern.Element {
	item := func(key, cls string, attrs map[string]any, text string) tern.Element {
		return ui.Row{Common: ui.Common{Key: key}, Gap: ui.GapXS, Align: ui.AlignCenter, Children: []tern.Element{
			el.Span{Class: cls, Attrs: attrs}, ui.Text{Common: ui.Common{Key: "t", Role: kit.RoleCaption}, Text: text, Lines: 1}}}
	}
	kids := []tern.Element{
		item("u", "pg-sw", map[string]any{"data-c": "unstarted"}, "Not started"),
		item("s", "pg-sw", map[string]any{"data-c": "started"}, "Started"),
		item("d", "pg-sw", map[string]any{"data-c": "done"}, "Done"),
	}
	if vertical {
		kids = append(kids, item("h", "pg-sw", map[string]any{"data-c": "hatch"}, "Single date or start after due"))
	} else {
		kids = append(kids, item("m", "pg-sw", map[string]any{"data-c": "dia"}, "Single date"),
			item("i", "pg-sw", map[string]any{"data-c": "inv"}, "Start after due"),
			item("t", "pg-sw", map[string]any{"data-c": "today"}, "Today"))
	}
	return ui.Row{Common: ui.Common{Key: "key", Role: "mc.gantt.legend"}, Gap: ui.GapMD, Align: ui.AlignCenter, Wrap: true, Children: kids}
}

// ganttCSS is the chart's sheet: the position families (data-gl/gw + tenths → --gl/--gw percentages),
// the axis, tracks, bars, diamonds, today line, rows and legend swatches, in the theme's --mc-* tokens.
func ganttCSS() string {
	var b strings.Builder
	for _, f := range []string{"gl", "gw"} {
		for p := 0; p <= 100; p++ {
			fmt.Fprintf(&b, "[data-%s='%d']{--%s:%d%%}", f, p, f, p)
		}
		for t := range 10 {
			fmt.Fprintf(&b, "[data-%st='%d']{--%st:0.%d%%}", f, t, f, t)
		}
		b.WriteByte('\n')
	}
	b.WriteString(ganttSheet)
	return b.String()
}

const ganttSheet = `
.sf-col[data-role='mc.gantt'] { border-top: 1px solid var(--mc-line); }
.sf-row[data-role='mc.gantt.axis'] { min-height: 44px; border-bottom: 1px solid var(--mc-line); }
.sf-row[data-role^='mc.gantt.label'] { flex: none; padding: 0 12px 0 10px; border-right: 1px solid var(--mc-line-soft); box-sizing: border-box; }
.sf-row[data-role='mc.gantt.axis'] > .sf-row[data-role='mc.gantt.label'] { padding-bottom: 6px; }
.sf-row[data-role='mc.gantt.label.child'] { padding-left: 26px; }
.sf-row[data-role='mc.gantt.row'] { min-height: var(--mc-row-h); border-bottom: 1px solid light-dark(rgb(9 9 11 / 5%), rgb(255 255 255 / 5%)); cursor: pointer; transition: background-color 150ms ease; }
.sf-row[data-role='mc.gantt.row']:hover { background: rgb(from var(--mc-hover) r g b / 70%); }
.sf-row[data-role='mc.gantt.row'][data-mark='sel'] { background: rgb(from var(--mc-brand) r g b / 6%); box-shadow: inset 2px 0 0 var(--mc-brand); }
.sf-row[data-role='mc.gantt.row'] > .sf-row > .sf-text[data-role='mc.caption'] { white-space: nowrap; }
.sf-col[data-role='mc.gantt'] > .sf-row[data-role='mc.group'] { margin: 6px 0 2px; }
.sf-text[data-role='mc.gantt.more'] { padding: 6px 10px; font: 500 12px/16px var(--sans); color: var(--mc-muted); }

.pg-axis, .pg-track { position: relative; display: block; flex: 1 1 0; min-width: 0; overflow: hidden;
  background: linear-gradient(90deg, var(--mc-line-soft) 1px, transparent 1px) 0 0 / calc(var(--gw) + var(--gwt)) 100% repeat-x; }
.pg-axis { background-position: 0 22px; background-size: calc(var(--gw) + var(--gwt)) 22px; }
.pg-tick { position: absolute; left: calc(var(--gl) + var(--glt)); white-space: nowrap; padding-left: 5px; font-variant-numeric: tabular-nums; }
.pg-tick[data-b='band'] { top: 3px; font: 500 12px/18px var(--sans); color: var(--mc-fg); }
.pg-tick[data-b='unit'] { top: 24px; font: 400 11px/16px var(--sans); color: var(--mc-muted); }
.pg-tick[data-now='1'] { margin-left: 1px; padding: 0 5px; border-radius: 4px; font-weight: 600; color: var(--mc-on-primary); background: var(--mc-brand); }
.pg-now { position: absolute; top: 0; bottom: 0; left: calc(var(--gl) + var(--glt)); width: 1px; background: rgb(from var(--mc-brand) r g b / 70%); }
.pg-axis > .pg-now { top: 22px; background: var(--mc-brand); }

.pg-bar { position: absolute; top: 6px; height: 20px; left: calc(var(--gl) + var(--glt)); width: calc(var(--gw) + var(--gwt)); min-width: 6px; box-sizing: border-box;
  border-radius: 6px; overflow: hidden; white-space: nowrap; text-overflow: ellipsis; font: 500 11px/20px var(--sans); color: #fff; background: var(--bc); transition: opacity 150ms ease; }
.pg-bar[data-txt='1'] { padding: 0 8px; }
.pg-bar:hover, .pg-dia:hover { opacity: 0.9; }
.pg-bar, .pg-dia, .pg-sw { --bc: rgb(from var(--mc-muted) r g b / 70%); }
.pg-bar[data-c='started'], .pg-dia[data-c='started'], .pg-sw[data-c='started'] { --bc: var(--mc-warning); }
.pg-bar[data-c='done'], .pg-dia[data-c='done'], .pg-sw[data-c='done'] { --bc: var(--mc-info); }
.pg-bar[data-c='closed'], .pg-dia[data-c='closed'] { --bc: rgb(from var(--mc-muted) r g b / 40%); }
.pg-bar[data-inv='1'] { box-shadow: 0 0 0 1px var(--mc-surface), 0 0 0 3px var(--mc-danger); }
.pg-dia { position: absolute; top: 10px; left: calc(var(--gl) + var(--glt)); width: 11px; height: 11px; margin-left: -6px; border-radius: 2px; background: var(--bc); transform: rotate(45deg); }
.pg-off { position: absolute; top: 0; font: 400 11px/32px var(--sans); color: var(--mc-faint); white-space: nowrap; }
.pg-off[data-side='l'] { left: 6px; }
.pg-off[data-side='r'] { right: 6px; }

.sf-row[data-role='mc.gantt.legend'] { padding: 8px 2px 0; }
.pg-sw { display: inline-block; flex: none; width: 14px; height: 8px; border-radius: 3px; background: var(--bc); }
.pg-sw[data-c='dia'] { width: 8px; height: 8px; margin: 0 3px; border-radius: 1.5px; transform: rotate(45deg); }
.pg-sw[data-c='inv'] { margin: 0 3px; background: rgb(from var(--mc-muted) r g b / 70%); box-shadow: 0 0 0 1px var(--mc-surface), 0 0 0 2.5px var(--mc-danger); }
.pg-sw[data-c='today'] { width: 2px; height: 12px; border-radius: 0; background: var(--mc-brand); margin: 0 6px; }
.pg-sw[data-c='hatch'] { background: repeating-linear-gradient(45deg, var(--bc) 0 2px, transparent 2px 4px); }

@media (prefers-reduced-motion: reduce) {
  .sf-row[data-role='mc.gantt.row'], .pg-bar { transition: none; }
}
`
