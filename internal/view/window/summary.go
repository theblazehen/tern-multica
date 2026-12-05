package window

import (
	"fmt"

	"github.com/stencil-hq/tern-sdk/go/tern"
	"github.com/stencil-hq/tern-sdk/go/tern/ui"

	"github.com/theblazehen/tern-multica/internal/app"
	"github.com/theblazehen/tern-multica/internal/kit"
)

// Summary is the compact always-visible version for shells that dock the window panel above or beside
// another view: the same ticket card as the view, condensed (identity line, one-line title, time in
// status / progress / blockers, the latest comment and run on one line each). It shows the pin, never the
// peek: a dock is about this window's ticket.
func (v *View) Summary(c *app.Ctx, sz app.Size) tern.Element {
	pin, ok := c.Store.Pins().Get(c.Window)
	if !ok {
		return v.summaryUnpinned(c, sz)
	}
	ident := pinLabel(pin)
	is, st := c.Store.Issue(ident)
	if is.ID == "" {
		body := kit.Loading(ident)
		if st.Err != nil {
			body = ui.Text{Common: ui.Common{Key: "err"}, Spans: []ui.Span{kit.Sp("Couldn’t load "+ident+": "+st.Err.Error(), "error")}, Wrap: ui.WrapWord}
		}
		return ui.Col{Common: ui.Common{Key: "summary", Role: "mc.win.card", Mark: "dock"}, Gap: ui.GapXS, Children: []tern.Element{
			ui.Row{Common: ui.Common{Key: "h"}, Gap: ui.GapSM, Align: ui.AlignCenter, Children: []tern.Element{
				ui.Icon{Common: ui.Common{Key: "i", Role: "mc.win.pin"}, Name: "pin"}, ui.Text{Common: ui.Common{Key: "id", Role: "mc.win.ident"}, Text: ident, Lines: 1}}},
			body}}
	}
	g := v.glance(c, c.Store.QueryContext(), &is)
	return g.ticket(sz, true)
}

// summaryUnpinned invites a pin and lists the first few issues assigned to you (else in progress).
func (v *View) summaryUnpinned(c *app.Ctx, sz app.Size) tern.Element {
	head := ui.Row{Common: ui.Common{Key: "h"}, Gap: ui.GapSM, Align: ui.AlignCenter, Children: []tern.Element{
		ui.Icon{Common: ui.Common{Key: "i", Role: "mc.win.pin"}, Name: "pin"},
		ui.Text{Common: ui.Common{Key: "t", Role: "mc.win.unpinned"}, Text: "No ticket pinned to this window", Lines: 1},
		ui.Row{Common: ui.Common{Key: "end", Grow: 1}, Gap: ui.GapXS, Align: ui.AlignCenter, Justify: ui.JustifyEnd, Children: []tern.Element{kit.Kbd("p"), caption("how", "pins one")}}}}
	kids := []tern.Element{head}
	all, st := c.Store.Issues()
	if !st.Loaded {
		if st.Err != nil { // a failed load (bad token, unreachable) is not "loading" forever
			kids = append(kids, kit.Failed("your issues", st.Err))
		} else {
			kids = append(kids, kit.Loading("your issues"))
		}
		return ui.Col{Common: ui.Common{Key: "summary", Role: "mc.win.card", Mark: "dock"}, Gap: ui.GapXS, Children: kids}
	}
	q := c.Store.QueryContext()
	l := Overview(all, q)
	list, what := l.Mine, "Assigned to you"
	if len(list) == 0 {
		list, what = l.InProgress, "In progress"
	}
	kids = append(kids, caption("n", fmt.Sprintf("%s · %d", what, len(list))))
	now := c.Store.Now()
	for _, is := range list[:min(len(list), 4)] {
		kids = append(kids, kit.IssueLine(q, is, now, kit.LineOpts{Variant: kit.VariantCompact, ShowStatus: true, Running: q.Running[is.ID]}))
	}
	return ui.Col{Common: ui.Common{Key: "summary", Role: "mc.win.card", Mark: "dock"}, Gap: ui.GapXS, Children: kids}
}
