package board

import (
	"fmt"
	"strings"
	"sync"

	"github.com/stencil-hq/tern-sdk/go/tern"
	"github.com/stencil-hq/tern-sdk/go/tern/ui"

	"github.com/theblazehen/tern-multica/internal/app"
	"github.com/theblazehen/tern-multica/internal/domain"
	"github.com/theblazehen/tern-multica/internal/kit"
)

type dlgKind int

const (
	dlgRun     dlgKind = iota // run-confirm: the drop may start an agent run
	dlgHandoff                // workflow handoff: the step hands the issue to its handler
)

// dialog is a confirmation in front of a drop. The handoff preview is filled by a goroutine.
type dialog struct {
	kind   dlgKind
	p      *pending
	intent string // run-confirm: "assign" | "promote"

	mu      sync.Mutex
	loading bool
	handoff *domain.WorkflowHandoff
	err     string
}

func (d *dialog) hints() []app.Hint {
	if d.kind == dlgRun {
		return []app.Hint{{Keys: "enter", What: "move and start"}, {Keys: "d", What: "move, don't start"}, {Keys: "esc", What: "cancel"}}
	}
	return []app.Hint{{Keys: "enter", What: "move"}, {Keys: "esc", What: "cancel"}}
}

func (v *View) dlgKey(c *app.Ctx, k tern.Key) {
	d := v.dlg
	switch {
	case k.Name == "escape" || k.Name == "q":
		v.dlg = nil
	case k.Name == "enter":
		d.mu.Lock()
		busy := d.loading
		d.mu.Unlock()
		if busy {
			return
		}
		v.dlg = nil
		v.exec(c, d.p, false)
	case k.Name == "d" && d.kind == dlgRun:
		v.dlg = nil
		v.exec(c, d.p, true)
	}
}

// actorName resolves an actor for the dialog text.
func actorName(c *app.Ctx, typ, id string) string {
	if n := c.Store.QueryContext().ActorName(typ, id); n != "" {
		return n
	}
	if id == "" {
		return "the step's handler"
	}
	return typ + " " + id[:min(8, len(id))]
}

func (v *View) dialogOverlay(c *app.Ctx) tern.Element {
	d := v.dlg
	d.mu.Lock()
	defer d.mu.Unlock()
	is := d.p.is
	who := is.Identifier + " " + kit.Trunc(is.Title, 60)
	var head string
	var body []tern.Element
	var foot []tern.Element
	btn := func(key, text string, variant ui.ButtonVariant, keys []string, fn func()) tern.Element {
		return ui.Button{Common: ui.Common{Key: key, OnClick: func(*tern.Action) { fn(); c.Redraw() }}, Text: text, Variant: variant, Keys: keys}
	}
	cancel := btn("cancel", "Cancel", ui.ButtonQuiet, []string{"esc"}, func() { v.dlg = nil })
	p := d.p
	switch d.kind {
	case dlgRun:
		typ, id := is.Assignee()
		if p.t.AssigneeSet {
			typ, id = p.t.AssigneeType, p.t.AssigneeID
		}
		agent := actorName(c, typ, id)
		if d.intent == "assign" {
			head = "Assign " + agent + " and start a run?"
			body = append(body, ui.Text{Common: ui.Common{Key: "why"}, Wrap: ui.WrapWord, Spans: []ui.Span{kit.Sp(who, ""), kit.Muted(" moves to " + p.colTitle + ". Assigning an agent outside Backlog starts its run.")}})
		} else {
			head = "Start " + agent + "’s run?"
			body = append(body, ui.Text{Common: ui.Common{Key: "why"}, Wrap: ui.WrapWord, Spans: []ui.Span{kit.Sp(who, ""), kit.Muted(" leaves Backlog for " + p.colTitle + ". The move starts a run for its agent.")}})
		}
		body = append(body, ui.Text{Common: ui.Common{Key: "how"}, Wrap: ui.WrapWord, Spans: []ui.Span{kit.Muted("“Don’t start” applies the same change with suppress_run (the move endpoint has no such flag).")}})
		foot = []tern.Element{cancel,
			btn("nostart", "Move, don’t start", ui.ButtonDefault, []string{"d"}, func() { v.dlg = nil; v.exec(c, p, true) }),
			btn("start", "Move and start", ui.ButtonPrimary, []string{"enter"}, func() { v.dlg = nil; v.exec(c, p, false) })}
	case dlgHandoff:
		head = "Hand off " + is.Identifier + "?"
		switch {
		case d.loading:
			body = append(body, kit.Loading("handoff preview"))
		case d.err != "":
			body = append(body, ui.Text{Common: ui.Common{Key: "err"}, Wrap: ui.WrapWord, Spans: []ui.Span{kit.Muted("Entering " + p.colTitle + " hands the issue to the step’s handler. " + d.err)}})
		default:
			h := d.handoff
			to := actorName(c, h.HandlerType, h.HandlerID)
			wf := h.WorkflowName
			if wf == "" {
				wf = "workflow"
			}
			body = append(body, ui.Text{Common: ui.Common{Key: "what"}, Wrap: ui.WrapWord, Spans: []ui.Span{
				kit.Sp(who, ""), kit.Muted(fmt.Sprintf(" enters %s: the %s step hands it to ", p.colTitle, wf)), kit.Sp(to, ""), kit.Muted(", which may start a run.")}})
			if n := len(h.PreviousRuns); n > 0 {
				body = append(body, ui.Text{Common: ui.Common{Key: "prev"}, Spans: []ui.Span{kit.Muted(fmt.Sprintf("%d earlier run(s) by the previous assignee stay as they are.", n))}})
			}
			if b := strings.TrimSpace(h.Brief); b != "" {
				body = append(body, ui.Text{Common: ui.Common{Key: "brief"}, Wrap: ui.WrapWord, Lines: 4, Spans: []ui.Span{kit.Muted(b)}})
			}
		}
		foot = []tern.Element{cancel, btn("move", "Move", ui.ButtonPrimary, []string{"enter"}, func() {
			d.mu.Lock()
			busy := d.loading
			d.mu.Unlock()
			if !busy {
				v.dlg = nil
				v.exec(c, p, false)
			}
		})}
	}
	return ui.Overlay{Common: ui.Common{Key: "confirm"}, Modal: true, Size: ui.SizeMD, Head: ui.T(head),
		Children: body, Foot: ui.Row{Common: ui.Common{Key: "foot"}, Gap: ui.GapSM, Justify: ui.JustifyEnd, Children: foot}}
}
