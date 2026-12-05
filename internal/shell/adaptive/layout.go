package adaptive

import (
	"math"
	"slices"
	"strings"
)

// Layout math for the companion modes. Everything here is pure so the tests pin it down.
//
// Tern lays out its own kinds and reports no pixel widths, so the shell estimates them to decide what it
// sends: which tabs of the compact segmented switcher, which pills of the companion nav before "More".
// Labels are a sans face of fixed px size while Size.Cols counts terminal cells, and the shell is not
// told the cell's px width, so the budget assumes 7.5 px: a 13 px bitmap font's cells are about 7 px
// (the budget then reads ~7% wide, absorbed by the rune widths below, which round up by about as much),
// a common 8 px cell leaves ~6% unused.
const (
	cellPx = 7.5 // assumed terminal cell width
	edgePx = 20  // what the main region keeps on both sides
	// paneCells is what the page card's frame and padding (1 px + 12 px each side) take from a view.
	paneCells = 3

	segPadPx   = 23 // a segmented tab's padding (10 px a side) and rounding ("Members" measured 74 px)
	segFramePx = 8  // the segmented control's own padding (3 px a side) and rounding
	pillPadPx  = 25 // a nav pill's padding (11 px a side) and the 2 px gap ("Board" measured 78 + 2 px)
	pillIconPx = 22 // a nav pill's 16 px icon and its gap
	countPadPx = 18 // a nav pill's count pill padding and gap ("Home 18" measured 106 + 2 px)
	morePx     = 92 // the "More" pill with its chevron (measured 89 + 2 px)
)

// runePx is a sans 12 px rune's width, fitted to tabs measured on Tern 0.9.26 ("Window" 65 px, "Mine"
// 47 px, "Inbox 11" 63 px with the padding).
func runePx(r rune) float64 {
	switch {
	case r == 'W' || r == 'M':
		return 10
	case r == 'm' || r == 'w':
		return 8.5
	case r == ' ' || strings.ContainsRune("ijlrtfI.,:;'-·|!", r):
		return 3.4
	case r >= '0' && r <= '9':
		return 6.5
	case r >= 'A' && r <= 'Z':
		return 7.5
	case r >= 'a' && r <= 'z':
		return 6
	}
	return 8
}

// textPx estimates the width of s set in a sans face of size px, rounded up.
func textPx(s string, size float64) int {
	px := 0.0
	for _, r := range s {
		px += runePx(r)
	}
	return int(math.Ceil(px * size / 12))
}

// budget is the width in px a row of the companion chrome has in a pane of cols cells.
func budget(cols int) int { return int(float64(cols)*cellPx) - edgePx }

// shortLabels are the compact switcher's labels: one word, at most six letters. Unknown ids fall back to
// their title cut to six runes.
var shortLabels = map[string]string{
	"home": "Home", "window": "Window", "list": "Issues", "board": "Board", "gantt": "Gantt", "frontier": "Front",
	"mine": "Mine", "inbox": "Inbox", "projects": "Proj", "views": "Views", "chat": "Chat",
	"autopilots": "Auto", "agents": "Agents",
}

// shortLabel is a view's compact switcher label.
func shortLabel(id, title string) string {
	if l := shortLabels[id]; l != "" {
		return l
	}
	r := []rune(title)
	return string(r[:min(len(r), 6)])
}

// segWidth estimates a segmented tab's width (12.5 px medium label, badge after a space).
func segWidth(label, badge string) int {
	if badge != "" {
		label += " " + badge
	}
	return textPx(label, 12.5) + segPadPx
}

// pillWidth estimates a nav pill's width (13 px medium label, 16 px icon, count pill in 11 px).
func pillWidth(label, count string) int {
	w := textPx(label, 13) + pillPadPx + pillIconPx
	if count != "" {
		w += textPx(count, 11) + countPadPx
	}
	return w
}

// place picks the visible window [lo, hi) of tabs with widths w inside budget so the active tab is always
// shown. It scrolls minimally from the previous lo (a calm switcher: stepping inside the window does not
// move it), keeps one neighbour visible past the active tab where something is hidden that way, and
// fills leftwards when the window reaches the end so no space is wasted. clipped reports that some tabs
// are left out.
func place(w []int, budget, active, lo int) (newLo, hi int, clipped bool) {
	n := len(w)
	if n == 0 {
		return 0, 0, false
	}
	active = min(max(active, 0), n-1)
	if sum(w, 0, n) <= budget {
		return 0, n, false
	}
	fits := func(a, b int) bool { return a >= 0 && b <= n && a < b && sum(w, a, b) <= budget }
	extend := func(a int) int { // the furthest end from a
		b := a + 1
		for b < n && fits(a, b+1) {
			b++
		}
		return b
	}
	lo = min(max(lo, 0), n-1)
	// shows reports whether the window from a shows the active tab and, with context, also a neighbour on
	// each side that still hides tabs.
	shows := func(a int, context bool) bool {
		b := extend(a)
		if active < a || active >= b {
			return false
		}
		if context && a > 0 && active == a && fits(a-1, active+1) {
			return false
		}
		if context && b < n && active == b-1 && fits(active, b+1) {
			return false
		}
		return true
	}
	// nearest scrolls the least distance: windows starting nearest the old lo first.
	nearest := func(context bool) int {
		for d := range n {
			for _, a := range []int{lo - d, lo + d} {
				if a >= 0 && a < n && shows(a, context) {
					return a
				}
			}
		}
		return -1
	}
	if !shows(lo, true) {
		if lo = nearest(true); lo < 0 {
			if lo = nearest(false); lo < 0 { // nothing but the active tab fits
				lo = active
			}
		}
	}
	hi = extend(lo)
	for lo > 0 && fits(lo-1, hi) && hi == n { // at the end: fill leftwards
		lo--
	}
	return lo, hi, true
}

func sum(w []int, a, b int) int {
	s := 0
	for _, x := range w[a:b] {
		s += x
	}
	return s
}

// fitNav splits the nav pills with widths w into those shown inline and those under "More" (more px
// wide) for a row of budget px: everything inline when it fits; otherwise pills in order while they fit,
// and the active pill always inline (it takes the place of the last ones that no longer fit beside it).
// Both lists keep the navigation order.
func fitNav(w []int, budget, more, active int) (shown, over []int) {
	n := len(w)
	if sum(w, 0, n) <= budget {
		shown = make([]int, n)
		for i := range shown {
			shown[i] = i
		}
		return shown, nil
	}
	room := budget - more
	used := 0
	for i := 0; i < n && used+w[i] <= room; i++ {
		shown = append(shown, i)
		used += w[i]
	}
	if active >= 0 && active < n && !slices.Contains(shown, active) {
		for len(shown) > 0 && used+w[active] > room {
			used -= w[shown[len(shown)-1]]
			shown = shown[:len(shown)-1]
		}
		shown = append(shown, active)
	}
	for i := range n {
		if !slices.Contains(shown, i) {
			over = append(over, i)
		}
	}
	return shown, over
}

// sheetMove moves the views sheet's cursor by delta, clamped to [0,n).
func sheetMove(cur, n, delta int) int {
	if n == 0 {
		return 0
	}
	return min(max(cur+delta, 0), n-1)
}
