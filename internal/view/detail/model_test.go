package detail

import (
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/theblazehen/tern-multica/internal/domain"
	"github.com/theblazehen/tern-multica/internal/store/query"
)

func ctx() *query.Context {
	return query.NewContext(query.Catalog{
		Statuses: []domain.IssueStatus{
			{Key: "backlog", Name: "Backlog", Category: "unstarted", Position: 0},
			{Key: "todo", Name: "Todo", Category: "unstarted", Position: 1},
			{Key: "in_progress", Name: "In Progress", Category: "started", Position: 2},
			{Key: "qa", Name: "QA", Category: "started", Position: 3},
			{Key: "done", Name: "Done", Category: "done", Position: 4},
			{Key: "cancelled", Name: "Cancelled", Category: "closed", Position: 5},
			{Key: "old", Name: "Old", Category: "started", Position: 6, ArchivedAt: domain.Time{Time: time.Unix(1, 0)}},
		},
		Agents:  []domain.Agent{{ID: "a1", Name: "Coder"}},
		Members: []domain.Member{{UserID: "u1", Name: "Maya"}},
	})
}

func TestStatusOptions(t *testing.T) {
	q := ctx()
	wfDefault := domain.Workflow{ID: "w0", IsDefault: true, Steps: []domain.WorkflowStep{{StatusKey: "todo"}, {StatusKey: "in_progress"}, {StatusKey: "done"}}}
	wfQA := domain.Workflow{ID: "w1", Steps: []domain.WorkflowStep{{StatusKey: "todo"}, {StatusKey: "qa", Handler: domain.WorkflowHandler{Type: "agent", ID: "a1"}}, {StatusKey: "done"}}}
	proj := &domain.Project{ID: "p1", WorkflowID: new("w1")}
	plain := &domain.Project{ID: "p2"}
	tests := []struct {
		name    string
		wfs     []domain.Workflow
		project *domain.Project
		current string
		want    []string
	}{
		{"no workflows: catalog minus archived", nil, nil, "todo", []string{"backlog", "todo", "in_progress", "qa", "done", "cancelled"}},
		{"no project: default workflow", []domain.Workflow{wfDefault, wfQA}, nil, "todo", []string{"todo", "in_progress", "done"}},
		{"project workflow in step order", []domain.Workflow{wfDefault, wfQA}, proj, "todo", []string{"todo", "qa", "done"}},
		{"project without workflow_id: default", []domain.Workflow{wfDefault, wfQA}, plain, "todo", []string{"todo", "in_progress", "done"}},
		{"current outside workflow kept first", []domain.Workflow{wfDefault}, nil, "backlog", []string{"backlog", "todo", "in_progress", "done"}},
	}
	for _, tt := range tests {
		if got := statusOptions(q, tt.wfs, tt.project, tt.current); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%s: got %v want %v", tt.name, got, tt.want)
		}
	}
	if !stepHandsOff(wfQA, "qa") || stepHandsOff(wfQA, "todo") {
		t.Error("stepHandsOff")
	}
	if !projectMoveMayHandOff(wfQA, "backlog") { // backlog not listed, some step hands off
		t.Error("projectMoveMayHandOff unlisted status")
	}
	if projectMoveMayHandOff(wfQA, "todo") {
		t.Error("projectMoveMayHandOff listed status without handler")
	}
}

func TestRunConfirm(t *testing.T) {
	q := ctx()
	agentIssue := func(status string) *domain.Issue {
		return &domain.Issue{Status: status, AssigneeType: new("agent"), AssigneeID: new("a1")}
	}
	tests := []struct {
		name string
		is   *domain.Issue
		ch   change
		want string
	}{
		{"assign agent outside backlog", &domain.Issue{Status: "todo"}, change{AssigneeType: "agent", AssigneeID: "a1"}, "assign"},
		{"assign squad outside backlog", &domain.Issue{Status: "in_progress"}, change{AssigneeType: "squad", AssigneeID: "s1"}, "assign"},
		{"assign agent in backlog", &domain.Issue{Status: "backlog"}, change{AssigneeType: "agent", AssigneeID: "a1"}, ""},
		{"assign member", &domain.Issue{Status: "todo"}, change{AssigneeType: "member", AssigneeID: "u1"}, ""},
		{"promote agent-owned out of backlog", agentIssue("backlog"), change{Status: "todo"}, "promote"},
		{"promote to custom started status", agentIssue("backlog"), change{Status: "qa"}, "promote"},
		{"backlog to done never starts", agentIssue("backlog"), change{Status: "done"}, ""},
		{"backlog to cancelled never starts", agentIssue("backlog"), change{Status: "cancelled"}, ""},
		{"not parked: no promote", agentIssue("todo"), change{Status: "in_progress"}, ""},
		{"member-owned: no promote", &domain.Issue{Status: "backlog", AssigneeType: new("member"), AssigneeID: new("u1")}, change{Status: "todo"}, ""},
		{"unknown current status confirms", agentIssue("mystery"), change{Status: "todo"}, "promote"},
		{"unknown target confirms", agentIssue("backlog"), change{Status: "mystery"}, "promote"},
	}
	for _, tt := range tests {
		if got := runConfirm(q, tt.is, tt.ch); got != tt.want {
			t.Errorf("%s: got %q want %q", tt.name, got, tt.want)
		}
	}
}

func TestParseDate(t *testing.T) {
	today := time.Date(2026, 12, 3, 15, 0, 0, 0, time.UTC) // a Thursday
	tests := []struct{ in, want string }{
		{"", ""}, {"2026-12-24", "2026-12-24"}, {"today", "2026-12-03"}, {"Tomorrow", "2026-12-04"},
		{"yesterday", "2026-12-02"}, {"+3d", "2026-12-06"}, {"+2w", "2026-12-17"}, {"-1d", "2026-12-02"},
		{"fri", "2026-12-04"}, {"thursday", "2026-12-10"}, {"mon", "2026-12-07"},
	}
	for _, tt := range tests {
		got, err := parseDate(tt.in, today)
		if err != nil || got != tt.want {
			t.Errorf("parseDate(%q) = %q, %v; want %q", tt.in, got, err, tt.want)
		}
	}
	for _, bad := range []string{"12/24", "2026-13-01", "+3x", "soon", "fr"} {
		if _, err := parseDate(bad, today); err == nil {
			t.Errorf("parseDate(%q) accepted", bad)
		}
	}
}

func TestStagesAndChildren(t *testing.T) {
	if got := stageOptions(nil); !reflect.DeepEqual(got, []int{1}) {
		t.Errorf("no siblings: %v", got)
	}
	sibs := []domain.Issue{{Stage: new(2)}, {}, {Stage: new(1)}}
	if got := stageOptions(sibs); !reflect.DeepEqual(got, []int{1, 2, 3}) {
		t.Errorf("max+1: %v", got)
	}
	q := ctx()
	kids := []domain.Issue{
		{ID: "a", Number: 3, Status: "done", Stage: new(2)},
		{ID: "b", Number: 1, Status: "todo"},
		{ID: "c", Number: 2, Status: "in_progress", Stage: new(1)},
		{ID: "d", Number: 4, Status: "todo", Stage: new(2)},
	}
	groups, done, total := groupChildren(q, kids)
	if done != 1 || total != 4 {
		t.Errorf("progress %d/%d", done, total)
	}
	var stages []int
	for _, g := range groups {
		stages = append(stages, g.Stage)
	}
	if !reflect.DeepEqual(stages, []int{1, 2, 0}) {
		t.Errorf("stage order %v (no stage last)", stages)
	}
	if groups[1].Issues[0].ID != "d" || groups[1].Done != 1 {
		t.Errorf("stage 2 sorted by status rank: %+v", groups[1])
	}
}

func TestProperties(t *testing.T) {
	q := ctx()
	sel := &domain.PropertyDef{Type: domain.PropSelect}
	sel.Config.Options = []domain.PropertyOption{{ID: "o1", Name: "Red"}}
	tests := []struct {
		def  *domain.PropertyDef
		raw  string
		want string
	}{
		{sel, `"o1"`, "Red"},
		{sel, `"gone"`, "gone"},
		{&domain.PropertyDef{Type: domain.PropCheckbox}, `true`, "Yes"},
		{&domain.PropertyDef{Type: domain.PropNumber}, `2.5`, "2.5"},
		{&domain.PropertyDef{Type: domain.PropActor}, `"member:u1"`, "Maya"},
		{&domain.PropertyDef{Type: domain.PropMultiActor}, `["agent:a1","member:u1"]`, "Coder, Maya"},
		{&domain.PropertyDef{Type: domain.PropMultiText}, `[]`, "—"},
		{&domain.PropertyDef{Type: "formula"}, `{"x":1}`, `{"x":1}`},
		{&domain.PropertyDef{Type: domain.PropText}, ``, "—"},
	}
	for _, tt := range tests {
		if got := propDisplay(q, tt.def, json.RawMessage(tt.raw)); got != tt.want {
			t.Errorf("propDisplay(%s, %s) = %q want %q", tt.def.Type, tt.raw, got, tt.want)
		}
	}
	now := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)
	parse := []struct {
		typ, in string
		want    any
		bad     bool
	}{
		{domain.PropNumber, " 42 ", 42.0, false},
		{domain.PropNumber, "x", nil, true},
		{domain.PropURL, "https://a.b/c", "https://a.b/c", false},
		{domain.PropURL, "ftp://a", nil, true},
		{domain.PropDate, "tomorrow", "2026-12-04", false},
		{domain.PropMultiURL, "https://a.b\n\nhttps://c.d", []string{"https://a.b", "https://c.d"}, false},
		{domain.PropMultiURL, "https://a.b\nnope", nil, true},
		{domain.PropText, "   ", nil, false},
	}
	for _, tt := range parse {
		got, err := propParse(tt.typ, tt.in, now)
		if (err != nil) != tt.bad || (!tt.bad && !reflect.DeepEqual(got, tt.want)) {
			t.Errorf("propParse(%s, %q) = %v, %v", tt.typ, tt.in, got, err)
		}
	}
	if propKnown("formula") || !propKnown(domain.PropMultiURL) {
		t.Error("propKnown")
	}
}

func at(min int) domain.Time {
	return domain.Time{Time: time.Date(2026, 12, 1, 10, min, 0, 0, time.UTC)}
}

func act(id, action, actor string, min int) domain.TimelineEntry {
	return domain.TimelineEntry{Type: "activity", ID: id, Action: new(action), ActorType: "agent", ActorID: actor, CreatedAt: at(min)}
}

func TestBuildTimeline(t *testing.T) {
	tl := []domain.TimelineEntry{
		act("1", "status_changed", "a1", 0),
		act("2", "status_changed", "a1", 1), // within 2 min: merges
		act("3", "status_changed", "a1", 5), // outside: new row
		act("4", "task_completed", "a1", 30),
		act("5", "task_completed", "a1", 300), // no time limit
		act("6", "duplicate_marked", "a1", 301),
		act("7", "duplicate_marked", "a1", 301), // never merges
		act("8", "status_changed", "a2", 302),   // other actor
	}
	comments := []domain.Comment{
		{ID: "c1", Content: "root", CreatedAt: at(2)},
		{ID: "c2", Content: "reply", ParentID: new("c1"), CreatedAt: at(40)},
		{ID: "c3", Content: "deep", ParentID: new("c2"), CreatedAt: at(41)},
		{ID: "c4", Content: "orphan", ParentID: new("missing"), CreatedAt: at(3)},
	}
	rows := buildTimeline(tl, comments)
	var got []string
	for _, r := range rows {
		if r.Activity != nil {
			got = append(got, r.ID+"x"+string(rune('0'+r.Count)))
		} else {
			s := "T" + r.Thread.Root.ID
			for _, rep := range r.Thread.Replies {
				s += "+" + rep.ID
			}
			got = append(got, s)
		}
	}
	want := []string{"2x2", "Tc1+c2+c3", "Tc4", "3x1", "5x2", "6x1", "7x1", "8x1"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("timeline\n got %v\nwant %v", got, want)
	}
	if s := activityText(ctx(), rows[0].Activity, 1); s == "" {
		t.Error("empty text")
	}
}

func TestTimelineMemo(t *testing.T) {
	tl := []domain.TimelineEntry{act("1", "status_changed", "a1", 0)}
	cs := []domain.Comment{{ID: "c1", Content: "root", CreatedAt: at(2)}}
	var m timelineMemo
	first := m.build(tl, cs, cs)
	if again := m.build(tl, cs, cs); &again[0] != &first[0] {
		t.Error("unchanged inputs must reuse the rows")
	}
	cs2 := append(slices.Clone(cs), domain.Comment{ID: "c2", Content: "new", CreatedAt: at(3)}) // a store change is a new slice
	if got := m.build(tl, cs2, cs2); len(got) != 3 {
		t.Errorf("new comment list not rebuilt: %d rows", len(got))
	}
	fromTL := []domain.Comment{{ID: "c9", CreatedAt: at(1)}} // comments still loading: derived from the timeline
	if got := m.build(tl, nil, fromTL); len(got) != 2 || got[1].Thread == nil || got[1].Thread.Root.ID != "c9" {
		t.Errorf("timeline-derived comments: %+v", got)
	}
	if got := m.build(tl, []domain.Comment{}, nil); len(got) != 1 {
		t.Errorf("loaded empty list after timeline-derived comments must rebuild: %d rows", len(got))
	}
}

func TestActivityText(t *testing.T) {
	q := ctx()
	e := func(action, details string) *domain.TimelineEntry {
		return &domain.TimelineEntry{Action: new(action), ActorType: "member", ActorID: "u1", Details: json.RawMessage(details)}
	}
	tests := []struct {
		e     *domain.TimelineEntry
		count int
		want  string
	}{
		{e("status_changed", `{"from":"todo","to":"qa"}`), 1, "changed status from Todo to QA"},
		{e("priority_changed", `{"from":"none","to":"high"}`), 1, "changed priority from No priority to High"},
		{e("assignee_changed", `{"to_type":"member","to_id":"u1"}`), 1, "self-assigned this issue"},
		{e("assignee_changed", `{"to_type":"agent","to_id":"a1"}`), 1, "assigned to Coder"},
		{e("assignee_changed", `{"from_type":"agent","from_id":"a1"}`), 1, "removed assignee"},
		{e("due_date_changed", `{"to":"2026-12-24"}`), 1, "set due date to Dec 24"},
		{e("due_date_changed", `{}`), 1, "removed due date"},
		{e("task_completed", `{}`), 3, "completed a run (3 times)"},
		{e("task_failed", `{}`), 1, "run failed"},
		{e("duplicate_unmarked", `{"original_identifier":"NW-1","to":"todo"}`), 1, "unmarked this issue as a duplicate of NW-1 and moved it to Todo"},
		{e("brand_new_kind", `{}`), 1, "brand_new_kind"},
	}
	for _, tt := range tests {
		if got := activityText(q, tt.e, tt.count); got != tt.want {
			t.Errorf("%s: got %q want %q", *tt.e.Action, got, tt.want)
		}
	}
}

func TestMentions(t *testing.T) {
	text := []rune("hi @co")
	start, q, ok := mentionQuery(text, len(text))
	if !ok || start != 3 || q != "co" {
		t.Fatalf("mentionQuery = %d %q %v", start, q, ok)
	}
	if _, _, ok := mentionQuery([]rune("mail a@b"), 8); ok {
		t.Error("mid-word @ must not open a mention")
	}
	if _, _, ok := mentionQuery([]rune("@x y"), 4); ok {
		t.Error("whitespace ends a mention")
	}
	out, cur := insertMention(text, start, len(text), mentionLink("Coder [bot]", "agent", "a1"))
	if string(out) != "hi [@Coder (bot)](mention://agent/a1) " || cur != len(out) {
		t.Errorf("insertMention = %q %d", string(out), cur)
	}
	mid := []rune("@j tail")
	out, cur = insertMention(mid, 0, 2, mentionLink("Maya", "member", "u1"))
	if string(out) != "[@Maya](mention://member/u1)  tail" || string(out[cur:]) != " tail" {
		t.Errorf("insertMention mid = %q caret %d", string(out), cur)
	}
}

func TestRunsMath(t *testing.T) {
	c1, c2 := int64(25_000_000_000), int64(5_000_000_000)
	tk := domain.Task{Usage: []domain.TaskUsage{{InputTokens: 1000, OutputTokens: 500, CostUSDTicks: &c1}, {InputTokens: 10, CostUSDTicks: &c2}}}
	if cost, ok := runCost(&tk); !ok || cost != 3.0 {
		t.Errorf("runCost = %v %v", cost, ok)
	}
	if _, ok := runCost(&domain.Task{Usage: []domain.TaskUsage{{InputTokens: 1}}}); ok {
		t.Error("unreported cost must report !ok")
	}
	if runTokens(&tk) != 1510 {
		t.Error("runTokens")
	}
	for in, want := range map[int64]string{999: "999", 12_345: "12.3k", 2_500_000: "2.5M"} {
		if got := humanCount(in); got != want {
			t.Errorf("humanCount(%d) = %q", in, got)
		}
	}
}

func TestPlainText(t *testing.T) {
	in := "## [@Atlas](mention://agent/62) please\n\n> see ![shot.png](https://x/y.png) and **[docs](https://d)** `go test`"
	if got := plainText(in); got != "@Atlas please see shot.png and docs go test" {
		t.Errorf("plainText = %q", got)
	}
}

func TestPageWindow(t *testing.T) {
	n := 30 // 3 pages of 12, counted from the end: [0,6) [6,18) [18,30)
	np := pages(n)
	want := [][2]int{{0, 6}, {6, 18}, {18, 30}}
	for cur, w := range want {
		if lo, hi := pageWindow(n, np, cur); lo != w[0] || hi != w[1] {
			t.Errorf("page %d = [%d,%d) want %v", cur, lo, hi, w)
		}
	}
	if lo, hi := pageWindow(0, pages(0), 0); lo != 0 || hi != 0 {
		t.Errorf("empty = [%d,%d)", lo, hi)
	}
}

func TestMentionDecor(t *testing.T) {
	text := "héllo [@Jo](mention://member/u1) 👋 [@Atlas](mention://agent/a1)"
	d := mentionDecor(text)
	if len(d) != 2 {
		t.Fatalf("decor %v", d)
	}
	// "héllo " is 6 UTF-16 units; the emoji is 2 units
	if d[0].From != 6 || d[0].To != 6+len("[@Jo](mention://member/u1)") {
		t.Errorf("first %+v", d[0])
	}
	if d[1].From != d[0].To+4 { // " 👋 " = 1 + 2 + 1
		t.Errorf("second %+v", d[1])
	}
}

func TestWebMarkdown(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"plain text", "plain text"},
		{"<details><summary>Import history (2 events)</summary>\n\n- a\n</details>", "Import history (2 events)\n\n\n- a\n"},
		{"<details open>\n<summary>Log</summary>\nbody\n</details>", "\nLog\n\nbody\n"},
		{"one<br>two<BR/>three", "one  \ntwo  \nthree"},
		{"```html\n<details><summary>x</summary>\n```\n<br>", "```html\n<details><summary>x</summary>\n```\n  \n"},
		{"a < b and c > d", "a < b and c > d"},
	} {
		if got := webMarkdown(tc.in); got != tc.want {
			t.Errorf("webMarkdown(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestCommentMayTrigger(t *testing.T) {
	pv := func(names ...string) *domain.CommentTriggerPreview {
		p := &domain.CommentTriggerPreview{}
		for _, n := range names {
			p.Agents = append(p.Agents, domain.TriggerAgent{Name: n})
		}
		return p
	}
	mention := "hi [@Coder](mention://agent/a1)"
	for _, tc := range []struct {
		name, text, assignee string
		pv                   *domain.CommentTriggerPreview
		err                  error
		ask                  bool
		who                  string
	}{
		{"note never triggers", "/note just a remark", domain.ActorAgent, pv("Coder"), nil, false, ""},
		{"preview names agents", "go", "", pv("Coder", "Scout"), nil, true, "Coder, Scout"},
		{"preview says nobody", mention, domain.ActorAgent, pv(), nil, false, ""},
		{"no preview, agent assignee", "go", domain.ActorAgent, nil, nil, true, ""},
		{"no preview, squad assignee", "go", domain.ActorSquad, nil, nil, true, ""},
		{"no preview, agent mention", mention, domain.ActorMember, nil, nil, true, ""},
		{"preview failed, member assignee", "go", domain.ActorMember, pv("X"), errors.New("boom"), false, ""},
		{"preview failed, agent assignee", "go", domain.ActorAgent, nil, errors.New("boom"), true, ""},
	} {
		ask, who := commentMayTrigger(tc.text, tc.pv, tc.err, tc.assignee)
		if ask != tc.ask || who != tc.who {
			t.Errorf("%s: got (%v, %q), want (%v, %q)", tc.name, ask, who, tc.ask, tc.who)
		}
	}
}
