// Package projects is the projects page at web-UI parity: the list (scopes all/active/closed/archived,
// title search, status/priority/lead filters, sortable table) and a project's detail (overview with
// progress and forecast, the project's issues, activity, members, resources read-only), with create,
// rename, status/priority/lead edits and archive/restore through the store.
package projects

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/theblazehen/tern-multica/internal/domain"
)

// Scope is the lifecycle split of the list (V/projects/components/projects-page.tsx:182-195).
type Scope string

const (
	ScopeAll      Scope = "all"
	ScopeActive   Scope = "active"
	ScopeClosed   Scope = "closed"
	ScopeArchived Scope = "archived"
)

// Scopes in menu order.
var Scopes = []Scope{ScopeAll, ScopeActive, ScopeClosed, ScopeArchived}

// Label is the scope's menu word.
func (s Scope) Label() string {
	return map[Scope]string{ScopeAll: "All", ScopeActive: "Active", ScopeClosed: "Closed", ScopeArchived: "Archived"}[s]
}

// Statuses in the web's order (STATUS_ORDER).
var Statuses = []string{domain.ProjectPlanned, domain.ProjectInProgress, domain.ProjectPaused, domain.ProjectCompleted, domain.ProjectCancelled}

// StatusLabel is a project status as a word.
func StatusLabel(s string) string {
	switch s {
	case domain.ProjectPlanned:
		return "Planned"
	case domain.ProjectInProgress:
		return "In progress"
	case domain.ProjectPaused:
		return "Paused"
	case domain.ProjectCompleted:
		return "Completed"
	case domain.ProjectCancelled:
		return "Cancelled"
	}
	return s
}

func statusRank(s string) int {
	if i := slices.Index(Statuses, s); i >= 0 {
		return i
	}
	return len(Statuses)
}

func closed(status string) bool {
	return status == domain.ProjectCompleted || status == domain.ProjectCancelled
}

// Archived reports an archived project.
func Archived(p *domain.Project) bool { return !p.ArchivedAt.IsZero() }

// InScope mirrors the web: archived projects live only in the archived scope; active/closed split the rest
// by status.
func InScope(p *domain.Project, s Scope) bool {
	if Archived(p) {
		return s == ScopeArchived
	}
	switch s {
	case ScopeArchived:
		return false
	case ScopeActive:
		return !closed(p.Status)
	case ScopeClosed:
		return closed(p.Status)
	}
	return true
}

// ScopeCounts counts projects per scope (all = every non-archived project).
func ScopeCounts(ps []domain.Project) map[Scope]int {
	out := map[Scope]int{}
	for i := range ps {
		p := &ps[i]
		if Archived(p) {
			out[ScopeArchived]++
			continue
		}
		out[ScopeAll]++
		if closed(p.Status) {
			out[ScopeClosed]++
		} else {
			out[ScopeActive]++
		}
	}
	return out
}

// LeadKey is the composite "type:id" lead ref the lead filter holds ("" when no lead).
func LeadKey(p *domain.Project) string {
	if p.LeadType == nil || p.LeadID == nil || *p.LeadType == "" || *p.LeadID == "" {
		return ""
	}
	return *p.LeadType + ":" + *p.LeadID
}

// Filters are the multi-select filter dimensions (empty = inactive).
type Filters struct {
	Statuses, Priorities, Leads []string
}

// Count is the number of active filter values.
func (f Filters) Count() int { return len(f.Statuses) + len(f.Priorities) + len(f.Leads) }

// Sort fields (PROJECT_SORT_DEFAULT_DIRECTION).
var SortFields = []string{"name", "priority", "status", "progress", "start_date", "due_date", "last_activity", "created"}

// DefaultDesc is the sort field's default direction.
func DefaultDesc(field string) bool {
	switch field {
	case "priority", "progress", "last_activity", "created":
		return true
	}
	return false
}

// SortLabel names a sort field.
func SortLabel(field string) string {
	return map[string]string{"name": "Name", "priority": "Priority", "status": "Status", "progress": "Progress",
		"start_date": "Start date", "due_date": "Due date", "last_activity": "Last activity", "created": "Created"}[field]
}

// Progress is the project's progress, with the web's fallback for servers without `progress`
// (V/projects/components/project-issue-metrics.ts).
func Progress(p *domain.Project) domain.ProjectProgress {
	if p.Progress.Unit != "" || p.Progress.Scope > 0 {
		return p.Progress
	}
	scope := p.IssueCount
	done := min(p.DoneCount, scope)
	pct := 0
	if scope > 0 {
		pct = done * 100 / scope
	}
	return domain.ProjectProgress{Unit: "issues", Scope: scope, Completed: done, Unstarted: scope - done, Percent: pct}
}

func progressOf(p *domain.Project) float64 {
	pr := Progress(p)
	if pr.Scope == 0 {
		return -1
	}
	return float64(pr.Completed) / float64(pr.Scope)
}

// LastActivity is last_activity_at, else updated_at.
func LastActivity(p *domain.Project) time.Time {
	if !p.LastActivityAt.IsZero() {
		return p.LastActivityAt.Time
	}
	return p.UpdatedAt.Time
}

var priorityOrder = map[domain.Priority]int{domain.PriorityUrgent: 4, domain.PriorityHigh: 3, domain.PriorityMedium: 2, domain.PriorityLow: 1}

// Visible applies scope, title search, filters and the sort, as the web page does
// (projects-page.tsx:411-457): ties break on title; dates sort nulls last in either direction.
func Visible(ps []domain.Project, scope Scope, query string, f Filters, field string, desc bool) []*domain.Project {
	q := strings.ToLower(strings.TrimSpace(query))
	var out []*domain.Project
	for i := range ps {
		p := &ps[i]
		if !InScope(p, scope) || (q != "" && !strings.Contains(strings.ToLower(p.Title), q)) {
			continue
		}
		if len(f.Statuses) > 0 && !slices.Contains(f.Statuses, p.Status) {
			continue
		}
		if len(f.Priorities) > 0 && !slices.Contains(f.Priorities, string(p.Priority)) {
			continue
		}
		if len(f.Leads) > 0 && !slices.Contains(f.Leads, LeadKey(p)) {
			continue
		}
		out = append(out, p)
	}
	dir := 1
	if desc {
		dir = -1
	}
	cmpF := func(a, b float64) int {
		switch {
		case a < b:
			return -1
		case a > b:
			return 1
		}
		return 0
	}
	slices.SortStableFunc(out, func(a, b *domain.Project) int {
		byTitle := strings.Compare(strings.ToLower(a.Title), strings.ToLower(b.Title))
		var r int
		switch field {
		case "name":
			return byTitle * dir
		case "priority":
			r = (priorityOrder[a.Priority] - priorityOrder[b.Priority]) * dir
		case "status":
			r = (statusRank(a.Status) - statusRank(b.Status)) * dir
		case "progress":
			r = cmpF(progressOf(a), progressOf(b)) * dir
		case "start_date", "due_date":
			ta, tb := a.StartDate, b.StartDate
			if field == "due_date" {
				ta, tb = a.DueDate, b.DueDate
			}
			switch {
			case ta.IsZero() && tb.IsZero():
			case ta.IsZero():
				return 1
			case tb.IsZero():
				return -1
			default:
				r = ta.Compare(tb.Time) * dir
			}
		case "last_activity":
			r = LastActivity(a).Compare(LastActivity(b)) * dir
		default: // created
			return a.CreatedAt.Compare(b.CreatedAt.Time) * dir
		}
		if r != 0 {
			return r
		}
		return byTitle
	})
	return out
}

// ActivityText renders a project activity entry's verb phrase ("moved to In review", "created").
func ActivityText(e *domain.ProjectActivityEntry, statusName func(string) string) string {
	var d struct {
		From any `json:"from"`
		To   any `json:"to"`
	}
	_ = json.Unmarshal(e.Details, &d)
	str := func(v any) string {
		if s, ok := v.(string); ok {
			return s
		}
		return ""
	}
	switch e.Action {
	case "created":
		return "created"
	case "status_changed":
		if to := str(d.To); to != "" {
			if from := str(d.From); from != "" {
				return fmt.Sprintf("moved %s → %s", statusName(from), statusName(to))
			}
			return "moved to " + statusName(to)
		}
		return "changed status"
	case "priority_changed":
		if to := str(d.To); to != "" {
			return "set priority " + to
		}
	case "title_changed":
		return "renamed"
	case "assignee_changed":
		return "reassigned"
	case "due_date_changed":
		return "changed the due date"
	case "project_changed":
		return "moved projects"
	}
	return strings.ReplaceAll(e.Action, "_", " ")
}

// ForecastNote is the web's forecast line (project-progress-section.tsx:241-270): no forecast with fewer
// than two history points says nothing; otherwise the forecast date against the due date.
func ForecastNote(d domain.ProjectProgressDetail, due domain.Time) string {
	if d.Forecast == nil {
		if len(d.History) < 2 {
			return ""
		}
		return "No forecast yet: not enough completed work to project a finish date."
	}
	fc, err := domain.ParseTime(d.Forecast.CompletionDate)
	if err != nil || fc.IsZero() {
		return ""
	}
	date := fc.Format("Jan 2, 2006")
	vel := fmt.Sprintf(" at %.1f issues/week", d.Forecast.WeeklyVelocity)
	if due.IsZero() {
		return "Forecast to finish " + date + vel + "."
	}
	slack := int(due.Truncate(24*time.Hour).Sub(fc.Truncate(24*time.Hour)).Hours() / 24)
	switch {
	case slack > 0:
		return fmt.Sprintf("Forecast to finish %s%s, %d day%s ahead of the due date.", date, vel, slack, plural(slack))
	case slack < 0:
		return fmt.Sprintf("Forecast to finish %s%s, %d day%s after the due date.", date, vel, -slack, plural(-slack))
	}
	return "Forecast to finish " + date + vel + ", on the due date."
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

// ResourceText is a resource's display line and link: github_repo → url (+ref), local_directory →
// path (on which daemon); other kinds show their raw ref.
func ResourceText(r *domain.ProjectResource) (text, href string) {
	var ref struct {
		URL       string `json:"url"`
		Ref       string `json:"ref"`
		LocalPath string `json:"local_path"`
		Label     string `json:"label"`
	}
	_ = json.Unmarshal(r.ResourceRef, &ref)
	label := ""
	if r.Label != nil {
		label = *r.Label
	}
	switch r.ResourceType {
	case "github_repo":
		t := strings.TrimPrefix(strings.TrimPrefix(ref.URL, "https://"), "github.com/")
		if ref.Ref != "" {
			t += " @ " + ref.Ref
		}
		if label != "" {
			t = label + " · " + t
		}
		return t, ref.URL
	case "local_directory":
		t := ref.LocalPath
		if l := firstNonEmpty(label, ref.Label); l != "" {
			t = l + " · " + t
		}
		return t, ""
	}
	return firstNonEmpty(label, string(r.ResourceRef)), ""
}

func firstNonEmpty(xs ...string) string {
	for _, x := range xs {
		if x != "" {
			return x
		}
	}
	return ""
}
