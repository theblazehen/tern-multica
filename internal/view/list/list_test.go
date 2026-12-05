package list

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/theblazehen/tern-multica/internal/domain"
	"github.com/theblazehen/tern-multica/internal/store/query"
)

func iss(id, status string) *domain.Issue {
	return &domain.Issue{ID: id, Identifier: "NW-" + id, Title: "t" + id, Status: status}
}

func TestFlattenHeadersCollapseMore(t *testing.T) {
	groups := []grp{
		{Key: "status:todo", Issues: []*domain.Issue{iss("1", "todo"), iss("2", "todo")}, Total: 5},
		{Key: "status:done", Issues: []*domain.Issue{iss("3", "done")}, Total: 1},
	}
	rows := flatten(groups, map[string]bool{"status:done": true}, true)
	var ids []string
	for _, r := range rows {
		ids = append(ids, r.id)
	}
	want := []string{"g:status:todo", "1", "2", "more:status:todo", "g:status:done"}
	if !slices.Equal(ids, want) {
		t.Fatalf("rows = %v, want %v", ids, want)
	}
	flat := flatten(groups[:1], nil, false)
	if len(flat) != 3 || flat[0].kind != rowIssue {
		t.Fatalf("no headers without grouping: %+v", flat)
	}
}

func TestCursorAndRanges(t *testing.T) {
	rows := flatten([]grp{{Key: "a", Issues: []*domain.Issue{iss("1", "x"), iss("2", "x"), iss("3", "x")}, Total: 3}}, nil, true)
	if got := rangeIDs(rows, "3", "1"); !slices.Equal(got, []string{"1", "2", "3"}) {
		t.Fatalf("range = %v", got)
	}
	if got := rangeIDs(rows, "g:a", "2"); !slices.Equal(got, []string{"1", "2"}) {
		t.Fatalf("range skips headers: %v", got)
	}
	if i := cursorIndex(rows, "gone", 9); i != len(rows)-1 {
		t.Fatalf("missing cursor clamps to the last index, got %d", i)
	}
	if got := issueIDs(rows); len(got) != 3 {
		t.Fatalf("issueIDs = %v", got)
	}
}

func TestManualNeighbours(t *testing.T) {
	is := []*domain.Issue{iss("a", "todo"), iss("b", "todo"), iss("c", "todo")}
	cases := []struct {
		id         string
		delta      int
		prev, next string
		ok         bool
	}{
		{"b", -1, "", "a", true}, // to the top: nothing before, a after
		{"b", 1, "c", "", true},  // to the bottom
		{"a", 1, "b", "c", true},
		{"a", -1, "", "", false},
		{"c", 1, "", "", false},
	}
	str := func(p *string) string {
		if p == nil {
			return ""
		}
		return *p
	}
	for _, tc := range cases {
		p, n, ok := manualNeighbours(is, tc.id, tc.delta)
		if ok != tc.ok || str(p) != tc.prev || str(n) != tc.next {
			t.Errorf("%s %+d: prev=%q next=%q ok=%v", tc.id, tc.delta, str(p), str(n), ok)
		}
	}
}

func TestCSVEscapeAndBuild(t *testing.T) {
	cases := map[string]string{"plain": "plain", "a,b": `"a,b"`, `say "hi"`: `"say ""hi"""`, "=SUM(A1)": "'=SUM(A1)", "-1": "'-1", "line\nbreak": "\"line\nbreak\""}
	for in, want := range cases {
		if got := csvEscape(in); got != want {
			t.Errorf("csvEscape(%q) = %q, want %q", in, got, want)
		}
	}
	qc := query.NewContext(query.Catalog{})
	out := buildCSV([]string{"title", "status"}, []*domain.Issue{iss("7", "todo")}, cellCtx{qc: qc, now: time.Now()})
	if !strings.HasPrefix(out, "\uFEFFIdentifier,Title,Status\r\nNW-7,t7,Todo") {
		t.Fatalf("csv = %q", out)
	}
}

func agentOwned(id, status string) *domain.Issue {
	is := iss(id, status)
	typ, aid := domain.ActorAgent, "ag"
	is.AssigneeType, is.AssigneeID = &typ, &aid
	return is
}

func TestRunConfirmMode(t *testing.T) {
	qc := query.NewContext(query.Catalog{})
	cases := []struct {
		name     string
		issues   []*domain.Issue
		status   string
		assignTo string
		want     string
	}{
		{"assign agent outside backlog", []*domain.Issue{iss("1", "todo")}, "", domain.ActorAgent, "assign"},
		{"assign agent on backlog", []*domain.Issue{iss("1", "backlog")}, "", domain.ActorSquad, ""},
		{"assign member", []*domain.Issue{iss("1", "todo")}, "", domain.ActorMember, ""},
		{"promote agent issue", []*domain.Issue{agentOwned("1", "backlog")}, "todo", "", "promote"},
		{"promote to done", []*domain.Issue{agentOwned("1", "backlog")}, "done", "", ""},
		{"move started agent issue", []*domain.Issue{agentOwned("1", "in_progress")}, "in_review", "", ""},
		{"member issue out of backlog", []*domain.Issue{iss("1", "backlog")}, "todo", "", ""},
	}
	for _, tc := range cases {
		if got := runConfirmMode(tc.issues, tc.status, tc.assignTo, qc); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestSharedStatuses(t *testing.T) {
	order := []string{"backlog", "todo", "in_progress", "in_review", "done", "cancelled"}
	wfs := []domain.Workflow{
		{ID: "def", IsDefault: true, Steps: []domain.WorkflowStep{{StatusKey: "todo"}, {StatusKey: "in_progress"}, {StatusKey: "done"}}},
		{ID: "p", ProjectIDs: []string{"p1"}, Steps: []domain.WorkflowStep{{StatusKey: "todo"}, {StatusKey: "in_review"}, {StatusKey: "done"}}},
	}
	a, b := iss("1", "todo"), iss("2", "todo")
	pid := "p1"
	b.ProjectID = &pid
	if got := sharedStatuses([]*domain.Issue{a, b}, wfs, order); !slices.Equal(got, []string{"todo", "done"}) {
		t.Fatalf("shared = %v", got)
	}
	if got := sharedStatuses([]*domain.Issue{a}, nil, order); !slices.Equal(got, order) {
		t.Fatalf("no workflows → catalog, got %v", got)
	}
}

func TestOutcomeText(t *testing.T) {
	res := domain.BatchUpdateResult{Updated: 2, Results: []domain.BatchResult{
		{IssueID: "1", Outcome: "updated"}, {IssueID: "2", Outcome: "updated"}, {IssueID: "3", Outcome: "skipped", Code: "status_not_in_workflow"},
	}}
	text, tone := outcomeText("Status → Done", res, map[string]string{"3": "NW-3"})
	if text != "Status → Done: 2 updated, 1 skipped (NW-3: status_not_in_workflow)" || tone != "warning" {
		t.Fatalf("%q %q", text, tone)
	}
}

func TestParseDate(t *testing.T) {
	now := time.Date(2026, 12, 3, 15, 0, 0, 0, time.UTC)
	cases := map[string]string{"today": "2026-12-03", "tomorrow": "2026-12-04", "+3d": "2026-12-06", "+2w": "2026-12-17", "2027-01-05": "2027-01-05"}
	for in, want := range cases {
		if got, err := parseDate(in, now); err != nil || got != want {
			t.Errorf("parseDate(%q) = %q %v", in, got, err)
		}
	}
	if _, err := parseDate("soon", now); err == nil {
		t.Error("parseDate accepts garbage")
	}
}

func TestDisplayRoundTrip(t *testing.T) {
	d := Display{Grouping: "assignee", SortBy: "priority", SortDir: "asc", SubIssues: false, Columns: []string{"title", "labels"}}
	back := displayFrom(d.viewDisplay())
	if back.Grouping != "assignee" || back.SortBy != "priority" || back.SubIssues || !slices.Equal(back.Columns, []string{"title", "labels"}) {
		t.Fatalf("round trip: %+v", back)
	}
	// companion-only grouping is not written into the web's board grouping
	if vd := (Display{Grouping: "priority", SortBy: "updated_at", SortDir: "desc"}).viewDisplay(); vd.Grouping != "" {
		t.Fatalf("priority grouping leaked into saved display: %+v", vd)
	}
	// manual order is dropped when not grouped by status
	if ld := (Display{Grouping: "project", SortBy: "position"}).listDisplay(); ld.SortBy != "updated_at" {
		t.Fatalf("listDisplay manual outside status: %+v", ld)
	}
}
