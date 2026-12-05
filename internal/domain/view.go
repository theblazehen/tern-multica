package domain

import (
	"bytes"
	"encoding/json"
	"fmt"
)

// ActorRef identifies a member (user id), agent or squad.
type ActorRef struct {
	Type string `json:"type"`
	ID   string `json:"id"`
}

// Key renders "type:id".
func (a ActorRef) Key() string { return a.Type + ":" + a.ID }

// PropertyFilterValue is a custom-property filter member: either a bare value (option id,
// "true"/"false", "__none__" for unset, a number string, an actor "member:<id>") or an operator
// {op, value} with op ∈ contains|gt|gte|lt|lte|before|after.
type PropertyFilterValue struct {
	Eq string
	Op string // "" for a bare value
}

// NoPropertyValue is the "is empty" member for property filters.
const NoPropertyValue = "__none__"

// FilterNone is the "no value" member for assignee/project in advanced conditions.
const FilterNone = "none"

func (v PropertyFilterValue) MarshalJSON() ([]byte, error) {
	if v.Op == "" {
		return json.Marshal(v.Eq)
	}
	return json.Marshal(struct {
		Op    string `json:"op"`
		Value string `json:"value"`
	}{v.Op, v.Eq})
}

func (v *PropertyFilterValue) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	if len(b) > 0 && b[0] == '"' {
		v.Op = ""
		return json.Unmarshal(b, &v.Eq)
	}
	var o struct {
		Op    string          `json:"op"`
		Value json.RawMessage `json:"value"`
	}
	if err := json.Unmarshal(b, &o); err != nil {
		return fmt.Errorf("property filter value: %w", err)
	}
	v.Op = o.Op
	var s string
	if json.Unmarshal(o.Value, &s) == nil {
		v.Eq = s
	} else {
		v.Eq = string(bytes.TrimSpace(o.Value))
	}
	return nil
}

// DateFilter is the created/updated condition: a preset (today|last_3_days|last_7_days) or an
// inclusive local-day range From..To (YYYY-MM-DD).
type DateFilter struct {
	Field  string `json:"field"` // created_at|updated_at
	Preset string `json:"preset,omitempty"`
	From   string `json:"from,omitempty"`
	To     string `json:"to,omitempty"`
}

// AdvancedNode is the advanced filter tree: a group {type:"group", match:"all"|"any",
// children} or a condition {type:"condition", field, negated, values}. Field is a dimension
// (status|priority|assignee|creator|project|projectStatus|label|relation|dueDate) or
// "property:<defId>". Actor values are "member:<id>"/"agent:<id>"/"squad:<id>".
type AdvancedNode struct {
	Type     string                `json:"type"`
	ID       string                `json:"id,omitempty"`
	Match    string                `json:"match,omitempty"`
	Children []AdvancedNode        `json:"children,omitempty"`
	Field    string                `json:"field,omitempty"`
	Negated  bool                  `json:"negated,omitempty"`
	Values   []PropertyFilterValue `json:"values,omitempty"`
}

// ViewQuery is a saved view's `query` (packages/core/issue-views/definition.ts), which is also the
// web UI's filter state. Empty slices mean "no filter" on that dimension.
type ViewQuery struct {
	StatusFilters        []string                         `json:"statusFilters"`
	PriorityFilters      []string                         `json:"priorityFilters"`
	AssigneeFilters      []ActorRef                       `json:"assigneeFilters"`
	IncludeNoAssignee    bool                             `json:"includeNoAssignee"`
	CreatorFilters       []ActorRef                       `json:"creatorFilters"`
	ProjectFilters       []string                         `json:"projectFilters"`
	IncludeNoProject     bool                             `json:"includeNoProject"`
	ProjectStatusFilters []string                         `json:"projectStatusFilters"`
	LabelFilters         []string                         `json:"labelFilters"`
	RelationFilters      []string                         `json:"relationFilters"` // assigned|created|my_agents|subscribed|blocked
	DueDateFilters       []string                         `json:"dueDateFilters"`  // overdue|today|this_week|next_7_days|none
	NegatedFilters       []string                         `json:"negatedFilters"`  // dimension names
	PropertyFilters      map[string][]PropertyFilterValue `json:"propertyFilters"`
	AdvancedFilter       *AdvancedNode                    `json:"advancedFilter"`
	AgentRunningFilter   bool                             `json:"agentRunningFilter"`
	AgentIdleFilter      bool                             `json:"agentIdleFilter"`
	UnreadFilter         bool                             `json:"unreadFilter"`
	DateFilter           *DateFilter                      `json:"dateFilter"`
}

// Negated reports whether a dimension is negated ("is not").
func (q *ViewQuery) Negated(dim string) bool {
	for _, d := range q.NegatedFilters {
		if d == dim {
			return true
		}
	}
	return false
}

// Filter dimensions (negatedFilters values and advanced condition fields).
const (
	DimStatus        = "status"
	DimPriority      = "priority"
	DimAssignee      = "assignee"
	DimCreator       = "creator"
	DimProject       = "project"
	DimProjectStatus = "projectStatus"
	DimLabel         = "label"
	DimRelation      = "relation"
	DimDueDate       = "dueDate"
)

// TableColumn is a table display column.
type TableColumn struct {
	Key   string `json:"key"`
	Width *int   `json:"width,omitempty"`
}

// ViewDisplay is a saved view's `display`. Missing keys take the web defaults (see
// DefaultDisplay).
type ViewDisplay struct {
	ShowSubIssues      *bool           `json:"showSubIssues,omitempty"`
	ViewMode           string          `json:"viewMode,omitempty"` // board|list|table|gantt|swimlane
	Grouping           string          `json:"grouping,omitempty"` // status|assignee|project|property:<id>
	SortBy             string          `json:"sortBy,omitempty"`
	SortDirection      string          `json:"sortDirection,omitempty"`
	CardProperties     map[string]bool `json:"cardProperties,omitempty"`
	CardPropertyIDs    []string        `json:"cardPropertyIds,omitempty"`
	TableColumns       []TableColumn   `json:"tableColumns,omitempty"`
	TableGrouping      string          `json:"tableGrouping,omitempty"`
	TableHierarchy     *bool           `json:"tableHierarchy,omitempty"`
	TableCalculation   string          `json:"tableCalculation,omitempty"`
	SwimlaneGrouping   string          `json:"swimlaneGrouping,omitempty"`
	GanttZoom          string          `json:"ganttZoom,omitempty"`
	GanttShowCompleted *bool           `json:"ganttShowCompleted,omitempty"`
}

// DefaultDisplay returns the web UI's store defaults (view-store.ts): board grouped by status,
// sorted by updated_at desc, sub-issues shown.
func DefaultDisplay() ViewDisplay {
	return ViewDisplay{ShowSubIssues: new(true), ViewMode: "board", Grouping: "status", SortBy: "updated_at", SortDirection: "desc", TableGrouping: "none", TableHierarchy: new(true), SwimlaneGrouping: "assignee"}
}

// WithDefaults fills unset keys from DefaultDisplay and applies the web UI's rule that manual
// (position) order is only valid when grouped by status.
func (d ViewDisplay) WithDefaults() ViewDisplay {
	def := DefaultDisplay()
	if d.ShowSubIssues == nil {
		d.ShowSubIssues = def.ShowSubIssues
	}
	if d.ViewMode == "" {
		d.ViewMode = def.ViewMode
	}
	if d.Grouping == "" {
		d.Grouping = def.Grouping
	}
	if d.SortBy == "" {
		d.SortBy, d.SortDirection = def.SortBy, def.SortDirection
	}
	if d.SortDirection == "" {
		d.SortDirection = DefaultSortDirection(d.SortBy)
	}
	if d.SortBy == "position" && d.Grouping != "status" {
		d.SortBy, d.SortDirection = "updated_at", "desc"
	}
	if d.TableGrouping == "" {
		d.TableGrouping = def.TableGrouping
	}
	if d.TableHierarchy == nil {
		d.TableHierarchy = def.TableHierarchy
	}
	if d.SwimlaneGrouping == "" {
		d.SwimlaneGrouping = def.SwimlaneGrouping
	}
	return d
}

// DefaultSortDirection: created_at/updated_at/last_activity default to desc, others asc.
func DefaultSortDirection(field string) string {
	switch field {
	case "created_at", "updated_at", "last_activity":
		return "desc"
	}
	return "asc"
}

// IssueView is IssueViewResponse (GET /api/issue-views?scope_type=…, bare array).
// ScopeType: workspace|my|project; Visibility: private|workspace.
type IssueView struct {
	ID                string          `json:"id"`
	WorkspaceID       string          `json:"workspace_id"`
	OwnerID           string          `json:"owner_id"`
	Name              string          `json:"name"`
	ScopeType         string          `json:"scope_type"`
	ScopeID           *string         `json:"scope_id"`
	ScopeVariant      *string         `json:"scope_variant"`
	Visibility        string          `json:"visibility"`
	DefinitionVersion int             `json:"definition_version"`
	Query             json.RawMessage `json:"query"`
	Display           json.RawMessage `json:"display"`
	Revision          int             `json:"revision"`
	CreatedAt         Time            `json:"created_at"`
	UpdatedAt         Time            `json:"updated_at"`
	Synthetic         bool            `json:"synthetic,omitempty"`
}

// Definition decodes query and display (unknown keys ignored, display defaults applied).
func (v *IssueView) Definition() (ViewQuery, ViewDisplay, error) {
	var q ViewQuery
	var d ViewDisplay
	if len(v.Query) > 0 && string(v.Query) != "null" {
		if err := json.Unmarshal(v.Query, &q); err != nil {
			return q, d, fmt.Errorf("view %s query: %w", v.ID, err)
		}
	}
	if len(v.Display) > 0 && string(v.Display) != "null" {
		if err := json.Unmarshal(v.Display, &d); err != nil {
			return q, d, fmt.Errorf("view %s display: %w", v.ID, err)
		}
	}
	return q, d.WithDefaults(), nil
}

// BuiltinViews are the web UI's pseudo-views (builtin-issue-views.ts), not stored server-side.
var BuiltinViews = []struct {
	ID    string
	Name  string
	Query ViewQuery
}{
	{"all_issues", "All issues", ViewQuery{}},
	{"my_work", "My work", ViewQuery{RelationFilters: []string{"assigned", "my_agents"}}},
	{"working", "Working", ViewQuery{AgentRunningFilter: true}},
	{"subscribed", "Subscribed", ViewQuery{RelationFilters: []string{"subscribed"}}},
}

// IssueViewIssues is GET /api/issue-views/{id}/issues.
type IssueViewIssues struct {
	Issues     []Issue `json:"issues"`
	Total      *int    `json:"total,omitempty"`
	NextCursor *string `json:"next_cursor"`
	HasMore    bool    `json:"has_more"`
}
