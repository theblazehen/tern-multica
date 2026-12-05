package api

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/theblazehen/tern-multica/internal/domain"
)

// ---- identity, workspace, catalogs ----

// Me is GET /api/me.
func (c *Client) Me(ctx context.Context) (domain.User, error) {
	var out domain.User
	err := c.get(ctx, "/api/me", nil, &out)
	return out, err
}

// Workspaces is GET /api/workspaces.
func (c *Client) Workspaces(ctx context.Context) ([]domain.Workspace, error) {
	var out []domain.Workspace
	err := c.get(ctx, "/api/workspaces", nil, &out)
	return out, err
}

// Workspace is GET /api/workspaces/{id} for the client's workspace (resolving a slug first).
func (c *Client) Workspace(ctx context.Context) (domain.Workspace, error) {
	id, err := c.ResolveWorkspaceID(ctx)
	if err != nil {
		return domain.Workspace{}, err
	}
	var out domain.Workspace
	err = c.get(ctx, "/api/workspaces/"+esc(id), nil, &out)
	return out, err
}

// ResolveWorkspaceID returns the workspace UUID, resolving a slug via GET /api/workspaces
// (as the multica CLI does) and caching the result on the client.
func (c *Client) ResolveWorkspaceID(ctx context.Context) (string, error) {
	if c.cfg.WorkspaceID != "" {
		return c.cfg.WorkspaceID, nil
	}
	wss, err := c.Workspaces(ctx)
	if err != nil {
		return "", err
	}
	for _, w := range wss {
		if w.Slug == c.cfg.WorkspaceSlug || w.ID == c.cfg.WorkspaceSlug {
			c.cfg.WorkspaceID = w.ID
			return w.ID, nil
		}
	}
	return "", &Error{Method: http.MethodGet, Path: "/api/workspaces", Status: http.StatusNotFound, Message: "no workspace with slug " + c.cfg.WorkspaceSlug}
}

// Members is GET /api/workspaces/{id}/members.
func (c *Client) Members(ctx context.Context) ([]domain.Member, error) {
	id, err := c.ResolveWorkspaceID(ctx)
	if err != nil {
		return nil, err
	}
	var out []domain.Member
	err = c.get(ctx, "/api/workspaces/"+esc(id)+"/members", nil, &out)
	return out, err
}

// Agents is GET /api/agents.
func (c *Client) Agents(ctx context.Context) ([]domain.Agent, error) {
	var out []domain.Agent
	err := c.get(ctx, "/api/agents", nil, &out)
	return out, err
}

// Squads is GET /api/squads.
func (c *Client) Squads(ctx context.Context) ([]domain.Squad, error) {
	var out []domain.Squad
	err := c.get(ctx, "/api/squads", nil, &out)
	return out, err
}

// SquadMembers is GET /api/squads/{id}/members.
func (c *Client) SquadMembers(ctx context.Context, squadID string) ([]domain.SquadMember, error) {
	var out []domain.SquadMember
	err := c.get(ctx, "/api/squads/"+esc(squadID)+"/members", nil, &out)
	return out, err
}

// Runtimes is GET /api/runtimes.
func (c *Client) Runtimes(ctx context.Context) ([]domain.Runtime, error) {
	var out []domain.Runtime
	err := c.get(ctx, "/api/runtimes", nil, &out)
	return out, err
}

// IssueStatuses is GET /api/issue-statuses (active statuses; includeArchived for all).
func (c *Client) IssueStatuses(ctx context.Context, includeArchived bool) (domain.IssueStatusList, error) {
	q := url.Values{}
	if includeArchived {
		q.Set("include_archived", "true")
	}
	var out domain.IssueStatusList
	err := c.get(ctx, "/api/issue-statuses", q, &out)
	return out, err
}

// Workflows is GET /api/issue-workflows.
func (c *Client) Workflows(ctx context.Context) ([]domain.Workflow, error) {
	var out struct {
		Workflows []domain.Workflow `json:"workflows"`
	}
	err := c.get(ctx, "/api/issue-workflows", nil, &out)
	return out.Workflows, err
}

// ProjectListParams are GET /api/projects params.
type ProjectListParams struct {
	Q               string
	IncludeArchived bool
	Sort            string // name|priority|status|progress|start_date|due_date|created_at|last_activity_at
	Direction       string
	Limit, Offset   int
}

// Projects is GET /api/projects.
func (c *Client) Projects(ctx context.Context, p ProjectListParams) (domain.ProjectList, error) {
	q := url.Values{}
	if p.Q != "" {
		q.Set("q", p.Q)
	}
	if p.IncludeArchived {
		q.Set("include_archived", "true")
	}
	if p.Sort != "" {
		q.Set("sort", p.Sort)
	}
	if p.Direction != "" {
		q.Set("direction", p.Direction)
	}
	if p.Limit > 0 {
		q.Set("limit", strconv.Itoa(p.Limit))
	}
	if p.Offset > 0 {
		q.Set("offset", strconv.Itoa(p.Offset))
	}
	var out domain.ProjectList
	err := c.get(ctx, "/api/projects", q, &out)
	return out, err
}

// Project is GET /api/projects/{id}.
func (c *Client) Project(ctx context.Context, id string) (domain.Project, error) {
	var out domain.Project
	err := c.get(ctx, "/api/projects/"+esc(id), nil, &out)
	return out, err
}

// ---- inbox (human credential only: an agent task token gets 403, see IsHumanOnly) ----

// Inbox is GET /api/inbox (active, non-archived items).
func (c *Client) Inbox(ctx context.Context) ([]domain.InboxItem, error) {
	var out []domain.InboxItem
	err := c.get(ctx, "/api/inbox", nil, &out)
	return out, err
}

// InboxUnreadCount is GET /api/inbox/unread-count.
func (c *Client) InboxUnreadCount(ctx context.Context) (int64, error) {
	var out domain.InboxCount
	err := c.get(ctx, "/api/inbox/unread-count", nil, &out)
	return out.Count, err
}

// InboxArchived is GET /api/inbox/archived/page (limit ≤100, cursor from the previous page).
func (c *Client) InboxArchived(ctx context.Context, limit int, cursor string) (domain.InboxPage, error) {
	q := url.Values{}
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	if cursor != "" {
		q.Set("cursor", cursor)
	}
	var out domain.InboxPage
	err := c.get(ctx, "/api/inbox/archived/page", q, &out)
	return out, err
}

// InboxSnoozed is GET /api/inbox/snoozed.
func (c *Client) InboxSnoozed(ctx context.Context) ([]domain.SnoozedItem, error) {
	var out []domain.SnoozedItem
	err := c.get(ctx, "/api/inbox/snoozed", nil, &out)
	return out, err
}

func (c *Client) inboxAction(ctx context.Context, id, action string, body any) error {
	return c.post(ctx, "/api/inbox/"+esc(id)+"/"+action, body, nil)
}

// MarkInboxRead marks the item (and its issue group) read.
func (c *Client) MarkInboxRead(ctx context.Context, id string) error {
	return c.inboxAction(ctx, id, "read", nil)
}

// MarkInboxUnread marks one item unread.
func (c *Client) MarkInboxUnread(ctx context.Context, id string) error {
	return c.inboxAction(ctx, id, "unread", nil)
}

// ArchiveInbox archives the item's issue group.
func (c *Client) ArchiveInbox(ctx context.Context, id string) error {
	return c.inboxAction(ctx, id, "archive", nil)
}

// UnarchiveInbox restores an archived item.
func (c *Client) UnarchiveInbox(ctx context.Context, id string) error {
	return c.inboxAction(ctx, id, "unarchive", nil)
}

// SnoozeInbox hides the item's issue group until (future, ≤366 days; web presets 1h/3h/1d/3d/1w).
func (c *Client) SnoozeInbox(ctx context.Context, id string, until time.Time) error {
	return c.inboxAction(ctx, id, "snooze", map[string]string{"until": until.UTC().Format(time.RFC3339)})
}

// UnsnoozeInbox returns a snoozed item.
func (c *Client) UnsnoozeInbox(ctx context.Context, id string) error {
	return c.inboxAction(ctx, id, "unsnooze", nil)
}

// MarkAllInboxRead is POST /api/inbox/mark-all-read.
func (c *Client) MarkAllInboxRead(ctx context.Context) error {
	return c.post(ctx, "/api/inbox/mark-all-read", nil, nil)
}

// ArchiveAllReadInbox is POST /api/inbox/archive-all-read.
func (c *Client) ArchiveAllReadInbox(ctx context.Context) error {
	return c.post(ctx, "/api/inbox/archive-all-read", nil, nil)
}

// ---- saved views ----

// IssueViews is GET /api/issue-views?scope_type=… (scopeType all|workspace|my|project; "" = all).
func (c *Client) IssueViews(ctx context.Context, scopeType, scopeID string) ([]domain.IssueView, error) {
	if scopeType == "" {
		scopeType = "all"
	}
	q := url.Values{"scope_type": {scopeType}}
	if scopeID != "" {
		q.Set("scope_id", scopeID)
	}
	var out []domain.IssueView
	err := c.get(ctx, "/api/issue-views", q, &out)
	return out, err
}

// IssueView is GET /api/issue-views/{id}.
func (c *Client) IssueView(ctx context.Context, id string) (domain.IssueView, error) {
	var out domain.IssueView
	err := c.get(ctx, "/api/issue-views/"+esc(id), nil, &out)
	return out, err
}

// IssueViewIssues is GET /api/issue-views/{id}/issues (server-evaluated view; tz IANA name,
// today YYYY-MM-DD, limit ≤100, cursor from the previous page).
func (c *Client) IssueViewIssues(ctx context.Context, id, tz, today string, limit int, cursor string) (domain.IssueViewIssues, error) {
	q := url.Values{}
	if tz != "" {
		q.Set("tz", tz)
	}
	if today != "" {
		q.Set("today", today)
	}
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	if cursor != "" {
		q.Set("cursor", cursor)
	}
	var out domain.IssueViewIssues
	err := c.get(ctx, "/api/issue-views/"+esc(id)+"/issues", q, &out)
	return out, err
}

// CreateViewRequest is POST /api/issue-views.
type CreateViewRequest struct {
	Name              string             `json:"name"`
	ScopeType         string             `json:"scope_type"` // workspace|my|project
	ScopeID           *string            `json:"scope_id,omitempty"`
	ScopeVariant      *string            `json:"scope_variant,omitempty"`
	Visibility        string             `json:"visibility"` // private|workspace
	DefinitionVersion int                `json:"definition_version"`
	Query             domain.ViewQuery   `json:"query"`
	Display           domain.ViewDisplay `json:"display"`
}

// CreateIssueView is POST /api/issue-views (201).
func (c *Client) CreateIssueView(ctx context.Context, req CreateViewRequest) (domain.IssueView, error) {
	if req.DefinitionVersion == 0 {
		req.DefinitionVersion = 1
	}
	var out domain.IssueView
	err := c.post(ctx, "/api/issue-views", req, &out)
	return out, err
}

// UpdateViewRequest is PATCH /api/issue-views/{id}; ExpectedRevision is required.
type UpdateViewRequest struct {
	Name             *string             `json:"name,omitempty"`
	Visibility       *string             `json:"visibility,omitempty"`
	Query            *domain.ViewQuery   `json:"query,omitempty"`
	Display          *domain.ViewDisplay `json:"display,omitempty"`
	ExpectedRevision int                 `json:"expected_revision"`
}

// UpdateIssueView is PATCH /api/issue-views/{id}.
func (c *Client) UpdateIssueView(ctx context.Context, id string, req UpdateViewRequest) (domain.IssueView, error) {
	if req.ExpectedRevision <= 0 {
		return domain.IssueView{}, errors.New("UpdateIssueView: ExpectedRevision is required")
	}
	var out domain.IssueView
	err := c.patch(ctx, "/api/issue-views/"+esc(id), req, &out)
	return out, err
}

// DeleteIssueView is DELETE /api/issue-views/{id}.
func (c *Client) DeleteIssueView(ctx context.Context, id string) error {
	return c.del(ctx, "/api/issue-views/"+esc(id), nil, nil)
}

// ---- pins (the caller's own sidebar pins) ----

// Pins is GET /api/pins?include=view.
func (c *Client) Pins(ctx context.Context) ([]domain.Pin, error) {
	var out []domain.Pin
	err := c.get(ctx, "/api/pins", url.Values{"include": {"view"}}, &out)
	return out, err
}

// Pin is POST /api/pins {item_type, item_id} (item_type issue|project|view).
func (c *Client) Pin(ctx context.Context, itemType, itemID string) (domain.Pin, error) {
	var out domain.Pin
	err := c.post(ctx, "/api/pins", map[string]string{"item_type": itemType, "item_id": itemID}, &out)
	return out, err
}

// Unpin is DELETE /api/pins/{itemType}/{itemId}.
func (c *Client) Unpin(ctx context.Context, itemType, itemID string) error {
	return c.del(ctx, "/api/pins/"+esc(itemType)+"/"+esc(itemID), nil, nil)
}

// PinPosition is one entry of a reorder.
type PinPosition struct {
	ID       string  `json:"id"`
	Position float64 `json:"position"`
}

// ReorderPins is PUT /api/pins/reorder.
func (c *Client) ReorderPins(ctx context.Context, items []PinPosition) error {
	return c.put(ctx, "/api/pins/reorder", map[string]any{"items": items}, nil)
}

// ---- chat (human credential only) ----

// ChatSessions is GET /api/chat/sessions (all=true includes archived).
func (c *Client) ChatSessions(ctx context.Context, all bool) ([]domain.ChatSession, error) {
	q := url.Values{}
	if all {
		q.Set("status", "all")
	}
	var out []domain.ChatSession
	err := c.get(ctx, "/api/chat/sessions", q, &out)
	return out, err
}

// ChatSession is GET /api/chat/sessions/{id}.
func (c *Client) ChatSession(ctx context.Context, id string) (domain.ChatSession, error) {
	var out domain.ChatSession
	err := c.get(ctx, "/api/chat/sessions/"+esc(id), nil, &out)
	return out, err
}

// CreateChatSession is POST /api/chat/sessions {agent_id, title, project_id}.
func (c *Client) CreateChatSession(ctx context.Context, agentID, title string, projectID *string) (domain.ChatSession, error) {
	body := map[string]any{"agent_id": agentID, "title": title}
	if projectID != nil {
		body["project_id"] = *projectID
	}
	var out domain.ChatSession
	err := c.post(ctx, "/api/chat/sessions", body, &out)
	return out, err
}

// ChatMessages is GET /api/chat/sessions/{id}/messages (full history, chronological).
func (c *Client) ChatMessages(ctx context.Context, sessionID string) ([]domain.ChatMessage, error) {
	var out []domain.ChatMessage
	err := c.get(ctx, "/api/chat/sessions/"+esc(sessionID)+"/messages", nil, &out)
	return out, err
}

// ChatMessagesPage is GET /api/chat/sessions/{id}/messages/page (newest page first; pass the
// previous page's next_cursor to walk back).
func (c *Client) ChatMessagesPage(ctx context.Context, sessionID string, limit int, beforeCreatedAt, beforeID string) (domain.ChatMessagePage, error) {
	q := url.Values{}
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	if beforeCreatedAt != "" {
		q.Set("before_created_at", beforeCreatedAt)
		q.Set("before_id", beforeID)
	}
	var out domain.ChatMessagePage
	err := c.get(ctx, "/api/chat/sessions/"+esc(sessionID)+"/messages/page", q, &out)
	return out, err
}

// SendChatMessage is POST /api/chat/sessions/{id}/messages {content}. The assistant reply
// arrives via chat:message/chat:done events (or by polling ChatMessages).
// steer=true injects the message into the in-flight turn when the agent supports it
// (PendingChatTask.CanSupplement); otherwise a busy session queues it (result Queued).
func (c *Client) SendChatMessage(ctx context.Context, sessionID, content string, steer bool) (domain.ChatSendResult, error) {
	var out domain.ChatSendResult
	err := c.post(ctx, "/api/chat/sessions/"+esc(sessionID)+"/messages", map[string]any{"content": content, "steer": steer}, &out)
	return out, err
}

// MarkChatRead is POST /api/chat/sessions/{id}/read.
func (c *Client) MarkChatRead(ctx context.Context, sessionID string) error {
	return c.post(ctx, "/api/chat/sessions/"+esc(sessionID)+"/read", nil, nil)
}

// SetChatPinned / SetChatArchived are PATCH /api/chat/sessions/{id}/pin|archive.
func (c *Client) SetChatPinned(ctx context.Context, sessionID string, pinned bool) error {
	return c.patch(ctx, "/api/chat/sessions/"+esc(sessionID)+"/pin", map[string]bool{"pinned": pinned}, nil)
}

func (c *Client) SetChatArchived(ctx context.Context, sessionID string, archived bool) error {
	return c.patch(ctx, "/api/chat/sessions/"+esc(sessionID)+"/archive", map[string]bool{"archived": archived}, nil)
}

// ---- autopilots ----

// Autopilots is GET /api/autopilots (status "" for all, or active|paused|archived).
func (c *Client) Autopilots(ctx context.Context, status string) ([]domain.Autopilot, error) {
	q := url.Values{}
	if status != "" {
		q.Set("status", status)
	}
	var out struct {
		Autopilots []domain.Autopilot `json:"autopilots"`
	}
	err := c.get(ctx, "/api/autopilots", q, &out)
	return out.Autopilots, err
}

// Autopilot is GET /api/autopilots/{id} (autopilot + triggers + collaborators).
func (c *Client) Autopilot(ctx context.Context, id string) (domain.AutopilotDetail, error) {
	var out domain.AutopilotDetail
	err := c.get(ctx, "/api/autopilots/"+esc(id), nil, &out)
	return out, err
}

// AutopilotRuns is GET /api/autopilots/{id}/runs (limit ≤100).
func (c *Client) AutopilotRuns(ctx context.Context, id string, limit, offset int) (domain.AutopilotRunList, error) {
	q := url.Values{}
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	if offset > 0 {
		q.Set("offset", strconv.Itoa(offset))
	}
	var out domain.AutopilotRunList
	err := c.get(ctx, "/api/autopilots/"+esc(id)+"/runs", q, &out)
	return out, err
}

// SetAutopilotStatus is PATCH /api/autopilots/{id} {status}: "active" enables, "paused" disables.
func (c *Client) SetAutopilotStatus(ctx context.Context, id, status string) (domain.Autopilot, error) {
	var out domain.Autopilot
	err := c.patch(ctx, "/api/autopilots/"+esc(id), map[string]string{"status": status}, &out)
	return out, err
}

// TriggerAutopilot is POST /api/autopilots/{id}/trigger (run now; requires active). A quota
// refusal is a 429 whose RetryAfter says when to try again (no automatic retry: POST).
// idempotencyKey (optional, ≤255 chars) is sent as Idempotency-Key so a retried click does not
// start a second run.
func (c *Client) TriggerAutopilot(ctx context.Context, id, idempotencyKey string) (domain.AutopilotRun, error) {
	var hdr http.Header
	if idempotencyKey != "" {
		hdr = http.Header{"Idempotency-Key": {idempotencyKey}}
	}
	var out domain.AutopilotRun
	err := c.DoWithHeaders(ctx, http.MethodPost, "/api/autopilots/"+esc(id)+"/trigger", nil, hdr, nil, &out)
	return out, err
}
