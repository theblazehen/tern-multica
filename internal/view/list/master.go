package list

import (
	"github.com/theblazehen/tern-multica/internal/app"
)

// Master mode: a shell that shows the selected issue in its own reading pane (the email-client
// three-pane layout) renders the list with app.Size.Master set. The list then draws only itself:
// no embedded detail below or beside it, no drill-in; the shell follows Selected (the cursor) and
// may take Enter / double-click through SetOnOpen.

// Layout implements app.Paned: Issues and My issues are lists whose selection a shell can read.
func (v *View) Layout() app.PaneLayout { return app.PaneListDetail }

// SetOnOpen sets the callback Enter / double-click on an issue row calls in master mode (a shell
// focuses its reading pane, for example). Shells assert interface{ SetOnOpen(func(string)) }.
func (v *View) SetOnOpen(fn func(ident string)) { v.OnOpen = fn }

// Cursor is the identifier of the issue under the list (or search) cursor, "" on a group header,
// a "load more" row or an empty list. Unlike Selected it ignores the embedded panel's own
// navigation (a sub-issue opened inside it).
func (v *View) Cursor(*app.Ctx) string { return v.cursorIdent() }

// openCursor is Enter / double-click on an issue in master mode: the shell's callback, if any.
func (v *View) openCursor(ident string) {
	if v.OnOpen != nil && ident != "" {
		v.OnOpen(ident)
	}
}

// openSearchHit is what Enter on a search result does: the shell's callback in master mode, the
// embedded detail otherwise.
func (v *View) openSearchHit(c *app.Ctx) func(ident string) {
	return func(ident string) {
		if v.master {
			v.openCursor(ident)
			return
		}
		v.openIssue(c, ident, true)
	}
}

// narrowMaster is a master list in a narrow middle pane (~40-70 cols): two-line email-style rows,
// the scope tabs on their own row and icon-only header controls.
func narrowMaster(sz app.Size) bool { return sz.Master && sz.Density == app.Compact }
