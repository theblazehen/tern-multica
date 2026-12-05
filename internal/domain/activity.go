package domain

import "encoding/json"

// Attachment is AttachmentResponse. DownloadURL may be a short-lived signed URL; do not persist
// it (use MarkdownURL, or Client.AttachmentDownloadURL for a fresh one).
type Attachment struct {
	ID                    string  `json:"id"`
	WorkspaceID           string  `json:"workspace_id"`
	IssueID               *string `json:"issue_id"`
	CommentID             *string `json:"comment_id"`
	ChatSessionID         *string `json:"chat_session_id"`
	ChatMessageID         *string `json:"chat_message_id"`
	UploaderType          string  `json:"uploader_type"`
	UploaderID            string  `json:"uploader_id"`
	Filename              string  `json:"filename"`
	URL                   string  `json:"url"`
	DownloadURL           string  `json:"download_url"`
	AttachmentDownloadURL string  `json:"attachment_download_url,omitempty"`
	MarkdownURL           string  `json:"markdown_url"`
	ContentType           string  `json:"content_type"`
	SizeBytes             int64   `json:"size_bytes"`
	CreatedAt             Time    `json:"created_at"`
	Width                 *int    `json:"width,omitempty"`
	Height                *int    `json:"height,omitempty"`
	ThumbnailURL          string  `json:"thumbnail_url,omitempty"`
}

// Reaction is a comment reaction (ReactionResponse).
type Reaction struct {
	ID        string `json:"id"`
	CommentID string `json:"comment_id"`
	ActorType string `json:"actor_type"`
	ActorID   string `json:"actor_id"`
	Emoji     string `json:"emoji"`
	CreatedAt Time   `json:"created_at"`
}

// Comment is CommentResponse (GET /api/issues/{id}/comments, bare array, oldest first).
// Threads: ParentID points at the thread root; Resolved* mark a resolved thread.
type Comment struct {
	ID             string       `json:"id"`
	IssueID        string       `json:"issue_id"`
	AuthorType     string       `json:"author_type"`
	AuthorID       string       `json:"author_id"`
	Content        string       `json:"content"`
	Type           string       `json:"type"` // comment|progress_update|status_change|system
	ParentID       *string      `json:"parent_id"`
	CreatedAt      Time         `json:"created_at"`
	UpdatedAt      Time         `json:"updated_at"`
	Revision       int64        `json:"revision"`
	ResolvedAt     Time         `json:"resolved_at"`
	ResolvedByType *string      `json:"resolved_by_type"`
	ResolvedByID   *string      `json:"resolved_by_id"`
	SourceTaskID   *string      `json:"source_task_id,omitempty"`
	DeletedAt      Time         `json:"deleted_at"`
	Reactions      []Reaction   `json:"reactions"`
	Attachments    []Attachment `json:"attachments"`
	ReplyCount     *int         `json:"reply_count,omitempty"`
	QuickActionID  *string      `json:"quick_action_id,omitempty"`
	Synthetic      bool         `json:"synthetic,omitempty"`
}

// Resolved reports a resolved comment.
func (c *Comment) Resolved() bool { return !c.ResolvedAt.IsZero() }

// TimelineEntry is GET /api/issues/{id}/timeline (bare array, oldest first): type "activity"
// (Action + Details) or "comment" (Content etc).
type TimelineEntry struct {
	Type           string          `json:"type"`
	ID             string          `json:"id"`
	ActorType      string          `json:"actor_type"`
	ActorID        string          `json:"actor_id"`
	ActorName      string          `json:"actor_name,omitempty"`
	ActorAvatarURL string          `json:"actor_avatar_url,omitempty"`
	CreatedAt      Time            `json:"created_at"`
	Action         *string         `json:"action,omitempty"`
	Details        json.RawMessage `json:"details,omitempty"`
	Content        *string         `json:"content,omitempty"`
	ParentID       *string         `json:"parent_id,omitempty"`
	UpdatedAt      Time            `json:"updated_at"`
	Revision       int64           `json:"revision,omitempty"`
	CommentType    *string         `json:"comment_type,omitempty"`
	Reactions      []Reaction      `json:"reactions,omitempty"`
	Attachments    []Attachment    `json:"attachments,omitempty"`
	ResolvedAt     Time            `json:"resolved_at"`
	SourceTaskID   *string         `json:"source_task_id,omitempty"`
	DeletedAt      Time            `json:"deleted_at"`
}

// PullRequest is GitHubPullRequestResponse.
type PullRequest struct {
	ID               string   `json:"id"`
	Provider         string   `json:"provider"`
	WorkspaceID      string   `json:"workspace_id"`
	RepoOwner        string   `json:"repo_owner"`
	RepoName         string   `json:"repo_name"`
	Number           int      `json:"number"`
	Title            string   `json:"title"`
	State            string   `json:"state"`
	HTMLURL          string   `json:"html_url"`
	Branch           *string  `json:"branch"`
	AuthorLogin      *string  `json:"author_login"`
	MergedAt         Time     `json:"merged_at"`
	ClosedAt         Time     `json:"closed_at"`
	PRCreatedAt      Time     `json:"pr_created_at"`
	PRUpdatedAt      Time     `json:"pr_updated_at"`
	LinkSource       string   `json:"link_source,omitempty"`
	Mergeable        *string  `json:"mergeable"`
	ChecksConclusion *string  `json:"checks_conclusion"` // passed|failed|pending
	ChecksTotal      int      `json:"checks_total"`
	ChecksPassed     int      `json:"checks_passed"`
	ChecksFailed     int      `json:"checks_failed"`
	ChecksRunning    int      `json:"checks_running"`
	ChecksPending    int      `json:"checks_pending"`
	FailedCheckNames []string `json:"failed_check_names"`
	Additions        int      `json:"additions"`
	Deletions        int      `json:"deletions"`
	ChangedFiles     int      `json:"changed_files"`
	IssueID          string   `json:"issue_id,omitempty"` // workspace-wide summary only
}

// PRAutoComplete is the auto_complete block of GET /api/issues/{id}/pull-requests.
type PRAutoComplete struct {
	State            string   `json:"state"`
	PullRequestIDs   []string `json:"pull_request_ids"`
	IssueDisabled    bool     `json:"issue_disabled"`
	WorkspaceEnabled bool     `json:"workspace_enabled"`
	TargetStatus     string   `json:"target_status"`
}

// IssuePullRequests is GET /api/issues/{id}/pull-requests.
type IssuePullRequests struct {
	PullRequests []PullRequest  `json:"pull_requests"`
	AutoComplete PRAutoComplete `json:"auto_complete"`
}

// Usage is GET /api/issues/{id}/usage. CostUSDTicks is in 1e-10 USD.
type Usage struct {
	TotalInputTokens      int64 `json:"total_input_tokens"`
	TotalOutputTokens     int64 `json:"total_output_tokens"`
	TotalCacheReadTokens  int64 `json:"total_cache_read_tokens"`
	TotalCacheWriteTokens int64 `json:"total_cache_write_tokens"`
	CostUSDTicks          int64 `json:"cost_usd_ticks"`
	TaskCount             int64 `json:"task_count"`
	TerminalTaskCount     int64 `json:"terminal_task_count"`
	MeteredTaskCount      int64 `json:"metered_task_count"`
	UnreportedTaskCount   int64 `json:"unreported_task_count"`
}

// CostUSD converts ticks to dollars.
func (u Usage) CostUSD() float64 { return float64(u.CostUSDTicks) / 1e10 }

// TaskUsage is one entry of Task.Usage.
type TaskUsage struct {
	Provider         string `json:"provider,omitempty"`
	Model            string `json:"model"`
	InputTokens      int64  `json:"input_tokens"`
	OutputTokens     int64  `json:"output_tokens"`
	CacheReadTokens  int64  `json:"cache_read_tokens"`
	CacheWriteTokens int64  `json:"cache_write_tokens"`
	CostUSDTicks     *int64 `json:"cost_usd_ticks,omitempty"`
}

// Person is TaskAttribution.initiator/originator.
type Person struct {
	ID        string `json:"id"`
	Name      string `json:"name,omitempty"`
	Email     string `json:"email,omitempty"`
	AvatarURL string `json:"avatar_url,omitempty"`
}

// TaskAttribution explains who caused a run.
type TaskAttribution struct {
	Source     string  `json:"source"`
	Precise    bool    `json:"precise"`
	Initiator  *Person `json:"initiator,omitempty"`
	Originator *Person `json:"originator,omitempty"`
}

// Task statuses.
const (
	TaskQueued       = "queued"
	TaskDeferred     = "deferred"
	TaskDispatched   = "dispatched"
	TaskRunning      = "running"
	TaskWaitingLocal = "waiting_local_directory"
	TaskCompleted    = "completed"
	TaskFailed       = "failed"
	TaskCancelled    = "cancelled"
)

// Task is AgentTaskResponse: one agent run (GET /api/issues/{id}/task-runs, newest first;
// /api/agent-task-snapshot). Read-only for this app.
type Task struct {
	ID              string           `json:"id"`
	AgentID         string           `json:"agent_id"`
	RuntimeID       string           `json:"runtime_id"`
	IssueID         string           `json:"issue_id"`
	WorkspaceID     string           `json:"workspace_id"`
	Status          string           `json:"status"`
	Priority        int              `json:"priority"`
	DispatchedAt    Time             `json:"dispatched_at"`
	StartedAt       Time             `json:"started_at"`
	CompletedAt     Time             `json:"completed_at"`
	Result          json.RawMessage  `json:"result"`
	Error           *string          `json:"error"`
	FailureReason   string           `json:"failure_reason,omitempty"`
	Attempt         int              `json:"attempt"`
	MaxAttempts     int              `json:"max_attempts"`
	CreatedAt       Time             `json:"created_at"`
	Kind            string           `json:"kind"`
	IssueIdentifier string           `json:"issue_identifier,omitempty"`
	IssueTitle      string           `json:"issue_title,omitempty"`
	TriggerSummary  *string          `json:"trigger_summary,omitempty"`
	ChatSessionID   string           `json:"chat_session_id,omitempty"`
	AutopilotRunID  string           `json:"autopilot_run_id,omitempty"`
	AutopilotID     string           `json:"autopilot_id,omitempty"`
	Attribution     *TaskAttribution `json:"attribution,omitempty"`
	Usage           []TaskUsage      `json:"usage,omitempty"`
	Synthetic       bool             `json:"synthetic,omitempty"`
}

// Active reports a run that is queued or executing.
func (t *Task) Active() bool {
	switch t.Status {
	case TaskQueued, TaskDispatched, TaskRunning, TaskWaitingLocal:
		return true
	}
	return false
}

// ActiveTasks is GET /api/issues/{id}/active-task.
type ActiveTasks struct {
	Tasks []Task `json:"tasks"`
}

// TaskMessage is one transcript entry (GET /api/tasks/{id}/messages; task:message events).
// Type: text|thinking|tool_use|tool_result|error (treat others as opaque).
type TaskMessage struct {
	TaskID          string         `json:"task_id"`
	IssueID         string         `json:"issue_id,omitempty"`
	Seq             int            `json:"seq"`
	Type            string         `json:"type"`
	CallID          string         `json:"call_id,omitempty"`
	Tool            string         `json:"tool,omitempty"`
	Content         string         `json:"content,omitempty"`
	Input           map[string]any `json:"input,omitempty"`
	Output          string         `json:"output,omitempty"`
	OutputTruncated *bool          `json:"output_truncated,omitempty"`
	CreatedAt       Time           `json:"created_at"`
	DetailsHidden   bool           `json:"details_hidden,omitempty"`
}

// WorkingAgent is GET /api/working-agents.
type WorkingAgent struct {
	ID               string   `json:"id"`
	Name             string   `json:"name"`
	AvatarURL        *string  `json:"avatar_url"`
	RunningTaskCount int      `json:"running_task_count"`
	IssueIDs         []string `json:"issue_ids"`
}

// InboxItem is InboxItemResponse (GET /api/inbox, bare array).
type InboxItem struct {
	ID                string          `json:"id"`
	WorkspaceID       string          `json:"workspace_id"`
	RecipientType     string          `json:"recipient_type"`
	RecipientID       string          `json:"recipient_id"`
	Type              string          `json:"type"`
	Severity          string          `json:"severity"`
	IssueID           *string         `json:"issue_id"`
	IssueIdentifier   *string         `json:"issue_identifier"`
	Title             string          `json:"title"`
	Body              *string         `json:"body"`
	Read              bool            `json:"read"`
	Archived          bool            `json:"archived"`
	CreatedAt         Time            `json:"created_at"`
	IssueStatus       *string         `json:"issue_status"`
	IssuePriority     *string         `json:"issue_priority"`
	IssueProjectID    *string         `json:"issue_project_id"`
	IssueAssigneeType *string         `json:"issue_assignee_type"`
	IssueAssigneeID   *string         `json:"issue_assignee_id"`
	IssueDueDate      Time            `json:"issue_due_date"`
	IssueLabelIDs     []string        `json:"issue_label_ids"`
	ActorType         *string         `json:"actor_type"`
	ActorID           *string         `json:"actor_id"`
	Details           json.RawMessage `json:"details"`
	SnoozedUntil      Time            `json:"snoozed_until"`
	SnoozedAt         Time            `json:"snoozed_at"`
	Synthetic         bool            `json:"synthetic,omitempty"`
}

// Issue returns the issue id or "".
func (i *InboxItem) Issue() string { return deref(i.IssueID) }

// InboxTypeGroup maps a notification type onto the web UI's filter groups
// (packages/core/inbox/filters.ts): mention|comment|assign|review|change|run|system.
func InboxTypeGroup(typ string) string {
	switch typ {
	case "mentioned", "doc_mentioned":
		return "mention"
	case "new_comment", "doc_comment", "reaction_added":
		return "comment"
	case "issue_assigned", "unassigned", "assignee_changed", "issue_subscribed":
		return "assign"
	case "review_requested":
		return "review"
	case "issue_created", "status_changed", "priority_changed", "start_date_changed", "due_date_changed", "children_done", "blockers_done":
		return "change"
	case "task_completed", "task_failed", "agent_blocked", "agent_completed":
		return "run"
	}
	return "system"
}

// InboxCount is GET /api/inbox/unread-count.
type InboxCount struct {
	Count int64 `json:"count"`
}

// SnoozedItem is GET /api/inbox/snoozed.
type SnoozedItem struct {
	IssueID         string  `json:"issue_id"`
	IssueIdentifier *string `json:"issue_identifier"`
	IssueTitle      *string `json:"issue_title"`
	IssueStatus     *string `json:"issue_status"`
	ItemID          string  `json:"item_id"`
	SnoozedUntil    Time    `json:"snoozed_until"`
	SnoozedAt       Time    `json:"snoozed_at"`
	Updates         int64   `json:"updates"`
}

// InboxPage is GET /api/inbox/archived/page.
type InboxPage struct {
	Items      []InboxItem `json:"items"`
	NextCursor *string     `json:"next_cursor"`
	HasMore    bool        `json:"has_more"`
}

// ChatLastMessage is ChatSession.last_message.
type ChatLastMessage struct {
	Content       string  `json:"content"`
	Role          string  `json:"role"`
	CreatedAt     Time    `json:"created_at"`
	FailureReason *string `json:"failure_reason"`
	MessageKind   string  `json:"message_kind"`
}

// ChatSession is ChatSessionResponse (GET /api/chat/sessions, bare array). Status: active|archived.
type ChatSession struct {
	ID          string           `json:"id"`
	WorkspaceID string           `json:"workspace_id"`
	AgentID     string           `json:"agent_id"`
	CreatorID   string           `json:"creator_id"`
	ProjectID   *string          `json:"project_id"`
	Title       string           `json:"title"`
	Status      string           `json:"status"`
	HasUnread   bool             `json:"has_unread"`
	UnreadCount int              `json:"unread_count"`
	LastMessage *ChatLastMessage `json:"last_message"`
	Pinned      bool             `json:"pinned"`
	CreatedAt   Time             `json:"created_at"`
	UpdatedAt   Time             `json:"updated_at"`
	Synthetic   bool             `json:"synthetic,omitempty"`
}

// QuickAction is a chat reply chip.
type QuickAction struct {
	Label   string `json:"label"`
	Prompt  string `json:"prompt"`
	Primary bool   `json:"primary,omitempty"`
}

// ChatMessage is ChatMessageResponse. Role: user|assistant.
type ChatMessage struct {
	ID            string        `json:"id"`
	ChatSessionID string        `json:"chat_session_id"`
	Role          string        `json:"role"`
	Content       string        `json:"content"`
	TaskID        *string       `json:"task_id"`
	CreatedAt     Time          `json:"created_at"`
	FailureReason *string       `json:"failure_reason"`
	ElapsedMS     *int64        `json:"elapsed_ms"`
	MessageKind   string        `json:"message_kind"`
	QuickActions  []QuickAction `json:"quick_actions"`
	Attachments   []Attachment  `json:"attachments,omitempty"`
	Synthetic     bool          `json:"synthetic,omitempty"`
}

// ChatMessagePage is GET /api/chat/sessions/{id}/messages/page.
type ChatMessagePage struct {
	Messages   []ChatMessage `json:"messages"`
	Limit      int           `json:"limit"`
	HasMore    bool          `json:"has_more"`
	NextCursor *struct {
		CreatedAt string `json:"created_at"`
		ID        string `json:"id"`
	} `json:"next_cursor,omitempty"`
}

// ChatSendResult is POST /api/chat/sessions/{id}/messages.
type ChatSendResult struct {
	MessageID        string `json:"message_id"`
	TaskID           string `json:"task_id"`
	SupportsQueue    bool   `json:"supports_queue"`
	Queued           bool   `json:"queued"`
	Steered          bool   `json:"steered,omitempty"`
	MessageCreatedAt Time   `json:"message_created_at"`
	CreatedAt        Time   `json:"created_at"`
}

// AutopilotSubscriber is AutopilotResponse.subscribers[].
type AutopilotSubscriber struct {
	UserType  string `json:"user_type"`
	UserID    string `json:"user_id"`
	CreatedAt Time   `json:"created_at"`
}

// Autopilot is AutopilotResponse. Status: active|paused|archived; ExecutionMode:
// create_issue|run_only.
type Autopilot struct {
	ID                 string                `json:"id"`
	WorkspaceID        string                `json:"workspace_id"`
	Title              string                `json:"title"`
	Description        *string               `json:"description"`
	ProjectID          *string               `json:"project_id"`
	AssigneeType       string                `json:"assignee_type"`
	AssigneeID         string                `json:"assignee_id"`
	Status             string                `json:"status"`
	PauseReason        *string               `json:"pause_reason"`
	ExecutionMode      string                `json:"execution_mode"`
	IssueTitleTemplate *string               `json:"issue_title_template"`
	CreatedByType      string                `json:"created_by_type"`
	CreatedByID        string                `json:"created_by_id"`
	LastRunAt          Time                  `json:"last_run_at"`
	CreatedAt          Time                  `json:"created_at"`
	UpdatedAt          Time                  `json:"updated_at"`
	TriggerKinds       []string              `json:"trigger_kinds,omitempty"`
	NextRunAt          Time                  `json:"next_run_at"`
	LastRunStatus      *string               `json:"last_run_status,omitempty"`
	Subscribers        []AutopilotSubscriber `json:"subscribers"`
	CanWrite           *bool                 `json:"can_write,omitempty"`
	Synthetic          bool                  `json:"synthetic,omitempty"`
}

// AutopilotTrigger is AutopilotTriggerResponse. Kind: schedule|webhook|api.
type AutopilotTrigger struct {
	ID                string          `json:"id"`
	AutopilotID       string          `json:"autopilot_id"`
	Kind              string          `json:"kind"`
	Enabled           bool            `json:"enabled"`
	CronExpression    *string         `json:"cron_expression"`
	Timezone          *string         `json:"timezone"`
	NextRunAt         Time            `json:"next_run_at"`
	WebhookToken      *string         `json:"webhook_token"`
	WebhookPath       *string         `json:"webhook_path"`
	WebhookURL        *string         `json:"webhook_url"`
	HasSigningSecret  bool            `json:"has_signing_secret"`
	SigningSecretHint *string         `json:"signing_secret_hint"`
	EventFilters      json.RawMessage `json:"event_filters,omitempty"`
	Provider          *string         `json:"provider"`
	Label             *string         `json:"label"`
	LastFiredAt       Time            `json:"last_fired_at"`
	CreatedAt         Time            `json:"created_at"`
	UpdatedAt         Time            `json:"updated_at"`
}

// AutopilotDetail is GET /api/autopilots/{id}.
type AutopilotDetail struct {
	Autopilot     Autopilot          `json:"autopilot"`
	Triggers      []AutopilotTrigger `json:"triggers"`
	Collaborators json.RawMessage    `json:"collaborators"`
}

// AutopilotRun is AutopilotRunResponse. Source: schedule|manual|webhook|api; Status:
// issue_created|running|completed|failed|skipped.
type AutopilotRun struct {
	ID            string          `json:"id"`
	AutopilotID   string          `json:"autopilot_id"`
	TriggerID     *string         `json:"trigger_id"`
	Source        string          `json:"source"`
	Status        string          `json:"status"`
	IssueID       *string         `json:"issue_id"`
	TaskID        *string         `json:"task_id"`
	TriggeredAt   Time            `json:"triggered_at"`
	CompletedAt   Time            `json:"completed_at"`
	FailureReason *string         `json:"failure_reason"`
	ReasonCode    *string         `json:"reason_code,omitempty"`
	Result        json.RawMessage `json:"result,omitempty"`
	CreatedAt     Time            `json:"created_at"`
	Synthetic     bool            `json:"synthetic,omitempty"`
}

// AutopilotRunList is GET /api/autopilots/{id}/runs.
type AutopilotRunList struct {
	Runs  []AutopilotRun `json:"runs"`
	Total int            `json:"total"`
}

// Pin is PinnedItemResponse (GET /api/pins, bare array). ItemType: issue|project|view.
type Pin struct {
	ID          string  `json:"id"`
	WorkspaceID string  `json:"workspace_id"`
	UserID      string  `json:"user_id"`
	ItemType    string  `json:"item_type"`
	ItemID      string  `json:"item_id"`
	Position    float64 `json:"position"`
	CreatedAt   Time    `json:"created_at"`
	Synthetic   bool    `json:"synthetic,omitempty"`
}

// SearchResult is one row of GET /api/issues/search: the issue plus match info.
type SearchResult struct {
	Issue
	MatchSource               string  `json:"match_source"` // title|description|comment
	MatchedSnippet            *string `json:"matched_snippet,omitempty"`
	MatchedDescriptionSnippet *string `json:"matched_description_snippet,omitempty"`
	MatchedCommentSnippet     *string `json:"matched_comment_snippet,omitempty"`
}

// BatchResult is one row of POST /api/issues/batch-update.
type BatchResult struct {
	IssueID    string          `json:"issue_id"`
	Identifier string          `json:"identifier,omitempty"`
	Outcome    string          `json:"outcome"` // updated|unchanged|skipped|would_update
	Code       string          `json:"code,omitempty"`
	Message    string          `json:"message,omitempty"`
	RunOutcome json.RawMessage `json:"run_outcome,omitempty"`
}

// BatchUpdateResult is POST /api/issues/batch-update.
type BatchUpdateResult struct {
	Updated int           `json:"updated"`
	Results []BatchResult `json:"results"`
	DryRun  bool          `json:"dry_run,omitempty"`
}

// Subscriber is GET /api/issues/{id}/subscribers.
type Subscriber struct {
	IssueID   string `json:"issue_id"`
	UserType  string `json:"user_type"`
	UserID    string `json:"user_id"`
	Reason    string `json:"reason"`
	CreatedAt Time   `json:"created_at"`
}

// WorkflowHandoff is GET /api/issues/{id}/workflow-handoff?status=: what moving the issue to a
// status would do under its workflow (the confirm shown before a handoff).
type WorkflowHandoff struct {
	Handoff              bool    `json:"handoff"`
	WorkflowName         string  `json:"workflow_name,omitempty"`
	FromStatus           string  `json:"from_status"`
	ToStatus             string  `json:"to_status"`
	HandlerType          string  `json:"handler_type,omitempty"`
	HandlerID            string  `json:"handler_id,omitempty"`
	PreviousAssigneeType *string `json:"previous_assignee_type"`
	PreviousAssigneeID   *string `json:"previous_assignee_id"`
	PreviousRuns         []struct {
		TaskID    string `json:"task_id"`
		AgentID   string `json:"agent_id"`
		Status    string `json:"status"`
		StartedAt Time   `json:"started_at"`
	} `json:"previous_runs"`
	Brief string `json:"brief,omitempty"`
}

// IssueQuickAction is a saved prompt for an agent/squad, run on an issue as a mention comment
// (GET /api/quick-actions → {quick_actions}). Visibility: public|private; Status: active|archived.
// (domain.QuickAction is the unrelated chat reply chip.)
type IssueQuickAction struct {
	ID            string `json:"id"`
	WorkspaceID   string `json:"workspace_id"`
	Name          string `json:"name"`
	Description   string `json:"description"`
	AssigneeType  string `json:"assignee_type"`
	AssigneeID    string `json:"assignee_id"`
	Prompt        string `json:"prompt"`
	Visibility    string `json:"visibility"`
	Status        string `json:"status"`
	LastUsedAt    Time   `json:"last_used_at"`
	UseCount      int64  `json:"use_count"`
	CreatedByID   string `json:"created_by_id"`
	CreatedAt     Time   `json:"created_at"`
	UpdatedAt     Time   `json:"updated_at"`
	TargetName    string `json:"target_name,omitempty"`
	TargetPublic  bool   `json:"target_public"`
	TargetMissing bool   `json:"target_missing"`
	Synthetic     bool   `json:"synthetic,omitempty"`
}
