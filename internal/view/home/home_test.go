package home

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stencil-hq/tern-sdk/go/tern"

	"github.com/theblazehen/tern-multica/internal/api"
	"github.com/theblazehen/tern-multica/internal/app"
	"github.com/theblazehen/tern-multica/internal/domain"
	"github.com/theblazehen/tern-multica/internal/store"
	"github.com/theblazehen/tern-multica/internal/store/query"
	"github.com/theblazehen/tern-multica/internal/view/inbox"
)

var _ app.Selector = (*View)(nil)

// ---- layout ----

func TestGridCols(t *testing.T) {
	cases := []struct {
		name string
		sz   app.Size
		want int
	}{
		{"430 px column", app.Size{Cols: 54, Density: app.Compact}, 1},
		{"865 px window", app.Size{Cols: 108, Density: app.Normal}, 2},
		{"narrow normal (agent beside, 75 cells)", app.Size{Cols: 75, Density: app.Normal}, 1},
		{"1280x800 tablet", app.Size{Cols: 160, Density: app.Wide}, 3},
		{"2560 monitor", app.Size{Cols: 320, Density: app.Wide}, 3},
		{"wide density in a 100-cell master column flows to 2", app.Size{Cols: 100, Density: app.Wide, Master: true}, 2},
		{"wide density in a 60-cell pane flows to 1", app.Size{Cols: 60, Density: app.Wide}, 1},
		{"no width reported", app.Size{Density: app.Normal}, 2},
	}
	for _, c := range cases {
		if got := gridCols(c.sz); got != c.want {
			t.Errorf("%s: gridCols = %d, want %d", c.name, got, c.want)
		}
	}
}

func TestBands(t *testing.T) {
	cases := []struct {
		n    int
		want string
	}{
		{1, "window|needs|progress|inbox|chat|running|autopilots|projects|recent"},
		{2, "window|needs progress|inbox chat|running autopilots|projects recent"}, // the window leads alone, full width
		{3, "window needs progress|inbox chat running|autopilots projects recent"}, // a 3x3 grid, the window top-left
	}
	for _, c := range cases {
		var parts []string
		for _, b := range bands(tileIDs, c.n) {
			parts = append(parts, strings.Join(b, " "))
		}
		if got := strings.Join(parts, "|"); got != c.want {
			t.Errorf("bands(%d) = %q, want %q", c.n, got, c.want)
		}
	}
}

func TestFocusMoves(t *testing.T) {
	two := bands(tileIDs, 2)
	cases := []struct {
		name  string
		bs    [][]string
		from  string
		delta int
		want  string
		ok    bool
	}{
		{"down from the full-width window to the first column", two, "window", 1, "needs", true},
		{"up from the second column to the window", two, "progress", -1, "window", true},
		{"down keeps the column", two, "inbox", 1, "running", true},
		{"down at the bottom stays", two, "recent", 1, "recent", false},
		{"up at the top stays", two, "window", -1, "window", false},
		{"3x3 down keeps the column", bands(tileIDs, 3), "progress", 1, "running", true},
	}
	for _, c := range cases {
		got, ok := vertical(c.bs, c.from, c.delta)
		if got != c.want || ok != c.ok {
			t.Errorf("%s: vertical = %q %v, want %q %v", c.name, got, ok, c.want, c.ok)
		}
	}
	if got := step(tileIDs, "recent", 1, true); got != "window" {
		t.Errorf("tab from the last tile wraps to %q, want window", got)
	}
	if got := step(tileIDs, "recent", 1, false); got != "recent" {
		t.Errorf("right at the last tile moved to %q", got)
	}
	if got := step(tileIDs, "window", -1, true); got != "recent" {
		t.Errorf("shift-tab from the first wraps to %q, want recent", got)
	}
}

func TestFitRows(t *testing.T) {
	cases := []struct {
		name        string
		d           app.Density
		rows, bands int
		own         bool
		want        fit
	}{
		{"865x1440 alone: window band + 4 bands of 2, all open", app.Normal, 86, 4, true, fit{4, -1, true, false}},
		{"1280x800 tablet: 3x3 grid in 46 rows, the focused band open, the others two rows", app.Wide, 46, 3, false, fit{5, 2, true, false}},
		{"2560x1440: tall tiles", app.Wide, 86, 3, false, fit{9, -1, true, false}},
		{"430 column: compact folds with one row", app.Compact, 86, 8, true, fit{4, 1, true, false}},
		{"865 strip under the agent: window to one line, stats go, 2 rows open", app.Normal, 30, 4, true, fit{2, 0, false, true}},
		{"865 agent above taking half: window to one line, others to their heads", app.Normal, 44, 4, true, fit{6, 0, false, true}},
		{"unknown rows", app.Normal, 0, 4, true, fit{5, -1, true, false}},
		{"unknown rows, compact", app.Compact, 0, 8, true, fit{5, 1, true, false}},
	}
	for _, c := range cases {
		if got := fitRows(c.d, c.rows, c.bands, c.own); got != c.want {
			t.Errorf("%s: fitRows = %+v, want %+v", c.name, got, c.want)
		}
	}
}

// ---- derivations ----

var t0 = time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)

func at(h int) domain.Time { return domain.Time{Time: t0.Add(time.Duration(h) * time.Hour)} }

func issue(n int, cat domain.StatusCategory, assignee, creator string, updated int) domain.Issue {
	is := domain.Issue{ID: "id" + string(rune('a'+n)), Number: n, Identifier: "NW-" + string(rune('0'+n)), StatusCategory: cat, Status: string(cat),
		CreatorType: domain.ActorMember, CreatorID: creator, UpdatedAt: at(updated)}
	if assignee != "" {
		is.AssigneeType, is.AssigneeID = new(domain.ActorMember), new(assignee)
	}
	return is
}

func idents(xs []*domain.Issue) []string {
	var out []string
	for _, x := range xs {
		out = append(out, x.Identifier)
	}
	return out
}

func TestNeedsYouOrderAndCounts(t *testing.T) {
	q := &query.Context{Me: "me"}
	all := []domain.Issue{
		issue(1, domain.CategoryInReview, "me", "other", -1),    // mine, review
		issue(2, domain.CategoryBlocked, "other", "me", -50),    // created by me, blocked, oldest
		issue(3, domain.CategoryInReview, "other", "other", -9), // not mine
		issue(4, domain.CategoryInProgress, "me", "me", -9),     // mine but not waiting
		issue(5, domain.CategoryBlocked, "", "other", -3),       // unassigned, not created by me
	}
	req := issue(6, domain.CategoryInReview, "other", "other", -20)
	req.RequesterID = new("me") // requested by me counts as created
	all = append(all, req)
	xs := needsYou(all, q)
	oldestFirst(xs, func(is *domain.Issue) time.Time { return is.UpdatedAt.Time })
	if got, want := idents(xs), []string{"NW-2", "NW-6", "NW-1"}; !slices.Equal(got, want) {
		t.Errorf("needsYou = %v, want %v", got, want)
	}
	if xs := needsYou(all, &query.Context{}); len(xs) != 0 {
		t.Errorf("no viewer: needsYou = %v, want none", idents(xs))
	}
}

func TestInProgressFallsBackToWorkspace(t *testing.T) {
	q := &query.Context{Me: "me"}
	all := []domain.Issue{
		issue(1, domain.CategoryInProgress, "other", "other", -5),
		issue(2, domain.CategoryInProgress, "other", "other", -1),
		issue(3, domain.CategoryTodo, "me", "me", 0),
	}
	xs, mine := inProgress(all, q)
	if mine || !slices.Equal(idents(xs), []string{"NW-2", "NW-1"}) {
		t.Errorf("fallback: got %v mine=%v, want [NW-2 NW-1] mine=false", idents(xs), mine)
	}
	all = append(all, issue(4, domain.CategoryInProgress, "me", "other", -9))
	xs, mine = inProgress(all, q)
	if !mine || !slices.Equal(idents(xs), []string{"NW-4"}) {
		t.Errorf("mine: got %v mine=%v, want [NW-4] mine=true", idents(xs), mine)
	}
}

func TestUnreadFirst(t *testing.T) {
	row := func(id string, read ...bool) inbox.Row {
		r := inbox.Row{Item: domain.InboxItem{ID: id}}
		for _, rd := range read {
			r.Group = append(r.Group, domain.InboxItem{ID: id, Read: rd})
		}
		return r
	}
	rows := []inbox.Row{row("new-read", true), row("mixed", true, false), row("old-read", true), row("old-unread", false)}
	var got []string
	for _, r := range unreadFirst(rows) {
		got = append(got, r.Item.ID)
	}
	if want := []string{"mixed", "old-unread", "new-read", "old-read"}; !slices.Equal(got, want) {
		t.Errorf("unreadFirst = %v, want %v", got, want)
	}
	if rows[0].Item.ID != "new-read" {
		t.Errorf("unreadFirst reordered its input")
	}
}

func TestChatUnread(t *testing.T) {
	ss := []domain.ChatSession{
		{ID: "a", HasUnread: true, UpdatedAt: at(-5)},
		{ID: "b", HasUnread: true, UpdatedAt: at(-9), LastMessage: &domain.ChatLastMessage{CreatedAt: at(-1)}},
		{ID: "c", UpdatedAt: at(0)},
		{ID: "d", HasUnread: true, Status: "archived", UpdatedAt: at(0)},
	}
	un, active := chatUnread(ss)
	var got []string
	for _, s := range un {
		got = append(got, s.ID)
	}
	if !slices.Equal(got, []string{"b", "a"}) || active != 3 {
		t.Errorf("chatUnread = %v active %d, want [b a] active 3", got, active)
	}
}

func TestAutopilotOrderAndNextRuns(t *testing.T) {
	aps := []domain.Autopilot{
		{ID: "paused", Title: "A paused", Status: "paused", NextRunAt: at(1)},
		{ID: "hook-b", Title: "B hook", Status: "active"},
		{ID: "late", Title: "Z late", Status: "active", NextRunAt: at(5)},
		{ID: "hook-a", Title: "A hook", Status: "active"},
		{ID: "soon", Title: "Y soon", Status: "active", NextRunAt: at(1)},
	}
	var got []string
	for _, a := range autopilotOrder(aps) {
		got = append(got, a.ID)
	}
	if want := []string{"soon", "late", "hook-a", "hook-b", "paused"}; !slices.Equal(got, want) {
		t.Errorf("autopilotOrder = %v, want %v", got, want)
	}
	next, active := nextRuns(aps)
	if len(next) != 2 || next[0].ID != "soon" || active != 4 {
		t.Errorf("nextRuns = %d (first %q) active %d, want 2 (soon) active 4", len(next), next[0].ID, active)
	}
	if nextIn(t0.Add(-time.Minute), t0) != "due" || nextIn(t0.Add(3*time.Hour), t0) != "3h" {
		t.Errorf("nextIn: %q %q", nextIn(t0.Add(-time.Minute), t0), nextIn(t0.Add(3*time.Hour), t0))
	}
}

func TestLiveTasks(t *testing.T) {
	ts := []domain.Task{
		{ID: "q", Status: "queued", CreatedAt: at(-1)},
		{ID: "r2", Status: "running", StartedAt: at(-1)},
		{ID: "r1", Status: "running", StartedAt: at(-3)},
		{ID: "done", Status: "completed", StartedAt: at(-9)},
		{ID: "w", Status: "waiting", StartedAt: at(-2)},
	}
	var got []string
	for _, x := range liveTasks(ts) {
		got = append(got, x.ID)
	}
	if want := []string{"r1", "r2", "w", "q"}; !slices.Equal(got, want) {
		t.Errorf("liveTasks = %v, want %v", got, want)
	}
}

func TestActiveProjects(t *testing.T) {
	ps := []domain.Project{
		{ID: "quiet", Status: domain.ProjectInProgress, UpdatedAt: at(-9)},
		{ID: "busy", Status: domain.ProjectInProgress, LastActivityAt: at(-1), UpdatedAt: at(-20)},
		{ID: "done", Status: domain.ProjectCompleted, UpdatedAt: at(0)},
		{ID: "gone", Status: domain.ProjectInProgress, ArchivedAt: at(-1)},
	}
	var got []string
	for _, p := range activeProjects(ps) {
		got = append(got, p.ID)
	}
	if want := []string{"busy", "quiet"}; !slices.Equal(got, want) {
		t.Errorf("activeProjects = %v, want %v", got, want)
	}
}

// ---- on fixtures: render, keys, navigation ----

func openFixture(t *testing.T, name string) *app.Ctx {
	dir := filepath.Join("..", "..", "..", "fixtures", name)
	if _, err := os.Stat(filepath.Join(dir, "meta.json")); err != nil {
		t.Skip("fixture missing")
	}
	src, _ := api.ParseSource("fixture:" + dir)
	s, err := store.Open(context.Background(), store.Options{Source: src, StateDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	ready := func() bool {
		_, a := s.Issues()
		_, b := s.Statuses()
		_, c := s.TaskSnapshot()
		_, d := s.Autopilots()
		_, e := s.AllProjects()
		_, f := s.Inbox()
		_, g := s.ChatSessions()
		_, h := s.Me()
		done := func(st store.State) bool { return st.Loaded || st.Err != nil }
		return a.Loaded && b.Loaded && h.Loaded && done(c) && done(d) && done(e) && done(f) && done(g)
	}
	for deadline := time.Now().Add(10 * time.Second); !ready(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("fixture did not load")
		}
	}
	return &app.Ctx{Store: s, Window: "test-pane"}
}

type nav struct{ view, ident string }

func recordNav(v *View) *[]nav {
	var got []nav
	v.navigate = func(_ *app.Ctx, view, ident string) { got = append(got, nav{view, ident}) }
	return &got
}

// walk visits every node of the tree, slots included.
func walk(els []tern.Element, fn func(tern.Node)) {
	for _, el := range els {
		if el == nil {
			continue
		}
		n := el.Node()
		fn(n)
		walk(n.Children, fn)
		for _, s := range n.Slots {
			walk([]tern.Element{s}, fn)
		}
	}
}

func roles(els []tern.Element) map[string]int {
	out := map[string]int{}
	walk(els, func(n tern.Node) {
		if r, ok := n.Props["role"].(string); ok {
			out[r]++
		}
	})
	return out
}

var sizes = []app.Size{
	{Cols: 54, Rows: 86, Density: app.Compact},              // 430 px beside the agent
	{Cols: 108, Rows: 86, Density: app.Normal},              // an 865 px window
	{Cols: 108, Rows: 30, Density: app.Normal},              // a strip under the agent
	{Cols: 160, Rows: 46, Density: app.Wide},                // 1280x800 tablet
	{Cols: 320, Rows: 86, Density: app.Wide},                // a 2560 monitor
	{Cols: 96, Rows: 80, Density: app.Normal, Master: true}, // the middle column of a three-pane shell
}

func TestRenderAllDensities(t *testing.T) {
	for _, fx := range []string{"demo"} {
		c := openFixture(t, fx)
		for _, sz := range sizes {
			v := New()
			els := v.Render(c, sz)
			rs := roles(els)
			for _, id := range tileIDs {
				if rs["home.tile."+id] != 1 || rs["home.open."+id] != 1 {
					t.Errorf("%s %+v: tile %s drawn %d times (open button %d)", fx, sz, id, rs["home.tile."+id], rs["home.open."+id])
				}
			}
			// Unpinned pane: the window tile invites a pin; a tight strip folds it to its one line ("p pins a ticket").
			if v.lay.fit.stats && rs["home.invite"] != 1 || !v.lay.fit.stats && rs["home.window.line"] != 1 {
				t.Errorf("%s %+v: no pin invitation on an unpinned window (stats %v)", fx, sz, v.lay.fit.stats)
			}
			if n := gridCols(sz); len(v.lay.bands) != len(bands(tileIDs, n)) {
				t.Errorf("%s %+v: %d bands for %d columns", fx, sz, len(v.lay.bands), n)
			}
			if _, err := tern.Marshal(els[0].Node().Props); err != nil {
				t.Errorf("%s %+v: props do not marshal: %v", fx, sz, err)
			}
		}
	}
}

func TestNeedsTileAndBadge(t *testing.T) {
	c := openFixture(t, "demo")
	v := New()
	v.Render(c, sizes[1])
	all, _ := c.Store.Issues()
	want := needsYou(all, c.Store.QueryContext())
	if len(want) == 0 {
		t.Skip("demo fixture has nothing that needs the viewer")
	}
	if got := v.Badge(c); got != strconv.Itoa(len(want)) {
		t.Errorf("Badge = %q, want %d", got, len(want))
	}
	rows := v.lay.rows["needs"]
	if len(rows) == 0 || len(rows) > v.lay.fit.open {
		t.Fatalf("needs tile shows %d rows (open limit %d)", len(rows), v.lay.fit.open)
	}
	in := map[string]bool{}
	for _, is := range want {
		in[is.Identifier] = true
	}
	for _, r := range rows {
		if !in[r.issue] || r.open != r.issue {
			t.Errorf("needs row %q (open %q) is not one of the viewer's review/blocked issues", r.issue, r.open)
		}
	}
	if inboxRows := v.lay.rows["inbox"]; len(inboxRows) > inboxLimit {
		t.Errorf("inbox tile shows %d rows, want at most %d", len(inboxRows), inboxLimit)
	}
}

func key(name string) tern.Key { return tern.Key{Name: name} }

func TestKeysNavigate(t *testing.T) {
	c := openFixture(t, "demo")
	v := New()
	got := recordNav(v)
	sz := sizes[1] // 2 columns: window band, then needs|progress, ...
	v.Render(c, sz)

	v.Key(c, key("enter")) // the window tile's head
	v.Key(c, key("j"))     // window has no rows: down to Needs you's head
	if v.focus != "needs" || v.row != -1 {
		t.Fatalf("j from the window: focus %s row %d, want needs head", v.focus, v.row)
	}
	v.Render(c, sz)
	v.Key(c, key("enter")) // head: open the view
	v.Key(c, key("j"))     // first row
	if v.row != 0 {
		t.Fatalf("j on a head: row %d, want 0", v.row)
	}
	first := v.lay.rows["needs"][0]
	if sel := v.Selected(c); sel != first.issue || sel == "" {
		t.Errorf("Selected = %q, want the focused row's %q", sel, first.issue)
	}
	v.Key(c, key("enter"))
	v.Key(c, key("l")) // right: In progress's head
	v.Render(c, sz)
	v.Key(c, key("enter"))
	want := []nav{{"window", ""}, {"mine", ""}, {"mine", first.issue}, {"board", ""}}
	if !slices.Equal(*got, want) {
		t.Errorf("navigations = %v, want %v", *got, want)
	}
	// k from a head goes to the last row of the tile above (the open window has none: its head).
	v.focus, v.row = "inbox", -1
	v.Key(c, key("k"))
	if v.focus != "needs" || v.row != len(v.lay.rows["needs"])-1 {
		t.Errorf("k from inbox head: focus %s row %d, want needs row %d", v.focus, v.row, len(v.lay.rows["needs"])-1)
	}
	v.Key(c, key("escape"))
	if v.row != -1 {
		t.Errorf("esc on a row: row %d, want the head", v.row)
	}
	if v.Key(c, key("escape")) {
		t.Errorf("esc on a head was used; the shell should get it")
	}
	if v.Key(c, key("q")) {
		t.Errorf("q was used; the app should quit")
	}
}

func TestPointerNavigates(t *testing.T) {
	c := openFixture(t, "demo")
	v := New()
	got := recordNav(v)
	els := v.Render(c, sizes[3])
	clicks := map[string]func(*tern.Action){}
	var projectRow, chatRow func(*tern.Action)
	walk(els, func(n tern.Node) {
		r, _ := n.Props["role"].(string)
		if n.OnClick == nil {
			return
		}
		if _, seen := clicks[r]; !seen {
			clicks[r] = n.OnClick
		}
		switch r {
		case "home.row.projects":
			if projectRow == nil {
				projectRow = n.OnClick
			}
		case "home.row.chat":
			if chatRow == nil {
				chatRow = n.OnClick
			}
		}
	})
	clicks["home.open.recent"](&tern.Action{})
	if clicks["home.row.recent"] == nil {
		t.Fatal("no recent row to click")
	}
	clicks["home.row.recent"](&tern.Action{})
	recent0 := v.lay.rows["recent"][0]
	want := []nav{{"list", ""}, {"list", recent0.issue}}
	if projectRow != nil {
		projectRow(&tern.Action{})
		ps := v.lay.rows["projects"]
		want = append(want, nav{"projects", ps[0].open})
	}
	if chatRow != nil {
		chatRow(&tern.Action{})
		want = append(want, nav{"chat", ""}) // the Chat view opens on its own session list
	}
	if !slices.Equal(*got, want) {
		t.Errorf("click navigations = %v, want %v", *got, want)
	}
	if v.focus != "chat" && chatRow != nil {
		t.Errorf("a row click left the focus on %s", v.focus)
	}
}

func TestPinnedWindowLeads(t *testing.T) {
	c := openFixture(t, "demo")
	all, _ := c.Store.Issues()
	if len(all) == 0 {
		t.Skip("no issues")
	}
	if err := c.Store.Pins().Pin(c.Window, all[0].Identifier); err != nil {
		t.Fatal(err)
	}
	v := New()
	els := v.Render(c, sizes[1])
	rs := roles(els)
	if rs["home.invite"] != 0 {
		t.Errorf("pinned window still shows the pin invitation")
	}
	if got := v.Selected(c); got != all[0].Identifier {
		t.Errorf("Selected on the window tile = %q, want the pin %q", got, all[0].Identifier)
	}
	if v.Key(c, key("p")) {
		t.Errorf("p was used on a pinned window (⇧P changes the pin)")
	}
	if !v.Key(c, tern.Key{Name: "p", Shift: true}) || !v.Capturing() || v.Overlay(c, sizes[1]) == nil {
		t.Errorf("⇧P did not open the pin picker")
	}
	v.Key(c, key("escape"))
	if v.Capturing() {
		t.Errorf("esc left the picker open")
	}
	// Folded (a strip under the agent, focus elsewhere), the ticket stays as one line.
	v.focus = "recent"
	rs = roles(v.Render(c, sizes[2]))
	if rs["home.window.line"] != 1 {
		t.Errorf("folded window tile lost its one line")
	}
}
