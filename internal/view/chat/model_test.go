package chat

import (
	"slices"
	"testing"
	"time"

	"github.com/stencil-hq/tern-sdk/go/tern/ui"

	"github.com/theblazehen/tern-multica/internal/domain"
)

func TestOrderSessions(t *testing.T) {
	at := func(m int) domain.Time { return domain.Time{Time: time.Date(2026, 12, 3, 12, m, 0, 0, time.UTC)} }
	ss := []domain.ChatSession{
		{ID: "old", UpdatedAt: at(1), LastMessage: &domain.ChatLastMessage{CreatedAt: at(2)}},
		{ID: "pinned-old", Pinned: true, UpdatedAt: at(0)},
		{ID: "new", UpdatedAt: at(30), LastMessage: &domain.ChatLastMessage{CreatedAt: at(9)}}, // last message wins over updated_at
		{ID: "mid", UpdatedAt: at(5)},
		{ID: "arch", Status: "archived", UpdatedAt: at(50)},
	}
	active, archived := orderSessions(ss)
	var got []string
	for _, s := range active {
		got = append(got, s.ID)
	}
	if want := []string{"pinned-old", "new", "mid", "old"}; !slices.Equal(got, want) {
		t.Fatalf("active = %v, want %v", got, want)
	}
	if len(archived) != 1 || archived[0].ID != "arch" {
		t.Fatalf("archived = %v", archived)
	}
}

func TestSendMode(t *testing.T) {
	idle := domain.PendingChatTask{SupportsQueue: true}
	run := domain.PendingChatTask{TaskID: "t", Status: "running", SupportsQueue: true, CanSupplement: true}
	queuedHead := domain.PendingChatTask{TaskID: "t", Status: "queued", SupportsQueue: true}
	noQueue := domain.PendingChatTask{TaskID: "t", Status: "running"}
	done := domain.PendingChatTask{TaskID: "t", Status: "completed", SupportsQueue: true}
	cases := []struct {
		name string
		p    domain.PendingChatTask
		text string
		want string
	}{
		{"idle sends", idle, "hi", ModeSend},
		{"finished head sends", done, "hi", ModeSend},
		{"running + supplement steers", run, "also check X", ModeSteer},
		{"slash skill never steers", run, "[/deploy](slash://skill/s1) now", ModeQueue},
		{"queued head queues", queuedHead, "hi", ModeQueue},
		{"no queue support blocks", noQueue, "hi", ModeBlocked},
	}
	for _, tc := range cases {
		if got := sendMode(tc.p, tc.text); got != tc.want {
			t.Errorf("%s: got %s, want %s", tc.name, got, tc.want)
		}
	}
}

func TestLinks(t *testing.T) {
	m := mentionLink("Jas [x]", "member", "u1")
	if m != `[@Jas \[x\]](mention://member/u1)` {
		t.Fatalf("mention = %s", m)
	}
	if s := skillLink("deploy", "s1"); s != "[/deploy](slash://skill/s1)" {
		t.Fatalf("skill = %s", s)
	}
	got := displayText("ask [@Atlas](mention://agent/a1) to run [/deploy](slash://skill/s1); see [docs](https://x)")
	if want := "ask **@Atlas** to run **/deploy**; see [docs](https://x)"; got != want {
		t.Fatalf("display = %q, want %q", got, want)
	}
}

func TestPlainLine(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"## Plan\n\n- **Board** drag (`NW-302`)\n- inbox", "Plan Board drag (NW-302) inbox"},
		{"ask [@Atlas](mention://agent/a1) to run [/deploy](slash://skill/s1)", "ask @Atlas to run /deploy"},
		{"> quoted\n1. first\n2. second", "quoted first second"},
		{"  spaced   out\ttext ", "spaced out text"},
		{"", ""},
	} {
		if got := plainLine(c.in); got != c.want {
			t.Errorf("plainLine(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestAgentChoices(t *testing.T) {
	me := "u1"
	agents := []domain.Agent{
		{ID: "b", Name: "beta", OwnerID: new("u1")},
		{ID: "a", Name: "Alpha", OwnerID: new("u1")},
		{ID: "o", Name: "other", OwnerID: new("u2")},
		{ID: "n", Name: "nobody"},
		{ID: "x", Name: "gone", OwnerID: new("u1"), ArchivedAt: domain.Time{Time: time.Now()}},
	}
	mine, others := agentChoices(agents, me)
	ids := func(l []domain.Agent) (out []string) {
		for _, a := range l {
			out = append(out, a.ID)
		}
		return
	}
	if !slices.Equal(ids(mine), []string{"a", "b"}) || !slices.Equal(ids(others), []string{"n", "o"}) {
		t.Fatalf("mine %v others %v", ids(mine), ids(others))
	}
}

func TestBuildSteps(t *testing.T) {
	msgs := []domain.TaskMessage{
		{Seq: 5, Type: "text", Content: "Done: the fix is in."},
		{Seq: 1, Type: "thinking", Content: "Plan the change\nmore"},
		{Seq: 2, Type: "tool_use", CallID: "c1", Tool: "Bash", Input: map[string]any{"command": "go test ./..."}},
		{Seq: 3, Type: "tool_result", CallID: "c1", Output: "ok  pkg\nPASS"},
		{Seq: 4, Type: "text", Content: "Tests pass, writing the summary."},
		{Seq: 6, Type: "tool_use", CallID: "c2", Tool: "Read", Input: map[string]any{"file_path": "a.go"}},
	}
	steps, answer := buildSteps(msgs, true)
	if answer != "Done: the fix is in." {
		t.Fatalf("answer = %q", answer)
	}
	var kinds []string
	for _, s := range steps {
		kinds = append(kinds, s.Kind)
	}
	if want := []string{"thinking", "tool", "text", "tool"}; !slices.Equal(kinds, want) {
		t.Fatalf("kinds = %v, want %v", kinds, want)
	}
	if steps[0].Detail != "Plan the change" {
		t.Errorf("thinking detail = %q", steps[0].Detail)
	}
	if steps[1].Target != "go test ./..." || steps[1].Detail != "ok pkg" || steps[1].Status != ui.Done {
		t.Errorf("bash step = %+v", steps[1])
	}
	if steps[3].Status != ui.Running || steps[3].Target != "a.go" {
		t.Errorf("open tool call = %+v", steps[3])
	}
	if got := activity(steps, "running"); got != "Reading files" {
		t.Errorf("activity = %q", got)
	}
	if got := activity(nil, "queued"); got != "Queued" {
		t.Errorf("queued activity = %q", got)
	}
	settled, _ := buildSteps(msgs, false)
	if settled[3].Status != ui.Done {
		t.Errorf("settled tool should be done: %+v", settled[3])
	}
}

func TestFailureReason(t *testing.T) {
	if got := failureReason("timeout"); got == failureReason("nope") {
		t.Fatalf("known reason fell back: %q", got)
	}
}
