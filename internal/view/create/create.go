// Package create is the create-issue form other views embed (board column "+", project page, list "c"):
//
//	f := create.Open(c, create.Defaults{Status: "in_review", ProjectID: pid})
//	f.OnCreated = func(is domain.Issue) { ... }        // optional, runs off the input goroutine
//	// in the host view:
//	//   Overlay: if f.Open() { return f.Overlay(c, sz) }  (modal sheet incl. its pickers and dialogs)
//	//   Key:     if f.Open() { return f.Key(c, k) }        (Capturing() is true while open)
//	//   Hints:   if f.Open() { return f.Hints(c) }
//	//   Render:  f.Render(c, sz) draws the same body inline if a view prefers no sheet
//
// The form covers every manual-mode field of the web modal (title, description, status, priority,
// assignee with the run hint and a run confirm, labels incl. creating one, project, parent, stage, dates,
// custom properties), handles 409 active_duplicate_issue (view existing / create anyway), "create more",
// and agent-mode quick-create. The implementation lives in package detail, which shares its editors with
// the issue panel's "new sub-issue".
package create

import (
	"github.com/theblazehen/tern-multica/internal/app"
	"github.com/theblazehen/tern-multica/internal/view/detail"
)

// Defaults pre-fill the form; empty fields take the web defaults (status todo, priority none).
type Defaults = detail.CreateDefaults

// Form is an open create-issue form.
type Form = detail.CreateForm

// Open starts a create-issue form.
func Open(c *app.Ctx, d Defaults) *Form { return detail.OpenCreate(c, d) }
