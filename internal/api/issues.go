package api

import (
	"context"
	"encoding/json"
	"net/url"
	"strconv"
	"strings"

	"github.com/theblazehen/tern-multica/internal/domain"
)

// MaxIssuePage is the server's cap for GET /api/issues limit.
const MaxIssuePage = 100

// ListIssuesParams are the GET /api/issues query parameters (server/internal/handler/issue.go
// ListIssues). Empty fields are not sent. Note: there is no include_closed/parent/order here.
type ListIssuesParams struct {
	Statuses          []string          // exact status keys
	StatusCategories  []string          // unstarted|started|done|closed (and legacy aliases)
	Priorities        []string          //
	AssigneeID        string            // exact assignee
	AssigneeIDs       []string          // any of
	AssigneeTypes     []string          // member|agent|squad
	AssigneeFilters   []domain.ActorRef // OR group, type:id
	IncludeNoAssignee bool              // adds unassigned to AssigneeFilters
	CreatorID         string            //
	CreatorFilters    []domain.ActorRef //
	CreatedByUserID   string            // created by user (incl. via their agents) or requester
	ProjectID         string            //
	ProjectIDs        []string          //
	IncludeNoProject  bool              //
	LabelIDs          []string          // ANY
	IDs               []string          // restrict to set (nil = not sent)
	TopLevelOnly      bool              // parent_issue_id IS NULL
	InvolvesUserID    string            //
	Metadata          map[string]any    // containment
	Properties        map[string][]domain.PropertyFilterValue
	OpenOnly          bool   // separate server path: all non-terminal, no paging/sort
	Blocked           bool   //
	Scheduled         bool   // start or due date set
	DateField         string // created_at|updated_at (with DateStart/DateEnd RFC3339Nano)
	DateStart         string //
	DateEnd           string //
	Q                 string // title words (AND) or number
	Sort              string // position|title|created_at|updated_at|start_date|due_date|last_activity|status|priority|property:<id>
	Direction         string // asc|desc
	Limit             int    // ≤100
	Offset            int    //
}

func csv(v []string) string { return strings.Join(v, ",") }

func actorsCSV(v []domain.ActorRef) string {
	parts := make([]string, len(v))
	for i, a := range v {
		parts[i] = a.Key()
	}
	return strings.Join(parts, ",")
}

// Values encodes the params.
func (p ListIssuesParams) Values() url.Values {
	q := url.Values{}
	set := func(k, v string) {
		if v != "" {
			q.Set(k, v)
		}
	}
	setB := func(k string, b bool) {
		if b {
			q.Set(k, "true")
		}
	}
	set("statuses", csv(p.Statuses))
	set("status_categories", csv(p.StatusCategories))
	set("priorities", csv(p.Priorities))
	set("assignee_id", p.AssigneeID)
	set("assignee_ids", csv(p.AssigneeIDs))
	set("assignee_types", csv(p.AssigneeTypes))
	set("assignee_filters", actorsCSV(p.AssigneeFilters))
	setB("include_no_assignee", p.IncludeNoAssignee)
	set("creator_id", p.CreatorID)
	set("creator_filters", actorsCSV(p.CreatorFilters))
	set("created_by_user_id", p.CreatedByUserID)
	set("project_id", p.ProjectID)
	set("project_ids", csv(p.ProjectIDs))
	setB("include_no_project", p.IncludeNoProject)
	set("label_ids", csv(p.LabelIDs))
	if p.IDs != nil {
		q.Set("ids", csv(p.IDs))
	}
	setB("top_level_only", p.TopLevelOnly)
	set("involves_user_id", p.InvolvesUserID)
	if len(p.Metadata) > 0 {
		b, _ := json.Marshal(p.Metadata)
		q.Set("metadata", string(b))
	}
	if len(p.Properties) > 0 {
		b, _ := json.Marshal(p.Properties)
		q.Set("properties", string(b))
	}
	setB("open_only", p.OpenOnly)
	setB("blocked", p.Blocked)
	setB("scheduled", p.Scheduled)
	if p.DateField != "" {
		q.Set("date_field", p.DateField)
		q.Set("date_start", p.DateStart)
		q.Set("date_end", p.DateEnd)
	}
	set("q", p.Q)
	set("sort", p.Sort)
	set("direction", p.Direction)
	if p.Limit > 0 {
		lim := p.Limit
		if lim > MaxIssuePage {
			lim = MaxIssuePage
		}
		q.Set("limit", strconv.Itoa(lim))
	}
	if p.Offset > 0 {
		q.Set("offset", strconv.Itoa(p.Offset))
	}
	return q
}

// ListIssues fetches one page.
func (c *Client) ListIssues(ctx context.Context, p ListIssuesParams) (domain.IssueList, error) {
	var out domain.IssueList
	err := c.get(ctx, "/api/issues", p.Values(), &out)
	return out, err
}

// ListAllIssues pages through GET /api/issues (limit 100, offset) until total is reached.
// onPage (optional) sees each page as it arrives.
func (c *Client) ListAllIssues(ctx context.Context, p ListIssuesParams, onPage func(page []domain.Issue, total int)) ([]domain.Issue, error) {
	if p.OpenOnly {
		l, err := c.ListIssues(ctx, p)
		if onPage != nil && err == nil {
			onPage(l.Issues, l.Total)
		}
		return l.Issues, err
	}
	p.Limit, p.Offset = MaxIssuePage, 0
	var all []domain.Issue
	for {
		l, err := c.ListIssues(ctx, p)
		if err != nil {
			return all, err
		}
		all = append(all, l.Issues...)
		if onPage != nil {
			onPage(l.Issues, l.Total)
		}
		if len(l.Issues) == 0 || len(all) >= l.Total || len(l.Issues) < p.Limit {
			return all, nil
		}
		p.Offset += len(l.Issues)
	}
}

// SearchIssues is GET /api/issues/search (limit ≤50; ranked by relevance).
func (c *Client) SearchIssues(ctx context.Context, query string, limit, offset int, includeClosed bool, projectID string) ([]domain.SearchResult, error) {
	q := url.Values{"q": {query}}
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	if offset > 0 {
		q.Set("offset", strconv.Itoa(offset))
	}
	if includeClosed {
		q.Set("include_closed", "true")
	}
	if projectID != "" {
		q.Set("project_id", projectID)
	}
	var out struct {
		Issues []domain.SearchResult `json:"issues"`
	}
	err := c.get(ctx, "/api/issues/search", q, &out)
	return out.Issues, err
}

// GetIssue fetches one issue by UUID or identifier (NW-123), with blocking/reactions/attachments.
func (c *Client) GetIssue(ctx context.Context, idOrIdent string) (domain.Issue, error) {
	var out domain.Issue
	err := c.get(ctx, "/api/issues/"+esc(idOrIdent), nil, &out)
	return out, err
}

// ListChildren is GET /api/issues/{id}/children.
func (c *Client) ListChildren(ctx context.Context, id string) ([]domain.Issue, error) {
	var out struct {
		Issues []domain.Issue `json:"issues"`
	}
	err := c.get(ctx, "/api/issues/"+esc(id)+"/children", nil, &out)
	return out.Issues, err
}

// ChildProgress is GET /api/issues/child-progress (every parent in the workspace).
func (c *Client) ChildProgress(ctx context.Context) ([]domain.ChildProgress, error) {
	var out struct {
		Progress []domain.ChildProgress `json:"progress"`
	}
	err := c.get(ctx, "/api/issues/child-progress", nil, &out)
	return out.Progress, err
}

// SubscribedIssueIDs is GET /api/issues/subscribed.
func (c *Client) SubscribedIssueIDs(ctx context.Context) ([]string, error) {
	var out struct {
		IssueIDs []string `json:"issue_ids"`
	}
	err := c.get(ctx, "/api/issues/subscribed", nil, &out)
	return out.IssueIDs, err
}

// UnreadIssueIDs is GET /api/issues/unread ({items:[{issue_id,outcome,…}], next_cursor}),
// following next_cursor.
func (c *Client) UnreadIssueIDs(ctx context.Context) ([]string, error) {
	var ids []string
	q := url.Values{}
	for range 50 {
		var out struct {
			Items []struct {
				IssueID string `json:"issue_id"`
			} `json:"items"`
			NextCursor *string `json:"next_cursor"`
		}
		if err := c.get(ctx, "/api/issues/unread", q, &out); err != nil {
			return ids, err
		}
		for _, it := range out.Items {
			ids = append(ids, it.IssueID)
		}
		if out.NextCursor == nil || *out.NextCursor == "" {
			break
		}
		q.Set("cursor", *out.NextCursor)
	}
	return ids, nil
}

// TableRows is POST /api/issues/table/rows (read-only query, page limit ≤100).
func (c *Client) TableRows(ctx context.Context, req domain.TableRowsRequest) (domain.TableRowsResponse, error) {
	var out domain.TableRowsResponse
	err := c.post(ctx, "/api/issues/table/rows", req, &out)
	return out, err
}

// TableGroups is POST /api/issues/table/groups.
func (c *Client) TableGroups(ctx context.Context, req domain.TableGroupsRequest) (domain.TableGroupsResponse, error) {
	var out domain.TableGroupsResponse
	err := c.post(ctx, "/api/issues/table/groups", req, &out)
	return out, err
}

// TableFacets is POST /api/issues/table/facets.
func (c *Client) TableFacets(ctx context.Context, req domain.TableFacetsRequest) (domain.TableFacetsResponse, error) {
	var out domain.TableFacetsResponse
	err := c.post(ctx, "/api/issues/table/facets", req, &out)
	return out, err
}

// ---- writes ----

// Nullable is an optional field that can also be cleared: a nil *Nullable leaves the field
// unchanged; Set(v) sets it; Clear() sends JSON null.
type Nullable[T any] struct {
	V    T
	Null bool
}

// Set returns a Nullable holding v.
func Set[T any](v T) *Nullable[T] { return &Nullable[T]{V: v} }

// Clear returns a Nullable that clears the field.
func Clear[T any]() *Nullable[T] { return &Nullable[T]{Null: true} }

func (n *Nullable[T]) value() any {
	if n.Null {
		return nil
	}
	return n.V
}

// CreateIssueRequest is POST /api/issues.
type CreateIssueRequest struct {
	Title         string                     `json:"title"`
	Description   *string                    `json:"description,omitempty"`
	Status        string                     `json:"status,omitempty"`
	Priority      string                     `json:"priority,omitempty"`
	AssigneeType  *string                    `json:"assignee_type,omitempty"`
	AssigneeID    *string                    `json:"assignee_id,omitempty"`
	ParentIssueID *string                    `json:"parent_issue_id,omitempty"`
	ProjectID     *string                    `json:"project_id,omitempty"`
	Stage         *int                       `json:"stage,omitempty"`
	StartDate     *string                    `json:"start_date,omitempty"`
	DueDate       *string                    `json:"due_date,omitempty"`
	BlockedBy     []string                   `json:"blocked_by,omitempty"`
	AttachmentIDs []string                   `json:"attachment_ids,omitempty"`
	LabelIDs      []string                   `json:"label_ids,omitempty"`
	Properties    map[string]json.RawMessage `json:"properties,omitempty"`
	AllowDup      bool                       `json:"allow_duplicate,omitempty"`
}

// CreateIssue is POST /api/issues (201).
func (c *Client) CreateIssue(ctx context.Context, req CreateIssueRequest) (domain.Issue, error) {
	var out domain.Issue
	err := c.post(ctx, "/api/issues", req, &out)
	return out, err
}

// IssueUpdate is the PUT /api/issues/{id} body. Key presence matters on the server: nil fields
// are omitted (unchanged); Nullable fields with Clear() send null (clear). Assignee: set both
// type and id, or Clear() both to unassign.
type IssueUpdate struct {
	Title                    *string
	Description              *string
	DescriptionBase          *string
	Status                   *string
	Priority                 *string
	AssigneeType             *Nullable[string]
	AssigneeID               *Nullable[string]
	Position                 *float64
	StartDate                *Nullable[string] // YYYY-MM-DD
	DueDate                  *Nullable[string]
	ParentIssueID            *Nullable[string]
	ProjectID                *Nullable[string]
	Stage                    *Nullable[int]
	AttachmentIDs            []string
	BlockedBy                []string // add blockers
	RemoveBlockedBy          []string // remove blockers
	DuplicateOfIssueID       *string  // marks duplicate (status becomes cancelled); not in batch
	SuppressRun              bool     // apply without starting an agent run
	StopPreviousAssigneeRuns bool
	EnterWorkflowStep        bool
	ExpectedRevision         *int64 // optimistic concurrency (409 revision_conflict)
}

// Map renders the body with exact key presence.
func (u IssueUpdate) Map() map[string]any {
	m := map[string]any{}
	if u.Title != nil {
		m["title"] = *u.Title
	}
	if u.Description != nil {
		m["description"] = *u.Description
	}
	if u.DescriptionBase != nil {
		m["description_base"] = *u.DescriptionBase
	}
	if u.Status != nil {
		m["status"] = *u.Status
	}
	if u.Priority != nil {
		m["priority"] = *u.Priority
	}
	if u.AssigneeType != nil {
		m["assignee_type"] = u.AssigneeType.value()
	}
	if u.AssigneeID != nil {
		m["assignee_id"] = u.AssigneeID.value()
	}
	if u.Position != nil {
		m["position"] = *u.Position
	}
	if u.StartDate != nil {
		m["start_date"] = u.StartDate.value()
	}
	if u.DueDate != nil {
		m["due_date"] = u.DueDate.value()
	}
	if u.ParentIssueID != nil {
		m["parent_issue_id"] = u.ParentIssueID.value()
	}
	if u.ProjectID != nil {
		m["project_id"] = u.ProjectID.value()
	}
	if u.Stage != nil {
		m["stage"] = u.Stage.value()
	}
	if u.AttachmentIDs != nil {
		m["attachment_ids"] = u.AttachmentIDs
	}
	if u.BlockedBy != nil {
		m["blocked_by"] = u.BlockedBy
	}
	if u.RemoveBlockedBy != nil {
		m["remove_blocked_by"] = u.RemoveBlockedBy
	}
	if u.DuplicateOfIssueID != nil {
		m["duplicate_of_issue_id"] = *u.DuplicateOfIssueID
	}
	if u.SuppressRun {
		m["suppress_run"] = true
	}
	if u.StopPreviousAssigneeRuns {
		m["stop_previous_assignee_runs"] = true
	}
	if u.EnterWorkflowStep {
		m["enter_workflow_step"] = true
	}
	if u.ExpectedRevision != nil {
		m["expected_revision"] = *u.ExpectedRevision
	}
	return m
}

// MarshalJSON renders Map.
func (u IssueUpdate) MarshalJSON() ([]byte, error) { return json.Marshal(u.Map()) }

// UpdateIssue is PUT /api/issues/{id}.
func (c *Client) UpdateIssue(ctx context.Context, id string, u IssueUpdate) (domain.Issue, error) {
	var out domain.Issue
	err := c.put(ctx, "/api/issues/"+esc(id), u, &out)
	return out, err
}

// SetStatus changes the status (key).
func (c *Client) SetStatus(ctx context.Context, id, status string) (domain.Issue, error) {
	return c.UpdateIssue(ctx, id, IssueUpdate{Status: &status})
}

// Assign sets the assignee (typ member|agent|squad); empty typ/id unassigns. suppressRun
// applies the change without starting an agent run (the web UI's "don't start" choice).
func (c *Client) Assign(ctx context.Context, id, typ, assigneeID string, suppressRun bool) (domain.Issue, error) {
	u := IssueUpdate{SuppressRun: suppressRun}
	if typ == "" || assigneeID == "" {
		u.AssigneeType, u.AssigneeID = Clear[string](), Clear[string]()
	} else {
		u.AssigneeType, u.AssigneeID = Set(typ), Set(assigneeID)
	}
	return c.UpdateIssue(ctx, id, u)
}

// MoveRequest is POST /api/issues/{id}/move (board drop). BeforeID/AfterID are required keys:
// nil sends null (list edge).
type MoveRequest struct {
	Status                   *string
	AssigneeType             *Nullable[string]
	AssigneeID               *Nullable[string]
	ParentIssueID            *Nullable[string]
	ProjectID                *Nullable[string]
	BeforeID                 *string
	AfterID                  *string
	ExpectedRevision         *int64
	StopPreviousAssigneeRuns bool
}

// MarshalJSON renders the allowed keys only.
func (m MoveRequest) MarshalJSON() ([]byte, error) {
	out := map[string]any{"before_id": m.BeforeID, "after_id": m.AfterID}
	if m.Status != nil {
		out["status"] = *m.Status
	}
	if m.AssigneeType != nil {
		out["assignee_type"] = m.AssigneeType.value()
	}
	if m.AssigneeID != nil {
		out["assignee_id"] = m.AssigneeID.value()
	}
	if m.ParentIssueID != nil {
		out["parent_issue_id"] = m.ParentIssueID.value()
	}
	if m.ProjectID != nil {
		out["project_id"] = m.ProjectID.value()
	}
	if m.ExpectedRevision != nil {
		out["expected_revision"] = *m.ExpectedRevision
	}
	if m.StopPreviousAssigneeRuns {
		out["stop_previous_assignee_runs"] = true
	}
	return json.Marshal(out)
}

// MoveIssue is POST /api/issues/{id}/move.
func (c *Client) MoveIssue(ctx context.Context, id string, m MoveRequest) (domain.Issue, error) {
	var out domain.Issue
	err := c.post(ctx, "/api/issues/"+esc(id)+"/move", m, &out)
	return out, err
}

// BatchLabels is the labels op of a batch update.
type BatchLabels struct {
	Add    []string `json:"add,omitempty"`
	Remove []string `json:"remove,omitempty"`
	Clear  bool     `json:"clear,omitempty"`
}

// BatchProperties is the properties op of a batch update.
type BatchProperties struct {
	Set   map[string]json.RawMessage `json:"set,omitempty"`
	Unset []string                   `json:"unset,omitempty"`
}

// BatchUpdateRequest is POST /api/issues/batch-update.
type BatchUpdateRequest struct {
	IssueIDs   []string         `json:"issue_ids"`
	Updates    IssueUpdate      `json:"updates"`
	Labels     *BatchLabels     `json:"labels,omitempty"`
	Properties *BatchProperties `json:"properties,omitempty"`
	DryRun     bool             `json:"dry_run,omitempty"`
}

// BatchUpdate is POST /api/issues/batch-update.
func (c *Client) BatchUpdate(ctx context.Context, req BatchUpdateRequest) (domain.BatchUpdateResult, error) {
	var out domain.BatchUpdateResult
	err := c.post(ctx, "/api/issues/batch-update", req, &out)
	return out, err
}

// DeleteIssue is DELETE /api/issues/{id}.
func (c *Client) DeleteIssue(ctx context.Context, id string) error {
	return c.del(ctx, "/api/issues/"+esc(id), nil, nil)
}

// MarkIssueRead / MarkIssueUnread are POST /api/issues/{id}/read|unread.
func (c *Client) MarkIssueRead(ctx context.Context, id string) error {
	return c.post(ctx, "/api/issues/"+esc(id)+"/read", nil, nil)
}

func (c *Client) MarkIssueUnread(ctx context.Context, id string) error {
	return c.post(ctx, "/api/issues/"+esc(id)+"/unread", nil, nil)
}

// Subscribe / Unsubscribe the caller to/from an issue.
func (c *Client) Subscribe(ctx context.Context, id string) error {
	return c.post(ctx, "/api/issues/"+esc(id)+"/subscribe", nil, nil)
}

func (c *Client) Unsubscribe(ctx context.Context, id string) error {
	return c.post(ctx, "/api/issues/"+esc(id)+"/unsubscribe", nil, nil)
}

// ---- comments, timeline ----

// CommentListOptions are GET /api/issues/{id}/comments options (all optional).
type CommentListOptions struct {
	Since     string // RFC3339
	Thread    string // comment id → whole thread
	RootsOnly bool
	Fold      bool // collapse resolved threads
}

// ListComments returns comments oldest first (the full list by default).
func (c *Client) ListComments(ctx context.Context, issueID string, o CommentListOptions) ([]domain.Comment, error) {
	q := url.Values{}
	if o.Since != "" {
		q.Set("since", o.Since)
	}
	if o.Thread != "" {
		q.Set("thread", o.Thread)
	}
	if o.RootsOnly {
		q.Set("roots_only", "true")
	}
	if o.Fold {
		q.Set("fold", "true")
	}
	var out []domain.Comment
	err := c.get(ctx, "/api/issues/"+esc(issueID)+"/comments", q, &out)
	return out, err
}

// CreateCommentRequest is POST /api/issues/{id}/comments.
type CreateCommentRequest struct {
	Content          string   `json:"content"`
	Type             string   `json:"type,omitempty"` // comment|progress_update
	ParentID         *string  `json:"parent_id,omitempty"`
	AttachmentIDs    []string `json:"attachment_ids,omitempty"`
	SuppressAgentIDs []string `json:"suppress_agent_ids,omitempty"`
	SteerTaskIDs     []string `json:"steer_task_ids,omitempty"`
}

// CreateComment is POST /api/issues/{id}/comments (201). Content starting with /note never
// triggers agents.
func (c *Client) CreateComment(ctx context.Context, issueID string, req CreateCommentRequest) (domain.Comment, error) {
	var out domain.Comment
	err := c.post(ctx, "/api/issues/"+esc(issueID)+"/comments", req, &out)
	return out, err
}

// UpdateComment is PUT /api/comments/{id} (author or admin).
func (c *Client) UpdateComment(ctx context.Context, commentID, content string, expectedRevision *int64) (domain.Comment, error) {
	body := map[string]any{"content": content}
	if expectedRevision != nil {
		body["expected_revision"] = *expectedRevision
	}
	var out domain.Comment
	err := c.put(ctx, "/api/comments/"+esc(commentID), body, &out)
	return out, err
}

// DeleteComment is DELETE /api/comments/{id} (a comment with replies becomes a tombstone).
func (c *Client) DeleteComment(ctx context.Context, commentID string) error {
	return c.del(ctx, "/api/comments/"+esc(commentID), nil, nil)
}

// ResolveComment / UnresolveComment are POST|DELETE /api/comments/{id}/resolve.
func (c *Client) ResolveComment(ctx context.Context, commentID string) (domain.Comment, error) {
	var out domain.Comment
	err := c.post(ctx, "/api/comments/"+esc(commentID)+"/resolve", nil, &out)
	return out, err
}

func (c *Client) UnresolveComment(ctx context.Context, commentID string) (domain.Comment, error) {
	var out domain.Comment
	err := c.del(ctx, "/api/comments/"+esc(commentID)+"/resolve", nil, &out)
	return out, err
}

// AddReaction / RemoveReaction are POST|DELETE /api/comments/{id}/reactions {emoji}.
func (c *Client) AddReaction(ctx context.Context, commentID, emoji string) (domain.Reaction, error) {
	var out domain.Reaction
	err := c.post(ctx, "/api/comments/"+esc(commentID)+"/reactions", map[string]string{"emoji": emoji}, &out)
	return out, err
}

func (c *Client) RemoveReaction(ctx context.Context, commentID, emoji string) error {
	return c.del(ctx, "/api/comments/"+esc(commentID)+"/reactions", map[string]string{"emoji": emoji}, nil)
}

// Timeline is GET /api/issues/{id}/timeline (comments + activity, oldest first, unpaginated).
func (c *Client) Timeline(ctx context.Context, issueID string) ([]domain.TimelineEntry, error) {
	var out []domain.TimelineEntry
	err := c.get(ctx, "/api/issues/"+esc(issueID)+"/timeline", nil, &out)
	return out, err
}

// ---- labels, properties ----

// ListLabels is GET /api/labels?resource_type=issue.
func (c *Client) ListLabels(ctx context.Context) ([]domain.Label, error) {
	var out struct {
		Labels []domain.Label `json:"labels"`
	}
	err := c.get(ctx, "/api/labels", url.Values{"resource_type": {"issue"}}, &out)
	return out.Labels, err
}

// IssueLabels is GET /api/issues/{id}/labels.
func (c *Client) IssueLabels(ctx context.Context, issueID string) (domain.IssueLabels, error) {
	var out domain.IssueLabels
	err := c.get(ctx, "/api/issues/"+esc(issueID)+"/labels", nil, &out)
	return out, err
}

// AttachLabel is POST /api/issues/{id}/labels {label_id}; returns the issue's labels.
func (c *Client) AttachLabel(ctx context.Context, issueID, labelID string) (domain.IssueLabels, error) {
	var out domain.IssueLabels
	err := c.post(ctx, "/api/issues/"+esc(issueID)+"/labels", map[string]string{"label_id": labelID}, &out)
	return out, err
}

// DetachLabel is DELETE /api/issues/{id}/labels/{labelId}.
func (c *Client) DetachLabel(ctx context.Context, issueID, labelID string) (domain.IssueLabels, error) {
	var out domain.IssueLabels
	err := c.del(ctx, "/api/issues/"+esc(issueID)+"/labels/"+esc(labelID), nil, &out)
	return out, err
}

// ListProperties is GET /api/properties (active definitions).
func (c *Client) ListProperties(ctx context.Context, includeArchived bool) ([]domain.PropertyDef, error) {
	q := url.Values{}
	if includeArchived {
		q.Set("include_archived", "true")
	}
	var out struct {
		Properties []domain.PropertyDef `json:"properties"`
	}
	err := c.get(ctx, "/api/properties", q, &out)
	return out.Properties, err
}

// IssueProperties is the response of property set/unset.
type IssueProperties struct {
	Properties    map[string]json.RawMessage `json:"properties"`
	IssueRevision int64                      `json:"issue_revision"`
}

// SetIssueProperty is PUT /api/issues/{id}/properties/{pid} {value}. Value types per property
// type: text/url/date/select/actor string, number float, checkbox bool, multi_* []string.
func (c *Client) SetIssueProperty(ctx context.Context, issueID, propertyID string, value any) (IssueProperties, error) {
	var out IssueProperties
	err := c.put(ctx, "/api/issues/"+esc(issueID)+"/properties/"+esc(propertyID), map[string]any{"value": value}, &out)
	return out, err
}

// DeleteIssueProperty is DELETE /api/issues/{id}/properties/{pid}.
func (c *Client) DeleteIssueProperty(ctx context.Context, issueID, propertyID string) (IssueProperties, error) {
	var out IssueProperties
	err := c.del(ctx, "/api/issues/"+esc(issueID)+"/properties/"+esc(propertyID), nil, &out)
	return out, err
}

// ---- issue side panels ----

// ListAttachments is GET /api/issues/{id}/attachments (issue + comment files).
func (c *Client) ListAttachments(ctx context.Context, issueID string) ([]domain.Attachment, error) {
	var out []domain.Attachment
	err := c.get(ctx, "/api/issues/"+esc(issueID)+"/attachments", nil, &out)
	return out, err
}

// GetAttachment is GET /api/attachments/{id}: always carries a freshly signed download_url.
func (c *Client) GetAttachment(ctx context.Context, id string) (domain.Attachment, error) {
	var out domain.Attachment
	err := c.get(ctx, "/api/attachments/"+esc(id), nil, &out)
	return out, err
}

// AttachmentDownloadURL is the stable authenticated download path (302 to a signed URL or the
// bytes); it needs the Bearer header, so hand GetAttachment's download_url to a browser instead.
func (c *Client) AttachmentDownloadURL(id string) string {
	return c.URL("/api/attachments/"+esc(id)+"/download", nil)
}

// IssuePullRequests is GET /api/issues/{id}/pull-requests.
func (c *Client) IssuePullRequests(ctx context.Context, issueID string) (domain.IssuePullRequests, error) {
	var out domain.IssuePullRequests
	err := c.get(ctx, "/api/issues/"+esc(issueID)+"/pull-requests", nil, &out)
	return out, err
}

// WorkspacePullRequests is GET /api/issues/pull-requests (summaries with issue_id).
func (c *Client) WorkspacePullRequests(ctx context.Context) ([]domain.PullRequest, error) {
	var out struct {
		PullRequests []domain.PullRequest `json:"pull_requests"`
	}
	err := c.get(ctx, "/api/issues/pull-requests", nil, &out)
	return out.PullRequests, err
}

// IssueUsage is GET /api/issues/{id}/usage.
func (c *Client) IssueUsage(ctx context.Context, issueID string) (domain.Usage, error) {
	var out domain.Usage
	err := c.get(ctx, "/api/issues/"+esc(issueID)+"/usage", nil, &out)
	return out, err
}

// TaskRuns is GET /api/issues/{id}/task-runs (newest first). scope: "" (issue) or "subtree".
func (c *Client) TaskRuns(ctx context.Context, issueID, scope string) ([]domain.Task, error) {
	q := url.Values{}
	if scope != "" {
		q.Set("scope", scope)
	}
	var out []domain.Task
	err := c.get(ctx, "/api/issues/"+esc(issueID)+"/task-runs", q, &out)
	return out, err
}

// ActiveTasks is GET /api/issues/{id}/active-task.
func (c *Client) ActiveTasks(ctx context.Context, issueID string) ([]domain.Task, error) {
	var out domain.ActiveTasks
	err := c.get(ctx, "/api/issues/"+esc(issueID)+"/active-task", nil, &out)
	return out.Tasks, err
}

// TaskMessages is GET /api/tasks/{id}/messages (transcript; since = last seen seq, 0 for all).
func (c *Client) TaskMessages(ctx context.Context, taskID string, since int) ([]domain.TaskMessage, error) {
	q := url.Values{}
	if since > 0 {
		q.Set("since", strconv.Itoa(since))
	}
	var out []domain.TaskMessage
	err := c.get(ctx, "/api/tasks/"+esc(taskID)+"/messages", q, &out)
	return out, err
}

// AgentTaskSnapshot is GET /api/agent-task-snapshot: every active task plus each agent's latest
// finished one.
func (c *Client) AgentTaskSnapshot(ctx context.Context) ([]domain.Task, error) {
	var out []domain.Task
	err := c.get(ctx, "/api/agent-task-snapshot", nil, &out)
	return out, err
}

// WorkingAgents is GET /api/working-agents?type=issue (issue_ids = issues with running runs).
func (c *Client) WorkingAgents(ctx context.Context) ([]domain.WorkingAgent, error) {
	var out []domain.WorkingAgent
	err := c.get(ctx, "/api/working-agents", url.Values{"type": {"issue"}}, &out)
	return out, err
}

// Subscribers is GET /api/issues/{id}/subscribers.
func (c *Client) Subscribers(ctx context.Context, issueID string) ([]domain.Subscriber, error) {
	var out []domain.Subscriber
	err := c.get(ctx, "/api/issues/"+esc(issueID)+"/subscribers", nil, &out)
	return out, err
}

// WorkflowHandoff is GET /api/issues/{id}/workflow-handoff?status= (preview before a status change).
func (c *Client) WorkflowHandoff(ctx context.Context, issueID, status string) (domain.WorkflowHandoff, error) {
	var out domain.WorkflowHandoff
	err := c.get(ctx, "/api/issues/"+esc(issueID)+"/workflow-handoff", url.Values{"status": {status}}, &out)
	return out, err
}
