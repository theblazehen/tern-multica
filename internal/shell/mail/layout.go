package mail

import "github.com/theblazehen/tern-multica/internal/app"

// Layout math for the three panes. Everything here is pure so the tests pin it down: how wide the folder
// rail is at a width, whether it folds to icons, how the middle and reading panes share what is left,
// and which Size each pane hands its content.

// railMode is how the folder pane is drawn.
type railMode int

const (
	railFull  railMode = iota // labels, digit keycaps, the full ticket card (160+ cols)
	railSlim                  // labels only, a slimmer card (130-159 cols)
	railIcons                 // icons, the ticket's identifier and age (ctrl+b, or 100-129 cols)
)

func (m railMode) String() string { return [...]string{"full", "slim", "icons"}[m] }

// fold is the user's ctrl+b choice. Auto folds the rail to icons below wideAt and opens it above.
type fold int

const (
	foldAuto fold = iota
	foldIcons
	foldOpen
)

// Widths in cells (8 px cells). overhead is what the frame takes beside the rail and the page card:
// the gray frame's padding (6 px a side) and the gap between rail and card. frameCells is the split's
// hairline handle, padCells each pane's side padding (12 px a side).
const (
	wideAt     = 130 // app.Wide's lower bound: three panes with labelled folders from here
	fullAt     = 160 // the full rail (labels, keycaps, roomy ticket card) from here
	railMin    = 26  // the web panel is 280 px; 26 cells at 160 cols, growing to railMax on monitors
	railMax    = 32
	railSlimW  = 20
	railIconsW = 8
	overhead   = 3
	frameCells = 1
	padCells   = 3
	sideMin    = 90 // below this many cells for middle+reading the two stack (list over reading pane)
	minCols    = 20
	headRows   = 1 // the frame's padding above and below
	dockRows   = 2 // the legend footer
	paneHead   = 3 // the reading pane's page header (+ gap)
)

// railFor is the folder pane's mode and width for a pane of cols cells.
func railFor(cols int, f fold) (railMode, int) {
	switch {
	case f == foldIcons, f == foldAuto && cols < wideAt:
		return railIcons, railIconsW
	case cols < fullAt:
		return railSlim, railSlimW
	}
	// 26 cells at 160 cols (a laptop screen), growing a cell per 20 to 32 on monitors.
	return railFull, min(max(railMin+(cols-fullAt)/20, railMin), railMax)
}

// toggle is ctrl+b: fold what is open, open what is folded (auto included).
func (f fold) toggle(cols int) fold {
	if m, _ := railFor(cols, f); m == railIcons {
		return foldOpen
	}
	return foldIcons
}

// orient is how the middle and reading panes share the area beside the rail.
type orient int

const (
	sideBySide orient = iota // middle | reading
	stacked                  // middle over reading (a forced management mode in a narrow pane)
)

// geo is the decided geometry for one frame.
type geo struct {
	Rail      railMode
	RailCells int
	Area      int // cells right of the rail (middle + reading)
	Orient    orient
}

func geometry(cols int, f fold) geo {
	m, w := railFor(cols, f)
	area := max(cols-w-overhead, minCols)
	o := sideBySide
	if area < sideMin {
		o = stacked
	}
	return geo{Rail: m, RailCells: w, Area: area, Orient: o}
}

// Middle shares: the list is the narrower pane by default (an email client's message list), `|` swaps
// emphasis, `=` evens, a dragged handle wins until `|` or `=`.
const (
	baseShare = 0.38
	minShare  = 0.2
)

// arrange is the user's sizing of middle vs reading.
type arrange struct {
	swapped bool
	equal   bool
	custom  float64 // middle share from a dragged handle, 0 = none
}

func (a arrange) share() float64 {
	switch {
	case a.custom > 0:
		return a.custom
	case a.equal:
		return 0.5
	case a.swapped:
		return 1 - baseShare
	}
	return baseShare
}

func (a *arrange) swap() {
	if a.custom > 0 {
		a.custom = 1 - a.custom
		return
	}
	a.equal = false
	a.swapped = !a.swapped
}

func (a *arrange) equalise() { a.custom, a.equal = 0, true }

func (a *arrange) drag(share float64) {
	if share <= 0 || share >= 1 {
		return
	}
	a.custom = min(max(share, minShare), 1-minShare)
	a.equal = false
}

// listSizes are the Sizes of the middle list (Master, Compact: an email client's message list) and the
// reading pane for the area at this share. Stacked, both get the full width; rows split by share.
func listSizes(g geo, rows int, share float64) (mid, read app.Size) {
	rows = max(rows-headRows-dockRows, 8)
	if g.Orient == stacked {
		cols := max(g.Area-frameCells-padCells, minCols)
		mr := max(int(float64(rows)*share), 6)
		rr := max(rows-mr-paneHead, 6)
		return app.Size{Cols: cols, Rows: mr, Density: app.Compact, Master: true}, mk(cols, rr)
	}
	avail := g.Area - frameCells
	mc := int(float64(avail) * share)
	rc := avail - mc
	mid = app.Size{Cols: max(mc-padCells, minCols), Rows: rows, Density: app.Compact, Master: true}
	return mid, mk(max(rc-padCells, minCols), rows-paneHead)
}

// fullSize is the Size of a PaneFull view, which takes the whole area. In its own range (130+ cols) the
// shell is the Wide layout and says so; forced into a narrower pane it tells the truth.
func fullSize(g geo, cols, rows int) app.Size {
	c := max(g.Area-padCells, minCols)
	d := app.DensityFor(c)
	if cols >= wideAt {
		d = app.Wide
	}
	return app.Size{Cols: c, Rows: max(rows-headRows-dockRows, 8), Density: d}
}

func mk(cols, rows int) app.Size {
	return app.Size{Cols: cols, Rows: max(rows, 4), Density: app.DensityFor(cols)}
}

// shares is the split's Sizes in child order (middle first).
func shares(middle float64) []float64 { return []float64{middle, 1 - middle} }

// dragShare converts a split change event's value (each pane's share, in child order) to the middle share;
// ok is false for a malformed value.
func dragShare(v any) (float64, bool) {
	list, ok := v.([]any)
	if !ok || len(list) != 2 {
		return 0, false
	}
	var f [2]float64
	for i, x := range list {
		n, ok := x.(float64)
		if !ok || n < 0 {
			return 0, false
		}
		f[i] = n
	}
	if sum := f[0] + f[1]; sum > 0 {
		return f[0] / sum, true
	}
	return 0, false
}
