package chrome

import (
	"github.com/stencil-hq/tern-sdk/go/tern"
	"github.com/stencil-hq/tern-sdk/go/tern/ui"

	"github.com/theblazehen/tern-multica/internal/app"
	"github.com/theblazehen/tern-multica/internal/view/create"
	"github.com/theblazehen/tern-multica/internal/view/search"
)

// Quick is the web sidebar's two global actions, Search and New issue, as a shell embeds them: buttons
// open a modal sheet (the shared search overlay, the shared create-issue form) that owns every key while
// it is open. Creating an issue asks before anything that could start an agent run (the form's own run
// confirm). The zero value is ready to use.
type Quick struct {
	search *search.Overlay
	form   *create.Form
}

// Search opens the search sheet.
func (q *Quick) Search(c *app.Ctx) {
	if q.search == nil {
		q.search = search.New()
	}
	q.search.Open(c)
}

// New opens the create-issue form with the web's defaults.
func (q *Quick) New(c *app.Ctx) { q.form = create.Open(c, create.Defaults{}) }

// Open reports whether a sheet is showing (and so takes every key).
func (q *Quick) Open() bool { return q.form.Open() || q.search.Capturing() }

// Key gives the open sheet a key; false when none is open.
func (q *Quick) Key(c *app.Ctx, k tern.Key) bool {
	switch {
	case q.form.Open():
		return q.form.Key(c, k)
	case q.search.Capturing():
		return q.search.Key(c, k)
	}
	return false
}

// Overlay is the open sheet (nil when none).
func (q *Quick) Overlay(c *app.Ctx, sz app.Size) tern.Element {
	switch {
	case q.form.Open():
		return q.form.Overlay(c, sz)
	case q.search.Capturing():
		return q.search.Overlay(c, sz)
	}
	return nil
}

// Hints are the open sheet's keys (nil when none).
func (q *Quick) Hints(c *app.Ctx) []app.Hint {
	switch {
	case q.form.Open():
		return q.form.Hints(c)
	case q.search.Capturing():
		return q.search.Hints(c)
	}
	return nil
}

// Buttons are the two actions as quiet buttons; labels adds the words (else icons with tooltips).
func (q *Quick) Buttons(c *app.Ctx, labels bool) []tern.Element {
	newBtn := ui.Button{Common: ui.Common{Key: "new", Role: "shell.new", Title: "New issue", Aria: "New issue",
		OnClick: func(*tern.Action) { q.New(c); c.Redraw() }}, Icon: "pen", Variant: ui.ButtonQuiet, Size: ui.SizeSM}
	findBtn := ui.Button{Common: ui.Common{Key: "search", Role: "shell.search", Title: "Search issues and projects", Aria: "Search",
		OnClick: func(*tern.Action) { q.Search(c); c.Redraw() }}, Icon: "search", Variant: ui.ButtonQuiet, Size: ui.SizeSM}
	if labels {
		newBtn.Text, findBtn.Text = "New issue", "Search"
	}
	return []tern.Element{findBtn, newBtn}
}
