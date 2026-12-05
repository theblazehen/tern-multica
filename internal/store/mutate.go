package store

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"time"

	"github.com/theblazehen/tern-multica/internal/api"
	"github.com/theblazehen/tern-multica/internal/domain"
)

// Mutations apply their effect to the cache immediately (views re-render from Subscribe), call
// the server, and on error restore the previous values and return the error. On success the
// server's response replaces the optimistic value.

// optimisticIssue edits the cached issue, runs call, and commits or rolls back.
func (s *Store) optimisticIssue(ctx context.Context, id string, edit func(*domain.Issue), call func(context.Context) (domain.Issue, error)) (domain.Issue, error) {
	prev, had := s.cachedIssue(id)
	if had {
		next := prev
		if prev.Labels != nil {
			labels := slices.Clone(*prev.Labels)
			next.Labels = &labels
		}
		edit(&next)
		next.UpdatedAt = domain.Time{Time: s.now().UTC()}
		s.putIssue(next)
	}
	out, err := call(ctx)
	if err != nil {
		if had {
			s.putIssue(prev)
		}
		return prev, err
	}
	if out.ID != "" {
		s.putIssue(out)
	}
	return out, nil
}

// UpdateIssue edits fields (see api.IssueUpdate for key-presence semantics).
func (s *Store) UpdateIssue(ctx context.Context, id string, u api.IssueUpdate) (domain.Issue, error) {
	return s.optimisticIssue(ctx, id, func(is *domain.Issue) { applyUpdate(is, u) }, func(ctx context.Context) (domain.Issue, error) {
		return s.c.UpdateIssue(ctx, id, u)
	})
}

func applyUpdate(is *domain.Issue, u api.IssueUpdate) {
	if u.Title != nil {
		is.Title = *u.Title
	}
	if u.Description != nil {
		is.Description = new(*u.Description)
	}
	if u.Status != nil {
		is.Status, is.StatusCategory = *u.Status, ""
	}
	if u.Priority != nil {
		is.Priority = domain.Priority(*u.Priority)
	}
	nullStr := func(n *api.Nullable[string]) *string {
		if n.Null {
			return nil
		}
		return new(n.V)
	}
	if u.AssigneeType != nil {
		is.AssigneeType = nullStr(u.AssigneeType)
	}
	if u.AssigneeID != nil {
		is.AssigneeID = nullStr(u.AssigneeID)
	}
	if u.Position != nil {
		is.Position = *u.Position
	}
	date := func(n *api.Nullable[string]) domain.Time {
		if n.Null {
			return domain.Time{}
		}
		t, _ := domain.ParseTime(n.V)
		return t
	}
	if u.StartDate != nil {
		is.StartDate = date(u.StartDate)
	}
	if u.DueDate != nil {
		is.DueDate = date(u.DueDate)
	}
	if u.ParentIssueID != nil {
		is.ParentIssueID = nullStr(u.ParentIssueID)
	}
	if u.ProjectID != nil {
		is.ProjectID = nullStr(u.ProjectID)
	}
	if u.Stage != nil {
		if u.Stage.Null {
			is.Stage = nil
		} else {
			is.Stage = new(u.Stage.V)
		}
	}
}

// SetStatus changes an issue's status.
func (s *Store) SetStatus(ctx context.Context, id, status string) (domain.Issue, error) {
	return s.UpdateIssue(ctx, id, api.IssueUpdate{Status: &status})
}

// Assign sets (or with empty typ clears) the assignee. suppressRun = "don't start the agent".
func (s *Store) Assign(ctx context.Context, id, typ, assigneeID string, suppressRun bool) (domain.Issue, error) {
	u := api.IssueUpdate{SuppressRun: suppressRun}
	if typ == "" || assigneeID == "" {
		u.AssigneeType, u.AssigneeID = api.Clear[string](), api.Clear[string]()
	} else {
		u.AssigneeType, u.AssigneeID = api.Set(typ), api.Set(assigneeID)
	}
	return s.UpdateIssue(ctx, id, u)
}

// MoveIssue applies a board drop (status/assignee/project + neighbours).
func (s *Store) MoveIssue(ctx context.Context, id string, m api.MoveRequest) (domain.Issue, error) {
	return s.optimisticIssue(ctx, id, func(is *domain.Issue) {
		applyUpdate(is, api.IssueUpdate{Status: m.Status, AssigneeType: m.AssigneeType, AssigneeID: m.AssigneeID, ProjectID: m.ProjectID, ParentIssueID: m.ParentIssueID})
		if p, ok := s.neighbourPosition(m.BeforeID, m.AfterID); ok {
			is.Position = p
		}
	}, func(ctx context.Context) (domain.Issue, error) { return s.c.MoveIssue(ctx, id, m) })
}

func (s *Store) neighbourPosition(before, after *string) (float64, bool) {
	pos := func(id *string) (float64, bool) {
		if id == nil {
			return 0, false
		}
		v, ok := s.cachedIssue(*id)
		return v.Position, ok
	}
	bp, bok := pos(before)
	ap, aok := pos(after)
	switch {
	case bok && aok:
		return (bp + ap) / 2, true
	case bok: // before = the issue displayed above the moved one (server issueMovePosition)
		return bp + 1, true
	case aok:
		return ap - 1, true
	}
	return 0, false
}

// CreateIssue creates an issue and inserts it into the cached set.
func (s *Store) CreateIssue(ctx context.Context, req api.CreateIssueRequest) (domain.Issue, error) {
	is, err := s.c.CreateIssue(ctx, req)
	if err != nil {
		return is, err
	}
	s.putIssue(is)
	s.Invalidate(api.KindIssue, "")
	return is, nil
}

// BatchUpdate applies one update to many issues (optimistically for the plain fields).
func (s *Store) BatchUpdate(ctx context.Context, req api.BatchUpdateRequest) (domain.BatchUpdateResult, error) {
	prevs := map[string]domain.Issue{}
	for _, id := range req.IssueIDs {
		if v, ok := s.cachedIssue(id); ok {
			prevs[id] = v
			next := v
			applyUpdate(&next, req.Updates)
			s.putIssue(next)
		}
	}
	res, err := s.c.BatchUpdate(ctx, req)
	if err != nil {
		for _, v := range prevs {
			s.putIssue(v)
		}
		return res, err
	}
	for _, r := range res.Results {
		if r.Outcome != "updated" {
			if v, ok := prevs[r.IssueID]; ok {
				s.putIssue(v)
			}
		}
		s.Invalidate(api.KindIssue, r.IssueID)
	}
	go s.refreshIssues(false)
	return res, nil
}

// AttachLabel / DetachLabel edit an issue's labels.
func (s *Store) AttachLabel(ctx context.Context, issueID, labelID string) error {
	return s.setLabel(ctx, issueID, labelID, true)
}

func (s *Store) DetachLabel(ctx context.Context, issueID, labelID string) error {
	return s.setLabel(ctx, issueID, labelID, false)
}

func (s *Store) setLabel(ctx context.Context, issueID, labelID string, attach bool) error {
	labels, _ := s.Labels()
	var label domain.Label
	for _, l := range labels {
		if l.ID == labelID {
			label = l
		}
	}
	_, err := s.optimisticIssue(ctx, issueID, func(is *domain.Issue) {
		var cur []domain.Label
		if is.Labels != nil {
			cur = *is.Labels
		}
		cur = slices.DeleteFunc(cur, func(l domain.Label) bool { return l.ID == labelID })
		if attach {
			if label.ID == "" {
				label = domain.Label{ID: labelID}
			}
			cur = append(cur, label)
		}
		is.Labels = &cur
	}, func(ctx context.Context) (domain.Issue, error) {
		var res domain.IssueLabels
		var err error
		if attach {
			res, err = s.c.AttachLabel(ctx, issueID, labelID)
		} else {
			res, err = s.c.DetachLabel(ctx, issueID, labelID)
		}
		if err != nil {
			return domain.Issue{}, err
		}
		v, _ := s.cachedIssue(issueID)
		v.Labels = &res.Labels
		if res.IssueRevision > 0 {
			v.Revision = res.IssueRevision
		}
		return v, nil
	})
	return err
}

// SetProperty sets (value != nil) or clears (value == nil) a custom property.
func (s *Store) SetProperty(ctx context.Context, issueID, propertyID string, value any) error {
	_, err := s.optimisticIssue(ctx, issueID, func(is *domain.Issue) {
		next := maps.Clone(is.Properties)
		if next == nil {
			next = map[string]json.RawMessage{}
		}
		if value == nil {
			delete(next, propertyID)
		} else {
			b, _ := json.Marshal(value)
			next[propertyID] = b
		}
		is.Properties = next
	}, func(ctx context.Context) (domain.Issue, error) {
		var res api.IssueProperties
		var err error
		if value == nil {
			res, err = s.c.DeleteIssueProperty(ctx, issueID, propertyID)
		} else {
			res, err = s.c.SetIssueProperty(ctx, issueID, propertyID, value)
		}
		if err != nil {
			return domain.Issue{}, err
		}
		v, _ := s.cachedIssue(issueID)
		v.Properties = res.Properties
		if res.IssueRevision > 0 {
			v.Revision = res.IssueRevision
		}
		return v, nil
	})
	return err
}

// ---- comments ----

// AddComment posts a comment (parentID "" for a new thread) and appends it to the cache.
func (s *Store) AddComment(ctx context.Context, issueID, content, parentID string) (domain.Comment, error) {
	req := api.CreateCommentRequest{Content: content}
	if parentID != "" {
		req.ParentID = &parentID
	}
	tmp := domain.Comment{ID: "pending:" + s.now().Format(time.RFC3339Nano), IssueID: issueID, Content: content, Type: "comment",
		AuthorType: domain.ActorMember, CreatedAt: domain.Time{Time: s.now()}, UpdatedAt: domain.Time{Time: s.now()}}
	if me, st := s.Me(); st.Loaded {
		tmp.AuthorID = me.ID
	}
	if parentID != "" {
		tmp.ParentID = &parentID
	}
	key := "comments:" + issueID
	prev, had := update(s, key, func(cs []domain.Comment) []domain.Comment { return append(slices.Clone(cs), tmp) })
	c, err := s.c.CreateComment(ctx, issueID, req)
	if err != nil {
		if had {
			restore(s, key, prev)
		}
		return c, err
	}
	update(s, key, func(cs []domain.Comment) []domain.Comment {
		out := slices.DeleteFunc(slices.Clone(cs), func(x domain.Comment) bool { return x.ID == tmp.ID || x.ID == c.ID })
		return append(out, c)
	})
	s.Invalidate(api.KindTimeline, issueID)
	return c, nil
}

func (s *Store) editComment(ctx context.Context, issueID, commentID string, edit func(*domain.Comment) bool, call func(context.Context) (domain.Comment, error)) error {
	key := "comments:" + issueID
	prev, had := update(s, key, func(cs []domain.Comment) []domain.Comment {
		out := slices.Clone(cs)
		for i := range out {
			if out[i].ID == commentID {
				if !edit(&out[i]) {
					out = slices.Delete(out, i, i+1)
				}
				break
			}
		}
		return out
	})
	c, err := call(ctx)
	if err != nil {
		if had {
			restore(s, key, prev)
		}
		return err
	}
	if c.ID != "" {
		update(s, key, func(cs []domain.Comment) []domain.Comment {
			out := slices.Clone(cs)
			for i := range out {
				if out[i].ID == c.ID {
					out[i] = c
				}
			}
			return out
		})
	}
	s.Invalidate(api.KindTimeline, issueID)
	return nil
}

// UpdateComment edits a comment's text.
func (s *Store) UpdateComment(ctx context.Context, issueID, commentID, content string) error {
	return s.editComment(ctx, issueID, commentID, func(c *domain.Comment) bool { c.Content = content; return true },
		func(ctx context.Context) (domain.Comment, error) {
			return s.c.UpdateComment(ctx, commentID, content, nil)
		})
}

// DeleteComment removes a comment (the server tombstones it when it has replies).
func (s *Store) DeleteComment(ctx context.Context, issueID, commentID string) error {
	err := s.editComment(ctx, issueID, commentID, func(*domain.Comment) bool { return false },
		func(ctx context.Context) (domain.Comment, error) {
			return domain.Comment{}, s.c.DeleteComment(ctx, commentID)
		})
	if err == nil {
		s.Invalidate(api.KindComment, issueID)
	}
	return err
}

// ResolveComment resolves (resolved=true) or reopens a thread.
func (s *Store) ResolveComment(ctx context.Context, issueID, commentID string, resolved bool) error {
	return s.editComment(ctx, issueID, commentID, func(c *domain.Comment) bool {
		if resolved {
			c.ResolvedAt = domain.Time{Time: s.now()}
		} else {
			c.ResolvedAt = domain.Time{}
		}
		return true
	}, func(ctx context.Context) (domain.Comment, error) {
		if resolved {
			return s.c.ResolveComment(ctx, commentID)
		}
		return s.c.UnresolveComment(ctx, commentID)
	})
}

// ---- inbox ----

func (s *Store) inboxEdit(ctx context.Context, itemID string, edit func([]domain.InboxItem) []domain.InboxItem, call func(context.Context) error) error {
	prev, had := update(s, "inbox", edit)
	if err := call(ctx); err != nil {
		if had {
			restore(s, "inbox", prev)
		}
		return err
	}
	s.Invalidate(api.KindInbox, "")
	return nil
}

func issueGroup(items []domain.InboxItem, itemID string) string {
	for _, it := range items {
		if it.ID == itemID {
			return it.Issue()
		}
	}
	return ""
}

// MarkInboxRead marks an item's issue group read (read=false: just this item unread).
func (s *Store) MarkInboxRead(ctx context.Context, itemID string, read bool) error {
	return s.inboxEdit(ctx, itemID, func(items []domain.InboxItem) []domain.InboxItem {
		out := slices.Clone(items)
		grp := issueGroup(out, itemID)
		for i := range out {
			if out[i].ID == itemID || (read && grp != "" && out[i].Issue() == grp) {
				out[i].Read = read
			}
		}
		return out
	}, func(ctx context.Context) error {
		if read {
			return s.c.MarkInboxRead(ctx, itemID)
		}
		return s.c.MarkInboxUnread(ctx, itemID)
	})
}

// ArchiveInbox archives an item's issue group (it leaves the active list).
func (s *Store) ArchiveInbox(ctx context.Context, itemID string) error {
	return s.inboxEdit(ctx, itemID, func(items []domain.InboxItem) []domain.InboxItem {
		grp := issueGroup(items, itemID)
		return slices.DeleteFunc(slices.Clone(items), func(it domain.InboxItem) bool {
			return it.ID == itemID || (grp != "" && it.Issue() == grp)
		})
	}, func(ctx context.Context) error { return s.c.ArchiveInbox(ctx, itemID) })
}

// SnoozeInbox hides an item's issue group until the given time.
func (s *Store) SnoozeInbox(ctx context.Context, itemID string, until time.Time) error {
	return s.inboxEdit(ctx, itemID, func(items []domain.InboxItem) []domain.InboxItem {
		grp := issueGroup(items, itemID)
		return slices.DeleteFunc(slices.Clone(items), func(it domain.InboxItem) bool {
			return it.ID == itemID || (grp != "" && it.Issue() == grp)
		})
	}, func(ctx context.Context) error { return s.c.SnoozeInbox(ctx, itemID, until) })
}

// ---- saved views, server pins ----

// CreateView saves a view.
func (s *Store) CreateView(ctx context.Context, req api.CreateViewRequest) (domain.IssueView, error) {
	v, err := s.c.CreateIssueView(ctx, req)
	if err != nil {
		return v, err
	}
	update(s, "views", func(vs []domain.IssueView) []domain.IssueView { return append(slices.Clone(vs), v) })
	return v, nil
}

// UpdateView patches a view (req.ExpectedRevision required).
func (s *Store) UpdateView(ctx context.Context, id string, req api.UpdateViewRequest) (domain.IssueView, error) {
	v, err := s.c.UpdateIssueView(ctx, id, req)
	if err != nil {
		return v, err
	}
	update(s, "views", func(vs []domain.IssueView) []domain.IssueView {
		out := slices.Clone(vs)
		for i := range out {
			if out[i].ID == id {
				out[i] = v
			}
		}
		return out
	})
	return v, nil
}

// DeleteView deletes a view (optimistic).
func (s *Store) DeleteView(ctx context.Context, id string) error {
	prev, had := update(s, "views", func(vs []domain.IssueView) []domain.IssueView {
		return slices.DeleteFunc(slices.Clone(vs), func(v domain.IssueView) bool { return v.ID == id })
	})
	if err := s.c.DeleteIssueView(ctx, id); err != nil {
		if had {
			restore(s, "views", prev)
		}
		return err
	}
	return nil
}

// PinServer adds a Multica sidebar pin (item_type issue|project|view).
func (s *Store) PinServer(ctx context.Context, itemType, itemID string) error {
	tmp := domain.Pin{ID: "pending", ItemType: itemType, ItemID: itemID, Position: 1e12}
	prev, had := update(s, "pins", func(ps []domain.Pin) []domain.Pin { return append(slices.Clone(ps), tmp) })
	p, err := s.c.Pin(ctx, itemType, itemID)
	if err != nil {
		if had {
			restore(s, "pins", prev)
		}
		return err
	}
	update(s, "pins", func(ps []domain.Pin) []domain.Pin {
		out := slices.Clone(ps)
		for i := range out {
			if out[i].ID == "pending" && out[i].ItemID == itemID {
				out[i] = p
			}
		}
		return out
	})
	return nil
}

// UnpinServer removes a Multica sidebar pin.
func (s *Store) UnpinServer(ctx context.Context, itemType, itemID string) error {
	prev, had := update(s, "pins", func(ps []domain.Pin) []domain.Pin {
		return slices.DeleteFunc(slices.Clone(ps), func(p domain.Pin) bool { return p.ItemType == itemType && p.ItemID == itemID })
	})
	if err := s.c.Unpin(ctx, itemType, itemID); err != nil {
		if had {
			restore(s, "pins", prev)
		}
		return err
	}
	return nil
}

// ---- chat ----

// CreateChatSession starts a session with an agent.
func (s *Store) CreateChatSession(ctx context.Context, agentID, title string) (domain.ChatSession, error) {
	ses, err := s.c.CreateChatSession(ctx, agentID, title, nil)
	if err != nil {
		return ses, err
	}
	update(s, "chatsessions", func(ss []domain.ChatSession) []domain.ChatSession {
		return append([]domain.ChatSession{ses}, ss...)
	})
	return ses, nil
}

// SendChat sends a user message (shown immediately); the reply arrives via events or polling.
// steer injects into the in-flight turn when supported; a busy session otherwise queues it.
func (s *Store) SendChat(ctx context.Context, sessionID, content string, steer bool) (domain.ChatSendResult, error) {
	key := "chatmsgs:" + sessionID
	tmp := domain.ChatMessage{ID: "pending:" + s.now().Format(time.RFC3339Nano), ChatSessionID: sessionID, Role: "user", Content: content,
		CreatedAt: domain.Time{Time: s.now()}, MessageKind: "message"}
	prev, had := update(s, key, func(ms []domain.ChatMessage) []domain.ChatMessage { return append(slices.Clone(ms), tmp) })
	res, err := s.c.SendChatMessage(ctx, sessionID, content, steer)
	if err != nil {
		if had {
			restore(s, key, prev)
		}
		return res, err
	}
	s.Invalidate(api.KindChat, sessionID)
	s.Invalidate(api.KindChat, "")
	return res, nil
}

// ---- autopilots ----

// SetAutopilotEnabled enables (status active) or pauses an autopilot.
func (s *Store) SetAutopilotEnabled(ctx context.Context, id string, enabled bool) error {
	status := "paused"
	if enabled {
		status = "active"
	}
	prev, had := update(s, "autopilots", func(as []domain.Autopilot) []domain.Autopilot {
		out := slices.Clone(as)
		for i := range out {
			if out[i].ID == id {
				out[i].Status = status
			}
		}
		return out
	})
	a, err := s.c.SetAutopilotStatus(ctx, id, status)
	if err != nil {
		if had {
			restore(s, "autopilots", prev)
		}
		return err
	}
	update(s, "autopilots", func(as []domain.Autopilot) []domain.Autopilot {
		out := slices.Clone(as)
		for i := range out {
			if out[i].ID == id && a.ID != "" {
				out[i] = a
			}
		}
		return out
	})
	s.Invalidate(api.KindAutopilot, id)
	return nil
}

// TriggerAutopilot runs an autopilot now.
func (s *Store) TriggerAutopilot(ctx context.Context, id, idempotencyKey string) (domain.AutopilotRun, error) {
	run, err := s.c.TriggerAutopilot(ctx, id, idempotencyKey)
	if err != nil {
		return run, err
	}
	update(s, "apruns:"+id, func(rs []domain.AutopilotRun) []domain.AutopilotRun {
		return append([]domain.AutopilotRun{run}, rs...)
	})
	s.Invalidate(api.KindAutopilot, id)
	return run, nil
}
