package adaptive

import (
	"fmt"
	"strings"

	"github.com/stencil-hq/tern-sdk/go/tern"
	"github.com/stencil-hq/tern-sdk/go/tern/ui"

	"github.com/theblazehen/tern-multica/internal/app"
	"github.com/theblazehen/tern-multica/internal/kit"
	"github.com/theblazehen/tern-multica/internal/shell/chrome"
)

// compact is the Compact renderer, a ~430 px column beside the agent, laid out like the web app on a
// phone: a header with the menu chip (every view, Search and New issue in a sheet), the view's title and
// this window's ticket as a pill; a segmented switcher with the neighbouring views that fit; the view
// in a page card that takes the rest of the height; a one-line key legend at the foot. [ and ] step,
// digits jump, ⇧V opens the menu.
type compact struct {
	quick  *chrome.Quick
	sheet  bool // the menu sheet is open
	cursor int  // sheet cursor (index into order(r))
	lo     int  // first tab of the switcher's window (kept so stepping is calm)
	trail  chrome.HomeTrail
}

// compactChrome is how many terminal rows the header, switcher and legend take (Size.Rows estimate).
const compactChrome = 7

func (s *compact) Render(c *app.Ctx, r *app.Registry, sz app.Size) tern.View {
	views := order(r)
	cur := r.Current()
	s.trail.Track(r.Active)
	p := chrome.Pinned(c)
	openSheet := func(*tern.Action) { s.open(r); c.Redraw() }

	// The header names the workspace, as the web's mobile header does; the view's own name is the
	// switcher's selected segment and its page header right below.
	name := "Multica"
	if ws, st := c.Store.Workspace(); st.Loaded && ws.Name != "" {
		name = ws.Name
	}
	head := ui.Row{Common: ui.Common{Key: "head", Role: "adaptive.head"}, Gap: ui.GapSM, Align: ui.AlignCenter, Children: []tern.Element{
		ui.Button{Common: ui.Common{Key: "menu", OnClick: openSheet, Title: "All views, Search, New issue (⇧V)", Aria: "Menu"},
			Icon: "sidebar", Variant: ui.ButtonQuiet, Size: ui.SizeSM, On: s.sheet},
		ui.Text{Common: ui.Common{Key: "title", Role: "adaptive.title", Grow: 1, Basis: ui.BasisFrac(0), OnClick: openSheet, Title: name + ": all views (⇧V)"},
			Spans: []ui.Span{kit.Sp(name, "")}, Lines: 1, Truncate: ui.TruncateEnd},
		pill(c, r, p, false),
	}}

	vsz := sz
	vsz.Cols = max(sz.Cols-paneCells, 20)
	vsz.Rows = max(sz.Rows-compactChrome, 8)
	body := ui.Split{Common: ui.Common{Key: "body", Role: chrome.RoleBody, Grow: 1}, Dir: ui.SplitCol,
		Children: []tern.Element{chrome.ViewCol(c, cur, vsz)}}

	main := []tern.Element{head, s.switcher(c, r, views, cur, sz), body}
	var layer []tern.Element
	switch {
	case s.quick.Open():
		layer = append(layer, s.quick.Overlay(c, vsz))
	case s.sheet:
		layer = append(layer, s.sheetNode(c, r, sz))
	default:
		if o := cur.Overlay(c, vsz); o != nil {
			layer = append(layer, o)
		}
	}
	layer = append(layer, kit.Toasts(c)...)
	return tern.View{Main: ui.Nodes(main...), Dock: ui.Nodes(s.legend(c, cur, s.trail.Back(r.Active) && !cur.Capturing())), Layer: ui.Nodes(layer...)}
}

// switcher is the segmented control of the views that fit around the current one (short labels and
// unread counts); the menu chip reaches the rest.
func (s *compact) switcher(c *app.Ctx, r *app.Registry, views []app.View, cur app.View, sz app.Size) tern.Element {
	items := make([]ui.Tab, len(views))
	widths := make([]int, len(views))
	for i, v := range views {
		label, badge := shortLabel(v.ID(), v.Title()), countBadge(v, c)
		spans := []ui.Span{kit.Sp(label, "")}
		if badge != "" {
			spans = append(spans, kit.Sp(" "+badge, badgeStyle(v.ID())))
		}
		items[i] = ui.Tab{ID: v.ID(), Label: ui.Spans(spans...)}
		widths[i] = segWidth(label, badge)
	}
	lo, hi, _ := place(widths, budget(sz.Cols)-segFramePx, indexOf(views, cur.ID()), s.lo)
	s.lo = lo
	return ui.Row{Common: ui.Common{Key: "switch", Role: "adaptive.switch"}, Children: []tern.Element{
		ui.Tabs{Common: ui.Common{Key: "views", OnSelect: func(ev *tern.Select) { s.sheet = false; r.Go(kit.ItemKey(ev.ID, ev.Item)); c.Redraw() }},
			Variant: ui.TabsSegmented, Items: items[lo:hi], Active: cur.ID()},
	}}
}

// pill is this window's ticket as a chip: status glyph, identifier, time in status and the agent dot. A
// click opens This window; on This window it reads as selected, with the keys on it (`) it wears a ring.
func pill(c *app.Ctx, r *app.Registry, p chrome.Pin, cursor bool) tern.Element {
	box := ui.Common{Key: "pill", Role: "adaptive.pill", Basis: ui.BasisContent, Shrink: new(0.0),
		OnClick: func(*tern.Action) { r.Go(chrome.WindowID); c.Redraw() }}
	switch {
	case cursor:
		box.Mark = kit.MarkCursor
	case r.Active == chrome.WindowID:
		box.Mark = kit.MarkSel
	}
	text := func(key, style, s string) tern.Element {
		return ui.Text{Common: ui.Common{Key: key}, Spans: []ui.Span{kit.Sp(s, style)}, Lines: 1}
	}
	var kids []tern.Element
	switch {
	case !p.Pinned:
		box.Title = "This window: nothing pinned. Open it to pin a ticket."
		kids = []tern.Element{p.Glyph(c, ui.SizeSM), text("t", "muted", "Nothing pinned")}
	case p.Err != nil:
		box.Title = "This window: " + p.Ident + " couldn’t load: " + p.Err.Error()
		kids = []tern.Element{ui.Icon{Common: ui.Common{Key: "w", Tone: ui.ToneError}, Name: "warn"}, text("id", "", p.Ident)}
	case !p.Ready():
		box.Title = "This window: " + p.Ident + " (loading)"
		kids = []tern.Element{p.Glyph(c, ui.SizeSM), text("id", "", p.Ident)}
	default:
		box.Title = "This window: " + p.Ident + " " + p.Title + " · " + p.SinceTip
		kids = []tern.Element{p.Glyph(c, ui.SizeSM), text("id", "", p.Ident), text("age", "muted", p.Since)}
		if p.Running {
			box.Title += " · an agent is working on it"
			kids = append(kids, text("run", "accent", "●"))
		}
		if len(p.Blockers) > 0 {
			box.Title += " · blocked by " + strings.Join(p.Blockers, ", ")
			kids = append(kids, ui.Icon{Common: ui.Common{Key: "blk", Tone: ui.ToneError}, Name: "slash-circle"})
		}
	}
	return ui.Row{Common: box, Gap: ui.GapXS, Align: ui.AlignCenter, Children: kids}
}

// legend is the one-line key legend with the data source at its end.
func (s *compact) legend(c *app.Ctx, cur app.View, back bool) tern.Element {
	var h []app.Hint
	switch {
	case s.quick.Open():
		h = s.quick.Hints(c)
	case s.sheet:
		h = sheetHints()
	default:
		h = chrome.WithBack(cur.Hints(c), back)
		if !cur.Capturing() {
			h = append(h, app.Hint{Keys: "[\u00a0]", What: "view"}, app.Hint{Keys: "⇧V", What: "menu"}, app.Hint{Keys: "q", What: "quit"})
		}
	}
	return chrome.Footer("", h, 1, chrome.Source(c, true))
}

// ---- the menu sheet ----

func (s *compact) open(r *app.Registry) {
	s.sheet = true
	s.cursor = max(indexOf(order(r), r.Active), 0)
}

func sheetHints() []app.Hint {
	return []app.Hint{{Keys: "j/k", What: "move"}, {Keys: "enter", What: "open"}, {Keys: "1-9 0", What: "jump"}, {Keys: "esc", What: "close"}}
}

// sheetNode is the menu: Search and New issue, every view with its icon, count and jump key, then this
// window's ticket summary, so choosing where to go never hides what the window is about.
func (s *compact) sheetNode(c *app.Ctx, r *app.Registry, sz app.Size) tern.Element {
	views := order(r)
	items := make([]tern.Element, len(views))
	for i, v := range views {
		it := ui.Item{Common: ui.Common{Key: v.ID()}, Icon: chrome.Icon(v.ID()), Label: ui.Spans(kit.Sp(v.Title(), "")),
			Value: ui.Spans(kit.Sp(countBadge(v, c), badgeStyle(v.ID())))}
		if d := digitLabel(i); d != "" {
			it.Hint = []string{d}
		}
		switch {
		case i == s.cursor: // Tern draws no list highlight without pointer focus: the ring is the keyboard cursor
			it.Mark = kit.MarkCursor
		case v.ID() == r.Active:
			it.Mark = kit.MarkSel
		}
		items[i] = it
	}
	pick := func(listID, item string) {
		if r.Go(kit.ItemKey(listID, item)) { // events carry the item's node id: list id + "." + key
			s.sheet = false
		}
		c.Redraw()
	}
	acts := ui.Row{Common: ui.Common{Key: "acts"}, Gap: ui.GapSM, Children: []tern.Element{
		ui.Button{Common: ui.Common{Key: "search", OnClick: func(*tern.Action) { s.sheet = false; s.quick.Search(c); c.Redraw() }},
			Icon: "search", Text: "Search", Size: ui.SizeSM},
		ui.Button{Common: ui.Common{Key: "new", OnClick: func(*tern.Action) { s.sheet = false; s.quick.New(c); c.Redraw() }},
			Icon: "pen", Text: "New issue", Size: ui.SizeSM},
	}}
	kids := []tern.Element{acts, ui.List{CommonWithoutMax: ui.CommonWithoutMax{Key: "views", Role: "adaptive.menu",
		OnSelect:   func(ev *tern.Select) { pick(ev.ID, ev.Item) },
		OnActivate: func(ev *tern.Activate) { pick(ev.ID, ev.Item) },
	}, Children: items}}
	if w, ok := r.Window(); ok {
		kids = append(kids, ui.Rule{Common: ui.Common{Key: "tw"}}, w.Summary(c, app.Size{Cols: 44, Rows: 10, Density: app.Compact}))
	}
	name := "Multica"
	if ws, st := c.Store.Workspace(); st.Loaded && ws.Name != "" {
		name = ws.Name
	}
	o := ui.Overlay{Common: ui.Common{Key: "menu-sheet"}, Side: ui.SideLeft, Modal: true, Size: ui.SizeSM,
		Head: ui.T(name), Meta: ui.Spans(kit.Muted(fmt.Sprintf("%d views", len(views)))),
		End: ui.Button{Common: ui.Common{Key: "close", OnClick: func(*tern.Action) { s.sheet = false; c.Redraw() }, Title: "Close (esc)", Aria: "Close"},
			Icon: "x", Variant: ui.ButtonQuiet, Size: ui.SizeSM},
		Children: kids}
	if sz.Density == app.Compact {
		o.SizeFrac = 0.86
	}
	return o
}

// ---- keys ----

func (s *compact) Key(c *app.Ctx, r *app.Registry, k tern.Key) bool {
	if s.quick.Open() {
		if k.Ctrl && (k.Name == "c" || k.Name == "d") {
			return false
		}
		return s.quick.Key(c, k)
	}
	views := order(r)
	if !s.sheet && k.Name == "escape" && s.trail.Back(r.Active) {
		if !r.Current().Key(c, k) { // the view had nothing to close: back to Home
			r.Go(chrome.HomeID)
		}
		return true
	}
	st := menu{sheet: s.sheet, cursor: s.cursor}
	target, used := st.key(k, len(views), indexOf(views, r.Active))
	s.sheet, s.cursor = st.sheet, st.cursor
	if target >= 0 {
		r.Go(views[target].ID())
	}
	return used
}

// menu is the renderer's keyboard state: whether the menu sheet is open and where its cursor is.
type menu struct {
	sheet  bool
	cursor int
}

// key applies one key for n views with the active one at index active. It returns the view index to
// activate (-1: none) and whether the key was used. Closed: [ ] step (wrapping), 1-9 and 0 jump, ⇧V
// opens the sheet on the active view; everything else goes to the view. Open, the sheet is modal: it
// uses every key (j/k move, g/G ends, enter opens, digits jump, esc/⇧V close) except ctrl-c/d, which quit.
func (st *menu) key(k tern.Key, n, active int) (int, bool) {
	if !st.sheet {
		if k.Ctrl || k.Alt || k.Meta {
			return -1, false
		}
		prev, next := ring(n, active)
		switch {
		case isSheetKey(k):
			st.sheet, st.cursor = true, active
			return -1, true
		case k.Name == "]":
			return next, true
		case k.Name == "[":
			return prev, true
		}
		if i, ok := digitIndex(k.Name, n); ok && !k.Shift {
			return i, true
		}
		return -1, false
	}
	if k.Ctrl && (k.Name == "c" || k.Name == "d") {
		return -1, false
	}
	switch k.Name {
	case "j", "down":
		st.cursor = sheetMove(st.cursor, n, 1)
	case "k", "up":
		st.cursor = sheetMove(st.cursor, n, -1)
	case "home":
		st.cursor = 0
	case "g":
		if k.Shift {
			st.cursor = n - 1
		} else {
			st.cursor = 0
		}
	case "G", "end":
		st.cursor = n - 1
	case "enter", "l", "right":
		st.sheet = false
		return st.cursor, true
	case "escape", "esc", "q", "h", "left":
		st.sheet = false
	default:
		if isSheetKey(k) {
			st.sheet = false
		} else if i, ok := digitIndex(k.Name, n); ok && !k.Shift {
			st.sheet = false
			return i, true
		}
	}
	return -1, true
}

func isSheetKey(k tern.Key) bool { return k.Name == "V" || (k.Name == "v" && k.Shift) }

// countBadge is a view's navigation badge, except This window's (the pinned identifier, which the pill or
// the pinned bar already shows).
func countBadge(v app.View, c *app.Ctx) string {
	if v.ID() == chrome.WindowID {
		return ""
	}
	return v.Badge(c)
}

// badgeStyle colors a badge by what it counts: unread and running work in brand, counts plain (faint by
// the theme).
func badgeStyle(id string) string {
	switch id {
	case "inbox", "chat", "agents":
		return "accent"
	}
	return "muted"
}
