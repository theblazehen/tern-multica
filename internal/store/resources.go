package store

import (
	"context"
	"slices"

	"github.com/theblazehen/tern-multica/internal/api"
	"github.com/theblazehen/tern-multica/internal/domain"
)

// Non-api kinds for resources without a realtime prefix of their own.
const (
	KindMe         api.Kind = "me"
	KindTaskSnap   api.Kind = "task_snapshot"
	KindUnread     api.Kind = "issue_unread"
	KindSubscribed api.Kind = "subscribed"
)

// Every accessor returns the cached value and its State, loading lazily in the background and
// emitting a Change when the value arrives or changes.

// Me is the authenticated user (the agent user under an agent token).
func (s *Store) Me() (domain.User, State) {
	return get(s, "me", KindMe, "", s.c.Me)
}

// Workspace is the current workspace (issue_prefix, name).
func (s *Store) Workspace() (domain.Workspace, State) {
	return get(s, "workspace", api.KindWorkspace, "", s.c.Workspace)
}

// Members are the workspace members (Member.UserID is what assignee_id references).
func (s *Store) Members() ([]domain.Member, State) {
	return get(s, "members", api.KindMember, "", s.c.Members)
}

// Agents are the workspace agents.
func (s *Store) Agents() ([]domain.Agent, State) {
	return get(s, "agents", api.KindAgent, "", s.c.Agents)
}

// Squads are the workspace squads.
func (s *Store) Squads() ([]domain.Squad, State) {
	return get(s, "squads", api.KindSquad, "", s.c.Squads)
}

// Runtimes are the agent runtimes.
func (s *Store) Runtimes() ([]domain.Runtime, State) {
	return get(s, "runtimes", api.KindRuntime, "", s.c.Runtimes)
}

// Statuses is the status catalog in board order.
func (s *Store) Statuses() ([]domain.IssueStatus, State) {
	return get(s, "statuses", api.KindStatus, "", func(ctx context.Context) ([]domain.IssueStatus, error) {
		l, err := s.c.IssueStatuses(ctx, false)
		return l.Statuses, err
	})
}

// Workflows are the issue workflows (allowed statuses per project).
func (s *Store) Workflows() ([]domain.Workflow, State) {
	return get(s, "workflows", api.KindStatus, "", s.c.Workflows)
}

// Labels are the issue labels.
func (s *Store) Labels() ([]domain.Label, State) {
	return get(s, "labels", api.KindLabel, "", s.c.ListLabels)
}

// Properties are the active custom property definitions.
func (s *Store) Properties() ([]domain.PropertyDef, State) {
	return get(s, "properties", api.KindProperty, "", func(ctx context.Context) ([]domain.PropertyDef, error) {
		return s.c.ListProperties(ctx, false)
	})
}

// Projects are all non-archived projects.
func (s *Store) Projects() ([]domain.Project, State) {
	return get(s, "projects", api.KindProject, "", func(ctx context.Context) ([]domain.Project, error) {
		l, err := s.c.Projects(ctx, api.ProjectListParams{})
		return l.Projects, err
	})
}

// TaskSnapshot is every active task plus each agent's latest finished one.
func (s *Store) TaskSnapshot() ([]domain.Task, State) {
	return get(s, "tasksnap", KindTaskSnap, "", s.c.AgentTaskSnapshot)
}

// UnreadIssueIDs are the viewer's unread issues.
func (s *Store) UnreadIssueIDs() ([]string, State) {
	return get(s, "unread", KindUnread, "", s.c.UnreadIssueIDs)
}

// SubscribedIssueIDs are the issues the viewer is subscribed to.
func (s *Store) SubscribedIssueIDs() ([]string, State) {
	return get(s, "subscribed", KindSubscribed, "", s.c.SubscribedIssueIDs)
}

// ChildProgress maps parent issue id → {total, done}.
func (s *Store) ChildProgress() ([]domain.ChildProgress, State) {
	return get(s, "childprogress", api.KindIssue, "", s.c.ChildProgress)
}

// Views are the saved issue views visible to the viewer.
func (s *Store) Views() ([]domain.IssueView, State) {
	return get(s, "views", api.KindView, "", func(ctx context.Context) ([]domain.IssueView, error) {
		return s.c.IssueViews(ctx, "all", "")
	})
}

// ServerPins are the viewer's Multica sidebar pins (not the per-window PinStore).
func (s *Store) ServerPins() ([]domain.Pin, State) {
	return get(s, "pins", api.KindPin, "", s.c.Pins)
}

// Inbox is the active inbox (human tokens only; agent tokens get an api.IsHumanOnly error).
func (s *Store) Inbox() ([]domain.InboxItem, State) {
	return get(s, "inbox", api.KindInbox, "", s.c.Inbox)
}

// InboxUnread is the unread inbox count.
func (s *Store) InboxUnread() (int64, State) {
	return get(s, "inboxcount", api.KindInbox, "", s.c.InboxUnreadCount)
}

// InboxSnoozed lists snoozed issue groups.
func (s *Store) InboxSnoozed() ([]domain.SnoozedItem, State) {
	return get(s, "inboxsnoozed", api.KindInbox, "", s.c.InboxSnoozed)
}

// InboxArchived is the first page of archived items.
func (s *Store) InboxArchived() (domain.InboxPage, State) {
	return get(s, "inboxarchived", api.KindInbox, "", func(ctx context.Context) (domain.InboxPage, error) {
		return s.c.InboxArchived(ctx, 50, "")
	})
}

// ChatSessions are the viewer's chat sessions (archived included), pinned first then newest.
func (s *Store) ChatSessions() ([]domain.ChatSession, State) {
	return get(s, "chatsessions", api.KindChat, "", func(ctx context.Context) ([]domain.ChatSession, error) {
		l, err := s.c.ChatSessions(ctx, true)
		slices.SortStableFunc(l, func(a, b domain.ChatSession) int {
			if a.Pinned != b.Pinned {
				if a.Pinned {
					return -1
				}
				return 1
			}
			return b.UpdatedAt.Compare(a.UpdatedAt.Time)
		})
		return l, err
	})
}

// ChatMessages is one session's history (chronological).
func (s *Store) ChatMessages(sessionID string) ([]domain.ChatMessage, State) {
	return get(s, "chatmsgs:"+sessionID, api.KindChat, sessionID, func(ctx context.Context) ([]domain.ChatMessage, error) {
		return s.c.ChatMessages(ctx, sessionID)
	})
}

// Autopilots lists every autopilot.
func (s *Store) Autopilots() ([]domain.Autopilot, State) {
	return get(s, "autopilots", api.KindAutopilot, "", func(ctx context.Context) ([]domain.Autopilot, error) {
		return s.c.Autopilots(ctx, "")
	})
}

// Autopilot is one autopilot with its triggers.
func (s *Store) Autopilot(id string) (domain.AutopilotDetail, State) {
	return get(s, "autopilot:"+id, api.KindAutopilot, id, func(ctx context.Context) (domain.AutopilotDetail, error) {
		return s.c.Autopilot(ctx, id)
	})
}

// AutopilotRuns is an autopilot's run history (newest first, 50).
func (s *Store) AutopilotRuns(id string) ([]domain.AutopilotRun, State) {
	return get(s, "apruns:"+id, api.KindAutopilot, id, func(ctx context.Context) ([]domain.AutopilotRun, error) {
		l, err := s.c.AutopilotRuns(ctx, id, 50, 0)
		return l.Runs, err
	})
}

// ---- per-issue detail ----

// Comments are an issue's comments (oldest first; threads via ParentID).
func (s *Store) Comments(issueID string) ([]domain.Comment, State) {
	return get(s, "comments:"+issueID, api.KindComment, issueID, func(ctx context.Context) ([]domain.Comment, error) {
		return s.c.ListComments(ctx, issueID, api.CommentListOptions{})
	})
}

// Timeline is an issue's merged comments + activity (oldest first).
func (s *Store) Timeline(issueID string) ([]domain.TimelineEntry, State) {
	return get(s, "timeline:"+issueID, api.KindTimeline, issueID, func(ctx context.Context) ([]domain.TimelineEntry, error) {
		return s.c.Timeline(ctx, issueID)
	})
}

// Children are an issue's sub-issues, computed from the cached set when it is loaded.
func (s *Store) Children(issueID string) ([]domain.Issue, State) {
	if _, st := s.Issues(); st.Loaded {
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.issues.children(issueID), st
	}
	return get(s, "children:"+issueID, api.KindIssue, issueID, func(ctx context.Context) ([]domain.Issue, error) {
		return s.c.ListChildren(ctx, issueID)
	})
}

// TaskRuns are an issue's agent runs (newest first, read-only).
func (s *Store) TaskRuns(issueID string) ([]domain.Task, State) {
	return get(s, "runs:"+issueID, api.KindTask, issueID, func(ctx context.Context) ([]domain.Task, error) {
		return s.c.TaskRuns(ctx, issueID, "")
	})
}

// TaskMessages is a run's transcript (merged by seq as task:message events arrive).
func (s *Store) TaskMessages(taskID string) ([]domain.TaskMessage, State) {
	return get(s, "taskmsgs:"+taskID, api.KindTask, taskID, func(ctx context.Context) ([]domain.TaskMessage, error) {
		return s.c.TaskMessages(ctx, taskID, 0)
	})
}

// Attachments are an issue's files (issue + comments).
func (s *Store) Attachments(issueID string) ([]domain.Attachment, State) {
	return get(s, "attachments:"+issueID, api.KindIssue, issueID, func(ctx context.Context) ([]domain.Attachment, error) {
		return s.c.ListAttachments(ctx, issueID)
	})
}

// PullRequests are an issue's linked PRs.
func (s *Store) PullRequests(issueID string) (domain.IssuePullRequests, State) {
	return get(s, "prs:"+issueID, api.KindPR, issueID, func(ctx context.Context) (domain.IssuePullRequests, error) {
		return s.c.IssuePullRequests(ctx, issueID)
	})
}

// Usage is an issue's token/cost usage.
func (s *Store) Usage(issueID string) (domain.Usage, State) {
	return get(s, "usage:"+issueID, api.KindTask, issueID, func(ctx context.Context) (domain.Usage, error) {
		return s.c.IssueUsage(ctx, issueID)
	})
}

// Search runs the server search (blocking; not cached).
func (s *Store) Search(ctx context.Context, q string, includeClosed bool) ([]domain.SearchResult, error) {
	return s.c.SearchIssues(ctx, q, 20, 0, includeClosed, "")
}
