package board

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/stencil-hq/tern-sdk/go/tern"

	"github.com/theblazehen/tern-multica/internal/api"
	"github.com/theblazehen/tern-multica/internal/app"
	"github.com/theblazehen/tern-multica/internal/domain"
)

// moveState is move mode: the card being moved and the destination being chosen.
type moveState struct {
	id         string
	from       Cursor
	col, lane  int
	slot       int // insertion index in the destination cell (manual order only)
	slotPicked bool
}

func (v *View) startMove() {
	is := v.selected()
	if is == nil {
		return
	}
	v.mv = &moveState{id: is.ID, from: v.cur, col: v.cur.Col, lane: v.cur.Lane, slot: v.cur.Row}
}

func (v *View) moveKey(c *app.Ctx, k tern.Key) {
	mv := v.mv
	is := v.byID(mv.id)
	if is == nil {
		v.mv = nil
		return
	}
	switch {
	case k.Name == "escape" || k.Name == "q":
		v.mv = nil
	case k.Name == "enter" || k.Name == "m":
		v.mv = nil
		slot := mv.slot
		if !mv.slotPicked && (mv.col != mv.from.Col || mv.lane != mv.from.Lane) {
			slot = 0 // a card dropped on another column lands at its top, as a pointer drop over the head
		}
		v.drop(c, is, mv.col, mv.lane, slot)
	case k.Shift && (k.Name == "j" || k.Name == "down"):
		mv.slot = min(mv.slot+1, len(v.cellWithout(mv.lane, mv.col, mv.id)))
		mv.slotPicked = true
	case k.Shift && (k.Name == "k" || k.Name == "up"):
		mv.slot = max(mv.slot-1, 0)
		mv.slotPicked = true
	case k.Name == "h" || k.Name == "left":
		mv.col = clamp(mv.col-1, 0, len(v.m.Cols)-1)
		mv.slot, mv.slotPicked = 0, false
	case k.Name == "l" || k.Name == "right":
		mv.col = clamp(mv.col+1, 0, len(v.m.Cols)-1)
		mv.slot, mv.slotPicked = 0, false
	case k.Name == "j" || k.Name == "down":
		mv.lane = clamp(mv.lane+1, 0, len(v.m.Lanes)-1)
	case k.Name == "k" || k.Name == "up":
		mv.lane = clamp(mv.lane-1, 0, len(v.m.Lanes)-1)
	}
}

// stepMove is shift+h / shift+l: move the selected card one column left/right right away (still through
// the same refusal and confirmation gates as any drop).
func (v *View) stepMove(c *app.Ctx, d int) {
	is := v.selected()
	if is == nil {
		return
	}
	to := v.cur.Col + d
	if to < 0 || to >= len(v.m.Cols) {
		return
	}
	v.drop(c, is, to, v.cur.Lane, 0)
}

func (v *View) byID(id string) *domain.Issue {
	if at, ok := v.m.Find(id); ok {
		return v.m.At(at)
	}
	return nil
}

func (v *View) cellWithout(lane, col int, id string) []*domain.Issue {
	var out []*domain.Issue
	for _, is := range v.m.Cell(lane, col) {
		if is.ID != id {
			out = append(out, is)
		}
	}
	return out
}

// pending is a drop waiting for its request (or for a confirmation).
type pending struct {
	is            *domain.Issue
	t             Target
	before, after *string
	colTitle      string
}

// drop applies the web's drop rules (board-view.tsx handleDragEnd) to a keyboard or pointer drop of is
// into column col, lane lane, at slot.
func (v *View) drop(c *app.Ctx, is *domain.Issue, col, lane, slot int) {
	if col < 0 || col >= len(v.m.Cols) || lane < 0 || lane >= len(v.m.Lanes) {
		return
	}
	column := v.m.Cols[col]
	t := TargetFor(column, v.m.Lanes[lane], is)
	from, _ := v.m.Find(is.ID)
	if !t.Changes(is) {
		if from.Col == col && from.Lane == lane && from.Row == slot {
			return
		}
		if !v.manual() {
			c.Toast("Cards keep their order unless the board is sorted manually (o → Sort → Manual)", "")
			return
		}
	}
	if t.PropertyBad {
		c.Toast("Can't drop on “"+column.Title+"”: pick an option column", "warning")
		return
	}
	wfs, _ := c.Store.Workflows()
	wf := IssueWorkflow(wfs, is)
	if t.Status != nil {
		statuses, _ := c.Store.Statuses()
		for _, s := range statuses {
			if s.Key == *t.Status && !s.ArchivedAt.IsZero() {
				c.Toast(column.Title+" is archived", "warning")
				return
			}
		}
		if !AllowsStatus(wf, *t.Status) {
			c.Toast(fmt.Sprintf("%s isn't a step of the %s workflow", column.Title, wf.Name), "")
			return
		}
	}
	before, after := Anchors(v.cellWithout(lane, col, is.ID), is, slot, v.manual())
	p := &pending{is: is, t: t, before: before, after: after, colTitle: column.Title}
	q := c.Store.QueryContext()
	switch {
	case t.Status != nil && HandsOff(wf, *t.Status):
		v.dlg = &dialog{kind: dlgHandoff, p: p, loading: true}
		go v.loadHandoff(c, v.dlg, is.ID, *t.Status)
	case RunIntent(is, t, q) != "":
		v.dlg = &dialog{kind: dlgRun, p: p, intent: RunIntent(is, t, q)}
	default:
		v.exec(c, p, false)
	}
}

func (v *View) loadHandoff(c *app.Ctx, d *dialog, id, status string) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	h, err := c.Store.Client().WorkflowHandoff(ctx, id, status)
	d.mu.Lock()
	defer d.mu.Unlock()
	d.loading = false
	switch {
	case errors.Is(err, api.ErrNotFound):
		d.err = "The server has no handoff preview for this move."
	case err != nil:
		d.err = err.Error()
	default:
		d.handoff = &h
	}
	c.Redraw()
}

// exec sends the drop: POST /move with the anchors, or (suppress) PUT with suppress_run and the position
// the server would derive, because /move has no suppress_run. A property column then sets the value.
func (v *View) exec(c *app.Ctx, p *pending, suppress bool) {
	is, t := *p.is, p.t
	v.movedAt[is.ID] = c.Store.Now()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		var err error
		if suppress {
			u := api.IssueUpdate{Status: t.Status, SuppressRun: true}
			setRefs(&u.AssigneeType, &u.AssigneeID, &u.ProjectID, &u.ParentIssueID, t)
			pos := NewPosition(is.Position, v.issueByID(c, p.before), v.issueByID(c, p.after))
			if pos != is.Position {
				u.Position = &pos
			}
			_, err = c.Store.UpdateIssue(ctx, is.ID, u)
		} else {
			m := api.MoveRequest{Status: t.Status, BeforeID: p.before, AfterID: p.after}
			setRefs(&m.AssigneeType, &m.AssigneeID, &m.ProjectID, &m.ParentIssueID, t)
			_, err = c.Store.MoveIssue(ctx, is.ID, m)
		}
		if err == nil && t.PropertyID != "" {
			err = c.Store.SetProperty(ctx, is.ID, t.PropertyID, t.PropertyValue)
		}
		if err != nil {
			delete(v.movedAt, is.ID)
			c.Errorf("Move %s failed: %v", is.Identifier, err)
			return
		}
		msg := is.Identifier + " → " + p.colTitle
		if suppress {
			msg += " (no run started)"
		}
		c.Toast(msg, "success")
	}()
}

func setRefs(at, aid, proj, parent **api.Nullable[string], t Target) {
	nullable := func(s string) *api.Nullable[string] {
		if s == "" {
			return api.Clear[string]()
		}
		return api.Set(s)
	}
	if t.AssigneeSet {
		*at, *aid = nullable(t.AssigneeType), nullable(t.AssigneeID)
	}
	if t.ProjectSet {
		*proj = nullable(t.ProjectID)
	}
	if t.ParentSet {
		*parent = nullable(t.ParentID)
	}
}

func (v *View) issueByID(c *app.Ctx, id *string) *domain.Issue {
	if id == nil {
		return nil
	}
	if is, st := c.Store.Issue(*id); st.Loaded {
		return &is
	}
	return nil
}
