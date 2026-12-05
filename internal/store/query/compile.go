package query

import (
	"encoding/base64"
	"slices"
	"strconv"
	"time"

	"github.com/theblazehen/tern-multica/internal/domain"
)

// dimension → table field (filter-tree.ts DIMENSION_TO_TABLE_FIELD).
var dimField = map[string]string{
	domain.DimStatus: domain.TFStatuses, domain.DimPriority: domain.TFPriorities,
	domain.DimAssignee: domain.TFAssignees, domain.DimCreator: domain.TFCreators,
	domain.DimProject: domain.TFProjectIDs, domain.DimProjectStatus: domain.TFProjectStatuses,
	domain.DimLabel: domain.TFLabelIDs, domain.DimRelation: domain.TFRelations,
	domain.DimDueDate: domain.TFDueDates,
}

// noMatchID is a UUID no issue has: an "only these ids" filter with an empty set must match
// nothing, but empty slices are omitted on the wire.
const noMatchID = "00000000-0000-0000-0000-000000000000"

// Compile turns saved-view/filter state into the TableQuery the web UI would post
// (use-issue-surface-controller.ts): scope-fixed dimensions dropped (project for project scope,
// relation for my scope), negation only on dimensions with values, today only with due buckets,
// date presets resolved to local-midnight bounds, unread as explicit ids from the context, agent
// running as working_only.
func Compile(v domain.ViewQuery, d domain.ViewDisplay, scope domain.TableScope, search string, c *Context) domain.TableQuery {
	d = d.WithDefaults()
	f := domain.TableFilters{
		Statuses: v.StatusFilters, Priorities: v.PriorityFilters,
		Assignees: v.AssigneeFilters, IncludeNoAssignee: v.IncludeNoAssignee,
		Creators: v.CreatorFilters, ProjectIDs: v.ProjectFilters, IncludeNoProject: v.IncludeNoProject,
		ProjectStatuses: v.ProjectStatusFilters, LabelIDs: v.LabelFilters,
		Relations: v.RelationFilters, DueDates: v.DueDateFilters,
		Properties:       nonEmptyProps(v.PropertyFilters, c),
		WorkingOnly:      v.AgentRunningFilter,
		IdleOnly:         v.AgentIdleFilter && !v.AgentRunningFilter,
		IncludeSubIssues: d.ShowSubIssues,
	}
	if scope.Kind == "project" {
		f.ProjectIDs, f.IncludeNoProject = nil, false
	}
	if scope.Kind == "my" {
		f.Relations = nil
	}
	has := map[string]bool{
		domain.TFStatuses: len(f.Statuses) > 0, domain.TFPriorities: len(f.Priorities) > 0,
		domain.TFAssignees: len(f.Assignees) > 0 || f.IncludeNoAssignee, domain.TFCreators: len(f.Creators) > 0,
		domain.TFProjectIDs: len(f.ProjectIDs) > 0 || f.IncludeNoProject, domain.TFProjectStatuses: len(f.ProjectStatuses) > 0,
		domain.TFLabelIDs: len(f.LabelIDs) > 0, domain.TFRelations: len(f.Relations) > 0, domain.TFDueDates: len(f.DueDates) > 0,
	}
	for _, dimName := range v.NegatedFilters {
		if tf, ok := dimField[dimName]; ok && has[tf] && !slices.Contains(f.Negate, tf) {
			f.Negate = append(f.Negate, tf)
		}
	}
	if v.AdvancedFilter != nil {
		if n, ok := compileNode(*v.AdvancedFilter, scope); ok {
			f.Advanced = &n
		}
	}
	if len(f.DueDates) > 0 || (f.Advanced != nil && usesField(f.Advanced, domain.TFDueDates)) {
		f.Today = c.Today()
	}
	if v.DateFilter != nil {
		f.Date = compileDate(*v.DateFilter, c)
	}
	if v.UnreadFilter {
		ids := make([]string, 0, len(c.Unread))
		for id := range c.Unread {
			ids = append(ids, id)
		}
		slices.Sort(ids)
		if len(ids) == 0 {
			ids = []string{noMatchID}
		}
		f.UnreadIssueIDs = ids
	}
	sort := domain.TableSort{Field: d.SortBy, Direction: d.SortDirection}
	if sort.Field == "position" {
		sort.Direction = "asc"
	}
	return domain.TableQuery{Scope: scope, Filters: f, Search: search, Sort: sort}
}

func nonEmptyProps(m map[string][]domain.PropertyFilterValue, c *Context) map[string][]domain.PropertyFilterValue {
	var out map[string][]domain.PropertyFilterValue
	for id, vals := range m {
		if len(vals) == 0 {
			continue
		}
		if def := c.Properties[id]; c.Properties != nil && (def == nil || def.Archived) {
			continue // inactive definitions are stripped before sending
		}
		if out == nil {
			out = map[string][]domain.PropertyFilterValue{}
		}
		out[id] = vals
	}
	return out
}

func compileNode(n domain.AdvancedNode, scope domain.TableScope) (domain.TableFilterNode, bool) {
	if n.Type == "group" || n.Field == "" {
		g := domain.TableFilterNode{Match: "all"}
		if n.Match == "any" {
			g.Match = "any"
		}
		for _, ch := range n.Children {
			if cn, ok := compileNode(ch, scope); ok {
				g.Children = append(g.Children, cn)
			}
		}
		return g, len(g.Children) > 0
	}
	if len(n.Values) == 0 {
		return domain.TableFilterNode{}, false
	}
	if (scope.Kind == "project" && n.Field == domain.DimProject) || (scope.Kind == "my" && n.Field == domain.DimRelation) {
		return domain.TableFilterNode{}, false
	}
	field := n.Field
	if tf, ok := dimField[n.Field]; ok {
		field = tf
	}
	return domain.TableFilterNode{Field: field, Negate: n.Negated, Values: n.Values}, true
}

func usesField(n *domain.TableFilterNode, field string) bool {
	if n.Field == field {
		return true
	}
	for i := range n.Children {
		if usesField(&n.Children[i], field) {
			return true
		}
	}
	return false
}

// compileDate resolves a preset (1/3/7 days ending today) or From..To (inclusive local days) to
// the half-open [local midnight, local midnight after the last day) range in UTC.
func compileDate(d domain.DateFilter, c *Context) *domain.TableDateFilter {
	now := c.Now
	if now.IsZero() {
		now = time.Now()
	}
	loc := now.Location()
	day := func(s string) (time.Time, bool) {
		t, err := time.ParseInLocation("2006-01-02", s, loc)
		return t, err == nil
	}
	todayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
	var start, end time.Time
	switch d.Preset {
	case "today":
		start, end = todayStart, todayStart.AddDate(0, 0, 1)
	case "last_3_days":
		start, end = todayStart.AddDate(0, 0, -2), todayStart.AddDate(0, 0, 1)
	case "last_7_days":
		start, end = todayStart.AddDate(0, 0, -6), todayStart.AddDate(0, 0, 1)
	default:
		from, ok1 := day(d.From)
		to, ok2 := day(d.To)
		if !ok1 || !ok2 {
			return nil
		}
		if from.After(to) {
			from, to = to, from
		}
		start, end = from, to.AddDate(0, 0, 1)
	}
	return &domain.TableDateFilter{Field: d.Field, Start: start.UTC().Format(time.RFC3339Nano), End: end.UTC().Format(time.RFC3339Nano)}
}

// ---- serving /api/issues/table/* locally ----

// Rows answers a table rows request over all issues (fixture replay / offline): filter, sort,
// restrict to group_key, then hierarchy (roots = no parent or parent outside the membership;
// parent_id = that parent's children in the membership) and offset-cursor paging.
func Rows(all []domain.Issue, req domain.TableRowsRequest, c *Context) domain.TableRowsResponse {
	members := Filter(all, &req.Query, c)
	Sort(members, req.Query.Sort, c)
	if req.GroupKey != nil && req.Group.Kind != "" && req.Group.Kind != GroupNone {
		var in []*domain.Issue
		for _, g := range GroupIssues(members, req.Group, nil, c) {
			if g.Key == *req.GroupKey {
				in = g.Issues
			}
		}
		members = in
	}
	inSet := map[string]bool{}
	childCount := map[string]int{}
	for _, is := range members {
		inSet[is.ID] = true
	}
	for _, is := range members {
		if p := is.Parent(); p != "" && inSet[p] {
			childCount[p]++
		}
	}
	rows := members
	if req.Hierarchy.Enabled {
		rows = nil
		for _, is := range members {
			p := is.Parent()
			if req.ParentID != nil {
				if p == *req.ParentID {
					rows = append(rows, is)
				}
			} else if p == "" || !inSet[p] {
				rows = append(rows, is)
			}
		}
	}
	limit := req.Page.Limit
	if limit <= 0 {
		limit = 50
	}
	if limit > 100 {
		limit = 100
	}
	off := decodeCursor(req.Page.Cursor)
	resp := domain.TableRowsResponse{QueryFingerprint: "local", GroupKey: req.GroupKey, ParentID: req.ParentID, Rows: []domain.TableRow{}}
	// As the server: only the ungrouped root's first page carries a total; group headers get
	// counts from /groups (or the status facet) instead.
	if req.Page.Cursor == nil && (req.Group.Kind == "" || req.Group.Kind == GroupNone) && req.ParentID == nil {
		resp.Total = len(rows)
	}
	for i := off; i < len(rows) && i < off+limit; i++ {
		resp.Rows = append(resp.Rows, domain.TableRow{Issue: *rows[i], DirectChildCount: childCount[rows[i].ID]})
	}
	resp.BranchTotal = len(resp.Rows)
	if off+limit < len(rows) {
		resp.NextCursor = new(encodeCursor(off + limit))
	}
	return resp
}

// Groups answers a table groups request (only non-empty groups, as the server's GROUP BY).
func Groups(all []domain.Issue, req domain.TableGroupsRequest, c *Context) domain.TableGroupsResponse {
	members := Filter(all, &req.Query, c)
	Sort(members, req.Query.Sort, c)
	resp := domain.TableGroupsResponse{QueryFingerprint: "local", Total: len(members), Groups: []domain.TableGroup{}}
	spec := req.Group
	spec.IncludeEmpty = false
	for _, g := range GroupIssues(members, spec, nil, c) {
		if len(g.Issues) == 0 {
			continue
		}
		resp.Groups = append(resp.Groups, domain.TableGroup{Key: g.Key, Value: g.Value, Count: len(g.Issues)})
	}
	return resp
}

// Facets answers a facets request: counts per value with the facet's own dimension excluded
// (disjunctive), as the server does.
func Facets(all []domain.Issue, req domain.TableFacetsRequest, c *Context) domain.TableFacetsResponse {
	total := 0
	sr := compileSearch(req.Query.Search)
	for i := range all {
		if match(&all[i], &req.Query, c, &sr) {
			total++
		}
	}
	resp := domain.TableFacetsResponse{QueryFingerprint: "local", Total: total, Facets: []domain.TableFacet{}}
	for _, spec := range req.Facets {
		skip := map[string]string{"status": domain.TFStatuses, "priority": domain.TFPriorities, "assignee": domain.TFAssignees,
			"creator": domain.TFCreators, "project": domain.TFProjectIDs, "label": domain.TFLabelIDs, "working_agents": "working_agents"}[spec.Kind]
		if spec.Kind == "property" {
			skip = "property:" + spec.PropertyID
		}
		counts := map[string]int{}
		var order []string
		bump := func(k string) {
			if _, ok := counts[k]; !ok {
				order = append(order, k)
			}
			counts[k]++
		}
		for i := range all {
			is := &all[i]
			if !matchScope(is, &req.Query.Scope, c) || !matchFlat(is, &req.Query.Filters, c, skip) || !sr.match(is) ||
				(req.Query.Filters.Advanced != nil && !evalNode(is, req.Query.Filters.Advanced, &req.Query.Filters, c)) {
				continue
			}
			switch spec.Kind {
			case "status":
				bump(is.Status)
			case "priority":
				bump(string(is.Priority))
			case "assignee":
				if t, id := is.Assignee(); t != "" {
					bump(t + ":" + id)
				} else {
					bump(domain.NoPropertyValue) // the server keys "no assignee" as __none__
				}
			case "creator":
				bump(is.CreatorType + ":" + is.CreatorID)
			case "project":
				bump(orDefault(is.Project(), domain.NoPropertyValue))
			case "label":
				for _, id := range is.LabelIDs() {
					bump(id)
				}
			case "working_agents":
				for _, a := range c.RunningBy[is.ID] {
					bump(a)
				}
			case "property":
				// As the server (issue_table_facets.go): unset → "__none__"; free-form types
				// (text/url/date/number/multi_text/multi_url) only "__set__"; select/actor/checkbox
				// by value; multi_select/multi_actor per element.
				v, ok := propertyValue(is, spec.PropertyID)
				if !ok {
					bump(domain.NoPropertyValue)
					break
				}
				typ := ""
				if def := c.Properties[spec.PropertyID]; def != nil {
					typ = def.Type
				}
				switch typ {
				case domain.PropText, domain.PropURL, domain.PropDate, domain.PropNumber, domain.PropMultiText, domain.PropMultiURL:
					bump("__set__")
					continue
				}
				switch x := v.(type) {
				case string:
					bump(x)
				case bool:
					bump(strconv.FormatBool(x))
				case []any:
					for _, e := range x {
						if s, ok := e.(string); ok {
							bump(s)
						}
					}
				}
			}
		}
		f := domain.TableFacet{Kind: spec.Kind, PropertyID: spec.PropertyID, Values: []domain.TableFacetValue{}}
		for _, k := range order {
			f.Values = append(f.Values, domain.TableFacetValue{Key: k, Count: counts[k]})
		}
		resp.Facets = append(resp.Facets, f)
	}
	return resp
}

func encodeCursor(off int) string {
	return base64.RawURLEncoding.EncodeToString([]byte("off:" + strconv.Itoa(off)))
}

func decodeCursor(c *string) int {
	if c == nil {
		return 0
	}
	b, err := base64.RawURLEncoding.DecodeString(*c)
	if err != nil || len(b) < 4 || string(b[:4]) != "off:" {
		return 0
	}
	n, err := strconv.Atoi(string(b[4:]))
	if err != nil || n < 0 {
		return 0
	}
	return n
}
