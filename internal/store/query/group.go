package query

import (
	"cmp"
	"encoding/base64"
	"encoding/json"
	"slices"

	"github.com/theblazehen/tern-multica/internal/domain"
)

// Group kinds. status/assignee/project/parent/property/none are the web UI's; priority and label
// are companion extras (the web has no priority/label grouping: labels are multi-valued, so an
// issue appears in every label group it carries, and "No label" collects the rest).
const (
	GroupNone     = "none"
	GroupStatus   = "status"
	GroupAssignee = "assignee"
	GroupProject  = "project"
	GroupParent   = "parent"
	GroupProperty = "property"
	GroupPriority = "priority"
	GroupLabel    = "label"
)

// Group is one bucket of issues, in display order.
type Group struct {
	Key    string // opaque, server-compatible where the server has the kind (status:<k>, assignee:<type>:<id>, …)
	Title  string // display title resolved from the context
	Value  domain.TableGroupValue
	Issues []*domain.Issue
	Count  int // issues in the group; ≥ len(Issues) when rows are paged from the server
}

// GroupSpec builds a spec from a display grouping string ("status", "assignee", "project",
// "parent", "priority", "label", "none" or "property:<id>").
func GroupSpec(grouping string) domain.TableGroupSpec {
	if id, ok := cutProp(grouping); ok {
		return domain.TableGroupSpec{Kind: GroupProperty, PropertyID: id, IncludeEmpty: true}
	}
	if grouping == "" {
		grouping = GroupNone
	}
	return domain.TableGroupSpec{Kind: grouping}
}

func cutProp(s string) (string, bool) {
	const p = "property:"
	if len(s) > len(p) && s[:len(p)] == p {
		return s[len(p):], true
	}
	return "", false
}

type bucket struct {
	g     Group
	order []any // sort key tuple
}

// GroupIssues buckets already-sorted issues (order within a group is preserved). For status
// grouping, a non-nil columns lists exactly the columns to render, even when empty (see
// VisibleStatuses); issues in other (hidden) statuses are left out, as on the web board. With nil
// columns every status present gets a group. Select-property grouping renders every option plus
// "No value" when spec.IncludeEmpty.
func GroupIssues(issues []*domain.Issue, spec domain.TableGroupSpec, columns []string, c *Context) []Group {
	byKey := map[string]*bucket{}
	var keys []string
	add := func(key string, mk func() bucket, is *domain.Issue) {
		b, ok := byKey[key]
		if !ok {
			nb := mk()
			nb.g.Key = key
			b = &nb
			byKey[key] = b
			keys = append(keys, key)
		}
		if is != nil {
			b.g.Issues = append(b.g.Issues, is)
		}
	}
	switch spec.Kind {
	case GroupStatus:
		for _, s := range columns {
			add("status:"+s, statusBucket(s, c), nil)
		}
		for _, is := range issues {
			if columns != nil && !slices.Contains(columns, is.Status) {
				continue
			}
			add("status:"+is.Status, statusBucket(is.Status, c), is)
		}
	case GroupAssignee:
		for _, is := range issues {
			typ, id := is.Assignee()
			if typ == "" {
				add("assignee:unassigned", func() bucket {
					return bucket{g: Group{Title: "No assignee", Value: domain.TableGroupValue{Kind: GroupAssignee}}, order: []any{3, ""}}
				}, is)
				continue
			}
			add("assignee:"+typ+":"+id, func() bucket {
				name := c.ActorName(typ, id)
				rank := map[string]int{domain.ActorMember: 0, domain.ActorAgent: 1, domain.ActorSquad: 2}[typ]
				return bucket{g: Group{Title: orDefault(name, id), Value: domain.TableGroupValue{Kind: GroupAssignee, Actor: &domain.ActorRef{Type: typ, ID: id}}}, order: []any{rank, lower(name)}}
			}, is)
		}
	case GroupProject:
		if len(issues) > 0 {
			add("project:none", noProject, nil)
		}
		for _, is := range issues {
			pid := is.Project()
			if pid == "" {
				add("project:none", noProject, is)
				continue
			}
			add("project:"+pid, func() bucket {
				title := pid
				if p := c.Projects[pid]; p != nil {
					title = p.Title
				}
				return bucket{g: Group{Title: title, Value: domain.TableGroupValue{Kind: GroupProject, ProjectID: new(pid)}}, order: []any{1, lower(title)}}
			}, is)
		}
	case GroupParent:
		titles := map[string]*domain.Issue{}
		for _, is := range issues {
			titles[is.ID] = is
		}
		for _, is := range issues {
			pid := is.Parent()
			if pid == "" {
				add("parent:none", func() bucket {
					return bucket{g: Group{Title: "No parent", Value: domain.TableGroupValue{Kind: GroupParent}}, order: []any{0, ""}}
				}, is)
				continue
			}
			add("parent:"+pid, func() bucket {
				title, ref := pid, &domain.IssueRef{ID: pid}
				if p := titles[pid]; p != nil {
					title = p.Identifier + " " + p.Title
					ref = &domain.IssueRef{ID: p.ID, Identifier: p.Identifier, Title: p.Title, Status: p.Status}
				}
				return bucket{g: Group{Title: title, Value: domain.TableGroupValue{Kind: GroupParent, ParentID: new(pid), Parent: ref, ValueState: "value"}}, order: []any{1, lower(ref.Title)}}
			}, is)
		}
	case GroupProperty:
		groupByProperty(issues, spec, c, add)
	case GroupPriority:
		for _, p := range domain.Priorities {
			add("priority:"+string(p), priorityBucket(p), nil)
		}
		for _, is := range issues {
			add("priority:"+string(is.Priority), priorityBucket(is.Priority), is)
		}
	case GroupLabel:
		for _, is := range issues {
			ids := is.LabelIDs()
			if len(ids) == 0 {
				add("label:none", func() bucket {
					return bucket{g: Group{Title: "No label", Value: domain.TableGroupValue{Kind: GroupLabel}}, order: []any{1, ""}}
				}, is)
			}
			for _, id := range ids {
				add("label:"+id, func() bucket {
					name := id
					if l := c.Labels[id]; l != nil {
						name = l.Name
					} else if is.Labels != nil {
						for _, l := range *is.Labels {
							if l.ID == id {
								name = l.Name
							}
						}
					}
					return bucket{g: Group{Title: name, Value: domain.TableGroupValue{Kind: GroupLabel, Value: mustJSON(id)}}, order: []any{0, lower(name)}}
				}, is)
			}
		}
	default:
		add("none", func() bucket {
			return bucket{g: Group{Title: "All issues", Value: domain.TableGroupValue{Kind: GroupNone}}}
		}, nil)
		byKey["none"].g.Issues = append(byKey["none"].g.Issues, issues...)
	}
	bs := make([]*bucket, 0, len(keys))
	for _, k := range keys {
		bs = append(bs, byKey[k])
	}
	slices.SortStableFunc(bs, func(a, b *bucket) int { return compareTuple(a.order, b.order) })
	out := make([]Group, len(bs))
	for i, b := range bs {
		out[i] = b.g
		out[i].Count = len(b.g.Issues)
	}
	return out
}

func orDefault(s, d string) string {
	if s == "" {
		return d
	}
	return s
}

func noProject() bucket {
	return bucket{g: Group{Title: "No project", Value: domain.TableGroupValue{Kind: GroupProject}}, order: []any{0, ""}}
}

func statusBucket(s string, c *Context) func() bucket {
	return func() bucket {
		return bucket{g: Group{Title: c.StatusName(s), Value: domain.TableGroupValue{Kind: GroupStatus, Status: s}}, order: []any{c.StatusRank(s)}}
	}
}

func priorityBucket(p domain.Priority) func() bucket {
	return func() bucket {
		title := map[domain.Priority]string{domain.PriorityUrgent: "Urgent", domain.PriorityHigh: "High", domain.PriorityMedium: "Medium", domain.PriorityLow: "Low", domain.PriorityNone: "No priority"}[p]
		return bucket{g: Group{Title: orDefault(title, string(p)), Value: domain.TableGroupValue{Kind: GroupPriority, Value: mustJSON(string(p))}}, order: []any{p.Rank()}}
	}
}

func mustJSON(v any) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}

func b64(raw []byte) string { return base64.RawURLEncoding.EncodeToString(raw) }

// groupByProperty: select options in definition order, then "unavailable" (value that is not an
// active option), then "unset"; checkbox false, true, unavailable, unset.
func groupByProperty(issues []*domain.Issue, spec domain.TableGroupSpec, c *Context, add func(string, func() bucket, *domain.Issue)) {
	def := c.Properties[spec.PropertyID]
	pid := spec.PropertyID
	valueBucket := func(raw []byte, title string, rank int) func() bucket {
		return func() bucket {
			return bucket{g: Group{Title: title, Value: domain.TableGroupValue{Kind: GroupProperty, PropertyID: pid, Value: raw, ValueState: "value"}}, order: []any{rank, ""}}
		}
	}
	stateBucket := func(state, title string, rank int) func() bucket {
		return func() bucket {
			return bucket{g: Group{Title: title, Value: domain.TableGroupValue{Kind: GroupProperty, PropertyID: pid, ValueState: state}}, order: []any{rank, ""}}
		}
	}
	isCheckbox := def != nil && def.Type == domain.PropCheckbox
	nOpts := 0
	if def != nil {
		nOpts = len(def.Config.Options)
	}
	if spec.IncludeEmpty && def != nil {
		if isCheckbox {
			add("property:"+pid+":value:"+b64([]byte("false")), valueBucket([]byte("false"), "Unchecked", 0), nil)
			add("property:"+pid+":value:"+b64([]byte("true")), valueBucket([]byte("true"), "Checked", 1), nil)
		} else {
			for i, o := range def.Config.Options {
				raw := mustJSON(o.ID)
				add("property:"+pid+":value:"+b64(raw), valueBucket(raw, o.Name, i), nil)
			}
		}
		add("property:"+pid+":unset:", stateBucket("unset", "No value", nOpts+2), nil)
	}
	for _, is := range issues {
		v, ok := propertyValue(is, pid)
		if !ok {
			add("property:"+pid+":unset:", stateBucket("unset", "No value", nOpts+2), is)
			continue
		}
		raw := mustJSON(v)
		if isCheckbox {
			if b, isBool := v.(bool); isBool {
				rank, title := 0, "Unchecked"
				if b {
					rank, title = 1, "Checked"
				}
				add("property:"+pid+":value:"+b64(raw), valueBucket(raw, title, rank), is)
				continue
			}
		} else if s, isStr := v.(string); isStr && def != nil {
			if i := slices.IndexFunc(def.Config.Options, func(o domain.PropertyOption) bool { return o.ID == s }); i >= 0 {
				add("property:"+pid+":value:"+b64(raw), valueBucket(raw, def.Config.Options[i].Name, i), is)
				continue
			}
		}
		add("property:"+pid+":unavailable:", stateBucket("unavailable", "Unavailable", nOpts+1), is)
	}
}

func compareTuple(a, b []any) int {
	for i := 0; i < len(a) && i < len(b); i++ {
		var r int
		switch x := a[i].(type) {
		case int:
			r = cmp.Compare(x, b[i].(int))
		case string:
			r = cmp.Compare(x, b[i].(string))
		}
		if r != 0 {
			return r
		}
	}
	return cmp.Compare(len(a), len(b))
}

// VisibleStatuses returns the board columns (visibleStatusKeys in status-category.ts): with a
// positive status filter exactly the filtered keys (hidden ignored); with a negated filter every
// active status minus the filtered and hidden ones; otherwise active statuses minus hidden. The
// web default for hidden is ["cancelled"].
func VisibleStatuses(f *domain.TableFilters, hidden []string, c *Context) []string {
	order := c.StatusOrder()
	active := func(k string) bool {
		for _, s := range c.Statuses {
			if s.Key == k {
				return s.ArchivedAt.IsZero()
			}
		}
		return true
	}
	var out []string
	if len(f.Statuses) > 0 && !f.Negated(domain.TFStatuses) {
		for _, k := range order {
			if slices.Contains(f.Statuses, k) {
				out = append(out, k)
			}
		}
		for _, k := range f.Statuses {
			if !slices.Contains(out, k) {
				out = append(out, k)
			}
		}
		return out
	}
	for _, k := range order {
		if !active(k) || slices.Contains(hidden, k) {
			continue
		}
		if len(f.Statuses) > 0 && slices.Contains(f.Statuses, k) {
			continue
		}
		out = append(out, k)
	}
	return out
}
