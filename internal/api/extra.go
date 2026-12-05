package api

import (
	"context"
	"encoding/json"
	"net/url"
	"strconv"
	"time"

	"github.com/theblazehen/tern-multica/internal/domain"
)

// ---- projects ----

// AllProjects is GET /api/projects?include_archived=true.
func (c *Client) AllProjects(ctx context.Context) ([]domain.Project, error) {
	l, err := c.Projects(ctx, ProjectListParams{IncludeArchived: true})
	return l.Projects, err
}

// SearchProjects is GET /api/projects/search.
func (c *Client) SearchProjects(ctx context.Context, q string, limit int, includeClosed bool) ([]domain.Project, error) {
	v := url.Values{"q": {q}}
	if limit > 0 {
		v.Set("limit", strconv.Itoa(limit))
	}
	if includeClosed {
		v.Set("include_closed", "true")
	}
	var out struct {
		Projects []domain.Project `json:"projects"`
	}
	err := c.get(ctx, "/api/projects/search", v, &out)
	return out.Projects, err
}

// ProjectProgress is GET /api/projects/{id}/progress.
func (c *Client) ProjectProgress(ctx context.Context, id string) (domain.ProjectProgressDetail, error) {
	var out domain.ProjectProgressDetail
	err := c.get(ctx, "/api/projects/"+esc(id)+"/progress", nil, &out)
	return out, err
}

// ProjectActivity is GET /api/projects/{id}/activity (newest first; cursor = previous NextCursor).
func (c *Client) ProjectActivity(ctx context.Context, id, cursor string) (domain.ProjectActivity, error) {
	q := url.Values{}
	if cursor != "" {
		q.Set("before", cursor)
	}
	var out domain.ProjectActivity
	err := c.get(ctx, "/api/projects/"+esc(id)+"/activity", q, &out)
	return out, err
}

// ProjectMembers is GET /api/projects/{id}/members.
func (c *Client) ProjectMembers(ctx context.Context, id string) ([]domain.ProjectMember, error) {
	var out struct {
		Members []domain.ProjectMember `json:"members"`
	}
	err := c.get(ctx, "/api/projects/"+esc(id)+"/members", nil, &out)
	return out.Members, err
}

// ProjectResources is GET /api/projects/{id}/resources.
func (c *Client) ProjectResources(ctx context.Context, id string) ([]domain.ProjectResource, error) {
	var out struct {
		Resources []domain.ProjectResource `json:"resources"`
	}
	err := c.get(ctx, "/api/projects/"+esc(id)+"/resources", nil, &out)
	return out.Resources, err
}

// CreateProjectRequest is POST /api/projects.
type CreateProjectRequest struct {
	Title       string   `json:"title"`
	Description *string  `json:"description,omitempty"`
	Icon        *string  `json:"icon,omitempty"`
	Status      string   `json:"status,omitempty"`   // planned|in_progress|paused|completed|cancelled
	Priority    string   `json:"priority,omitempty"` // urgent|high|medium|low|none
	LeadType    *string  `json:"lead_type,omitempty"`
	LeadID      *string  `json:"lead_id,omitempty"`
	StartDate   *string  `json:"start_date,omitempty"`
	DueDate     *string  `json:"due_date,omitempty"`
	Visibility  *string  `json:"visibility,omitempty"` // workspace|private
	MemberIDs   []string `json:"member_ids,omitempty"`
	WorkflowID  *string  `json:"workflow_id,omitempty"`
}

// CreateProject is POST /api/projects (201).
func (c *Client) CreateProject(ctx context.Context, req CreateProjectRequest) (domain.Project, error) {
	var out domain.Project
	err := c.post(ctx, "/api/projects", req, &out)
	return out, err
}

// ProjectUpdate is the PUT /api/projects/{id} body: nil = unchanged, Clear() = null.
type ProjectUpdate struct {
	Title, Description, Icon, Status, Priority *Nullable[string]
	LeadType, LeadID, StartDate, DueDate       *Nullable[string]
	Visibility                                 *Nullable[string]
}

// MarshalJSON renders only the present keys.
func (u ProjectUpdate) MarshalJSON() ([]byte, error) {
	m := map[string]any{}
	for k, v := range map[string]*Nullable[string]{"title": u.Title, "description": u.Description, "icon": u.Icon,
		"status": u.Status, "priority": u.Priority, "lead_type": u.LeadType, "lead_id": u.LeadID,
		"start_date": u.StartDate, "due_date": u.DueDate, "visibility": u.Visibility} {
		if v != nil {
			m[k] = v.value()
		}
	}
	return json.Marshal(m)
}

// UpdateProject is PUT /api/projects/{id}.
func (c *Client) UpdateProject(ctx context.Context, id string, u ProjectUpdate) (domain.Project, error) {
	var out domain.Project
	err := c.put(ctx, "/api/projects/"+esc(id), u, &out)
	return out, err
}

// ArchiveProject is POST /api/projects/{id}/archive (also pauses its autopilots server-side).
func (c *Client) ArchiveProject(ctx context.Context, id string) (domain.Project, error) {
	var out domain.Project
	err := c.post(ctx, "/api/projects/"+esc(id)+"/archive", nil, &out)
	return out, err
}

// RestoreProject is POST /api/projects/{id}/restore.
func (c *Client) RestoreProject(ctx context.Context, id string) (domain.Project, error) {
	var out domain.Project
	err := c.post(ctx, "/api/projects/"+esc(id)+"/restore", nil, &out)
	return out, err
}

// ---- issues extras ----

// BatchDeleteIssues is POST /api/issues/batch-delete {issue_ids} → deleted count.
func (c *Client) BatchDeleteIssues(ctx context.Context, ids []string) (int, error) {
	var out struct {
		Deleted int `json:"deleted"`
	}
	err := c.post(ctx, "/api/issues/batch-delete", map[string]any{"issue_ids": ids}, &out)
	return out.Deleted, err
}

// Duplicates is GET /api/issues/{id}/duplicates.
func (c *Client) Duplicates(ctx context.Context, issueID string) (domain.IssueDuplicates, error) {
	var out domain.IssueDuplicates
	err := c.get(ctx, "/api/issues/"+esc(issueID)+"/duplicates", nil, &out)
	return out, err
}

// CommentTriggerPreview is POST /api/issues/{id}/comments/trigger-preview: which agents a
// comment would wake (read-only).
func (c *Client) CommentTriggerPreview(ctx context.Context, issueID, content, parentID string) (domain.CommentTriggerPreview, error) {
	body := map[string]any{"content": content}
	if parentID != "" {
		body["parent_id"] = parentID
	}
	var out domain.CommentTriggerPreview
	err := c.post(ctx, "/api/issues/"+esc(issueID)+"/comments/trigger-preview", body, &out)
	return out, err
}

// IssueTriggerPreviewRequest is POST /api/issues/preview-trigger.
type IssueTriggerPreviewRequest struct {
	IssueIDs     []string `json:"issue_ids"`
	IsCreate     bool     `json:"is_create"`
	AssigneeType *string  `json:"assignee_type"`
	AssigneeID   *string  `json:"assignee_id"`
	Status       *string  `json:"status"`
	ProjectID    *string  `json:"project_id,omitempty"`
}

// PreviewIssueTrigger is POST /api/issues/preview-trigger (read-only: which writes start runs).
func (c *Client) PreviewIssueTrigger(ctx context.Context, req IssueTriggerPreviewRequest) (domain.IssueTriggerPreview, error) {
	if req.IssueIDs == nil {
		req.IssueIDs = []string{}
	}
	var out domain.IssueTriggerPreview
	err := c.post(ctx, "/api/issues/preview-trigger", req, &out)
	return out, err
}

// QuickCreateRequest is POST /api/issues/quick-create (agent mode: the agent writes the issue).
type QuickCreateRequest struct {
	AgentID       string   `json:"agent_id,omitempty"`
	SquadID       string   `json:"squad_id,omitempty"`
	Prompt        string   `json:"prompt"`
	Priority      string   `json:"priority,omitempty"`
	DueDate       string   `json:"due_date,omitempty"`
	ProjectID     string   `json:"project_id,omitempty"`
	ParentIssueID string   `json:"parent_issue_id,omitempty"`
	AttachmentIDs []string `json:"attachment_ids,omitempty"`
}

// QuickCreate is POST /api/issues/quick-create → the task id of the creating run.
func (c *Client) QuickCreate(ctx context.Context, req QuickCreateRequest) (string, error) {
	var out struct {
		TaskID string `json:"task_id"`
	}
	err := c.post(ctx, "/api/issues/quick-create", req, &out)
	return out.TaskID, err
}

// CreateLabel is POST /api/labels (issue label).
func (c *Client) CreateLabel(ctx context.Context, name, color string) (domain.Label, error) {
	var out domain.Label
	err := c.post(ctx, "/api/labels", map[string]string{"resource_type": "issue", "name": name, "color": color, "description": ""}, &out)
	return out, err
}

// LinkPullRequest is POST /api/issues/{id}/pull-requests {url}; returns the issue's PR list.
func (c *Client) LinkPullRequest(ctx context.Context, issueID, prURL string) (domain.IssuePullRequests, error) {
	var out domain.IssuePullRequests
	err := c.post(ctx, "/api/issues/"+esc(issueID)+"/pull-requests", map[string]string{"url": prURL}, &out)
	return out, err
}

// UnlinkPullRequest is DELETE /api/issues/{id}/pull-requests/{prId}.
func (c *Client) UnlinkPullRequest(ctx context.Context, issueID, prID string) error {
	return c.del(ctx, "/api/issues/"+esc(issueID)+"/pull-requests/"+esc(prID), nil, nil)
}

// SetPRAutoComplete is PUT /api/issues/{id}/pr-auto-complete {disabled: !enabled}.
func (c *Client) SetPRAutoComplete(ctx context.Context, issueID string, enabled bool) (domain.IssuePullRequests, error) {
	var out domain.IssuePullRequests
	err := c.put(ctx, "/api/issues/"+esc(issueID)+"/pr-auto-complete", map[string]bool{"disabled": !enabled}, &out)
	return out, err
}

// ---- view preferences ----

// IssueViewPreference is GET /api/issue-view-preferences?scope_type=&scope_id= (sidebar stars:
// scope_type "sidebar").
func (c *Client) IssueViewPreference(ctx context.Context, scopeType, scopeID string) (domain.IssueViewPreference, error) {
	q := url.Values{"scope_type": {scopeType}}
	if scopeID != "" {
		q.Set("scope_id", scopeID)
	}
	var out domain.IssueViewPreference
	err := c.get(ctx, "/api/issue-view-preferences", q, &out)
	return out, err
}

// PutIssueViewPreference is PUT /api/issue-view-preferences {scope_type, scope_id, prefs}.
func (c *Client) PutIssueViewPreference(ctx context.Context, scopeType, scopeID string, prefs json.RawMessage) (domain.IssueViewPreference, error) {
	body := map[string]any{"scope_type": scopeType, "prefs": prefs}
	if scopeID != "" {
		body["scope_id"] = scopeID
	}
	var out domain.IssueViewPreference
	err := c.put(ctx, "/api/issue-view-preferences", body, &out)
	return out, err
}

// ---- agents ----

// AgentRunCounts is GET /api/agent-run-counts (last 30 days).
func (c *Client) AgentRunCounts(ctx context.Context) ([]domain.AgentRunCount, error) {
	var out []domain.AgentRunCount
	err := c.get(ctx, "/api/agent-run-counts", nil, &out)
	return out, err
}

// AgentActivity30d is GET /api/agent-activity-30d (daily buckets).
func (c *Client) AgentActivity30d(ctx context.Context) ([]domain.AgentActivityBucket, error) {
	var out []domain.AgentActivityBucket
	err := c.get(ctx, "/api/agent-activity-30d", nil, &out)
	return out, err
}

// ---- inbox, chat extras ----

// DeleteInboxItem is DELETE /api/inbox/{id} (human only).
func (c *Client) DeleteInboxItem(ctx context.Context, id string) error {
	return c.del(ctx, "/api/inbox/"+esc(id), nil, nil)
}

// ArchiveCompletedInbox is POST /api/inbox/archive-completed (items whose issue is done/cancelled).
func (c *Client) ArchiveCompletedInbox(ctx context.Context) (int, error) {
	var out struct {
		Count int `json:"count"`
	}
	err := c.post(ctx, "/api/inbox/archive-completed", nil, &out)
	return out.Count, err
}

// PendingChatTask is GET /api/chat/sessions/{id}/pending-task.
func (c *Client) PendingChatTask(ctx context.Context, sessionID string) (domain.PendingChatTask, error) {
	var out domain.PendingChatTask
	err := c.get(ctx, "/api/chat/sessions/"+esc(sessionID)+"/pending-task", nil, &out)
	return out, err
}

// UpdateChatSession is PATCH /api/chat/sessions/{id}: title and/or project (Clear() = no project).
func (c *Client) UpdateChatSession(ctx context.Context, sessionID string, title *string, projectID *Nullable[string]) (domain.ChatSession, error) {
	body := map[string]any{}
	if title != nil {
		body["title"] = *title
	}
	if projectID != nil {
		body["project_id"] = projectID.value()
	}
	var out domain.ChatSession
	err := c.patch(ctx, "/api/chat/sessions/"+esc(sessionID), body, &out)
	return out, err
}

// DeleteChatSession is DELETE /api/chat/sessions/{id} (the web UI only offers it for archived).
func (c *Client) DeleteChatSession(ctx context.Context, sessionID string) error {
	return c.del(ctx, "/api/chat/sessions/"+esc(sessionID), nil, nil)
}

// ---- autopilots ----

// CreateAutopilotRequest is POST /api/autopilots.
type CreateAutopilotRequest struct {
	Title              string  `json:"title"`
	Description        *string `json:"description,omitempty"`
	ProjectID          *string `json:"project_id,omitempty"`
	AssigneeType       string  `json:"assignee_type,omitempty"` // agent|squad
	AssigneeID         string  `json:"assignee_id"`
	ExecutionMode      string  `json:"execution_mode,omitempty"` // create_issue|run_only
	IssueTitleTemplate *string `json:"issue_title_template,omitempty"`
}

// CreateAutopilot is POST /api/autopilots (201).
func (c *Client) CreateAutopilot(ctx context.Context, req CreateAutopilotRequest) (domain.Autopilot, error) {
	var out domain.Autopilot
	err := c.post(ctx, "/api/autopilots", req, &out)
	return out, err
}

// AutopilotUpdate is the PATCH /api/autopilots/{id} body: nil = unchanged. ProjectID is
// Nullable: Clear() removes the autopilot's project.
type AutopilotUpdate struct {
	Title              *string
	Description        *string
	ProjectID          *Nullable[string]
	AssigneeType       *string
	AssigneeID         *string
	Status             *string // active|paused|archived
	ExecutionMode      *string // create_issue|run_only
	IssueTitleTemplate *string
}

// MarshalJSON renders only the present keys (project_id may be null).
func (u AutopilotUpdate) MarshalJSON() ([]byte, error) {
	m := map[string]any{}
	for k, v := range map[string]*string{"title": u.Title, "description": u.Description, "assignee_type": u.AssigneeType,
		"assignee_id": u.AssigneeID, "status": u.Status, "execution_mode": u.ExecutionMode, "issue_title_template": u.IssueTitleTemplate} {
		if v != nil {
			m[k] = *v
		}
	}
	if u.ProjectID != nil {
		m["project_id"] = u.ProjectID.value()
	}
	return json.Marshal(m)
}

// UpdateAutopilot is PATCH /api/autopilots/{id}.
func (c *Client) UpdateAutopilot(ctx context.Context, id string, u AutopilotUpdate) (domain.Autopilot, error) {
	var out domain.Autopilot
	err := c.patch(ctx, "/api/autopilots/"+esc(id), u, &out)
	return out, err
}

// DeleteAutopilot is DELETE /api/autopilots/{id}.
func (c *Client) DeleteAutopilot(ctx context.Context, id string) error {
	return c.del(ctx, "/api/autopilots/"+esc(id), nil, nil)
}

// CreateTriggerRequest is POST /api/autopilots/{id}/triggers. Kind: schedule|webhook|api.
type CreateTriggerRequest struct {
	Kind           string          `json:"kind"`
	CronExpression *string         `json:"cron_expression,omitempty"`
	Timezone       *string         `json:"timezone,omitempty"`
	Label          *string         `json:"label,omitempty"`
	Provider       *string         `json:"provider,omitempty"` // webhook: generic|github
	EventFilters   json.RawMessage `json:"event_filters,omitempty"`
}

// CreateAutopilotTrigger is POST /api/autopilots/{id}/triggers.
func (c *Client) CreateAutopilotTrigger(ctx context.Context, apID string, req CreateTriggerRequest) (domain.AutopilotTrigger, error) {
	var out domain.AutopilotTrigger
	err := c.post(ctx, "/api/autopilots/"+esc(apID)+"/triggers", req, &out)
	return out, err
}

// TriggerUpdate is PATCH /api/autopilots/{id}/triggers/{tid} (nil = unchanged; EventFilters
// pointing at [] clears).
type TriggerUpdate struct {
	Enabled        *bool            `json:"enabled,omitempty"`
	CronExpression *string          `json:"cron_expression,omitempty"`
	Timezone       *string          `json:"timezone,omitempty"`
	Label          *string          `json:"label,omitempty"`
	EventFilters   *json.RawMessage `json:"event_filters,omitempty"`
}

// UpdateAutopilotTrigger is PATCH /api/autopilots/{id}/triggers/{tid}.
func (c *Client) UpdateAutopilotTrigger(ctx context.Context, apID, trigID string, u TriggerUpdate) (domain.AutopilotTrigger, error) {
	var out domain.AutopilotTrigger
	err := c.patch(ctx, "/api/autopilots/"+esc(apID)+"/triggers/"+esc(trigID), u, &out)
	return out, err
}

// DeleteAutopilotTrigger is DELETE /api/autopilots/{id}/triggers/{tid}.
func (c *Client) DeleteAutopilotTrigger(ctx context.Context, apID, trigID string) error {
	return c.del(ctx, "/api/autopilots/"+esc(apID)+"/triggers/"+esc(trigID), nil, nil)
}

// RotateWebhookToken is POST /api/autopilots/{id}/triggers/{tid}/rotate-webhook-token.
func (c *Client) RotateWebhookToken(ctx context.Context, apID, trigID string) (domain.AutopilotTrigger, error) {
	var out domain.AutopilotTrigger
	err := c.post(ctx, "/api/autopilots/"+esc(apID)+"/triggers/"+esc(trigID)+"/rotate-webhook-token", nil, &out)
	return out, err
}

// CronPreview is GET /api/autopilots/cron-preview?expr=&tz= → the next 3 run times. Invalid input
// is a 400 *Error with Code invalid_cron or invalid_timezone.
func (c *Client) CronPreview(ctx context.Context, expr, tz string) ([]time.Time, error) {
	q := url.Values{"expr": {expr}}
	if tz != "" {
		q.Set("tz", tz)
	}
	var out struct {
		NextRuns []string `json:"next_runs"`
	}
	if err := c.get(ctx, "/api/autopilots/cron-preview", q, &out); err != nil {
		return nil, err
	}
	runs := make([]time.Time, 0, len(out.NextRuns))
	for _, s := range out.NextRuns {
		if t, err := time.Parse(time.RFC3339, s); err == nil {
			runs = append(runs, t)
		}
	}
	return runs, nil
}

// ---- quick actions ----

// QuickActions is GET /api/quick-actions (active ones; the caller's private plus public).
func (c *Client) QuickActions(ctx context.Context) ([]domain.IssueQuickAction, error) {
	var out struct {
		QuickActions []domain.IssueQuickAction `json:"quick_actions"`
	}
	err := c.get(ctx, "/api/quick-actions", nil, &out)
	return out.QuickActions, err
}

// RunQuickAction is POST /api/issues/{id}/quick-actions/{qaId}/run (no body): the server posts
// the comment "[@Target](mention://agent|squad/<id>)\n\n<prompt>", which triggers the target.
// 400 when archived; 403/409 when dispatch is blocked.
func (c *Client) RunQuickAction(ctx context.Context, issueID, qaID string) (domain.Comment, error) {
	var out domain.Comment
	err := c.post(ctx, "/api/issues/"+esc(issueID)+"/quick-actions/"+esc(qaID)+"/run", nil, &out)
	return out, err
}

// ArchiveAllInbox is POST /api/inbox/archive-all.
func (c *Client) ArchiveAllInbox(ctx context.Context) (int, error) {
	var out struct {
		Count int `json:"count"`
	}
	err := c.post(ctx, "/api/inbox/archive-all", nil, &out)
	return out.Count, err
}
