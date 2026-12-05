// Package home is the Home view (id "home", first in navigation): the start page. A stats strip and live
// tiles summarise the workspace from the store: this window's pinned ticket (or an invitation to pin
// one), what needs you, work in progress, the inbox's top five, unread chat, agent work (read-only),
// autopilots, projects and recent changes. Every tile head opens its full view and every row opens its
// issue in that view, by enter or by click, through c.Navigate; the shell does the switching.
package home

import (
	"fmt"
	"slices"

	"github.com/stencil-hq/tern-sdk/go/tern"

	"github.com/theblazehen/tern-multica/internal/app"
	"github.com/theblazehen/tern-multica/internal/domain"
	"github.com/theblazehen/tern-multica/internal/kit"
	"github.com/theblazehen/tern-multica/internal/view/window"
)

func init() { app.RegisterView("home", func() app.View { return New() }) }

// View is the Home start page.
type View struct {
	focus string // focused tile id
	row   int    // focused row in that tile; -1 is the tile's head
	pick  *kit.Pick
	win   *window.View // the window view's Summary, for the pinned ticket
	lay   layout       // the last render's layout, which the keys move on
	// navigate hands off to another view (c.Navigate); tests record it instead.
	navigate func(c *app.Ctx, view, ident string)
}

// layout is what the last render laid out: the bands of tiles, the height fit and each tile's rows
// (capped at the open limit, i.e. what the tile shows when its band has the focus).
type layout struct {
	bands [][]string
	fit   fit
	rows  map[string][]row
}

// New returns a Home view focused on the window tile's head.
func New() *View {
	return &View{focus: tileIDs[0], row: -1, win: window.New(),
		navigate: func(c *app.Ctx, view, ident string) { c.Navigate(view, ident) }}
}

func (*View) ID() string                 { return "home" }
func (*View) Title() string              { return "Home" }
func (v *View) Capturing() bool          { return v.pick.Open() }
func (*View) Open(*app.Ctx, string) bool { return false } // Home shows no single issue: it hands off

// Badge is the number of issues that need you (review or blocked, yours or created by you).
func (v *View) Badge(c *app.Ctx) string {
	all, st := c.Store.Issues()
	if !st.Loaded {
		return ""
	}
	if n := len(needsYou(all, c.Store.QueryContext())); n > 0 {
		return fmt.Sprint(n)
	}
	return ""
}

// Selected implements app.Selector: the issue under the focused row; on the window tile, the pinned
// ticket (a reading pane then shows it); "" on other tile heads and on rows that are not issues.
func (v *View) Selected(c *app.Ctx) string {
	if v.focus == "window" {
		if pin, ok := c.Store.Pins().Get(c.Window); ok {
			if pin.Identifier != "" {
				return pin.Identifier
			}
			return pin.IssueID
		}
		return ""
	}
	if rs := v.lay.rows[v.focus]; v.row >= 0 && v.row < len(rs) {
		return rs[v.row].issue
	}
	return ""
}

// ---- navigation ----

// activate opens what has the focus: a row's issue (or project) in the tile's view, else the view.
func (v *View) activate(c *app.Ctx) {
	view := tileView[v.focus]
	if rs := v.lay.rows[v.focus]; v.row >= 0 && v.row < len(rs) {
		v.navigate(c, view, rs[v.row].open)
		return
	}
	v.navigate(c, view, "")
}

func (v *View) bands() [][]string {
	if len(v.lay.bands) == 0 {
		return bands(tileIDs, 1)
	}
	return v.lay.bands
}

// visible is how many rows a tile shows once it has the focus.
func (v *View) visible(id string) int { return len(v.lay.rows[id]) }

func (v *View) Key(c *app.Ctx, k tern.Key) bool {
	if v.pick.Open() {
		if v.pick.Key(k) == kit.PickChosen {
			if ch := v.pick.Chosen(); len(ch) == 1 {
				pin(c, ch[0])
			}
		}
		return true
	}
	if k.Ctrl || k.Alt || k.Meta {
		return false
	}
	_, pinned := c.Store.Pins().Get(c.Window)
	switch {
	case k.Name == "down" || k.Name == "j":
		if v.row < v.visible(v.focus)-1 {
			v.row++
		} else if t, ok := vertical(v.bands(), v.focus, 1); ok {
			v.focus, v.row = t, -1
		}
	case k.Name == "up" || k.Name == "k":
		if v.row >= 0 {
			v.row--
		} else if t, ok := vertical(v.bands(), v.focus, -1); ok {
			v.focus, v.row = t, v.visible(t)-1
		}
	case k.Name == "left" || k.Name == "h":
		v.focus, v.row = step(tileIDs, v.focus, -1, false), -1
	case k.Name == "right" || k.Name == "l":
		v.focus, v.row = step(tileIDs, v.focus, 1, false), -1
	case k.Name == "tab":
		d := 1
		if k.Shift {
			d = -1
		}
		v.focus, v.row = step(tileIDs, v.focus, d, true), -1
	case k.Name == "g" && !k.Shift, k.Name == "home":
		v.focus, v.row = tileIDs[0], -1
	case k.Name == "g" && k.Shift, k.Name == "end":
		v.focus, v.row = tileIDs[len(tileIDs)-1], -1
	case k.Name == "enter":
		v.activate(c)
	case k.Name == "escape" && v.row >= 0:
		v.row = -1
	case k.Name == "p" && (k.Shift || !pinned):
		v.openPick(c)
	default:
		return false
	}
	return true
}

func (v *View) Hints(c *app.Ctx) []app.Hint {
	if v.pick.Open() {
		return []app.Hint{{Keys: "type", What: "filter"}, {Keys: "↑↓", What: "move"}, {Keys: "enter", What: "pin"}, {Keys: "esc", What: "cancel"}}
	}
	h := []app.Hint{{Keys: "←↑↓→", What: "move"}}
	open := "open " + viewTitle[tileView[v.focus]]
	if rs := v.lay.rows[v.focus]; v.row >= 0 && v.row < len(rs) && rs[v.row].open != "" && rs[v.row].issue != "" {
		open = "open " + rs[v.row].issue
	}
	h = append(h, app.Hint{Keys: "enter", What: open})
	if v.row >= 0 {
		h = append(h, app.Hint{Keys: "esc", What: "tile"})
	}
	if _, pinned := c.Store.Pins().Get(c.Window); pinned {
		h = append(h, app.Hint{Keys: "⇧P", What: "change pin"})
	} else {
		h = append(h, app.Hint{Keys: "p", What: "pin…"})
	}
	return h
}

func (v *View) Overlay(*app.Ctx, app.Size) tern.Element {
	if v.pick.Open() {
		return v.pick.Overlay()
	}
	return nil
}

// ---- pinning ----

// openPick lists your open issues first, then in-progress work, then the most recently updated rest
// (the same order as the window view's picker).
func (v *View) openPick(c *app.Ctx) {
	all, _ := c.Store.Issues()
	q := c.Store.QueryContext()
	l := window.Overview(all, q)
	seen := map[string]bool{}
	var items []kit.PickItem
	add := func(is *domain.Issue, why string) {
		if seen[is.ID] {
			return
		}
		seen[is.ID] = true
		items = append(items, kit.PickItem{ID: is.Identifier, Label: is.Identifier + "  " + is.Title,
			Detail: why + " · " + kit.StatusName(q, is), Tone: kit.StatusTone(is.Category())})
	}
	for _, is := range l.Mine {
		add(is, "assigned to you")
	}
	for _, is := range l.InProgress {
		add(is, "in progress")
	}
	rec := recent(all)
	for _, is := range rec[:min(len(rec), 60)] {
		add(is, "updated "+kit.Ago(is.UpdatedAt.Time, c.Store.Now())+" ago")
	}
	var cur []string
	if pin, ok := c.Store.Pins().Get(c.Window); ok {
		cur = append(cur, pin.Identifier)
	}
	v.pick = kit.OpenPick("Pin to this window", "issue", items, false, slices.DeleteFunc(cur, func(s string) bool { return s == "" })...)
}

// pin pins ident to this window off the input goroutine (an uncached identifier asks the server). The
// pin is local to this Tern pane; it writes nothing to the workspace.
func pin(c *app.Ctx, ident string) {
	go func() {
		if err := c.Store.Pins().Pin(c.Window, ident); err != nil {
			c.Errorf("Couldn’t pin %s: %v", ident, err)
			return
		}
		c.Toast("Pinned "+ident+" to this window", "success")
	}()
}
