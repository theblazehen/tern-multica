package detail

import (
	"errors"
	"slices"
	"testing"

	"github.com/stencil-hq/tern-sdk/go/tern"
	"github.com/stencil-hq/tern-sdk/go/tern/ui"

	"github.com/theblazehen/tern-multica/internal/app"
	"github.com/theblazehen/tern-multica/internal/kit"
)

func k(name string) tern.Key { return tern.Key{Name: name, Text: textOf(name)} }

func textOf(name string) string {
	if len([]rune(name)) == 1 {
		return name
	}
	return ""
}

func TestChoiceKeys(t *testing.T) {
	c := &app.Ctx{}
	var st stack
	got := ""
	opts := []option{{ID: "a"}, {ID: "b"}, {ID: "c"}}
	st.push(newChoice(&st, "t", "", "", opts, func(id string) { got = id }))
	st.feed(c, k("j"))
	st.feed(c, k("j"))
	st.feed(c, k("j")) // clamps on the last option
	st.feed(c, k("enter"))
	if got != "c" || st.top() != nil {
		t.Fatalf("enter after moves: got %q, open %v", got, st.top() != nil)
	}
	st.push(newChoice(&st, "t", "", "", opts, func(id string) { got = id }))
	st.feed(c, k("2"))
	if got != "b" || st.top() != nil {
		t.Fatalf("digit pick: got %q", got)
	}
	got = ""
	st.push(newChoice(&st, "t", "", "", opts, func(id string) { got = id }))
	st.feed(c, k("escape"))
	if got != "" || st.top() != nil {
		t.Fatalf("escape must cancel without choosing")
	}
}

func TestPickThenConfirmStacks(t *testing.T) {
	c := &app.Ctx{}
	var st stack
	chosen := ""
	items := []kit.PickItem{{ID: "x", Label: "Xavier"}, {ID: "y", Label: "Yolanda"}}
	st.push(newPick(&st, kit.OpenPick("p", "n", items, false), func(ids []string) {
		st.push(newChoice(&st, "confirm", "", "", []option{{ID: "ok"}, {ID: "no"}}, func(id string) { chosen = ids[0] + ":" + id }))
	}))
	for _, r := range "yol" {
		st.feed(c, tern.Key{Name: string(r), Text: string(r)})
	}
	st.feed(c, k("enter")) // picks Yolanda, pushes the confirm, the pick pops underneath
	if _, ok := st.top().(*choiceModal); !ok || len(st.m) != 1 {
		t.Fatalf("expected only the confirm on the stack, have %d", len(st.m))
	}
	st.feed(c, k("1"))
	if chosen != "y:ok" || st.top() != nil {
		t.Fatalf("chosen %q", chosen)
	}
}

func TestItemKey(t *testing.T) {
	tests := []struct{ list, item, want string }{
		{"root.view-issue.issue-1.panes.pane0.sec-subs.list-subs-stage0", "root.view-issue.issue-1.panes.pane0.sec-subs.list-subs-stage0.NW-78", "NW-78"},
		{"a.list", "a.list.prop:x.y", "prop:x.y"}, // keys with dots survive
		{"a.pick", "agent:42", "agent:42"},        // picker items arrive as their own ids
	}
	for _, tt := range tests {
		if got := kit.ItemKey(tt.list, tt.item); got != tt.want {
			t.Errorf("itemKey(%q, %q) = %q want %q", tt.list, tt.item, got, tt.want)
		}
	}
}

func TestPickStartsOnCurrent(t *testing.T) {
	c := &app.Ctx{}
	var st stack
	got := ""
	items := []kit.PickItem{{ID: "x"}, {ID: "y"}, {ID: "z"}}
	st.push(newPick(&st, kit.OpenPick("p", "n", items, false, "y"), func(ids []string) { got = ids[0] }))
	st.feed(c, k("down"))
	st.feed(c, k("enter"))
	if got != "z" {
		t.Fatalf("cursor should start on the current value y, then move to z; got %q", got)
	}
}

func TestPromptValidation(t *testing.T) {
	c := &app.Ctx{}
	var st stack
	saved := ""
	st.push(newPrompt("t", "", "", false, func(s string) error {
		if s != "ok" {
			return errors.New("nope")
		}
		saved = s
		return nil
	}))
	st.feed(c, tern.Key{Name: "x", Text: "x"})
	st.feed(c, k("enter"))
	m, ok := st.top().(*promptModal)
	if !ok || m.err != "nope" {
		t.Fatalf("invalid input must keep the prompt open with the error")
	}
	st.feed(c, k("backspace"))
	if m.err != "" {
		t.Fatalf("editing clears the error")
	}
	st.feed(c, tern.Key{Name: "o", Text: "o"})
	st.feed(c, tern.Key{Name: "k", Text: "k"})
	st.feed(c, k("enter"))
	if saved != "ok" || st.top() != nil {
		t.Fatalf("valid submit: saved %q", saved)
	}
}

func TestTextModalKeys(t *testing.T) {
	c := &app.Ctx{}
	var st stack
	saved := "unsaved"
	st.push(newText("t", "", "a", func(s string) { saved = s }))
	st.feed(c, k("enter")) // newline, not save
	st.feed(c, tern.Key{Name: "b", Text: "b"})
	st.feed(c, k("escape")) // dirty: arms
	if st.top() == nil {
		t.Fatal("first escape on a dirty buffer must not discard")
	}
	st.feed(c, tern.Key{Name: "s", Ctrl: true})
	if saved != "a\nb" || st.top() != nil {
		t.Fatalf("ctrl+s saved %q", saved)
	}
}

// The compact section jump opens one section and folds the rest; "All" restores the compact defaults; at
// Normal/Wide a jump only moves the focus and folds nothing.
func TestSectionJump(t *testing.T) {
	p := New()
	p.sz = app.Size{Density: app.Compact}
	p.order = layout(app.Compact)[0]
	for _, s := range compactFolded {
		p.collapsed[s] = true
	}
	p.jump(secActivity)
	if p.focus != secActivity || !p.jumped {
		t.Fatalf("focus %q jumped %v", p.focus, p.jumped)
	}
	for _, s := range p.order {
		if p.collapsed[s] != (s != secActivity) {
			t.Errorf("after jump: %s collapsed=%v", s, p.collapsed[s])
		}
	}
	p.unjump()
	if p.jumped {
		t.Fatal("unjump kept jumped")
	}
	for _, s := range p.order {
		want := false
		for _, f := range compactFolded {
			want = want || f == s
		}
		if p.collapsed[s] != want {
			t.Errorf("after unjump: %s collapsed=%v want %v", s, p.collapsed[s], want)
		}
	}

	w := New()
	w.sz = app.Size{Density: app.Normal}
	w.order = append(layout(app.Normal)[0], layout(app.Normal)[1]...)
	w.collapsed[secRuns] = true
	w.jump(secRuns)
	if w.focus != secRuns || w.collapsed[secRuns] || w.jumped || w.collapsed[secProps] {
		t.Fatalf("normal jump: focus %q collapsed %v jumped %v", w.focus, w.collapsed, w.jumped)
	}
}

// Long side lists fold to their first rows only when that hides three or more.
func TestCapped(t *testing.T) {
	for _, tc := range []struct {
		n, limit int
		want     bool
	}{{8, 8, false}, {10, 8, false}, {11, 8, true}, {0, 6, false}, {9, 6, true}} {
		if got := capped(tc.n, tc.limit); got != tc.want {
			t.Errorf("capped(%d, %d) = %v", tc.n, tc.limit, got)
		}
	}
}

// The create form's legend names what enter does on the focused row (the title submits, the description
// or agent prompt takes a new line, chips open their editor) and only offers ←→/⌫ where they act on chips.
func TestCreateHintsEnter(t *testing.T) {
	tests := []struct {
		agent bool
		row   int
		want  string
		chips bool
	}{
		{false, 0, "switch mode", true},
		{false, 1, "create", false},   // title
		{false, 2, "new line", false}, // description
		{false, 3, "edit", true},      // status chip
		{false, 11, "toggle", true},   // "Create another" (no property rows without a ctx)
		{false, 12, "create", true},   // the primary button
		{false, 99, "create", true},   // out of range clamps to the last row, without moving the cursor
		{true, 1, "edit", true},       // agent mode: agent chip
		{true, 2, "new line", false},  // agent mode: prompt
	}
	for _, tt := range tests {
		f := &CreateForm{agent: tt.agent, row: tt.row}
		var got string
		chips := false
		for _, h := range f.Hints(nil) {
			switch h.Keys {
			case "enter":
				got = h.What
			case "←→":
				chips = true
			}
		}
		if got != tt.want || chips != tt.chips || f.row != tt.row {
			t.Errorf("agent=%v row=%d: enter %q chips %v row %d, want %q %v", tt.agent, tt.row, got, chips, f.row, tt.want, tt.chips)
		}
	}
}

// The mention list matches names only, earliest match first: ids (uuids) and details never make a
// candidate match (typing "sc" must not offer "Agents" through the hex digits of its id).
func TestMentionMatches(t *testing.T) {
	cands := []kit.PickItem{
		{ID: "agent:3f6c2a9e-41d7-4b8e-9c3a-5e1f0b7d2a64", Label: "Atlas", Detail: "agent · working"},
		{ID: "agent:8a4d1c7b-2e9f-4c3a-b6d5-0f7e9a1b3c58", Label: "scout", Detail: "agent · idle"},
		{ID: "squad:1c2d", Label: "Release crew", Detail: "squad · 3 members"},
		{ID: "member:5c5c", Label: "Agents", Detail: "member · member"},
		{ID: "member:9", Label: "Oscar", Detail: "member · admin"},
	}
	ids := func(items []kit.PickItem) []string {
		var out []string
		for _, it := range items {
			out = append(out, it.Label)
		}
		return out
	}
	tests := []struct {
		q    string
		max  int
		want []string
	}{
		{"sc", 6, []string{"scout", "Oscar"}},               // prefix before inner match; no uuid/detail hits
		{"", 3, []string{"Atlas", "scout", "Release crew"}}, // bare @: the first max candidates
		{"CREW", 6, []string{"Release crew"}},
		{"member", 6, nil}, // details do not match
		{"zz", 6, nil},
	}
	for _, tt := range tests {
		if got := ids(mentionMatches(cands, tt.q, tt.max)); !slices.Equal(got, tt.want) {
			t.Errorf("%q: got %v, want %v", tt.q, got, tt.want)
		}
	}
}

// A double click activates a picker row or a dialog option twice; the second activation must not pick
// again (which pushed a second run confirm under the first, leaving a dialog that never closed).
func TestPointerActivateOnce(t *testing.T) {
	c := &app.Ctx{}
	var st stack
	picks, chosen := 0, []string{}
	items := []kit.PickItem{{ID: "backlog", Label: "Backlog"}, {ID: "todo", Label: "Todo"}}
	st.push(newPick(&st, kit.OpenPick("Status", "status", items, false, "backlog"), func(ids []string) {
		picks++
		st.push(newChoice(&st, "Start work now?", "", "", []option{{ID: "start"}, {ID: "quiet"}}, func(id string) { chosen = append(chosen, id) }))
	}))
	pk := st.top().overlay(c, app.Size{}).(ui.Picker)
	pk.OnActivate(&tern.Activate{ID: "pick", Item: "todo"})
	pk.OnActivate(&tern.Activate{ID: "pick", Item: "todo"})
	if picks != 1 || len(st.m) != 1 {
		t.Fatalf("double activation picked %d times, stack %d", picks, len(st.m))
	}
	ov := st.top().overlay(c, app.Size{}).(ui.Overlay)
	list := ov.Children[len(ov.Children)-1].(ui.List)
	list.OnActivate(&tern.Activate{ID: "opts", Item: "opts.quiet"})
	list.OnActivate(&tern.Activate{ID: "opts", Item: "opts.quiet"})
	if !slices.Equal(chosen, []string{"quiet"}) || st.top() != nil {
		t.Fatalf("dialog chose %v, open %v", chosen, st.top() != nil)
	}
}

// A sub-issue form closes itself after its async create: the stack drops it, so the next key reaches
// the panel and the legend is the panel's again.
func TestStackDropsFinishedForm(t *testing.T) {
	var st stack
	f := &CreateForm{open: true}
	fm := &formModal{f: f}
	st.push(newChoice(&st, "under", "", "", []option{{ID: "a"}}, func(string) {}))
	st.push(fm)
	if st.top() != modal(fm) {
		t.Fatalf("open form must be on top")
	}
	f.Close()
	if _, ok := st.top().(*choiceModal); !ok || len(st.m) != 1 {
		t.Fatalf("closed form not dropped: top %T, %d left", st.top(), len(st.m))
	}
}

// A prefilled prompt opens with its value selected, like a web input: typed text replaces it, any other
// key drops the selection first and then acts on the value.
func TestPromptPrefillSelected(t *testing.T) {
	ctrl := func(n string) tern.Key { return tern.Key{Name: n, Ctrl: true} }
	tests := []struct {
		name    string
		initial string
		keys    []tern.Key
		want    string
	}{
		{"typing replaces", "2026-12-23", []tern.Key{k("f"), k("r"), k("i")}, "fri"},
		{"plus replaces", "2026-12-23", []tern.Key{k("+"), k("3"), k("d")}, "+3d"},
		{"paste replaces", "old title", []tern.Key{{Name: "paste", Text: "new"}}, "new"},
		{"backspace edits", "2026-12-23", []tern.Key{k("backspace"), k("4")}, "2026-12-24"},
		{"left keeps value", "abc", []tern.Key{k("left"), k("X")}, "abXc"},
		{"home keeps value", "abc", []tern.Key{k("home"), k("X")}, "Xabc"},
		{"ctrl+u clears", "abc", []tern.Key{ctrl("u"), k("z")}, "z"},
		{"only the first key replaces", "abc", []tern.Key{k("x"), k("y")}, "xy"},
		{"empty prompt appends", "", []tern.Key{k("a"), k("b")}, "ab"},
	}
	for _, tt := range tests {
		var got string
		m := newPrompt("t", "", tt.initial, false, func(s string) error { got = s; return nil })
		for _, key := range tt.keys {
			m.key(&app.Ctx{}, key)
		}
		m.key(&app.Ctx{}, k("enter"))
		if got != tt.want {
			t.Errorf("%s: got %q, want %q", tt.name, got, tt.want)
		}
	}
	// enter on an untouched prefilled prompt submits the value unchanged
	var got string
	m := newPrompt("t", "", "keep", false, func(s string) error { got = s; return nil })
	if !m.key(&app.Ctx{}, k("enter")) || got != "keep" {
		t.Fatalf("enter on the selected value: %q", got)
	}
}
