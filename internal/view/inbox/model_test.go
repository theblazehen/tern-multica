package inbox

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/theblazehen/tern-multica/internal/domain"
)

var now = time.Date(2026, 12, 3, 13, 0, 0, 0, time.UTC)

func item(id, issue, typ string, ago time.Duration, read bool) domain.InboxItem {
	it := domain.InboxItem{ID: id, Type: typ, Read: read, CreatedAt: domain.Time{Time: now.Add(-ago)}, Severity: "info"}
	if issue != "" {
		it.IssueID = new(issue)
		it.IssueIdentifier = new("NW-" + issue)
	}
	return it
}

func keys(rows []Row) []string {
	var out []string
	for _, r := range rows {
		out = append(out, r.Key()+":"+r.Item.ID)
	}
	return out
}

func TestRowsGroupsOneRowPerIssueNewestFirst(t *testing.T) {
	items := []domain.InboxItem{
		item("a1", "1", "new_comment", 3*time.Hour, true),
		item("b1", "2", "mentioned", 2*time.Hour, false),
		item("a2", "1", "status_changed", 1*time.Hour, false),
		item("s1", "", "autopilot_paused", 30*time.Minute, false), // issue-less: its own group
	}
	got := keys(Rows(items, Filters{}, now, ""))
	want := []string{"s1:s1", "1:a2", "2:b1"}
	if !slices.Equal(got, want) {
		t.Fatalf("rows = %v, want %v", got, want)
	}
}

func TestRowsSnoozeAndReturnOrder(t *testing.T) {
	snoozed := item("x", "3", "mentioned", 5*time.Hour, false)
	snoozed.SnoozedUntil = domain.Time{Time: now.Add(time.Hour)}
	back := item("y", "4", "mentioned", 5*time.Hour, false)
	back.SnoozedUntil = domain.Time{Time: now.Add(-10 * time.Minute)} // came back 10 minutes ago: sorts on top
	fresh := item("z", "5", "mentioned", 20*time.Minute, false)
	got := keys(Rows([]domain.InboxItem{snoozed, back, fresh}, Filters{}, now, ""))
	want := []string{"4:y", "5:z"}
	if !slices.Equal(got, want) {
		t.Fatalf("rows = %v, want %v", got, want)
	}
}

func TestFilters(t *testing.T) {
	agent := item("r1", "1", "task_failed", time.Hour, false)
	agent.ActorType, agent.ActorID = new("agent"), new("ag")
	agent.IssueStatus, agent.IssuePriority = new("in_progress"), new("high")
	agent.IssueDueDate = domain.Time{Time: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)}
	mention := item("m1", "1", "mentioned", 3*time.Hour, true) // same issue, older
	mention.ActorType, mention.ActorID = new("member"), new("u1")
	mention.IssueStatus, mention.IssuePriority = new("in_progress"), new("high")
	other := item("o1", "2", "status_changed", 2*time.Hour, true)
	other.ActorType = new("system")
	other.IssueStatus, other.IssuePriority = new("done"), new("low")
	other.IssueProjectID = new("p1")
	sys := item("s1", "", "autopilot_paused", 4*time.Hour, false)
	items := []domain.InboxItem{agent, mention, other, sys}

	cases := []struct {
		name string
		f    Filters
		want []string
	}{
		{"none", Filters{}, []string{"1:r1", "2:o1", "s1:s1"}},
		// The type filter matches ANY notification of the issue and the row renders as the matching one.
		{"type mention picks the older mention", Filters{}.Set(DimType, []string{"mention"}, false), []string{"1:m1"}},
		{"type is not run", Filters{}.Set(DimType, []string{"run"}, true), []string{"2:o1", "1:m1", "s1:s1"}},
		{"actor system", Filters{}.Set(DimActor, []string{"system"}, false), []string{"2:o1"}},
		// Issue dimensions never match an issue-less notification, negated included.
		{"status is not done", Filters{}.Set(DimStatus, []string{"done"}, true), []string{"1:r1"}},
		{"project none", Filters{}.Set(DimProject, []string{"none"}, false), []string{"1:r1"}},
		{"due overdue", Filters{}.Set(DimDue, []string{"overdue"}, false), []string{"1:r1"}},
		{"unread only", Filters{UnreadOnly: true}, []string{"1:r1", "s1:s1"}},
		{"received today", Filters{Received: "today"}, []string{"1:r1", "2:o1", "s1:s1"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := keys(Rows(items, tc.f, now, "")); !slices.Equal(got, tc.want) {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
	// The opened row survives the unread filter.
	if got := keys(Rows(items, Filters{UnreadOnly: true}, now, "2")); !slices.Contains(got, "2:o1") {
		t.Fatalf("pinned row dropped: %v", got)
	}
}

func TestFacetsLeaveOwnDimensionOut(t *testing.T) {
	a := item("a", "1", "mentioned", time.Hour, false)
	b := item("b", "2", "task_failed", time.Hour, false)
	f := Filters{}.Set(DimType, []string{"mention"}, false)
	got := Facets([]domain.InboxItem{a, b}, f, DimType, now)
	if got["mention"] != 1 || got["run"] != 1 {
		t.Fatalf("facets = %v", got)
	}
}

func TestSnoozeOptions(t *testing.T) {
	day := time.Date(2026, 12, 3, 14, 30, 0, 0, time.UTC)
	o := SnoozeOptions(day)
	if o[0].Until != day.Add(time.Hour) || o[2].Until != day.AddDate(0, 0, 1) || o[4].Until != day.AddDate(0, 0, 7) {
		t.Fatalf("daytime presets = %+v", o)
	}
	night := time.Date(2026, 12, 3, 23, 10, 0, 0, time.UTC)
	o = SnoozeOptions(night)
	if o[1].Until != night.Add(3*time.Hour) {
		t.Fatalf("hours keep the clock: %v", o[1].Until)
	}
	if want := time.Date(2026, 12, 6, 9, 0, 0, 0, time.UTC); o[3].Until != want {
		t.Fatalf("night day preset = %v, want %v", o[3].Until, want)
	}
}

type fakeNames struct{}

func (fakeNames) Actor(typ, id string) string { return typ + ":" + id }
func (fakeNames) Status(key string) string    { return "S(" + key + ")" }

func TestDetailLabel(t *testing.T) {
	mk := func(typ string, details map[string]any, body string) domain.InboxItem {
		it := domain.InboxItem{Type: typ}
		if details != nil {
			it.Details, _ = json.Marshal(details)
		}
		if body != "" {
			it.Body = &body
		}
		return it
	}
	cases := []struct {
		it   domain.InboxItem
		want string
	}{
		{mk("status_changed", map[string]any{"to": "in_review"}, ""), "Set status to S(in_review)"},
		{mk("status_changed", nil, ""), "Status changed"},
		{mk("priority_changed", map[string]any{"to": "urgent"}, ""), "Set priority to Urgent"},
		{mk("assignee_changed", map[string]any{"new_assignee_id": "a1", "new_assignee_type": "agent"}, ""), "Assigned to agent:a1"},
		{mk("issue_assigned", map[string]any{"new_assignee_id": "u1"}, ""), "Assigned to member:u1"},
		{mk("unassigned", nil, ""), "Removed assignee"},
		{mk("due_date_changed", map[string]any{"to": "2026-12-09"}, ""), "Set due date to Dec 9"},
		{mk("due_date_changed", nil, ""), "Removed due date"},
		{mk("new_comment", nil, "Looks good,\n ship it"), "Looks good, ship it"},
		{mk("reaction_added", map[string]any{"emoji": "🎉"}, ""), "Reacted 🎉 to your comment"},
		{mk("quick_create_done", map[string]any{"identifier": "NW-9"}, ""), "Created with agent: NW-9"},
		{mk("quick_create_failed", map[string]any{"error": "no runtime"}, ""), "Failed: no runtime"},
		{mk("quick_create_unconfirmed", nil, "maybe created"), "maybe created"},
		{mk("children_done", map[string]any{"stage": 2}, ""), "Stage 2's sub-issues finished"},
		{mk("autopilot_quota_exceeded", nil, ""), "Run blocked because the limit was reached"},
		{mk("task_failed", nil, ""), "Run failed"},
		{mk("brand_new_kind", nil, ""), "Brand new kind"},
	}
	for _, tc := range cases {
		if got := DetailLabel(&tc.it, fakeNames{}); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.it.Type, got, tc.want)
		}
	}
}

func TestEveryKnownKindHasALabel(t *testing.T) {
	for typ, k := range kinds {
		if k.Label == "" {
			t.Errorf("%s has no label", typ)
		}
	}
	if len(kinds) != 32 {
		t.Errorf("kinds = %d, want the 32 InboxItemType values of packages/core/types/inbox.ts", len(kinds))
	}
}
