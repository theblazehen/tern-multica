package query

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/theblazehen/tern-multica/internal/domain"
)

func tm(s string) domain.Time {
	t, err := domain.ParseTime(s)
	if err != nil {
		panic(err)
	}
	return t
}

type ib struct{ domain.Issue }

func iss(id string, num int) *ib {
	return &ib{domain.Issue{ID: id, Number: num, Identifier: "NW-" + id, Title: "issue " + id, Status: "todo", Priority: "none",
		CreatorType: "member", CreatorID: "me", CreatedAt: tm("2026-11-01T00:00:00Z"), UpdatedAt: tm("2026-11-01T00:00:00Z"),
		Properties: map[string]json.RawMessage{}}}
}
func (b *ib) status(s string) *ib  { b.Status = s; return b }
func (b *ib) prio(p string) *ib    { b.Priority = domain.Priority(p); return b }
func (b *ib) title(t string) *ib   { b.Title = t; return b }
func (b *ib) project(p string) *ib { b.ProjectID = &p; return b }
func (b *ib) parent(p string) *ib  { b.ParentIssueID = &p; return b }
func (b *ib) due(d string) *ib     { b.DueDate = tm(d); return b }
func (b *ib) pos(p float64) *ib    { b.Position = p; return b }
func (b *ib) created(s string) *ib { b.CreatedAt = tm(s); return b }
func (b *ib) blocked(n int) *ib    { b.BlockedCount = n; return b }
func (b *ib) creator(t, id string) *ib {
	b.CreatorType, b.CreatorID = t, id
	return b
}
func (b *ib) assign(t, id string) *ib { b.AssigneeType, b.AssigneeID = &t, &id; return b }
func (b *ib) labels(ids ...string) *ib {
	ls := []domain.Label{}
	for _, id := range ids {
		ls = append(ls, domain.Label{ID: id, Name: "L" + id})
	}
	b.Labels = &ls
	return b
}
func (b *ib) prop(def string, v any) *ib {
	raw, _ := json.Marshal(v)
	b.Properties[def] = raw
	return b
}

func build(bs ...*ib) []domain.Issue {
	out := make([]domain.Issue, len(bs))
	for i, b := range bs {
		out[i] = b.Issue
	}
	return out
}

func ids(xs []*domain.Issue) []string {
	out := make([]string, len(xs))
	for i, x := range xs {
		out[i] = x.ID
	}
	return out
}

func testCtx() *Context {
	owner := "me"
	return NewContext(Catalog{
		Me:  "me",
		Now: time.Date(2026, 12, 3, 15, 0, 0, 0, time.UTC), // Thursday
		Statuses: []domain.IssueStatus{
			{Key: "done", Category: "done", IsSystem: true},
			{Key: "todo", Category: "unstarted", IsSystem: true},
			{Key: "backlog", Category: "unstarted", IsSystem: true},
			{Key: "cancelled", Category: "closed", IsSystem: true},
			{Key: "in_progress", Category: "started", IsSystem: true},
			{Key: "in_review", Category: "started", IsSystem: true},
			{Key: "qa", Category: "started", Position: 5},
			{Key: "blocked", Category: "started", IsSystem: true},
		},
		Projects: []domain.Project{{ID: "p1", Title: "Zeta", Status: "in_progress"}, {ID: "p2", Title: "alpha", Status: "paused"}},
		Agents:   []domain.Agent{{ID: "a-mine", Name: "Atlas", OwnerID: &owner}, {ID: "a-other", Name: "other"}},
		Squads:   []domain.Squad{{ID: "sq", Name: "Squad", LeaderID: "a-mine"}},
		Members:  []domain.Member{{UserID: "me", Name: "Maya"}, {UserID: "u2", Name: "Bob"}},
		Properties: []domain.PropertyDef{
			{ID: "sel", Type: domain.PropSelect, Config: struct {
				Options []domain.PropertyOption `json:"options,omitempty"`
			}{Options: []domain.PropertyOption{{ID: "o-hi", Name: "Hi"}, {ID: "o-lo", Name: "Lo"}}}},
			{ID: "num", Type: domain.PropNumber},
		},
		Tasks:      []domain.Task{{IssueID: "r1", AgentID: "a-mine", Status: "running"}, {IssueID: "q1", Status: "queued"}, {IssueID: "d1", Status: "completed"}},
		Subscribed: []string{"s1"},
	})
}

func run(issues []domain.Issue, f domain.TableFilters, search string) []string {
	q := domain.TableQuery{Filters: f, Search: search}
	return ids(Filter(issues, &q, testCtx()))
}

func TestFilterSemantics(t *testing.T) {
	data := build(
		iss("1", 1).status("todo").prio("high").assign("member", "me").project("p1").labels("L1", "L2").due("2026-12-01"),
		iss("2", 2).status("in_review").prio("urgent").assign("agent", "a-mine").project("p2").labels("L2").due("2026-12-03"),
		iss("3", 3).status("done").prio("none").labels().due("2026-12-07"),
		iss("4", 4).status("backlog").prio("low").assign("squad", "sq").project("p1").parent("1").due("2026-12-09"),
		iss("5", 5).status("cancelled").assign("member", "u2").creator("agent", "a-other").blocked(1),
	)
	cases := []struct {
		name string
		f    domain.TableFilters
		want []string
	}{
		{"status OR", domain.TableFilters{Statuses: []string{"todo", "done"}}, []string{"1", "3"}},
		{"status negated", domain.TableFilters{Statuses: []string{"todo", "done"}, Negate: []string{"statuses"}}, []string{"2", "4", "5"}},
		{"assignee unassigned only", domain.TableFilters{IncludeNoAssignee: true}, []string{"3"}},
		{"assignee agent or none", domain.TableFilters{Assignees: []domain.ActorRef{{Type: "agent", ID: "a-mine"}}, IncludeNoAssignee: true}, []string{"2", "3"}},
		{"assignee is-not keeps unassigned", domain.TableFilters{Assignees: []domain.ActorRef{{Type: "member", ID: "me"}}, Negate: []string{"assignees"}}, []string{"2", "3", "4", "5"}},
		{"creator", domain.TableFilters{Creators: []domain.ActorRef{{Type: "agent", ID: "a-other"}}}, []string{"5"}},
		{"project or none", domain.TableFilters{ProjectIDs: []string{"p2"}, IncludeNoProject: true}, []string{"2", "3", "5"}},
		{"project status: no project never matches", domain.TableFilters{ProjectStatuses: []string{"paused"}}, []string{"2"}},
		{"project status negated keeps no-project", domain.TableFilters{ProjectStatuses: []string{"paused"}, Negate: []string{"project_statuses"}}, []string{"1", "3", "4", "5"}},
		{"labels ANY", domain.TableFilters{LabelIDs: []string{"L1", "L2"}}, []string{"1", "2"}},
		{"labels is-not keeps unlabelled", domain.TableFilters{LabelIDs: []string{"L2"}, Negate: []string{"label_ids"}}, []string{"3", "4", "5"}},
		{"due overdue", domain.TableFilters{DueDates: []string{"overdue"}, Today: "2026-12-03"}, []string{"1"}},
		{"due today+none", domain.TableFilters{DueDates: []string{"today", "none"}, Today: "2026-12-03"}, []string{"2", "5"}},
		{"due this week (Mon 30 Nov..Sun 6 Dec)", domain.TableFilters{DueDates: []string{"this_week"}, Today: "2026-12-03"}, []string{"1", "2"}},
		{"due next 7 days", domain.TableFilters{DueDates: []string{"next_7_days"}, Today: "2026-12-03"}, []string{"2", "3", "4"}},
		{"relation assigned", domain.TableFilters{Relations: []string{"assigned"}}, []string{"1"}},
		{"relation my_agents (agent + squad led by mine)", domain.TableFilters{Relations: []string{"my_agents"}}, []string{"2", "4"}},
		{"relation blocked excludes closed", domain.TableFilters{Relations: []string{"blocked"}}, nil},
		{"working only", domain.TableFilters{WorkingOnly: true}, nil},
		{"no sub-issues", domain.TableFilters{IncludeSubIssues: new(false)}, []string{"1", "2", "3", "5"}},
		{"AND across dimensions", domain.TableFilters{LabelIDs: []string{"L2"}, Priorities: []string{"urgent"}}, []string{"2"}},
	}
	for _, tc := range cases {
		got := run(data, tc.f, "")
		if !slices.Equal(got, tc.want) && !(len(got) == 0 && len(tc.want) == 0) {
			t.Errorf("%s: got %v want %v", tc.name, got, tc.want)
		}
	}
}

func TestRunningIdleAndSubscribed(t *testing.T) {
	data := build(iss("r1", 1), iss("q1", 2), iss("d1", 3), iss("s1", 4))
	if got := run(data, domain.TableFilters{WorkingOnly: true}, ""); !slices.Equal(got, []string{"r1"}) {
		t.Errorf("running: %v", got)
	}
	if got := run(data, domain.TableFilters{IdleOnly: true}, ""); !slices.Equal(got, []string{"d1", "s1"}) {
		t.Errorf("idle excludes queued and running: %v", got)
	}
	if got := run(data, domain.TableFilters{Relations: []string{"subscribed"}}, ""); !slices.Equal(got, []string{"s1"}) {
		t.Errorf("subscribed: %v", got)
	}
}

func TestPropertyFilters(t *testing.T) {
	data := build(
		iss("1", 1).prop("sel", "o-hi").prop("num", 5).prop("txt", "Release Notes").prop("date", "2026-12-10").prop("multi", []string{"a", "b"}).prop("chk", true),
		iss("2", 2).prop("sel", "o-lo").prop("num", 12),
		iss("3", 3),
	)
	pf := func(def string, vals ...domain.PropertyFilterValue) domain.TableFilters {
		return domain.TableFilters{Properties: map[string][]domain.PropertyFilterValue{def: vals}}
	}
	eq := func(s string) domain.PropertyFilterValue { return domain.PropertyFilterValue{Eq: s} }
	op := func(o, v string) domain.PropertyFilterValue { return domain.PropertyFilterValue{Op: o, Eq: v} }
	cases := []struct {
		name string
		f    domain.TableFilters
		want []string
	}{
		{"select eq", pf("sel", eq("o-hi")), []string{"1"}},
		{"select or unset", pf("sel", eq("o-lo"), eq(domain.NoPropertyValue)), []string{"2", "3"}},
		{"number gt", pf("num", op("gt", "5")), []string{"2"}},
		{"number gte", pf("num", op("gte", "5")), []string{"1", "2"}},
		{"number eq string", pf("num", eq("12")), []string{"2"}},
		{"text contains case-insensitive", pf("txt", op("contains", "notes")), []string{"1"}},
		{"empty needle never matches", pf("txt", op("contains", "")), nil},
		{"date before", pf("date", op("before", "2026-12-11")), []string{"1"}},
		{"multi contains member", pf("multi", eq("b")), []string{"1"}},
		{"checkbox", pf("chk", eq("true")), []string{"1"}},
		{"AND across definitions", domain.TableFilters{Properties: map[string][]domain.PropertyFilterValue{"sel": {eq("o-hi")}, "num": {op("lt", "3")}}}, nil},
	}
	for _, tc := range cases {
		got := run(data, tc.f, "")
		if !slices.Equal(got, tc.want) && !(len(got) == 0 && len(tc.want) == 0) {
			t.Errorf("%s: got %v want %v", tc.name, got, tc.want)
		}
	}
}

func TestSearch(t *testing.T) {
	data := build(iss("1", 12).title("Fix the Board drag"), iss("2", 120).title("board polish"), iss("3", 3).title("Other"))
	for q, want := range map[string][]string{
		"board":     {"1", "2"},
		"BOARD fix": {"1"},
		"12":        {"1"},
		"NW-120":    {"2"},
		"  ":        {"1", "2", "3"},
	} {
		if got := run(data, domain.TableFilters{}, q); !slices.Equal(got, want) {
			t.Errorf("%q: got %v want %v", q, got, want)
		}
		var direct []string // the single-issue path agrees with Filter's compiled search
		for i := range data {
			if MatchSearch(&data[i], q) {
				direct = append(direct, data[i].ID)
			}
		}
		if !slices.Equal(direct, want) {
			t.Errorf("MatchSearch %q: got %v want %v", q, direct, want)
		}
	}
}

func TestAdvancedTree(t *testing.T) {
	data := build(
		iss("1", 1).status("todo").prio("high"),
		iss("2", 2).status("done").prio("high"),
		iss("3", 3).status("todo").prio("low").assign("agent", "a-mine"),
	)
	v := func(s ...string) []domain.PropertyFilterValue {
		out := []domain.PropertyFilterValue{}
		for _, x := range s {
			out = append(out, domain.PropertyFilterValue{Eq: x})
		}
		return out
	}
	tree := &domain.TableFilterNode{Match: "any", Children: []domain.TableFilterNode{
		{Field: "statuses", Values: v("done")},
		{Match: "all", Children: []domain.TableFilterNode{
			{Field: "priorities", Values: v("low")},
			{Field: "assignees", Negate: true, Values: v("none")},
		}},
		{Field: "label_ids"}, // empty condition is pruned, never TRUE
	}}
	if got := run(data, domain.TableFilters{Advanced: tree}, ""); !slices.Equal(got, []string{"2", "3"}) {
		t.Errorf("advanced: %v", got)
	}
	empty := &domain.TableFilterNode{Match: "any", Children: []domain.TableFilterNode{{Field: "statuses"}}}
	if got := run(data, domain.TableFilters{Advanced: empty}, ""); len(got) != 3 {
		t.Errorf("empty tree must not filter: %v", got)
	}
}

func TestSort(t *testing.T) {
	c := testCtx()
	data := build(
		iss("a", 1).prio("low").due("2026-12-05").pos(3).created("2026-11-01T00:00:00Z").status("done"),
		iss("b", 2).prio("urgent").pos(1).created("2026-11-02T00:00:00Z").status("qa"),
		iss("c", 3).prio("none").due("2026-12-01").pos(2).created("2026-11-03T00:00:00Z").status("backlog"),
		iss("d", 4).prio("urgent").pos(1).created("2026-11-04T00:00:00Z").status("in_review"),
	)
	ptrs := func() []*domain.Issue {
		out := make([]*domain.Issue, len(data))
		for i := range data {
			out[i] = &data[i]
		}
		return out
	}
	cases := []struct {
		s    domain.TableSort
		want []string
	}{
		{domain.TableSort{Field: "priority", Direction: "asc"}, []string{"d", "b", "a", "c"}}, // ties: created desc
		{domain.TableSort{Field: "priority", Direction: "desc"}, []string{"c", "a", "d", "b"}},
		{domain.TableSort{Field: "due_date", Direction: "asc"}, []string{"c", "a", "d", "b"}},  // nulls last
		{domain.TableSort{Field: "due_date", Direction: "desc"}, []string{"a", "c", "d", "b"}}, // nulls last in desc too
		{domain.TableSort{Field: "position", Direction: "desc"}, []string{"d", "b", "c", "a"}}, // position always asc
		{domain.TableSort{Field: "status", Direction: "asc"}, []string{"c", "d", "b", "a"}},    // catalog order: backlog, in_review, qa(custom started), done
		{domain.TableSort{Field: "created_at", Direction: "desc"}, []string{"d", "c", "b", "a"}},
	}
	for _, tc := range cases {
		xs := ptrs()
		Sort(xs, tc.s, c)
		if got := ids(xs); !slices.Equal(got, tc.want) {
			t.Errorf("%+v: got %v want %v", tc.s, got, tc.want)
		}
	}
}

// TestSortTotalOrder: the unstable sort must give one order whatever the input order, so equal
// sort keys and equal created_at fall back to id DESC.
func TestSortTotalOrder(t *testing.T) {
	c := testCtx()
	data := build(
		iss("a", 1).pos(1), iss("b", 2).pos(1), iss("c", 3).pos(1), iss("d", 4).pos(0),
		iss("e", 5).pos(1).created("2026-11-05T00:00:00Z"), iss("f", 6).pos(1), iss("g", 7).pos(1),
	)
	want := []string{"d", "e", "g", "f", "c", "b", "a"}
	for _, perm := range [][]int{{0, 1, 2, 3, 4, 5, 6}, {6, 5, 4, 3, 2, 1, 0}, {3, 0, 6, 1, 5, 2, 4}} {
		xs := make([]*domain.Issue, len(perm))
		for i, p := range perm {
			xs[i] = &data[p]
		}
		Sort(xs, domain.TableSort{Field: "position"}, c)
		if got := ids(xs); !slices.Equal(got, want) {
			t.Errorf("input %v: got %v want %v", perm, got, want)
		}
	}
}

func TestExcluded(t *testing.T) {
	for _, tc := range []struct {
		active, negated, positive, want bool
	}{
		{false, false, false, false}, // inactive dimensions never exclude
		{false, true, true, false},
		{true, false, true, false},
		{true, false, false, true},
		{true, true, true, true}, // "is not": a match is excluded
		{true, true, false, false},
	} {
		evaluated := false
		got := excluded(tc.active, tc.negated, func() bool { evaluated = true; return tc.positive })
		if got != tc.want {
			t.Errorf("%+v: got %v", tc, got)
		}
		if evaluated && !tc.active {
			t.Errorf("%+v: predicate evaluated for an inactive dimension", tc)
		}
	}
}

func TestStatusOrder(t *testing.T) {
	got := testCtx().StatusOrder()
	want := []string{"backlog", "todo", "in_progress", "in_review", "blocked", "qa", "done", "cancelled"}
	if !slices.Equal(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
}

func titles(gs []Group) []string {
	out := []string{}
	for _, g := range gs {
		out = append(out, g.Title)
	}
	return out
}

func TestGrouping(t *testing.T) {
	c := testCtx()
	data := build(
		iss("1", 1).status("todo").assign("agent", "a-mine").project("p1").labels("L1", "L2").prop("sel", "o-lo"),
		iss("2", 2).status("in_review").assign("member", "u2").labels("L2").prop("sel", "gone"),
		iss("3", 3).status("cancelled").project("p2"),
		iss("4", 4).status("todo").assign("squad", "sq").project("p1"),
	)
	all := make([]*domain.Issue, len(data))
	for i := range data {
		all[i] = &data[i]
	}
	cols := VisibleStatuses(&domain.TableFilters{}, []string{"cancelled"}, c)
	st := GroupIssues(all, GroupSpec("status"), cols, c)
	if len(st) != 7 || st[1].Key != "status:todo" || len(st[1].Issues) != 2 || st[0].Key != "status:backlog" || len(st[0].Issues) != 0 {
		t.Errorf("status columns: %v", titles(st))
	}
	for _, g := range st {
		if g.Key == "status:cancelled" {
			t.Error("hidden status rendered")
		}
	}
	as := GroupIssues(all, GroupSpec("assignee"), nil, c)
	if got := titles(as); !slices.Equal(got, []string{"Bob", "Atlas", "Squad", "No assignee"}) {
		t.Errorf("assignee order member<agent<squad<none: %v", got)
	}
	ps := GroupIssues(all, GroupSpec("project"), nil, c)
	if got := titles(ps); !slices.Equal(got, []string{"No project", "alpha", "Zeta"}) {
		t.Errorf("project order: %v", got)
	}
	ls := GroupIssues(all, GroupSpec("label"), nil, c)
	if got := titles(ls); !slices.Equal(got, []string{"LL1", "LL2", "No label"}) || len(ls[1].Issues) != 2 {
		t.Errorf("label multi-membership: %v", got)
	}
	pr := GroupIssues(all, GroupSpec("property:sel"), nil, c)
	if got := titles(pr); !slices.Equal(got, []string{"Hi", "Lo", "Unavailable", "No value"}) || len(pr[0].Issues) != 0 || len(pr[3].Issues) != 2 {
		t.Errorf("select property groups: %v", got)
	}
	pri := GroupIssues(all, GroupSpec("priority"), nil, c)
	if pri[0].Title != "Urgent" || pri[4].Title != "No priority" || len(pri[4].Issues) != 4 {
		t.Errorf("priority groups: %v", titles(pri))
	}
}

func TestVisibleStatuses(t *testing.T) {
	c := testCtx()
	if got := VisibleStatuses(&domain.TableFilters{Statuses: []string{"cancelled", "todo"}}, []string{"cancelled"}, c); !slices.Equal(got, []string{"todo", "cancelled"}) {
		t.Errorf("positive filter shows exactly filtered (hidden ignored): %v", got)
	}
	if got := VisibleStatuses(&domain.TableFilters{Statuses: []string{"todo"}, Negate: []string{"statuses"}}, []string{"cancelled"}, c); slices.Contains(got, "todo") || slices.Contains(got, "cancelled") || len(got) != 6 {
		t.Errorf("negated filter: %v", got)
	}
}

func TestCompile(t *testing.T) {
	c := testCtx()
	v := domain.ViewQuery{
		StatusFilters: []string{"todo"}, NegatedFilters: []string{"status", "label", "project"},
		ProjectFilters: []string{"p1"}, DueDateFilters: []string{"overdue"},
		DateFilter: &domain.DateFilter{Field: "created_at", Preset: "last_3_days"}, AgentRunningFilter: true, AgentIdleFilter: true,
		PropertyFilters: map[string][]domain.PropertyFilterValue{"sel": {{Eq: "o-hi"}}, "archived-def": {{Eq: "x"}}, "num": {}},
	}
	q := Compile(v, domain.ViewDisplay{SortBy: "position", Grouping: "assignee"}, domain.TableScope{Kind: "project", ProjectID: "p1"}, " x ", c)
	if q.Filters.ProjectIDs != nil || slices.Contains(q.Filters.Negate, "project_ids") {
		t.Errorf("project scope must drop the project dimension: %+v", q.Filters)
	}
	if !slices.Equal(q.Filters.Negate, []string{"statuses"}) {
		t.Errorf("negate only dimensions with values: %v", q.Filters.Negate)
	}
	if q.Filters.Today != "2026-12-03" || q.Filters.Date == nil || q.Filters.Date.Start != "2026-12-01T00:00:00Z" || q.Filters.Date.End != "2026-12-04T00:00:00Z" {
		t.Errorf("dates: today=%s date=%+v", q.Filters.Today, q.Filters.Date)
	}
	if !q.Filters.WorkingOnly || q.Filters.IdleOnly {
		t.Error("running wins over idle")
	}
	if len(q.Filters.Properties) != 1 || q.Filters.Properties["sel"] == nil {
		t.Errorf("inactive/empty property filters stripped: %v", q.Filters.Properties)
	}
	if q.Sort.Field != "updated_at" || q.Sort.Direction != "desc" {
		t.Errorf("manual order only when grouped by status: %+v", q.Sort)
	}
	if q.Filters.IncludeSubIssues == nil || !*q.Filters.IncludeSubIssues {
		t.Error("showSubIssues defaults true")
	}
	q = Compile(domain.ViewQuery{UnreadFilter: true}, domain.ViewDisplay{}, domain.TableScope{Kind: "workspace"}, "", c)
	if got := run(build(iss("1", 1)), q.Filters, ""); len(got) != 0 {
		t.Errorf("unread with no unread issues must match nothing: %v", got)
	}
}

func TestRowsHierarchyAndPaging(t *testing.T) {
	c := testCtx()
	data := build(
		iss("p", 1).status("todo").pos(1),
		iss("k1", 2).status("todo").parent("p").pos(2),
		iss("k2", 3).status("done").parent("p").pos(3),
		iss("orphan", 4).status("todo").parent("missing").pos(4),
		iss("x", 5).status("todo").pos(5),
	)
	req := domain.TableRowsRequest{Query: domain.TableQuery{Filters: domain.TableFilters{Statuses: []string{"todo"}}, Sort: domain.TableSort{Field: "position"}},
		Group: domain.TableGroupSpec{Kind: "none"}, Page: domain.TablePage{Limit: 2}}
	req.Hierarchy.Enabled = true
	r := Rows(data, req, c)
	if r.Total != 3 || len(r.Rows) != 2 || r.Rows[0].Issue.ID != "p" || r.Rows[0].DirectChildCount != 1 || r.NextCursor == nil {
		t.Fatalf("page1 %+v", r)
	}
	req.Page.Cursor = r.NextCursor
	r = Rows(data, req, c)
	if len(r.Rows) != 1 || r.Rows[0].Issue.ID != "x" || r.NextCursor != nil {
		t.Fatalf("page2 %+v", r)
	}
	req.Page.Cursor, req.ParentID = nil, new("p")
	r = Rows(data, req, c)
	if len(r.Rows) != 1 || r.Rows[0].Issue.ID != "k1" {
		t.Fatalf("children of p within membership: %+v", r)
	}
	g := Groups(data, domain.TableGroupsRequest{Query: domain.TableQuery{}, Group: domain.TableGroupSpec{Kind: "status"}}, c)
	if len(g.Groups) != 2 || g.Groups[0].Key != "status:todo" || g.Groups[0].Count != 4 {
		t.Fatalf("groups %+v", g)
	}
	f := Facets(data, domain.TableFacetsRequest{Query: domain.TableQuery{Filters: domain.TableFilters{Statuses: []string{"done"}}}, Facets: []domain.TableFacetSpec{{Kind: "status"}}}, c)
	if f.Total != 1 || len(f.Facets[0].Values) != 2 {
		t.Fatalf("facets exclude their own dimension: %+v", f)
	}
	f = Facets(data, domain.TableFacetsRequest{Facets: []domain.TableFacetSpec{{Kind: "assignee"}, {Kind: "project"}}}, c)
	if f.Facets[0].Values[0].Key != "__none__" || f.Facets[1].Values[0].Key != "__none__" {
		t.Fatalf("no assignee/project facet key must be __none__ as on the server: %+v", f.Facets)
	}
	pdata := build(iss("a", 1).prop("num", 3).prop("sel", "o-hi"), iss("b", 2))
	f = Facets(pdata, domain.TableFacetsRequest{Facets: []domain.TableFacetSpec{{Kind: "property", PropertyID: "num"}, {Kind: "property", PropertyID: "sel"}}}, c)
	if got := f.Facets[0].Values; len(got) != 2 || got[0].Key != "__set__" || got[1].Key != "__none__" {
		t.Fatalf("number property facet must bucket __set__/__none__: %+v", got)
	}
	if got := f.Facets[1].Values; got[0].Key != "o-hi" || got[1].Key != "__none__" {
		t.Fatalf("select property facet by option: %+v", got)
	}
}
