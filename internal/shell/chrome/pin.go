package chrome

import (
	"github.com/stencil-hq/tern-sdk/go/tern"
	"github.com/stencil-hq/tern-sdk/go/tern/ui"

	"github.com/theblazehen/tern-multica/internal/app"
	"github.com/theblazehen/tern-multica/internal/domain"
	"github.com/theblazehen/tern-multica/internal/kit"
	"github.com/theblazehen/tern-multica/internal/view/window"
)

// WindowID is the view about this window's pinned ticket.
const WindowID = "window"

// Pin is what a shell shows about the ticket pinned to this window, wherever it lives (the mail rail's
// card, the companion's pinned bar, the compact header's pill).
type Pin struct {
	Pinned   bool
	Ident    string
	Loading  bool
	Err      error
	ID       string // issue uuid ("" until loaded)
	Title    string
	Status   string
	Cat      domain.StatusCategory
	Tone     ui.Tone
	Since    string // time in status, "~" prefixed when only updated_at is known
	SinceTip string // since when, from which status (or why it is approximate)
	Running  bool   // an agent run is live on it (read-only fact)
	Blockers []string
	Assignee string // "" unassigned
	Done     int    // checklist items done of Total (Total 0: no checklist)
	Total    int

	issue domain.Issue
}

// Pinned reads the window's pin from the store (lazy loads; never blocks).
func Pinned(c *app.Ctx) Pin {
	wp, ok := c.Store.Pins().Get(c.Window)
	if !ok {
		return Pin{}
	}
	p := Pin{Pinned: true, Ident: wp.Identifier}
	if p.Ident == "" {
		p.Ident = wp.IssueID
	}
	is, st := c.Store.Issue(p.Ident)
	if is.ID == "" {
		p.Loading, p.Err = st.Err == nil, st.Err
		return p
	}
	q := c.Store.QueryContext()
	p.ID, p.Ident, p.Title, p.issue = is.ID, is.Identifier, is.Title, is
	p.Cat = is.Category()
	p.Status, p.Tone = kit.StatusName(q, &is), kit.StatusTone(p.Cat)
	tl, tst := c.Store.Timeline(is.ID)
	age := window.TimeInStatus(&is, tl, tst.Loaded)
	p.Since = kit.Span(c.Store.Now().Sub(age.Since))
	p.SinceTip = "In " + p.Status + " since " + age.Since.Local().Format("Jan 2 15:04")
	if age.From != "" {
		p.SinceTip += " (from " + q.StatusName(age.From) + ")"
	}
	if !age.Exact {
		p.Since = "~" + p.Since
		p.SinceTip = "Approximate: last update " + age.Since.Local().Format("Jan 2 15:04") + " (no status change in the timeline yet)"
	}
	p.Running = q.Active[is.ID]
	for _, b := range is.BlockedBy {
		if !b.Closed {
			p.Blockers = append(p.Blockers, b.Identifier)
		}
	}
	if typ, _ := is.Assignee(); typ != "" {
		p.Assignee = kit.AssigneeName(q, &is)
	}
	p.Done, p.Total = window.Progress(window.Checklist(is.Desc()))
	return p
}

// Ready reports whether the pinned issue is loaded (its status, title and age are known).
func (p Pin) Ready() bool { return p.Pinned && p.ID != "" }

// Glyph is the pin's lead glyph: the status icon once loaded (its status as the tooltip, the brand halo
// while an agent works), a spinner while loading, the pin icon otherwise.
func (p Pin) Glyph(c *app.Ctx, size ui.Size) tern.Element {
	switch {
	case p.Ready():
		return kit.IssueStatusIcon(c.Store.QueryContext(), &p.issue, size, p.Running)
	case p.Loading:
		return ui.Spinner{Common: ui.Common{Key: "spin"}}
	}
	return ui.Icon{Common: ui.Common{Key: "pin"}, Name: "pin"}
}
