// Package filter is the issues page filter model shared by the list and board views: the web UI's
// simple filters (one is / is-not toggle and facet counts per dimension, OR within a dimension, AND
// across dimensions; packages/views/issues/components/issues-header.tsx), the all/members/agents
// scope tabs, an active-filter summary strip, and the filter panel overlay (panel.go).
//
// The state is a domain.ViewQuery, exactly what a saved view stores, so applying, saving and
// comparing views needs no translation.
package filter

import (
	"fmt"
	"slices"
	"strings"

	"github.com/stencil-hq/tern-sdk/go/tern"
	"github.com/stencil-hq/tern-sdk/go/tern/ui"

	"github.com/theblazehen/tern-multica/internal/app"
	"github.com/theblazehen/tern-multica/internal/domain"
	"github.com/theblazehen/tern-multica/internal/kit"
	"github.com/theblazehen/tern-multica/internal/store"
	"github.com/theblazehen/tern-multica/internal/store/query"
)

// Model is the filter state: the saved-view query plus the issues page scope tab.
type Model struct {
	Query domain.ViewQuery
	// Scope is the issues page tab: "all" (or ""), "members", "agents" (K/issues/surface/scope.ts).
	Scope string
}

// Scopes are the issues page scope tabs in order.
var Scopes = []struct{ ID, Label string }{{"all", "All"}, {"members", "Members"}, {"agents", "Agents"}}

// ScopeAssigneeTypes maps a scope tab to the table scope's assignee_types.
func ScopeAssigneeTypes(scope string) []string {
	switch scope {
	case "members":
		return []string{domain.ActorMember}
	case "agents":
		return []string{domain.ActorAgent, domain.ActorSquad}
	}
	return nil
}

// Apply writes the model into a list spec: the query, and for workspace/project scopes the
// assignee types of the scope tab. A "my" scope keeps its relation.
func (m *Model) Apply(spec *store.ListSpec) {
	spec.Query = m.Query
	switch spec.Scope.Kind {
	case "", "workspace", "project":
		if spec.Scope.Kind == "" {
			spec.Scope.Kind = "workspace"
		}
		spec.Scope.AssigneeTypes = ScopeAssigneeTypes(m.Scope)
	}
}

// Dimension ids beyond domain.Dim*: agent activity, unread, created/updated date, properties.
const (
	DimAgent    = "agent"    // values running | idle
	DimUnread   = "unread"   // value unread
	DimDate     = "date"     // values <field>:<preset> | <field>:<from>..<to>
	DimProperty = "property" // prefix: property:<defId>
)

// Dim is one simple-filter dimension.
type Dim struct {
	ID    string
	Label string
	// Negatable dimensions have an is / is-not toggle (negatedFilters).
	Negatable bool
	// Single dimensions take one value at a time (date preset, agent running/idle, unread).
	Single bool
}

// Dims lists the dimensions in the web header's order, custom properties last. hideRelation drops
// the relationship dimension (My issues fixes it by scope).
func Dims(props []domain.PropertyDef, hideRelation bool) []Dim {
	out := []Dim{
		{ID: domain.DimStatus, Label: "Status", Negatable: true},
		{ID: domain.DimPriority, Label: "Priority", Negatable: true},
		{ID: domain.DimAssignee, Label: "Assignee", Negatable: true},
		{ID: domain.DimCreator, Label: "Creator", Negatable: true},
		{ID: domain.DimRelation, Label: "Relationship", Negatable: true},
		{ID: domain.DimProject, Label: "Project", Negatable: true},
		{ID: domain.DimProjectStatus, Label: "Project status", Negatable: true},
		{ID: domain.DimLabel, Label: "Label", Negatable: true},
		{ID: domain.DimDueDate, Label: "Due date", Negatable: true},
		{ID: DimDate, Label: "Created / updated", Single: true},
		{ID: DimAgent, Label: "Agent", Single: true},
		{ID: DimUnread, Label: "Unread", Single: true},
	}
	if hideRelation {
		out = slices.DeleteFunc(out, func(d Dim) bool { return d.ID == domain.DimRelation })
	}
	for _, p := range props {
		if p.Archived {
			continue
		}
		out = append(out, Dim{ID: DimProperty + ":" + p.ID, Label: p.Name})
	}
	return out
}

func propID(dim string) (string, bool) {
	return strings.CutPrefix(dim, DimProperty+":")
}

// Values returns the selected value ids of a dimension (see Value.ID for the formats).
func (m *Model) Values(dim string) []string {
	q := &m.Query
	switch dim {
	case domain.DimStatus:
		return q.StatusFilters
	case domain.DimPriority:
		return q.PriorityFilters
	case domain.DimAssignee:
		out := actorKeys(q.AssigneeFilters)
		if q.IncludeNoAssignee {
			out = append(out, domain.FilterNone)
		}
		return out
	case domain.DimCreator:
		return actorKeys(q.CreatorFilters)
	case domain.DimRelation:
		return q.RelationFilters
	case domain.DimProject:
		out := slices.Clone(q.ProjectFilters)
		if q.IncludeNoProject {
			out = append(out, domain.FilterNone)
		}
		return out
	case domain.DimProjectStatus:
		return q.ProjectStatusFilters
	case domain.DimLabel:
		return q.LabelFilters
	case domain.DimDueDate:
		return q.DueDateFilters
	case DimAgent:
		switch {
		case q.AgentRunningFilter:
			return []string{"running"}
		case q.AgentIdleFilter:
			return []string{"idle"}
		}
		return nil
	case DimUnread:
		if q.UnreadFilter {
			return []string{"unread"}
		}
		return nil
	case DimDate:
		if q.DateFilter == nil {
			return nil
		}
		return []string{DateValue(*q.DateFilter)}
	}
	if pid, ok := propID(dim); ok {
		var out []string
		for _, v := range q.PropertyFilters[pid] {
			if v.Op == "" {
				out = append(out, v.Eq)
			}
		}
		return out
	}
	return nil
}

// DateValue renders a date filter as a value id: "<field>:<preset>" or "<field>:<from>..<to>".
func DateValue(d domain.DateFilter) string {
	if d.Preset != "" {
		return d.Field + ":" + d.Preset
	}
	return d.Field + ":" + d.From + ".." + d.To
}

// ParseDateValue is DateValue's inverse.
func ParseDateValue(v string) (domain.DateFilter, bool) {
	field, rest, ok := strings.Cut(v, ":")
	if !ok || (field != "created_at" && field != "updated_at") || rest == "" {
		return domain.DateFilter{}, false
	}
	if from, to, isRange := strings.Cut(rest, ".."); isRange {
		return domain.DateFilter{Field: field, From: from, To: to}, true
	}
	return domain.DateFilter{Field: field, Preset: rest}, true
}

func actorKeys(as []domain.ActorRef) []string {
	out := make([]string, 0, len(as))
	for _, a := range as {
		out = append(out, a.Key())
	}
	return out
}

func parseActor(key string) (domain.ActorRef, bool) {
	typ, id, ok := strings.Cut(key, ":")
	if !ok || id == "" {
		return domain.ActorRef{}, false
	}
	return domain.ActorRef{Type: typ, ID: id}, true
}

// Has reports whether value is selected on dim.
func (m *Model) Has(dim, value string) bool { return slices.Contains(m.Values(dim), value) }

// Set replaces a dimension's values.
func (m *Model) Set(dim string, values []string) {
	q := &m.Query
	switch dim {
	case domain.DimStatus:
		q.StatusFilters = nilIfEmpty(values)
	case domain.DimPriority:
		q.PriorityFilters = nilIfEmpty(values)
	case domain.DimAssignee:
		q.AssigneeFilters, q.IncludeNoAssignee = nil, false
		for _, v := range values {
			if v == domain.FilterNone {
				q.IncludeNoAssignee = true
			} else if a, ok := parseActor(v); ok {
				q.AssigneeFilters = append(q.AssigneeFilters, a)
			}
		}
	case domain.DimCreator:
		q.CreatorFilters = nil
		for _, v := range values {
			if a, ok := parseActor(v); ok {
				q.CreatorFilters = append(q.CreatorFilters, a)
			}
		}
	case domain.DimRelation:
		q.RelationFilters = nilIfEmpty(values)
	case domain.DimProject:
		q.ProjectFilters, q.IncludeNoProject = nil, false
		for _, v := range values {
			if v == domain.FilterNone {
				q.IncludeNoProject = true
			} else {
				q.ProjectFilters = append(q.ProjectFilters, v)
			}
		}
	case domain.DimProjectStatus:
		q.ProjectStatusFilters = nilIfEmpty(values)
	case domain.DimLabel:
		q.LabelFilters = nilIfEmpty(values)
	case domain.DimDueDate:
		q.DueDateFilters = nilIfEmpty(values)
	case DimAgent:
		q.AgentRunningFilter = slices.Contains(values, "running")
		q.AgentIdleFilter = !q.AgentRunningFilter && slices.Contains(values, "idle")
	case DimUnread:
		q.UnreadFilter = slices.Contains(values, "unread")
	case DimDate:
		q.DateFilter = nil
		if len(values) > 0 {
			if d, ok := ParseDateValue(values[len(values)-1]); ok {
				q.DateFilter = &d
			}
		}
	default:
		pid, ok := propID(dim)
		if !ok {
			return
		}
		var keep []domain.PropertyFilterValue
		for _, v := range q.PropertyFilters[pid] {
			if v.Op != "" { // operator conditions are kept (advanced editor territory)
				keep = append(keep, v)
			}
		}
		for _, v := range values {
			keep = append(keep, domain.PropertyFilterValue{Eq: v})
		}
		if len(keep) == 0 {
			delete(q.PropertyFilters, pid)
			if len(q.PropertyFilters) == 0 {
				q.PropertyFilters = nil
			}
			return
		}
		if q.PropertyFilters == nil {
			q.PropertyFilters = map[string][]domain.PropertyFilterValue{}
		}
		q.PropertyFilters[pid] = keep
	}
	if len(m.Values(dim)) == 0 {
		m.SetNegated(dim, false)
	}
}

func nilIfEmpty(v []string) []string {
	if len(v) == 0 {
		return nil
	}
	return slices.Clone(v)
}

// Toggle adds or removes one value. Single dimensions replace their value (or clear it when the
// same value is toggled again).
func (m *Model) Toggle(d Dim, value string) {
	cur := m.Values(d.ID)
	switch {
	case slices.Contains(cur, value):
		m.Set(d.ID, slices.DeleteFunc(slices.Clone(cur), func(v string) bool { return v == value }))
	case d.Single:
		m.Set(d.ID, []string{value})
	default:
		m.Set(d.ID, append(slices.Clone(cur), value))
	}
}

// Negated reports is-not on a dimension.
func (m *Model) Negated(dim string) bool { return m.Query.Negated(dim) }

// SetNegated flips a dimension between is and is-not.
func (m *Model) SetNegated(dim string, on bool) {
	q := &m.Query
	has := slices.Contains(q.NegatedFilters, dim)
	switch {
	case on && !has:
		q.NegatedFilters = append(slices.Clone(q.NegatedFilters), dim)
	case !on && has:
		q.NegatedFilters = slices.DeleteFunc(slices.Clone(q.NegatedFilters), func(x string) bool { return x == dim })
		if len(q.NegatedFilters) == 0 {
			q.NegatedFilters = nil
		}
	}
}

// ActiveDims lists the dimensions with values, in Dims order.
func (m *Model) ActiveDims(dims []Dim) []Dim {
	var out []Dim
	for _, d := range dims {
		if len(m.Values(d.ID)) > 0 {
			out = append(out, d)
		}
	}
	return out
}

// Active counts the dimensions with a value plus an advanced tree, if any.
func (m *Model) Active() int {
	n := 0
	for _, d := range Dims(nil, false) {
		if len(m.Values(d.ID)) > 0 {
			n++
		}
	}
	for _, vals := range m.Query.PropertyFilters {
		if len(vals) > 0 {
			n++
		}
	}
	if m.Query.AdvancedFilter != nil && len(m.Query.AdvancedFilter.Children) > 0 {
		n++
	}
	return n
}

// Clear drops every filter (the scope tab stays).
func (m *Model) Clear() { m.Query = domain.ViewQuery{} }

// Value is one choosable value of a dimension.
type Value struct {
	ID     string
	Label  string
	Detail string
	Tone   ui.Tone
}

// Catalog is what value lists are built from (the store's catalogs at render time).
type Catalog struct {
	Q        *query.Context
	Statuses []domain.IssueStatus
	Members  []domain.Member
	Agents   []domain.Agent
	Squads   []domain.Squad
	Projects []domain.Project
	Labels   []domain.Label
	Props    []domain.PropertyDef
	Me       string
}

// CatalogFrom reads the catalogs from the store (lazily loading them).
func CatalogFrom(st *store.Store) Catalog {
	statuses, _ := st.Statuses()
	members, _ := st.Members()
	agents, _ := st.Agents()
	squads, _ := st.Squads()
	projects, _ := st.Projects()
	labels, _ := st.Labels()
	props, _ := st.Properties()
	me, _ := st.Me()
	return Catalog{Q: st.QueryContext(), Statuses: statuses, Members: members, Agents: agents, Squads: squads,
		Projects: projects, Labels: labels, Props: props, Me: me.ID}
}

// StatusCategoryOf is the glyph category of a status key: built-in keys are their own category,
// custom ones map through the catalog's stored category (unstarted todo, started in progress,
// done done, closed cancelled).
func StatusCategoryOf(q *query.Context, key string) domain.StatusCategory {
	if c := domain.StatusCategory(key); c.Rank() < len(domain.Categories) {
		return c
	}
	is := domain.Issue{Status: key}
	switch q.Category(&is) {
	case "started":
		return domain.CategoryInProgress
	case "done":
		return domain.CategoryDone
	case "closed":
		return domain.CategoryCancelled
	}
	return domain.CategoryTodo
}

// StatusTone colors a status key: built-in keys by their own category, custom ones by the catalog's.
func StatusTone(q *query.Context, key string) ui.Tone {
	if domain.StatusCategory(key).Rank() < len(domain.Categories) {
		return kit.StatusTone(domain.StatusCategory(key))
	}
	is := domain.Issue{Status: key}
	switch q.Category(&is) {
	case "started":
		return ui.ToneAccent
	case "done":
		return ui.ToneSuccess
	case "unstarted":
		return ui.ToneInfo
	}
	return ui.ToneMuted
}

// Choices returns the values a dimension offers, in the web UI's order.
func Choices(dim string, cat Catalog) []Value {
	q := cat.Q
	switch dim {
	case domain.DimStatus:
		var out []Value
		for _, k := range q.StatusOrder() {
			out = append(out, Value{ID: k, Label: q.StatusName(k), Tone: StatusTone(q, k)})
		}
		return out
	case domain.DimPriority:
		var out []Value
		for _, p := range domain.Priorities {
			glyph, tone := kit.PriorityMark(p)
			label := kit.Humanize(string(p))
			if p == domain.PriorityNone {
				label = "No priority"
			}
			out = append(out, Value{ID: string(p), Label: label, Detail: glyph, Tone: tone})
		}
		return out
	case domain.DimAssignee, domain.DimCreator:
		out := []Value{}
		if dim == domain.DimAssignee {
			out = append(out, Value{ID: domain.FilterNone, Label: "No assignee"})
		}
		for _, m := range cat.Members {
			label := m.Name
			if m.UserID == cat.Me {
				label += " (you)"
			}
			out = append(out, Value{ID: domain.ActorMember + ":" + m.UserID, Label: label, Detail: "member"})
		}
		for _, a := range cat.Agents {
			if a.ArchivedAt.IsZero() {
				out = append(out, Value{ID: domain.ActorAgent + ":" + a.ID, Label: a.Name, Detail: "agent"})
			}
		}
		if dim == domain.DimAssignee {
			for _, s := range cat.Squads {
				if s.ArchivedAt.IsZero() {
					out = append(out, Value{ID: domain.ActorSquad + ":" + s.ID, Label: s.Name, Detail: "squad"})
				}
			}
		}
		return out
	case domain.DimRelation:
		return []Value{
			{ID: "assigned", Label: "Assigned to me"},
			{ID: "created", Label: "Created by me"},
			{ID: "my_agents", Label: "Assigned to my agents"},
			{ID: "subscribed", Label: "Subscribed"},
			{ID: "blocked", Label: "Blocked"},
		}
	case domain.DimProject:
		out := []Value{{ID: domain.FilterNone, Label: "No project"}}
		for _, p := range cat.Projects {
			out = append(out, Value{ID: p.ID, Label: p.Title, Detail: kit.Humanize(p.Status)})
		}
		return out
	case domain.DimProjectStatus:
		var out []Value
		for _, s := range []string{"planned", "in_progress", "paused", "completed", "cancelled"} {
			out = append(out, Value{ID: s, Label: kit.Humanize(s)})
		}
		return out
	case domain.DimLabel:
		var out []Value
		for _, l := range cat.Labels {
			out = append(out, Value{ID: l.ID, Label: l.Name})
		}
		return out
	case domain.DimDueDate:
		return []Value{
			{ID: "overdue", Label: "Overdue", Tone: ui.ToneError},
			{ID: "today", Label: "Due today"},
			{ID: "this_week", Label: "Due this week"},
			{ID: "next_7_days", Label: "Due in the next 7 days"},
			{ID: "none", Label: "No due date"},
		}
	case DimDate:
		var out []Value
		for _, f := range []struct{ id, label string }{{"created_at", "Created"}, {"updated_at", "Updated"}} {
			for _, p := range []struct{ id, label string }{{"today", "today"}, {"last_3_days", "in the last 3 days"}, {"last_7_days", "in the last 7 days"}} {
				out = append(out, Value{ID: f.id + ":" + p.id, Label: f.label + " " + p.label})
			}
		}
		return out
	case DimAgent:
		return []Value{{ID: "running", Label: "Agent running", Tone: ui.ToneAccent}, {ID: "idle", Label: "No agent activity"}}
	case DimUnread:
		return []Value{{ID: "unread", Label: "Unread only"}}
	}
	if pid, ok := propID(dim); ok {
		def := q.Properties[pid]
		if def == nil {
			return nil
		}
		var out []Value
		switch def.Type {
		case domain.PropCheckbox:
			out = append(out, Value{ID: "true", Label: "Checked"}, Value{ID: "false", Label: "Unchecked"})
		default:
			for _, o := range def.Config.Options {
				out = append(out, Value{ID: o.ID, Label: o.Name})
			}
		}
		return append(out, Value{ID: domain.NoPropertyValue, Label: "No value"})
	}
	return nil
}

// ValueLabel resolves one selected value for display (custom date ranges and stale ids included).
func ValueLabel(dim, id string, cat Catalog) string {
	if dim == DimDate {
		if d, ok := ParseDateValue(id); ok && d.Preset == "" {
			f := "Created"
			if d.Field == "updated_at" {
				f = "Updated"
			}
			return f + " " + d.From + " – " + d.To
		}
	}
	for _, v := range Choices(dim, cat) {
		if v.ID == id {
			return v.Label
		}
	}
	return id
}

// SummaryText is a one-line description of the active filters ("Status is In Progress, Todo · Label is not bug").
func SummaryText(m *Model, cat Catalog) string {
	var parts []string
	for _, d := range m.ActiveDims(Dims(cat.Props, false)) {
		vals := m.Values(d.ID)
		names := make([]string, 0, len(vals))
		for _, v := range vals {
			names = append(names, ValueLabel(d.ID, v, cat))
		}
		op := "is"
		if m.Negated(d.ID) {
			op = "is not"
		}
		if d.Single {
			parts = append(parts, strings.Join(names, ", "))
			continue
		}
		parts = append(parts, fmt.Sprintf("%s %s %s", d.Label, op, strings.Join(names, ", ")))
	}
	if a := m.Query.AdvancedFilter; a != nil && len(a.Children) > 0 {
		parts = append(parts, fmt.Sprintf("advanced: %d conditions (%s)", CountConditions(*a), a.Match))
	}
	return strings.Join(parts, " · ")
}

// Summary is the active-filter chip bar (ChipBar): a click on a chip opens the panel on its
// dimension when onOpen is set; nil when no filter is active.
func Summary(c *app.Ctx, m *Model, onOpen func(dim string)) tern.Element {
	return ChipBar(c, m, ChipBarOpts{OnOpen: onOpen})
}
