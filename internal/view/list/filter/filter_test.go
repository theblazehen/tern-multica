package filter

import (
	"slices"
	"testing"
	"time"

	"github.com/theblazehen/tern-multica/internal/domain"
	"github.com/theblazehen/tern-multica/internal/store"
	"github.com/theblazehen/tern-multica/internal/store/query"
)

func TestSetValuesRoundTrip(t *testing.T) {
	cases := []struct {
		dim  string
		vals []string
		want []string
	}{
		{domain.DimStatus, []string{"todo", "done"}, []string{"todo", "done"}},
		{domain.DimAssignee, []string{"member:u1", "none", "agent:a1"}, []string{"member:u1", "agent:a1", "none"}},
		{domain.DimCreator, []string{"member:u1", "bogus"}, []string{"member:u1"}},
		{domain.DimProject, []string{"none", "p1"}, []string{"p1", "none"}},
		{DimAgent, []string{"idle"}, []string{"idle"}},
		{DimAgent, []string{"running", "idle"}, []string{"running"}},
		{DimUnread, []string{"unread"}, []string{"unread"}},
		{DimDate, []string{"created_at:last_7_days"}, []string{"created_at:last_7_days"}},
		{DimDate, []string{"updated_at:2026-11-01..2026-11-30"}, []string{"updated_at:2026-11-01..2026-11-30"}},
		{"property:p9", []string{"opt1", domain.NoPropertyValue}, []string{"opt1", domain.NoPropertyValue}},
	}
	for _, tc := range cases {
		var m Model
		m.Set(tc.dim, tc.vals)
		if got := m.Values(tc.dim); !slices.Equal(got, tc.want) {
			t.Errorf("%s: Values = %v, want %v", tc.dim, got, tc.want)
		}
		m.Set(tc.dim, nil)
		if got := m.Values(tc.dim); len(got) != 0 {
			t.Errorf("%s: cleared, still %v", tc.dim, got)
		}
	}
}

func TestToggleSingleAndNegation(t *testing.T) {
	var m Model
	status := Dim{ID: domain.DimStatus, Negatable: true}
	m.Toggle(status, "todo")
	m.Toggle(status, "done")
	m.SetNegated(domain.DimStatus, true)
	if !m.Negated(domain.DimStatus) || !slices.Equal(m.Values(domain.DimStatus), []string{"todo", "done"}) {
		t.Fatalf("multi toggle/negate: %+v", m.Query)
	}
	m.Toggle(status, "todo")
	m.Toggle(status, "done")
	if m.Negated(domain.DimStatus) {
		t.Fatal("clearing the last value must drop is-not")
	}
	agent := Dim{ID: DimAgent, Single: true}
	m.Toggle(agent, "running")
	m.Toggle(agent, "idle")
	if !m.Query.AgentIdleFilter || m.Query.AgentRunningFilter {
		t.Fatalf("single replaces: %+v", m.Query)
	}
	m.Toggle(agent, "idle")
	if m.Query.AgentIdleFilter {
		t.Fatal("toggling the same single value clears it")
	}
}

func TestActiveAndApplyScope(t *testing.T) {
	m := Model{Scope: "agents"}
	m.Set(domain.DimLabel, []string{"l1"})
	m.Set("property:p1", []string{"x"})
	if n := m.Active(); n != 2 {
		t.Fatalf("Active = %d, want 2", n)
	}
	spec := store.ListSpec{}
	m.Apply(&spec)
	if spec.Scope.Kind != "workspace" || !slices.Equal(spec.Scope.AssigneeTypes, []string{"agent", "squad"}) {
		t.Fatalf("scope: %+v", spec.Scope)
	}
	my := store.ListSpec{Scope: domain.TableScope{Kind: "my", Relation: "assigned"}}
	m.Apply(&my)
	if my.Scope.AssigneeTypes != nil || my.Scope.Relation != "assigned" {
		t.Fatalf("my scope must be kept: %+v", my.Scope)
	}
}

func TestParseRange(t *testing.T) {
	cases := []struct {
		in       string
		from, to string
		ok       bool
	}{
		{"2026-11-01..2026-11-30", "2026-11-01", "2026-11-30", true},
		{" 2026-11-01 to 2026-11-02 ", "2026-11-01", "2026-11-02", true},
		{"2026-11-05", "2026-11-05", "2026-11-05", true},
		{"2026-11-30..2026-11-01", "", "", false},
		{"2026-13-01..2026-13-02", "", "", false},
		{"yesterday", "", "", false},
	}
	for _, tc := range cases {
		f, to, err := ParseRange(tc.in)
		if (err == nil) != tc.ok || f != tc.from || to != tc.to {
			t.Errorf("ParseRange(%q) = %q %q %v", tc.in, f, to, err)
		}
	}
}

func issue(id, status string, prio domain.Priority, assignee string) domain.Issue {
	is := domain.Issue{ID: id, Identifier: id, Status: status, Priority: prio, CreatorType: "member", CreatorID: "u1",
		CreatedAt: domain.Time{Time: time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)}}
	if assignee != "" {
		typ, aid := "member", assignee
		is.AssigneeType, is.AssigneeID = &typ, &aid
	}
	return is
}

func TestLocalCountsExcludeOwnDimension(t *testing.T) {
	issues := []domain.Issue{
		issue("A", "todo", domain.PriorityHigh, "u1"),
		issue("B", "todo", domain.PriorityLow, ""),
		issue("C", "done", domain.PriorityHigh, "u1"),
		issue("D", "in_progress", domain.PriorityHigh, "u2"),
	}
	qc := query.NewContext(query.Catalog{Me: "u1", Now: time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)})
	var m Model
	m.Set(domain.DimStatus, []string{"todo"})
	m.Set(domain.DimPriority, []string{"high"})
	statusChoices := []Value{{ID: "todo"}, {ID: "done"}, {ID: "in_progress"}}
	got := LocalCounts(issues, store.ListSpec{}, m, domain.DimStatus, statusChoices, qc)
	// status facet ignores the status filter but keeps priority=high: A(todo) C(done) D(in_progress)
	want := map[string]int{"todo": 1, "done": 1, "in_progress": 1}
	for k, n := range want {
		if got[k] != n {
			t.Errorf("status %s = %d, want %d (%v)", k, got[k], n, got)
		}
	}
	prio := LocalCounts(issues, store.ListSpec{}, m, domain.DimPriority, []Value{{ID: "high"}, {ID: "low"}}, qc)
	if prio["high"] != 1 || prio["low"] != 1 {
		t.Errorf("priority facet = %v, want high 1 low 1", prio)
	}
	asg := LocalCounts(issues, store.ListSpec{}, Model{}, domain.DimAssignee, []Value{{ID: "member:u1"}, {ID: "none"}}, qc)
	if asg["member:u1"] != 2 || asg["none"] != 1 {
		t.Errorf("assignee facet = %v", asg)
	}
	if len(m.Values(domain.DimStatus)) != 1 {
		t.Fatal("counting must not edit the model")
	}
}

func TestAdvancedTreeEdits(t *testing.T) {
	root := domain.AdvancedNode{Type: "group", Match: "all", Children: []domain.AdvancedNode{
		{Type: "condition", Field: "status", Values: []domain.PropertyFilterValue{{Eq: "todo"}}},
		{Type: "group", Match: "any", Children: []domain.AdvancedNode{
			{Type: "condition", Field: "label", Values: []domain.PropertyFilterValue{{Eq: "l1"}}},
		}},
	}}
	rows := flattenTree(root)
	if len(rows) != 4 || rows[3].depth != 2 || !slices.Equal(rows[3].path, []int{1, 0}) {
		t.Fatalf("flatten: %+v", rows)
	}
	if CountConditions(root) != 2 {
		t.Fatalf("count = %d", CountConditions(root))
	}
	removeAt(&root, []int{1, 0}) // emptied sub-group goes too
	if len(root.Children) != 1 || CountConditions(root) != 1 {
		t.Fatalf("remove: %+v", root)
	}
}

func TestNormalizeFacetKey(t *testing.T) {
	if normalizeFacetKey(domain.DimAssignee, "__none__") != "none" || normalizeFacetKey("property:x", "__none__") != "__none__" {
		t.Fatal("server none key must map to the filter's none for assignee/project only")
	}
}
