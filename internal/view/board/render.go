package board

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/stencil-hq/tern-sdk/go/tern"
	"github.com/stencil-hq/tern-sdk/go/tern/el"
	"github.com/stencil-hq/tern-sdk/go/tern/ui"

	"github.com/theblazehen/tern-multica/internal/app"
	"github.com/theblazehen/tern-multica/internal/domain"
	"github.com/theblazehen/tern-multica/internal/kit"
	"github.com/theblazehen/tern-multica/internal/store/query"
	"github.com/theblazehen/tern-multica/internal/view/list/filter"
)

// Geometry estimates (TSP reports no pane height; Size.Rows is the pty's rows).
const (
	cardLines  = 8  // a default card (id, 2-line title, chip, footer: ~130 px) with the gap, in 18 px lines
	laneCards  = 2  // cards per cell in lanes other than the focused one
	normalColW = 26 // least cells per column at Normal (3 columns at 865 px)
	wideColW   = 32 // least cells per column at Wide
	maxColW    = 46 // most cells per column (the web's 280 px column, a little wider)
	railW      = 18 // cells of the column rail (off-screen and collapsed columns)
)

// Board roles (styled by boardCSS, style.go).
const (
	roleBoard     = "mc.board"
	roleColHead   = "mc.board.head"   // a column head: glyph, name, count, collapse, +
	roleRail      = "mc.board.rail"   // the column rail beside the trays
	roleChip      = "mc.board.chip"   // a rail chip: an off-screen column
	roleChipFold  = "mc.board.fold"   // a rail chip: a collapsed (hidden) column
	roleSwitch    = "mc.board.switch" // the Compact column switcher
	roleTab       = "mc.board.tab"    // one switcher item
	roleTabFold   = "mc.board.tab.fold"
	roleLaneHead  = "mc.board.lane"
	roleLaneTitle = "mc.board.lane.t"
	roleMore      = "mc.board.more" // "↑ 4 more" in a column
	roleEmpty     = "mc.board.empty"
	roleGhost     = "mc.board.ghost" // the move-mode drop slot
)

// markTarget is the rail chip or switcher tab the card in move mode would drop into.
const markTarget ui.Mark = "target"

// chromeLines is how many of the pane's pty rows the shell and the board head take around the body, per
// density (measured from layout dumps: the companion nav at 865 px full and in a 45 % strip, compact at
// 430 px with the wrapped column switcher, management at 1280x800 and 2560), with a line to spare.
var chromeLines = map[app.Density]int{app.Compact: 16, app.Normal: 10, app.Wide: 11}

// rctx is per-render lookups.
type rctx struct {
	q        *query.Context
	now      time.Time
	running  map[string]domain.Task // issue id → its running (or earliest active) task
	progress map[string]domain.ChildProgress
	prs      map[string][]domain.PullRequest
	d        app.Density
	card     int // estimated lines per card (cardLines)
	fit      int // cards per cell in view
	avail    int // lines for the board body (its scroll bound)
}

func (v *View) lookups(c *app.Ctx, sz app.Size) *rctx {
	r := &rctx{q: c.Store.QueryContext(), now: c.Store.Now(), running: map[string]domain.Task{},
		progress: map[string]domain.ChildProgress{}, prs: map[string][]domain.PullRequest{}, d: sz.Density}
	tasks, _ := c.Store.TaskSnapshot()
	for _, t := range tasks {
		if t.IssueID == "" || !t.Active() {
			continue
		}
		if prev, ok := r.running[t.IssueID]; !ok || (t.Status == domain.TaskRunning && prev.Status != domain.TaskRunning) {
			r.running[t.IssueID] = t
		}
	}
	cp, _ := c.Store.ChildProgress()
	for _, p := range cp {
		r.progress[p.ParentIssueID] = p
	}
	if v.props["pullRequests"] {
		prs, _ := c.Store.WorkspacePullRequests()
		for _, p := range prs {
			r.prs[p.IssueID] = append(r.prs[p.IssueID], p)
		}
	}
	rows := sz.Rows
	if rows <= 0 {
		rows = 50
	}
	r.avail = max(8, rows-chromeLines[sz.Density])
	r.card = v.cardLines(sz)
	r.fit = max(2, (r.avail-2)/r.card)
	return r
}

// cardLines estimates a card's height with its gap in 18 px lines: ~130 px with the default properties;
// trays on a monitor (200+ cells) fit most titles on one line, and the footer goes when no assignee
// shows. At about 128 cells (Wide) titles often wrap to two lines with a project chip (~170 px), so
// the card keeps its full estimate there; with one line less the last card and the "↓ N more" marker
// fell under the column's bound (5k-issue fixture).
func (v *View) cardLines(sz app.Size) int {
	n := cardLines
	if sz.Density == app.Wide && sz.Cols >= 200 {
		n--
	}
	if !v.props["assignee"] || v.swim == SwimAssignee || v.grouping == "assignee" {
		n--
	}
	if v.props["description"] {
		n++
	}
	return n
}

// Render draws the board for the size.
func (v *View) Render(c *app.Ctx, sz app.Size) []tern.Element {
	return []tern.Element{ui.Col{Common: ui.Common{Key: "board", Role: roleBoard}, Gap: ui.GapSM, Children: v.render(c, sz)}}
}

func (v *View) render(c *app.Ctx, sz app.Size) []tern.Element {
	st, _ := v.compute(c, sz)
	head := v.head(c, sz)
	if st.Loaded && v.pending != "" {
		ident := v.pending
		v.pending = ""
		v.Open(c, ident)
	}
	switch {
	case !st.Loaded && st.Err != nil:
		return []tern.Element{head, kit.Failed("issues", st.Err)}
	case !st.Loaded:
		return []tern.Element{head, kit.Loading("issues")}
	case len(v.m.Cols) == 0:
		return append(v.withStrip(c, head), kit.Empty("No columns", "Nothing to group by here. Press o for the display options."))
	}
	r := v.lookups(c, sz)
	out := v.withStrip(c, head)
	var body []tern.Element
	switch sz.Density {
	case app.Compact:
		sw, rest := v.compact(c, r)
		out = append(out, sw) // the column switcher stays put
		body = rest
	default:
		body = []tern.Element{v.columns(c, r, sz)}
	}
	// the windowing keeps the selection in view; the bound keeps an underestimated pane from overflowing
	return append(out, ui.Scroll{Common: ui.Common{Key: "body", Max: &ui.Bounds{H: ui.Lines(float64(r.avail))}}, Gap: ui.GapSM, Children: body})
}

// head is the page header: title, what is shown, and the Filter / Display / New issue controls.
func (v *View) head(c *app.Ctx, sz app.Size) tern.Element {
	meta := []string{fmt.Sprintf("%d issues", v.m.Total), v.groupLabel(c), v.sortLabel()}
	if v.swim != "" {
		meta = append(meta, "lanes by "+swimLabel(v.swim))
	}
	if !v.showSub {
		meta = append(meta, "top-level only")
	}
	compact := sz.Density == app.Compact
	btn := func(key, text, icon, title, k string, variant ui.ButtonVariant, on func()) tern.Element {
		b := ui.Button{Common: ui.Common{Key: key, Title: title, OnClick: func(*tern.Action) { on(); c.Redraw() }},
			Text: text, Icon: ui.IconName(icon), Variant: variant, Size: ui.SizeSM, Keys: []string{k}}
		if compact {
			b.Text, b.Keys = "", nil
		}
		return b
	}
	end := []tern.Element{
		btn("filter", "Filter", "search", "Filter (f)", "f", ui.ButtonQuiet, func() { v.fpanel.Open(c, &v.filt, v.spec()) }),
		btn("display", "Display", "sliders", "Display options (o)", "o", ui.ButtonQuiet, func() { v.openDisplay(c) }),
		btn("new", "New issue", "plus", "New issue in this column (n)", "n", ui.ButtonPrimary, func() { v.newIn(c, v.cur.Col, v.cur.Lane) }),
	}
	if compact {
		meta = meta[:1]
	}
	return kit.Head("Board", strings.Join(meta, " · "), end...)
}

// withStrip appends the filter strip (search field, active filter chips) under the head when there is
// anything to show.
func (v *View) withStrip(c *app.Ctx, head tern.Element) []tern.Element {
	var kids []tern.Element
	if v.searching || !v.search.Empty() {
		cur := len(utf16.Encode(v.search.Text[:v.search.Cur]))
		kids = append(kids, ui.Input{Common: ui.Common{Key: "search", Max: &ui.Bounds{W: ui.Ch(32)}},
			Field: ui.Field{Text: v.search.String(), Cursor: &cur, Placeholder: ui.T("Search title, id")}, Icon: "search"})
	}
	if v.filt.Active() > 0 {
		if s := filter.Summary(c, &v.filt, func(dim string) { v.fpanel.OpenAt(c, &v.filt, v.spec(), dim); c.Redraw() }); s != nil {
			kids = append(kids, s)
		}
	}
	if len(kids) == 0 {
		return []tern.Element{head}
	}
	return []tern.Element{head, ui.Row{Common: ui.Common{Key: "strip"}, Gap: ui.GapMD, Align: ui.AlignCenter, Wrap: true, Children: kids}}
}

// colCat is the glyph category of a status column (custom statuses by their stored category).
func colCat(col Column) domain.StatusCategory {
	if builtin(col.Status) {
		return domain.StatusCategory(col.Status)
	}
	switch col.Cat {
	case "started":
		return domain.CategoryInProgress
	case "done":
		return domain.CategoryDone
	case "closed":
		return domain.CategoryCancelled
	}
	return domain.CategoryTodo
}

// colTone is a column's status tone (custom statuses by their category); muted off status grouping.
func colTone(col Column) ui.Tone {
	if col.Status == "" {
		return ui.ToneMuted
	}
	return kit.StatusTone(colCat(col))
}

// colRole is the tray role: the status category's (tinted when the display says so), neutral otherwise.
func (v *View) colRole(col Column) string {
	if col.Status == "" {
		return kit.RoleColumn
	}
	return kit.ColumnRole(colCat(col), v.tint)
}

// colIcon is the glyph a column head leads with: the status glyph, the assignee's avatar, the project
// folder or a property dot.
func colIcon(r *rctx, col Column, size ui.Size) tern.Element {
	switch {
	case col.Status != "":
		return kit.StatusIcon(colCat(col), size)
	case col.Value.Kind == query.GroupAssignee:
		if a := col.Value.Actor; a != nil && a.Type != "" {
			return kit.Avatar(r.q.ActorName(a.Type, a.ID), a.Type, ui.SizeXS)
		}
		return ui.Icon{Common: ui.Common{Key: "i"}, Name: "user"}
	case col.Value.Kind == query.GroupProject:
		if col.Value.ProjectID == nil {
			return ui.Icon{Common: ui.Common{Key: "i"}, Name: "folder-minus"}
		}
		return ui.Icon{Common: ui.Common{Key: "i"}, Name: "folder"}
	}
	return el.Span{Class: "pb-dot"}
}

// focusCol is the column the layout keeps in view (the move target while moving).
func (v *View) focusCol() int {
	if v.mv != nil {
		return v.mv.col
	}
	return v.cur.Col
}

func (v *View) focusLane() int {
	if v.mv != nil {
		return v.mv.lane
	}
	return v.cur.Lane
}

// window returns the open columns drawn as trays (indices into m.Cols) and the columns the rail lists
// instead (off-screen open columns and collapsed ones, in board order). Wide shows every open column
// that fits; Normal a 2-3 column window around the focus column.
func (v *View) window(sz app.Size) (shown, rail []int) {
	open := v.m.OpenCols()
	folded := len(open) < len(v.m.Cols)
	fit := func(cols int) int {
		if sz.Density == app.Wide {
			return max(1, cols/wideColW)
		}
		return clamp(cols/normalColW, 2, 3)
	}
	room := sz.Cols
	if folded {
		room -= railW
	}
	n := fit(room)
	if n < len(open) && !folded {
		n = fit(sz.Cols - railW) // the rail appears for the off-screen columns
	}
	if n >= len(open) {
		shown = open
	} else {
		lo := v.slide(open, n)
		shown = open[lo : lo+n]
	}
	for i := range v.m.Cols {
		if !slices.Contains(shown, i) {
			rail = append(rail, i)
		}
	}
	return shown, rail
}

// slide moves the focus window (colOff counts open columns) so the focus column stays inside it.
func (v *View) slide(open []int, fit int) int {
	if f := slices.Index(open, v.focusCol()); f >= 0 {
		if f < v.colOff {
			v.colOff = f
		}
		if f >= v.colOff+fit {
			v.colOff = f - fit + 1
		}
	}
	v.colOff = clamp(v.colOff, 0, max(0, len(open)-fit))
	return v.colOff
}

// columns is the Normal/Wide board: a tray per column in view (or lanes of cells under a head row),
// then the column rail.
func (v *View) columns(c *app.Ctx, r *rctx, sz app.Size) tern.Element {
	shown, rail := v.window(sz)
	var body tern.Element
	switch {
	case len(shown) == 0:
		body = kit.Empty("Every column is collapsed", "Click a column on the right or press ⇧C to show them all.")
	case len(v.m.Lanes) == 1 && v.m.Lanes[0].Key == "all":
		trays := make([]tern.Element, 0, len(shown))
		for _, ci := range shown {
			col := v.m.Cols[ci]
			trays = append(trays, ui.Col{Common: ui.Common{Key: "col" + strconv.Itoa(ci), Role: v.colRole(col), Grow: 1, Basis: ui.BasisFrac(0),
				Max: &ui.Bounds{W: ui.Ch(maxColW)}, Min: &ui.Bounds{H: ui.Lines(float64(r.avail - 2))}}, Gap: ui.GapSM,
				Children: []tern.Element{v.colHead(c, r, ci), v.cell(c, r, 0, ci, r.fit, true)}})
		}
		if len(rail) > 0 { // the rail follows the last tray (trays stop growing at the web's width)
			trays = append(trays, v.rail(c, r, rail, shown))
		}
		return ui.Row{Common: ui.Common{Key: "cols", Transition: ui.TransitionLayout}, Gap: ui.GapMD, Align: ui.AlignStart, Children: trays}
	default:
		body = v.lanes(c, r, shown)
	}
	kids := []tern.Element{ui.Col{Common: ui.Common{Key: "grid", Grow: 1, Basis: ui.BasisFrac(0), Max: &ui.Bounds{W: ui.Ch(float64(len(shown) * (maxColW + 2)))}}, Children: []tern.Element{body}}}
	if len(rail) > 0 {
		kids = append(kids, v.rail(c, r, rail, shown))
	}
	return ui.Row{Common: ui.Common{Key: "board"}, Gap: ui.GapMD, Align: ui.AlignStart, Children: kids}
}

// rail lists the columns not drawn as trays: off-screen ones with the side they are on (a click brings
// them into view) and collapsed ones under "Collapsed" (a click expands them). A card dragged or carried
// in move mode can be dropped on any of them.
func (v *View) rail(c *app.Ctx, r *rctx, idx, shown []int) tern.Element {
	var kids, folded []tern.Element
	first := -1
	if len(shown) > 0 {
		first = shown[0]
	}
	for _, ci := range idx {
		col := v.m.Cols[ci]
		if col.Folded {
			folded = append(folded, v.railChip(c, r, ci, ""))
			continue
		}
		dir := "›"
		if ci < first {
			dir = "‹"
		}
		kids = append(kids, v.railChip(c, r, ci, dir))
	}
	if len(folded) > 0 {
		if len(kids) > 0 {
			kids = append(kids, ui.Text{Common: ui.Common{Key: "fh", Role: kit.RoleMicro}, Text: "Collapsed", Lines: 1})
		}
		kids = append(kids, folded...)
	}
	return ui.Col{Common: ui.Common{Key: "rail", Role: roleRail, Min: &ui.Bounds{W: ui.Ch(railW)}, Max: &ui.Bounds{W: ui.Ch(railW)}}, Gap: ui.GapXS, Children: kids}
}

// railChip is one rail entry: glyph, name, count and the side arrow ("" for a collapsed column).
func (v *View) railChip(c *app.Ctx, r *rctx, ci int, dir string) tern.Element {
	col := v.m.Cols[ci]
	role, title := roleChip, "Show "+col.Title
	if col.Folded {
		role, title = roleChipFold, "Expand "+col.Title+" (collapsed)"
	}
	kids := []tern.Element{colIcon(r, col, ui.SizeXS),
		ui.Text{Common: ui.Common{Key: "n", Role: "mc.group.name", Grow: 1, Basis: ui.BasisFrac(0)}, Text: col.Title, Lines: 1, Truncate: ui.TruncateEnd},
		ui.Text{Common: ui.Common{Key: "c", Role: kit.RoleCaption}, Text: strconv.Itoa(col.Count), Lines: 1}}
	if dir != "" {
		kids = append(kids, ui.Text{Common: ui.Common{Key: "d", Role: kit.RoleCaption}, Text: dir, Lines: 1})
	}
	common := ui.Common{Key: "k" + strconv.Itoa(ci), Role: role, Title: title, Drop: "drop",
		OnClick: func(*tern.Action) { v.reveal(ci); c.Redraw() },
		OnAction: map[string]func(*tern.Action){"drop": func(a *tern.Action) {
			v.pointerDrop(c, a.Item, v.focusLane(), ci, 0)
			c.Redraw()
		}}}
	if v.mv != nil && v.mv.col == ci {
		common.Mark = markTarget
		common.Title = "Drop into " + col.Title + " (enter)"
	}
	return ui.Row{Common: common, Gap: ui.GapSM, Align: ui.AlignCenter, Children: kids}
}

// reveal brings a column into view: expands it when collapsed, then puts the cursor (or the move
// target) on it.
func (v *View) reveal(ci int) {
	if ci < 0 || ci >= len(v.m.Cols) {
		return
	}
	if v.mv != nil {
		v.mv.col, v.mv.slot, v.mv.slotPicked = ci, 0, false
		return
	}
	if col := v.m.Cols[ci]; col.Folded {
		v.toggleHidden(col.Status)
		v.m.Cols[ci].Folded = false
	}
	v.setCursor(Cursor{v.cur.Lane, ci, 0})
}

// colHead is a column head (board-column.tsx): glyph, name, count; collapse and "+" at the end.
func (v *View) colHead(c *app.Ctx, r *rctx, ci int) tern.Element {
	col := v.m.Cols[ci]
	kids := []tern.Element{colIcon(r, col, ui.SizeSM),
		ui.Text{Common: ui.Common{Key: "t", Role: "mc.group.name", Title: col.Title}, Text: col.Title, Lines: 1, Truncate: ui.TruncateEnd},
		ui.Text{Common: ui.Common{Key: "n", Role: kit.RoleCaption}, Text: strconv.Itoa(col.Count), Lines: 1},
		ui.Row{Common: ui.Common{Key: "sp", Grow: 1}},
	}
	if col.Status != "" {
		kids = append(kids, ui.Button{Common: ui.Common{Key: "fold", Title: "Collapse " + col.Title + " (c)", OnClick: func(*tern.Action) {
			v.toggleHidden(col.Status)
			c.Redraw()
		}}, Icon: "minimize", Variant: ui.ButtonQuiet, Size: ui.SizeSM})
	}
	kids = append(kids, ui.Button{Common: ui.Common{Key: "add", Title: "New issue in " + col.Title, OnClick: func(*tern.Action) { v.newIn(c, ci, v.cur.Lane); c.Redraw() }},
		Icon: "plus", Variant: ui.ButtonQuiet, Size: ui.SizeSM})
	return ui.Row{Common: ui.Common{Key: "h", Role: roleColHead}, Gap: ui.GapSM, Align: ui.AlignCenter, Children: kids}
}

// cell renders the cards of one lane × column, windowed to fit cards around the cursor (or the first
// ones when the cursor is elsewhere), with "N more" markers, the move ghost and the drop targets.
func (v *View) cell(c *app.Ctx, r *rctx, lane, ci, fit int, grow bool) tern.Element {
	cards := v.m.Cell(lane, ci)
	focus := -1
	if lane == v.cur.Lane && ci == v.cur.Col {
		focus = v.cur.Row
	}
	ghostAt := -1
	if v.mv != nil && v.mv.col == ci && v.mv.lane == lane && (v.mv.col != v.mv.from.Col || v.mv.lane != v.mv.from.Lane || v.mv.slotPicked) {
		ghostAt = v.mv.slot
		focus = max(0, v.mv.slot-1)
	}
	lo, hi := 0, len(cards)
	if len(cards) > fit {
		if focus < 0 {
			lo, hi = 0, fit
		} else {
			lo, hi = kit.Page(focus, len(cards), fit)
		}
	}
	key := fmt.Sprintf("c%d-%d", lane, ci)
	var kids []tern.Element
	if lo > 0 {
		kids = append(kids, v.more(c, "up", fmt.Sprintf("↑ %d more", lo), Cursor{lane, ci, lo - 1}))
	}
	moving := v.mv != nil
	for i := lo; i < hi; i++ {
		if i == ghostAt {
			kids = append(kids, v.ghost(c))
		}
		kids = append(kids, v.card(c, r, cards[i], Cursor{lane, ci, i}, !moving && focus == i, v.m.Cols[ci].Cat))
	}
	if ghostAt >= hi || (ghostAt >= 0 && len(cards) == 0) {
		kids = append(kids, v.ghost(c))
	}
	if hi < len(cards) {
		kids = append(kids, v.more(c, "down", fmt.Sprintf("↓ %d more", len(cards)-hi), Cursor{lane, ci, hi}))
	}
	if len(kids) == 0 {
		kids = append(kids, ui.Text{Common: ui.Common{Key: "empty", Role: roleEmpty}, Text: "No issues", Lines: 1})
	}
	common := ui.Common{Key: key, Drag: "reorder", OnAction: map[string]func(*tern.Action){
		"reorder": func(a *tern.Action) { v.pointerDrop(c, a.Item, lane, ci, toInt(a.Value)); c.Redraw() },
	}}
	if len(cards) == 0 {
		common.Drop = "drop"
		common.OnAction["drop"] = func(a *tern.Action) { v.pointerDrop(c, a.Item, lane, ci, 0); c.Redraw() }
	}
	if grow {
		common.Grow, common.Basis = 1, ui.BasisFrac(0)
	}
	return ui.Col{Common: common, Gap: ui.GapSM, Children: kids}
}

// more is a "↑ 4 more" marker; a click pages the cursor there.
func (v *View) more(c *app.Ctx, key, text string, to Cursor) tern.Element {
	return ui.Text{Common: ui.Common{Key: key, Role: roleMore, Title: "Show more cards", OnClick: func(*tern.Action) {
		if v.mv == nil {
			v.setCursor(to)
		}
		c.Redraw()
	}}, Text: text, Lines: 1}
}

func toInt(x any) int {
	switch n := x.(type) {
	case float64:
		return int(n)
	case int:
		return n
	case string:
		i, _ := strconv.Atoi(n)
		return i
	}
	return 0
}

// pointerDrop applies a pointer drag: item is the dragged card's node id, whose last segment is the
// card key (its identifier).
func (v *View) pointerDrop(c *app.Ctx, item string, lane, ci, slot int) {
	ident := item[strings.LastIndex(item, ".")+1:]
	for l := range v.m.Lanes {
		for _, cell := range v.m.Lanes[l].Cells {
			for _, is := range cell {
				if is.Identifier == ident {
					v.drop(c, is, ci, lane, slot)
					return
				}
			}
		}
	}
}

// ghost is the move-mode drop slot: a dashed brand outline naming the card and the destination.
func (v *View) ghost(c *app.Ctx) tern.Element {
	is := v.byID(v.mv.id)
	label := "Drop here"
	if is != nil {
		label = is.Identifier + "  " + is.Title
	}
	dest := v.m.Cols[v.mv.col].Title
	if l := v.m.Lanes[v.mv.lane]; l.Key != "all" {
		dest += " · " + laneName(l)
	}
	return ui.Col{Common: ui.Common{Key: "ghost", Role: roleGhost}, Gap: ui.GapXS, Children: []tern.Element{
		ui.Text{Common: ui.Common{Key: "t", Role: roleCardTitle}, Text: label, Lines: 1, Truncate: ui.TruncateEnd},
		ui.Text{Common: ui.Common{Key: "d", Role: kit.RoleCaption}, Spans: []ui.Span{kit.Sp("Drop into "+dest, "accent"), kit.Muted("  ·  enter")}, Lines: 1, Truncate: ui.TruncateEnd},
	}}
}

// age is how long the card has been in its column: a local move made here, else the timeline (loaded on
// demand for started columns only, where the colour matters), else last activity.
func (v *View) age(c *app.Ctx, is *domain.Issue, cat string) (time.Time, bool) {
	if t, ok := v.movedAt[is.ID]; ok {
		return t, true
	}
	if cat != "started" {
		return ColumnAge(is, nil, false)
	}
	tl, st := c.Store.Timeline(is.ID)
	return ColumnAge(is, tl, st.Loaded && st.Err == nil)
}

func builtin(status string) bool {
	return slices.Contains(domain.Categories, domain.StatusCategory(status))
}

func propText(def *domain.PropertyDef, raw []byte) string {
	val := decodeRaw(raw)
	if s, ok := val.(string); ok {
		for _, o := range def.Config.Options {
			if o.ID == s {
				return o.Name
			}
		}
		return s
	}
	return strings.Trim(string(raw), `"`)
}

// laneName is a lane's display title (a parent lane's title without its identifier).
func laneName(l Lane) string {
	if l.Ref != nil {
		return l.Ref.Title
	}
	return l.Title
}

// laneHead is a swimlane header (swimlane-view.tsx): chevron, the lane's glyph (parent status, project
// folder, assignee avatar), its title, the parent's identifier pill and the card count. The focus lane
// is filled; a click puts the cursor on the lane's first card.
func (v *View) laneHead(c *app.Ctx, r *rctx, l, ci0 int) tern.Element {
	lane := v.m.Lanes[l]
	kids := []tern.Element{ui.Icon{Common: ui.Common{Key: "chev"}, Name: ui.IconChev}}
	switch {
	case lane.Ref != nil:
		kids = append(kids, kit.IssueStatusIcon(r.q, lane.Ref, ui.SizeSM, false))
	case lane.Value.Kind == query.GroupProject && lane.Value.ProjectID != nil:
		kids = append(kids, ui.Icon{Common: ui.Common{Key: "i"}, Name: "folder"})
	case lane.Value.Kind == query.GroupAssignee && lane.Value.Actor != nil:
		kids = append(kids, kit.Avatar(lane.Title, lane.Value.Actor.Type, ui.SizeSM))
	}
	kids = append(kids, ui.Text{Common: ui.Common{Key: "t", Role: roleLaneTitle, Title: lane.Title}, Text: laneName(lane), Lines: 1, Truncate: ui.TruncateEnd})
	if lane.Ref != nil {
		kids = append(kids, kit.Chip(lane.Ref.Identifier, ""))
	}
	kids = append(kids, ui.Text{Common: ui.Common{Key: "n", Role: kit.RoleCaption}, Text: strconv.Itoa(lane.Count), Lines: 1})
	mark := ui.Mark("")
	if l == v.focusLane() {
		mark = kit.MarkSel
	}
	return ui.Row{Common: ui.Common{Key: "lh", Role: roleLaneHead, Mark: mark, OnClick: func(*tern.Action) {
		if v.mv != nil {
			v.mv.lane = l
		} else {
			v.setCursor(v.m.Edge(Cursor{l, ci0, 0}, -1))
			if v.cur.Lane != l {
				v.setCursor(Cursor{l, ci0, 0})
			}
		}
		c.Redraw()
	}}, Gap: ui.GapSM, Align: ui.AlignCenter, Children: kids}
}

// lanes renders swimlanes: a head row of column trays, then per lane its header and a row of cell
// trays under the heads. Lanes are windowed around the focus lane; it shows more cards per cell.
func (v *View) lanes(c *app.Ctx, r *rctx, shown []int) tern.Element {
	budget := max(r.card*laneCards+2, r.fit*r.card) // lines for lane bodies
	fl := v.focusLane()
	laneLines := func(l int) int {
		n := 0
		for _, ci := range shown {
			n = max(n, len(v.m.Cell(l, ci)))
		}
		cap := laneCards
		if l == fl {
			cap = focusCards(r)
		}
		return 3 + max(1, min(n, cap))*r.card
	}
	// grow a window around the focus lane until the budget is spent
	a, b := fl, fl+1
	used := laneLines(fl)
	for {
		grew := false
		if b < len(v.m.Lanes) && used+laneLines(b) <= budget {
			used += laneLines(b)
			b++
			grew = true
		}
		if a > 0 && used+laneLines(a-1) <= budget {
			a--
			used += laneLines(a)
			grew = true
		}
		if !grew {
			break
		}
	}
	tray := func(key string, col Column, kids ...tern.Element) tern.Element {
		return ui.Col{Common: ui.Common{Key: key, Role: v.colRole(col), Grow: 1, Basis: ui.BasisFrac(0), Max: &ui.Bounds{W: ui.Ch(maxColW)}}, Gap: ui.GapSM, Children: kids}
	}
	heads := make([]tern.Element, 0, len(shown))
	for _, ci := range shown {
		heads = append(heads, tray("hc"+strconv.Itoa(ci), v.m.Cols[ci], v.colHead(c, r, ci)))
	}
	kids := []tern.Element{ui.Row{Common: ui.Common{Key: "heads"}, Gap: ui.GapMD, Align: ui.AlignStart, Children: heads}}
	if a > 0 {
		kids = append(kids, v.lanesMore(c, "lup", fmt.Sprintf("↑ %d more %s", a, plural(a, "lane")), a-1))
	}
	for l := a; l < b; l++ {
		fit := laneCards
		if l == fl {
			fit = focusCards(r)
		}
		cells := make([]tern.Element, 0, len(shown))
		for _, ci := range shown {
			cells = append(cells, tray("lc"+strconv.Itoa(ci), v.m.Cols[ci], v.cell(c, r, l, ci, fit, true)))
		}
		kids = append(kids, ui.Col{Common: ui.Common{Key: "lane" + strconv.Itoa(l)}, Gap: ui.GapXS, Children: []tern.Element{
			v.laneHead(c, r, l, shown[0]),
			ui.Row{Common: ui.Common{Key: "cells", Transition: ui.TransitionLayout}, Gap: ui.GapMD, Align: ui.AlignStretch, Children: cells},
		}})
	}
	if b < len(v.m.Lanes) {
		kids = append(kids, v.lanesMore(c, "ldown", fmt.Sprintf("↓ %d more %s", len(v.m.Lanes)-b, plural(len(v.m.Lanes)-b, "lane")), b))
	}
	return ui.Col{Common: ui.Common{Key: "lanes"}, Gap: ui.GapMD, Children: kids}
}

// focusCards is how many cards a cell of the focus lane shows: half the column, so the lanes around it
// stay in view.
func focusCards(r *rctx) int { return max(laneCards+1, r.fit/2) }

func plural(n int, word string) string {
	if n == 1 {
		return word
	}
	return word + "s"
}

// lanesMore is a "↓ 3 more lanes" marker; a click focuses that lane.
func (v *View) lanesMore(c *app.Ctx, key, text string, lane int) tern.Element {
	return ui.Text{Common: ui.Common{Key: key, Role: roleMore, OnClick: func(*tern.Action) {
		if v.mv != nil {
			v.mv.lane = lane
		} else {
			v.setCursor(Cursor{lane, v.cur.Col, 0})
		}
		c.Redraw()
	}}, Text: text, Lines: 1}
}

// compact is the 430 px layout: the column switcher (every column as a pill with its glyph and count;
// collapsed ones muted), then the focus column's tray (as lane sections when swimlanes are on).
func (v *View) compact(c *app.Ctx, r *rctx) (tern.Element, []tern.Element) {
	fc := v.focusCol()
	tabs := make([]tern.Element, len(v.m.Cols))
	for i, col := range v.m.Cols {
		role, title := roleTab, "Show "+col.Title
		if col.Folded {
			role, title = roleTabFold, "Expand "+col.Title+" (collapsed)"
		}
		mark := ui.Mark("")
		switch {
		case v.mv != nil && i == fc:
			mark = markTarget
		case i == fc:
			mark = kit.MarkSel
		}
		tabs[i] = ui.Row{Common: ui.Common{Key: "s" + strconv.Itoa(i), Role: role, Mark: mark, Title: title, Drop: "drop",
			OnClick: func(*tern.Action) { v.reveal(i); c.Redraw() },
			OnAction: map[string]func(*tern.Action){"drop": func(a *tern.Action) {
				v.pointerDrop(c, a.Item, v.focusLane(), i, 0)
				c.Redraw()
			}}}, Gap: ui.GapXS, Align: ui.AlignCenter, Children: []tern.Element{
			colIcon(r, col, ui.SizeXS),
			ui.Text{Common: ui.Common{Key: "n"}, Text: col.Title, Lines: 1},
			ui.Text{Common: ui.Common{Key: "c", Role: kit.RoleCaption}, Text: strconv.Itoa(col.Count), Lines: 1},
		}}
	}
	sw := ui.Row{Common: ui.Common{Key: "switch", Role: roleSwitch}, Gap: ui.GapXS, Align: ui.AlignCenter, Wrap: true, Children: tabs}
	if fc < 0 || fc >= len(v.m.Cols) || (v.m.Cols[fc].Folded && v.mv == nil) {
		return sw, []tern.Element{kit.Empty("Every column is collapsed", "Tap a column above or press ⇧C to show them all.")}
	}
	col := v.m.Cols[fc]
	fit := r.fit
	trayOf := func(key string, kids ...tern.Element) tern.Element {
		return ui.Col{Common: ui.Common{Key: key, Role: v.colRole(col)}, Gap: ui.GapSM, Children: kids}
	}
	if len(v.m.Lanes) == 1 && v.m.Lanes[0].Key == "all" {
		return sw, []tern.Element{ui.Col{Common: ui.Common{Key: "col", Role: v.colRole(col), Min: &ui.Bounds{H: ui.Lines(float64(r.avail - 2))}}, Gap: ui.GapSM,
			Children: []tern.Element{v.cell(c, r, 0, fc, fit, false)}}}
	}
	fl := v.focusLane()
	var kids []tern.Element
	budget := fit * r.card
	used := 0
	for l := range v.m.Lanes {
		n := len(v.m.Cell(l, fc))
		if n == 0 && l != fl {
			continue
		}
		cap := laneCards
		if l == fl {
			cap = focusCards(r)
		}
		need := 3 + min(n, cap)*r.card
		if l < fl && used+need > budget/2 {
			continue // keep room for the focus lane and what follows it
		}
		if l > fl && used+need > budget {
			break
		}
		used += need
		kids = append(kids, ui.Col{Common: ui.Common{Key: "lane" + strconv.Itoa(l)}, Gap: ui.GapXS, Children: []tern.Element{
			v.laneHead(c, r, l, fc), trayOf("col", v.cell(c, r, l, fc, cap, false))}})
	}
	return sw, []tern.Element{ui.Col{Common: ui.Common{Key: "lanes"}, Gap: ui.GapMD, Children: kids}}
}

// Overlay is the peek drawer (with the panel's own pickers), a confirmation, a picker or the create form.
func (v *View) Overlay(c *app.Ctx, sz app.Size) tern.Element {
	switch {
	case v.form.Open():
		return v.form.Overlay(c, sz)
	case v.fpanel.Capturing():
		return v.fpanel.Overlay(c, sz)
	case v.dlg != nil:
		return v.dialogOverlay(c)
	case v.pick.Open():
		return v.pick.Overlay()
	case v.peek && v.panel != nil:
		return v.peekOverlay(c, sz)
	}
	return nil
}

func (v *View) peekOverlay(c *app.Ctx, sz app.Size) tern.Element {
	frac := map[app.Density]float64{app.Compact: 1, app.Normal: 0.72, app.Wide: 0.5}[sz.Density]
	inner := app.Size{Cols: int(float64(sz.Cols) * frac), Rows: sz.Rows}
	inner.Density = app.DensityFor(inner.Cols)
	meta := ""
	if is := v.selected(); is != nil && v.cur.Col < len(v.m.Cols) {
		meta = fmt.Sprintf("%s · %d of %d", v.m.Cols[v.cur.Col].Title, v.cur.Row+1, len(v.m.Cell(v.cur.Lane, v.cur.Col)))
	}
	drawer := ui.Overlay{Common: ui.Common{Key: "peek"}, Side: ui.SideRight, SizeFrac: frac, Head: ui.T(v.panel.Ident()), Meta: ui.T(meta),
		End:      ui.Button{Common: ui.Common{Key: "close", OnClick: func(*tern.Action) { v.peek = false; c.Redraw() }}, Icon: "x", Variant: ui.ButtonQuiet, Size: ui.SizeSM, Keys: []string{"esc"}},
		Children: []tern.Element{v.panel.Render(c, inner)}}
	if o := v.panel.Overlay(c, inner); o != nil {
		return tern.Nodes{drawer, o}
	}
	return drawer
}
