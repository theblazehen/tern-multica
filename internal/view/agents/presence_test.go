package agents

import (
	"slices"
	"testing"
	"time"

	"github.com/theblazehen/tern-multica/internal/domain"
)

var now = time.Date(2026, 12, 3, 13, 0, 0, 0, time.UTC)

func at(d time.Duration) domain.Time { return domain.Time{Time: now.Add(-d)} }

func TestRuntimeHealth(t *testing.T) {
	cases := []struct {
		rt   domain.Runtime
		want string
	}{
		{domain.Runtime{Status: "online", LastSeenAt: at(30 * 24 * time.Hour)}, "online"},
		{domain.Runtime{Status: "offline", LastSeenAt: at(2 * time.Minute)}, "recently_lost"},
		{domain.Runtime{Status: "offline", LastSeenAt: at(3 * time.Hour)}, "offline"},
		{domain.Runtime{Status: "offline", LastSeenAt: at(7 * 24 * time.Hour)}, "long_offline"},
		{domain.Runtime{Status: "offline"}, "long_offline"}, // never seen
	}
	for i, c := range cases {
		if got := runtimeHealth(&c.rt, now); got != c.want {
			t.Errorf("%d: %s want %s", i, got, c.want)
		}
	}
}

func TestDerivePresence(t *testing.T) {
	online := &domain.Runtime{Status: "online"}
	lost := &domain.Runtime{Status: "offline", LastSeenAt: at(time.Minute)}
	gone := &domain.Runtime{Status: "offline", LastSeenAt: at(10 * 24 * time.Hour)}
	tasks := func(st ...string) []domain.Task {
		var out []domain.Task
		for _, s := range st {
			out = append(out, domain.Task{Status: s})
		}
		return out
	}
	cases := []struct {
		name           string
		a              domain.Agent
		rt             *domain.Runtime
		tasks          []domain.Task
		avail, load    string
		running, queue int
	}{
		{"idle online", domain.Agent{}, online, nil, "online", "idle", 0, 0},
		{"working beats queued", domain.Agent{}, online, tasks("running", "queued", "completed"), "online", "working", 1, 1},
		{"queued kinds", domain.Agent{}, online, tasks("dispatched", "waiting_local_directory", "failed"), "online", "queued", 0, 2},
		{"recently lost is unstable", domain.Agent{}, lost, nil, "unstable", "idle", 0, 0},
		{"long offline folds into offline", domain.Agent{}, gone, tasks("running"), "offline", "working", 1, 0},
		{"no runtime row uses runtime_availability", domain.Agent{RuntimeAvailability: "unstable"}, nil, nil, "unstable", "idle", 0, 0},
		{"no runtime, no signal is offline", domain.Agent{RuntimeAvailability: "weird"}, nil, nil, "offline", "idle", 0, 0},
		{"archived wins over everything", domain.Agent{ArchivedAt: at(time.Hour)}, online, tasks("running"), "archived", "idle", 0, 0},
	}
	for _, c := range cases {
		p := derivePresence(&c.a, c.rt, c.tasks, now)
		if p.Availability != c.avail || p.Workload != c.load || p.Running != c.running || p.Queued != c.queue {
			t.Errorf("%s: %+v", c.name, p)
		}
	}
}

func TestAccessScope(t *testing.T) {
	ws := "w"
	cases := []struct {
		a    domain.Agent
		want string
	}{
		{domain.Agent{PermissionMode: "private"}, "Owner only"},
		{domain.Agent{}, "Owner only"},
		{domain.Agent{PermissionMode: "public_to", InvocationTargets: []domain.InvocationTarget{{TargetType: "workspace", TargetID: &ws}}}, "Workspace"},
		{domain.Agent{PermissionMode: "public_to", InvocationTargets: []domain.InvocationTarget{{TargetType: "member"}}}, "Specific people"},
		{domain.Agent{PermissionMode: "public_to"}, "Specific people"},
	}
	for i, c := range cases {
		if got := accessScope(&c.a); got != c.want {
			t.Errorf("%d: %s want %s", i, got, c.want)
		}
	}
}

func TestLastActiveDays(t *testing.T) {
	day := func(d int) domain.Time {
		return domain.Time{Time: now.UTC().Truncate(24*time.Hour).AddDate(0, 0, -d)}
	}
	b := []domain.AgentActivityBucket{
		{AgentID: "a", BucketAt: day(5), TaskCount: 2},
		{AgentID: "a", BucketAt: day(1), TaskCount: 0}, // empty bucket does not count
		{AgentID: "a", BucketAt: day(3), TaskCount: 1},
		{AgentID: "b", BucketAt: day(0), TaskCount: 4},
	}
	for id, want := range map[string]int{"a": 3, "b": 0, "c": -1} {
		if got := lastActiveDays(b, id, now); got != want {
			t.Errorf("%s: %d want %d", id, got, want)
		}
	}
}

func TestSortAgents(t *testing.T) {
	rows := []agentRow{
		{a: &domain.Agent{Name: "never"}, lastDays: -1, runs: 50},
		{a: &domain.Agent{Name: "beta"}, lastDays: 2, runs: 1},
		{a: &domain.Agent{Name: "alpha"}, lastDays: 2, runs: 1},
		{a: &domain.Agent{Name: "busy"}, lastDays: 2, runs: 9},
		{a: &domain.Agent{Name: "today"}, lastDays: 0, runs: 0},
	}
	sortAgents(rows)
	var got []string
	for _, r := range rows {
		got = append(got, r.a.Name)
	}
	want := []string{"today", "busy", "alpha", "beta", "never"}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("order %v want %v", got, want)
		}
	}
}

func TestCurrentWork(t *testing.T) {
	task := func(id, issue, st string, age time.Duration) domain.Task {
		return domain.Task{ID: id, IssueID: issue, Status: st, CreatedAt: at(age)}
	}
	cases := []struct {
		name  string
		tasks []domain.Task
		want  string // task id, "" for none
	}{
		{"none", nil, ""},
		{"only finished", []domain.Task{task("a", "i1", "completed", time.Minute), task("b", "i2", "failed", time.Second)}, ""},
		{"chat session skipped", []domain.Task{task("a", "", "running", time.Second), task("b", "i2", "queued", time.Hour)}, "b"},
		{"running beats newer queued", []domain.Task{task("q", "i1", "queued", time.Second), task("r", "i2", "running", time.Hour)}, "r"},
		{"newest running", []domain.Task{task("old", "i1", "running", time.Hour), task("new", "i2", "running", time.Minute)}, "new"},
		{"newest active without running", []domain.Task{task("d", "i1", "dispatched", time.Hour), task("w", "i2", "waiting_local_directory", time.Minute)}, "w"},
	}
	for _, c := range cases {
		got, ok := currentWork(c.tasks)
		if ok != (c.want != "") || (ok && got.ID != c.want) {
			t.Errorf("%s: %q,%v want %q", c.name, got.ID, ok, c.want)
		}
	}
}

// The detail lists active tasks ("Now") before finished ones ("Recent work"), each newest first; the
// keyboard cursor follows the same order.
func TestOrderTasks(t *testing.T) {
	task := func(id, st string, age time.Duration) domain.Task {
		return domain.Task{ID: id, IssueID: "i" + id, Status: st, CreatedAt: at(age)}
	}
	active, recent := orderTasks([]domain.Task{
		task("old-done", "completed", 3*time.Hour), task("queued", "queued", 2*time.Minute),
		task("new-fail", "failed", time.Hour), task("run", "running", 10*time.Minute), task("wait", "waiting_local_directory", time.Minute),
	})
	ids := func(ts []domain.Task) (out []string) {
		for _, t := range ts {
			out = append(out, t.ID)
		}
		return out
	}
	if got, want := ids(active), []string{"wait", "queued", "run"}; !slices.Equal(got, want) {
		t.Errorf("now %v want %v", got, want)
	}
	if got, want := ids(recent), []string{"new-fail", "old-done"}; !slices.Equal(got, want) {
		t.Errorf("recent %v want %v", got, want)
	}
}

// The status chip composes availability with workload the web way; an unbound agent needs a runtime.
func TestStatusChip(t *testing.T) {
	bound := &domain.Agent{RuntimeBound: true, RuntimeID: "rt"}
	cases := []struct {
		a          *domain.Agent
		p          presence
		text, tone string
	}{
		{&domain.Agent{}, presence{Availability: "online"}, "Needs a runtime", "warning"},
		{bound, presence{Availability: "online", Workload: "working", Running: 2}, "Working 2", "brand"},
		{bound, presence{Availability: "online", Workload: "queued", Queued: 1}, "Queued 1", "brand"},
		{bound, presence{Availability: "online", Workload: "idle"}, "Online", "success"},
		{bound, presence{Availability: "unstable", Workload: "working", Running: 1}, "Unstable", "warning"},
		{bound, presence{Availability: "offline"}, "Offline", "muted"},
	}
	for _, c := range cases {
		if text, tone := statusChip(agentRow{a: c.a, p: c.p}); text != c.text || tone != c.tone {
			t.Errorf("%+v: %q/%q want %q/%q", c.p, text, tone, c.text, c.tone)
		}
	}
}
