package query

import (
	"encoding/json"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/theblazehen/tern-multica/internal/domain"
)

// Filter returns the issues matching q (scope, flat filters, advanced tree, search), in input order.
func Filter(issues []domain.Issue, q *domain.TableQuery, c *Context) []*domain.Issue {
	out := make([]*domain.Issue, 0, len(issues))
	sr := compileSearch(q.Search) // once, not per issue
	for i := range issues {
		if match(&issues[i], q, c, &sr) {
			out = append(out, &issues[i])
		}
	}
	return out
}

// Match evaluates the whole query on one issue: AND of scope, every flat dimension, the advanced
// tree and the search text. OR within a dimension; a negated dimension is the complement of its
// positive predicate, including rows where the field is empty.
func Match(is *domain.Issue, q *domain.TableQuery, c *Context) bool {
	sr := compileSearch(q.Search)
	return match(is, q, c, &sr)
}

func match(is *domain.Issue, q *domain.TableQuery, c *Context, sr *searchQuery) bool {
	return matchScope(is, &q.Scope, c) && matchFlat(is, &q.Filters, c, "") &&
		(q.Filters.Advanced == nil || evalNode(is, q.Filters.Advanced, &q.Filters, c)) &&
		sr.match(is)
}

func matchScope(is *domain.Issue, s *domain.TableScope, c *Context) bool {
	typ, id := is.Assignee()
	switch s.Kind {
	case "", "workspace":
		if len(s.AssigneeTypes) > 0 && !slices.Contains(s.AssigneeTypes, typ) {
			return false
		}
	case "project":
		if is.Project() != s.ProjectID {
			return false
		}
		if len(s.AssigneeTypes) > 0 && !slices.Contains(s.AssigneeTypes, typ) {
			return false
		}
	case "my":
		assigned := typ == domain.ActorMember && id == c.Me && c.Me != ""
		created := relCreated(is, c)
		involved := c.involved(is)
		switch s.Relation {
		case "assigned":
			return assigned
		case "created":
			return created
		case "involved":
			return involved
		default: // any
			return assigned || created || involved
		}
	case "assignee":
		return s.Actor != nil && typ == s.Actor.Type && id == s.Actor.ID
	case "creator":
		return s.Actor != nil && is.CreatorType == s.Actor.Type && is.CreatorID == s.Actor.ID
	}
	return true
}

// excluded reports whether an active dimension rejects the row: the positive predicate (only
// evaluated for active dimensions; it used to run for every row and dimension, e.g. formatting
// today's date per issue) disagrees with the wanted polarity (a negated dimension is the complement).
func excluded(active, negated bool, positive func() bool) bool {
	return active && positive() == negated
}

// skip is a table field to ignore (facets exclude their own dimension).
func matchFlat(is *domain.Issue, f *domain.TableFilters, c *Context, skip string) bool {
	if f.IncludeSubIssues != nil && !*f.IncludeSubIssues && is.Parent() != "" {
		return false
	}
	if skip != domain.TFStatuses && excluded(len(f.Statuses) > 0, f.Negated(domain.TFStatuses), func() bool { return slices.Contains(f.Statuses, is.Status) }) {
		return false
	}
	if skip != domain.TFPriorities && excluded(len(f.Priorities) > 0, f.Negated(domain.TFPriorities), func() bool { return slices.Contains(f.Priorities, string(is.Priority)) }) {
		return false
	}
	if skip != domain.TFAssignees && excluded(len(f.Assignees) > 0 || f.IncludeNoAssignee, f.Negated(domain.TFAssignees), func() bool { return assigneeIn(is, f.Assignees, f.IncludeNoAssignee) }) {
		return false
	}
	if skip != domain.TFCreators && excluded(len(f.Creators) > 0, f.Negated(domain.TFCreators), func() bool { return creatorIn(is, f.Creators) }) {
		return false
	}
	if skip != domain.TFProjectIDs && excluded(len(f.ProjectIDs) > 0 || f.IncludeNoProject, f.Negated(domain.TFProjectIDs), func() bool { return projectIn(is, f.ProjectIDs, f.IncludeNoProject) }) {
		return false
	}
	if excluded(len(f.ProjectStatuses) > 0, f.Negated(domain.TFProjectStatuses), func() bool { return projectStatusIn(is, f.ProjectStatuses, c) }) {
		return false
	}
	if skip != domain.TFLabelIDs && excluded(len(f.LabelIDs) > 0, f.Negated(domain.TFLabelIDs), func() bool { return labelIn(is, f.LabelIDs) }) {
		return false
	}
	if excluded(len(f.Relations) > 0, f.Negated(domain.TFRelations), func() bool { return relationIn(is, f.Relations, c) }) {
		return false
	}
	if excluded(len(f.DueDates) > 0, f.Negated(domain.TFDueDates), func() bool { return dueIn(is, f.DueDates, today(f, c)) }) {
		return false
	}
	for defID, vals := range f.Properties {
		if skip == "property:"+defID || len(vals) == 0 {
			continue
		}
		if !propertyIn(is, defID, vals) {
			return false
		}
	}
	if f.Date != nil && !dateIn(is, f.Date) {
		return false
	}
	if (f.WorkingOnly || len(f.WorkingIssueIDs) > 0) && skip != "working_agents" {
		if f.WorkingOnly && !c.Running[is.ID] {
			return false
		}
		if len(f.WorkingIssueIDs) > 0 && !slices.Contains(f.WorkingIssueIDs, is.ID) {
			return false
		}
	}
	if f.IdleOnly && c.Active[is.ID] {
		return false
	}
	if len(f.UnreadIssueIDs) > 0 && !slices.Contains(f.UnreadIssueIDs, is.ID) {
		return false
	}
	return true
}

func today(f *domain.TableFilters, c *Context) string {
	if f.Today != "" {
		return f.Today
	}
	return c.Today()
}

func assigneeIn(is *domain.Issue, list []domain.ActorRef, includeNone bool) bool {
	typ, id := is.Assignee()
	if typ == "" {
		return includeNone
	}
	for _, a := range list {
		if a.Type == typ && a.ID == id {
			return true
		}
	}
	return false
}

func creatorIn(is *domain.Issue, list []domain.ActorRef) bool {
	for _, a := range list {
		if a.Type == is.CreatorType && a.ID == is.CreatorID {
			return true
		}
	}
	return false
}

func projectIn(is *domain.Issue, list []string, includeNone bool) bool {
	p := is.Project()
	if p == "" {
		return includeNone
	}
	return slices.Contains(list, p)
}

// projectStatusIn: an issue without a project never matches (so it passes "is not").
func projectStatusIn(is *domain.Issue, list []string, c *Context) bool {
	p := c.Projects[is.Project()]
	return p != nil && slices.Contains(list, p.Status)
}

// labelIn: ANY of the labels.
func labelIn(is *domain.Issue, list []string) bool {
	for _, id := range is.LabelIDs() {
		if slices.Contains(list, id) {
			return true
		}
	}
	return false
}

func relCreated(is *domain.Issue, c *Context) bool {
	if c.Me == "" {
		return false
	}
	return (is.CreatorType == domain.ActorMember && is.CreatorID == c.Me) || (is.RequesterID != nil && *is.RequesterID == c.Me)
}

// isWaiting: has open blockers and is not done/closed.
func isWaiting(is *domain.Issue, c *Context) bool {
	cat := c.Category(is)
	return is.BlockedCount > 0 && cat != "done" && cat != "closed"
}

func relationIn(is *domain.Issue, rels []string, c *Context) bool {
	typ, id := is.Assignee()
	for _, r := range rels {
		switch r {
		case "assigned":
			if typ == domain.ActorMember && id == c.Me && c.Me != "" {
				return true
			}
		case "created":
			if relCreated(is, c) {
				return true
			}
		case "my_agents":
			if c.involved(is) {
				return true
			}
		case "subscribed":
			if c.Subscribed[is.ID] {
				return true
			}
		case "blocked":
			if isWaiting(is, c) {
				return true
			}
		}
	}
	return false
}

func dateStr(t domain.Time) string {
	if t.IsZero() {
		return ""
	}
	if t.DateOnly() {
		return t.Format("2006-01-02")
	}
	return t.Local().Format("2006-01-02")
}

func addDays(day string, n int) string {
	t, err := time.Parse("2006-01-02", day)
	if err != nil {
		return day
	}
	return t.AddDate(0, 0, n).Format("2006-01-02")
}

// dueIn: OR over buckets relative to today (weeks run Monday..Sunday).
func dueIn(is *domain.Issue, buckets []string, today string) bool {
	due := dateStr(is.DueDate)
	for _, b := range buckets {
		switch b {
		case "none":
			if due == "" {
				return true
			}
		case "overdue":
			if due != "" && due < today {
				return true
			}
		case "today":
			if due == today {
				return true
			}
		case "this_week":
			t, err := time.Parse("2006-01-02", today)
			if err != nil || due == "" {
				continue
			}
			off := (int(t.Weekday()) + 6) % 7 // days since Monday
			mon := addDays(today, -off)
			if due >= mon && due <= addDays(mon, 6) {
				return true
			}
		case "next_7_days":
			if due != "" && due >= today && due < addDays(today, 7) {
				return true
			}
		}
	}
	return false
}

func dateIn(is *domain.Issue, d *domain.TableDateFilter) bool {
	var v domain.Time
	switch d.Field {
	case "created_at":
		v = is.CreatedAt
	case "updated_at":
		v = is.UpdatedAt
	default:
		return true
	}
	start, err1 := time.Parse(time.RFC3339Nano, d.Start)
	end, err2 := time.Parse(time.RFC3339Nano, d.End)
	if err1 != nil || err2 != nil || !start.Before(end) {
		return true
	}
	return !v.Before(start) && v.Before(end)
}

// propertyValue decodes the issue's stored value for a definition (nil, false when unset).
func propertyValue(is *domain.Issue, defID string) (any, bool) {
	raw, ok := is.Properties[defID]
	if !ok || len(raw) == 0 || string(raw) == "null" {
		return nil, false
	}
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return nil, false
	}
	return v, true
}

// propertyIn: OR over members (packages/views/issues/utils/filter.ts propertyMatches).
func propertyIn(is *domain.Issue, defID string, vals []domain.PropertyFilterValue) bool {
	v, set := propertyValue(is, defID)
	for _, m := range vals {
		if propertyMemberMatches(v, set, m) {
			return true
		}
	}
	return false
}

func propertyMemberMatches(v any, set bool, m domain.PropertyFilterValue) bool {
	if !set {
		return m.Op == "" && m.Eq == domain.NoPropertyValue
	}
	if m.Op == "" {
		if m.Eq == domain.NoPropertyValue {
			return false
		}
		switch x := v.(type) {
		case string:
			return x == m.Eq
		case float64:
			f, err := strconv.ParseFloat(m.Eq, 64)
			return err == nil && f == x
		case bool:
			return (m.Eq == "true" && x) || (m.Eq == "false" && !x)
		case []any:
			for _, e := range x {
				if s, ok := e.(string); ok && s == m.Eq {
					return true
				}
			}
		}
		return false
	}
	switch m.Op {
	case "contains":
		s, ok := v.(string)
		return ok && m.Eq != "" && strings.Contains(lower(s), lower(m.Eq))
	case "gt", "gte", "lt", "lte":
		x, ok := v.(float64)
		bound, err := strconv.ParseFloat(m.Eq, 64)
		if !ok || err != nil || math.IsInf(bound, 0) || math.IsNaN(bound) {
			return false
		}
		switch m.Op {
		case "gt":
			return x > bound
		case "gte":
			return x >= bound
		case "lt":
			return x < bound
		}
		return x <= bound
	case "before", "after":
		s, ok := v.(string)
		if !ok {
			return false
		}
		if m.Op == "before" {
			return s < m.Eq
		}
		return s > m.Eq
	}
	return false
}

var identRe = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9]*-(\d+)$`)

// MatchSearch: every whitespace-separated term is a case-insensitive substring of the title, or
// the query is a bare number / PREFIX-123 matching the issue number. Title only.
func MatchSearch(is *domain.Issue, search string) bool {
	sr := compileSearch(search)
	return sr.match(is)
}

// searchQuery is a parsed search string (MatchSearch's rules), built once per Filter.
type searchQuery struct {
	empty bool
	num   int // >0: the query names this issue number
	terms []string
}

func compileSearch(s string) searchQuery {
	s = strings.TrimSpace(s)
	if s == "" {
		return searchQuery{empty: true}
	}
	numStr := s
	if m := identRe.FindStringSubmatch(s); m != nil {
		numStr = m[1]
	}
	n, err := strconv.Atoi(numStr)
	if err != nil {
		n = 0
	}
	return searchQuery{num: n, terms: strings.Fields(lower(s))}
}

func (sr *searchQuery) match(is *domain.Issue) bool {
	if sr.empty || (sr.num > 0 && sr.num == is.Number) {
		return true
	}
	title := lower(is.Title)
	for _, t := range sr.terms {
		if !strings.Contains(title, t) {
			return false
		}
	}
	return true
}

// evalNode evaluates the advanced tree. Empty conditions and empty groups are pruned (treated as
// absent, never as TRUE in an "any" group).
func evalNode(is *domain.Issue, n *domain.TableFilterNode, f *domain.TableFilters, c *Context) bool {
	r, ok := evalNodeOK(is, n, f, c)
	return !ok || r
}

func evalNodeOK(is *domain.Issue, n *domain.TableFilterNode, f *domain.TableFilters, c *Context) (result, present bool) {
	if !n.IsGroup() {
		if len(n.Values) == 0 {
			return false, false
		}
		pos := condition(is, n, f, c)
		if n.Negate {
			return !pos, true
		}
		return pos, true
	}
	anyMode := n.Match == "any"
	seen := false
	acc := !anyMode
	for i := range n.Children {
		r, ok := evalNodeOK(is, &n.Children[i], f, c)
		if !ok {
			continue
		}
		seen = true
		if anyMode {
			acc = acc || r
		} else {
			acc = acc && r
		}
	}
	return acc, seen
}

func strs(vals []domain.PropertyFilterValue) []string {
	out := make([]string, 0, len(vals))
	for _, v := range vals {
		out = append(out, v.Eq)
	}
	return out
}

func actorsFrom(vals []string) (refs []domain.ActorRef, none bool) {
	for _, v := range vals {
		if v == domain.FilterNone {
			none = true
			continue
		}
		if typ, id, ok := strings.Cut(v, ":"); ok {
			refs = append(refs, domain.ActorRef{Type: typ, ID: id})
		}
	}
	return refs, none
}

func condition(is *domain.Issue, n *domain.TableFilterNode, f *domain.TableFilters, c *Context) bool {
	vals := strs(n.Values)
	if defID, ok := strings.CutPrefix(n.Field, "property:"); ok {
		return propertyIn(is, defID, n.Values)
	}
	switch n.Field {
	case domain.TFStatuses, domain.DimStatus:
		return slices.Contains(vals, is.Status)
	case domain.TFPriorities, domain.DimPriority:
		return slices.Contains(vals, string(is.Priority))
	case domain.TFAssignees, domain.DimAssignee:
		refs, none := actorsFrom(vals)
		return assigneeIn(is, refs, none)
	case domain.TFCreators, domain.DimCreator:
		refs, _ := actorsFrom(vals)
		return creatorIn(is, refs)
	case domain.TFProjectIDs, domain.DimProject:
		none := slices.Contains(vals, domain.FilterNone)
		return projectIn(is, vals, none)
	case domain.TFProjectStatuses, domain.DimProjectStatus:
		return projectStatusIn(is, vals, c)
	case domain.TFLabelIDs, domain.DimLabel:
		return labelIn(is, vals)
	case domain.TFRelations, domain.DimRelation:
		return relationIn(is, vals, c)
	case domain.TFDueDates, domain.DimDueDate:
		return dueIn(is, vals, today(f, c))
	}
	return true
}
