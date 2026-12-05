package adaptive

import (
	"slices"
	"testing"

	"github.com/stencil-hq/tern-sdk/go/tern"
)

func TestRingAndDigits(t *testing.T) {
	for _, tc := range []struct{ n, cur, prev, next int }{
		{13, 0, 12, 1}, {13, 12, 11, 0}, {13, 5, 4, 6}, {1, 0, 0, 0}, {0, 0, 0, 0},
	} {
		if p, n := ring(tc.n, tc.cur); p != tc.prev || n != tc.next {
			t.Errorf("ring(%d,%d) = %d,%d want %d,%d", tc.n, tc.cur, p, n, tc.prev, tc.next)
		}
	}
	for _, tc := range []struct {
		name string
		n    int
		want int
		ok   bool
	}{{"1", 13, 0, true}, {"9", 13, 8, true}, {"0", 13, 9, true}, {"0", 9, 9, false}, {"5", 4, 4, false}, {"a", 13, 0, false}, {"10", 13, 0, false}, {"", 13, 0, false}} {
		if got, ok := digitIndex(tc.name, tc.n); ok != tc.ok || ok && got != tc.want {
			t.Errorf("digitIndex(%q,%d) = %d,%v want %d,%v", tc.name, tc.n, got, ok, tc.want, tc.ok)
		}
	}
	// digitLabel is digitIndex's inverse over the ten keyed views, and "" past them.
	for i := range 12 {
		l := digitLabel(i)
		if i >= 10 {
			if l != "" {
				t.Errorf("digitLabel(%d) = %q want none", i, l)
			}
			continue
		}
		if got, ok := digitIndex(l, 12); !ok || got != i {
			t.Errorf("digitIndex(digitLabel(%d)=%q) = %d,%v", i, l, got, ok)
		}
	}
}

func TestPlace(t *testing.T) {
	ten := []int{10, 10, 10, 10, 10, 10, 10, 10, 10, 10}
	for _, tc := range []struct {
		name               string
		w                  []int
		budget, active, lo int
		wantLo, wantHi     int
		wantClip           bool
	}{
		{"all fit", ten, 100, 7, 0, 0, 10, false},
		{"start", ten, 50, 0, 0, 0, 5, true},
		{"inside the window: no scroll", ten, 50, 2, 0, 0, 5, true},
		{"last of the window: scroll one to keep a neighbour", ten, 50, 4, 0, 1, 6, true},
		{"jump far right: fills leftwards at the end", ten, 50, 9, 0, 5, 10, true},
		{"jump back left", ten, 50, 1, 5, 0, 5, true},
		{"only the active fits", []int{10, 60, 10}, 50, 1, 0, 1, 2, true},
		{"empty", nil, 50, 0, 0, 0, 0, false},
	} {
		lo, hi, clip := place(tc.w, tc.budget, tc.active, tc.lo)
		if lo != tc.wantLo || hi != tc.wantHi || clip != tc.wantClip {
			t.Errorf("%s: place = [%d,%d) %v want [%d,%d) %v", tc.name, lo, hi, clip, tc.wantLo, tc.wantHi, tc.wantClip)
		}
		if len(tc.w) > 0 && (tc.active < lo || tc.active >= hi) {
			t.Errorf("%s: active %d not in [%d,%d)", tc.name, tc.active, lo, hi)
		}
	}
}

// Stepping through every tab one at a time keeps the active tab visible and only ever scrolls by one.
func TestPlaceStepping(t *testing.T) {
	w := slices.Repeat([]int{9}, 12)
	var path []int
	for a := range 12 {
		path = append(path, a)
	}
	for a := 10; a >= 0; a-- {
		path = append(path, a)
	}
	lo := 0
	for _, a := range path {
		nlo, hi, _ := place(w, 40, a, lo)
		if a < nlo || a >= hi {
			t.Fatalf("active %d outside [%d,%d)", a, nlo, hi)
		}
		if d := nlo - lo; d < -1 || d > 1 {
			t.Fatalf("active %d scrolled from %d to %d", a, lo, nlo)
		}
		lo = nlo
	}
}

func TestFitNav(t *testing.T) {
	w := []int{50, 50, 50, 50, 50, 50}
	for _, tc := range []struct {
		name                string
		budget, active      int
		wantShown, wantOver []int
	}{
		{"everything fits", 300, 3, []int{0, 1, 2, 3, 4, 5}, nil},
		{"overflow in order", 250, 1, []int{0, 1, 2}, []int{3, 4, 5}}, // 250-80 = 170: three pills
		{"active beyond: takes the last place", 250, 5, []int{0, 1, 5}, []int{2, 3, 4}},
		{"active already shown", 250, 0, []int{0, 1, 2}, []int{3, 4, 5}},
		{"room for the active only", 140, 4, []int{4}, []int{0, 1, 2, 3, 5}}, // 140-80 = 60
	} {
		shown, over := fitNav(w, tc.budget, 80, tc.active)
		if !slices.Equal(shown, tc.wantShown) || !slices.Equal(over, tc.wantOver) {
			t.Errorf("%s: fitNav = %v | %v want %v | %v", tc.name, shown, over, tc.wantShown, tc.wantOver)
		}
	}
	// A wider active pill evicts as many as it needs.
	shown, over := fitNav([]int{40, 40, 40, 40, 90}, 160, 20, 4)
	if !slices.Equal(shown, []int{0, 4}) || !slices.Equal(over, []int{1, 2, 3}) {
		t.Errorf("wide active: %v | %v", shown, over)
	}
}

// The demo fixture's thirteen views with their badges, as the companion modes label them.
var demoViews = []struct{ id, title, badge string }{
	{"home", "Home", ""}, {"window", "This window", "NW-42"}, {"list", "Issues", ""}, {"board", "Board", ""},
	{"gantt", "Gantt", ""}, {"frontier", "Frontier", "6"}, {"mine", "My issues", ""}, {"inbox", "Inbox", "11"},
	{"projects", "Projects", "21"}, {"views", "Views", ""}, {"chat", "Chat", "2"}, {"autopilots", "Autopilots", "3"},
	{"agents", "Agents", ""},
}

// What the estimates decide at the real geometries (headless 8 px cells): the 430 px column (54 cells)
// shows a usable window of the switcher; an 865 px window (108 cells) shows most pills inline with the
// rest under More; tablet-wide companions (160 cells) and monitors show everything.
func TestCompanionFits(t *testing.T) {
	seg := make([]int, len(demoViews))
	pills := make([]int, len(demoViews))
	for i, v := range demoViews {
		badge := v.badge
		if v.id == "window" {
			badge = "" // countBadge: the pill/bar shows the pin
		}
		seg[i] = segWidth(shortLabel(v.id, v.title), badge)
		pills[i] = pillWidth(v.title, badge)
	}
	lo, hi, clip := place(seg, budget(54)-segFramePx, 2, 0)
	if !clip || hi-lo < 4 || hi-lo > 6 {
		t.Errorf("430 px switcher shows [%d,%d) of %d (clipped %v), want 4-6 tabs", lo, hi, len(seg), clip)
	}
	shown, over := fitNav(pills, budget(108)-actsPx, morePx, 2)
	if len(shown) < 6 || len(over) == 0 {
		t.Errorf("865 px nav: %d inline, %d under More; want ≥6 inline and some under More", len(shown), len(over))
	}
	if _, over := fitNav(pills, budget(200)-actsPx, morePx, 2); len(over) != 0 {
		t.Errorf("a 1600 px companion still overflows %d pills", len(over))
	}
	// Short labels are one word of at most six letters.
	for _, v := range demoViews {
		if l := shortLabel(v.id, v.title); len([]rune(l)) > 6 {
			t.Errorf("short label %q too long", l)
		}
	}
	if got := shortLabel("custom", "Somethingelse"); got != "Someth" {
		t.Errorf("fallback short label %q", got)
	}
}

func TestMenuKeys(t *testing.T) {
	key := func(name string, shift bool) tern.Key { return tern.Key{Name: name, Shift: shift} }
	m := menu{}
	if got, used := m.key(key("]", false), 13, 12); got != 0 || !used {
		t.Errorf("] from the last view = %d,%v want 0 (wraps)", got, used)
	}
	if got, used := m.key(key("[", false), 13, 0); got != 12 || !used {
		t.Errorf("[ from the first view = %d,%v want 12", got, used)
	}
	if got, used := m.key(key("0", false), 13, 0); got != 9 || !used {
		t.Errorf("0 = %d,%v want view 10", got, used)
	}
	if _, used := m.key(key("j", false), 13, 0); used {
		t.Error("j with the menu closed belongs to the view")
	}
	if _, used := m.key(tern.Key{Name: "b", Ctrl: true}, 13, 0); used {
		t.Error("ctrl keys with the menu closed belong to the view")
	}
	m.key(key("V", false), 13, 4)
	if !m.sheet || m.cursor != 4 {
		t.Fatalf("⇧V opens the menu on the active view: %+v", m)
	}
	m.key(key("j", false), 13, 4)
	m.key(key("j", false), 13, 4)
	m.key(key("k", false), 13, 4)
	if m.cursor != 5 {
		t.Errorf("cursor %d want 5", m.cursor)
	}
	m.key(key("g", true), 13, 4)
	if m.cursor != 12 {
		t.Errorf("G moves to the end, cursor %d", m.cursor)
	}
	if _, used := m.key(key("x", false), 13, 4); !used || !m.sheet {
		t.Error("the open menu is modal: it swallows other keys and stays open")
	}
	if _, used := m.key(tern.Key{Name: "c", Ctrl: true}, 13, 4); used {
		t.Error("ctrl-c quits even with the menu open")
	}
	if got, used := m.key(key("enter", false), 13, 4); got != 12 || !used || m.sheet {
		t.Errorf("enter opens the cursor's view and closes: %d,%v,%v", got, used, m.sheet)
	}
	m.key(key("v", true), 13, 3)
	if got, _ := m.key(key("escape", false), 13, 3); got != -1 || m.sheet {
		t.Errorf("esc closes without moving: %d %v", got, m.sheet)
	}
	m.key(key("V", false), 13, 3)
	if got, _ := m.key(key("2", false), 13, 3); got != 1 || m.sheet {
		t.Errorf("a digit in the menu jumps and closes: %d %v", got, m.sheet)
	}
	if sheetMove(0, 13, -1) != 0 || sheetMove(12, 13, 1) != 12 || sheetMove(3, 0, 1) != 0 {
		t.Error("sheetMove clamps")
	}
}
