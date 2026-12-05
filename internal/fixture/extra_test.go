package fixture

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/theblazehen/tern-multica/internal/api"
	"github.com/theblazehen/tern-multica/internal/domain"
)

func TestCronEvaluator(t *testing.T) {
	from := time.Date(2026, 12, 3, 13, 24, 0, 0, time.UTC) // Thursday
	cases := []struct {
		expr, tz string
		want     []string
	}{
		{"0 6 * * *", "UTC", []string{"2026-12-04T06:00:00Z", "2026-12-05T06:00:00Z"}},
		{"*/15 13 * * *", "UTC", []string{"2026-12-03T13:30:00Z", "2026-12-03T13:45:00Z", "2026-12-04T13:00:00Z"}},
		{"0 9 * * MON", "Europe/Amsterdam", []string{"2026-12-07T08:00:00Z"}},
		{"TZ=America/New_York 0 9 * * 1-5", "UTC", []string{"2026-12-03T14:00:00Z", "2026-12-04T14:00:00Z", "2026-12-07T14:00:00Z"}},
		{"0 0 1 * 0", "UTC", []string{"2026-12-06T00:00:00Z"}}, // dom OR dow when both restricted
		{"@hourly", "UTC", []string{"2026-12-03T14:00:00Z"}},
	}
	for _, tc := range cases {
		spec, err := parseCron(tc.expr, tc.tz)
		if err != nil {
			t.Fatalf("%s: %v", tc.expr, err)
		}
		got := spec.next(from, len(tc.want))
		for i, w := range tc.want {
			if i >= len(got) || got[i].Format(time.RFC3339) != w {
				t.Errorf("%s: got %v want %v", tc.expr, got, tc.want)
				break
			}
		}
	}
	for _, bad := range []string{"61 * * * *", "* * *", "0 0 32 * *", "a b c d e"} {
		if _, err := parseCron(bad, "UTC"); !errors.Is(err, errInvalidCron) {
			t.Errorf("%q accepted: %v", bad, err)
		}
	}
	if _, err := parseCron("0 0 * * *", "Mars/Olympus"); !errors.Is(err, errInvalidTZ) {
		t.Errorf("bad tz: %v", err)
	}
}

func TestReplayAutopilotCRUDAndCron(t *testing.T) {
	_, c := replayClient(t, miniFixture(t))
	ctx := context.Background()
	runs, err := c.CronPreview(ctx, "0 6 * * *", "UTC")
	if err != nil || len(runs) != 3 || runs[0].Format(time.RFC3339) != "2026-12-04T06:00:00Z" {
		t.Fatalf("preview %v %v", runs, err)
	}
	var ae *api.Error
	if _, err := c.CronPreview(ctx, "nope", "UTC"); !errors.As(err, &ae) || ae.Code != "invalid_cron" {
		t.Fatalf("invalid cron: %v", err)
	}
	if _, err := c.CronPreview(ctx, "0 6 * * *", "Nowhere/Land"); !errors.As(err, &ae) || ae.Code != "invalid_timezone" {
		t.Fatalf("invalid tz: %v", err)
	}
	a, err := c.CreateAutopilot(ctx, api.CreateAutopilotRequest{Title: "digest", AssigneeID: "a1", ExecutionMode: "run_only"})
	if err != nil || a.Status != "active" {
		t.Fatal(a, err)
	}
	tr, err := c.CreateAutopilotTrigger(ctx, a.ID, api.CreateTriggerRequest{Kind: "schedule", CronExpression: new("TZ=UTC 30 7 * * *")})
	if err != nil || tr.NextRunAt.Format(time.RFC3339) != "2026-12-04T07:30:00Z" {
		t.Fatalf("schedule trigger %+v %v", tr, err)
	}
	wh, err := c.CreateAutopilotTrigger(ctx, a.ID, api.CreateTriggerRequest{Kind: "webhook", EventFilters: json.RawMessage(`[{"event":"push"}]`)})
	if err != nil || wh.WebhookToken == nil || string(wh.EventFilters) != `[{"event":"push"}]` {
		t.Fatalf("webhook trigger %+v %v", wh, err)
	}
	rot, _ := c.RotateWebhookToken(ctx, a.ID, wh.ID)
	if *rot.WebhookToken == *wh.WebhookToken {
		t.Fatal("token not rotated")
	}
	if _, err := c.UpdateAutopilotTrigger(ctx, a.ID, tr.ID, api.TriggerUpdate{Enabled: new(false)}); err != nil {
		t.Fatal(err)
	}
	d, _ := c.Autopilot(ctx, a.ID)
	if len(d.Triggers) != 2 || d.Triggers[0].Enabled || len(d.Autopilot.TriggerKinds) != 1 || d.Autopilot.TriggerKinds[0] != "webhook" {
		t.Fatalf("detail %+v", d)
	}
	r1, _ := c.TriggerAutopilot(ctx, a.ID, "click-1")
	r2, _ := c.TriggerAutopilot(ctx, a.ID, "click-1")
	if r1.ID == "" || r1.ID != r2.ID {
		t.Fatalf("idempotency key ignored: %s %s", r1.ID, r2.ID)
	}
	if l, _ := c.AutopilotRuns(ctx, a.ID, 20, 0); l.Total != 1 {
		t.Fatalf("runs %d", l.Total)
	}
	if _, err := c.UpdateAutopilot(ctx, a.ID, api.AutopilotUpdate{Title: new("weekly digest")}); err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteAutopilotTrigger(ctx, a.ID, tr.ID); err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteAutopilot(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	if as, _ := c.Autopilots(ctx, ""); len(as) != 1 {
		t.Fatalf("delete: %d left", len(as))
	}
}

func TestReplayProjectsDuplicatesPrefs(t *testing.T) {
	rp, c := replayClient(t, miniFixture(t))
	ctx := context.Background()
	p, err := c.CreateProject(ctx, api.CreateProjectRequest{Title: "Launch"})
	if err != nil || p.Status != "planned" {
		t.Fatal(p, err)
	}
	if _, err := c.SetStatus(ctx, "NW-1", "done"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.UpdateIssue(ctx, "NW-1", api.IssueUpdate{ProjectID: api.Set(p.ID)}); err != nil {
		t.Fatal(err)
	}
	c.UpdateIssue(ctx, "NW-2", api.IssueUpdate{ProjectID: api.Set(p.ID)})
	got, _ := c.Project(ctx, p.ID)
	if got.IssueCount != 2 || got.Progress.Completed != 1 || got.Progress.Percent != 50 {
		t.Fatalf("progress %+v", got.Progress)
	}
	prog, _ := c.ProjectProgress(ctx, p.ID)
	if len(prog.ByAssignee) != 1 || prog.ByAssignee[0].Scope != 2 {
		t.Fatalf("by assignee %+v", prog.ByAssignee)
	}
	if _, err := c.ArchiveProject(ctx, p.ID); err != nil {
		t.Fatal(err)
	}
	if l, _ := c.Projects(ctx, api.ProjectListParams{}); len(l.Projects) != 0 {
		t.Fatal("archived project listed")
	}
	if all, _ := c.AllProjects(ctx); len(all) != 1 || all[0].ArchivedAt.IsZero() {
		t.Fatal("include_archived")
	}
	c.RestoreProject(ctx, p.ID)
	if l, _ := c.SearchProjects(ctx, "laun", 10, false); len(l) != 1 {
		t.Fatal("search")
	}

	_, err = c.CreateIssue(ctx, api.CreateIssueRequest{Title: "Issue 3"})
	dup, ok := api.DuplicateIssue(err)
	if !ok || dup.Identifier != "NW-3" {
		t.Fatalf("duplicate guard: %v", err)
	}
	if _, err := c.CreateIssue(ctx, api.CreateIssueRequest{Title: "Issue 3", AllowDup: true}); err != nil {
		t.Fatal(err)
	}
	if n, err := c.BatchDeleteIssues(ctx, []string{"NW-4", "NW-5"}); n != 2 || err != nil {
		t.Fatal(n, err)
	}

	pref, _ := c.IssueViewPreference(ctx, "sidebar", "")
	if pref.UpdatedAt != "" {
		t.Fatal("prefs stored by default")
	}
	c.PutIssueViewPreference(ctx, "sidebar", "", json.RawMessage(`{"hidden":[],"order":["builtin:my_work"]}`))
	pref, _ = c.IssueViewPreference(ctx, "sidebar", "")
	var sp domain.SidebarPrefs
	json.Unmarshal(pref.Prefs, &sp)
	if pref.UpdatedAt == "" || len(sp.Order) != 1 {
		t.Fatalf("prefs %+v", pref)
	}
	// Move rule: before = issue displayed above → position before+1.
	before := "NW-7"
	is, err := c.MoveIssue(ctx, "NW-20", api.MoveRequest{BeforeID: &before})
	if err != nil || is.Position != 8 {
		t.Fatalf("move after only-before: %v %v", is.Position, err)
	}
	h, err := c.WorkflowHandoff(ctx, "NW-6", "in_review")
	if err != nil || h.Handoff || h.ToStatus != "in_review" {
		t.Fatalf("handoff %+v %v", h, err)
	}
	prs, err := c.LinkPullRequest(ctx, "NW-6", "https://github.com/o/r/pull/12")
	if err != nil || len(prs.PullRequests) != 1 || prs.PullRequests[0].Number != 12 {
		t.Fatalf("link %+v %v", prs, err)
	}
	if prs, _ = c.SetPRAutoComplete(ctx, "NW-6", false); !prs.AutoComplete.IssueDisabled {
		t.Fatal("auto-complete")
	}
	drain(rp)
}

func TestReplayChatStreamingTurn(t *testing.T) {
	dir := miniFixture(t)
	// An in-flight turn: pending-task points at a running task with a 3-step transcript.
	w := func(key string, v any) {
		b, _ := json.Marshal(v)
		writeFile(dir, key, b)
	}
	w("api/chat/sessions/cs1/pending-task.json", map[string]any{"task_id": "t-live", "status": "running", "supports_queue": true, "can_supplement": true})
	w("api/tasks/t-live/messages.json", []any{
		map[string]any{"task_id": "t-live", "seq": 1, "type": "thinking", "content": "hm"},
		map[string]any{"task_id": "t-live", "seq": 2, "type": "tool_use", "tool": "bash"},
		map[string]any{"task_id": "t-live", "seq": 3, "type": "text", "content": "All done."},
	})
	os.Remove(filepath.Join(dir, "api/agent-task-snapshot.json"))
	rp, c := replayClient(t, dir)
	ctx := context.Background()
	p, _ := c.PendingChatTask(ctx, "cs1")
	if p.TaskID != "t-live" || !p.CanSupplement {
		t.Fatalf("pending %+v", p)
	}
	ms, _ := c.TaskMessages(ctx, "t-live", 0)
	if len(ms) != 1 {
		t.Fatalf("first read reveals 1, got %d", len(ms))
	}
	res, _ := c.SendChatMessage(ctx, "cs1", "also check X", true)
	if !res.Steered {
		t.Fatal("steer while running")
	}
	res, _ = c.SendChatMessage(ctx, "cs1", "and later Y", false)
	if !res.Queued {
		t.Fatal("queue while running")
	}
	deadline := time.Now().Add(15 * time.Second)
	sawDone := false
	for time.Now().Before(deadline) && !sawDone {
		select {
		case ev := <-rp.Events():
			sawDone = ev.Type == "chat:done"
		case <-time.After(100 * time.Millisecond):
		}
	}
	if !sawDone {
		t.Fatal("turn never finished")
	}
	time.Sleep(50 * time.Millisecond)
	msgs, _ := c.ChatMessages(ctx, "cs1")
	last := msgs[len(msgs)-1]
	if last.Role != "assistant" {
		t.Fatalf("no reply: %+v", msgs)
	}
	if p, _ = c.PendingChatTask(ctx, "cs1"); p.TaskID != "" {
		t.Fatalf("turn still pending: %+v", p)
	}
	if ms, _ = c.TaskMessages(ctx, "t-live", 1); len(ms) != 2 {
		t.Fatalf("since filter: %d", len(ms))
	}
}

func TestReplayQuickAction(t *testing.T) {
	dir := miniFixture(t)
	b, _ := json.Marshal(map[string]any{"quick_actions": []any{
		map[string]any{"id": "qa1", "name": "Review", "assignee_type": "agent", "assignee_id": "a1", "target_name": "Atlas", "prompt": "Review it.", "status": "active"},
		map[string]any{"id": "qa2", "name": "Old", "prompt": "x", "status": "archived"},
	}})
	writeFile(dir, "api/quick-actions.json", b)
	_, c := replayClient(t, dir)
	ctx := context.Background()
	qas, err := c.QuickActions(ctx)
	if err != nil || len(qas) != 2 {
		t.Fatal(qas, err)
	}
	cm, err := c.RunQuickAction(ctx, "NW-1", "qa1")
	if err != nil || cm.Content != "[@Atlas](mention://agent/a1)\n\nReview it." || cm.QuickActionID == nil {
		t.Fatalf("%+v %v", cm, err)
	}
	if _, err := c.RunQuickAction(ctx, "NW-1", "qa2"); !errors.Is(err, api.ErrBadRequest) {
		t.Fatalf("archived ran: %v", err)
	}
	if qas, _ = c.QuickActions(ctx); qas[0].UseCount != 1 {
		t.Fatal("use count")
	}
}

func TestReplayDetailBlockingPanelsAndActivity(t *testing.T) {
	_, c := replayClient(t, miniFixture(t))
	ctx := context.Background()
	if _, err := c.UpdateIssue(ctx, "NW-2", api.IssueUpdate{BlockedBy: []string{id1}}); err != nil {
		t.Fatal(err)
	}
	is, _ := c.GetIssue(ctx, "NW-1")
	if is.Blocking == nil || len(*is.Blocking) != 1 || (*is.Blocking)[0].Identifier != "NW-2" {
		t.Fatalf("detail blocking: %+v", is.Blocking)
	}
	// Detail panels that were never recorded answer like an issue with no data, not 404.
	if runs, err := c.TaskRuns(ctx, "NW-9", ""); err != nil || len(runs) != 0 {
		t.Fatalf("task-runs: %v %v", runs, err)
	}
	if u, err := c.IssueUsage(ctx, "NW-9"); err != nil || u.TaskCount != 0 {
		t.Fatalf("usage: %v", err)
	}
	if _, err := c.TaskRuns(ctx, "NW-999", ""); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("missing issue must 404: %v", err)
	}
	c.Assign(ctx, "NW-1", "agent", "a1", true)
	tl, _ := c.Timeline(ctx, "NW-1")
	var d map[string]string
	for _, e := range tl {
		if e.Action != nil && *e.Action == "assignee_changed" {
			json.Unmarshal(e.Details, &d)
		}
	}
	if d["to_type"] != "agent" || d["to_id"] != "a1" || d["from_id"] != "" {
		t.Fatalf("assignee activity details: %v", d)
	}
}
