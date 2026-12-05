package api

import (
	"encoding/json"
	"strings"

	"github.com/theblazehen/tern-multica/internal/domain"
)

// Event is one server frame from /ws ({type, payload, actor_id, actor_type[, event_id]}), or a
// synthetic connection-state event (Type ConnConnected/ConnDisconnected) emitted by the client.
// Payload shapes per type are documented in docs/realtime.md.
type Event struct {
	Type      string          `json:"type"`
	Payload   json.RawMessage `json:"payload,omitempty"`
	ActorID   string          `json:"actor_id,omitempty"`
	ActorType string          `json:"actor_type,omitempty"`
	EventID   string          `json:"event_id,omitempty"`
	// Error/Code are set only on the auth-failure frame (which has no type).
	Error string `json:"error,omitempty"`
	Code  string `json:"code,omitempty"`
}

// Synthetic connection events. After ConnConnected following a disconnect, the server has
// replayed nothing: consumers must refetch (the web client invalidates every workspace query).
const (
	ConnConnected    = "rt:connected"
	ConnDisconnected = "rt:disconnected"
)

// Server event types the companion reacts to (server/pkg/protocol/events.go).
const (
	EvIssueCreated          = "issue:created"
	EvIssueUpdated          = "issue:updated"
	EvIssueDeleted          = "issue:deleted"
	EvIssueLabelsChanged    = "issue_labels:changed"
	EvIssuePropsChanged     = "issue_properties:changed"
	EvIssueMetadataChanged  = "issue_metadata:changed"
	EvIssueAttachChanged    = "issue_attachments:changed"
	EvIssueReactionAdded    = "issue_reaction:added"
	EvIssueReactionRemoved  = "issue_reaction:removed"
	EvIssueUnreadChanged    = "issue_unread:changed"
	EvActivityCreated       = "activity:created"
	EvCommentCreated        = "comment:created"
	EvCommentUpdated        = "comment:updated"
	EvCommentDeleted        = "comment:deleted"
	EvCommentResolved       = "comment:resolved"
	EvCommentUnresolved     = "comment:unresolved"
	EvReactionAdded         = "reaction:added"
	EvReactionRemoved       = "reaction:removed"
	EvTaskQueued            = "task:queued"
	EvTaskDispatch          = "task:dispatch"
	EvTaskRunning           = "task:running"
	EvTaskCompleted         = "task:completed"
	EvTaskFailed            = "task:failed"
	EvTaskCancelled         = "task:cancelled"
	EvTaskProgress          = "task:progress"
	EvTaskMessage           = "task:message"
	EvTaskUsage             = "task:usage"
	EvInboxNew              = "inbox:new"
	EvInboxRead             = "inbox:read"
	EvInboxUnread           = "inbox:unread"
	EvInboxArchived         = "inbox:archived"
	EvInboxUnarchived       = "inbox:unarchived"
	EvInboxDeleted          = "inbox:deleted"
	EvInboxBatchRead        = "inbox:batch-read"
	EvInboxBatchArchived    = "inbox:batch-archived"
	EvInboxSnoozed          = "inbox:snoozed"
	EvInboxUnsnoozed        = "inbox:unsnoozed"
	EvChatMessage           = "chat:message"
	EvChatDone              = "chat:done"
	EvChatSessionCreated    = "chat:session_created"
	EvChatSessionUpdated    = "chat:session_updated"
	EvChatSessionDeleted    = "chat:session_deleted"
	EvChatSessionRead       = "chat:session_read"
	EvAutopilotCreated      = "autopilot:created"
	EvAutopilotUpdated      = "autopilot:updated"
	EvAutopilotDeleted      = "autopilot:deleted"
	EvAutopilotRunStart     = "autopilot:run_start"
	EvAutopilotRunDone      = "autopilot:run_done"
	EvPinCreated            = "pin:created"
	EvPinDeleted            = "pin:deleted"
	EvPinReordered          = "pin:reordered"
	EvIssueViewChanged      = "issue_view:changed"
	EvLabelCreated          = "label:created"
	EvLabelUpdated          = "label:updated"
	EvLabelDeleted          = "label:deleted"
	EvPropertyCreated       = "property:created"
	EvPropertyUpdated       = "property:updated"
	EvIssueStatusChanged    = "issue_status:changed"
	EvIssueWorkflowChanged  = "issue_workflow:changed"
	EvProjectCreated        = "project:created"
	EvProjectUpdated        = "project:updated"
	EvProjectDeleted        = "project:deleted"
	EvMemberAdded           = "member:added"
	EvMemberUpdated         = "member:updated"
	EvMemberRemoved         = "member:removed"
	EvAgentStatus           = "agent:status"
	EvSquadUpdated          = "squad:updated"
	EvPullRequestUpdated    = "pull_request:updated"
	EvSubscriberAdded       = "subscriber:added"
	EvSubscriberRemoved     = "subscriber:removed"
	EvWorkspaceUpdated      = "workspace:updated"
	EvDaemonRegister        = "daemon:register"
	EvIssueViewPrefChanged  = "issue_view_preference:changed"
	EvChatQuickActions      = "chat:quick_actions"
	EvChatCancelFinalized   = "chat:cancel_finalized"
	EvChatWakeupChanged     = "chat:wakeup_changed"
	EvTaskWaitingLocalDir   = "task:waiting_local_directory"
	EvTaskCoalesced         = "task:coalesced"
	EvEnvironmentChanged    = "environment:changed"
	EvChatReplyNotification = "chat:reply_notification"
)

// Kind is the coarse resource an event touches.
type Kind string

const (
	KindIssue     Kind = "issue"
	KindComment   Kind = "comment"
	KindTimeline  Kind = "timeline"
	KindTask      Kind = "task"
	KindInbox     Kind = "inbox"
	KindChat      Kind = "chat"
	KindAutopilot Kind = "autopilot"
	KindPin       Kind = "pin"
	KindView      Kind = "view"
	KindLabel     Kind = "label"
	KindProperty  Kind = "property"
	KindStatus    Kind = "status" // issue statuses + workflows
	KindProject   Kind = "project"
	KindMember    Kind = "member"
	KindAgent     Kind = "agent"
	KindSquad     Kind = "squad"
	KindRuntime   Kind = "runtime"
	KindWorkspace Kind = "workspace"
	KindPR        Kind = "pull_request"
	KindConn      Kind = "connection"
	KindOther     Kind = "other"
)

// Kind classifies the event by its type prefix.
func (e Event) Kind() Kind {
	if e.Type == ConnConnected || e.Type == ConnDisconnected {
		return KindConn
	}
	prefix, _, _ := strings.Cut(e.Type, ":")
	switch prefix {
	case "issue", "issue_labels", "issue_properties", "issue_metadata", "issue_attachments", "issue_reaction", "issue_unread", "subscriber", "environment":
		return KindIssue
	case "comment", "reaction":
		return KindComment
	case "activity":
		return KindTimeline
	case "task":
		return KindTask
	case "inbox":
		return KindInbox
	case "chat":
		return KindChat
	case "autopilot":
		return KindAutopilot
	case "pin":
		return KindPin
	case "issue_view", "issue_view_preference":
		return KindView
	case "label":
		return KindLabel
	case "property":
		return KindProperty
	case "issue_status", "issue_workflow":
		return KindStatus
	case "project", "project_resource":
		return KindProject
	case "member", "invitation":
		return KindMember
	case "agent", "skill":
		return KindAgent
	case "squad":
		return KindSquad
	case "daemon":
		return KindRuntime
	case "workspace":
		return KindWorkspace
	case "pull_request":
		return KindPR
	}
	return KindOther
}

// Refs are the resource ids an event mentions (any may be empty).
type Refs struct {
	IssueID       string
	CommentID     string
	TaskID        string
	ChatSessionID string
	AutopilotID   string
	InboxItemID   string
	ProjectID     string
	ViewID        string
	LabelID       string
	AgentID       string
	RecipientID   string
	WorkspaceID   string
}

type idOnly struct {
	ID            string `json:"id"`
	IssueID       string `json:"issue_id"`
	ChatSessionID string `json:"chat_session_id"`
	AutopilotID   string `json:"autopilot_id"`
	RecipientID   string `json:"recipient_id"`
	WorkspaceID   string `json:"workspace_id"`
	ProjectID     string `json:"project_id"`
	AgentID       string `json:"agent_id"`
}

type refPayload struct {
	IssueID       string  `json:"issue_id"`
	CommentID     string  `json:"comment_id"`
	TaskID        string  `json:"task_id"`
	ChatSessionID string  `json:"chat_session_id"`
	AutopilotID   string  `json:"autopilot_id"`
	ItemID        string  `json:"item_id"`
	ProjectID     *string `json:"project_id"`
	ViewID        string  `json:"view_id"`
	LabelID       string  `json:"label_id"`
	AgentID       string  `json:"agent_id"`
	RecipientID   string  `json:"recipient_id"`
	WorkspaceID   string  `json:"workspace_id"`
	Issue         *idOnly `json:"issue"`
	Comment       *idOnly `json:"comment"`
	Item          *idOnly `json:"item"`
	Autopilot     *idOnly `json:"autopilot"`
	Project       *idOnly `json:"project"`
	Label         *idOnly `json:"label"`
	Agent         *idOnly `json:"agent"`
	Reaction      *idOnly `json:"reaction"`
	Entry         *idOnly `json:"entry"`
}

// Refs extracts the ids an event payload carries, whatever its shape.
func (e Event) Refs() Refs {
	var p refPayload
	if len(e.Payload) == 0 || json.Unmarshal(e.Payload, &p) != nil {
		return Refs{}
	}
	r := Refs{IssueID: p.IssueID, CommentID: p.CommentID, TaskID: p.TaskID, ChatSessionID: p.ChatSessionID,
		AutopilotID: p.AutopilotID, InboxItemID: p.ItemID, ViewID: p.ViewID, LabelID: p.LabelID,
		AgentID: p.AgentID, RecipientID: p.RecipientID, WorkspaceID: p.WorkspaceID}
	if p.ProjectID != nil {
		r.ProjectID = *p.ProjectID
	}
	first := func(dst *string, vals ...string) {
		if *dst != "" {
			return
		}
		for _, v := range vals {
			if v != "" {
				*dst = v
				return
			}
		}
	}
	if p.Issue != nil {
		first(&r.IssueID, p.Issue.ID)
		first(&r.ProjectID, p.Issue.ProjectID)
	}
	if p.Comment != nil {
		first(&r.CommentID, p.Comment.ID)
		first(&r.IssueID, p.Comment.IssueID)
	}
	if p.Reaction != nil {
		first(&r.IssueID, p.Reaction.IssueID)
	}
	if p.Item != nil {
		first(&r.InboxItemID, p.Item.ID)
		first(&r.IssueID, p.Item.IssueID)
		first(&r.RecipientID, p.Item.RecipientID)
	}
	if p.Autopilot != nil {
		first(&r.AutopilotID, p.Autopilot.ID)
	}
	if p.Project != nil {
		first(&r.ProjectID, p.Project.ID)
	}
	if p.Label != nil {
		first(&r.LabelID, p.Label.ID)
	}
	if p.Agent != nil {
		first(&r.AgentID, p.Agent.ID)
	}
	return r
}

// IssueChange is the issue:updated / issue:created payload.
type IssueChange struct {
	Issue           *domain.Issue `json:"issue"`
	IssueID         string        `json:"issue_id"`
	StatusChanged   bool          `json:"status_changed"`
	AssigneeChanged bool          `json:"assignee_changed"`
	PriorityChanged bool          `json:"priority_changed"`
	ProjectChanged  bool          `json:"project_changed"`
	ParentChanged   bool          `json:"parent_changed"`
	StageChanged    bool          `json:"stage_changed"`
	BlockersChanged bool          `json:"blockers_changed"`
	TitleChanged    bool          `json:"title_changed"`
	PrevStatus      string        `json:"prev_status"`
	PrevAssigneeID  *string       `json:"prev_assignee_id"`
}

// CommentChange is comment:created|updated|resolved|unresolved ({comment}) or comment:deleted
// ({comment_id, issue_id}).
type CommentChange struct {
	Comment       *domain.Comment `json:"comment"`
	CommentID     string          `json:"comment_id"`
	IssueID       string          `json:"issue_id"`
	IssueRevision *int64          `json:"issue_revision"`
}

// TaskStatus is the task lifecycle payload (task:queued|running|completed|failed|cancelled|dispatch).
type TaskStatus struct {
	TaskID        string `json:"task_id"`
	AgentID       string `json:"agent_id"`
	IssueID       string `json:"issue_id"`
	RuntimeID     string `json:"runtime_id"`
	Status        string `json:"status"`
	ChatSessionID string `json:"chat_session_id"`
	FailureReason string `json:"failure_reason"`
	RetryPending  bool   `json:"retry_pending"`
}

// TaskProgress is task:progress.
type TaskProgress struct {
	TaskID  string `json:"task_id"`
	Summary string `json:"summary"`
	Step    int    `json:"step"`
	Total   int    `json:"total"`
}

// InboxChange covers inbox:* payloads ({item} for new/snoozed-new, ids otherwise).
type InboxChange struct {
	Item         *domain.InboxItem `json:"item"`
	ItemID       string            `json:"item_id"`
	IssueID      *string           `json:"issue_id"`
	RecipientID  string            `json:"recipient_id"`
	Count        int               `json:"count"`
	SnoozedUntil domain.Time       `json:"snoozed_until"`
}

// ChatChange covers chat:message / chat:done / chat:session_* payloads.
type ChatChange struct {
	ChatSessionID string      `json:"chat_session_id"`
	MessageID     string      `json:"message_id"`
	Role          string      `json:"role"`
	Content       string      `json:"content"`
	TaskID        string      `json:"task_id"`
	Title         string      `json:"title"`
	MessageKind   string      `json:"message_kind"`
	CreatedAt     domain.Time `json:"created_at"`
	ElapsedMS     int64       `json:"elapsed_ms"`
}

// AutopilotChange covers autopilot:* payloads.
type AutopilotChange struct {
	Autopilot   *domain.Autopilot `json:"autopilot"`
	AutopilotID string            `json:"autopilot_id"`
	RunID       string            `json:"run_id"`
	Source      string            `json:"source"`
	Status      string            `json:"status"`
	Action      string            `json:"action"`
}

// Decode unmarshals the payload into v (one of the *Change types, domain.TaskMessage, ...).
func (e Event) Decode(v any) error { return json.Unmarshal(e.Payload, v) }

// NewEvent builds an event with a JSON-encoded payload (fixtures and tests use this).
func NewEvent(typ string, payload any) Event {
	b, _ := json.Marshal(payload)
	return Event{Type: typ, Payload: b, ActorType: "member"}
}

// EventSource is anything that streams realtime events: *Realtime (live /ws) or the fixture
// replay's in-memory bus.
type EventSource interface {
	Events() <-chan Event
}
