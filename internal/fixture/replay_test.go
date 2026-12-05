package fixture

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/theblazehen/tern-multica/internal/api"
	"github.com/theblazehen/tern-multica/internal/domain"
)

// miniFixture writes a small fixture the way Recorder lays it out.
func miniFixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	w := func(key string, v any) {
		b, _ := json.Marshal(v)
		if err := writeFile(dir, key, b); err != nil {
			t.Fatal(err)
		}
	}
	issue := func(n int, status string, labels []any) map[string]any {
		return map[string]any{"id": fmt.Sprintf("00000000-0000-0000-0000-%012d", n), "number": n, "identifier": fmt.Sprintf("NW-%d", n),
			"title": fmt.Sprintf("Issue %d", n), "status": status, "status_category": status, "priority": "none", "assignee_type": nil, "assignee_id": nil,
			"creator_type": "member", "creator_id": "u-me", "blocked_by": []any{}, "blocked_count": 0, "position": float64(n),
			"created_at": fmt.Sprintf("2026-11-%02dT10:00:00Z", n%28+1), "updated_at": fmt.Sprintf("2026-11-%02dT10:00:00Z", n%28+1),
			"revision": 1, "metadata": map[string]any{}, "properties": map[string]any{}, "labels": labels}
	}
	var page1, page2 []any
	for n := 1; n <= 150; n++ {
		is := issue(n, "todo", []any{})
		if n <= 100 {
			page1 = append(page1, is)
		} else {
			page2 = append(page2, is)
		}
	}
	w("api/issues@limit=100.json", map[string]any{"issues": page1, "total": 150})
	w("api/issues@limit=100&offset=100.json", map[string]any{"issues": page2, "total": 150})
	w("api/me.json", map[string]any{"id": "u-me", "name": "Maya"})
	w("api/workspaces/ws-1.json", map[string]any{"id": "ws-1", "issue_prefix": "NW"})
	w("api/workspaces/ws-1/members.json", []any{map[string]any{"user_id": "u-me", "name": "Maya"}})
	w("api/issue-statuses.json", map[string]any{"statuses": []any{
		map[string]any{"key": "todo", "category": "unstarted", "is_system": true},
		map[string]any{"key": "in_review", "category": "started", "is_system": true},
		map[string]any{"key": "done", "category": "done", "is_system": true},
	}})
	w("api/labels@resource_type=issue.json", map[string]any{"labels": []any{map[string]any{"id": "l-bug", "name": "bug", "color": "#f00"}}, "total": 1})
	w("api/issues/00000000-0000-0000-0000-000000000001/comments.json", []any{})
	w("api/issues/00000000-0000-0000-0000-000000000001/timeline.json", []any{})
	w("api/inbox.json", []any{
		map[string]any{"id": "n1", "issue_id": "00000000-0000-0000-0000-000000000001", "type": "new_comment", "title": "c", "read": false, "archived": false, "created_at": "2026-12-01T00:00:00Z", "synthetic": true},
		map[string]any{"id": "n2", "issue_id": "00000000-0000-0000-0000-000000000001", "type": "status_changed", "title": "s", "read": false, "archived": false, "created_at": "2026-12-02T00:00:00Z", "synthetic": true},
		map[string]any{"id": "n3", "issue_id": nil, "type": "system", "title": "x", "read": false, "archived": false, "created_at": "2026-12-02T00:00:00Z", "synthetic": true},
	})
	w("api/pins@include=view.json", []any{})
	w("api/issue-views@scope_type=all.json", []any{})
	w("api/autopilots.json", map[string]any{"autopilots": []any{map[string]any{"id": "ap1", "title": "nightly", "status": "active", "subscribers": []any{}}}, "total": 1})
	w("api/autopilots/ap1/runs.json", map[string]any{"runs": []any{}, "total": 0})
	w("api/chat/sessions@status=all.json", []any{map[string]any{"id": "cs1", "agent_id": "a1", "title": "hello", "status": "active"}})
	w("api/chat/sessions/cs1/messages.json", []any{})
	env, _ := json.Marshal(errorEnvelope{Status: 403, Body: json.RawMessage(`{"error":"human only"}`)})
	writeFile(dir, "api/runtimes.error.json", env)
	meta, _ := json.Marshal(Meta{Name: "mini", WorkspaceID: "ws-1", Synthetic: true, Banner: "Demo data", Now: time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)})
	os.WriteFile(filepath.Join(dir, "meta.json"), meta, 0o644)
	return dir
}

func replayClient(t *testing.T, dir string) (*Replay, *api.Client) {
	t.Helper()
	rp, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	c, err := api.New(api.Config{ServerURL: "http://fixture.invalid", Token: "x", WorkspaceID: "ws-1"}, api.WithTransport(rp), api.WithRetries(0, 0))
	if err != nil {
		t.Fatal(err)
	}
	return rp, c
}

func drain(rp *Replay) []string {
	var out []string
	for {
		select {
		case ev := <-rp.Events():
			out = append(out, ev.Type)
		default:
			return out
		}
	}
}

const id1 = "00000000-0000-0000-0000-000000000001"

func TestReplayIssueMutations(t *testing.T) {
	rp, c := replayClient(t, miniFixture(t))
	ctx := context.Background()
	all, err := c.ListAllIssues(ctx, api.ListIssuesParams{}, nil)
	if err != nil || len(all) != 150 {
		t.Fatalf("paged list: %d %v", len(all), err)
	}
	if !rp.Meta().Synthetic || rp.Meta().Banner != "Demo data" {
		t.Error("meta banner")
	}

	is, err := c.SetStatus(ctx, "NW-1", "in_review")
	if err != nil || is.Status != "in_review" || is.Revision != 2 {
		t.Fatalf("status: %+v %v", is, err)
	}
	l, _ := c.ListIssues(ctx, api.ListIssuesParams{Statuses: []string{"in_review"}})
	if l.Total != 1 || l.Issues[0].ID != id1 {
		t.Fatalf("list reflects status: %+v", l)
	}
	if _, err := c.Assign(ctx, id1, "agent", "a1", true); err != nil {
		t.Fatal(err)
	}
	got, _ := c.GetIssue(ctx, id1)
	if typ, a := got.Assignee(); typ != "agent" || a != "a1" {
		t.Fatalf("assign: %s %s", typ, a)
	}
	if _, err := c.Assign(ctx, id1, "", "", false); err != nil {
		t.Fatal(err)
	}
	got, _ = c.GetIssue(ctx, id1)
	if typ, _ := got.Assignee(); typ != "" {
		t.Fatal("unassign")
	}
	labels, err := c.AttachLabel(ctx, id1, "l-bug")
	if err != nil || len(labels.Labels) != 1 {
		t.Fatalf("attach: %+v %v", labels, err)
	}
	l, _ = c.ListIssues(ctx, api.ListIssuesParams{LabelIDs: []string{"l-bug"}})
	if l.Total != 1 {
		t.Fatal("label filter after attach")
	}
	if _, err := c.SetIssueProperty(ctx, id1, "p-num", 4); err != nil {
		t.Fatal(err)
	}
	cm, err := c.CreateComment(ctx, id1, api.CreateCommentRequest{Content: "looks good"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.ResolveComment(ctx, cm.ID); err != nil {
		t.Fatal(err)
	}
	cs, _ := c.ListComments(ctx, id1, api.CommentListOptions{})
	if len(cs) != 1 || !cs[0].Resolved() {
		t.Fatalf("comments: %+v", cs)
	}
	tl, _ := c.Timeline(ctx, id1)
	if len(tl) < 3 { // status_changed, assignee_changed x2, comment
		t.Fatalf("timeline entries: %d", len(tl))
	}
	created, err := c.CreateIssue(ctx, api.CreateIssueRequest{Title: "new one", LabelIDs: []string{"l-bug"}})
	if err != nil || created.Identifier != "NW-151" || created.Status != "todo" {
		t.Fatalf("create: %+v %v", created, err)
	}
	if _, err := c.UpdateIssue(ctx, id1, api.IssueUpdate{Priority: new("bogus")}); !errors.Is(err, api.ErrBadRequest) {
		t.Fatalf("invalid priority accepted: %v", err)
	}
	stale := int64(1)
	if _, err := c.UpdateIssue(ctx, id1, api.IssueUpdate{Title: new("x"), ExpectedRevision: &stale}); !errors.Is(err, api.ErrConflict) {
		t.Fatalf("stale revision accepted: %v", err)
	}
	res, err := c.BatchUpdate(ctx, api.BatchUpdateRequest{IssueIDs: []string{id1, "NW-2", "missing"}, Updates: api.IssueUpdate{Status: new("done")}})
	if err != nil || res.Updated != 2 || res.Results[2].Outcome != "skipped" {
		t.Fatalf("batch: %+v %v", res, err)
	}
	evs := drain(rp)
	want := map[string]bool{"issue:updated": false, "issue_labels:changed": false, "issue_properties:changed": false, "comment:created": false, "comment:resolved": false, "issue:created": false, "activity:created": false}
	for _, e := range evs {
		if _, ok := want[e]; ok {
			want[e] = true
		}
	}
	for k, seen := range want {
		if !seen {
			t.Errorf("no %s event (got %v)", k, evs)
		}
	}
	if _, err := c.Runtimes(ctx); !errors.Is(err, api.ErrForbidden) {
		t.Errorf("recorded 403 must replay: %v", err)
	}
}

func TestReplayMoveAndTable(t *testing.T) {
	_, c := replayClient(t, miniFixture(t))
	ctx := context.Background()
	before, after := "NW-5", "NW-6"
	is, err := c.MoveIssue(ctx, "NW-20", api.MoveRequest{Status: new("in_review"), BeforeID: &before, AfterID: &after})
	if err != nil || is.Status != "in_review" || is.Position != 5.5 {
		t.Fatalf("move: %+v %v", is, err)
	}
	key := "status:in_review"
	rows, err := c.TableRows(ctx, domain.TableRowsRequest{Query: domain.TableQuery{Sort: domain.TableSort{Field: "position"}}, Group: domain.TableGroupSpec{Kind: "status"}, GroupKey: &key})
	if err != nil || len(rows.Rows) != 1 || rows.Total != 0 || rows.Rows[0].Issue.Identifier != "NW-20" { // grouped rows carry no total, as the server
		t.Fatalf("table rows: %+v %v", rows, err)
	}
	g, err := c.TableGroups(ctx, domain.TableGroupsRequest{Group: domain.TableGroupSpec{Kind: "status"}})
	if err != nil || len(g.Groups) != 2 || g.Groups[0].Count != 149 {
		t.Fatalf("groups: %+v %v", g, err)
	}
}

func TestReplayInboxPinsViewsChatAutopilot(t *testing.T) {
	rp, c := replayClient(t, miniFixture(t))
	ctx := context.Background()
	if n, _ := c.InboxUnreadCount(ctx); n != 3 {
		t.Fatalf("unread %d", n)
	}
	if err := c.MarkInboxRead(ctx, "n1"); err != nil { // marks the issue group (n1+n2)
		t.Fatal(err)
	}
	if n, _ := c.InboxUnreadCount(ctx); n != 1 {
		t.Fatalf("group read: unread %d", n)
	}
	if err := c.SnoozeInbox(ctx, "n3", rp.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	items, _ := c.Inbox(ctx)
	if len(items) != 2 {
		t.Fatalf("snoozed hidden: %d", len(items))
	}
	sn, _ := c.InboxSnoozed(ctx)
	if len(sn) != 1 || sn[0].ItemID != "n3" {
		t.Fatalf("snoozed list %+v", sn)
	}
	if err := c.SnoozeInbox(ctx, "n1", rp.Now().Add(time.Hour)); err != nil { // snoozes the issue group (n1+n2)
		t.Fatal(err)
	}
	if items, _ = c.Inbox(ctx); len(items) != 0 {
		t.Fatalf("group snooze: %d left", len(items))
	}
	if sn, _ = c.InboxSnoozed(ctx); len(sn) != 2 {
		t.Fatalf("snoozed list, one row per issue: %+v", sn)
	}
	if err := c.UnsnoozeInbox(ctx, "n1"); err != nil {
		t.Fatal(err)
	}
	if items, _ = c.Inbox(ctx); len(items) != 2 {
		t.Fatalf("group unsnooze: %d", len(items))
	}
	if err := c.ArchiveInbox(ctx, "n2"); err != nil {
		t.Fatal(err)
	}
	if items, _ = c.Inbox(ctx); len(items) != 0 {
		t.Fatalf("archive group: %d left", len(items))
	}

	if _, err := c.Pin(ctx, "issue", id1); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Pin(ctx, "issue", id1); !errors.Is(err, api.ErrConflict) {
		t.Fatalf("double pin: %v", err)
	}
	if ps, _ := c.Pins(ctx); len(ps) != 1 {
		t.Fatal("pins")
	}
	if err := c.Unpin(ctx, "issue", id1); err != nil {
		t.Fatal(err)
	}

	v, err := c.CreateIssueView(ctx, api.CreateViewRequest{Name: "In review", ScopeType: "workspace", Visibility: "private",
		Query: domain.ViewQuery{StatusFilters: []string{"in_review"}}})
	if err != nil {
		t.Fatal(err)
	}
	c.SetStatus(ctx, "NW-3", "in_review")
	vi, err := c.IssueViewIssues(ctx, v.ID, "UTC", "", 50, "")
	if err != nil || len(vi.Issues) != 1 || vi.Issues[0].Identifier != "NW-3" {
		t.Fatalf("view issues: %+v %v", vi, err)
	}
	if _, err := c.UpdateIssueView(ctx, v.ID, api.UpdateViewRequest{Name: new("Renamed"), ExpectedRevision: 1}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.UpdateIssueView(ctx, v.ID, api.UpdateViewRequest{Name: new("Again"), ExpectedRevision: 1}); !errors.Is(err, api.ErrConflict) {
		t.Fatalf("stale view revision: %v", err)
	}

	ses, err := c.CreateChatSession(ctx, "a1", "new chat", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.SendChatMessage(ctx, ses.ID, "hi", false); err != nil {
		t.Fatal(err)
	}
	ms, _ := c.ChatMessages(ctx, ses.ID)
	if len(ms) != 2 || ms[0].Role != "user" || ms[1].Role != "assistant" {
		t.Fatalf("chat: %+v", ms)
	}
	untitled, err := c.CreateChatSession(ctx, "a1", "", nil) // the app leaves the title to the server
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.SendChatMessage(ctx, untitled.ID, "Draft the  release\nnotes", false); err != nil {
		t.Fatal(err)
	}
	ss, _ := c.ChatSessions(ctx, true)
	for _, s := range ss {
		if s.ID == untitled.ID && s.Title != "Draft the release notes" {
			t.Fatalf("untitled chat after the first message: %q", s.Title)
		}
	}

	if _, err := c.SetAutopilotStatus(ctx, "ap1", "paused"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.TriggerAutopilot(ctx, "ap1", "k1"); !errors.Is(err, api.ErrBadRequest) {
		t.Fatalf("paused autopilot triggered: %v", err)
	}
	c.SetAutopilotStatus(ctx, "ap1", "active")
	if _, err := c.TriggerAutopilot(ctx, "ap1", "k1"); err != nil {
		t.Fatal(err)
	}
	runs, _ := c.AutopilotRuns(ctx, "ap1", 20, 0)
	if runs.Total != 1 {
		t.Fatalf("runs %+v", runs)
	}
	evs := drain(rp)
	for _, want := range []string{"inbox:read", "inbox:snoozed", "inbox:archived", "pin:created", "pin:deleted", "issue_view:changed", "chat:session_created", "chat:done", "autopilot:updated", "autopilot:run_start"} {
		found := false
		for _, e := range evs {
			found = found || e == want
		}
		if !found {
			t.Errorf("missing event %s in %v", want, evs)
		}
	}
}

func TestKey(t *testing.T) {
	if k := Key("/api/issues", map[string][]string{"offset": {"100"}, "limit": {"100"}}); k != "api/issues@limit=100&offset=100.json" {
		t.Error(k)
	}
	if k := Key("/api/issues/X/comments", nil); k != "api/issues/X/comments.json" {
		t.Error(k)
	}
}

// TestRecordedFixtures loads the committed fixtures (when present) and checks they replay.
func TestRecordedFixtures(t *testing.T) {
	for _, name := range []string{"demo"} {
		dir := filepath.Join("..", "..", "fixtures", name)
		if _, err := os.Stat(filepath.Join(dir, "meta.json")); err != nil {
			continue
		}
		_, c := replayClient(t, dir)
		all, err := c.ListAllIssues(context.Background(), api.ListIssuesParams{}, nil)
		if err != nil || len(all) == 0 {
			t.Fatalf("%s: %d issues, %v", name, len(all), err)
		}
		if _, err := c.Me(context.Background()); err != nil {
			t.Errorf("%s: me: %v", name, err)
		}
	}
}
