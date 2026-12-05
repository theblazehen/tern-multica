package home

import "github.com/theblazehen/tern-multica/internal/app"

// tileIDs is Home's tile order (also the tab order): this window first, then what waits on you, then
// the agent's work, then the general workspace.
var tileIDs = []string{"window", "needs", "progress", "inbox", "chat", "running", "autopilots", "projects", "recent"}

// tileView is the view each tile opens (its head, enter on the head) and opens its rows in.
var tileView = map[string]string{"window": "window", "needs": "mine", "progress": "board", "inbox": "inbox", "chat": "chat",
	"running": "agents", "autopilots": "autopilots", "projects": "projects", "recent": "list"}

// viewTitle names the target views in the tiles' open buttons and the legend (Home cannot read the
// registry; these are the views' own titles).
var viewTitle = map[string]string{"window": "This window", "mine": "My issues", "board": "Board", "inbox": "Inbox", "chat": "Chat",
	"agents": "Agents", "autopilots": "Autopilots", "projects": "Projects", "list": "Issues"}

// minTileCols is the narrowest a tile may get before Home drops a column: below it a row's title
// and its right-hand facts (status, age) no longer share a line.
const minTileCols = 40

// tileGap is the horizontal room (cells) between two tiles plus a tile's own ring and padding.
const tileGap = 4

// gridCols is how many tile columns Home lays out: at most 1 at Compact, 2 at Normal, 3 at Wide, and
// fewer when the width the shell gives is too narrow for them (a Wide pane inside a three-pane shell,
// a Master middle column): the tiles flow in the given width, not the window's.
func gridCols(sz app.Size) int {
	most := 3
	switch sz.Density {
	case app.Compact:
		most = 1
	case app.Normal:
		most = 2
	}
	if sz.Cols <= 0 {
		return most
	}
	return min(most, max(1, (sz.Cols+tileGap)/(minTileCols+tileGap)))
}

// tileCols is the width in cells one tile gets when cols are split into n columns.
func tileCols(cols, n int) int {
	n = max(n, 1)
	w := (cols - tileGap*(n-1)) / n
	return max(w-tileGap, 20)
}

// bands lays the tiles out row-major in n columns. When the tiles after "This window" fill whole rows
// (one column; two columns: 8 tiles) the window gets a band of its own, full width, at the top; when
// they do not (three columns) it is the first tile of a 3x3 grid. Either way it comes first.
func bands(ids []string, n int) [][]string {
	n = max(n, 1)
	var out [][]string
	rest := ids
	if len(ids) > 0 && ids[0] == "window" && (len(ids)-1)%n == 0 {
		out = append(out, ids[:1])
		rest = ids[1:]
	}
	for i := 0; i < len(rest); i += n {
		out = append(out, rest[i:min(i+n, len(rest))])
	}
	return out
}

// bandOf is the band and column of a tile, (-1, -1) when it is not laid out.
func bandOf(bs [][]string, id string) (band, col int) {
	for b, row := range bs {
		for c, x := range row {
			if x == id {
				return b, c
			}
		}
	}
	return -1, -1
}

// Vertical budget, in Size.Rows units (terminal cells, about 17.4 css px at 1280x800
// and 865x1440): a tile row is the web's 32 px list row, about 1.85 of them; an open band also spends
// about 4.8 on its card head (36 px), padding, "+N more" foot and the gap; a folded tile's head (head
// row, padding, gap) about 3.4. The shell's head, tabs and legend plus Home's own head take about 11;
// the stats strip of number tiles 6 more (11 at Compact, where it is 2x2). A window band of its own
// costs about 15 open (the window view's ticket card: ident, title, status, latest comment and run)
// and 4.5 folded to one line.
const (
	lineRows   = 1.85
	bandChrome = 4.8
	foldHead   = 3.4
	baseChrome = 11.0
	winOpen    = 15.0
	winFolded  = 4.5
)

// fit is how Home spends the pane's height.
type fit struct {
	open    int  // item rows in an open tile
	folded  int  // item rows in a folded tile (one outside the focused band); -1: nothing is folded
	stats   bool // the stats strip shows (folded tile heads carry the same counts when it does not)
	winFold bool // a window band of its own shows one line instead of the summary
}

// fitRows decides how much each tile shows so Home never needs scrolling to reach the focused tile.
// bands counts the grid bands; ownWin says the window has a band of its own on top (not counted):
//   - all open: every band fits with at least 3 rows per tile (a tall window, a monitor);
//   - folded: only the focused band is open, every other tile shows its head and top 2 rows while the
//     focused band keeps 4 (laptop screen), else its top row (Compact always folds: eight stacked tiles never
//     fit open);
//   - then the same with the window's own band folded to one line;
//   - tight: a strip under the agent; other tiles fold to their head row and the stats strip goes.
func fitRows(d app.Density, rows, bands int, ownWin bool) fit {
	bands = max(bands, 1)
	stats := 6.0
	if d == app.Compact {
		stats = 11
	}
	if rows <= 0 { // no estimate
		if d == app.Compact {
			return fit{open: 5, folded: 1, stats: true}
		}
		return fit{open: 5, folded: -1, stats: true}
	}
	open := func(folded, avail float64) int {
		return int((avail - float64(bands-1)*(foldHead+folded*lineRows) - bandChrome) / lineRows)
	}
	for _, winFold := range []bool{false, true} {
		win := 0.0
		if ownWin {
			win = winOpen
			if winFold {
				win = winFolded
			}
		}
		avail := float64(rows) - baseChrome - stats - win
		if d != app.Compact {
			hi := 8
			if d == app.Wide {
				hi = 16 // a monitor: tall tiles beat empty space
			}
			if n := int((avail/float64(bands) - bandChrome) / lineRows); n >= 3 {
				return fit{open: min(n, hi), folded: -1, stats: true, winFold: winFold}
			}
		}
		if n := open(2, avail); n >= 4 {
			return fit{open: min(n, 8), folded: 2, stats: true, winFold: winFold}
		}
		if n := open(1, avail); n >= 3 {
			return fit{open: min(n, 8), folded: 1, stats: true, winFold: winFold}
		}
	}
	// Tight: one row of margin, since a strip's height estimate is the least reliable.
	win := 0.0
	if ownWin {
		win = winFolded
	}
	return fit{open: min(max(open(0, float64(rows)-baseChrome-win)-1, 2), 8), folded: 0, stats: false, winFold: ownWin}
}

// step moves the tile focus one tile through the reading order (left/right, tab), wrapping when wrap.
func step(ids []string, cur string, delta int, wrap bool) string {
	i := max(indexOf(ids, cur), 0)
	n := len(ids)
	if n == 0 {
		return cur
	}
	j := i + delta
	switch {
	case wrap:
		j = ((j % n) + n) % n
	default:
		j = min(max(j, 0), n-1)
	}
	return ids[j]
}

// vertical moves the tile focus one band up (-1) or down (+1), keeping the column (clamped to the
// shorter band); it reports false at the top/bottom edge.
func vertical(bs [][]string, cur string, delta int) (string, bool) {
	b, c := bandOf(bs, cur)
	if b < 0 {
		return cur, false
	}
	nb := b + delta
	if nb < 0 || nb >= len(bs) {
		return cur, false
	}
	return bs[nb][min(c, len(bs[nb])-1)], true
}

func indexOf(xs []string, x string) int {
	for i, y := range xs {
		if y == x {
			return i
		}
	}
	return -1
}
