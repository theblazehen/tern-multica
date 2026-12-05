package store

import (
	"context"
	"encoding/json"
	"slices"
	"time"

	"github.com/theblazehen/tern-multica/internal/api"
	"github.com/theblazehen/tern-multica/internal/domain"
)

// ---- projects ----

// AllProjects includes archived projects (include_archived=true).
func (s *Store) AllProjects() ([]domain.Project, State) {
	return get(s, "allprojects", api.KindProject, "", s.c.AllProjects)
}

// ProjectProgress is a project's progress breakdown, history and forecast.
func (s *Store) ProjectProgress(id string) (domain.ProjectProgressDetail, State) {
	return get(s, "projprogress:"+id, api.KindProject, id, func(ctx context.Context) (domain.ProjectProgressDetail, error) {
		return s.c.ProjectProgress(ctx, id)
	})
}

// ProjectActivity is the newest page of a project's activity (use Client().ProjectActivity with
// NextCursor for older pages).
func (s *Store) ProjectActivity(id string) (domain.ProjectActivity, State) {
	return get(s, "projactivity:"+id, api.KindProject, id, func(ctx context.Context) (domain.ProjectActivity, error) {
		return s.c.ProjectActivity(ctx, id, "")
	})
}

// ProjectMembers are a project's members.
func (s *Store) ProjectMembers(id string) ([]domain.ProjectMember, State) {
	return get(s, "projmembers:"+id, api.KindProject, id, func(ctx context.Context) ([]domain.ProjectMember, error) {
		return s.c.ProjectMembers(ctx, id)
	})
}

// ProjectResources are a project's linked repos/directories.
func (s *Store) ProjectResources(id string) ([]domain.ProjectResource, State) {
	return get(s, "projresources:"+id, api.KindProject, id, func(ctx context.Context) ([]domain.ProjectResource, error) {
		return s.c.ProjectResources(ctx, id)
	})
}

// SearchProjects is the server project search (blocking).
func (s *Store) SearchProjects(ctx context.Context, q string, limit int, includeClosed bool) ([]domain.Project, error) {
	return s.c.SearchProjects(ctx, q, limit, includeClosed)
}

// editProjects applies fn to both cached project lists and returns a rollback.
func (s *Store) editProjects(fn func([]domain.Project) []domain.Project) func() {
	prevA, hadA := update(s, "projects", fn)
	prevB, hadB := update(s, "allprojects", fn)
	return func() {
		if hadA {
			restore(s, "projects", prevA)
		}
		if hadB {
			restore(s, "allprojects", prevB)
		}
	}
}

func replaceProject(p domain.Project) func([]domain.Project) []domain.Project {
	return func(ps []domain.Project) []domain.Project {
		out := slices.Clone(ps)
		for i := range out {
			if out[i].ID == p.ID {
				out[i] = p
			}
		}
		return out
	}
}

// CreateProject creates a project.
func (s *Store) CreateProject(ctx context.Context, req api.CreateProjectRequest) (domain.Project, error) {
	p, err := s.c.CreateProject(ctx, req)
	if err != nil {
		return p, err
	}
	s.editProjects(func(ps []domain.Project) []domain.Project { return append(slices.Clone(ps), p) })
	return p, nil
}

// UpdateProject edits a project (optimistic for title/status/priority/dates).
func (s *Store) UpdateProject(ctx context.Context, id string, u api.ProjectUpdate) (domain.Project, error) {
	rollback := s.editProjects(func(ps []domain.Project) []domain.Project {
		out := slices.Clone(ps)
		for i := range out {
			if out[i].ID != id {
				continue
			}
			p := &out[i]
			if u.Title != nil && !u.Title.Null {
				p.Title = u.Title.V
			}
			if u.Status != nil && !u.Status.Null {
				p.Status = u.Status.V
			}
			if u.Priority != nil && !u.Priority.Null {
				p.Priority = domain.Priority(u.Priority.V)
			}
			if u.StartDate != nil {
				p.StartDate, _ = domain.ParseTime(u.StartDate.V)
			}
			if u.DueDate != nil {
				p.DueDate, _ = domain.ParseTime(u.DueDate.V)
			}
		}
		return out
	})
	p, err := s.c.UpdateProject(ctx, id, u)
	if err != nil {
		rollback()
		return p, err
	}
	s.editProjects(replaceProject(p))
	s.Invalidate(api.KindProject, id)
	return p, nil
}

// ArchiveProject archives a project (it leaves Projects(), stays in AllProjects()).
func (s *Store) ArchiveProject(ctx context.Context, id string) (domain.Project, error) {
	rollback := s.editProjects(func(ps []domain.Project) []domain.Project {
		out := slices.Clone(ps)
		for i := range out {
			if out[i].ID == id {
				out[i].ArchivedAt = domain.Time{Time: s.now().UTC()}
			}
		}
		return out
	})
	p, err := s.c.ArchiveProject(ctx, id)
	if err != nil {
		rollback()
		return p, err
	}
	s.editProjects(replaceProject(p))
	s.Invalidate(api.KindProject, "")
	s.Invalidate(api.KindAutopilot, "")
	return p, nil
}

// RestoreProject un-archives a project.
func (s *Store) RestoreProject(ctx context.Context, id string) (domain.Project, error) {
	p, err := s.c.RestoreProject(ctx, id)
	if err != nil {
		return p, err
	}
	s.editProjects(replaceProject(p))
	s.Invalidate(api.KindProject, "")
	return p, nil
}

// ---- issues ----

// DeleteIssues deletes issues (optimistic removal, restored on error).
func (s *Store) DeleteIssues(ctx context.Context, ids []string) (int, error) {
	var prev []domain.Issue
	for _, id := range ids {
		if v, ok := s.cachedIssue(id); ok {
			prev = append(prev, v)
			s.removeIssue(v.ID)
		}
	}
	n, err := s.c.BatchDeleteIssues(ctx, ids)
	if err != nil {
		for _, v := range prev {
			s.putIssue(v)
		}
		return n, err
	}
	s.Invalidate(api.KindIssue, "")
	return n, nil
}

// WorkspacePullRequests are every linked PR with its issue_id (for card chips).
func (s *Store) WorkspacePullRequests() ([]domain.PullRequest, State) {
	return get(s, "workspaceprs", api.KindPR, "", s.c.WorkspacePullRequests)
}

// Subscribers are an issue's subscribers.
func (s *Store) Subscribers(issueID string) ([]domain.Subscriber, State) {
	return get(s, "subscribers:"+issueID, KindSubscribed, issueID, func(ctx context.Context) ([]domain.Subscriber, error) {
		return s.c.Subscribers(ctx, issueID)
	})
}

// SetSubscribed subscribes (on) or unsubscribes the viewer (optimistic on SubscribedIssueIDs).
func (s *Store) SetSubscribed(ctx context.Context, issueID string, on bool) error {
	prev, had := update(s, "subscribed", func(ids []string) []string {
		out := slices.DeleteFunc(slices.Clone(ids), func(x string) bool { return x == issueID })
		if on {
			out = append(out, issueID)
		}
		return out
	})
	var err error
	if on {
		err = s.c.Subscribe(ctx, issueID)
	} else {
		err = s.c.Unsubscribe(ctx, issueID)
	}
	if err != nil {
		if had {
			restore(s, "subscribed", prev)
		}
		return err
	}
	s.Invalidate(KindSubscribed, issueID)
	return nil
}

// Duplicates are an issue's duplicate relations.
func (s *Store) Duplicates(issueID string) (domain.IssueDuplicates, State) {
	return get(s, "duplicates:"+issueID, api.KindIssue, issueID, func(ctx context.Context) (domain.IssueDuplicates, error) {
		return s.c.Duplicates(ctx, issueID)
	})
}

// ---- pins, view preferences ----

// ReorderPins sets server pin order to pinIDs (positions 1..n), optimistic.
func (s *Store) ReorderPins(ctx context.Context, pinIDs []string) error {
	items := make([]api.PinPosition, len(pinIDs))
	pos := map[string]float64{}
	for i, id := range pinIDs {
		items[i] = api.PinPosition{ID: id, Position: float64(i + 1)}
		pos[id] = float64(i + 1)
	}
	prev, had := update(s, "pins", func(ps []domain.Pin) []domain.Pin {
		out := slices.Clone(ps)
		for i := range out {
			if p, ok := pos[out[i].ID]; ok {
				out[i].Position = p
			}
		}
		slices.SortStableFunc(out, func(a, b domain.Pin) int {
			switch {
			case a.Position < b.Position:
				return -1
			case a.Position > b.Position:
				return 1
			}
			return 0
		})
		return out
	})
	if err := s.c.ReorderPins(ctx, items); err != nil {
		if had {
			restore(s, "pins", prev)
		}
		return err
	}
	return nil
}

func (s *Store) sidebarPref() (domain.IssueViewPreference, State) {
	return get(s, "viewpref:sidebar", api.KindView, "", func(ctx context.Context) (domain.IssueViewPreference, error) {
		return s.c.IssueViewPreference(ctx, "sidebar", "")
	})
}

// StarredViews is the sidebar star order (ids "builtin:<k>" / "view:<uuid>"); stored=false when
// the viewer never saved one (the web then shows its defaults).
func (s *Store) StarredViews() (order []string, stored bool, st State) {
	p, st := s.sidebarPref()
	var prefs domain.SidebarPrefs
	_ = json.Unmarshal(p.Prefs, &prefs)
	return prefs.Order, p.UpdatedAt != "", st
}

// SetStarredViews saves the sidebar star order (optimistic).
func (s *Store) SetStarredViews(ctx context.Context, order []string) error {
	if order == nil {
		order = []string{}
	}
	raw, _ := json.Marshal(domain.SidebarPrefs{Hidden: []string{}, Order: order})
	prev, had := update(s, "viewpref:sidebar", func(p domain.IssueViewPreference) domain.IssueViewPreference {
		p.Prefs = raw
		if p.UpdatedAt == "" {
			p.UpdatedAt = s.now().UTC().Format(time.RFC3339)
		}
		return p
	})
	p, err := s.c.PutIssueViewPreference(ctx, "sidebar", "", raw)
	if err != nil {
		if had {
			restore(s, "viewpref:sidebar", prev)
		}
		return err
	}
	update(s, "viewpref:sidebar", func(domain.IssueViewPreference) domain.IssueViewPreference { return p })
	return nil
}

// ---- agents, squads ----

// AgentRunCounts are 30-day run counts per agent.
func (s *Store) AgentRunCounts() ([]domain.AgentRunCount, State) {
	return get(s, "agentruncounts", api.KindAgent, "", s.c.AgentRunCounts)
}

// AgentActivity are 30-day daily activity buckets per agent.
func (s *Store) AgentActivity() ([]domain.AgentActivityBucket, State) {
	return get(s, "agentactivity", api.KindAgent, "", s.c.AgentActivity30d)
}

// SquadMembers are a squad's members.
func (s *Store) SquadMembers(id string) ([]domain.SquadMember, State) {
	return get(s, "squadmembers:"+id, api.KindSquad, id, func(ctx context.Context) ([]domain.SquadMember, error) {
		return s.c.SquadMembers(ctx, id)
	})
}

// ---- inbox, chat ----

// DeleteInbox deletes an inbox item (optimistic).
func (s *Store) DeleteInbox(ctx context.Context, itemID string) error {
	return s.inboxEdit(ctx, itemID, func(items []domain.InboxItem) []domain.InboxItem {
		return slices.DeleteFunc(slices.Clone(items), func(it domain.InboxItem) bool { return it.ID == itemID })
	}, func(ctx context.Context) error { return s.c.DeleteInboxItem(ctx, itemID) })
}

// ArchiveCompletedInbox archives items whose issue is done or cancelled (optimistic).
func (s *Store) ArchiveCompletedInbox(ctx context.Context) error {
	return s.inboxEdit(ctx, "", func(items []domain.InboxItem) []domain.InboxItem {
		return slices.DeleteFunc(slices.Clone(items), func(it domain.InboxItem) bool {
			return it.IssueStatus != nil && (*it.IssueStatus == "done" || *it.IssueStatus == "cancelled")
		})
	}, func(ctx context.Context) error { _, err := s.c.ArchiveCompletedInbox(ctx); return err })
}

// PendingChatTask is a session's in-flight and queued turns.
func (s *Store) PendingChatTask(sessionID string) (domain.PendingChatTask, State) {
	return get(s, "chatpending:"+sessionID, api.KindChat, sessionID, func(ctx context.Context) (domain.PendingChatTask, error) {
		return s.c.PendingChatTask(ctx, sessionID)
	})
}

func (s *Store) editSessions(fn func([]domain.ChatSession) []domain.ChatSession) func() {
	prev, had := update(s, "chatsessions", fn)
	return func() {
		if had {
			restore(s, "chatsessions", prev)
		}
	}
}

// RenameChat retitles a session (optimistic).
func (s *Store) RenameChat(ctx context.Context, sessionID, title string) error {
	rollback := s.editSessions(func(ss []domain.ChatSession) []domain.ChatSession {
		out := slices.Clone(ss)
		for i := range out {
			if out[i].ID == sessionID {
				out[i].Title = title
			}
		}
		return out
	})
	if _, err := s.c.UpdateChatSession(ctx, sessionID, &title, nil); err != nil {
		rollback()
		return err
	}
	return nil
}

// DeleteChat deletes a session (optimistic).
func (s *Store) DeleteChat(ctx context.Context, sessionID string) error {
	rollback := s.editSessions(func(ss []domain.ChatSession) []domain.ChatSession {
		return slices.DeleteFunc(slices.Clone(ss), func(x domain.ChatSession) bool { return x.ID == sessionID })
	})
	if err := s.c.DeleteChatSession(ctx, sessionID); err != nil {
		rollback()
		return err
	}
	return nil
}

// ---- autopilots ----

// CronPreview returns the next run times for a cron expression (blocking).
func (s *Store) CronPreview(ctx context.Context, expr, tz string) ([]time.Time, error) {
	return s.c.CronPreview(ctx, expr, tz)
}

func (s *Store) autopilotChanged(id string) {
	s.Invalidate(api.KindAutopilot, "")
	if id != "" {
		s.Invalidate(api.KindAutopilot, id)
	}
}

// CreateAutopilot creates an autopilot.
func (s *Store) CreateAutopilot(ctx context.Context, req api.CreateAutopilotRequest) (domain.Autopilot, error) {
	a, err := s.c.CreateAutopilot(ctx, req)
	if err == nil {
		update(s, "autopilots", func(as []domain.Autopilot) []domain.Autopilot { return append(slices.Clone(as), a) })
		s.autopilotChanged(a.ID)
	}
	return a, err
}

// UpdateAutopilot patches an autopilot.
func (s *Store) UpdateAutopilot(ctx context.Context, id string, u api.AutopilotUpdate) (domain.Autopilot, error) {
	a, err := s.c.UpdateAutopilot(ctx, id, u)
	if err == nil {
		update(s, "autopilots", func(as []domain.Autopilot) []domain.Autopilot {
			out := slices.Clone(as)
			for i := range out {
				if out[i].ID == id {
					out[i] = a
				}
			}
			return out
		})
		s.autopilotChanged(id)
	}
	return a, err
}

// DeleteAutopilot deletes an autopilot (optimistic).
func (s *Store) DeleteAutopilot(ctx context.Context, id string) error {
	prev, had := update(s, "autopilots", func(as []domain.Autopilot) []domain.Autopilot {
		return slices.DeleteFunc(slices.Clone(as), func(a domain.Autopilot) bool { return a.ID == id })
	})
	if err := s.c.DeleteAutopilot(ctx, id); err != nil {
		if had {
			restore(s, "autopilots", prev)
		}
		return err
	}
	s.autopilotChanged("")
	return nil
}

// CreateAutopilotTrigger adds a trigger.
func (s *Store) CreateAutopilotTrigger(ctx context.Context, apID string, req api.CreateTriggerRequest) (domain.AutopilotTrigger, error) {
	t, err := s.c.CreateAutopilotTrigger(ctx, apID, req)
	if err == nil {
		s.autopilotChanged(apID)
	}
	return t, err
}

// UpdateAutopilotTrigger patches a trigger.
func (s *Store) UpdateAutopilotTrigger(ctx context.Context, apID, trigID string, u api.TriggerUpdate) (domain.AutopilotTrigger, error) {
	t, err := s.c.UpdateAutopilotTrigger(ctx, apID, trigID, u)
	if err == nil {
		s.autopilotChanged(apID)
	}
	return t, err
}

// DeleteAutopilotTrigger removes a trigger.
func (s *Store) DeleteAutopilotTrigger(ctx context.Context, apID, trigID string) error {
	err := s.c.DeleteAutopilotTrigger(ctx, apID, trigID)
	if err == nil {
		s.autopilotChanged(apID)
	}
	return err
}

// RotateWebhookToken issues a new webhook token for a trigger.
func (s *Store) RotateWebhookToken(ctx context.Context, apID, trigID string) (domain.AutopilotTrigger, error) {
	t, err := s.c.RotateWebhookToken(ctx, apID, trigID)
	if err == nil {
		s.autopilotChanged(apID)
	}
	return t, err
}

// ---- quick actions, read state ----

// QuickActions are the workspace's issue quick actions.
func (s *Store) QuickActions() ([]domain.IssueQuickAction, State) {
	return get(s, "quickactions", api.KindOther, "", s.c.QuickActions)
}

// RunQuickAction runs a quick action on an issue; the resulting comment is appended to the cache.
func (s *Store) RunQuickAction(ctx context.Context, issueID, qaID string) (domain.Comment, error) {
	c, err := s.c.RunQuickAction(ctx, issueID, qaID)
	if err != nil {
		return c, err
	}
	update(s, "comments:"+issueID, func(cs []domain.Comment) []domain.Comment { return append(slices.Clone(cs), c) })
	s.Invalidate(api.KindTimeline, issueID)
	s.Invalidate(api.KindOther, "")
	return c, nil
}

// SetIssueUnread marks an issue unread (or read) for the viewer, optimistic on UnreadIssueIDs.
func (s *Store) SetIssueUnread(ctx context.Context, issueID string, unread bool) error {
	prev, had := update(s, "unread", func(ids []string) []string {
		out := slices.DeleteFunc(slices.Clone(ids), func(x string) bool { return x == issueID })
		if unread {
			out = append(out, issueID)
		}
		return out
	})
	var err error
	if unread {
		err = s.c.MarkIssueUnread(ctx, issueID)
	} else {
		err = s.c.MarkIssueRead(ctx, issueID)
	}
	if err != nil {
		if had {
			restore(s, "unread", prev)
		}
		return err
	}
	return nil
}

// ---- inbox bulk and restore actions (optimistic on the active inbox) ----

// UnarchiveInbox restores an archived item (it reappears in the active inbox after the refetch).
func (s *Store) UnarchiveInbox(ctx context.Context, itemID string) error {
	return s.inboxEdit(ctx, itemID, func(items []domain.InboxItem) []domain.InboxItem { return items },
		func(ctx context.Context) error { return s.c.UnarchiveInbox(ctx, itemID) })
}

// UnsnoozeInbox returns a snoozed item now.
func (s *Store) UnsnoozeInbox(ctx context.Context, itemID string) error {
	return s.inboxEdit(ctx, itemID, func(items []domain.InboxItem) []domain.InboxItem { return items },
		func(ctx context.Context) error { return s.c.UnsnoozeInbox(ctx, itemID) })
}

// MarkAllInboxRead marks every active item read.
func (s *Store) MarkAllInboxRead(ctx context.Context) error {
	return s.inboxEdit(ctx, "", func(items []domain.InboxItem) []domain.InboxItem {
		out := slices.Clone(items)
		for i := range out {
			out[i].Read = true
		}
		return out
	}, s.c.MarkAllInboxRead)
}

// ArchiveAllReadInbox archives every read item.
func (s *Store) ArchiveAllReadInbox(ctx context.Context) error {
	return s.inboxEdit(ctx, "", func(items []domain.InboxItem) []domain.InboxItem {
		return slices.DeleteFunc(slices.Clone(items), func(it domain.InboxItem) bool { return it.Read })
	}, s.c.ArchiveAllReadInbox)
}

// ArchiveAllInbox archives every active item.
func (s *Store) ArchiveAllInbox(ctx context.Context) error {
	return s.inboxEdit(ctx, "", func([]domain.InboxItem) []domain.InboxItem { return []domain.InboxItem{} },
		func(ctx context.Context) error { _, err := s.c.ArchiveAllInbox(ctx); return err })
}

// WorkflowHandoff previews what moving an issue to status does under its workflow (blocking; the
// confirm shown before a handoff).
func (s *Store) WorkflowHandoff(ctx context.Context, issueID, status string) (domain.WorkflowHandoff, error) {
	return s.c.WorkflowHandoff(ctx, issueID, status)
}
