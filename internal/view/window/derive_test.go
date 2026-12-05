package window

import (
	"encoding/json"
	"testing"

	"github.com/theblazehen/tern-multica/internal/domain"
	"github.com/theblazehen/tern-multica/internal/store/query"
)

func ts(s string) domain.Time {
	t, err := domain.ParseTime(s)
	if err != nil {
		panic(err)
	}
	return t
}

func act(action, at string, details map[string]string) domain.TimelineEntry {
	raw, _ := json.Marshal(details)
	return domain.TimelineEntry{Type: "activity", Action: &action, CreatedAt: ts(at), Details: raw}
}

func TestTimeInStatus(t *testing.T) {
	is := &domain.Issue{Status: "in_review", CreatedAt: ts("2026-12-01T09:00:00Z"), UpdatedAt: ts("2026-12-03T12:00:00Z")}
	comment := domain.TimelineEntry{Type: "comment", CreatedAt: ts("2026-12-03T11:00:00Z")}
	cases := []struct {
		name   string
		tl     []domain.TimelineEntry
		loaded bool
		since  string
		from   string
		exact  bool
	}{
		{"not loaded: updated_at, approximate", nil, false, "2026-12-03T12:00:00Z", "", false},
		{"latest change into current status", []domain.TimelineEntry{
			act("status_changed", "2026-12-02T10:00:00Z", map[string]string{"from": "todo", "to": "in_progress"}),
			act("status_changed", "2026-12-03T08:30:00Z", map[string]string{"from": "in_progress", "to": "in_review"}),
			comment,
		}, true, "2026-12-03T08:30:00Z", "in_progress", true},
		{"no status change at all: since creation", []domain.TimelineEntry{act("created", "2026-12-01T09:00:00Z", nil), comment}, true, "2026-12-01T09:00:00Z", "", true},
		{"stale timeline (last change to another status)", []domain.TimelineEntry{
			act("status_changed", "2026-12-02T10:00:00Z", map[string]string{"from": "todo", "to": "in_progress"}),
		}, true, "2026-12-03T12:00:00Z", "", false},
		{"other activities ignored", []domain.TimelineEntry{
			act("status_changed", "2026-12-02T10:00:00Z", map[string]string{"from": "todo", "to": "in_review"}),
			act("assignee_changed", "2026-12-03T10:00:00Z", nil),
		}, true, "2026-12-02T10:00:00Z", "todo", true},
	}
	for _, c := range cases {
		got := TimeInStatus(is, c.tl, c.loaded)
		if !got.Since.Equal(ts(c.since).Time) || got.From != c.from || got.Exact != c.exact {
			t.Errorf("%s: got %v from %q exact %v", c.name, got.Since, got.From, got.Exact)
		}
	}
}

func TestChecklist(t *testing.T) {
	desc := "Intro\n\n- [x] read brief\n- [ ] write code\n  * [X] nested done\n1. [ ] numbered\n```\n- [ ] in code\n```\n-[ ] not a task\n- [] not a task"
	items := Checklist(desc)
	want := []ChecklistItem{{"read brief", true}, {"write code", false}, {"nested done", true}, {"numbered", false}}
	if len(items) != len(want) {
		t.Fatalf("items = %+v", items)
	}
	for i := range want {
		if items[i] != want[i] {
			t.Errorf("item %d = %+v, want %+v", i, items[i], want[i])
		}
	}
	if d, n := Progress(items); d != 2 || n != 4 {
		t.Errorf("progress %d/%d", d, n)
	}
}

func TestSummary(t *testing.T) {
	cases := []struct{ desc, want string }{
		{"# Title\n\nFirst **para** with a [link](http://x) and `code`.\nSecond line.\n\nNext para.", "First para with a link and code. Second line."},
		{"- [ ] task\n\n> quoted gist", "quoted gist"},
		{"---\n| a | b |\n\nreal text", "real text"},
		{"Wires the flow behind `onboarding_v2`, see _why_ in snake_case_name.", "Wires the flow behind onboarding_v2, see why in snake_case_name."},
		{"__bold__ and ***both*** and `a*b`", "bold and both and a*b"},
		{"", ""},
	}
	for _, c := range cases {
		if got := Summary(c.desc, 200); got != c.want {
			t.Errorf("Summary(%q) = %q, want %q", c.desc, got, c.want)
		}
	}
	if got := Summary("one two three four five six", 12); got != "one two…" {
		t.Errorf("cut = %q", got)
	}
}

func TestResolveIdent(t *testing.T) {
	cases := []struct {
		in, prefix, want string
		err              bool
	}{
		{"42", "NW", "NW-42", false},
		{" #42 ", "NW", "NW-42", false},
		{"nw-42", "NW", "NW-42", false},
		{"NW42", "NW", "NW-42", false},
		{"XY-7", "NW", "XY-7", false},
		{"42", "", "", true},
		{"NW-0", "NW", "", true},
		{"hello", "NW", "", true},
		{"", "NW", "", true},
	}
	for _, c := range cases {
		got, err := ResolveIdent(c.in, c.prefix)
		if (err != nil) != c.err || got != c.want {
			t.Errorf("ResolveIdent(%q,%q) = %q,%v", c.in, c.prefix, got, err)
		}
	}
}

func issue(n int, status, typ, who string, updated string) domain.Issue {
	is := domain.Issue{ID: "id" + status + who + updated, Identifier: "NW-" + itoa(n), Number: n, Status: status, UpdatedAt: ts(updated)}
	if typ != "" {
		is.AssigneeType, is.AssigneeID = &typ, &who
	}
	return is
}

func itoa(n int) string {
	if n < 10 {
		return string(rune('0' + n))
	}
	return itoa(n/10) + string(rune('0'+n%10))
}

func TestOverviewAndCycle(t *testing.T) {
	me := "u1"
	owner := me
	q := query.NewContext(query.Catalog{Me: me, Agents: []domain.Agent{{ID: "a1", OwnerID: &owner}, {ID: "a2"}}})
	all := []domain.Issue{
		issue(1, "todo", "member", me, "2026-12-01T00:00:00Z"),
		issue(2, "in_progress", "agent", "a1", "2026-12-01T00:00:00Z"),
		issue(3, "done", "member", me, "2026-12-03T00:00:00Z"),
		issue(4, "in_review", "agent", "a2", "2026-12-02T00:00:00Z"),
		issue(5, "backlog", "member", me, "2026-12-03T00:00:00Z"),
		issue(6, "in_progress", "", "", "2026-12-03T00:00:00Z"),
		issue(7, "todo", "member", me, "2026-12-02T00:00:00Z"),
	}
	l := Overview(all, q)
	got := ""
	for _, is := range l.Mine {
		got += is.Identifier + " "
	}
	if got != "NW-2 NW-7 NW-1 NW-5 " { // started first, todo by recency, backlog last; done excluded
		t.Errorf("mine = %q", got)
	}
	got = ""
	for _, is := range l.InProgress {
		got += is.Identifier + " "
	}
	if got != "NW-6 NW-4 " {
		t.Errorf("in progress = %q", got)
	}
	set, name := CycleSet(all, q)
	if name != "your open issues" || len(set) != 4 {
		t.Errorf("cycle = %d %q", len(set), name)
	}
	steps := []struct {
		cur   string
		delta int
		want  string
	}{{"NW-2", 1, "NW-7"}, {"NW-5", 1, "NW-2"}, {"NW-2", -1, "NW-5"}, {"NW-42", 1, "NW-2"}, {"NW-42", -1, "NW-5"}}
	for _, s := range steps {
		if got := Step(set, s.cur, s.delta); got != s.want {
			t.Errorf("Step(%s,%d) = %s, want %s", s.cur, s.delta, got, s.want)
		}
	}
	// a viewer with nothing assigned cycles through the workspace's started work
	q2 := query.NewContext(query.Catalog{Me: "nobody"})
	if set, name := CycleSet(all, q2); name != "issues in progress" || len(set) != 3 {
		t.Errorf("fallback cycle = %d %q", len(set), name)
	}
	if Step(nil, "NW-1", 1) != "" {
		t.Error("empty set steps nowhere")
	}
}

func TestLatestCommentsAndChildProgress(t *testing.T) {
	cs := []domain.Comment{{ID: "a", Content: "first"}, {ID: "b", Content: "second"}, {ID: "c", Content: " ", CreatedAt: ts("2026-12-03T00:00:00Z")}, {ID: "d", Content: "gone", DeletedAt: ts("2026-12-03T00:00:00Z")}}
	got := LatestComments(cs, 2)
	if len(got) != 2 || got[0].ID != "b" || got[1].ID != "a" {
		t.Errorf("latest = %+v", got)
	}
	q := query.NewContext(query.Catalog{})
	kids := []domain.Issue{{Status: "done"}, {Status: "cancelled"}, {Status: "todo"}}
	if d, n := ChildProgress(kids, q); d != 1 || n != 3 {
		t.Errorf("child progress %d/%d", d, n)
	}
}
