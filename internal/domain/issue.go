package domain

import "encoding/json"

// Priority values (server/internal/handler/issue.go validIssuePriorities).
type Priority string

const (
	PriorityUrgent Priority = "urgent"
	PriorityHigh   Priority = "high"
	PriorityMedium Priority = "medium"
	PriorityLow    Priority = "low"
	PriorityNone   Priority = "none"
)

// Priorities in display order (urgent first), as the web UI lists them.
var Priorities = []Priority{PriorityUrgent, PriorityHigh, PriorityMedium, PriorityLow, PriorityNone}

// Rank orders priorities for sorting: urgent=0 … none=4; unknown values sort with none.
func (p Priority) Rank() int {
	for i, q := range Priorities {
		if p == q {
			return i
		}
	}
	return len(Priorities) - 1
}

// StatusCategory is the legacy seven-value lifecycle enum every status (built-in or custom)
// maps onto (status_category on issues, category on issue-statuses).
type StatusCategory string

const (
	CategoryBacklog    StatusCategory = "backlog"
	CategoryTodo       StatusCategory = "todo"
	CategoryInProgress StatusCategory = "in_progress"
	CategoryInReview   StatusCategory = "in_review"
	CategoryBlocked    StatusCategory = "blocked"
	CategoryDone       StatusCategory = "done"
	CategoryCancelled  StatusCategory = "cancelled"
)

// Categories in workflow order.
var Categories = []StatusCategory{CategoryBacklog, CategoryTodo, CategoryInProgress, CategoryInReview, CategoryBlocked, CategoryDone, CategoryCancelled}

// Closed reports done/cancelled.
func (c StatusCategory) Closed() bool { return c == CategoryDone || c == CategoryCancelled }

// Rank is the category's position in Categories (unknown last).
func (c StatusCategory) Rank() int {
	for i, q := range Categories {
		if c == q {
			return i
		}
	}
	return len(Categories)
}

// Actor types used by assignee_type, creator_type, author_type, actor_type.
const (
	ActorMember = "member"
	ActorAgent  = "agent"
	ActorSquad  = "squad"
	ActorSystem = "system"
)

// IssueRef is a compact reference to another issue.
type IssueRef struct {
	ID         string `json:"id"`
	Identifier string `json:"identifier"`
	Title      string `json:"title"`
	Status     string `json:"status"`
}

// IssueBlocker is one entry of blocked_by / blocking (issue_blocker.go IssueBlockerResponse).
type IssueBlocker struct {
	IssueRef
	Via    string `json:"via"`
	Closed bool   `json:"closed"`
}

// IssueReaction is an emoji reaction on the issue body.
type IssueReaction struct {
	ID        string `json:"id"`
	IssueID   string `json:"issue_id"`
	ActorType string `json:"actor_type"`
	ActorID   string `json:"actor_id"`
	Emoji     string `json:"emoji"`
	CreatedAt Time   `json:"created_at"`
}

// Issue is server/internal/handler/issue.go IssueResponse.
type Issue struct {
	ID             string         `json:"id"`
	WorkspaceID    string         `json:"workspace_id"`
	Number         int            `json:"number"`
	Identifier     string         `json:"identifier"`
	Title          string         `json:"title"`
	Description    *string        `json:"description"`
	Status         string         `json:"status"`
	StatusCategory StatusCategory `json:"status_category,omitempty"`
	StatusName     string         `json:"status_name"`
	Priority       Priority       `json:"priority"`
	AssigneeType   *string        `json:"assignee_type"`
	AssigneeID     *string        `json:"assignee_id"`
	CreatorType    string         `json:"creator_type"`
	CreatorID      string         `json:"creator_id"`
	RequesterID    *string        `json:"requester_id"`
	ParentIssueID  *string        `json:"parent_issue_id"`
	BlockedBy      []IssueBlocker `json:"blocked_by"`
	BlockedCount   int            `json:"blocked_count"`
	// Blocking is only filled on the detail read (GET /api/issues/{id}).
	Blocking            *[]IssueBlocker            `json:"blocking,omitempty"`
	DuplicateOf         *IssueRef                  `json:"duplicate_of"`
	ProjectID           *string                    `json:"project_id"`
	Position            float64                    `json:"position"`
	Stage               *int                       `json:"stage"`
	StartDate           Time                       `json:"start_date"`
	DueDate             Time                       `json:"due_date"`
	CreatedAt           Time                       `json:"created_at"`
	UpdatedAt           Time                       `json:"updated_at"`
	Revision            int64                      `json:"revision"`
	DescriptionRevision *int64                     `json:"description_revision,omitempty"`
	LastActivityAt      Time                       `json:"last_activity_at"`
	Metadata            map[string]any             `json:"metadata"`
	Properties          map[string]json.RawMessage `json:"properties"`
	Reactions           []IssueReaction            `json:"reactions,omitempty"`
	Attachments         []Attachment               `json:"attachments,omitempty"`
	// Labels is nil when the endpoint did not include labels (omitempty on the server).
	Labels        *[]Label        `json:"labels,omitempty"`
	SourceContext json.RawMessage `json:"source_context,omitempty"`
	RunOutcome    json.RawMessage `json:"run_outcome,omitempty"`

	// Synthetic marks fixture-only data authored by tools/gendemo/genbig (never set by the server).
	Synthetic bool `json:"synthetic,omitempty"`
}

// Assignee returns (type, id) or ("", "") when unassigned.
func (i *Issue) Assignee() (string, string) {
	if i.AssigneeType == nil || i.AssigneeID == nil || *i.AssigneeID == "" {
		return "", ""
	}
	return *i.AssigneeType, *i.AssigneeID
}

// Project returns the project id or "".
func (i *Issue) Project() string { return deref(i.ProjectID) }

// Parent returns the parent issue id or "".
func (i *Issue) Parent() string { return deref(i.ParentIssueID) }

// Desc returns the description or "".
func (i *Issue) Desc() string { return deref(i.Description) }

// LabelIDs returns the attached label ids (nil when labels were not loaded).
func (i *Issue) LabelIDs() []string {
	if i.Labels == nil {
		return nil
	}
	out := make([]string, len(*i.Labels))
	for k, l := range *i.Labels {
		out[k] = l.ID
	}
	return out
}

// Category returns status_category, falling back to the built-in mapping of status keys.
func (i *Issue) Category() StatusCategory {
	if i.StatusCategory != "" {
		return i.StatusCategory
	}
	return StatusCategory(i.Status)
}

// IsBlocked reports open blockers.
func (i *Issue) IsBlocked() bool {
	for _, b := range i.BlockedBy {
		if !b.Closed {
			return true
		}
	}
	return false
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// IssueList is GET /api/issues: {issues, total} (+ created_by_user_id echo).
type IssueList struct {
	Issues []Issue `json:"issues"`
	Total  int     `json:"total"`
}

// ChildProgress is one row of GET /api/issues/child-progress.
type ChildProgress struct {
	ParentIssueID string `json:"parent_issue_id"`
	Total         int    `json:"total"`
	Done          int    `json:"done"`
}

// Label is server/internal/handler/label.go LabelResponse.
type Label struct {
	ID           string `json:"id"`
	WorkspaceID  string `json:"workspace_id"`
	ResourceType string `json:"resource_type"`
	Name         string `json:"name"`
	Description  string `json:"description"`
	Color        string `json:"color"`
	UsageCount   int64  `json:"usage_count"`
	CreatedAt    Time   `json:"created_at"`
	UpdatedAt    Time   `json:"updated_at"`
}

// IssueLabels is GET /api/issues/{id}/labels.
type IssueLabels struct {
	IssueRevision int64   `json:"issue_revision"`
	Labels        []Label `json:"labels"`
}
