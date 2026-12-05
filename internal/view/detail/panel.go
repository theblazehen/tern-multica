// Package detail is the shared issue detail + editing component (app.IssuePanel): every field with its
// editor, the description (rendered, editable in-app or in $EDITOR), comments in threads with a composer
// and @mentions, the activity timeline, sub-issues by stage, relations, pull requests, attachments, usage
// and the read-only runs list with a transcript viewer. Views embed it via app.NewIssuePanel().
package detail

import (
	"strings"
	"sync"
	"time"

	"github.com/stencil-hq/tern-sdk/go/tern"

	"github.com/theblazehen/tern-multica/internal/app"
	"github.com/theblazehen/tern-multica/internal/domain"
	"github.com/theblazehen/tern-multica/internal/store"
	"github.com/theblazehen/tern-multica/internal/store/query"
)

func init() { app.NewIssuePanel = func() app.IssuePanel { return New() } }

// Section ids, in the order of the compact single column.
const (
	secProps    = "props"
	secDesc     = "desc"
	secSubs     = "subs"
	secRel      = "rel"
	secPRs      = "prs"
	secActivity = "activity"
	secRuns     = "runs"
	secFiles    = "files"
	secPeople   = "people"
	secMeta     = "meta"
)

var sectionTitle = map[string]string{
	secProps: "Properties", secDesc: "Description", secSubs: "Sub-issues", secRel: "Relations",
	secPRs: "Pull requests", secActivity: "Activity", secRuns: "Execution log", secFiles: "Deliverables",
	secPeople: "Subscribers", secMeta: "Metadata",
}

// layout returns the section ids per pane for a density (one pane at Compact). As on the web, the reading
// column is description → sub-issues → activity (the conversation grows at the bottom, right above the
// composer) and everything else sits in the side panel. The compact column ends with Activity too, so the
// composer stays under the conversation.
func layout(d app.Density) [][]string {
	if d == app.Compact {
		return [][]string{{secProps, secDesc, secSubs, secRel, secPRs, secFiles, secRuns, secPeople, secMeta, secActivity}}
	}
	return [][]string{{secDesc, secSubs, secActivity}, {secProps, secRel, secPRs, secFiles, secRuns, secPeople, secMeta}}
}

// compactFolded are the sections a fresh compact column starts collapsed (one tap/z opens them).
var compactFolded = []string{secFiles, secRuns, secPeople, secMeta}

// item is one selectable row of a section; act runs on enter / pointer activation.
type item struct {
	id  string
	act func(c *app.Ctx)
}

// Panel implements app.IssuePanel.
type Panel struct {
	ref     string   // identifier or id given to Open
	history []string // issues drilled into (backspace returns)

	st        stack
	focus     string
	cur       map[string]int
	collapsed map[string]bool
	folded    bool            // compact defaults applied
	open      map[string]bool // resolved threads the user expanded
	allTL     bool            // show the whole timeline, not just the latest rows
	// selNewAfter (≥0) is the comment count when a comment was sent: the next render with more comments
	// selects the newest one. -1 when idle.
	selNewAfter int
	comp        *composer // comment composer (nil when closed)

	// rebuilt on every Render; Key uses the last one. prev is the render before (cursor marks read it
	// while the current render builds items).
	order []string
	items map[string][]item
	prev  map[string][]item
	sz    app.Size
	// jumped: the compact column shows one section (picked in the jump row), the others folded
	jumped bool
	// allRuns/allFiles: the execution log / deliverables show every row, not the first few
	allRuns, allFiles bool
	// embedded: the host draws the page header (SetEmbeddedHeader), so no breadcrumb here
	embedded bool
	// active: the panel has had a key, so the keyboard cursor is drawn
	active bool
	// tl: buildTimeline's last result (400 comments re-threaded and re-sorted on every render was
	// half of a detail render)
	tl timelineMemo

	mu    sync.Mutex
	fresh map[string]string // attachment id → freshly signed download URL
}

// New returns an empty panel; Open points it at an issue.
func New() *Panel {
	return &Panel{cur: map[string]int{}, collapsed: map[string]bool{secMeta: true}, open: map[string]bool{},
		items: map[string][]item{}, fresh: map[string]string{}, focus: secProps, selNewAfter: -1}
}

// Open points the panel at an issue (identifier like NW-42 or uuid), resetting per-issue state.
func (p *Panel) Open(c *app.Ctx, ident string) {
	if ident == p.ref {
		return
	}
	p.ref = ident
	p.history = nil
	p.reset()
}

func (p *Panel) reset() {
	p.st.clear()
	p.comp = nil
	p.cur = map[string]int{}
	p.open = map[string]bool{}
	p.allTL, p.selNewAfter = false, -1
	p.allRuns, p.allFiles = false, false
}

// drill opens another issue inside the panel, remembering the current one for backspace.
func (p *Panel) drill(c *app.Ctx, ident string) {
	if ident == "" || ident == p.ref {
		return
	}
	p.history = append(p.history, p.ref)
	p.ref = ident
	p.reset()
	c.Redraw()
}

func (p *Panel) back(c *app.Ctx) bool {
	if len(p.history) == 0 {
		return false
	}
	p.ref = p.history[len(p.history)-1]
	p.history = p.history[:len(p.history)-1]
	p.reset()
	c.Redraw()
	return true
}

// Ident is the open issue's identifier ("" when none).
func (p *Panel) Ident() string { return p.ref }

// Capturing is true while a modal (picker, dialog, editor, transcript) or the composer owns the keyboard.
func (p *Panel) Capturing() bool { return p.st.top() != nil || p.comp != nil }

// view is everything a render or key handler needs about the open issue.
type view struct {
	is  domain.Issue
	st  store.State
	q   *query.Context
	me  domain.User
	now time.Time
}

func (p *Panel) load(c *app.Ctx) (view, bool) {
	if p.ref == "" {
		return view{}, false
	}
	is, st := c.Store.Issue(p.ref)
	me, _ := c.Store.Me()
	v := view{is: is, st: st, q: c.Store.QueryContext(), me: me, now: c.Store.Now()}
	return v, is.ID != ""
}

// Key handles detail keys; see Hints for the legend.
func (p *Panel) Key(c *app.Ctx, k tern.Key) bool {
	if p.st.feed(c, k) {
		return true
	}
	if p.comp != nil {
		p.comp.key(c, p, k)
		c.Redraw()
		return true
	}
	v, ok := p.load(c)
	if !ok {
		return false
	}
	k = shifted(k)
	p.active = true
	used := p.keyNav(c, k) || p.keyEdit(c, v, k)
	if used {
		c.Redraw()
	}
	return used
}

// shifted reports shift+letter as the upper-case letter (terminals send either form).
func shifted(k tern.Key) tern.Key {
	if k.Shift && len(k.Name) == 1 && k.Name >= "a" && k.Name <= "z" {
		k.Name = strings.ToUpper(k.Name)
	}
	return k
}

func (p *Panel) keyNav(c *app.Ctx, k tern.Key) bool {
	items := p.items[p.focus]
	switch {
	case k.Name == "j" || (k.Name == "down" && !k.Shift):
		p.cur[p.focus] = clampMove(p.cur[p.focus], len(items), 1)
	case k.Name == "k" || (k.Name == "up" && !k.Shift):
		p.cur[p.focus] = clampMove(p.cur[p.focus], len(items), -1)
	case k.Name == "J" || (k.Shift && k.Name == "j") || (k.Shift && k.Name == "down"):
		p.stepSection(1)
	case k.Name == "K" || (k.Shift && k.Name == "k") || (k.Shift && k.Name == "up"):
		p.stepSection(-1)
	case k.Name == "g":
		p.jumpSections(c)
	case k.Name == "z":
		p.collapsed[p.focus] = !p.collapsed[p.focus]
	case k.Name == "enter":
		if n := len(items); n > 0 {
			i := clampMove(p.cur[p.focus], n, 0)
			if items[i].act != nil {
				items[i].act(c)
			}
		} else if p.collapsed[p.focus] {
			p.collapsed[p.focus] = false
		}
	case k.Name == "backspace":
		return p.back(c)
	default:
		return false
	}
	return true
}

func clampMove(i, n, d int) int {
	if n == 0 {
		return 0
	}
	i += d
	if i < 0 {
		return 0
	}
	if i >= n {
		return n - 1
	}
	return i
}

func (p *Panel) stepSection(d int) {
	for i, s := range p.order {
		if s == p.focus {
			j := i + d
			if j >= 0 && j < len(p.order) {
				p.focus = p.order[j]
			}
			return
		}
	}
	if len(p.order) > 0 {
		p.focus = p.order[0]
	}
}

// setFocus focuses a section (and expands it).
func (p *Panel) setFocus(sec string) {
	p.focus = sec
	p.collapsed[sec] = false
}

// Overlay is the top modal (pickers, dialogs, editors, the transcript), else the open composer docked at
// the bottom of the pane (the web's sticky comment box: the page cannot scroll it into view).
func (p *Panel) Overlay(c *app.Ctx, sz app.Size) tern.Element {
	if m := p.st.top(); m != nil {
		return m.overlay(c, sz)
	}
	if p.comp != nil {
		return p.composerDock(c, sz)
	}
	return nil
}

// Hints is the key legend for the current state.
func (p *Panel) Hints(c *app.Ctx) []app.Hint {
	if m := p.st.top(); m != nil {
		return m.hints()
	}
	if p.comp != nil {
		return p.comp.hints()
	}
	if p.ref == "" {
		return nil
	}
	h := []app.Hint{{Keys: "j/k", What: "item"}, {Keys: "J/K", What: "section"}, {Keys: "enter", What: p.enterWhat()}}
	switch p.focus {
	case secActivity:
		h = append(h, app.Hint{Keys: "c", What: "comment"}, app.Hint{Keys: "r", What: "reply"}, app.Hint{Keys: "x", What: "resolve"})
	default:
		h = append(h, app.Hint{Keys: "s", What: "status"}, app.Hint{Keys: "a", What: "assignee"}, app.Hint{Keys: "p", What: "priority"},
			app.Hint{Keys: "l", What: "labels"}, app.Hint{Keys: "c", What: "comment"})
	}
	h = append(h, app.Hint{Keys: "e", What: "edit…"}, app.Hint{Keys: "g", What: "sections"})
	if len(p.history) > 0 {
		h = append(h, app.Hint{Keys: "⌫", What: "back"})
	}
	return h
}

func (p *Panel) enterWhat() string {
	switch p.focus {
	case secProps:
		return "edit"
	case secSubs, secRel:
		return "open"
	case secRuns:
		return "transcript"
	case secActivity, secPRs, secFiles:
		return "actions"
	case secDesc:
		return "edit"
	}
	return "select"
}
