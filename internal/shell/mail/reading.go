package mail

import (
	"time"

	"github.com/stencil-hq/tern-sdk/go/tern"
	"github.com/stencil-hq/tern-sdk/go/tern/ui"

	"github.com/theblazehen/tern-multica/internal/app"
	"github.com/theblazehen/tern-multica/internal/kit"
	"github.com/theblazehen/tern-multica/internal/shell/chrome"
)

// debounce is how long the selection must rest before the reading pane loads it: j held down through a
// list should not open (and fetch) every issue it passes.
const debounce = 150 * time.Millisecond

// reader decides what the reading pane shows. It follows the middle view's selection after it rests for
// debounce; with no selection, or after a click on the ticket card (until the selection moves again), it
// shows the pinned ticket.
type reader struct {
	target string    // the selection seen last
	since  time.Time // when target last changed
	pin    bool      // the ticket card asked for the pin
	shown  string    // the selection the pane shows (debounced)
}

// observe records the selection seen at now. It reports whether a later frame is needed to settle it.
func (r *reader) observe(sel string, now time.Time) (wait bool) {
	if sel != r.target {
		r.target, r.since, r.pin = sel, now, false // the selection moved: follow it again
	}
	switch {
	case sel == "":
		r.shown = ""
	case r.shown == "": // the first selection opens at once
		r.shown = sel
	case sel != r.shown && now.Sub(r.since) >= debounce:
		r.shown = sel
	}
	return r.shown != r.target
}

// force shows ident right away (enter or a double click opened it).
func (r *reader) force(ident string, now time.Time) {
	r.target, r.since, r.shown, r.pin = ident, now, ident, false
}

// showPin makes the pane show the pinned ticket until the selection moves.
func (r *reader) showPin() { r.pin = true }

// want is the issue to show and whether it is the pin: the pinned identifier when asked to or when
// nothing is selected, else the settled selection.
func (r *reader) want(pinned string) (ident string, isPin bool) {
	if r.pin || r.shown == "" {
		return pinned, pinned != ""
	}
	return r.shown, false
}

// reading is the reading pane: the page header (where the issue lives and what it is, prev/next through
// the list, close), then the shared issue panel. With nothing selected it is the pinned ticket;
// unpinned, the window's own summary of your work in progress.
func (s *Shell) reading(c *app.Ctx, r *app.Registry, cur app.View, sz app.Size, ident string, isPin bool, p chrome.Pin) tern.Element {
	out := []tern.Element{s.readHead(c, cur, ident, isPin, p)}
	switch {
	case ident == "":
		out = append(out, kit.Empty("Nothing selected", "Select an issue in the list to read it here. Pin a ticket to this window and it shows here when nothing is selected."))
		if w, ok := r.Window(); ok {
			out = append(out, ui.Rule{Common: ui.Common{Key: "wr"}}, w.Summary(c, sz))
		}
	case s.panel == nil:
		out = append(out, kit.Empty("No issue detail", "The issue detail component is not part of this build."))
	default:
		out = append(out, s.panel.Render(c, sz))
	}
	return ui.Col{Common: ui.Common{Key: "reading", Role: chrome.RoleView}, Gap: ui.GapMD, Children: out}
}

// readHead is the reading pane's page header, as the web's issue page shows it: "📁 Project › NW-17 Title"
// (the pinned ticket reads "📌 This window › NW-42 Title"), then the controls: back to the pinned ticket,
// previous/next issue in the list, close.
func (s *Shell) readHead(c *app.Ctx, cur app.View, ident string, isPin bool, p chrome.Pin) tern.Element {
	q := c.Store.QueryContext()
	var crumbs []tern.Element
	crumb := func(key, text string, icon ui.IconName, onClick func(*tern.Action), tip string) {
		crumbs = append(crumbs, ui.Row{Common: ui.Common{Key: key, Role: "mail.crumb", Basis: ui.BasisContent, OnClick: onClick, Title: tip},
			Gap: ui.GapXS, Align: ui.AlignCenter, Children: []tern.Element{
				ui.Icon{Common: ui.Common{Key: "i"}, Name: icon},
				ui.Text{Common: ui.Common{Key: "t"}, Spans: []ui.Span{kit.Sp(text, "")}, Lines: 1, Truncate: ui.TruncateEnd},
			}})
		crumbs = append(crumbs, ui.Text{Common: ui.Common{Key: key + "-sep", Role: "mail.crumb.sep", Basis: ui.BasisContent}, Spans: []ui.Span{kit.Sp("›", "")}, Lines: 1})
	}
	title := []ui.Span{kit.Muted("Nothing selected")}
	if ident != "" {
		title = []ui.Span{kit.Sp(ident, "")}
		is, _ := c.Store.Issue(ident)
		if is.ID != "" {
			title = []ui.Span{kit.Sp(is.Identifier+" ", "muted"), kit.Sp(is.Title, "")}
		}
		switch {
		case isPin:
			crumb("where", "This window", "pin", nil, "This window’s pinned ticket")
		case is.Project() != "":
			if pr, ok := q.Projects[is.Project()]; ok {
				pid := pr.ID
				crumb("where", pr.Title, "folder", func(*tern.Action) { c.Navigate("projects", pid) }, "Open the project")
			}
		}
	}
	head := append(crumbs, ui.Text{Common: ui.Common{Key: "t", Role: kit.RoleHead + ".title", Grow: 1, Basis: ui.BasisFrac(0), Min: &ui.Bounds{W: ui.Ch(0)}},
		Spans: title, Lines: 1, Truncate: ui.TruncateEnd})

	var end []tern.Element
	if s.rd.target != "" && s.rd.target != s.rd.shown {
		end = append(end, ui.Spinner{Common: ui.Common{Key: "wait", Title: "Following the selection"}})
	}
	btn := func(key string, icon ui.IconName, tip string, on func()) tern.Element {
		return ui.Button{Common: ui.Common{Key: key, Title: tip, Aria: tip, OnClick: func(*tern.Action) { on(); c.Redraw() }},
			Icon: icon, Variant: ui.ButtonQuiet, Size: ui.SizeSM}
	}
	if p.Pinned && !isPin {
		end = append(end, ui.Button{Common: ui.Common{Key: "pin", Title: "Show this window’s pinned ticket here",
			OnClick: func(*tern.Action) { s.rd.showPin(); c.Redraw() }}, Icon: "pin", Text: p.Ident, Variant: ui.ButtonQuiet, Size: ui.SizeSM})
	}
	if cur != nil && Selected(c, cur) != "" {
		step := func(key string) func() {
			return func() {
				cur.Key(c, tern.Key{Name: key, Text: key})
				if sel := Selected(c, cur); sel != "" {
					s.rd.force(sel, time.Now())
				}
			}
		}
		end = append(end, btn("prev", "chev-up", "Previous issue in the list (k)", step("k")), btn("next", "chev", "Next issue in the list (j)", step("j")))
	}
	if ident != "" && !isPin {
		end = append(end, btn("close", "x", "Close: back to this window’s ticket", func() { s.rd.showPin(); s.focus = paneMiddle }))
	}
	return ui.Row{Common: ui.Common{Key: "head", Role: kit.RoleHead}, Gap: ui.GapSM, Align: ui.AlignCenter, Children: []tern.Element{
		// Min width 0: without it the crumbs row keeps its content width and a long title runs under the
		// buttons, cut mid-word, instead of ending in an ellipsis.
		ui.Row{Common: ui.Common{Key: "crumbs", Grow: 1, Basis: ui.BasisFrac(0), Min: &ui.Bounds{W: ui.Ch(0)}}, Gap: ui.GapXS, Align: ui.AlignCenter, Children: head},
		ui.Row{Common: ui.Common{Key: "end", Basis: ui.BasisContent, Shrink: new(0.0)}, Gap: ui.GapXS, Align: ui.AlignCenter, Children: end},
	}}
}
