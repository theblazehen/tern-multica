package store

import (
	"encoding/json"
	"slices"
	"time"

	"github.com/theblazehen/tern-multica/internal/api"
	"github.com/theblazehen/tern-multica/internal/domain"
)

// consume applies realtime events (live /ws or the fixture bus) to the cache.
func (s *Store) consume(src api.EventSource) {
	connectedOnce := false
	for {
		select {
		case <-s.ctx.Done():
			return
		case ev, ok := <-src.Events():
			if !ok {
				return
			}
			switch ev.Type {
			case api.ConnConnected:
				if s.replay == nil {
					s.setMode("realtime", "connected")
				}
				if connectedOnce || ev.Error != "" {
					s.InvalidateAll() // the server replays nothing after a reconnect
				}
				connectedOnce = true
				continue
			case api.ConnDisconnected:
				s.setMode("realtime (reconnecting)", ev.Error)
				continue
			}
			s.Apply(ev)
		}
	}
}

// Apply folds one server event into the cache: direct writes where the payload carries the new
// state (issue:updated, labels, properties, task messages), invalidation otherwise.
func (s *Store) Apply(ev api.Event) {
	refs := ev.Refs()
	switch ev.Type {
	case api.EvIssueCreated, api.EvIssueUpdated:
		var p api.IssueChange
		if ev.Decode(&p) == nil && p.Issue != nil && p.Issue.ID != "" {
			s.putIssue(*p.Issue)
			s.Invalidate(api.KindTimeline, p.Issue.ID)
			if p.StatusChanged || p.ParentChanged {
				s.Invalidate(api.KindIssue, "") // child progress etc.
			}
			return
		}
		if refs.IssueID != "" {
			s.Invalidate(api.KindIssue, refs.IssueID)
			go s.refreshIssues(false)
		}
	case api.EvIssueDeleted:
		if refs.IssueID != "" {
			s.removeIssue(refs.IssueID)
		}
	case api.EvIssueLabelsChanged:
		var p struct {
			IssueID       string         `json:"issue_id"`
			Labels        []domain.Label `json:"labels"`
			IssueRevision int64          `json:"issue_revision"`
		}
		if ev.Decode(&p) == nil {
			if v, ok := s.cachedIssue(p.IssueID); ok {
				labels := p.Labels
				v.Labels = &labels
				if p.IssueRevision > v.Revision {
					v.Revision = p.IssueRevision
				}
				s.putIssue(v)
			}
		}
	case api.EvIssuePropsChanged:
		var p struct {
			IssueID    string                     `json:"issue_id"`
			Properties map[string]json.RawMessage `json:"properties"`
		}
		if ev.Decode(&p) == nil {
			if v, ok := s.cachedIssue(p.IssueID); ok {
				v.Properties = p.Properties
				s.putIssue(v)
			}
		}
	case api.EvIssueUnreadChanged:
		s.Invalidate(KindUnread, "")
	case api.EvSubscriberAdded, api.EvSubscriberRemoved:
		s.Invalidate(KindSubscribed, "")
	case api.EvCommentCreated, api.EvCommentUpdated, api.EvCommentDeleted, api.EvCommentResolved, api.EvCommentUnresolved,
		api.EvReactionAdded, api.EvReactionRemoved:
		if refs.IssueID != "" {
			s.Invalidate(api.KindComment, refs.IssueID)
			s.Invalidate(api.KindTimeline, refs.IssueID)
			s.touchActivity(refs.IssueID)
		}
	case api.EvActivityCreated:
		s.Invalidate(api.KindTimeline, refs.IssueID)
	case api.EvTaskMessage:
		var m domain.TaskMessage
		if ev.Decode(&m) == nil && m.TaskID != "" {
			update(s, "taskmsgs:"+m.TaskID, func(ms []domain.TaskMessage) []domain.TaskMessage {
				i, found := slices.BinarySearchFunc(ms, m.Seq, func(x domain.TaskMessage, seq int) int { return x.Seq - seq })
				out := slices.Clone(ms)
				if found {
					out[i] = m
					return out
				}
				return slices.Insert(out, i, m)
			})
		}
	case api.EvTaskProgress:
		// progress summaries are shown from the task row; nothing cached to patch
		s.notify(Change{Kind: api.KindTask, IDs: []string{refs.TaskID}})
	default:
		if ev.Kind() == api.KindTask {
			s.Invalidate(KindTaskSnap, "")
			if refs.IssueID != "" {
				s.Invalidate(api.KindTask, refs.IssueID)
			}
			if refs.TaskID != "" {
				s.Invalidate(api.KindTask, refs.TaskID)
			}
			if refs.ChatSessionID != "" {
				s.Invalidate(api.KindChat, refs.ChatSessionID)
			}
			return
		}
		switch ev.Kind() {
		case api.KindInbox:
			s.Invalidate(api.KindInbox, "")
		case api.KindChat:
			s.Invalidate(api.KindChat, "")
			if refs.ChatSessionID != "" {
				s.Invalidate(api.KindChat, refs.ChatSessionID)
			}
		case api.KindAutopilot:
			s.Invalidate(api.KindAutopilot, "")
			if refs.AutopilotID != "" {
				s.Invalidate(api.KindAutopilot, refs.AutopilotID)
			}
		case api.KindPin:
			s.Invalidate(api.KindPin, "")
		case api.KindView:
			s.Invalidate(api.KindView, "")
		case api.KindLabel:
			s.Invalidate(api.KindLabel, "")
		case api.KindProperty:
			s.Invalidate(api.KindProperty, "")
		case api.KindStatus:
			s.Invalidate(api.KindStatus, "")
		case api.KindProject:
			s.Invalidate(api.KindProject, "")
		case api.KindMember:
			s.Invalidate(api.KindMember, "")
		case api.KindAgent:
			s.Invalidate(api.KindAgent, "")
		case api.KindSquad:
			s.Invalidate(api.KindSquad, "")
		case api.KindRuntime:
			s.Invalidate(api.KindRuntime, "")
		case api.KindWorkspace:
			s.Invalidate(api.KindWorkspace, "")
		case api.KindPR:
			s.Invalidate(api.KindPR, refs.IssueID)
		}
	}
}

// touchActivity bumps an issue's last_activity_at locally (lists sorted by activity reorder).
func (s *Store) touchActivity(issueID string) {
	if v, ok := s.cachedIssue(issueID); ok {
		v.LastActivityAt = domain.Time{Time: s.now().UTC()}
		s.putIssue(v)
	}
}

// StartPolling refreshes on a timer instead of realtime: the newest-updated issue page every
// tick (full reload when the count changes), the task snapshot, and recently read
// inbox/chat/run entries. Used when /ws is unavailable (agent task tokens) or failed.
func (s *Store) StartPolling() { s.startPolling("") }

func (s *Store) startPolling(note string) {
	s.mu.Lock()
	if s.mode == "polling" {
		s.mu.Unlock()
		return
	}
	s.mu.Unlock()
	s.setMode("polling", note)
	go func() {
		t := time.NewTicker(s.poll)
		defer t.Stop()
		for {
			select {
			case <-s.ctx.Done():
				return
			case <-t.C:
				s.refreshIssues(false)
				for _, k := range []api.Kind{KindTaskSnap, api.KindTask, api.KindInbox, api.KindChat, api.KindComment, api.KindTimeline, api.KindAutopilot, KindUnread} {
					s.Invalidate(k, "")
				}
			}
		}
	}()
}
