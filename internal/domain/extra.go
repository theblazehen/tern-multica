package domain

import "encoding/json"

// ---- projects ----

// ProjectProgressAssignee is one row of ProjectProgressDetail.ByAssignee.
type ProjectProgressAssignee struct {
	AssigneeType *string `json:"assignee_type"`
	AssigneeID   *string `json:"assignee_id"`
	Scope        int     `json:"scope"`
	Completed    int     `json:"completed"`
	Started      int     `json:"started"`
}

// ProjectProgressLabel is one row of ProjectProgressDetail.ByLabel.
type ProjectProgressLabel struct {
	LabelID   *string `json:"label_id"`
	Scope     int     `json:"scope"`
	Completed int     `json:"completed"`
	Started   int     `json:"started"`
}

// ProjectProgressPoint is one weekly history point.
type ProjectProgressPoint struct {
	Date      string `json:"date"`
	Scope     int    `json:"scope"`
	Started   int    `json:"started"`
	Completed int    `json:"completed"`
}

// ProjectForecast is the completion forecast (nil until there is a week of history).
type ProjectForecast struct {
	CompletionDate string  `json:"completion_date"`
	WeeklyVelocity float64 `json:"weekly_velocity"`
}

// ProjectProgressDetail is GET /api/projects/{id}/progress.
type ProjectProgressDetail struct {
	Progress   ProjectProgress           `json:"progress"`
	ByAssignee []ProjectProgressAssignee `json:"by_assignee"`
	ByLabel    []ProjectProgressLabel    `json:"by_label"`
	History    []ProjectProgressPoint    `json:"history"`
	Forecast   *ProjectForecast          `json:"forecast"`
}

// ProjectActivityEntry is one entry of GET /api/projects/{id}/activity.
type ProjectActivityEntry struct {
	ID              string          `json:"id"`
	IssueID         string          `json:"issue_id"`
	IssueIdentifier string          `json:"issue_identifier"`
	IssueTitle      string          `json:"issue_title"`
	IssueStatus     string          `json:"issue_status"`
	ActorType       string          `json:"actor_type"`
	ActorID         string          `json:"actor_id"`
	Action          string          `json:"action"`
	Details         json.RawMessage `json:"details"`
	CreatedAt       Time            `json:"created_at"`
}

// ProjectActivity is GET /api/projects/{id}/activity?before=<cursor> (newest first).
type ProjectActivity struct {
	Entries    []ProjectActivityEntry `json:"entries"`
	NextCursor *string                `json:"next_cursor"`
}

// ProjectMember is one member of GET /api/projects/{id}/members ({members,total,manager_id}).
type ProjectMember struct {
	ProjectID     string  `json:"project_id"`
	UserID        string  `json:"user_id"`
	Name          string  `json:"name"`
	Email         string  `json:"email"`
	AvatarURL     *string `json:"avatar_url"`
	AddedBy       *string `json:"added_by"`
	CreatedAt     Time    `json:"created_at"`
	WorkspaceRole string  `json:"workspace_role,omitempty"`
}

// ProjectResource is one entry of GET /api/projects/{id}/resources ({resources,total}).
// ResourceType: github_repo|local_directory|…; ResourceRef is type-specific.
type ProjectResource struct {
	ID           string          `json:"id"`
	ProjectID    string          `json:"project_id"`
	ResourceType string          `json:"resource_type"`
	ResourceRef  json.RawMessage `json:"resource_ref"`
	Label        *string         `json:"label"`
	Position     int             `json:"position"`
	CreatedAt    Time            `json:"created_at"`
}

// ---- issues ----

// IssueDuplicates is GET /api/issues/{id}/duplicates.
type IssueDuplicates struct {
	DuplicateOf *IssueRef `json:"duplicate_of"`
	Duplicates  []Issue   `json:"duplicates"`
}

// TriggerAgent is an agent a comment would trigger.
type TriggerAgent struct {
	ID        string  `json:"id"`
	Name      string  `json:"name"`
	AvatarURL *string `json:"avatar_url,omitempty"`
	Source    string  `json:"source"`
	Reason    string  `json:"reason"`
}

// CommentTriggerPreview is POST /api/issues/{id}/comments/trigger-preview.
type CommentTriggerPreview struct {
	Agents  []TriggerAgent  `json:"agents"`
	Blocked json.RawMessage `json:"blocked,omitempty"`
}

// IssueTriggerPreview is POST /api/issues/preview-trigger: issues that WILL start a run.
type IssueTriggerPreview struct {
	Triggers []struct {
		IssueID string `json:"issue_id"`
		AgentID string `json:"agent_id"`
		Source  string `json:"source"`
	} `json:"triggers"`
	TotalCount int `json:"total_count"`
}

// IssueViewPreference is GET/PUT /api/issue-view-preferences. For scope_type "sidebar",
// Prefs is {hidden:[id], order:[id]} with ids "builtin:<k>" / "view:<uuid>"; UpdatedAt "" means
// nothing stored yet.
type IssueViewPreference struct {
	ScopeType string          `json:"scope_type"`
	ScopeID   *string         `json:"scope_id"`
	Prefs     json.RawMessage `json:"prefs"`
	UpdatedAt string          `json:"updated_at"`
}

// SidebarPrefs is the decoded sidebar Prefs.
type SidebarPrefs struct {
	Hidden []string `json:"hidden"`
	Order  []string `json:"order"`
}

// ---- agents ----

// InvocationTarget is who may invoke an agent (with Agent.PermissionMode).
type InvocationTarget struct {
	TargetType string  `json:"target_type"`
	TargetID   *string `json:"target_id"`
}

// AgentRunCount is one row of GET /api/agent-run-counts.
type AgentRunCount struct {
	AgentID  string `json:"agent_id"`
	RunCount int    `json:"run_count"`
}

// AgentActivityBucket is one daily bucket of GET /api/agent-activity-30d.
type AgentActivityBucket struct {
	AgentID        string  `json:"agent_id"`
	BucketAt       Time    `json:"bucket_at"`
	TaskCount      int     `json:"task_count"`
	FailedCount    int     `json:"failed_count"`
	CompletedCount int     `json:"completed_count"`
	CancelledCount int     `json:"cancelled_count"`
	DurationMs     float64 `json:"duration_ms"`
	DurationCount  int     `json:"duration_count"`
}

// ---- chat ----

// QueuedChatTask is one queued turn of a chat session.
type QueuedChatTask struct {
	TaskID    string `json:"task_id"`
	Status    string `json:"status"`
	CreatedAt Time   `json:"created_at"`
	MessageID string `json:"message_id,omitempty"`
	Content   string `json:"content,omitempty"`
}

// PendingChatTask is GET /api/chat/sessions/{id}/pending-task: the in-flight turn (TaskID "" when
// idle) and queued turns.
type PendingChatTask struct {
	TaskID        string           `json:"task_id,omitempty"`
	Status        string           `json:"status,omitempty"`
	CreatedAt     Time             `json:"created_at"`
	WaitReason    string           `json:"wait_reason,omitempty"`
	SupportsQueue bool             `json:"supports_queue"`
	CanSupplement bool             `json:"can_supplement"`
	QueuedTasks   []QueuedChatTask `json:"queued_tasks,omitempty"`
}
