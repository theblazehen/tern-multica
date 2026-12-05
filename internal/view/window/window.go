// Package window is "This window": the ticket pinned to this Tern pane. Pinned, it shows what matters
// first about that ticket (time in status, checklist, blockers, sub-issues, last comments, PRs, the
// latest run, read-only) above the shared IssuePanel; n/p peek at your other open issues without moving
// the pin. Unpinned, it invites a pin and lists what is assigned to you and what is in progress.
// It also implements app.Summarizer for shells that dock a compact version permanently.
package window

import (
	"fmt"
	"slices"
	"strings"

	"github.com/stencil-hq/tern-sdk/go/tern"
	"github.com/stencil-hq/tern-sdk/go/tern/ui"

	"github.com/theblazehen/tern-multica/internal/app"
	"github.com/theblazehen/tern-multica/internal/domain"
	"github.com/theblazehen/tern-multica/internal/kit"
	"github.com/theblazehen/tern-multica/internal/store"
	"github.com/theblazehen/tern-multica/internal/store/query"
)

func init() { app.RegisterView("window", func() app.View { return New() }) }

// View is the window view.
type View struct {
	prompt  *kit.Line // the pin prompt while typing an identifier
	pinning string    // identifier being pinned (resolving against the server)
	pick    *kit.Pick
	peek    string // identifier shown instead of the pin (n/p), "" = the pin
	cursor  int    // unpinned: selection across Mine then InProgress
	panel   app.IssuePanel
}

var (
	_ app.View       = (*View)(nil)
	_ app.Summarizer = (*View)(nil)
	_ app.Selector   = (*View)(nil)
)

// New returns the window view.
func New() *View { return &View{} }

func (*View) ID() string    { return "window" }
func (*View) Title() string { return "This window" }

// Badge is the pinned identifier, so a shell's navigation says which ticket this window knows.
func (v *View) Badge(c *app.Ctx) string {
	if pin, ok := c.Store.Pins().Get(c.Window); ok {
		return pinLabel(pin)
	}
	return ""
}

func pinLabel(p store.WindowPin) string {
	if p.Identifier != "" {
		return p.Identifier
	}
	return p.IssueID
}

func (v *View) Capturing() bool {
	return v.prompt != nil || v.pick.Open() || (v.panel != nil && v.panel.Capturing())
}

// Open peeks at an issue in this window without moving the pin (P pins it).
func (v *View) Open(c *app.Ctx, ident string) bool {
	if pin, ok := c.Store.Pins().Get(c.Window); ok && (pin.Identifier == ident || pin.IssueID == ident) {
		v.peek = ""
		return true
	}
	v.peek = ident
	return true
}

// shown is the identifier on screen: the peek, else the pin ("" = unpinned).
func (v *View) shown(c *app.Ctx) string {
	if v.peek != "" {
		return v.peek
	}
	if pin, ok := c.Store.Pins().Get(c.Window); ok {
		return pinLabel(pin)
	}
	return ""
}

// Selected is the issue on screen (the peek, else the pin); unpinned, the row under the cursor.
func (v *View) Selected(c *app.Ctx) string {
	ident := v.shown(c)
	if ident == "" {
		if flat := v.unpinnedRows(c); v.cursor < len(flat) {
			return flat[v.cursor].Identifier
		}
		return ""
	}
	if is, _ := c.Store.Issue(ident); is.Identifier != "" { // a pin may only know the uuid
		return is.Identifier
	}
	return ident
}

// unpinnedRows are the unpinned lists the cursor walks: Mine, then InProgress.
func (v *View) unpinnedRows(c *app.Ctx) []*domain.Issue {
	all, st := c.Store.Issues()
	if !st.Loaded {
		return nil
	}
	l := Overview(all, c.Store.QueryContext())
	return append(slices.Clone(l.Mine), l.InProgress...)
}

func (v *View) ensurePanel(c *app.Ctx, ident string) app.IssuePanel {
	if v.panel == nil && app.NewIssuePanel != nil {
		v.panel = app.NewIssuePanel()
		if e, ok := v.panel.(interface{ SetEmbeddedHeader(bool) }); ok {
			e.SetEmbeddedHeader(true) // the ticket card above names the issue
		}
	}
	if v.panel != nil && ident != "" && v.panel.Ident() != ident {
		v.panel.Open(c, ident)
	}
	return v.panel
}

// ---- render ----

func (v *View) Render(c *app.Ctx, sz app.Size) []tern.Element {
	ident := v.shown(c)
	if ident == "" {
		return v.renderUnpinned(c, sz)
	}
	return v.renderPinned(c, sz, ident)
}

func (v *View) renderUnpinned(c *app.Ctx, sz app.Size) []tern.Element {
	out := []tern.Element{v.invite(c, sz)}
	all, st := c.Store.Issues()
	switch {
	case !st.Loaded && st.Err != nil:
		return append(out, kit.Failed("issues", st.Err))
	case !st.Loaded:
		return append(out, kit.Loading("your issues"))
	}
	q := c.Store.QueryContext()
	l := Overview(all, q)
	now := c.Store.Now()
	who := "you"
	if me, _ := c.Store.Me(); me.Name != "" {
		who = me.Name
	}
	rows := max(sz.Rows/3, 8)
	variant := kit.VariantFor(sz)
	list := func(key string, xs []*domain.Issue, offset int, empty string) tern.Element {
		if len(xs) == 0 {
			return caption("empty", empty)
		}
		lines := make([]tern.Element, 0, len(xs))
		for i, is := range xs {
			i, ident := i, is.Identifier
			lines = append(lines, kit.IssueLine(q, is, now, kit.LineOpts{Variant: variant, ShowStatus: true, Running: q.Running[is.ID],
				Selected: v.cursor == offset+i, OnClick: func(*tern.Action) {
					if v.cursor == offset+i { // a click on the selected row pins it
						v.pin(c, ident)
					}
					v.cursor = offset + i
					c.Redraw()
				}}))
		}
		return ui.Scroll{Common: ui.Common{Key: key, Max: &ui.Bounds{H: ui.Lines(float64(rows) * 1.4)}}, Gap: ui.GapNone, Children: lines}
	}
	sec := func(key, title string, n int, body tern.Element) tern.Element {
		return ui.Col{Common: ui.Common{Key: key}, Gap: ui.GapXS, Children: []tern.Element{
			ui.Row{Common: ui.Common{Key: "h", Role: kit.RoleSection + ".head"}, Gap: ui.GapSM, Align: ui.AlignCenter, Children: []tern.Element{
				ui.Text{Common: ui.Common{Key: "t", Role: "mc.win.unpinned"}, Text: title, Lines: 1}, caption("n", fmt.Sprint(n))}},
			body}}
	}
	mineEmpty := fmt.Sprintf("Nothing open is assigned to you (%s) or to agents you own.", who)
	out = append(out,
		sec("mine", "Assigned to you", len(l.Mine), list("minet", l.Mine, 0, mineEmpty)),
		sec("wip", "In progress", len(l.InProgress), list("wipt", l.InProgress, len(l.Mine), "Nothing else is in progress in this workspace.")),
	)
	return out
}

// invite is the designed empty state: what a pin is, the one-key prompt, the picker.
func (v *View) invite(c *app.Ctx, sz app.Size) tern.Element {
	text := "Press p and type a number like 42 or an identifier like NW-42, or P to pick from your issues. The pin belongs to this Tern pane only."
	if sz.Density == app.Compact {
		text = "p then 42 or NW-42 · P picks from your issues. Local to this pane."
	}
	title := "Pin this window's ticket"
	if pin, ok := c.Store.Pins().Get(c.Window); ok {
		title = "Change this window's pin (now " + pinLabel(pin) + ")"
		text = "Type a number like 42 or an identifier like NW-42; esc keeps the current pin."
	}
	e := ui.Empty{CommonWithoutTitle: ui.CommonWithoutTitle{Key: "invite"}, Variant: ui.EmptyCenter, Icon: new(ui.IconName("pin")),
		Title: ui.T(title), Text: ui.T(text)}
	switch {
	case v.prompt != nil:
		e.Children = []tern.Element{v.promptNode(c)}
	case v.pinning != "":
		e.Children = []tern.Element{ui.Row{Common: ui.Common{Key: "busy"}, Gap: ui.GapSM, Align: ui.AlignCenter,
			Children: []tern.Element{ui.Spinner{}, ui.Text{Spans: []ui.Span{kit.Muted("Pinning "), kit.Mono(v.pinning), kit.Muted("…")}}}}}
	default:
		e.Children = []tern.Element{ui.Row{Common: ui.Common{Key: "acts"}, Gap: ui.GapSM, Justify: ui.JustifyEnd, Children: []tern.Element{
			ui.Button{Common: ui.Common{Key: "pick", OnClick: func(*tern.Action) { v.openPick(c); c.Redraw() }}, Text: "Pick from list…", Keys: []string{"shift", "P"}},
			ui.Button{Common: ui.Common{Key: "pin", OnClick: func(*tern.Action) { v.prompt = kit.NewLine("", false); c.Redraw() }}, Text: "Pin a ticket…", Keys: []string{"p"}, Variant: ui.ButtonPrimary},
		}}}
	}
	return e
}

// promptNode is the input plus a live resolution of what enter will pin.
func (v *View) promptNode(c *app.Ctx) tern.Element {
	in := v.prompt.Node("pinq", "42 or NW-42")
	var line []ui.Span
	ws, _ := c.Store.Workspace()
	if v.prompt.Empty() {
		line = []ui.Span{kit.Muted("Bare numbers use the workspace prefix "), kit.Mono(orDash(ws.IssuePrefix))}
	} else if ident, err := ResolveIdent(v.prompt.String(), ws.IssuePrefix); err != nil {
		line = []ui.Span{kit.Sp(err.Error(), "warning")}
	} else if is := cachedByIdent(c, ident); is != nil {
		q := c.Store.QueryContext()
		line = []ui.Span{kit.Mono(ident), kit.Muted("  "), kit.Sp(kit.Trunc(is.Title, 60), ""), kit.Muted("  "), kit.StatusSpan(q, is)}
	} else {
		line = []ui.Span{kit.Mono(ident), kit.Muted("  not in the cache: enter asks the server")}
	}
	return ui.Col{Common: ui.Common{Key: "prompt", Min: &ui.Bounds{W: ui.Ch(36)}}, Gap: ui.GapXS, Children: []tern.Element{in, ui.Text{Common: ui.Common{Key: "res"}, Spans: line}}}
}

func orDash(s string) string {
	if s == "" {
		return "—"
	}
	return s
}

func cachedByIdent(c *app.Ctx, ident string) *domain.Issue {
	all, _ := c.Store.Issues()
	for i := range all {
		if all[i].Identifier == ident {
			return &all[i]
		}
	}
	return nil
}

func (v *View) renderPinned(c *app.Ctx, sz app.Size, ident string) []tern.Element {
	is, st := c.Store.Issue(ident)
	if is.ID == "" {
		switch {
		case st.Err != nil:
			return []tern.Element{v.strip(c, sz, ident), kit.Failed(ident, st.Err)}
		default:
			return []tern.Element{v.strip(c, sz, ident), kit.Loading(ident)}
		}
	}
	q := c.Store.QueryContext()
	g := v.glance(c, q, &is)
	out := []tern.Element{v.strip(c, sz, ident)}
	if v.prompt != nil || v.pinning != "" { // changing the pin: the prompt sits on top, the pin stays until enter
		out = append([]tern.Element{v.invite(c, sz)}, out...)
	}
	panel := v.ensurePanel(c, is.Identifier)
	if sz.Density == app.Wide && panel != nil {
		out = append(out, ui.Row{Common: ui.Common{Key: "md"}, Gap: ui.GapLG, Align: ui.AlignStart, Children: []tern.Element{
			ui.Col{Common: ui.Common{Key: "now", Grow: 1, Basis: ui.BasisFrac(0), Min: &ui.Bounds{W: ui.Ch(48)}, Max: &ui.Bounds{W: ui.Ch(64)}}, Children: []tern.Element{g.ticket(sz, false)}},
			ui.Col{Common: ui.Common{Key: "detail", Grow: 2, Basis: ui.BasisFrac(0)}, Children: []tern.Element{panel.Render(c, sz)}},
		}})
		return out
	}
	out = append(out, g.ticket(sz, false))
	if panel != nil {
		out = append(out, ui.Rule{Common: ui.Common{Key: "full"}, Label: ui.Spans(kit.Muted("Full detail"))}, panel.Render(c, sz))
	}
	return out
}

// strip is the window's own head line: pinned or peeking, where n/p goes, and pointer buttons for it.
func (v *View) strip(c *app.Ctx, sz app.Size, ident string) tern.Element {
	pin, pinned := c.Store.Pins().Get(c.Window)
	all, _ := c.Store.Issues()
	set, setName := CycleSet(all, c.Store.QueryContext())
	pos := slices.IndexFunc(set, func(x *domain.Issue) bool { return x.Identifier == ident })
	var lead []tern.Element
	if v.peek != "" {
		lead = append(lead, kit.Badge("mode", "Peeking", ui.TonePending))
		if pinned {
			lead = append(lead, caption("pin", "pin stays "+pinLabel(pin)))
		} else {
			lead = append(lead, caption("pin", "nothing pinned"))
		}
	} else {
		text := "Pinned to this window"
		if sz.Density == app.Compact {
			text = "Pinned here"
		}
		lead = append(lead, ui.Icon{Common: ui.Common{Key: "i", Role: "mc.win.pin"}, Name: "pin"}, ui.Text{Common: ui.Common{Key: "mode", Role: "mc.win.unpinned"}, Text: text, Lines: 1})
	}
	end := []tern.Element{}
	if len(set) > 0 {
		where := fmt.Sprintf("%d %s", len(set), setName)
		if pos >= 0 {
			where = fmt.Sprintf("%d of %d %s", pos+1, len(set), setName)
			if sz.Density == app.Compact {
				where = fmt.Sprintf("%d/%d", pos+1, len(set))
			}
		}
		end = append(end,
			ui.Button{Common: ui.Common{Key: "prev", Title: "Previous (p)", OnClick: func(*tern.Action) { v.cycle(c, ident, -1); c.Redraw() }}, Icon: "arrow-left", Variant: ui.ButtonQuiet, Size: ui.SizeSM},
			caption("where", where),
			ui.Button{Common: ui.Common{Key: "next", Title: "Next (n)", OnClick: func(*tern.Action) { v.cycle(c, ident, 1); c.Redraw() }}, Icon: "arrow-right", Variant: ui.ButtonQuiet, Size: ui.SizeSM})
	}
	if v.peek != "" {
		end = append(end, ui.Button{Common: ui.Common{Key: "pinthis", OnClick: func(*tern.Action) { v.pin(c, ident) }}, Text: "Pin this", Icon: "pin", Keys: []string{"⇧P"}, Size: ui.SizeSM})
	}
	return ui.Row{Common: ui.Common{Key: "strip", Role: "mc.win.strip"}, Gap: ui.GapSM, Align: ui.AlignCenter, Wrap: true, Children: []tern.Element{
		ui.Row{Common: ui.Common{Key: "l"}, Gap: ui.GapSM, Align: ui.AlignCenter, Children: lead},
		ui.Row{Common: ui.Common{Key: "r", Grow: 1}, Gap: ui.GapXS, Align: ui.AlignCenter, Justify: ui.JustifyEnd, Children: end},
	}}
}

// ---- overlay, keys ----

func (v *View) Overlay(c *app.Ctx, sz app.Size) tern.Element {
	if v.pick.Open() {
		return v.pick.Overlay()
	}
	if v.panel != nil && v.shown(c) != "" {
		return v.panel.Overlay(c, sz)
	}
	return nil
}

// openPick lists your open issues first, then in-progress work, then the most recently updated rest.
func (v *View) openPick(c *app.Ctx) {
	all, _ := c.Store.Issues()
	q := c.Store.QueryContext()
	l := Overview(all, q)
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
	recent := make([]*domain.Issue, 0, len(all))
	for i := range all {
		recent = append(recent, &all[i])
	}
	slices.SortFunc(recent, func(a, b *domain.Issue) int { return b.UpdatedAt.Compare(a.UpdatedAt.Time) })
	for _, is := range recent[:min(len(recent), 60)] {
		add(is, "updated "+kit.Ago(is.UpdatedAt.Time, c.Store.Now())+" ago")
	}
	cur := []string{}
	if pin, ok := c.Store.Pins().Get(c.Window); ok {
		cur = append(cur, pinLabel(pin))
	}
	v.pick = kit.OpenPick("Pin to this window", "issue", items, false, cur...)
}

// pin pins ident to this window off the input goroutine (an uncached identifier asks the server).
func (v *View) pin(c *app.Ctx, ident string) {
	v.prompt = nil
	v.pinning = ident
	c.Redraw()
	go func() {
		err := c.Store.Pins().Pin(c.Window, ident)
		v.pinning = ""
		if err != nil {
			c.Errorf("Couldn’t pin %s: %v", ident, err)
			return
		}
		if v.peek == ident {
			v.peek = ""
		}
		c.Toast("Pinned "+ident+" to this window", "success")
	}()
}

func (v *View) Key(c *app.Ctx, k tern.Key) bool {
	if v.pick.Open() {
		if v.pick.Key(k) == kit.PickChosen {
			if ch := v.pick.Chosen(); len(ch) == 1 {
				v.pin(c, ch[0])
			}
		}
		return true
	}
	if v.prompt != nil {
		switch v.prompt.Key(k) {
		case kit.Cancelled:
			v.prompt = nil
		case kit.Submitted:
			ws, _ := c.Store.Workspace()
			ident, err := ResolveIdent(v.prompt.String(), ws.IssuePrefix)
			if err != nil {
				c.Toast(err.Error(), "warning")
				return true
			}
			v.pin(c, ident)
		case kit.Ignored:
			if k.Name == "down" || (k.Ctrl && k.Name == "p") {
				v.prompt = nil
				v.openPick(c)
			}
		}
		return true
	}
	ident := v.shown(c)
	if ident == "" {
		return v.keyUnpinned(c, k)
	}
	if v.panel != nil && v.panel.Capturing() {
		return v.panel.Key(c, k)
	}
	switch {
	case k.Name == "n" && !k.Shift && !k.Ctrl:
		v.cycle(c, ident, 1)
	case k.Name == "p" && !k.Shift && !k.Ctrl:
		v.cycle(c, ident, -1)
	case k.Name == "p" && k.Shift:
		if v.peek != "" {
			v.pin(c, v.peek)
		} else {
			v.prompt = kit.NewLine("", false)
		}
	case k.Name == "u" && !k.Shift:
		if err := c.Store.Pins().Unpin(c.Window); err != nil {
			c.Errorf("Couldn’t unpin: %v", err)
		} else {
			v.peek = ""
			c.Toast("Unpinned this window", "")
		}
	case k.Name == "escape" && v.peek != "":
		v.peek = ""
	default:
		if v.panel != nil {
			return v.panel.Key(c, k)
		}
		return false
	}
	return true
}

func (v *View) cycle(c *app.Ctx, cur string, delta int) {
	all, _ := c.Store.Issues()
	set, name := CycleSet(all, c.Store.QueryContext())
	next := Step(set, cur, delta)
	if next == "" {
		c.Toast("No "+name+" to step through", "warning")
		return
	}
	if pin, ok := c.Store.Pins().Get(c.Window); ok && pinLabel(pin) == next {
		v.peek = ""
		return
	}
	v.peek = next
}

func (v *View) keyUnpinned(c *app.Ctx, k tern.Key) bool {
	flat := v.unpinnedRows(c)
	switch {
	case k.Name == "p" && k.Shift:
		v.openPick(c)
	case k.Name == "p":
		v.prompt = kit.NewLine("", false)
	case k.Name == "j" || k.Name == "down":
		v.cursor = kit.Move(v.cursor, len(flat), 1)
	case k.Name == "k" || k.Name == "up":
		v.cursor = kit.Move(v.cursor, len(flat), -1)
	case k.Name == "g" && !k.Shift:
		v.cursor = 0
	case k.Name == "g" && k.Shift:
		v.cursor = max(len(flat)-1, 0)
	case k.Name == "enter" && v.cursor < len(flat):
		v.pin(c, flat[v.cursor].Identifier)
	case k.Name == "space" && v.cursor < len(flat):
		v.peek = flat[v.cursor].Identifier
	default:
		return false
	}
	return true
}

// windowKeys are the keys the window takes before the panel; the panel's own hints for them are dropped.
var windowKeys = []string{"n", "p", "P", "⇧P", "u"}

func (v *View) Hints(c *app.Ctx) []app.Hint {
	switch {
	case v.pick.Open():
		return []app.Hint{{Keys: "type", What: "filter"}, {Keys: "↑↓", What: "move"}, {Keys: "enter", What: "pin"}, {Keys: "esc", What: "cancel"}}
	case v.prompt != nil:
		return []app.Hint{{Keys: "type", What: "42 or NW-42"}, {Keys: "enter", What: "pin"}, {Keys: "↓", What: "pick from list"}, {Keys: "esc", What: "cancel"}}
	}
	if v.shown(c) == "" {
		return []app.Hint{{Keys: "p", What: "pin…"}, {Keys: "⇧P", What: "pick"}, {Keys: "j/k", What: "move"}, {Keys: "enter", What: "pin selected"}, {Keys: "space", What: "peek"}}
	}
	if v.panel != nil && v.panel.Capturing() {
		return v.panel.Hints(c)
	}
	what := "next/prev mine"
	if all, st := c.Store.Issues(); st.Loaded {
		if _, name := CycleSet(all, c.Store.QueryContext()); name != "your open issues" {
			what = "next/prev in progress" // nothing assigned to you: n/p step the workspace's work in progress
		}
	}
	h := []app.Hint{{Keys: "n/p", What: what}}
	if v.peek != "" {
		h = append(h, app.Hint{Keys: "⇧P", What: "pin this"}, app.Hint{Keys: "esc", What: "back to pin"})
	} else {
		h = append(h, app.Hint{Keys: "⇧P", What: "change pin"}, app.Hint{Keys: "u", What: "unpin"})
	}
	if v.panel != nil {
		for _, x := range v.panel.Hints(c) {
			if !slices.Contains(windowKeys, x.Keys) {
				h = append(h, x)
			}
		}
	}
	return h
}

// ---- glance: what matters first ----

type glance struct {
	c        *app.Ctx
	q        *query.Context
	is       *domain.Issue
	age      StatusAge
	check    []ChecklistItem
	kids     []domain.Issue
	blockers []domain.IssueBlocker
	comments []domain.Comment
	prs      []domain.PullRequest
	run      *domain.Task
	running  bool
}

func (v *View) glance(c *app.Ctx, q *query.Context, is *domain.Issue) *glance {
	g := &glance{c: c, q: q, is: is, check: Checklist(is.Desc()), running: q.Active[is.ID]}
	tl, tst := c.Store.Timeline(is.ID)
	g.age = TimeInStatus(is, tl, tst.Loaded)
	g.kids, _ = c.Store.Children(is.ID)
	for _, b := range is.BlockedBy {
		if !b.Closed {
			g.blockers = append(g.blockers, b)
		}
	}
	cs, _ := c.Store.Comments(is.ID)
	g.comments = LatestComments(cs, 2)
	prs, _ := c.Store.PullRequests(is.ID)
	g.prs = prs.PullRequests
	if runs, _ := c.Store.TaskRuns(is.ID); len(runs) > 0 {
		g.run = &runs[0]
	}
	return g
}

func (g *glance) ageText() string {
	s := kit.Span(g.c.Store.Now().Sub(g.age.Since))
	if !g.age.Exact {
		return "~" + s
	}
	return s
}

func blockerIdents(bs []domain.IssueBlocker) string {
	ids := make([]string, len(bs))
	for i, b := range bs {
		ids[i] = b.Identifier
	}
	return strings.Join(ids, ", ")
}
