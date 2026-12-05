package home

import (
	"fmt"
	"slices"
	"strconv"

	"github.com/stencil-hq/tern-sdk/go/tern"
	"github.com/stencil-hq/tern-sdk/go/tern/el"
	"github.com/stencil-hq/tern-sdk/go/tern/ui"

	"github.com/theblazehen/tern-multica/internal/app"
	"github.com/theblazehen/tern-multica/internal/domain"
	"github.com/theblazehen/tern-multica/internal/kit"
	"github.com/theblazehen/tern-multica/internal/view/needpat"
	"github.com/theblazehen/tern-multica/internal/view/window"
)

// Render draws the head, the stats strip and the tile bands. The tiles flow in the width the shell
// gives (sz.Cols), so a Master column or a Wide pane inside a multi-pane shell gets fewer columns.
func (v *View) Render(c *app.Ctx, sz app.Size) []tern.Element {
	n := gridCols(sz)
	bs := bands(tileIDs, n)
	ownWin := len(bs) > 0 && len(bs[0]) == 1 && bs[0][0] == "window"
	grid := len(bs)
	if ownWin {
		grid--
	}
	f := fitRows(sz.Density, sz.Rows, grid, ownWin)
	tsz := app.Size{Cols: tileCols(sz.Cols, n), Rows: sz.Rows, Master: sz.Master}
	tsz.Density = app.DensityFor(tsz.Cols)
	p := newPage(c, v.win, tsz, f.open)

	if !slices.Contains(tileIDs, v.focus) {
		v.focus, v.row = tileIDs[0], -1
	}
	tiles := make(map[string]tile, len(tileIDs))
	lay := layout{bands: bs, fit: f, rows: make(map[string][]row, len(tileIDs))}
	for _, id := range tileIDs {
		if id == "window" && ownWin {
			wp := *p
			wp.sz = app.Size{Cols: tileCols(sz.Cols, 1), Rows: sz.Rows, Master: sz.Master}
			wp.sz.Density = app.DensityFor(wp.sz.Cols)
			tiles[id] = wp.build(id)
		} else {
			tiles[id] = p.build(id)
		}
		lay.rows[id] = tiles[id].rows
	}
	v.lay = lay
	v.row = min(v.row, len(lay.rows[v.focus])-1)

	var out []tern.Element
	if f.stats {
		out = append(out, v.head(c))
		out = append(out, v.stats(c, p, sz.Density == app.Compact || n == 1 && sz.Cols < 80)...)
	} // a tight strip under the agent drops the head (the shell names the view) and the stats
	if err := p.ist.err; err != nil && !p.ist.loaded {
		switch kit.Explain(err).Kind {
		case kit.ProblemAuth, kit.ProblemWorkspace, kit.ProblemUnreachable: // the whole workspace is out: say how to fix it once
			out = append(out, kit.Failed("your workspace", err))
		}
	}
	focusBand, _ := bandOf(bs, v.focus)
	for b, ids := range bs {
		folded := f.folded >= 0 && b != focusBand
		limit := f.open
		if folded {
			limit = f.folded
		}
		basis := 1 / float64(n)
		if ownWin && b == 0 {
			folded, basis = f.winFold && (b != focusBand || !f.stats), 1 // a tight strip keeps the ticket to its line even when focused
		}
		cards := make([]tern.Element, 0, len(ids))
		for _, id := range ids {
			cards = append(cards, v.card(c, tiles[id], folded, limit, basis))
		}
		out = append(out, ui.Row{Common: ui.Common{Key: fmt.Sprintf("band%d", b)}, Gap: ui.GapMD, Align: ui.AlignStretch, Children: cards})
	}
	return []tern.Element{ui.Col{Common: ui.Common{Key: "home"}, Gap: ui.GapMD, Children: out}}
}

func (v *View) head(c *app.Ctx) tern.Element {
	meta := ""
	if ws, _ := c.Store.Workspace(); ws.Name != "" {
		meta = ws.Name
	}
	if me, _ := c.Store.Me(); me.Name != "" {
		if meta != "" {
			meta += " · "
		}
		meta += me.Name
	}
	return kit.Head("Home", meta)
}

// card draws a tile the web's dashboard way: a radius-12 surface card whose head row (icon, title, the
// counts, then the target view's name and a chevron that light up on hover) opens the view, the rows as
// web list rows (issues as kit.IssueLine), and a "+N more in View ›" foot. The focused tile carries a ring
// (Mark sel). Folded, it shows limit rows and no foot; the window tile folds to its one line.
func (v *View) card(c *app.Ctx, t tile, folded bool, limit int, basis float64) tern.Element {
	focused := v.focus == t.id
	label := viewTitle[t.view]
	id := t.id
	open := func(*tern.Action) { v.focus, v.row = id, -1; v.navigate(c, t.view, ""); c.Redraw() }
	hd := []tern.Element{ui.Icon{Common: ui.Common{Key: "ic"}, Name: t.icon}}
	title, meta := t.title, t.meta
	if t.id == "window" && t.body != nil && !folded {
		// The pinned ticket's summary under the head opens with "This window" and names the ticket.
		title, meta = "", []ui.Span{kit.Sp("Pinned to this pane", "")}
	}
	if title != "" {
		hd = append(hd, ui.Text{Common: ui.Common{Key: "t", Role: roleTileTitle}, Text: title, Lines: 1})
	}
	hd = append(hd, ui.Text{Common: ui.Common{Key: "m", Role: kit.RoleCaption, Grow: 1, Basis: ui.BasisFrac(0)}, Spans: meta, Lines: 1, Wrap: ui.WrapNone, Truncate: ui.TruncateEnd})
	if focused && v.row < 0 {
		hd = append(hd, kit.Kbd("↵"))
	}
	hd = append(hd, ui.Text{Common: ui.Common{Key: "go", Role: roleGo}, Text: label, Lines: 1}, ui.Icon{Common: ui.Common{Key: "chev", Role: roleGo}, Name: ui.IconChevR})
	head := ui.Row{Common: ui.Common{Key: "head", Role: "home.open." + t.id, Title: "Open " + label, OnClick: open}, Align: ui.AlignCenter, Children: hd}

	kids := []tern.Element{head}
	switch {
	case t.id == "window":
		kids = append(kids, v.windowBody(c, t, folded)...)
	case len(t.rows) > 0:
		shown := t.rows[:min(len(t.rows), limit)]
		for i, r := range shown {
			kids = append(kids, v.rowNode(c, t, i, r))
		}
		if more := t.total - len(shown); more > 0 && !folded && t.id != "recent" {
			kids = append(kids, ui.Text{Common: ui.Common{Key: "more", Role: "home.more." + t.id, OnClick: open}, Lines: 1,
				Text: fmt.Sprintf("+%d more in %s  ›", more, label)})
		}
	case t.note != nil && !(folded && limit == 0):
		kids = append(kids, placeholder(*t.note, folded && limit <= 1))
	case t.body != nil && !(folded && limit == 0):
		kids = append(kids, ui.Col{Common: ui.Common{Key: "body", Role: roleTileBody}, Children: []tern.Element{t.body}})
	}
	cm := ui.Common{Key: "tile-" + t.id, Role: "home.tile." + t.id, Grow: 1, Basis: ui.BasisFrac(basis), Shrink: new(1.0),
		OnClick:    func(*tern.Action) { v.focus, v.row = id, -1; c.Redraw() },
		OnDblClick: open}
	if focused {
		cm.Mark = kit.MarkSel
	}
	return ui.Col{Common: cm, Gap: ui.GapNone, Children: kids}
}

// windowBody is the lead tile's content: the pinned ticket's summary, or the invitation to pin one;
// folded, the one line (the ticket never leaves the start page).
func (v *View) windowBody(c *app.Ctx, t tile, folded bool) []tern.Element {
	if folded {
		return []tern.Element{ui.Text{Common: ui.Common{Key: "line", Role: "home.window.line"}, Lines: 1, Truncate: ui.TruncateEnd, Spans: t.line}}
	}
	if t.body != nil {
		return []tern.Element{ui.Col{Common: ui.Common{Key: "body", Role: roleTileBody}, Children: []tern.Element{t.body}}}
	}
	// p works from anywhere on Home while nothing is pinned; the head already carries the pin icon.
	text := "Pick the ticket this pane's agent works on: its status, blockers and latest comment then lead this page. The pin is local to this Tern pane; nothing is written to Multica."
	return []tern.Element{ui.Empty{CommonWithoutTitle: ui.CommonWithoutTitle{Key: "invite", Role: "home.invite"}, Variant: ui.EmptyCenter, Icon: new(ui.IconPin),
		Title: ui.T("Pin this window’s ticket"), Text: ui.T(text),
		Children: []tern.Element{ui.Button{Common: ui.Common{Key: "pin", Role: "home.pin",
			OnClick: func(*tern.Action) { v.focus, v.row = "window", -1; v.openPick(c); c.Redraw() }},
			Text: "Pin a ticket…", Icon: ui.IconPin, Keys: []string{"p"}, Variant: ui.ButtonPrimary, Size: ui.SizeSM}}}}
}

// rowNode draws one tile row inside its click target (role home.row.<tile>): issues as the web's issue row
// (kit.IssueLine, compact, status glyph first, the row's fact as its trailing caption), the rest as the
// same row frame with their lead (avatar, dot, icon), label and value. The keyboard's row is selected.
func (v *View) rowNode(c *app.Ctx, t tile, i int, r row) tern.Element {
	sel := v.focus == t.id && v.row == i
	var end []tern.Element
	if len(r.value) > 0 {
		end = append(end, ui.Text{Common: ui.Common{Key: "val", Role: kit.RoleCaption}, Spans: r.value, Lines: 1, Wrap: ui.WrapNone})
	}
	if r.bar != "" {
		end = append(end, el.Span{Common: ui.Common{Key: "bar"}, Class: "mc-home-bar", Attrs: map[string]any{"data-p": r.bar}})
	}
	var line tern.Element
	if r.is != nil {
		line = kit.IssueLine(c.Store.QueryContext(), r.is, c.Store.Now(), kit.LineOpts{Variant: kit.VariantCompact, ShowStatus: true, Running: r.running, Selected: sel, Key: "line", End: end})
	} else {
		kids := append([]tern.Element{}, r.lead...)
		kids = append(kids, ui.Text{Common: ui.Common{Key: "label", Grow: 1, Basis: ui.BasisFrac(0)}, Spans: r.label, Lines: 1, Wrap: ui.WrapNone, Truncate: ui.TruncateEnd})
		kids = append(kids, end...)
		mark := ui.Mark("")
		if sel {
			mark = kit.MarkSel
		}
		line = ui.Row{Common: ui.Common{Key: "line", Role: kit.RoleRow, Mark: mark}, Gap: ui.GapSM, Align: ui.AlignCenter, Children: kids}
	}
	return ui.Col{Common: ui.Common{Key: r.key, Role: "home.row." + t.id, Title: r.tip,
		OnClick: func(*tern.Action) { v.focus, v.row = t.id, i; v.navigate(c, t.view, r.open); c.Redraw() }}, Children: []tern.Element{line}}
}

// placeholder is a tile's designed empty/error state: the icon in a soft circle (toned), the title and
// the why on a wrapped caption under it. short drops the why.
func placeholder(n note, short bool) tern.Element {
	style := "strong"
	if n.tone == ui.ToneError {
		style = "error"
	}
	text := []tern.Element{ui.Text{Common: ui.Common{Key: "t"}, Lines: 1, Truncate: ui.TruncateEnd, Spans: []ui.Span{kit.Sp(n.title, style)}}}
	if n.text != "" && !short {
		text = append(text, ui.Text{Common: ui.Common{Key: "why", Role: kit.RoleCaption}, Wrap: ui.WrapWord, Lines: 3, Truncate: ui.TruncateEnd, Text: n.text})
	}
	return ui.Row{Common: ui.Common{Key: "note", Role: roleNote}, Align: ui.AlignStart, Children: []tern.Element{
		el.Span{Common: ui.Common{Key: "i", Tone: n.tone}, Class: "mc-home-ic", Children: []tern.Element{ui.Icon{Name: n.icon}}},
		ui.Col{Common: ui.Common{Key: "b", Grow: 1, Basis: ui.BasisFrac(0)}, Gap: ui.GapNone, Children: text},
	}}
}

// stat is one number tile of the strip: what it counts, the number ("…" while loading, "—" when it cannot
// be known), a sub line, the tone of the number (meaning only) and the view a click opens.
type stat struct {
	key, label, value, sub, view string
	tone                         ui.Tone
}

// statsOf computes the strip: four numbers that say whether anything needs attention.
func statsOf(p *page) []stat {
	mine := stat{key: "mine", label: "Mine open", value: "…", view: "mine"}
	needs := stat{key: "needs", label: "Review / blocked", value: "…", view: "mine"}
	if p.ist.loaded {
		l := window.Overview(p.all, p.q)
		started := 0
		for _, is := range l.Mine {
			if is.Category() == domain.CategoryInProgress {
				started++
			}
		}
		mine.value, mine.sub = strconv.Itoa(len(l.Mine)), fmt.Sprintf("%d in progress", started)
		xs := needsYou(p.all, p.q)
		blocked := 0
		for _, is := range xs {
			if is.Category() == domain.CategoryBlocked {
				blocked++
			}
		}
		needs.value, needs.sub = strconv.Itoa(len(xs)), fmt.Sprintf("%d blocked · %d in review", blocked, len(xs)-blocked)
		if blocked > 0 {
			needs.tone = ui.ToneWarning
		}
	} else if p.ist.err != nil {
		mine.value, mine.sub, mine.tone = "—", "couldn’t load", ui.ToneError
		needs.value, needs.sub, needs.tone = "—", "couldn’t load", ui.ToneError
	}
	inbox := stat{key: "inbox", label: "Unread inbox", value: "…", view: "inbox"}
	switch u, st := p.c.Store.InboxUnread(); {
	case st.Err != nil && needpat.Is(st.Err):
		inbox.value, inbox.sub = "—", "personal token needed"
	case st.Err != nil:
		inbox.value, inbox.sub, inbox.tone = "—", "couldn’t load", ui.ToneError
	case st.Loaded:
		inbox.value, inbox.sub = strconv.Itoa(int(u)), "all read"
		if u > 0 {
			inbox.tone, inbox.sub = ui.ToneAccent, "new for you"
		}
	}
	auto := stat{key: "autopilots", label: "Active autopilots", value: "…", view: "autopilots"}
	if aps, st := p.c.Store.Autopilots(); st.Loaded {
		next, active := nextRuns(aps)
		auto.value, auto.sub = strconv.Itoa(active), "nothing scheduled"
		if len(next) > 0 {
			auto.sub = "next in " + nextIn(next[0].NextRunAt.Time, p.now)
		}
	} else if st.Err != nil {
		auto.value, auto.sub, auto.tone = "—", "couldn’t load", ui.ToneError
	}
	return []stat{mine, needs, inbox, auto}
}

// stats is the strip as the web's number tiles (a surface card each: the label, a large number, a sub
// line), each opening its view; two rows of two when narrow, where four side by side would not fit.
func (v *View) stats(c *app.Ctx, p *page, narrow bool) []tern.Element {
	var tiles []tern.Element
	for _, s := range statsOf(p) {
		view := s.view
		tiles = append(tiles, ui.Col{Common: ui.Common{Key: s.key, Role: "home.stat." + s.key, Grow: 1, Basis: ui.BasisFrac(0), Title: "Open " + viewTitle[view],
			OnClick: func(*tern.Action) { v.navigate(c, view, ""); c.Redraw() }}, Gap: ui.GapNone, Children: []tern.Element{
			ui.Text{Common: ui.Common{Key: "l", Role: roleStatLabel}, Text: s.label, Lines: 1, Truncate: ui.TruncateEnd},
			ui.Text{Common: ui.Common{Key: "n", Role: roleStatNum, Tone: s.tone}, Text: s.value, Lines: 1},
			ui.Text{Common: ui.Common{Key: "s", Role: kit.RoleCaption}, Text: s.sub, Lines: 1, Truncate: ui.TruncateEnd},
		}})
	}
	if narrow {
		return []tern.Element{
			ui.Row{Common: ui.Common{Key: "stats"}, Gap: ui.GapMD, Align: ui.AlignStretch, Children: tiles[:2]},
			ui.Row{Common: ui.Common{Key: "stats2"}, Gap: ui.GapMD, Align: ui.AlignStretch, Children: tiles[2:]},
		}
	}
	return []tern.Element{ui.Row{Common: ui.Common{Key: "stats"}, Gap: ui.GapMD, Align: ui.AlignStretch, Children: tiles}}
}
