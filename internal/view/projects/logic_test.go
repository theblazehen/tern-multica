package projects

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/theblazehen/tern-multica/internal/app"
	"github.com/theblazehen/tern-multica/internal/domain"
)

func day(s string) domain.Time {
	t, err := domain.ParseTime(s)
	if err != nil {
		panic(err)
	}
	return t
}

func proj(title, status string, mods ...func(*domain.Project)) domain.Project {
	p := domain.Project{ID: title, Title: title, Status: status, Priority: domain.PriorityNone, CreatedAt: day("2026-11-01T00:00:00Z")}
	for _, m := range mods {
		m(&p)
	}
	return p
}

func archived(p *domain.Project) { p.ArchivedAt = day("2026-12-01T00:00:00Z") }
func prio(pr domain.Priority) func(*domain.Project) {
	return func(p *domain.Project) { p.Priority = pr }
}
func due(s string) func(*domain.Project) { return func(p *domain.Project) { p.DueDate = day(s) } }
func lead(typ, id string) func(*domain.Project) {
	return func(p *domain.Project) { p.LeadType, p.LeadID = &typ, &id }
}
func progress(done, scope int) func(*domain.Project) {
	return func(p *domain.Project) {
		p.Progress = domain.ProjectProgress{Unit: "issues", Scope: scope, Completed: done}
	}
}

func titles(xs []*domain.Project) string {
	out := make([]string, len(xs))
	for i, p := range xs {
		out[i] = p.Title
	}
	return strings.Join(out, ",")
}

func fixture() []domain.Project {
	return []domain.Project{
		proj("Alpha", domain.ProjectInProgress, prio(domain.PriorityHigh), due("2026-12-20"), lead("member", "u1"), progress(1, 4)),
		proj("beta", domain.ProjectPlanned, prio(domain.PriorityUrgent), progress(3, 4)),
		proj("Gamma", domain.ProjectCompleted, due("2026-12-10"), progress(0, 0)),
		proj("Delta", domain.ProjectCancelled, lead("agent", "a1")),
		proj("Old", domain.ProjectInProgress, archived),
	}
}

func TestScopes(t *testing.T) {
	ps := fixture()
	cases := map[Scope]string{
		ScopeAll:      "Alpha,beta,Delta,Gamma",
		ScopeActive:   "Alpha,beta",
		ScopeClosed:   "Delta,Gamma",
		ScopeArchived: "Old",
	}
	for s, want := range cases {
		if got := titles(Visible(ps, s, "", Filters{}, "name", false)); got != want {
			t.Errorf("%s: %q, want %q", s, got, want)
		}
	}
	c := ScopeCounts(ps)
	if c[ScopeAll] != 4 || c[ScopeActive] != 2 || c[ScopeClosed] != 2 || c[ScopeArchived] != 1 {
		t.Errorf("counts %v", c)
	}
}

func TestSearchFiltersSort(t *testing.T) {
	ps := fixture()
	if got := titles(Visible(ps, ScopeAll, "ET", Filters{}, "name", false)); got != "beta" {
		t.Errorf("search: %q", got)
	}
	f := Filters{Statuses: []string{domain.ProjectInProgress, domain.ProjectPlanned}}
	if got := titles(Visible(ps, ScopeAll, "", f, "name", false)); got != "Alpha,beta" {
		t.Errorf("status filter: %q", got)
	}
	f = Filters{Leads: []string{"agent:a1"}}
	if got := titles(Visible(ps, ScopeAll, "", f, "name", false)); got != "Delta" {
		t.Errorf("lead filter: %q", got)
	}
	sorts := []struct {
		field string
		desc  bool
		want  string
	}{
		{"priority", true, "beta,Alpha,Delta,Gamma"},
		{"status", false, "beta,Alpha,Gamma,Delta"},
		{"progress", true, "beta,Alpha,Delta,Gamma"}, // no scope = -1, ties by title
		{"due_date", false, "Gamma,Alpha,beta,Delta"},
		{"due_date", true, "Alpha,Gamma,beta,Delta"}, // nulls last both ways
		{"name", true, "Gamma,Delta,beta,Alpha"},
	}
	for _, s := range sorts {
		if got := titles(Visible(ps, ScopeAll, "", Filters{}, s.field, s.desc)); got != s.want {
			t.Errorf("sort %s desc=%v: %q, want %q", s.field, s.desc, got, s.want)
		}
	}
}

func TestProgressFallback(t *testing.T) {
	p := domain.Project{IssueCount: 10, DoneCount: 12}
	pr := Progress(&p)
	if pr.Scope != 10 || pr.Completed != 10 || pr.Percent != 100 {
		t.Errorf("fallback %+v", pr)
	}
}

func TestActivityText(t *testing.T) {
	name := func(k string) string { return strings.ToUpper(k) }
	e := domain.ProjectActivityEntry{Action: "status_changed", Details: json.RawMessage(`{"from":"todo","to":"done"}`)}
	if got := ActivityText(&e, name); got != "moved TODO → DONE" {
		t.Errorf("%q", got)
	}
	e = domain.ProjectActivityEntry{Action: "label_added"}
	if got := ActivityText(&e, name); got != "label added" {
		t.Errorf("%q", got)
	}
}

func TestForecastNote(t *testing.T) {
	two := []domain.ProjectProgressPoint{{Date: "2026-11-01"}, {Date: "2026-11-08"}}
	cases := []struct {
		d    domain.ProjectProgressDetail
		due  string
		want string
	}{
		{domain.ProjectProgressDetail{History: two[:1]}, "", ""},
		{domain.ProjectProgressDetail{History: two}, "", "No forecast yet"},
		{domain.ProjectProgressDetail{History: two, Forecast: &domain.ProjectForecast{CompletionDate: "2027-01-10", WeeklyVelocity: 2}}, "", "Forecast to finish Jan 10, 2027 at 2.0 issues/week."},
		{domain.ProjectProgressDetail{History: two, Forecast: &domain.ProjectForecast{CompletionDate: "2027-01-10", WeeklyVelocity: 2}}, "2027-01-15", "5 days ahead"},
		{domain.ProjectProgressDetail{History: two, Forecast: &domain.ProjectForecast{CompletionDate: "2027-01-10", WeeklyVelocity: 2}}, "2027-01-09", "1 day after"},
	}
	for _, c := range cases {
		var d domain.Time
		if c.due != "" {
			d = day(c.due)
		}
		got := ForecastNote(c.d, d)
		if (c.want == "" && got != "") || !strings.Contains(got, c.want) {
			t.Errorf("ForecastNote due=%s = %q, want %q", c.due, got, c.want)
		}
	}
}

func TestResourceText(t *testing.T) {
	r := domain.ProjectResource{ResourceType: "github_repo", ResourceRef: json.RawMessage(`{"url":"https://github.com/o/r","ref":"main"}`)}
	if txt, href := ResourceText(&r); txt != "o/r @ main" || href != "https://github.com/o/r" {
		t.Errorf("%q %q", txt, href)
	}
	r = domain.ProjectResource{ResourceType: "local_directory", ResourceRef: json.RawMessage(`{"local_path":"/src/x","label":"x"}`)}
	if txt, _ := ResourceText(&r); txt != "x · /src/x" {
		t.Errorf("%q", txt)
	}
}

func TestIssueAt(t *testing.T) {
	a, b := &domain.Issue{Identifier: "NW-1"}, &domain.Issue{Identifier: "NW-2"}
	cases := []struct {
		xs   []*domain.Issue
		cur  string
		want string
	}{
		{nil, "NW-1", ""},
		{[]*domain.Issue{a, b}, "", "NW-1"},
		{[]*domain.Issue{a, b}, "NW-2", "NW-2"},
		{[]*domain.Issue{a, b}, "NW-9", "NW-1"}, // moved out of the project: back to the first
	}
	for _, c := range cases {
		got := ""
		if is := issueAt(c.xs, c.cur); is != nil {
			got = is.Identifier
		}
		if got != c.want {
			t.Errorf("issueAt(%d issues, %q) = %q, want %q", len(c.xs), c.cur, got, c.want)
		}
	}
}

type stubPanel struct {
	app.IssuePanel
	ident string
}

func (p stubPanel) Ident() string { return p.ident }

func TestSelectedOnlyInIssuesTab(t *testing.T) {
	v := New()
	v.issueCur = "NW-2"
	if got := v.Selected(nil); got != "" {
		t.Errorf("project list: %q, want none", got)
	}
	v.detail, v.tab = "P", tabOverview
	if got := v.Selected(nil); got != "" {
		t.Errorf("overview tab: %q, want none", got)
	}
	v.tab, v.panel, v.panelOpen = tabIssues, stubPanel{ident: "NW-7"}, true
	if got := v.Selected(nil); got != "NW-7" {
		t.Errorf("panel open: %q, want the panel's NW-7", got)
	}
}
