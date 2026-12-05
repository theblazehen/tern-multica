package home

import (
	"slices"
	"strings"
	"time"

	"github.com/theblazehen/tern-multica/internal/domain"
	"github.com/theblazehen/tern-multica/internal/store/query"
	"github.com/theblazehen/tern-multica/internal/view/inbox"
	"github.com/theblazehen/tern-multica/internal/view/window"
)

// Pure derivations behind the Home tiles: no store, no UI, so the rules are testable.

// createdByMe is the web's "created" relation: the viewer created or requested the issue.
func createdByMe(is *domain.Issue, q *query.Context) bool {
	if q == nil || q.Me == "" {
		return false
	}
	return (is.CreatorType == domain.ActorMember && is.CreatorID == q.Me) || (is.RequesterID != nil && *is.RequesterID == q.Me)
}

// needsYou is what waits on the viewer: open issues in review or blocked that are theirs (assigned to
// them or their agents) or that they created. Order is left to the caller (oldest in status first).
func needsYou(all []domain.Issue, q *query.Context) []*domain.Issue {
	var out []*domain.Issue
	for i := range all {
		is := &all[i]
		c := is.Category()
		if c != domain.CategoryInReview && c != domain.CategoryBlocked {
			continue
		}
		if window.Mine(is, q) || createdByMe(is, q) {
			out = append(out, is)
		}
	}
	return out
}

// oldestFirst orders issues by the time they entered their status (since), oldest first; ties by
// identifier so the order is stable across renders.
func oldestFirst(xs []*domain.Issue, since func(*domain.Issue) time.Time) {
	slices.SortStableFunc(xs, func(a, b *domain.Issue) int {
		if c := since(a).Compare(since(b)); c != 0 {
			return c
		}
		return a.Number - b.Number
	})
}

// inProgress is the viewer's started work (assigned to them or their agents, status in progress), most
// recently updated first. When they have none it falls back to everything in progress in the
// workspace and says so (an agent token's user, a quiet week): mine reports which list it is.
func inProgress(all []domain.Issue, q *query.Context) (xs []*domain.Issue, mine bool) {
	var ws []*domain.Issue
	for i := range all {
		is := &all[i]
		if is.Category() != domain.CategoryInProgress {
			continue
		}
		if window.Mine(is, q) {
			xs = append(xs, is)
		}
		ws = append(ws, is)
	}
	newest := func(s []*domain.Issue) {
		slices.SortStableFunc(s, func(a, b *domain.Issue) int { return b.UpdatedAt.Compare(a.UpdatedAt.Time) })
	}
	if len(xs) > 0 {
		newest(xs)
		return xs, true
	}
	newest(ws)
	return ws, false
}

// recent is the workspace's most recently updated issues, newest first.
func recent(all []domain.Issue) []*domain.Issue {
	out := make([]*domain.Issue, 0, len(all))
	for i := range all {
		out = append(out, &all[i])
	}
	slices.SortStableFunc(out, func(a, b *domain.Issue) int { return b.UpdatedAt.Compare(a.UpdatedAt.Time) })
	return out
}

// unreadFirst moves the inbox's issue rows with anything unread ahead of the read ones, keeping the
// inbox's own newest-first order within each part (Home shows the top five).
func unreadFirst(rows []inbox.Row) []inbox.Row {
	out := slices.Clone(rows)
	slices.SortStableFunc(out, func(a, b inbox.Row) int {
		switch ua, ub := a.Unread(), b.Unread(); {
		case ua && !ub:
			return -1
		case ub && !ua:
			return 1
		}
		return 0
	})
	return out
}

// chatActivity is when a session last moved: its last message, else its update.
func chatActivity(s *domain.ChatSession) time.Time {
	if s.LastMessage != nil && !s.LastMessage.CreatedAt.IsZero() {
		return s.LastMessage.CreatedAt.Time
	}
	return s.UpdatedAt.Time
}

// chatUnread is the active sessions with unread replies, newest first, and the active session count.
func chatUnread(sessions []domain.ChatSession) (unread []domain.ChatSession, active int) {
	for _, s := range sessions {
		if s.Status == "archived" {
			continue
		}
		active++
		if s.HasUnread {
			unread = append(unread, s)
		}
	}
	slices.SortStableFunc(unread, func(a, b domain.ChatSession) int { return chatActivity(&b).Compare(chatActivity(&a)) })
	return unread, active
}

// nextRuns is the active autopilots that have a next scheduled run, soonest first, and the number of
// active autopilots.
func nextRuns(aps []domain.Autopilot) (out []domain.Autopilot, active int) {
	for _, a := range aps {
		if a.Status != "active" {
			continue
		}
		active++
		if !a.NextRunAt.IsZero() {
			out = append(out, a)
		}
	}
	slices.SortStableFunc(out, func(a, b domain.Autopilot) int { return a.NextRunAt.Compare(b.NextRunAt.Time) })
	return out, active
}

// autopilotOrder is the autopilots tile's list: active ones with a scheduled run first (soonest
// first), then active ones that only fire on a webhook/API call, then paused and the rest, by title.
func autopilotOrder(aps []domain.Autopilot) []domain.Autopilot {
	rank := func(a *domain.Autopilot) int {
		switch {
		case a.Status == "active" && !a.NextRunAt.IsZero():
			return 0
		case a.Status == "active":
			return 1
		}
		return 2
	}
	out := slices.Clone(aps)
	slices.SortStableFunc(out, func(a, b domain.Autopilot) int {
		if ra, rb := rank(&a), rank(&b); ra != rb {
			return ra - rb
		}
		if rank(&a) == 0 {
			return a.NextRunAt.Compare(b.NextRunAt.Time)
		}
		return strings.Compare(a.Title, b.Title)
	})
	return out
}

var taskRank = map[string]int{"running": 0, "waiting": 1, "dispatched": 2, "queued": 3}

// liveTasks is the agent work in flight (running, waiting, dispatched, queued), running first, then by
// how long it has been going.
func liveTasks(tasks []domain.Task) []domain.Task {
	var out []domain.Task
	for _, t := range tasks {
		if _, ok := taskRank[t.Status]; ok {
			out = append(out, t)
		}
	}
	slices.SortStableFunc(out, func(a, b domain.Task) int {
		if ra, rb := taskRank[a.Status], taskRank[b.Status]; ra != rb {
			return ra - rb
		}
		return taskStart(&a).Compare(taskStart(&b))
	})
	return out
}

func taskStart(t *domain.Task) time.Time {
	for _, x := range []domain.Time{t.StartedAt, t.DispatchedAt, t.CreatedAt} {
		if !x.IsZero() {
			return x.Time
		}
	}
	return time.Time{}
}

// activeProjects is the projects still being worked on (not archived, not completed or cancelled),
// most recently active first.
func activeProjects(ps []domain.Project) []domain.Project {
	var out []domain.Project
	for _, p := range ps {
		if !p.ArchivedAt.IsZero() || p.Status == domain.ProjectCompleted || p.Status == domain.ProjectCancelled {
			continue
		}
		out = append(out, p)
	}
	slices.SortStableFunc(out, func(a, b domain.Project) int { return projectActivity(&b).Compare(projectActivity(&a)) })
	return out
}

func projectActivity(p *domain.Project) time.Time {
	if !p.LastActivityAt.IsZero() {
		return p.LastActivityAt.Time
	}
	return p.UpdatedAt.Time
}
