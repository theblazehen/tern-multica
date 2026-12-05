package adaptive

import (
	"fmt"

	"github.com/stencil-hq/tern-sdk/go/tern"
	"github.com/stencil-hq/tern-sdk/go/tern/ui"

	"github.com/theblazehen/tern-multica/internal/app"
	"github.com/theblazehen/tern-multica/internal/kit"
	"github.com/theblazehen/tern-multica/internal/shell/chrome"
)

// normal is the Normal renderer (a ~865 px window, or a strip under the agent): the web's nav as pill
// tabs with icons and counts (Home first; what does not fit goes under "More", the current view always
// inline) with Search and New issue at the end, this window's ticket as a pinned bar under them, the
// active view in a page card that fills the rest and scrolls, and the key legend at the foot with `?`
// expanding it.
type normal struct {
	quick  *chrome.Quick
	keys   bool // the expanded key legend is showing
	focus  stripFocus
	lastID string // the view rendered last time, to reset the bar focus on a switch
	// navGen keys the nav: Tern opens and closes the More menu locally (pointer only; keys still reach
	// us) and keeps it open across a view change; a new key remounts the nav closed (esc, a view change).
	navGen int
	trail  chrome.HomeTrail // esc back to Home after a hop from it
}

// stripFocus is where the renderer's own keyboard focus sits: nowhere (keys go to the view) or on the
// pinned bar.
type stripFocus int

const (
	focusView stripFocus = iota
	focusTicket
)

// moreID is the nav item holding the views that do not fit.
const moreID = "more"

// chromeRows is how many terminal rows the nav, pinned bar and legend take (Size.Rows estimate).
func (s *normal) chromeRows(d app.Density, short bool) int {
	n := 8
	if short {
		n = 5
	}
	if s.keys {
		n += 4
		if d == app.Compact {
			n += 4
		}
	}
	return n
}

// shortRows is the strip height (terminal rows) under which the companion folds its chrome to one row:
// the pinned bar becomes a pill at the nav's end and the legend keeps to one line, so a ~250-400 px strip
// under the agent still shows its view.
const shortRows = 26

func (s *normal) Render(c *app.Ctx, r *app.Registry, sz app.Size) tern.View {
	cur := r.Current()
	s.trail.Track(r.Active)
	if cur.ID() != s.lastID {
		s.lastID, s.focus = cur.ID(), focusView
		s.navGen++ // the More menu (pointer-only in Tern) closes when the view changes by any means
	}
	short := sz.Rows < shortRows
	vsz := sz
	vsz.Rows = max(sz.Rows-s.chromeRows(sz.Density, short), 6)
	vsz.Cols = max(sz.Cols-paneCells, 20)
	vsz.Density = app.DensityFor(vsz.Cols)

	// The view lives in a growing split of one pane, the page card: it fills what the chrome leaves and
	// scrolls its view, so long views scroll under the chrome instead of taking it away.
	body := ui.Split{Common: ui.Common{Key: "body", Role: chrome.RoleBody, Grow: 1}, Dir: ui.SplitCol,
		Children: []tern.Element{chrome.ViewCol(c, cur, vsz)}}
	top := ui.Col{Common: ui.Common{Key: "chrome"}, Gap: ui.GapSM, Children: []tern.Element{s.nav(c, r, sz, short)}}
	if !short {
		top.Children = append(top.Children, s.ticket(c, r, sz))
	}

	var layer []tern.Element
	if q := s.quick.Overlay(c, vsz); q != nil {
		layer = append(layer, q)
	} else if o := cur.Overlay(c, vsz); o != nil {
		layer = append(layer, o)
	}
	layer = append(layer, kit.Toasts(c)...)
	return tern.View{Main: ui.Nodes(top, body), Dock: ui.Nodes(s.legend(c, r, sz)), Layer: ui.Nodes(layer...)}
}

func (s *normal) Key(c *app.Ctx, r *app.Registry, k tern.Key) bool {
	if s.quick.Open() {
		if k.Ctrl && (k.Name == "c" || k.Name == "d") {
			return false
		}
		return s.quick.Key(c, k)
	}
	if s.focus == focusTicket {
		s.focus = focusView
		switch {
		case k.Name == "enter":
			r.Go(chrome.WindowID)
			return true
		case k.Name == "escape", k.Name == "`":
			return true
		}
		// Anything else drops the bar focus and carries on as usual.
	}
	if k.Ctrl || k.Meta || k.Alt {
		return false
	}
	switch {
	case k.Name == "tab" && !k.Shift, k.Name == "]":
		step(r, 1)
	case k.Name == "tab" && k.Shift, k.Name == "backtab", k.Name == "[":
		step(r, -1)
	case k.Name == "`":
		s.focus = focusTicket
	case k.Name == "?":
		// The legend expands, and the key still reaches the view: views with their own "more keys" (the
		// issue list) expand in step, so one press shows everything.
		s.keys = !s.keys
		return false
	case k.Name == "escape":
		s.navGen++ // close the More menu if open; the view still gets esc
		if s.trail.Back(r.Active) {
			if !r.Current().Key(c, k) { // the view had nothing to close: back to Home
				r.Go(chrome.HomeID)
			}
			return true
		}
		return false
	default:
		vs := order(r)
		i, ok := digitIndex(k.Name, len(vs))
		if !ok || k.Shift {
			return false
		}
		r.Go(vs[i].ID())
	}
	return true
}

// ---- nav ----

// nav is the pill tabs (web nav: icon, label, count; the current one filled) with Search and New issue
// at the end. Full titles; the views that do not fit sit under "More" (the current view is always
// inline). In a short strip this window's ticket rides at the end as the compact header's pill.
func (s *normal) nav(c *app.Ctx, r *app.Registry, sz app.Size, short bool) tern.Element {
	views := order(r)
	cur := r.Current().ID()
	items := make([]ui.NavItem, len(views))
	widths := make([]int, len(views))
	for i, v := range views {
		count := countBadge(v, c)
		items[i] = ui.NavItem{ID: v.ID(), Label: v.Title(), Icon: chrome.Icon(v.ID()), Count: count}
		widths[i] = pillWidth(v.Title(), count)
	}
	end := s.quick.Buttons(c, false)
	room := budget(sz.Cols) - actsPx
	if short {
		end = append([]tern.Element{pill(c, r, chrome.Pinned(c), s.focus == focusTicket)}, end...)
		room -= pillPx
	}
	shown, over := fitNav(widths, room, morePx, indexOf(views, cur))
	nav := make([]ui.NavItem, 0, len(shown)+1)
	for _, i := range shown {
		nav = append(nav, items[i])
	}
	if len(over) > 0 {
		more := ui.NavItem{ID: moreID, Label: "More", Icon: "more"}
		for _, i := range over {
			sub := ui.NavSubItem{ID: items[i].ID, Label: items[i].Label, Icon: items[i].Icon}
			if items[i].Count != "" {
				sub.Detail = items[i].Count
			}
			more.Items = append(more.Items, sub)
		}
		nav = append(nav, more)
	}
	pills := ui.Nav{Common: ui.Common{Key: fmt.Sprintf("nav%d", s.navGen), Role: "adaptive.nav", Grow: 1, Basis: ui.BasisFrac(0),
		OnSelect: func(ev *tern.Select) {
			if id := kit.ItemKey(ev.ID, ev.Item); id != moreID {
				r.Go(id) // the view change remounts the nav, closing More (see Render)
				c.Redraw()
			}
		}}, Variant: ui.NavPills, Items: nav, Active: cur}
	return ui.Row{Common: ui.Common{Key: "navrow", Role: "adaptive.navrow"}, Gap: ui.GapSM, Align: ui.AlignCenter, Children: append([]tern.Element{pills}, end...)}
}

// actsPx is what Search and New issue take at the nav row's end (two 28 px icon buttons and gaps);
// pillPx the ticket pill (glyph, identifier, age, agent dot).
const (
	actsPx = 72
	pillPx = 150
)

// ---- legend ----

// legend is the dock: the view's keys then the renderer's, one line at Compact (two at most otherwise)
// with the data source and `?` at the end; expanded (`?`), every view key plus the number row and the
// shell's keys.
func (s *normal) legend(c *app.Ctx, r *app.Registry, sz app.Size) tern.Element {
	cur := r.Current()
	if s.quick.Open() {
		return chrome.Footer("", s.quick.Hints(c), 1)
	}
	var hints []app.Hint
	for _, h := range cur.Hints(c) {
		if h.Keys != "?" { // the shell owns `?` (it still reaches the view, see Key)
			hints = append(hints, h)
		}
	}
	more := ui.Text{Common: ui.Common{Key: "more", Role: "adaptive.keys", Basis: ui.BasisContent, Title: "Show every key",
		OnClick: func(*tern.Action) {
			s.keys = !s.keys
			if !cur.Capturing() { // the same as pressing ?, so a view's own "more keys" follows
				cur.Key(c, tern.Key{Name: "?", Text: "?"})
			}
			c.Redraw()
		}}, Spans: []ui.Span{kit.Sp("?", "key"), kit.Muted(" all keys")}, Lines: 1}
	if s.keys {
		more.Spans[1] = kit.Muted(" fewer keys")
		more.Title = "Fold the legend"
	}
	if s.focus == focusTicket {
		hints = []app.Hint{{Keys: "enter", What: "open This window"}, {Keys: "esc", What: "back to " + cur.Title()}}
	}
	// While the view captures keys (a prompt, a picker) the shell's keys are off: the legend says only
	// what works.
	if !s.keys || cur.Capturing() {
		var end []tern.Element
		if !cur.Capturing() {
			hints = append(chrome.WithBack(hints, s.trail.Back(r.Active)), app.Hint{Keys: "tab", What: "next view"}, app.Hint{Keys: "`", What: "ticket"})
			end = append(end, chrome.Source(c, sz.Density == app.Compact), more)
		}
		lines := 2
		if sz.Density == app.Compact || sz.Rows < shortRows {
			lines = 1
		}
		return chrome.Footer("", hints, lines, end...)
	}
	views := order(r)
	nums := make([]app.Hint, 0, len(views))
	for i, v := range views {
		if k := digitLabel(i); k != "" {
			nums = append(nums, app.Hint{Keys: k, What: shortLabel(v.ID(), v.Title())})
		}
	}
	shellKeys := []app.Hint{{Keys: "tab ⇧tab", What: "next / previous view"}, {Keys: "[\u00a0]", What: "same"},
		{Keys: "`", What: "pinned ticket, enter opens This window"}, {Keys: "q", What: "quit"}}
	section := func(key, title string, h []app.Hint) ui.Text {
		t := kit.Legend(h).(ui.Text)
		t.Key = key
		t.Spans = append([]ui.Span{kit.Sp(title+"  ", "strong")}, t.Spans...)
		return t
	}
	keys := section("keys", "Shell", shellKeys)
	keys.Grow, keys.Basis = 1, ui.BasisFrac(0)
	return ui.Col{Common: ui.Common{Key: "legend"}, Gap: ui.GapXS, Children: []tern.Element{
		section("view", cur.Title(), hints),
		section("nums", "Views", nums),
		ui.Row{Common: ui.Common{Key: "shell"}, Gap: ui.GapMD, Align: ui.AlignStart, Children: []tern.Element{keys, more}},
	}}
}

// ---- pinned bar ----

// ticket is the always-visible pinned bar for this window's ticket: status glyph, identifier, title,
// the agent at work, status, time in status and checklist progress. A click, or ` then enter, opens This
// window; on This window itself it reads as selected and does nothing.
func (s *normal) ticket(c *app.Ctx, r *app.Registry, sz app.Size) tern.Element {
	here := r.Active == chrome.WindowID
	box := ui.Common{Key: "ticket", Role: "adaptive.pinbar"}
	if !here {
		box.Title = "Open This window"
		box.OnClick = func(*tern.Action) { r.Go(chrome.WindowID); c.Redraw() }
	}
	switch {
	case s.focus == focusTicket:
		box.Mark = kit.MarkCursor
	case here:
		box.Mark = kit.MarkSel
	}
	fixed := func(key string, spans ...ui.Span) tern.Element {
		return ui.Text{Common: ui.Common{Key: key, Basis: ui.BasisContent}, Spans: spans, Lines: 1}
	}
	grow := func(key, tip string, spans ...ui.Span) tern.Element {
		return ui.Text{Common: ui.Common{Key: key, Grow: 1, Basis: ui.BasisFrac(0), Title: tip}, Spans: spans, Lines: 1, Truncate: ui.TruncateEnd}
	}
	pinIcon := ui.Icon{Common: ui.Common{Key: "pin", Role: "adaptive.pinbar.icon", Title: "This window’s pinned ticket"}, Name: "pin"}
	p := chrome.Pinned(c)
	var kids []tern.Element
	switch {
	case !p.Pinned:
		hint := "open This window to pin one"
		if here {
			hint = "pin one below"
		}
		kids = []tern.Element{pinIcon, grow("t", "", kit.Sp("This window", "strong"), kit.Muted("  nothing pinned · "+hint))}
	case p.Err != nil:
		kids = []tern.Element{pinIcon, fixed("id", kit.Sp(p.Ident, "")), grow("t", p.Err.Error(), kit.Sp("couldn’t load: "+kit.Explain(p.Err).Title, "error"))}
	case !p.Ready():
		kids = []tern.Element{pinIcon, p.Glyph(c, ui.SizeSM), fixed("id", kit.Sp(p.Ident, "")), grow("t", "", kit.Muted("loading…"))}
	default:
		kids = []tern.Element{pinIcon, p.Glyph(c, ui.SizeSM), fixed("id", kit.Sp(p.Ident, "muted")), grow("t", p.Title, kit.Sp(p.Title, ""))}
		if p.Running {
			word := " Working"
			if sz.Density == app.Compact {
				word = ""
			}
			kids = append(kids, ui.Text{Common: ui.Common{Key: "run", Basis: ui.BasisContent, Title: "An agent is working on it"},
				Spans: []ui.Span{kit.Sp("●"+word, "accent")}, Lines: 1})
		}
		if len(p.Blockers) > 0 {
			kids = append(kids, ui.Text{Common: ui.Common{Key: "blk", Basis: ui.BasisContent, Title: "Blocked by " + fmt.Sprint(p.Blockers)},
				Spans: []ui.Span{kit.Sp(fmt.Sprintf("blocked (%d)", len(p.Blockers)), "error")}, Lines: 1})
		}
		kids = append(kids, ui.Text{Common: ui.Common{Key: "age", Basis: ui.BasisContent, Title: p.SinceTip},
			Spans: []ui.Span{kit.Sp(p.Status, kit.ToneStyle(p.Tone)), kit.Muted(" · " + p.Since)}, Lines: 1})
		if p.Total > 0 {
			style := ""
			if p.Done == p.Total {
				style = "success"
			}
			kids = append(kids, ui.Text{Common: ui.Common{Key: "check", Basis: ui.BasisContent, Title: "Checklist items done"},
				Spans: []ui.Span{kit.Muted("☑ "), kit.Sp(fmt.Sprintf("%d/%d", p.Done, p.Total), style)}, Lines: 1})
		}
	}
	if s.focus == focusTicket { // the bar has the keyboard: say what enter does, right where the eye is
		kids = append(kids, fixed("go", kit.Sp("enter", "key"), kit.Muted(" open  "), kit.Sp("esc", "key")))
	}
	return ui.Row{Common: box, Gap: ui.GapSM, Align: ui.AlignCenter, Children: kids}
}
