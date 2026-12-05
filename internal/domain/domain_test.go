package domain

import (
	"encoding/json"
	"testing"
)

func TestIssueDecodeToleratesUnknownAndNulls(t *testing.T) {
	raw := `{"id":"i1","number":7,"identifier":"NW-7","title":"t","description":null,"status":"qa","status_category":"in_progress",
	"priority":"high","assignee_type":"agent","assignee_id":"a1","creator_type":"member","creator_id":"u1","parent_issue_id":null,
	"blocked_by":[{"id":"b1","identifier":"NW-1","title":"x","status":"todo","via":"manual","closed":false}],"blocked_count":1,
	"due_date":"2026-12-24","start_date":null,"created_at":"2026-12-02T20:48:45Z","last_activity_at":"2026-12-03T07:27:01.597823Z",
	"properties":{"p1":["a","b"],"p2":3},"labels":[{"id":"l1","name":"agent"}],"brand_new_field":{"x":1}}`
	var is Issue
	if err := json.Unmarshal([]byte(raw), &is); err != nil {
		t.Fatal(err)
	}
	if typ, id := is.Assignee(); typ != "agent" || id != "a1" {
		t.Error(typ, id)
	}
	if is.Desc() != "" || is.Parent() != "" || !is.StartDate.IsZero() {
		t.Error("nulls")
	}
	if is.DueDate.Format("2006-01-02") != "2026-12-24" || !is.DueDate.DateOnly() {
		t.Error("due", is.DueDate)
	}
	if is.LastActivityAt.Nanosecond() != 597823000 {
		t.Error("fractional seconds", is.LastActivityAt)
	}
	if !is.IsBlocked() || is.Category() != CategoryInProgress || is.LabelIDs()[0] != "l1" {
		t.Error("helpers")
	}
	b, _ := json.Marshal(is)
	var back map[string]any
	json.Unmarshal(b, &back)
	if back["due_date"] != "2026-12-24" || back["start_date"] != nil {
		t.Errorf("dates re-encode: %v %v", back["due_date"], back["start_date"])
	}
}

func TestPropertyFilterValueJSON(t *testing.T) {
	var vs []PropertyFilterValue
	if err := json.Unmarshal([]byte(`["opt-1",{"op":"gt","value":"3"},{"op":"before","value":"2026-12-01"},"__none__"]`), &vs); err != nil {
		t.Fatal(err)
	}
	if vs[0].Op != "" || vs[0].Eq != "opt-1" || vs[1].Op != "gt" || vs[1].Eq != "3" || vs[3].Eq != NoPropertyValue {
		t.Fatalf("%+v", vs)
	}
	b, _ := json.Marshal(vs)
	if string(b) != `["opt-1",{"op":"gt","value":"3"},{"op":"before","value":"2026-12-01"},"__none__"]` {
		t.Fatalf("round trip %s", b)
	}
}

func TestViewDefinitionDefaults(t *testing.T) {
	v := IssueView{ID: "v", Query: json.RawMessage(`{"statusFilters":["todo"],"negatedFilters":["status"],"unknownKey":1}`),
		Display: json.RawMessage(`{"sortBy":"position","grouping":"assignee"}`)}
	q, d, err := v.Definition()
	if err != nil {
		t.Fatal(err)
	}
	if !q.Negated(DimStatus) || q.StatusFilters[0] != "todo" {
		t.Errorf("query %+v", q)
	}
	if d.SortBy != "updated_at" || d.SortDirection != "desc" || d.ViewMode != "board" || !*d.ShowSubIssues {
		t.Errorf("display defaults/position coercion: %+v", d)
	}
	_, d, _ = (&IssueView{Display: json.RawMessage(`{"sortBy":"due_date"}`)}).Definition()
	if d.SortDirection != "asc" || d.Grouping != "status" {
		t.Errorf("default direction: %+v", d)
	}
}

func TestInboxTypeGroup(t *testing.T) {
	for typ, want := range map[string]string{"mentioned": "mention", "new_comment": "comment", "issue_assigned": "assign",
		"review_requested": "review", "status_changed": "change", "task_failed": "run", "quota_warning": "system"} {
		if got := InboxTypeGroup(typ); got != want {
			t.Errorf("%s → %s want %s", typ, got, want)
		}
	}
}
