// Package mail is the management shell, the old email client's three panes drawn like the Multica web
// app: the folder sidebar on the app's gray frame (workspace head, Search and New issue, this window's
// pinned ticket, the web sidebar's groups with icons and counts, the data source at its foot), and a
// white page card holding the selected folder's list and a reading pane with the full issue of the
// selection (the pinned ticket when nothing is selected). Board, Gantt, Chat and the other full views
// take the whole card. Each pane has a page header; the one with the keys wears a brand underline, and
// tab, h/l or a click move the keys. A quiet key legend runs along the bottom. ctrl+b folds the folders to
// icons (automatic below 130 columns). The adaptive shell uses it for Wide panes.
package mail

import (
	"fmt"
	"time"

	"github.com/stencil-hq/tern-sdk/go/tern"
	"github.com/stencil-hq/tern-sdk/go/tern/ui"

	"github.com/theblazehen/tern-multica/internal/app"
	"github.com/theblazehen/tern-multica/internal/kit"
	"github.com/theblazehen/tern-multica/internal/shell/chrome"
	"github.com/theblazehen/tern-multica/internal/view/list"
)

func init() {
	app.RegisterShell("mail", func() app.Shell { return New() })
	app.RegisterStyle("50-shell-mail", stylesheet)
}

// Shell is the three-pane shell. Its state (focus, fold, sizes, what the reading pane follows) lives as
// long as the run, so the adaptive shell keeps it across mode switches.
type Shell struct {
	focus      pane
	fold       fold
	arr        arrange
	saved      string // folder id of the saved view chosen last ("saved:<id>"); "" none
	pinsTab    bool   // the Pins folder (the views directory's pins tab) was chosen
	booted     bool
	rd         reader
	timer      string // the selection a settle redraw is scheduled for
	panel      app.IssuePanel
	opened     string          // what the panel was last asked to open
	hooked     map[string]bool // list-detail views whose open callback points here
	lastSel    string          // the middle selection at the last frame
	lastActive string          // the active view at the last frame
	cols       int             // the pane width at the last frame (ctrl+b decides on it)
	rows       int             // the pane height (terminal rows) at the last frame
	pxh        float64         // the pane height in px at the last frame (the rail's budget)
	savedOpen  bool            // the saved views were unfolded by hand (a short pane folds them)
	folders    []folder        // the folders drawn last (keys act on them)
	quick      chrome.Quick    // Search and New issue
	trail      chrome.HomeTrail
}

// New returns a mail shell.
func New() *Shell { return &Shell{focus: paneMiddle, hooked: map[string]bool{}} }

// NewEmbedded returns a mail shell for a host shell that picks the start view itself (adaptive).
func NewEmbedded() *Shell {
	s := New()
	s.booted = true
	return s
}

// Name implements app.Shell.
func (*Shell) Name() string { return "mail" }

// Boot picks the start view when --view was not given: with --issue, Issues with that issue selected
// (in the reading pane or the peek); else This window when a ticket is pinned, else Home (when that view
// exists).
func Boot(c *app.Ctx, r *app.Registry) {
	if c.Opts.View != "" {
		return
	}
	if c.Opts.Issue != "" && r.Go("list") {
		r.Current().Open(c, c.Opts.Issue)
		return
	}
	if _, ok := c.Store.Pins().Get(c.Window); ok {
		r.Go(chrome.WindowID)
		return
	}
	r.Go("home")
}

// Selected is the issue under a view's cursor ("" when it has none or cannot say).
func Selected(c *app.Ctx, v app.View) string {
	if s, ok := v.(app.Selector); ok && v != nil {
		return s.Selected(c)
	}
	return ""
}

func isListDetail(v app.View) bool { return v != nil && app.LayoutOf(v) == app.PaneListDetail }

// ---- render ----

// Render implements app.Shell.
func (s *Shell) Render(c *app.Ctx, r *app.Registry, sz app.Size) tern.View {
	if !s.booted {
		s.booted = true
		Boot(c, r)
	}
	s.cols, s.rows, s.pxh = sz.Cols, sz.Rows, sz.PxH()
	s.trail.Track(r.Active)
	cur := r.Current()
	ld := isListDetail(cur)
	g := geometry(sz.Cols, s.fold)
	s.reconcile(c, r, cur, ld)

	fs := s.folderList(c, r)
	if s.saved != "" && activeFolder(fs, r.Active, s.saved, false) != s.saved {
		s.saved = "" // navigation went elsewhere since the saved view was chosen
	}
	active := activeFolder(fs, r.Active, s.saved, s.pinsTab)
	dens, folded := railRoomy, 0 // folded: how many saved views sit under the fold row (0: no row)
	if g.Rail != railIcons {
		sections, rows, saved := railCounts(fs)
		dens = railFit(s.pxh, sections, rows, saved)
	}
	if dens == railFolded {
		vis, n := foldSaved(fs, active)
		if folded = n; !s.savedOpen {
			fs = vis
		}
	}
	s.folders = fs // what the rail shows is what the keys walk
	p := chrome.Pinned(c)
	pinIdent := ""
	if p.Pinned {
		pinIdent = p.Ident
	}

	var area, ov tern.Element
	var ovSize app.Size
	if ld {
		mid, read := listSizes(g, sz.Rows, s.arr.share())
		ident, isPin := s.rd.want(pinIdent)
		s.openPanel(c, ident)
		area = s.listArea(c, r, cur, g, mid, read, ident, isPin, p)
		ov, ovSize = s.overlay(c, cur, mid, read), read
		if Selected(c, cur) != s.rd.target {
			c.Redraw() // the view placed its cursor while rendering (first frame of a list): follow it
		}
	} else {
		full := fullSize(g, sz.Cols, sz.Rows)
		area = ui.Split{Common: ui.Common{Key: "panes-full", Role: chrome.RolePanes, Grow: 1, Basis: ui.BasisFrac(0), Min: &ui.Bounds{W: ui.Ch(0)}},
			H: ui.Frac(1), Children: []tern.Element{s.pane(c, paneMiddle, "mid", chrome.ViewCol(c, cur, full))}}
		if cur != nil {
			ov = cur.Overlay(c, full)
		}
		ovSize = full
	}
	_, readPin := s.rd.want(pinIdent)
	cardOn := r.Active == chrome.WindowID || ld && readPin && pinIdent != ""
	rail := s.rail(c, r, g, fs, active, p, cardOn, ld, dens, folded)

	// The page card: the web's white page on the gray frame.
	page := ui.Col{Common: ui.Common{Key: "page", Role: kit.RolePanel, Grow: 1, Basis: ui.BasisFrac(0), Min: &ui.Bounds{W: ui.Ch(0)}},
		Children: []tern.Element{area}}
	// A growing col split fills the main region exactly; inside its one pane the rail and the panes
	// scroll on their own, so the folders, the page headers and the legend never scroll away.
	frame := ui.Split{Common: ui.Common{Key: "shell", Role: chrome.RoleFrame, Grow: 1}, Dir: ui.SplitCol, Children: []tern.Element{
		ui.Col{Common: ui.Common{Key: "frame", Role: "shell.frame.col", Min: &ui.Bounds{H: ui.Frac(1)}, Max: &ui.Bounds{H: ui.Frac(1)}}, Gap: ui.GapXS, Children: []tern.Element{
			ui.Row{Common: ui.Common{Key: "cols", Role: "shell.frame.cols", Grow: 1, Basis: ui.BasisFrac(0), Min: &ui.Bounds{H: ui.Lines(0)}},
				Align: ui.AlignStretch, Gap: ui.GapSM, Children: []tern.Element{rail, page}},
			s.legend(c, r, cur, ld, g),
		}},
	}}

	var layer []tern.Element
	if q := s.quick.Overlay(c, ovSize); q != nil {
		layer = append(layer, q)
	} else if ov != nil {
		layer = append(layer, ov)
	}
	layer = append(layer, kit.Toasts(c)...)
	return tern.View{Main: ui.Nodes(frame), Layer: ui.Nodes(layer...)}
}

// reconcile applies what happened since the last frame: focus stays on a pane that exists, a pointer
// that opened a picker or selected a row moves the focus there, folder memory follows navigation done
// elsewhere, the list's open callback is hooked, and the reading pane follows the selection.
func (s *Shell) reconcile(c *app.Ctx, r *app.Registry, cur app.View, ld bool) {
	s.focus = clampPane(s.focus, ld)
	if r.Active != "views" {
		s.pinsTab = false
	}
	if !ld {
		s.lastSel, s.lastActive = "", r.Active
		return
	}
	if o, ok := cur.(interface{ SetOnOpen(func(string)) }); ok && !s.hooked[cur.ID()] {
		s.hooked[cur.ID()] = true
		o.SetOnOpen(func(ident string) {
			s.rd.force(ident, time.Now())
			s.focus = paneReading
			c.Redraw()
		})
	}
	switch {
	case s.panel != nil && s.panel.Capturing() && !cur.Capturing():
		s.focus = paneReading
	case cur.Capturing() && (s.panel == nil || !s.panel.Capturing()):
		s.focus = paneMiddle
	}
	sel := Selected(c, cur)
	if sel != s.lastSel && s.focus == paneFolders && s.lastSel != "" && r.Active == s.lastActive {
		s.focus = paneMiddle // a row picked by pointer while the folders had the keys
	}
	s.lastSel, s.lastActive = sel, r.Active
	if s.rd.observe(sel, time.Now()) && s.timer != sel {
		s.timer = sel
		time.AfterFunc(debounce+20*time.Millisecond, c.Redraw)
	}
}

// openPanel points the reading pane's issue panel at ident (once per change).
func (s *Shell) openPanel(c *app.Ctx, ident string) {
	if ident == "" || ident == s.opened || app.NewIssuePanel == nil {
		return
	}
	if s.panel == nil {
		s.panel = app.NewIssuePanel()
		if e, ok := s.panel.(interface{ SetEmbeddedHeader(bool) }); ok {
			e.SetEmbeddedHeader(true) // the reading pane's page header says where the issue lives
		}
	}
	s.panel.Open(c, ident)
	s.opened = ident
}

// pane wraps one pane's content: a click anywhere in it gives it the keys; the focused one's page header
// wears the brand underline (chrome stylesheet).
func (s *Shell) pane(c *app.Ctx, p pane, key string, content tern.Element) tern.Element {
	role := chrome.RolePane
	if s.focus == p {
		role = chrome.RolePaneOn
	}
	return ui.Col{Common: ui.Common{Key: key, Role: role, Min: &ui.Bounds{H: ui.Frac(1)},
		OnClick: func(*tern.Action) {
			if s.focus != p {
				s.focus = p
				c.Redraw()
			}
		}}, Children: []tern.Element{content}}
}

// listArea is the middle list beside (or over) the reading pane, in a split whose handle the user drags.
func (s *Shell) listArea(c *app.Ctx, r *app.Registry, cur app.View, g geo, mid, read app.Size, ident string, isPin bool, p chrome.Pin) tern.Element {
	midPane := s.pane(c, paneMiddle, "mid", chrome.ViewCol(c, cur, mid))
	readPane := s.pane(c, paneReading, "read", s.reading(c, r, cur, read, ident, isPin, p))
	dir, minExt := ui.SplitRow, ui.Ch(24)
	if g.Orient == stacked {
		dir, minExt = ui.SplitCol, ui.Lines(6)
	}
	return ui.Split{
		Common: ui.Common{Key: fmt.Sprintf("panes%d", g.Orient), Role: chrome.RolePanes, Grow: 1, Basis: ui.BasisFrac(0), Min: &ui.Bounds{W: ui.Ch(0)},
			OnChange: func(ev *tern.Change) {
				if m, ok := dragShare(ev.Value); ok {
					s.arr.drag(m)
					c.Redraw()
				}
			}},
		Dir:      dir,
		Sizes:    shares(s.arr.share()),
		Min:      []ui.Extent{minExt, minExt},
		H:        ui.Frac(1),
		Children: []tern.Element{midPane, readPane},
	}
}

// overlay is the focused pane's overlay, else the other's (a pointer can open one in either). Overlays
// cover the whole surface, so the list's is sized by the surface's width and density (a Compact list
// pane would otherwise open the phone's full-width bottom sheet across a monitor).
func (s *Shell) overlay(c *app.Ctx, cur app.View, mid, read app.Size) tern.Element {
	var v, p tern.Element
	if cur != nil {
		osz := mid
		osz.Cols, osz.Density = s.cols, app.DensityFor(s.cols)
		v = cur.Overlay(c, osz)
	}
	if s.panel != nil && s.opened != "" {
		p = s.panel.Overlay(c, read)
	}
	if s.focus == paneReading && p != nil || v == nil {
		return p
	}
	return v
}

// ---- folders ----

func (s *Shell) folderList(c *app.Ctx, r *app.Registry) []folder {
	vs := r.Views()
	ids := make([]string, len(vs))
	titles := make(map[string]string, len(vs))
	for i, v := range vs {
		ids[i] = v.ID()
		titles[v.ID()] = v.Title()
	}
	views, _ := c.Store.Views()
	if _, ok := r.Get("views"); !ok {
		views = nil
	}
	return buildFolders(ids, titles, views, list.SavedRef)
}

// open shows a folder: a view, a saved view (applied to the issue list or My issues), or the views
// directory on its Pins tab.
func (s *Shell) open(c *app.Ctx, r *app.Registry, f folder) {
	wasSaved := s.saved != ""
	s.saved, s.pinsTab = "", false
	switch {
	case f.Sub:
		s.saved = f.ID
		list.ApplyView(c, f.View, f.Ref)
	case f.ID == "pins" && f.View == "views":
		r.Go("views")
		s.pinsTab = true
		if v, ok := r.Get("views"); ok {
			v.Open(c, "tab:pins")
		}
	case f.View == "list" && wasSaved && r.Active == "list":
		// Back from a saved view to Issues: all issues again, as the web sidebar's link does.
		list.ApplyView(c, "list", list.BuiltinRef("all_issues"))
	default:
		r.Go(f.View)
		if f.View == "views" {
			if v, ok := r.Get("views"); ok {
				v.Open(c, "tab:all")
			}
		}
	}
}

// cardClick shows the pinned ticket in the reading pane, or This window when the middle has none.
func (s *Shell) cardClick(c *app.Ctx, r *app.Registry, ld bool) {
	if ld {
		s.rd.showPin()
		s.focus = paneReading
	} else {
		r.Go(chrome.WindowID)
		s.focus = paneMiddle
	}
	c.Redraw()
}

// ---- legend ----

func (s *Shell) legend(c *app.Ctx, r *app.Registry, cur app.View, ld bool, g geo) tern.Element {
	if s.quick.Open() {
		return chrome.Footer("", s.quick.Hints(c), 1)
	}
	var h []app.Hint
	name := s.focus.String()
	capturing := false
	switch s.focus {
	case paneMiddle:
		if cur != nil {
			name = cur.Title()
			if s.pinsTab && cur.ID() == "views" {
				name = labels["pins"]
			}
			h, capturing = cur.Hints(c), cur.Capturing()
			if !capturing {
				h = chrome.WithBack(h, s.trail.Back(r.Active))
			}
		}
	case paneReading:
		if s.panel != nil {
			h, capturing = s.panel.Hints(c), s.panel.Capturing()
		}
	}
	if !capturing {
		h = dedupe(append(h, shellHints(s.facts(c, r, cur, ld), g.Rail)...))
	}
	lines := 1
	if g.Area < 120 {
		lines = 2
	}
	return chrome.Footer(name, h, lines)
}

// ---- keys ----

func (s *Shell) facts(c *app.Ctx, r *app.Registry, cur app.View, ld bool) facts {
	f := facts{focus: s.focus, listDetail: ld, folders: len(topLevel(s.folders))}
	if cur != nil {
		f.selected = Selected(c, cur) != ""
		_, _, f.claimsEq = claims(cur.Hints(c))
	}
	switch {
	case s.focus == paneMiddle && cur != nil:
		f.claimsH, f.claimsL, _ = claims(cur.Hints(c))
	case s.focus == paneReading && s.panel != nil:
		f.claimsH, f.claimsL, _ = claims(s.panel.Hints(c))
	}
	return f
}

// Key implements app.Shell.
func (s *Shell) Key(c *app.Ctx, r *app.Registry, k tern.Key) bool {
	if s.quick.Open() {
		if k.Ctrl && (k.Name == "c" || k.Name == "d") {
			return false
		}
		s.quick.Key(c, k)
		return true
	}
	cur := r.Current()
	ld := isListDetail(cur)
	s.focus = clampPane(s.focus, ld)
	quit := k.Ctrl && (k.Name == "c" || k.Name == "d")
	reading := s.focus == paneReading && s.panel != nil && s.opened != ""
	if reading && s.panel.Capturing() {
		if quit {
			return false
		}
		s.panel.Key(c, k)
		return true
	}
	if k.Name == "escape" && s.focus == paneMiddle && cur != nil && s.trail.Back(r.Active) {
		if !cur.Key(c, k) { // the view had nothing to close: back to Home (the start page's round trip)
			r.Go(chrome.HomeID)
		}
		return true
	}
	d := decide(s.facts(c, r, cur, ld), k)
	switch d.act {
	case actFold:
		s.fold = s.fold.toggle(s.cols)
	case actFocus:
		s.focus = d.to
	case actStep:
		if i := stepFolder(s.folders, activeFolder(s.folders, r.Active, s.saved, s.pinsTab), d.n); i >= 0 {
			s.open(c, r, s.folders[i])
		}
	case actJump:
		if top := topLevel(s.folders); d.n < len(top) {
			s.open(c, r, top[d.n])
		}
	case actSwap:
		s.arr.swap()
	case actEqual:
		s.arr.equalise()
	case actOpen:
		cur.Key(c, k)
		if sel := Selected(c, cur); sel != "" {
			s.rd.force(sel, time.Now())
			s.focus = paneReading
		}
	case actSearch:
		s.quick.Search(c)
	case actNew:
		s.quick.New(c)
	case actSwallow:
	default:
		if reading {
			// Keys belong to the reading pane: the list never sees them. Only quit falls through.
			return s.panel.Key(c, k) || !(quit || k.Name == "q" && !k.Alt)
		}
		return false
	}
	return true
}
