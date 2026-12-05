// Package app is the integration seam: the View and Shell interfaces, the registries both register in,
// the per-run Ctx, and the event loop.
//
// Division of labour:
//   - a View is one screen of content (issue list, board, inbox, chat...). It owns its own state, keys,
//     selection and detail rendering, and knows nothing about where on screen it sits.
//   - a Shell is a layout variant: it owns navigation between views, the head row, how/where the
//     "This window" panel shows, the key legend and the geometry decisions (folders, tabs, panes...).
//     Shells render the active View via View.Render at the Size they allot it.
package app

import (
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/stencil-hq/tern-sdk/go/tern"

	"github.com/theblazehen/tern-multica/internal/store"
)

// Density is how much room a view has. Shells pass the one that matches the pane they give a view.
type Density int

const (
	// Compact is a column of about 40-70 cells (a 430 px column beside an agent): one column, drill-in navigation.
	Compact Density = iota
	// Normal is 70-130 cells (a ~865 px window): table with a few columns, detail below or as a drawer.
	Normal
	// Wide is 130+ cells (laptop screens and monitors): master/detail side by side, every column.
	Wide
)

func (d Density) String() string { return [...]string{"compact", "normal", "wide"}[d] }

// DensityFor maps a cell width to a Density.
func DensityFor(cols int) Density {
	switch {
	case cols < 70:
		return Compact
	case cols < 130:
		return Normal
	default:
		return Wide
	}
}

// Size is the room a view may fill. Rows is an estimate (TSP does not report pane height); use it to bound
// lists with a scroll node, never to position things.
type Size struct {
	Cols, Rows int
	Density    Density
	// Master is set by a shell that shows the selected issue in its OWN reading pane (the email-client
	// three-pane layout). A view that normally embeds an issue detail beside/below its list (list, mine,
	// inbox...) must then render only its list and leave the detail to the shell (see Selector).
	Master bool
}

// rowPx is what one terminal row (a Size.Rows unit) spans of a surface, in css px, as measured
// (46 rows at 1280x800, 86 at 2560x1440). Tern's reported cell size is in device pixels and the scale is
// not reported, so this stays an estimate.
const rowPx = 16

// PxH estimates the height in css px that Rows stands for, for px budgets in fixed panes.
func (s Size) PxH() float64 { return float64(s.Rows * rowPx) }

// Hint is one key legend entry ("j/k", "move").
type Hint struct{ Keys, What string }

// View is one screen of content.
type View interface {
	// ID is the stable registry id ("list", "board", "gantt", "inbox", "mine", "projects", "views", "chat",
	// "autopilots", "frontier", "issue"...).
	ID() string
	// Title is the human label shown in navigation.
	Title() string
	// Badge is a short count/marker for navigation ("3" unread inbox); "" for none.
	Badge(c *Ctx) string
	// Render is the view's main content at the given size. It may read the store and must not block on
	// the network: ask the store (it loads lazily and notifies via c.Redraw when data lands) and render
	// loading/empty/error states itself.
	Render(c *Ctx, sz Size) []tern.Element
	// Overlay is optional content for the surface's layer region (drawers, dialogs, pickers); nil when none.
	Overlay(c *Ctx, sz Size) tern.Element
	// Hints is the key legend for the view's current state (it changes in dialogs, selection mode...).
	Hints(c *Ctx) []Hint
	// Key handles a key press and reports whether it was used. Called only for the active view; the shell
	// sees keys first for its own navigation only when the view reports false... see Shell.Key.
	Key(c *Ctx, k tern.Key) bool
	// Capturing reports whether the view is in a text-entry or modal state: the shell then routes every key
	// (including q, tab, digits) to the view and does not use them for navigation.
	Capturing() bool
	// Open asks the view to show the given issue identifier (NW-42) if it can; reports whether it did.
	Open(c *Ctx, ident string) bool
}

// PaneLayout tells a multi-pane shell how a view wants to be placed.
type PaneLayout int

const (
	// PaneFull: the view uses all the room the shell offers (board, gantt, chat, projects, autopilots, agents...).
	PaneFull PaneLayout = iota
	// PaneListDetail: the view is a selectable list whose selected issue the shell shows in a reading pane
	// (list, mine, inbox...). The shell passes Size.Master=true and renders the detail from Selector.
	PaneListDetail
)

// Paned is optionally implemented by views; views that do not implement it are PaneFull.
type Paned interface{ Layout() PaneLayout }

// LayoutOf returns a view's pane layout.
func LayoutOf(v View) PaneLayout {
	if p, ok := v.(Paned); ok {
		return p.Layout()
	}
	return PaneFull
}

// Styles are stylesheets installed on the surface when the app opens (name -> CSS). Packages register theirs in
// init via RegisterStyle; the theme package registers the global one. CSS is scoped to our surface by Tern.
var styles = map[string]string{}

// RegisterStyle registers a stylesheet by name (1-64 of A-Za-z0-9_-). Call from init.
func RegisterStyle(name, css string) {
	regMu.Lock()
	defer regMu.Unlock()
	styles[name] = css
}

// Summarizer is implemented by the "window" view: a compact always-visible panel about the pinned ticket.
// Shells that dock it permanently call Summary; others navigate to it as a full view.
type Summarizer interface {
	Summary(c *Ctx, sz Size) tern.Element
}

// Shell is one layout variant of the whole app.
type Shell interface {
	// Name is the registry name ("adaptive", "mail", "tabs").
	// Render lays out the whole surface: head, navigation, the active view's Render, the window panel, the
	// key legend (dock region), toasts and the active view's Overlay (layer region).
	Render(c *Ctx, r *Registry, sz Size) tern.View
	// Key gets every key first. It handles navigation (switching views, focus between panes) and returns
	// true if it used the key; otherwise the app passes it to the active view. When the active view is
	// Capturing, shells must not consume the key.
	Key(c *Ctx, r *Registry, k tern.Key) bool
}

// Registry holds the views for one run, in navigation order.
type Registry struct {
	order  []string
	byID   map[string]View
	Active string
}

// Views are in navigation order.
func (r *Registry) Views() []View {
	out := make([]View, 0, len(r.order))
	for _, id := range r.order {
		out = append(out, r.byID[id])
	}
	return out
}

// Get returns a view by id.
func (r *Registry) Get(id string) (View, bool) { v, ok := r.byID[id]; return v, ok }

// Current is the active view.
func (r *Registry) Current() View { return r.byID[r.Active] }

// Go activates a view by id, reporting whether it exists.
func (r *Registry) Go(id string) bool {
	if _, ok := r.byID[id]; !ok {
		return false
	}
	r.Active = id
	return true
}

// Step moves the active view by delta in navigation order, wrapping.
func (r *Registry) Step(delta int) {
	if len(r.order) == 0 {
		return
	}
	i := 0
	for n, id := range r.order {
		if id == r.Active {
			i = n
		}
	}
	r.Active = r.order[((i+delta)%len(r.order)+len(r.order))%len(r.order)]
}

// Window returns the Summarizer view, if registered.
func (r *Registry) Window() (Summarizer, bool) {
	v, ok := r.byID["window"]
	if !ok {
		return nil, false
	}
	s, ok := v.(Summarizer)
	return s, ok
}

type viewFactory struct {
	order int
	make  func() View
}

var (
	regMu    sync.Mutex
	views    = map[string]viewFactory{}
	shells   = map[string]func() Shell{}
	viewList = []string{"home", "window", "list", "board", "gantt", "frontier", "mine", "inbox", "projects", "views", "chat", "autopilots"}
)

// RegisterView registers a view factory under its id. Call from the view package's init. Navigation order
// follows the canonical list above; unknown ids go last in registration order.
func RegisterView(id string, make func() View) {
	regMu.Lock()
	defer regMu.Unlock()
	views[id] = viewFactory{order: len(views), make: make}
}

// RegisterShell registers a shell factory under its name. Call from the shell package's init.
func RegisterShell(name string, make func() Shell) {
	regMu.Lock()
	defer regMu.Unlock()
	shells[name] = make
}

// ShellNames lists the registered shells.
func ShellNames() []string {
	regMu.Lock()
	defer regMu.Unlock()
	out := make([]string, 0, len(shells))
	for n := range shells {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// newRegistry instantiates every registered view in canonical order.
func newRegistry() *Registry {
	regMu.Lock()
	defer regMu.Unlock()
	r := &Registry{byID: map[string]View{}}
	rank := map[string]int{}
	for i, id := range viewList {
		rank[id] = i
	}
	ids := make([]string, 0, len(views))
	for id := range views {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(a, b int) bool {
		ra, oka := rank[ids[a]]
		rb, okb := rank[ids[b]]
		switch {
		case oka && okb:
			return ra < rb
		case oka != okb:
			return oka
		default:
			return views[ids[a]].order < views[ids[b]].order
		}
	})
	for _, id := range ids {
		r.byID[id] = views[id].make()
		r.order = append(r.order, id)
	}
	if len(r.order) > 0 {
		r.Active = r.order[0]
	}
	return r
}

// Toast is a transient notice shown by the shell.
type Toast struct {
	Text  string
	Tone  string // "success", "error", "warning", "" (neutral)
	Until time.Time
}

// Ctx is shared by shells and views for one run. All methods are safe to call from handlers (they run on the
// input goroutine) and from background goroutines.
type Ctx struct {
	Store *store.Store
	// Window is the opaque key identifying this Tern window/pane for pin storage.
	Window string
	// Opts are the command-line options.
	Opts Options

	// SuspendFn hands the pty back to the program for a while (external $EDITOR); set by Run. Nil in plain mode.
	suspend func(fn func() error) error
	mu      sync.Mutex
	toasts  []Toast
	redraw  func()
	nav     []navReq
}

type navReq struct {
	view  string // view id to activate, "" none
	issue string // issue to open in that view
}

// Redraw asks the loop to re-render soon (coalesced).
func (c *Ctx) Redraw() {
	if c.redraw != nil {
		c.redraw()
	}
}

// Toast shows a transient message.
func (c *Ctx) Toast(text, tone string) {
	c.mu.Lock()
	c.toasts = append(c.toasts, Toast{Text: text, Tone: tone, Until: time.Now().Add(4 * time.Second)})
	c.mu.Unlock()
	c.Redraw()
}

// Toasts returns the live toasts, dropping expired ones.
func (c *Ctx) Toasts() []Toast {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now()
	live := c.toasts[:0]
	for _, t := range c.toasts {
		if t.Until.After(now) {
			live = append(live, t)
		}
	}
	c.toasts = live
	return append([]Toast(nil), live...)
}

// Suspend gives the terminal back for fn (an external editor, a pager), then restores the surface and
// redraws. It returns an error when the surface cannot be suspended (plain mode).
func (c *Ctx) Suspend(fn func() error) error {
	if c.suspend == nil {
		return errors.New("not running inside a Tern surface")
	}
	err := c.suspend(fn)
	c.Redraw()
	return err
}

// Errorf toasts an error.
func (c *Ctx) Errorf(format string, a ...any) { c.Toast(fmt.Sprintf(format, a...), "error") }

// Navigate asks the shell to activate a view (and optionally open an issue in it) on the next render.
// Views call this to hand off, for example the window panel opening the issue detail.
func (c *Ctx) Navigate(view, issue string) {
	c.mu.Lock()
	c.nav = append(c.nav, navReq{view, issue})
	c.mu.Unlock()
	c.Redraw()
}

// applyNav is called by the loop before rendering; it applies queued navigations to the registry.
func (c *Ctx) applyNav(r *Registry) {
	c.mu.Lock()
	q := c.nav
	c.nav = nil
	c.mu.Unlock()
	for _, n := range q {
		if n.view != "" {
			r.Go(n.view)
		}
		if n.issue != "" {
			if v := r.Current(); v != nil {
				v.Open(c, n.issue)
			}
		}
	}
}

// Options are the parsed command-line options.
type Options struct {
	Source string // "live" or "fixture:<dir>"
	Shell  string // shell name
	View   string // initial view id
	Issue  string // initial issue (NW-42) to open / pin for this run
	Pin    string // pin this issue to the window on start
	Window string // override window key
	Plain  bool   // force plain-text output
	Debug  bool   // toast the measured cols/rows/density on every render
	Mode   string // adaptive shell layout: auto (by pane width), compact, companion, management
}

// IssuePanel is the shared issue detail + editing component (status/priority/assignee/labels/project/dates
// pickers, description, comments with a composer, timeline, sub-issues/blockers, PRs, read-only runs).
// Views that show an issue (list, board, window, inbox, projects...) embed one. The detail package sets
// NewIssuePanel in its init; callers construct panels lazily (after init), never at package-var time.
type IssuePanel interface {
	// Open points the panel at an issue (identifier like NW-42 or uuid).
	Open(c *Ctx, ident string)
	// Ident is the open issue's identifier, "" when none.
	Ident() string
	// Render draws the panel body at the given size (compact = single column, wide = two columns).
	Render(c *Ctx, sz Size) tern.Element
	// Overlay is the panel's modal layer: pickers, confirm sheets, the comment composer when expanded.
	Overlay(c *Ctx, sz Size) tern.Element
	// Key handles detail keys (e status, a assignee, p priority, l labels, c comment, ...). Reports use.
	Key(c *Ctx, k tern.Key) bool
	// Capturing is true while a picker/composer owns the keyboard.
	Capturing() bool
	// Hints is the key legend for the panel's current state.
	Hints(c *Ctx) []Hint
}

// NewIssuePanel constructs an IssuePanel (set by internal/view/detail).
var NewIssuePanel func() IssuePanel

// Selector is implemented by views that have a cursor on an issue (list, mine, board, gantt, frontier, inbox,
// projects' issue table, agents/autopilots when an issue row is selected). Shells use it for "pin selection"
// and "peek" without knowing the view's internals.
type Selector interface {
	// Selected is the identifier (NW-42) of the issue under the view's cursor, "" when none.
	Selected(c *Ctx) string
}
