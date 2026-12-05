package mail

import (
	"slices"
	"testing"
	"time"

	"github.com/stencil-hq/tern-sdk/go/tern"

	"github.com/theblazehen/tern-multica/internal/app"
	"github.com/theblazehen/tern-multica/internal/domain"
)

func TestRailFor(t *testing.T) {
	for _, tc := range []struct {
		cols  int
		fold  fold
		mode  railMode
		width int
	}{
		{100, foldAuto, railIcons, railIconsW}, // 100-129: icons automatically
		{129, foldAuto, railIcons, railIconsW},
		{130, foldAuto, railSlim, railSlimW}, // 130-159 slim
		{159, foldAuto, railSlim, railSlimW},
		{160, foldAuto, railFull, 26}, // 1280x800 tablet: about the web panel's 208-280 px
		{200, foldAuto, railFull, 28},
		{320, foldAuto, railFull, railMax}, // monitors cap at 32
		{320, foldIcons, railIcons, railIconsW},
		{110, foldOpen, railSlim, railSlimW}, // unfolded on purpose below 130
	} {
		m, w := railFor(tc.cols, tc.fold)
		if m != tc.mode || w != tc.width {
			t.Errorf("railFor(%d,%v) = %v %d, want %v %d", tc.cols, tc.fold, m, w, tc.mode, tc.width)
		}
	}
}

func TestFoldToggle(t *testing.T) {
	// ctrl+b flips what is drawn: folded at 110 (auto) opens, open at 160 folds, and back.
	if got := foldAuto.toggle(110); got != foldOpen {
		t.Errorf("auto at 110 should open, got %v", got)
	}
	if got := foldAuto.toggle(160); got != foldIcons {
		t.Errorf("auto at 160 should fold, got %v", got)
	}
	if got := foldIcons.toggle(160); got != foldOpen {
		t.Errorf("icons should open, got %v", got)
	}
}

func TestGeometryAndSizes(t *testing.T) {
	for _, tc := range []struct {
		cols    int
		orient  orient
		midD    app.Density
		readMin int
	}{
		{160, sideBySide, app.Compact, 60}, // 1280x800 tablet: list + a Normal reading pane
		{320, sideBySide, app.Compact, 150},
		{120, sideBySide, app.Compact, 50}, // forced management in a 966 px window: icons rail, still side by side
		{90, stacked, app.Compact, 60},     // a narrow forced pane stacks the reading pane under the list
	} {
		g := geometry(tc.cols, foldAuto)
		if g.Orient != tc.orient {
			t.Errorf("%d cols: orient %v want %v", tc.cols, g.Orient, tc.orient)
		}
		mid, read := listSizes(g, 50, baseShare)
		if !mid.Master || mid.Density != tc.midD {
			t.Errorf("%d cols: middle %+v must be a Master Compact list", tc.cols, mid)
		}
		if read.Master || read.Cols < tc.readMin {
			t.Errorf("%d cols: reading pane %+v, want at least %d cols", tc.cols, read, tc.readMin)
		}
		if g.Orient == sideBySide && mid.Cols+read.Cols+2*padCells+frameCells != g.Area {
			t.Errorf("%d cols: panes %d+%d do not add up to the area %d", tc.cols, mid.Cols, read.Cols, g.Area)
		}
		if g.Orient == sideBySide && mid.Cols >= read.Cols {
			t.Errorf("%d cols: the list (%d) should be narrower than the reading pane (%d) by default", tc.cols, mid.Cols, read.Cols)
		}
	}
	// The rail, the area and the frame's overhead are the whole pane.
	for _, cols := range []int{130, 160, 200, 320} {
		if g := geometry(cols, foldAuto); g.RailCells+g.Area+overhead != cols {
			t.Errorf("%d cols: rail %d + area %d + overhead %d", cols, g.RailCells, g.Area, overhead)
		}
	}
	// A full view takes the whole area; Wide in the shell's own range, the truth when forced narrower.
	if s := fullSize(geometry(160, foldAuto), 160, 50); s.Density != app.Wide || s.Master {
		t.Errorf("full view at 160: %+v", s)
	}
	if s := fullSize(geometry(110, foldAuto), 110, 50); s.Density != app.Normal {
		t.Errorf("full view forced at 110: %+v", s)
	}
}

func TestArrange(t *testing.T) {
	var a arrange
	if a.share() != baseShare {
		t.Fatalf("default share %v", a.share())
	}
	a.swap()
	if a.share() != 1-baseShare {
		t.Errorf("swapped share %v", a.share())
	}
	a.equalise()
	if a.share() != 0.5 {
		t.Errorf("equal share %v", a.share())
	}
	a.drag(0.05)
	if a.share() != minShare {
		t.Errorf("drag clamps to %v, got %v", minShare, a.share())
	}
	a.swap()
	if a.share() != 1-minShare {
		t.Errorf("swap mirrors a dragged share, got %v", a.share())
	}
	if m, ok := dragShare([]any{30.0, 70.0}); !ok || m != 0.3 {
		t.Errorf("dragShare = %v %v", m, ok)
	}
	if _, ok := dragShare([]any{"x", 1.0}); ok {
		t.Error("malformed change accepted")
	}
}

func TestBuildFolders(t *testing.T) {
	reg := []string{"window", "list", "board", "gantt", "frontier", "mine", "inbox", "projects", "views", "chat", "autopilots", "agents", "home", "search2"}
	titles := map[string]string{"list": "Issues", "mine": "My issues", "home": "Home", "views": "Views", "search2": "Search"}
	saved := []domain.IssueView{{ID: "b", Name: "beta"}, {ID: "a", Name: "Alpha", ScopeType: "my"}}
	fs := buildFolders(reg, titles, saved, func(id string) string { return "view:" + id })
	var ids []string
	for _, f := range fs {
		ids = append(ids, f.ID)
	}
	want := []string{"home", "list", "mine", "board", "gantt", "frontier", "projects", "views", "saved:a", "saved:b", "pins", "inbox", "chat", "autopilots", "agents", "search2"}
	if !slices.Equal(ids, want) {
		t.Fatalf("folders\n got %v\nwant %v", ids, want)
	}
	byID := map[string]folder{}
	for _, f := range fs {
		byID[f.ID] = f
	}
	if f := byID["pins"]; f.View != "views" || f.Label != "Pins" {
		t.Errorf("pins should open the views directory's tab: %+v", f)
	}
	if f := byID["saved:a"]; !f.Sub || f.View != "mine" || f.Ref != "view:a" {
		t.Errorf("a personal saved view targets My issues: %+v", f)
	}
	if f := byID["search2"]; f.Group != "More" {
		t.Errorf("unknown views land in More: %+v", f)
	}
	if len(topLevel(fs)) != len(fs)-2 {
		t.Errorf("saved views are not top level")
	}
	// No home view registered (the HomeView author may not have landed): the folders still work.
	fs = buildFolders([]string{"window", "list"}, map[string]string{"list": "Issues"}, nil, nil)
	if len(fs) != 1 || fs[0].ID != "list" {
		t.Errorf("minimal registry: %+v", fs)
	}
}

// TestRailFit pins the short-pane compression: the measured panes (rows × 16 px) of a 1280x800 tablet (46 rows),
// 1440x900 (52) and a monitor (86) with the web sidebar's 13 folders in 5 sections, with and without
// four saved views.
func TestRailFit(t *testing.T) {
	reg := []string{"home", "list", "mine", "board", "gantt", "frontier", "projects", "views", "inbox", "chat", "autopilots", "agents"}
	saved := []domain.IssueView{{ID: "a", Name: "A"}, {ID: "b", Name: "B"}, {ID: "c", Name: "C"}, {ID: "d", Name: "D"}}
	ref := func(id string) string { return "view:" + id }
	for _, tc := range []struct {
		name  string
		rows  int
		saved []domain.IssueView
		want  railDensity
	}{
		{"tablet, no saved views", 46, nil, railTight},
		{"tablet, saved views", 46, saved, railFolded},
		{"1440x900, saved views", 52, saved, railTight},
		{"monitor", 86, saved, railRoomy},
		{"tiny pane: tight even without saved views to fold", 20, nil, railTight},
	} {
		fs := buildFolders(reg, nil, tc.saved, ref)
		sections, rows, nsaved := railCounts(fs)
		if sections != 5 || rows != 13 || nsaved != len(tc.saved) {
			t.Fatalf("%s: counts %d %d %d", tc.name, sections, rows, nsaved)
		}
		if got := railFit(app.Size{Rows: tc.rows}.PxH(), sections, rows, nsaved); got != tc.want {
			t.Errorf("%s: density %v, want %v", tc.name, got, tc.want)
		}
	}
	fs := buildFolders(reg, nil, saved, ref)
	vis, n := foldSaved(fs, "saved:c")
	var subs []string
	for _, f := range vis {
		if f.Sub {
			subs = append(subs, f.ID)
		}
	}
	if n != 4 || !slices.Equal(subs, []string{"saved:c"}) || len(vis) != 14 {
		t.Errorf("folding keeps only the active saved view: n=%d subs=%v len=%d", n, subs, len(vis))
	}
	if vis, _ := foldSaved(fs, "list"); len(vis) != 13 {
		t.Errorf("folded with no saved view active: %d folders", len(vis))
	}
}

func TestActiveFolder(t *testing.T) {
	fs := buildFolders([]string{"list", "mine", "views", "board"}, nil, []domain.IssueView{{ID: "x", Name: "X"}}, func(id string) string { return "view:" + id })
	for _, tc := range []struct {
		active, saved string
		pins          bool
		want          string
	}{
		{"list", "", false, "list"},
		{"list", "saved:x", false, "saved:x"}, // the saved view is applied to the list
		{"board", "saved:x", false, "board"},  // navigation moved on
		{"views", "", true, "pins"},
		{"views", "", false, "views"},
		{"window", "", false, ""}, // the ticket card is the window's entry
	} {
		if got := activeFolder(fs, tc.active, tc.saved, tc.pins); got != tc.want {
			t.Errorf("activeFolder(%s,%s,%v) = %q want %q", tc.active, tc.saved, tc.pins, got, tc.want)
		}
	}
	if i := stepFolder(fs, "list", -1); i != 0 {
		t.Errorf("stepping before the first folder clamps, got %d", i)
	}
	if i := stepFolder(fs, "nope", 1); i != 0 {
		t.Errorf("unknown cur starts at the first folder, got %d", i)
	}
}

func key(name string) tern.Key { return tern.Key{Name: name, Text: name} }

func TestDecide(t *testing.T) {
	list := facts{focus: paneMiddle, listDetail: true, selected: true, folders: 12}
	board := facts{focus: paneMiddle, folders: 12, claimsH: true, claimsL: true}
	folders := facts{focus: paneFolders, listDetail: true, folders: 12}
	reading := facts{focus: paneReading, listDetail: true, selected: true, claimsL: true}
	for _, tc := range []struct {
		name string
		f    facts
		k    tern.Key
		want decision
	}{
		{"tab cycles to reading", list, key("tab"), decision{act: actFocus, to: paneReading}},
		{"tab wraps to folders", reading, key("tab"), decision{act: actFocus, to: paneFolders}},
		{"shift-tab back", list, tern.Key{Name: "tab", Shift: true}, decision{act: actFocus, to: paneFolders}},
		{"full view has two panes", board, key("tab"), decision{act: actFocus, to: paneFolders}},
		{"l to reading", list, key("l"), decision{act: actFocus, to: paneReading}},
		{"h to folders", list, key("h"), decision{act: actFocus, to: paneMiddle - 1}},
		{"board keeps h", board, key("h"), decision{}},
		{"board keeps l", board, key("l"), decision{}},
		{"enter reads", list, key("enter"), decision{act: actOpen}},
		{"enter without selection is the view's", facts{focus: paneMiddle, listDetail: true}, key("enter"), decision{}},
		{"enter on a full view is the view's", board, key("enter"), decision{}},
		{"esc leaves reading", reading, key("escape"), decision{act: actFocus, to: paneMiddle}},
		{"h leaves reading", reading, key("h"), decision{act: actFocus, to: paneMiddle}},
		{"l in reading is the panel's labels", reading, key("l"), decision{}},
		{"j in reading is the panel's", reading, key("j"), decision{}},
		{"j steps folders", folders, key("j"), decision{act: actStep, n: 1}},
		{"up steps folders", folders, key("up"), decision{act: actStep, n: -1}},
		{"digit jumps", folders, key("3"), decision{act: actJump, n: 2}},
		{"digit past the folders is swallowed", facts{focus: paneFolders, folders: 2}, key("5"), decision{act: actSwallow}},
		{"digit in the list is the view's", list, key("3"), decision{}},
		{"enter in folders goes to the list", folders, key("enter"), decision{act: actFocus, to: paneMiddle}},
		{"x in folders is swallowed", folders, key("x"), decision{act: actSwallow}},
		{"q in folders quits", folders, key("q"), decision{}},
		{"] steps anywhere", reading, key("]"), decision{act: actStep, n: 1}},
		{"ctrl+b folds", list, tern.Key{Name: "b", Ctrl: true}, decision{act: actFold}},
		{"ctrl+x is not ours", list, tern.Key{Name: "x", Ctrl: true}, decision{}},
		{"| swaps widths", list, key("|"), decision{act: actSwap}},
		{"| on a full view is the view's", board, key("|"), decision{}},
		{"= evens", list, key("="), decision{act: actEqual}},
	} {
		if got := decide(tc.f, tc.k); got != tc.want {
			t.Errorf("%s: got %+v want %+v", tc.name, got, tc.want)
		}
	}
}

func TestClaimsAndHints(t *testing.T) {
	h, l, eq := claims([]app.Hint{{Keys: "h/l", What: "column"}, {Keys: "j k"}, {Keys: "="}})
	if !h || !l || !eq {
		t.Errorf("claims = %v %v %v", h, l, eq)
	}
	if h, l, _ := claims([]app.Hint{{Keys: "⇧H"}, {Keys: "ctrl+h"}, {Keys: "help"}}); h || l {
		t.Error("only whole tokens or key clusters claim a key")
	}
	if h, l, _ := claims([]app.Hint{{Keys: "hjkl", What: "cards"}}); !h || !l {
		t.Error("the board's hjkl cluster keeps h and l")
	}
	if clampPane(paneReading, false) != paneMiddle || clampPane(paneReading, true) != paneReading {
		t.Error("the reading pane exists only beside a list")
	}
	// The legend offers what decide takes: enter reads only with a selection in a list.
	has := func(hs []app.Hint, keys string) bool {
		return slices.ContainsFunc(hs, func(x app.Hint) bool { return x.Keys == keys })
	}
	if !has(shellHints(facts{focus: paneMiddle, listDetail: true, selected: true}, railFull), "enter") {
		t.Error("list with a selection should offer enter")
	}
	if has(shellHints(facts{focus: paneMiddle}, railFull), "|") {
		t.Error("a full view has no widths to swap")
	}
	if !has(shellHints(facts{focus: paneFolders}, railFull), "1-9") {
		t.Error("focused folders offer the digits")
	}
}

func TestReader(t *testing.T) {
	t0 := time.Unix(0, 0)
	var r reader
	if id, pin := r.want("NW-42"); id != "NW-42" || !pin {
		t.Fatalf("nothing selected shows the pin, got %q %v", id, pin)
	}
	if r.observe("NW-1", t0) {
		t.Error("the first selection opens at once")
	}
	if id, _ := r.want("NW-42"); id != "NW-1" {
		t.Errorf("want NW-1, got %s", id)
	}
	if !r.observe("NW-2", t0.Add(10*time.Millisecond)) {
		t.Error("a quick move waits")
	}
	if id, _ := r.want(""); id != "NW-1" {
		t.Errorf("still NW-1 while the cursor moves, got %s", id)
	}
	r.observe("NW-3", t0.Add(50*time.Millisecond)) // held j: every step restarts the wait
	if r.observe("NW-3", t0.Add(150*time.Millisecond)) == false {
		t.Error("100 ms after the last move it still waits")
	}
	if r.observe("NW-3", t0.Add(210*time.Millisecond)) {
		t.Error("rested 160 ms: settled")
	}
	if id, _ := r.want(""); id != "NW-3" {
		t.Errorf("settled on NW-3, got %s", id)
	}
	r.showPin()
	if id, pin := r.want("NW-42"); id != "NW-42" || !pin {
		t.Errorf("the card shows the pin, got %s", id)
	}
	r.observe("NW-3", t0.Add(300*time.Millisecond))
	if id, _ := r.want("NW-42"); id != "NW-42" {
		t.Error("the pin stays until the selection moves")
	}
	r.observe("NW-4", t0.Add(400*time.Millisecond))
	if _, pin := r.want("NW-42"); pin {
		t.Error("moving the selection follows it again")
	}
	r.force("NW-9", t0.Add(410*time.Millisecond))
	if id, _ := r.want(""); id != "NW-9" {
		t.Errorf("enter opens at once, got %s", id)
	}
}

// paned is a view that asks for a reading pane.
type paned struct{ fake }

func (paned) Layout() app.PaneLayout { return app.PaneListDetail }

type fake struct{ id string }

func (f fake) ID() string                             { return f.id }
func (f fake) Title() string                          { return f.id }
func (fake) Badge(*app.Ctx) string                    { return "" }
func (fake) Render(*app.Ctx, app.Size) []tern.Element { return nil }
func (fake) Overlay(*app.Ctx, app.Size) tern.Element  { return nil }
func (fake) Hints(*app.Ctx) []app.Hint                { return nil }
func (fake) Key(*app.Ctx, tern.Key) bool              { return false }
func (fake) Capturing() bool                          { return false }
func (fake) Open(*app.Ctx, string) bool               { return false }

func TestPaneRouting(t *testing.T) {
	if !isListDetail(paned{fake{"list"}}) {
		t.Error("a PaneListDetail view gets the reading pane")
	}
	if isListDetail(fake{"board"}) || isListDetail(nil) {
		t.Error("views without Layout are full")
	}
}
