package domain

import "encoding/json"

// The web UI's list/board/table views are server-built: they compile view state into a
// TableQuery and POST it to /api/issues/table/{rows,groups,facets}
// (server/internal/handler/issue_table_*.go). These are those wire types. The same TableQuery
// drives the local engine (internal/store/query) for fixture/offline replay.

// TableScope: kind workspace (AssigneeTypes optional), project (ProjectID), my (Relation
// assigned|created|involved|any), assignee|creator (Actor).
type TableScope struct {
	Kind          string    `json:"kind"`
	AssigneeTypes []string  `json:"assignee_types,omitempty"`
	ProjectID     string    `json:"project_id,omitempty"`
	Actor         *ActorRef `json:"actor,omitempty"`
	Relation      string    `json:"relation,omitempty"`
}

// TableDateFilter is a half-open [Start, End) instant range on created_at|updated_at.
type TableDateFilter struct {
	Field string `json:"field"`
	Start string `json:"start"`
	End   string `json:"end"`
}

// TableFilterNode is the advanced tree in table form: a group has Match+Children (Field ""),
// a condition has Field (table field name or property:<id>), Negate and Values.
type TableFilterNode struct {
	Match    string                `json:"match,omitempty"`
	Children []TableFilterNode     `json:"children,omitempty"`
	Field    string                `json:"field,omitempty"`
	Negate   bool                  `json:"negate,omitempty"`
	Values   []PropertyFilterValue `json:"values,omitempty"`
}

// IsGroup reports a group node.
func (n *TableFilterNode) IsGroup() bool { return n.Field == "" }

// Table filter field names (negate entries and advanced condition fields).
const (
	TFStatuses        = "statuses"
	TFPriorities      = "priorities"
	TFAssignees       = "assignees"
	TFCreators        = "creators"
	TFProjectIDs      = "project_ids"
	TFProjectStatuses = "project_statuses"
	TFLabelIDs        = "label_ids"
	TFRelations       = "relations"
	TFDueDates        = "due_dates"
)

// TableFilters is issueTableFiltersRequest.
type TableFilters struct {
	Statuses          []string                         `json:"statuses,omitempty"`
	Priorities        []string                         `json:"priorities,omitempty"`
	Assignees         []ActorRef                       `json:"assignees,omitempty"`
	IncludeNoAssignee bool                             `json:"include_no_assignee,omitempty"`
	Creators          []ActorRef                       `json:"creators,omitempty"`
	ProjectIDs        []string                         `json:"project_ids,omitempty"`
	IncludeNoProject  bool                             `json:"include_no_project,omitempty"`
	ProjectStatuses   []string                         `json:"project_statuses,omitempty"`
	LabelIDs          []string                         `json:"label_ids,omitempty"`
	Relations         []string                         `json:"relations,omitempty"`
	DueDates          []string                         `json:"due_dates,omitempty"`
	Today             string                           `json:"today,omitempty"`
	Negate            []string                         `json:"negate,omitempty"`
	Advanced          *TableFilterNode                 `json:"advanced,omitempty"`
	Properties        map[string][]PropertyFilterValue `json:"properties,omitempty"`
	Date              *TableDateFilter                 `json:"date,omitempty"`
	WorkingOnly       bool                             `json:"working_only,omitempty"`
	IdleOnly          bool                             `json:"idle_only,omitempty"`
	WorkingIssueIDs   []string                         `json:"working_issue_ids,omitempty"`
	UnreadIssueIDs    []string                         `json:"unread_issue_ids,omitempty"`
	IncludeSubIssues  *bool                            `json:"include_sub_issues,omitempty"`
}

// Negated reports whether a table field is negated.
func (f *TableFilters) Negated(field string) bool {
	for _, n := range f.Negate {
		if n == field {
			return true
		}
	}
	return false
}

// TableSort: Field position|status|priority|title|created_at|updated_at|last_activity|
// start_date|due_date|property:<id>; Direction asc|desc.
type TableSort struct {
	Field     string `json:"field"`
	Direction string `json:"direction"`
}

// TableQuery is issueTableQuerySpec.
type TableQuery struct {
	Scope   TableScope   `json:"scope"`
	Filters TableFilters `json:"filters"`
	Search  string       `json:"search,omitempty"`
	Sort    TableSort    `json:"sort"`
}

// TableGroupSpec: Kind none|status|assignee|project|parent|property|compound.
type TableGroupSpec struct {
	CategoryFormat  string   `json:"category_format,omitempty"`
	Kind            string   `json:"kind"`
	PropertyID      string   `json:"property_id,omitempty"`
	IncludeEmpty    bool     `json:"include_empty,omitempty"`
	Primary         string   `json:"primary,omitempty"`
	Secondary       string   `json:"secondary,omitempty"`
	SecondaryValues []string `json:"secondary_values,omitempty"`
}

// TablePage is the page request.
type TablePage struct {
	Limit  int     `json:"limit,omitempty"`
	Cursor *string `json:"cursor,omitempty"`
}

// TableRowsRequest is POST /api/issues/table/rows.
type TableRowsRequest struct {
	Query     TableQuery     `json:"query"`
	Group     TableGroupSpec `json:"group"`
	GroupKey  *string        `json:"group_key"`
	Hierarchy struct {
		Enabled bool `json:"enabled"`
	} `json:"hierarchy"`
	ParentID *string   `json:"parent_id"`
	Page     TablePage `json:"page"`
}

// TableRow is one row.
type TableRow struct {
	Issue            Issue `json:"issue"`
	DirectChildCount int   `json:"direct_child_count"`
}

// TableRowsResponse is the rows response.
type TableRowsResponse struct {
	QueryFingerprint string     `json:"query_fingerprint"`
	GroupKey         *string    `json:"group_key"`
	ParentID         *string    `json:"parent_id"`
	Total            int        `json:"total"`
	Rows             []TableRow `json:"rows"`
	BranchTotal      int        `json:"branch_total"`
	NextCursor       *string    `json:"next_cursor"`
}

// TableGroupsRequest is POST /api/issues/table/groups.
type TableGroupsRequest struct {
	Query TableQuery     `json:"query"`
	Group TableGroupSpec `json:"group"`
	Page  TablePage      `json:"page"`
}

// TableGroupValue describes what a group stands for.
type TableGroupValue struct {
	Kind       string          `json:"kind"`
	Status     string          `json:"status,omitempty"`
	Actor      *ActorRef       `json:"actor"`
	ProjectID  *string         `json:"project_id,omitempty"`
	ParentID   *string         `json:"parent_id,omitempty"`
	Parent     *IssueRef       `json:"parent,omitempty"`
	PropertyID string          `json:"property_id,omitempty"`
	Value      json.RawMessage `json:"value,omitempty"`
	ValueState string          `json:"value_state,omitempty"`
}

// TableGroup is one group descriptor. Key is opaque (status:<k>, assignee:<type>:<id>,
// assignee:unassigned, project:<id>|project:none, …): pass it back verbatim as GroupKey.
type TableGroup struct {
	Key             string          `json:"key"`
	Value           TableGroupValue `json:"value"`
	Count           int             `json:"count"`
	SecondaryGroups []TableGroup    `json:"secondary_groups,omitempty"`
}

// TableGroupsResponse is the groups response.
type TableGroupsResponse struct {
	QueryFingerprint string       `json:"query_fingerprint"`
	Total            int          `json:"total"`
	Groups           []TableGroup `json:"groups"`
	NextCursor       *string      `json:"next_cursor"`
}

// TableFacetSpec: Kind status|priority|assignee|creator|project|label|working_agents|property.
type TableFacetSpec struct {
	Kind       string `json:"kind"`
	PropertyID string `json:"property_id,omitempty"`
}

// TableFacetsRequest is POST /api/issues/table/facets.
type TableFacetsRequest struct {
	Query        TableQuery       `json:"query"`
	Facets       []TableFacetSpec `json:"facets"`
	IncludeTotal *bool            `json:"include_total,omitempty"`
}

// TableFacetValue is one facet bucket.
type TableFacetValue struct {
	Key   string `json:"key"`
	Count int    `json:"count"`
}

// TableFacet is one facet.
type TableFacet struct {
	Kind       string            `json:"kind"`
	PropertyID string            `json:"property_id,omitempty"`
	Values     []TableFacetValue `json:"values"`
}

// TableFacetsResponse is the facets response.
type TableFacetsResponse struct {
	QueryFingerprint string       `json:"query_fingerprint"`
	Total            int          `json:"total"`
	Facets           []TableFacet `json:"facets"`
}
