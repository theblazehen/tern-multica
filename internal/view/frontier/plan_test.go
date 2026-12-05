package frontier

import (
	"slices"
	"testing"

	"github.com/theblazehen/tern-multica/internal/domain"
	"github.com/theblazehen/tern-multica/internal/store/query"
)

func iss(n int, status string, mods ...func(*domain.Issue)) domain.Issue {
	is := domain.Issue{ID: id(n), Number: n, Identifier: ident(n), Title: ident(n), Status: status, Priority: domain.PriorityNone}
	proj := "P"
	is.ProjectID = &proj
	for _, m := range mods {
		m(&is)
	}
	return is
}

func id(n int) string    { return "id" + string(rune('A'+n%26)) + string(rune('a'+n/26)) }
func ident(n int) string { return "NW-" + itoa(n) }
func itoa(n int) string {
	if n < 10 {
		return string(rune('0' + n))
	}
	return itoa(n/10) + string(rune('0'+n%10))
}

func after(ns ...int) func(*domain.Issue) {
	return func(is *domain.Issue) {
		for _, n := range ns {
			is.BlockedBy = append(is.BlockedBy, domain.IssueBlocker{IssueRef: domain.IssueRef{ID: id(n), Identifier: ident(n)}})
		}
	}
}

func parent(n int) func(*domain.Issue) {
	return func(is *domain.Issue) { p := id(n); is.ParentIssueID = &p }
}

func agent(is *domain.Issue) { t, a := "agent", "atlas"; is.AssigneeType, is.AssigneeID = &t, &a }

func labelled(name string) func(*domain.Issue) {
	return func(is *domain.Issue) { is.Labels = &[]domain.Label{{ID: "l", Name: name}} }
}

func noProject(is *domain.Issue) { is.ProjectID = nil }

func ctx() *query.Context { return query.NewContext(query.Catalog{}) }

// samplePlan is a slice of the real plan: epic 70 with children 80, 85 (cancelled), 86 after 80, 89 after
// 86, 87 after 85; 72 done before its blocker 71; 90/91 loose todo, 91 recurring; 95 in review after 80.
func samplePlan() []domain.Issue {
	return []domain.Issue{
		iss(70, "todo"),
		iss(80, "backlog", parent(70)),
		iss(85, "cancelled", parent(70)),
		iss(86, "todo", parent(70), after(80)),
		iss(89, "todo", parent(70), after(86)),
		iss(87, "todo", parent(70), after(85)),
		iss(71, "todo"),
		iss(72, "done", after(71)),
		iss(90, "todo"),
		iss(91, "todo", labelled("Recurring")),
		iss(95, "in_review", after(80)),
		iss(99, "todo", noProject, after(80)),
	}
}

func get(p *Plan, n int) *domain.Issue { return p.ByID[id(n)] }

func TestReadiness(t *testing.T) {
	all := samplePlan()
	all = append(all, iss(96, "in_progress", parent(70)), iss(97, "todo", parent(70)))
	q := ctx()
	q.SetTasks([]domain.Task{{IssueID: id(97), Status: domain.TaskRunning}})
	p := NewPlan(all, "P", q, false)
	cases := []struct {
		n    int
		want Readiness
	}{
		{80, Ready}, {85, Cancelled}, {86, Waiting}, {89, Waiting}, {87, Ready}, {72, Done}, {71, Ready},
		{95, Human}, {96, Running}, {97, Running},
	}
	for _, c := range cases {
		if got := p.Readiness(get(p, c.n)); got != c.want {
			t.Errorf("NW-%d: readiness %v, want %v", c.n, got.Label(), c.want.Label())
		}
	}
}

func TestPlannedEpicsScope(t *testing.T) {
	p := NewPlan(samplePlan(), "P", ctx(), false)
	if len(p.Epics) != 1 || p.Epics[0].Number != 70 {
		t.Fatalf("epics = %v", idents(p.Epics))
	}
	var nums []int
	for _, is := range p.Planned {
		nums = append(nums, is.Number)
	}
	slices.Sort(nums)
	// 99 is out of scope (no project) and only a dependent, so it is not planned; 70 is an epic.
	want := []int{71, 72, 80, 85, 86, 87, 89, 95}
	if !slices.Equal(nums, want) {
		t.Errorf("planned = %v, want %v", nums, want)
	}
	// settled work stays only when it explains an open issue's readiness: 85 (87 waits on it) yes, 72 no.
	var nodes []int
	for _, is := range p.Nodes {
		nodes = append(nodes, is.Number)
	}
	if slices.Contains(nodes, 72) || !slices.Contains(nodes, 85) {
		t.Errorf("nodes = %v: want 85 kept and 72 hidden", nodes)
	}
	if all := NewPlan(samplePlan(), "P", ctx(), true); len(all.Nodes) != len(all.Planned) {
		t.Errorf("showSettled: %d nodes, %d planned", len(all.Nodes), len(all.Planned))
	}
}

func TestOutOfScopeBlockerJoinsPlan(t *testing.T) {
	other := "Q"
	all := []domain.Issue{iss(1, "todo", func(is *domain.Issue) { is.ProjectID = &other }), iss(2, "todo", after(1))}
	p := NewPlan(all, "P", ctx(), false)
	if len(p.Planned) != 2 || p.Readiness(get(p, 2)) != Waiting {
		t.Fatalf("planned %v, readiness %v", idents(p.Planned), p.Readiness(get(p, 2)).Label())
	}
}

func TestDepthChainCritical(t *testing.T) {
	p := NewPlan(samplePlan(), "P", ctx(), false)
	for n, want := range map[int]int{80: 0, 86: 1, 89: 2, 87: 1, 72: 1} {
		if got := p.Depth(get(p, n)); got != want {
			t.Errorf("depth NW-%d = %d, want %d", n, got, want)
		}
	}
	if got := p.Chain(get(p, 89)); got != 3 {
		t.Errorf("chain NW-89 = %d, want 3", got)
	}
	if got := idents(p.Critical); got != "NW-80, NW-86, NW-89" {
		t.Errorf("critical = %q", got)
	}
	if got := idents(p.Unblocks(get(p, 80))); got != "NW-86, NW-89, NW-95" {
		t.Errorf("unblocks NW-80 = %q", got) // 99 is out of scope, so not a dependent here
	}
	if got := idents(p.CancelledBlockers(get(p, 87))); got != "NW-85" {
		t.Errorf("cancelled prereqs of 87 = %q", got)
	}
}

func TestCriticalPathRecomputesAfterDone(t *testing.T) {
	all := samplePlan()
	for i := range all {
		if all[i].Number == 80 {
			all[i].Status = "done"
		}
	}
	p := NewPlan(all, "P", ctx(), false)
	if p.Readiness(get(p, 86)) != Ready {
		t.Fatalf("86 should be freed by 80 done")
	}
	if got := idents(p.Critical); got != "NW-86, NW-89" {
		t.Errorf("critical = %q", got)
	}
}

func TestCycleGuard(t *testing.T) {
	all := []domain.Issue{iss(1, "todo", after(2)), iss(2, "todo", after(1))}
	p := NewPlan(all, "P", ctx(), false)
	_ = p.Depth(get(p, 1))
	_ = p.Chain(get(p, 1))
	if len(p.Critical) > 2 {
		t.Errorf("critical path through a cycle: %v", idents(p.Critical))
	}
}

func TestReadyNow(t *testing.T) {
	p := NewPlan(samplePlan(), "P", ctx(), false)
	// frontier (80 critical first; 87 and 71 unblock nothing open, so plan order) + loose todo 90; 91 recurring hidden.
	if got := idents(p.ReadyNow()); got != "NW-80, NW-87, NW-71, NW-90" {
		t.Errorf("ready now = %q", got)
	}
	if len(p.Recurring) != 1 || p.Recurring[0].Number != 91 {
		t.Errorf("recurring = %v", idents(p.Recurring))
	}
	if got := idents(p.Frontier()); got != "NW-80, NW-87, NW-71" {
		t.Errorf("frontier = %q", got)
	}
}

func TestColumnsOrder(t *testing.T) {
	p := NewPlan(samplePlan(), "P", ctx(), false)
	cols := p.Columns()
	if len(cols) != 3 || cols[0].Depth != 0 || cols[2].Depth != 2 {
		t.Fatalf("columns = %+v", cols)
	}
	// depth 0: ready first, critical (80) before 71; cancelled 85 last.
	if got := idents(cols[0].Issues); got != "NW-80, NW-71, NW-85" {
		t.Errorf("depth 0 = %q", got)
	}
}

func TestStartStatusAndRuns(t *testing.T) {
	q := query.NewContext(query.Catalog{Statuses: []domain.IssueStatus{
		{Key: "backlog", Category: "backlog"}, {Key: "todo", Category: "todo"}, {Key: "doing", Category: "started", Position: 0},
		{Key: "in_progress", Category: "in_progress", Position: 1}, {Key: "done", Category: "done"},
	}})
	is := iss(5, "backlog")
	if got := StartStatus(&is, nil, q); got != "doing" {
		t.Errorf("catalog start = %q", got)
	}
	wfs := []domain.Workflow{
		{IsDefault: true, Steps: []domain.WorkflowStep{{StatusKey: "todo"}, {StatusKey: "doing"}}},
		{ProjectIDs: []string{"P"}, Steps: []domain.WorkflowStep{{StatusKey: "backlog"}, {StatusKey: "in_progress"}, {StatusKey: "doing"}}},
	}
	if got := StartStatus(&is, wfs, q); got != "in_progress" {
		t.Errorf("project workflow start = %q", got)
	}
	if StartRuns(&is, nil) {
		t.Error("unassigned issue never starts a run")
	}
	agent(&is)
	if !StartRuns(&is, nil) {
		t.Error("agent-owned backlog issue leaving backlog starts a run")
	}
	is.Status = "todo"
	if StartRuns(&is, nil) {
		t.Error("leaving todo does not enqueue (only the backlog key parks work)")
	}
	if got := DoneStatus(&is, wfs, q); got != "done" {
		t.Errorf("done status = %q", got)
	}
}

func TestScopeScore(t *testing.T) {
	s := ScopeScore(samplePlan())
	// edges: 86,89,87,72,95 = 5 edges*3 = 15; parents: 80,85,86,89,87 = 5 → 20 (99 has no project)
	if s["P"] != 20 {
		t.Errorf("score = %d", s["P"])
	}
	if got := bestScope(samplePlan()); got != "P" {
		t.Errorf("best scope = %q", got)
	}
}
