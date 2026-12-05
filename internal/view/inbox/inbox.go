// Package inbox is the Inbox view (id "inbox"): the viewer's notifications grouped one row per issue,
// with the web's tabs (inbox / snoozed / archived), kinds and labels, filters, read/archive/snooze/
// unsubscribe/delete actions and J/K/E/U keys, the selected issue in the shared IssuePanel. Under a shell
// with its own reading pane (Size.Master) it is the message list alone (master.go). The server keeps the
// inbox for people: under an agent task token it answers 403 and the view says so (needpat).
package inbox

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/stencil-hq/tern-sdk/go/tern"
	"github.com/stencil-hq/tern-sdk/go/tern/el"
	"github.com/stencil-hq/tern-sdk/go/tern/ui"

	"github.com/theblazehen/tern-multica/internal/api"
	"github.com/theblazehen/tern-multica/internal/app"
	"github.com/theblazehen/tern-multica/internal/domain"
	"github.com/theblazehen/tern-multica/internal/kit"
	"github.com/theblazehen/tern-multica/internal/store"
	"github.com/theblazehen/tern-multica/internal/store/query"
	"github.com/theblazehen/tern-multica/internal/view/needpat"
)

func init() { app.RegisterView("inbox", func() app.View { return New() }) }

// Tabs of the page (K/inbox/selection-store.ts).
const (
	TabInbox    = "inbox"
	TabSnoozed  = "snoozed"
	TabArchived = "archived"
)

var tabOrder = []string{TabInbox, TabSnoozed, TabArchived}

// View is the inbox page.
type View struct {
	mu sync.Mutex

	tab     string
	sel     map[string]string // selected row key per tab
	selIdx  map[string]int    // last index per tab (keeps the neighbour selected when a row leaves)
	detail  bool              // keys go to the issue panel (compact: drilled in)
	master  bool              // the last render was the mail layout's message list (Size.Master)
	filters Filters
	pinned  string // the row the reader opened: survives the unread filter

	panel     app.IssuePanel
	readTimer *time.Timer // a pending delayed mark-read (skimming in the mail layout)

	pick    *kit.Pick
	pickFor string // "snooze", "dims", "dim:<name>", "received", "more"
	pickRow *target
	confirm *confirm
	undo    *undoStep
}

// target is what an action applies to: an item id and its issue (both from the selected row).
type target struct {
	itemID, issueID, label string
}

type confirm struct {
	head, text, verb string
	danger           bool
	run              func()
}

type undoStep struct {
	label string
	run   func(ctx context.Context) error
}

// New builds the view.
func New() *View {
	return &View{tab: TabInbox, sel: map[string]string{}, selIdx: map[string]int{}}
}

// ID implements app.View.
func (*View) ID() string { return "inbox" }

// Title implements app.View.
func (*View) Title() string { return "Inbox" }

// Badge is the server's unread count (the web's number next to Inbox); none when unavailable.
func (*View) Badge(c *app.Ctx) string {
	n, st := c.Store.InboxUnread()
	if st.Err != nil || !st.Loaded || n == 0 {
		return ""
	}
	return strconv.FormatInt(n, 10)
}

// Capturing implements app.View.
func (v *View) Capturing() bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.capturing()
}

func (v *View) capturing() bool {
	return v.pick.Open() || v.confirm != nil || (v.detail && v.panel != nil && v.panel.Capturing())
}

// Open selects the inbox row of an issue (by identifier or id) and shows it.
func (v *View) Open(c *app.Ctx, ident string) bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	for _, r := range v.rows(c) {
		if r.Item.Issue() == ident || (r.Item.IssueIdentifier != nil && *r.Item.IssueIdentifier == ident) {
			v.tab = TabInbox
			v.choose(c, r.Key(), true)
			return true
		}
	}
	return false
}

// ---- data ----

type names struct{ q *query.Context }

func (n names) Actor(typ, id string) string {
	if typ == "system" || id == "" {
		return "Multica"
	}
	return n.q.ActorName(typ, id)
}
func (n names) Status(key string) string { return n.q.StatusName(key) }

// rows are the current tab's issue rows (inbox and archived), nil for snoozed.
func (v *View) rows(c *app.Ctx) []Row {
	now := c.Store.Now()
	switch v.tab {
	case TabInbox:
		items, _ := c.Store.Inbox()
		return Rows(items, v.filters, now, v.pinned)
	case TabArchived:
		page, _ := c.Store.InboxArchived()
		return Rows(page.Items, v.filters, now, "")
	}
	return nil
}

func (v *View) snoozed(c *app.Ctx) []domain.SnoozedItem {
	l, _ := c.Store.InboxSnoozed()
	out := slices.Clone(l)
	slices.SortStableFunc(out, func(a, b domain.SnoozedItem) int { return a.SnoozedUntil.Compare(b.SnoozedUntil.Time) })
	return out
}

func (v *View) state(c *app.Ctx) store.State {
	switch v.tab {
	case TabSnoozed:
		_, st := c.Store.InboxSnoozed()
		return st
	case TabArchived:
		_, st := c.Store.InboxArchived()
		return st
	}
	_, st := c.Store.Inbox()
	return st
}

// keys lists the tab's row keys in display order.
func (v *View) keys(c *app.Ctx) []string {
	if v.tab == TabSnoozed {
		var ks []string
		for _, s := range v.snoozed(c) {
			ks = append(ks, s.IssueID)
		}
		return ks
	}
	var ks []string
	for _, r := range v.rows(c) {
		ks = append(ks, r.Key())
	}
	return ks
}

// cursor resolves the selection: the remembered key, else the row now at the remembered index (the
// neighbour after the selected row left), else the first.
func (v *View) cursor(keys []string) int {
	if len(keys) == 0 {
		return -1
	}
	if i := slices.Index(keys, v.sel[v.tab]); i >= 0 {
		v.selIdx[v.tab] = i
		return i
	}
	i := min(v.selIdx[v.tab], len(keys)-1)
	v.sel[v.tab] = keys[i]
	return i
}

func (v *View) selectedRow(c *app.Ctx) (Row, bool) {
	rows := v.rows(c)
	keys := make([]string, len(rows))
	for i, r := range rows {
		keys[i] = r.Key()
	}
	if i := v.cursor(keys); i >= 0 {
		return rows[i], true
	}
	return Row{}, false
}

func (v *View) selectedSnoozed(c *app.Ctx) (domain.SnoozedItem, bool) {
	l := v.snoozed(c)
	keys := make([]string, len(l))
	for i, s := range l {
		keys[i] = s.IssueID
	}
	if i := v.cursor(keys); i >= 0 {
		return l[i], true
	}
	return domain.SnoozedItem{}, false
}

// choose selects a row key; open=true is the reader opening it: the panel shows it and an unread
// inbox row is marked read (its whole issue group, as the server does).
func (v *View) choose(c *app.Ctx, key string, open bool) { v.chooseAfter(c, key, open, 0) }

// chooseAfter is choose with the mark-read delayed until the cursor has rested on the row that long.
func (v *View) chooseAfter(c *app.Ctx, key string, open bool, delay time.Duration) {
	v.sel[v.tab] = key
	if i := slices.Index(v.keys(c), key); i >= 0 {
		v.selIdx[v.tab] = i
	}
	if !open {
		return
	}
	v.pinned = key
	v.markOpened(c, delay)
}

// markOpened marks the selected inbox row read as the reader opens it, at once or, with a delay, only if
// the cursor still rests on it then (rows passed over while skimming stay unread).
func (v *View) markOpened(c *app.Ctx, delay time.Duration) {
	v.cancelRead()
	if v.tab != TabInbox {
		return
	}
	r, ok := v.selectedRow(c)
	if !ok || !r.Unread() {
		return
	}
	id, key := r.Item.ID, r.Key()
	mark := func() {
		if err := c.Store.MarkInboxRead(context.Background(), id, true); err != nil {
			c.Errorf("Failed to mark as read: %v", err)
		}
	}
	if delay <= 0 {
		go mark()
		return
	}
	var t *time.Timer
	t = time.AfterFunc(delay, func() {
		v.mu.Lock()
		due := v.readTimer == t && v.tab == TabInbox && v.sel[TabInbox] == key
		if due {
			v.readTimer = nil
		}
		v.mu.Unlock()
		if due {
			mark()
		}
	})
	v.readTimer = t
}

func (v *View) move(c *app.Ctx, delta int) {
	keys := v.keys(c)
	i := v.cursor(keys)
	if i < 0 {
		return
	}
	j := kit.Move(i, len(keys), delta)
	if j != i || v.pinned != keys[j] {
		v.chooseAfter(c, keys[j], true, v.skimDelay())
	}
}

// ---- panel ----

func (v *View) ensurePanel() app.IssuePanel {
	if v.panel == nil && app.NewIssuePanel != nil {
		v.panel = app.NewIssuePanel()
	}
	return v.panel
}

// issueIdent is the identifier the panel opens for the selection: the row's identifier, else its issue
// uuid ("" when it has no issue).
func (v *View) issueIdent(c *app.Ctx) string {
	ident, id := v.rowIssue(c)
	if ident != "" {
		return ident
	}
	return id
}

// rowIssue is the selected row's issue: its identifier when the item carries one, and its uuid.
func (v *View) rowIssue(c *app.Ctx) (ident, id string) {
	if v.tab == TabSnoozed {
		if s, ok := v.selectedSnoozed(c); ok {
			return deref(s.IssueIdentifier), s.IssueID
		}
		return "", ""
	}
	if r, ok := v.selectedRow(c); ok {
		return deref(r.Item.IssueIdentifier), r.Item.Issue()
	}
	return "", ""
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// Selected implements app.Selector: the issue open in the panel while it has focus (it may have moved to
// a sub-issue or blocker), else the selected group's issue by identifier (resolved through the issue
// cache when the item lacks one; the uuid until it loads); "" when the row has no issue.
func (v *View) Selected(c *app.Ctx) string {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.detail && v.panel != nil && v.panel.Ident() != "" {
		return v.panel.Ident()
	}
	ident, id := v.rowIssue(c)
	if ident != "" || id == "" {
		return ident
	}
	if is, _ := c.Store.Issue(id); is.Identifier != "" {
		return is.Identifier
	}
	return id
}

func (v *View) syncPanel(c *app.Ctx) app.IssuePanel {
	p := v.ensurePanel()
	if p == nil {
		return nil
	}
	if id := v.issueIdent(c); id != "" && p.Ident() != id {
		p.Open(c, id)
	}
	return p
}

// ---- render ----

// Render implements app.View.
func (v *View) Render(c *app.Ctx, sz app.Size) []tern.Element {
	v.mu.Lock()
	defer v.mu.Unlock()

	_, ist := c.Store.Inbox()
	v.master = sz.Master
	if needpat.Is(ist.Err) {
		v.detail = false
		return []tern.Element{kit.Head("Inbox", ""), needpat.Card(c, "inbox", "a person’s notifications", ist.Err)}
	}
	if sz.Master {
		v.detail = false
		return v.renderMaster(c, sz)
	}

	head := v.head(c)
	if sz.Density == app.Compact && v.detail {
		return []tern.Element{head, v.detailPane(c, sz)}
	}
	list := []tern.Element{v.tabsNode(c)}
	if v.tab != TabSnoozed {
		list = append(list, v.filterStrip(c))
	}
	list = append(list, v.listRows(c, sz, pageSize(sz)))
	switch sz.Density {
	case app.Wide:
		// The web's inbox: the message list in a fixed column (its 280-320 px panel, wider here for the
		// avatar and the second line), the issue in the rest.
		lw := min(64, max(46, sz.Cols*2/5))
		left := ui.Col{Common: ui.Common{Key: "list", Role: "mc.inbox.list", Min: &ui.Bounds{W: ui.Ch(float64(lw))}, Max: &ui.Bounds{W: ui.Ch(float64(lw))}}, Gap: ui.GapSM, Children: list}
		dw := sz.Cols - lw - 4
		right := ui.Col{Common: ui.Common{Key: "detail", Grow: 1, Basis: ui.BasisFrac(0)}, Children: []tern.Element{v.detailPane(c, app.Size{Cols: dw, Rows: sz.Rows, Density: app.DensityFor(dw)})}}
		return []tern.Element{head, ui.Row{Common: ui.Common{Key: "md"}, Align: ui.AlignStretch, Gap: ui.GapLG, Children: []tern.Element{left, right}}}
	case app.Normal:
		out := append([]tern.Element{head}, list...)
		return append(out, v.detailPane(c, sz))
	}
	return append([]tern.Element{head}, list...)
}

func (v *View) head(c *app.Ctx) tern.Element {
	meta := ""
	if n, st := c.Store.InboxUnread(); st.Loaded && st.Err == nil {
		meta = fmt.Sprintf("%d unread", n)
	}
	more := ui.Button{Common: ui.Common{Key: "more", Title: "More actions (.)", Aria: "More actions", OnClick: func(*tern.Action) {
		v.mu.Lock()
		v.openMore()
		v.mu.Unlock()
		c.Redraw()
	}}, Icon: ui.IconMore, Variant: ui.ButtonQuiet, Size: ui.SizeSM}
	return kit.Head("Inbox", meta, more)
}

func (v *View) tabsNode(c *app.Ctx) tern.Element {
	items, _ := c.Store.Inbox()
	page, _ := c.Store.InboxArchived()
	sn, _ := c.Store.InboxSnoozed()
	now := c.Store.Now()
	counts := map[string]int{TabInbox: len(Rows(items, Filters{}, now, "")), TabSnoozed: len(sn), TabArchived: len(groupRows(page.Items))}
	labels := map[string]string{TabInbox: "Inbox", TabSnoozed: "Snoozed", TabArchived: "Archived"}
	var tabs []ui.Tab
	for _, t := range tabOrder {
		n := counts[t]
		tabs = append(tabs, ui.Tab{ID: t, Label: ui.T(labels[t]), Count: &n})
	}
	return ui.Tabs{Common: ui.Common{Key: "itabs", OnSelect: func(e *tern.Select) {
		v.mu.Lock()
		v.setTab(e.Item)
		v.mu.Unlock()
		c.Redraw()
	}}, Items: tabs, Active: v.tab, Variant: ui.TabsSegmented}
}

func (v *View) setTab(t string) {
	if slices.Contains(tabOrder, t) {
		v.tab, v.detail = t, false
	}
}

// typeGroupLabels are the web's type filter labels.
var typeGroupLabels = map[string]string{"mention": "Mentions", "comment": "Comments & reactions", "assign": "Assignments & subscriptions",
	"review": "Review requests", "change": "Issue changes", "run": "Agent runs", "system": "System"}

var dimLabels = map[string]string{DimType: "Type", DimActor: "From", DimStatus: "Status", DimPriority: "Priority", DimProject: "Project",
	DimAssignee: "Assignee", DimLabel: "Label", DimDue: "Due date"}

var receivedLabels = map[string]string{"today": "Today", "last_7_days": "Last 7 days", "last_30_days": "Last 30 days"}

var dueLabels = map[string]string{"overdue": "Overdue", "today": "Due today", "this_week": "Due this week", "next_7_days": "Due in 7 days", "none": "No due date"}

// valueLabel names a filter value for chips and pickers.
func valueLabel(q *query.Context, dim, val string) string {
	n := names{q}
	switch dim {
	case DimType:
		return typeGroupLabels[val]
	case DimActor:
		if val == "system" {
			return "Multica"
		}
		typ, id, _ := strings.Cut(val, ":")
		return n.Actor(typ, id)
	case DimStatus:
		return q.StatusName(val)
	case DimPriority:
		return priorityLabels[val]
	case DimProject:
		if val == noneValue {
			return "No project"
		}
		if p := q.Projects[val]; p != nil {
			return p.Title
		}
	case DimAssignee:
		if val == noneValue {
			return "Unassigned"
		}
		typ, id, _ := strings.Cut(val, ":")
		return n.Actor(typ, id)
	case DimLabel:
		if l := q.Labels[val]; l != nil {
			return l.Name
		}
	case DimDue:
		return dueLabels[val]
	}
	return val
}

func (v *View) filterStrip(c *app.Ctx) tern.Element {
	q := c.Store.QueryContext()
	btn := func(key, text string, on bool, click func()) tern.Element {
		return ui.Button{Common: ui.Common{Key: key, OnClick: func(*tern.Action) {
			v.mu.Lock()
			click()
			v.mu.Unlock()
			c.Redraw()
		}}, Text: text, On: on, Variant: ui.ButtonQuiet, Size: ui.SizeSM}
	}
	kids := []tern.Element{
		ui.Button{Common: ui.Common{Key: "addf", OnClick: func(*tern.Action) {
			v.mu.Lock()
			v.openDims(c)
			v.mu.Unlock()
			c.Redraw()
		}}, Icon: ui.IconFunnel, Text: "Filter", Keys: []string{"f"}, Variant: ui.ButtonQuiet, Size: ui.SizeSM},
		btn("unread", "Unread", v.filters.UnreadOnly, func() { v.filters.UnreadOnly = !v.filters.UnreadOnly }),
	}
	for _, d := range Dimensions {
		vals := v.filters.Values[d]
		if len(vals) == 0 {
			continue
		}
		var ls []string
		for _, x := range vals {
			ls = append(ls, valueLabel(q, d, x))
		}
		verb := " "
		if v.filters.Negated[d] {
			verb = " is not "
		}
		dim := d
		kids = append(kids, btn("f-"+d, dimLabels[d]+":"+verb+kit.Trunc(strings.Join(ls, ", "), 28)+"  ×", true, func() { v.filters = v.filters.Set(dim, nil, false) }))
	}
	if v.filters.Received != "" {
		kids = append(kids, btn("f-recv", "Received: "+receivedLabels[v.filters.Received]+"  ×", true, func() { v.filters.Received = "" }))
	}
	if v.filters.Active() > 0 {
		kids = append(kids, btn("clear", "Clear", false, func() { v.filters = Filters{} }))
	}
	return ui.Row{Common: ui.Common{Key: "filters"}, Gap: ui.GapXS, Align: ui.AlignCenter, Wrap: true, Children: kids}
}

// backAt is "in 2h · 15:42" / "Thu 09:00".
func backAt(t, now time.Time) string {
	if t.IsZero() {
		return "—"
	}
	t = t.Local()
	if t.Sub(now) < 24*time.Hour {
		return kit.Ago(t, now) + " · " + t.Format("15:04")
	}
	return t.Format("Mon 2 Jan 15:04")
}

// detailPane is the selected issue's notifications (the web's inbox bar) over the shared issue panel.
func (v *View) detailPane(c *app.Ctx, sz app.Size) tern.Element {
	var kids []tern.Element
	if sz.Density == app.Compact && v.detail {
		kids = append(kids, ui.Button{Common: ui.Common{Key: "back", Title: "Back to the inbox (esc)", OnClick: func(*tern.Action) {
			v.mu.Lock()
			v.detail = false
			v.mu.Unlock()
			c.Redraw()
		}}, Icon: ui.IconBack, Text: "Inbox", Keys: []string{"esc"}, Variant: ui.ButtonQuiet, Size: ui.SizeSM})
	}
	if v.tab == TabSnoozed {
		s, ok := v.selectedSnoozed(c)
		if !ok {
			return kit.Empty("Select an issue", "Its snooze and the issue show here.")
		}
		back := "Back " + backAt(s.SnoozedUntil.Time, c.Store.Now())
		kids = append(kids, ui.Col{Common: ui.Common{Key: "note", Role: roleNote}, Gap: ui.GapNone, Children: []tern.Element{
			ui.Row{Common: ui.Common{Key: "n0", Role: roleNoteLine}, Align: ui.AlignCenter, Children: []tern.Element{
				iconFace("snoozed", back, ui.IconClock, ui.SizeSM),
				ui.Text{Common: ui.Common{Key: "t", Grow: 1, Basis: ui.BasisFrac(0)}, Spans: []ui.Span{kit.Sp(back, "strong"), kit.Muted("  Returns early if you're @mentioned, assigned, or a run fails.")}, Lines: 1, Truncate: ui.TruncateEnd},
			}},
			v.actionButtons(c, v.cardActs(c, Row{})),
		}})
	} else {
		r, ok := v.selectedRow(c)
		if !ok {
			return kit.Empty("Select a notification", "Its issue opens here.")
		}
		kids = append(kids, v.noteCard(c, r))
		if r.Item.Issue() == "" {
			return ui.Col{Common: ui.Common{Key: "pane"}, Gap: ui.GapMD, Children: kids}
		}
	}
	if p := v.syncPanel(c); p != nil {
		kids = append(kids, p.Render(c, sz))
	} else {
		kids = append(kids, ui.Text{Common: ui.Common{Key: "nopanel"}, Spans: []ui.Span{kit.Muted("Issue detail is not available in this build.")}})
	}
	return ui.Col{Common: ui.Common{Key: "pane"}, Gap: ui.GapMD, Children: kids}
}

type act struct {
	key, text string
	run       func(*app.Ctx)
}

// actionButtons is the inbox bar's buttons: the first is the primary action (Archive, like the web's dark
// Archive button), the second outlined, the rest quiet.
func (v *View) actionButtons(c *app.Ctx, acts []act) tern.Element {
	var bs []tern.Element
	for i, a := range acts {
		run := a.run
		variant := ui.ButtonQuiet
		switch i {
		case 0:
			variant = ui.ButtonPrimary
		case 1:
			variant = ui.ButtonDefault
		}
		keys := []string{a.key}
		if a.key != strings.ToLower(a.key) { // "E" is shift+e: draw ⇧ E like the toolbar, not a second E
			keys = []string{"shift", strings.ToLower(a.key)}
		}
		bs = append(bs, ui.Button{Common: ui.Common{Key: "a-" + a.key, OnClick: func(*tern.Action) {
			v.mu.Lock()
			run(c)
			v.mu.Unlock()
			c.Redraw()
		}}, Text: a.text, Keys: keys, Variant: variant, Size: ui.SizeSM})
	}
	return ui.Row{Common: ui.Common{Key: "acts", Role: "mc.inbox.note.acts"}, Align: ui.AlignCenter, Wrap: true, Children: bs}
}

// noteCard is the selected issue's notifications (the web's inbox bar): one line per notification, newest
// first (actor avatar, unread dot, who and what happened, age), then the row's actions.
func (v *View) noteCard(c *app.Ctx, r Row) tern.Element {
	n := names{c.Store.QueryContext()}
	now := c.Store.Now()
	line := func(it domain.InboxItem, key string) tern.Element {
		who, kind := actor(n, &it)
		kids := []tern.Element{face(who, kind, ui.SizeSM)}
		if !it.Read {
			kids = append(kids, el.Span{Common: ui.Common{Key: "dot", Title: "Unread"}, Class: "mc-unread"})
		}
		style := detailStyle(it.Type)
		kids = append(kids,
			ui.Text{Common: ui.Common{Key: "t", Grow: 1, Basis: ui.BasisFrac(0), Title: TypeLabel(it.Type)}, Lines: 1, Wrap: ui.WrapNone, Truncate: ui.TruncateEnd,
				Spans: []ui.Span{kit.Sp(who, "strong"), kit.Sp("  "+DetailLabel(&it, n), style)}},
			caption("age", kit.AgoShort(it.CreatedAt.Time, now)))
		return ui.Row{Common: ui.Common{Key: key, Role: roleNoteLine}, Align: ui.AlignCenter, Children: kids}
	}
	var kids []tern.Element
	if r.Item.Issue() == "" {
		kids = append(kids, ui.Text{Common: ui.Common{Key: "head", Role: kit.RoleHeading}, Text: r.Item.Title, Lines: 1, Truncate: ui.TruncateEnd})
	}
	for i, it := range r.Group {
		if i == 6 {
			kids = append(kids, caption("more", fmt.Sprintf("%d earlier notifications", len(r.Group)-6)))
			break
		}
		kids = append(kids, line(it, "n"+strconv.Itoa(i)))
	}
	if r.Item.Issue() == "" && r.Item.Body != nil && *r.Item.Body != "" {
		kids = append(kids, ui.Text{Common: ui.Common{Key: "body"}, Wrap: ui.WrapWord, Text: *r.Item.Body})
	}
	kids = append(kids, v.actionButtons(c, v.cardActs(c, r)))
	return ui.Col{Common: ui.Common{Key: "note", Role: roleNote}, Gap: ui.GapNone, Children: kids}
}

// cardActs is the inbox bar's actions for a row of the current tab (the snoozed tab ignores r). The bar draws
// them as buttons with keycaps, and while keys go to the issue panel those keys still act on the notification.
func (v *View) cardActs(c *app.Ctx, r Row) []act {
	switch v.tab {
	case TabSnoozed:
		return []act{{"u", "Bring back now", v.unsnooze}, {"h", "Change time", func(c *app.Ctx) { v.openSnooze(c) }}}
	case TabArchived:
		return []act{{"e", "Move back to Inbox", v.archive}, {"d", "Delete", v.askDelete}}
	}
	read := "Mark unread"
	if r.Unread() {
		read = "Mark read"
	}
	acts := []act{{"e", "Archive", v.archive}, {"h", "Snooze", func(c *app.Ctx) { v.openSnooze(c) }}, {"u", read, v.toggleRead}}
	if r.Item.Issue() != "" {
		acts = append(acts, act{"E", "Unsubscribe & archive", v.unsubscribeArchive})
	}
	return acts
}

// detailActs is the bar's actions for the selection while the issue panel has the keys (nil without a row).
func (v *View) detailActs(c *app.Ctx) []act {
	if v.tab == TabSnoozed {
		if _, ok := v.selectedSnoozed(c); !ok {
			return nil
		}
		return v.cardActs(c, Row{})
	}
	r, ok := v.selectedRow(c)
	if !ok {
		return nil
	}
	return v.cardActs(c, r)
}

// actFor is the action whose keycap is k ("E" is shift+e); modified keys never match.
func actFor(acts []act, k tern.Key) (act, bool) {
	if k.Ctrl || k.Meta || k.Alt {
		return act{}, false
	}
	name := k.Name
	if k.Shift && len(name) == 1 {
		name = strings.ToUpper(name)
	}
	for _, a := range acts {
		if a.key == name {
			return a, true
		}
	}
	return act{}, false
}

// actHint is the legend entry of a bar action ("E" reads shift+e, like the list legend).
func actHint(a act) app.Hint {
	keys := a.key
	if keys != strings.ToLower(keys) {
		keys = "shift+" + strings.ToLower(keys)
	}
	return app.Hint{Keys: keys, What: strings.ToLower(a.text)}
}

// ---- actions (called with v.mu held; network work runs in goroutines) ----

func (v *View) current(c *app.Ctx) (target, bool) {
	if v.tab == TabSnoozed {
		s, ok := v.selectedSnoozed(c)
		if !ok {
			return target{}, false
		}
		label := s.IssueID
		if s.IssueIdentifier != nil {
			label = *s.IssueIdentifier
		}
		return target{itemID: s.ItemID, issueID: s.IssueID, label: label}, true
	}
	r, ok := v.selectedRow(c)
	if !ok {
		return target{}, false
	}
	label := r.Item.Title
	if r.Item.IssueIdentifier != nil {
		label = *r.Item.IssueIdentifier
	}
	return target{itemID: r.Item.ID, issueID: r.Item.Issue(), label: label}, true
}

func run(c *app.Ctx, fail, ok string, fn func(ctx context.Context) error) {
	go func() {
		if err := fn(context.Background()); err != nil {
			c.Errorf("%s: %v", fail, err)
			return
		}
		if ok != "" {
			c.Toast(ok, "success")
		}
	}()
}

func invalidate(c *app.Ctx) { c.Store.Invalidate(api.KindInbox, "") }

func (v *View) archive(c *app.Ctx) {
	t, ok := v.current(c)
	if !ok {
		return
	}
	if v.tab == TabArchived {
		run(c, "Failed to unarchive", "Notification restored", func(ctx context.Context) error {
			defer invalidate(c)
			return c.Store.Client().UnarchiveInbox(ctx, t.itemID)
		})
		return
	}
	if v.tab != TabInbox {
		return
	}
	v.undo = &undoStep{label: "archive of " + t.label, run: func(ctx context.Context) error {
		defer invalidate(c)
		return c.Store.Client().UnarchiveInbox(ctx, t.itemID)
	}}
	run(c, "Failed to archive", "Archived "+t.label+" · z undo", func(ctx context.Context) error {
		return c.Store.ArchiveInbox(ctx, t.itemID)
	})
}

func (v *View) toggleRead(c *app.Ctx) {
	if v.tab != TabInbox {
		return
	}
	r, ok := v.selectedRow(c)
	if !ok {
		return
	}
	id, read := r.Item.ID, !r.Unread()
	v.cancelRead() // an explicit read/unread wins over a pending skim mark
	if read {
		v.pinned = r.Key() // keep it in view under the unread filter
	}
	run(c, "Failed to update read state", "", func(ctx context.Context) error {
		return c.Store.MarkInboxRead(ctx, id, !read)
	})
}

func (v *View) unsubscribeArchive(c *app.Ctx) {
	t, ok := v.current(c)
	if !ok || v.tab != TabInbox || t.issueID == "" {
		return
	}
	v.undo = &undoStep{label: "unsubscribe from " + t.label, run: func(ctx context.Context) error {
		defer invalidate(c)
		if err := c.Store.Client().Subscribe(ctx, t.issueID); err != nil {
			return err
		}
		return c.Store.Client().UnarchiveInbox(ctx, t.itemID)
	}}
	run(c, "Failed to unsubscribe", "Unsubscribed and archived "+t.label+". @mentions still reach you.", func(ctx context.Context) error {
		if err := c.Store.Client().Unsubscribe(ctx, t.issueID); err != nil {
			return err
		}
		c.Store.Invalidate(store.KindSubscribed, "")
		return c.Store.ArchiveInbox(ctx, t.itemID)
	})
}

func (v *View) unsnooze(c *app.Ctx) {
	t, ok := v.current(c)
	if !ok || v.tab != TabSnoozed {
		return
	}
	if v.undo != nil && v.undo.label == "snooze of "+t.label { // bringing it back already undid that snooze
		v.undo = nil
	}
	run(c, "Failed to bring back", "Back in your inbox", func(ctx context.Context) error {
		defer invalidate(c)
		return c.Store.Client().UnsnoozeInbox(ctx, t.itemID)
	})
}

func (v *View) askDelete(c *app.Ctx) {
	t, ok := v.current(c)
	if !ok || v.tab == TabSnoozed {
		return
	}
	text := "This permanently deletes this notification. Related issues and runs are kept."
	if t.issueID != "" {
		text = "This permanently deletes the notifications for " + t.label + " in this view. The issue and its runs are kept."
	}
	v.confirm = &confirm{head: "Delete notification?", text: text, verb: "Delete", danger: true, run: func() {
		run(c, "Failed to delete", "Notification deleted", func(ctx context.Context) error {
			defer invalidate(c)
			return c.Store.DeleteInbox(ctx, t.itemID)
		})
	}}
}

func (v *View) doUndo(c *app.Ctx) {
	u := v.undo
	if u == nil {
		c.Toast("Nothing to undo", "")
		return
	}
	v.undo = nil
	run(c, "Undo failed", "Undid "+u.label, u.run)
}

// ---- pickers ----

func (v *View) openSnooze(c *app.Ctx) {
	t, ok := v.current(c)
	if !ok || v.tab == TabArchived || t.itemID == "" {
		return
	}
	now := c.Store.Now().Local()
	var items []kit.PickItem
	for _, p := range SnoozeOptions(now) {
		items = append(items, kit.PickItem{ID: p.ID, Label: p.Label, Detail: p.Until.Format("Mon 15:04")})
	}
	v.pick = kit.OpenPick("Snooze "+t.label+" until…", "time", items, false)
	v.pickFor, v.pickRow = "snooze", &t
}

func (v *View) openMore() {
	items := []kit.PickItem{
		{ID: "mark-all-read", Label: "Mark all as read"},
		{ID: "archive-all", Label: "Archive all", Detail: "asks first"},
		{ID: "archive-all-read", Label: "Archive all read"},
		{ID: "archive-completed", Label: "Archive completed", Detail: "done or cancelled issues"},
	}
	v.pick, v.pickFor = kit.OpenPick("Inbox", "action", items, false), "more"
}

func (v *View) openDims(c *app.Ctx) {
	q := c.Store.QueryContext()
	var items []kit.PickItem
	for _, d := range Dimensions {
		var ls []string
		for _, x := range v.filters.Values[d] {
			ls = append(ls, valueLabel(q, d, x))
		}
		det := strings.Join(ls, ", ")
		if det != "" && v.filters.Negated[d] {
			det = "not " + det
		}
		items = append(items, kit.PickItem{ID: d, Label: dimLabels[d], Detail: det})
		if d == DimActor { // the web's notification section: Type, From, Received; then the issue's
			items = append(items, kit.PickItem{ID: "received", Label: "Received", Detail: receivedLabels[v.filters.Received]})
		}
	}
	v.pick, v.pickFor = kit.OpenPick("Filter by", "filter", items, false), "dims"
}

// negateID is the pseudo value in a dimension picker that flips it to "is not".
const negateID = "\x00not"

func (v *View) openDim(c *app.Ctx, dim string) {
	if dim == "received" {
		items := []kit.PickItem{{ID: "", Label: "Any time"}}
		for _, r := range []string{"today", "last_7_days", "last_30_days"} {
			items = append(items, kit.PickItem{ID: r, Label: receivedLabels[r]})
		}
		v.pick, v.pickFor = kit.OpenPick("Received", "window", items, false, v.filters.Received), "received"
		return
	}
	q := c.Store.QueryContext()
	var src []domain.InboxItem
	if v.tab == TabArchived {
		page, _ := c.Store.InboxArchived()
		src = page.Items
	} else {
		src, _ = c.Store.Inbox()
	}
	counts := Facets(src, v.filters, dim, c.Store.Now())
	var vals []string
	switch dim {
	case DimType:
		vals = TypeGroups
	case DimDue:
		vals = DueBuckets
	case DimPriority:
		vals = []string{"urgent", "high", "medium", "low", "none"}
	case DimStatus:
		vals = q.StatusOrder()
	default:
		for k := range counts {
			vals = append(vals, k)
		}
		slices.SortFunc(vals, func(a, b string) int { return strings.Compare(valueLabel(q, dim, a), valueLabel(q, dim, b)) })
	}
	for _, x := range v.filters.Values[dim] { // keep chosen values even when no row has them now
		if !slices.Contains(vals, x) {
			vals = append(vals, x)
		}
	}
	items := []kit.PickItem{{ID: negateID, Label: "Exclude the chosen values (is not)", Detail: "space toggles"}}
	for _, x := range vals {
		items = append(items, kit.PickItem{ID: x, Label: valueLabel(q, dim, x), Detail: strconv.Itoa(counts[x])})
	}
	cur := slices.Clone(v.filters.Values[dim])
	if v.filters.Negated[dim] {
		cur = append(cur, negateID)
	}
	v.pick, v.pickFor = kit.OpenPick(dimLabels[dim], "value", items, true, cur...), "dim:"+dim
}

func (v *View) picked(c *app.Ctx, ids []string) {
	switch {
	case v.pickFor == "snooze" && len(ids) == 1 && v.pickRow != nil:
		t := *v.pickRow
		var until time.Time
		for _, p := range SnoozeOptions(c.Store.Now().Local()) {
			if p.ID == ids[0] {
				until = p.Until
			}
		}
		if v.tab == TabInbox {
			v.undo = &undoStep{label: "snooze of " + t.label, run: func(ctx context.Context) error {
				defer invalidate(c)
				return c.Store.Client().UnsnoozeInbox(ctx, t.itemID)
			}}
		}
		run(c, "Failed to snooze", "Snoozed "+t.label+" until "+until.Format("Mon 15:04")+" · z undo", func(ctx context.Context) error {
			defer invalidate(c)
			return c.Store.SnoozeInbox(ctx, t.itemID, until)
		})
	case v.pickFor == "more" && len(ids) == 1:
		v.bulk(c, ids[0])
	case v.pickFor == "dims" && len(ids) == 1:
		v.openDim(c, ids[0])
	case v.pickFor == "received":
		if len(ids) == 1 {
			v.filters.Received = ids[0]
		}
	case strings.HasPrefix(v.pickFor, "dim:"):
		dim := strings.TrimPrefix(v.pickFor, "dim:")
		neg := slices.Contains(ids, negateID)
		vals := slices.DeleteFunc(slices.Clone(ids), func(s string) bool { return s == negateID })
		v.filters = v.filters.Set(dim, vals, neg)
	}
}

func (v *View) bulk(c *app.Ctx, id string) {
	cl := c.Store.Client()
	switch id {
	case "mark-all-read":
		run(c, "Failed to mark all as read", "Marked all as read", func(ctx context.Context) error {
			defer invalidate(c)
			return cl.MarkAllInboxRead(ctx)
		})
	case "archive-all-read":
		run(c, "Failed to archive read items", "Archived every read notification", func(ctx context.Context) error {
			defer invalidate(c)
			return cl.ArchiveAllReadInbox(ctx)
		})
	case "archive-completed":
		run(c, "Failed to archive completed", "Archived notifications of completed issues", func(ctx context.Context) error {
			return c.Store.ArchiveCompletedInbox(ctx)
		})
	case "archive-all":
		items, _ := c.Store.Inbox()
		n := len(items)
		v.confirm = &confirm{head: "Archive all notifications?", verb: "Archive all",
			text: fmt.Sprintf("All %d active notifications in your inbox will move to Archived. Snoozed issues stay snoozed, and you can restore them anytime.", n),
			run: func() {
				run(c, "Failed to archive all", "Archived all notifications", func(ctx context.Context) error {
					defer invalidate(c)
					return cl.Do(ctx, "POST", "/api/inbox/archive-all", nil, nil, nil)
				})
			}}
	}
}

// Overlay implements app.View.
func (v *View) Overlay(c *app.Ctx, sz app.Size) tern.Element {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.pick.Open() {
		return v.pick.Overlay()
	}
	if v.confirm != nil {
		cf := v.confirm
		variant := ui.ButtonPrimary
		if cf.danger {
			variant = ui.ButtonDanger
		}
		click := func(yes bool) func(*tern.Action) {
			return func(*tern.Action) {
				v.mu.Lock()
				if yes {
					cf.run()
				}
				v.confirm = nil
				v.mu.Unlock()
				c.Redraw()
			}
		}
		return ui.Overlay{Common: ui.Common{Key: "confirm"}, Modal: true, Size: ui.SizeSM, Head: ui.T(cf.head),
			Children: []tern.Element{ui.Text{Wrap: ui.WrapWord, Text: cf.text}},
			Foot: ui.Row{Gap: ui.GapSM, Justify: ui.JustifyEnd, Children: []tern.Element{
				ui.Button{Common: ui.Common{Key: "no", OnClick: click(false)}, Text: "Cancel", Keys: []string{"esc"}, Variant: ui.ButtonQuiet},
				ui.Button{Common: ui.Common{Key: "yes", OnClick: click(true)}, Text: cf.verb, Keys: []string{"enter"}, Variant: variant},
			}}}
	}
	if v.panel != nil && !v.master && (v.detail || sz.Density != app.Compact) {
		return v.panel.Overlay(c, sz)
	}
	return nil
}

// Hints implements app.View.
func (v *View) Hints(c *app.Ctx) []app.Hint {
	v.mu.Lock()
	defer v.mu.Unlock()
	switch {
	case v.pick.Open():
		if v.pick.Multi {
			return hints("↑↓", "move", "space", "toggle", "enter", "apply", "esc", "cancel")
		}
		return hints("↑↓", "move", "enter", "choose", "esc", "cancel")
	case v.confirm != nil:
		return hints("enter", v.confirm.verb, "esc", "cancel")
	}
	if _, st := c.Store.Inbox(); needpat.Is(st.Err) {
		return nil
	}
	if v.detail && v.panel != nil {
		if v.panel.Capturing() {
			return v.panel.Hints(c)
		}
		acts := v.detailActs(c)
		h := hints("esc", "back to inbox")
		for _, a := range acts {
			h = append(h, actHint(a))
		}
		for _, ph := range v.panel.Hints(c) { // the bar's keys win over the panel's (e: archive, not edit…)
			if _, taken := actFor(acts, tern.Key{Name: ph.Keys}); !taken {
				h = append(h, ph)
			}
		}
		return h
	}
	h := hints("j/k", "move", "enter", "open")
	switch v.tab {
	case TabInbox:
		h = append(h, hints("e", "archive", "h", "snooze", "u", "read/unread", "shift+e", "unsubscribe", "d", "delete")...)
	case TabSnoozed:
		h = append(h, hints("u", "bring back", "h", "change time")...)
	case TabArchived:
		h = append(h, hints("e", "restore", "d", "delete")...)
	}
	if v.tab != TabSnoozed {
		h = append(h, hints("f", "filter")...)
		if v.filters.Active() > 0 {
			h = append(h, hints("shift+f", "clear")...)
		}
	}
	h = append(h, hints("t", "inbox/snoozed/archived", ".", "more")...)
	if v.undo != nil {
		h = append(h, hints("z", "undo")...)
	}
	return h
}

// hints pairs keys with words: hints("j/k", "move", "e", "archive").
func hints(kv ...string) []app.Hint {
	out := make([]app.Hint, 0, len(kv)/2)
	for i := 0; i+1 < len(kv); i += 2 {
		out = append(out, app.Hint{Keys: kv[i], What: kv[i+1]})
	}
	return out
}

// Key implements app.View.
func (v *View) Key(c *app.Ctx, k tern.Key) bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.pick.Open() {
		switch v.pick.Key(k) {
		case kit.PickChosen:
			ids := v.pick.Chosen()
			v.pick = nil
			v.picked(c, ids)
		case kit.PickCancelled:
			v.pick = nil
		}
		return true
	}
	if v.confirm != nil {
		switch k.Name {
		case "enter", "y":
			v.confirm.run()
			v.confirm = nil
		case "escape", "n":
			v.confirm = nil
		}
		return true
	}
	if _, st := c.Store.Inbox(); needpat.Is(st.Err) {
		return false
	}
	if v.detail {
		if v.panel != nil && v.panel.Capturing() {
			return v.panel.Key(c, k)
		}
		if k.Name == "escape" || (k.Name == "left" && !k.Ctrl) {
			v.detail = false
			return true
		}
		if a, ok := actFor(v.detailActs(c), k); ok { // the bar's keycaps (E/H/U/⇧E, D on archived) act on the notification
			a.run(c)
			return true
		}
		if v.panel != nil && v.panel.Key(c, k) {
			return true
		}
		return false
	}
	switch {
	case k.Name == "j" || k.Name == "down":
		v.move(c, 1)
	case k.Name == "k" || k.Name == "up":
		v.move(c, -1)
	case k.Name == "g" && !k.Shift:
		v.move(c, -1<<20)
	case k.Name == "G" || (k.Name == "g" && k.Shift):
		v.move(c, 1<<20)
	case k.Name == "enter" || k.Name == "l" || k.Name == "right":
		if ks := v.keys(c); len(ks) > 0 {
			v.choose(c, ks[max(v.cursor(ks), 0)], true)
			if !v.master && v.ensurePanel() != nil {
				v.detail = true
			}
		}
	case k.Name == "E" || (k.Name == "e" && k.Shift):
		v.unsubscribeArchive(c)
	case k.Name == "e":
		v.archive(c)
	case k.Name == "h":
		v.openSnooze(c)
	case k.Name == "u":
		if v.tab == TabSnoozed {
			v.unsnooze(c)
		} else {
			v.toggleRead(c)
		}
	case k.Name == "d" || k.Name == "delete":
		v.askDelete(c)
	case k.Name == "F" || (k.Name == "f" && k.Shift):
		v.filters = Filters{}
	case k.Name == "f":
		if v.tab != TabSnoozed {
			v.openDims(c)
		}
	case k.Name == "t" && k.Shift:
		i := slices.Index(tabOrder, v.tab)
		v.setTab(tabOrder[(i+len(tabOrder)-1)%len(tabOrder)])
	case k.Name == "t":
		i := slices.Index(tabOrder, v.tab)
		v.setTab(tabOrder[(i+1)%len(tabOrder)])
	case k.Name == ".":
		v.openMore()
	case k.Name == "z":
		v.doUndo(c)
	case k.Name == "r":
		invalidate(c)
	default:
		return false
	}
	return true
}
