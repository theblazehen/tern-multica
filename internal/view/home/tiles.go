package home

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/stencil-hq/tern-sdk/go/tern"
	"github.com/stencil-hq/tern-sdk/go/tern/el"
	"github.com/stencil-hq/tern-sdk/go/tern/ui"

	"github.com/theblazehen/tern-multica/internal/app"
	"github.com/theblazehen/tern-multica/internal/domain"
	"github.com/theblazehen/tern-multica/internal/kit"
	"github.com/theblazehen/tern-multica/internal/store/query"
	"github.com/theblazehen/tern-multica/internal/view/inbox"
	"github.com/theblazehen/tern-multica/internal/view/needpat"
	"github.com/theblazehen/tern-multica/internal/view/window"
)

// A tile is one card on Home: a live summary of one part of the workspace that opens its full view.
// Tiles are data (rows with their navigation targets) so ordering and targets are testable; render.go
// draws them.
type tile struct {
	id    string
	title string
	icon  ui.IconName
	view  string    // the view the head opens and the rows open in (tileView)
	meta  []ui.Span // head meta: counts
	rows  []row     // the top rows, at most the open limit
	total int       // rows in the full list (the "+N more" foot counts the rest); 0 hides the foot
	note  *note     // designed empty / error / token state, when there are no rows
	body  tern.Element
	line  []ui.Span // the tile folded to one line (window tile)
}

// row is one tile row: what it shows and where enter/click takes you. Issue rows (is set) draw as the
// web's issue row (kit.IssueLine) with value as its trailing caption; other rows draw lead, label and
// value in the same row frame.
type row struct {
	key     string
	issue   string // the row's issue identifier (Selected); "" when the row is not an issue
	open    string // what c.Navigate opens in the tile's view: an issue identifier or a project id; "" opens the view
	is      *domain.Issue
	running bool           // an agent run is live on the issue
	lead    []tern.Element // non-issue rows: avatar, dot or icon before the label
	label   []ui.Span
	value   []ui.Span
	bar     string // a progress bar after the value: its percentage in tens ("0".."100"); "" none
	tip     string // the row's tooltip
}

// note is a tile's designed empty/error state: a toned icon and title, the why under it.
type note struct {
	title, text string
	icon        ui.IconName
	tone        ui.Tone
}

// failed is a tile's note for a failed load: the problem in words (kit.Explain), not the raw Go error.
func failed(what string, err error) *note {
	return &note{"Couldn’t load " + what, kit.Explain(err).Title, ui.IconWarn, ui.ToneError}
}

// page is one render's inputs, shared by the tile builders.
type page struct {
	c     *app.Ctx
	win   *window.View
	sz    app.Size // one tile's size
	limit int      // rows per tile at most (the open limit)
	now   time.Time
	q     *query.Context
	all   []domain.Issue
	byID  map[string]*domain.Issue
	ist   loadState
}

type loadState struct {
	loaded bool
	err    error
}

func newPage(c *app.Ctx, win *window.View, tsz app.Size, limit int) *page {
	all, st := c.Store.Issues()
	p := &page{c: c, win: win, sz: tsz, limit: limit, now: c.Store.Now(), q: c.Store.QueryContext(),
		all: all, ist: loadState{loaded: st.Loaded, err: st.Err}, byID: make(map[string]*domain.Issue, len(all))}
	for i := range all {
		p.byID[all[i].ID] = &all[i]
	}
	return p
}

func (p *page) build(id string) tile {
	var t tile
	switch id {
	case "window":
		t = p.windowTile()
	case "needs":
		t = p.needsTile()
	case "progress":
		t = p.progressTile()
	case "inbox":
		t = p.inboxTile()
	case "chat":
		t = p.chatTile()
	case "running":
		t = p.runningTile()
	case "autopilots":
		t = p.autopilotsTile()
	case "projects":
		t = p.projectsTile()
	case "recent":
		t = p.recentTile()
	}
	t.id, t.view = id, tileView[id]
	return t
}

// issueRow is an issue's row; value is its trailing caption (age, time in status).
func (p *page) issueRow(is *domain.Issue, value ...ui.Span) row {
	return row{key: is.ID, issue: is.Identifier, open: is.Identifier, is: is, running: p.q.Running[is.ID], value: value}
}

func (p *page) issuesPending(t *tile, what string) bool {
	switch {
	case !p.ist.loaded && p.ist.err != nil:
		t.note = failed(what, p.ist.err)
	case !p.ist.loaded:
		t.body = kit.Loading(what)
	default:
		return false
	}
	return true
}

func count(n int) []ui.Span { return []ui.Span{kit.Mono(fmt.Sprint(n))} }

// capRows keeps the first limit rows.
func capRows[T any](xs []T, limit int) []T { return xs[:min(len(xs), max(limit, 0))] }

// ---- tiles ----

// windowTile is the start page's lead: the pinned ticket's summary (the window view's own Summary), or
// an invitation to pin one with p.
func (p *page) windowTile() tile {
	t := tile{title: "This window", icon: ui.IconPin}
	pin, ok := p.c.Store.Pins().Get(p.c.Window)
	if !ok {
		t.line = []ui.Span{kit.Muted("nothing pinned · "), kit.Sp("p", "key"), kit.Muted(" pins a ticket")}
		return t // the invitation is drawn by render (it owns the picker button)
	}
	ident := pin.Identifier
	if ident == "" {
		ident = pin.IssueID
	}
	t.line = []ui.Span{kit.Mono(ident)}
	if is, _ := p.c.Store.Issue(ident); is.ID != "" {
		t.line = append(t.line, kit.Muted("  "), kit.StatusSpan(p.q, &is))
		if p.q.Running[is.ID] {
			t.line = append(t.line, kit.Sp(" ●", "accent"))
		}
		t.line = append(t.line, kit.Muted("  "), kit.Sp(is.Title, ""))
	}
	t.body = p.win.Summary(p.c, p.sz)
	return t
}

// needsTile is what waits on you, oldest in its status first: open issues in review or blocked that are
// yours (or your agents') or that you created. Rows open in My issues.
func (p *page) needsTile() tile {
	t := tile{title: "Needs you", icon: ui.IconBell}
	if p.issuesPending(&t, "issues") {
		return t
	}
	xs := needsYou(p.all, p.q)
	ages := map[string]window.StatusAge{}
	since := func(is *domain.Issue) time.Time {
		if a, ok := ages[is.ID]; ok {
			return a.Since
		}
		return is.UpdatedAt.Time
	}
	// Order by updated_at (an upper bound on time in status), then refine the shown ones with their
	// timelines (exact status_changed times, loaded lazily for those rows only) and re-sort.
	oldestFirst(xs, since)
	shown := capRows(xs, p.limit)
	for _, is := range shown {
		tl, st := p.c.Store.Timeline(is.ID)
		ages[is.ID] = window.TimeInStatus(is, tl, st.Loaded)
	}
	oldestFirst(shown, since)
	t.total = len(xs)
	blocked := 0
	for _, is := range xs {
		if is.Category() == domain.CategoryBlocked {
			blocked++
		}
	}
	t.meta = count(len(xs))
	if blocked > 0 {
		t.meta = append(t.meta, kit.Sp(fmt.Sprintf("  %d blocked", blocked), "warning"))
	}
	if len(xs) == 0 {
		t.note = &note{"Nothing waiting on you", "No review or blocked issue of yours or created by you.", ui.IconCheck, ui.ToneSuccess}
		return t
	}
	for _, is := range shown {
		a := ages[is.ID]
		age := kit.Span(p.now.Sub(a.Since))
		if !a.Exact {
			age = "~" + age
		}
		r := p.issueRow(is, kit.Sp(age, kit.ToneStyle(kit.StatusTone(is.Category()))))
		r.tip = kit.StatusName(p.q, is) + " for " + age
		t.rows = append(t.rows, r)
	}
	return t
}

// progressTile is your started work, newest first (the workspace's when you have none). Rows open on
// the board.
func (p *page) progressTile() tile {
	t := tile{title: "In progress", icon: ui.IconActivity}
	if p.issuesPending(&t, "issues") {
		return t
	}
	xs, mine := inProgress(p.all, p.q)
	t.meta = count(len(xs))
	if !mine && len(xs) > 0 {
		t.meta = append(t.meta, kit.Muted("  workspace (none of yours)"))
	}
	t.total = len(xs)
	if len(xs) == 0 {
		t.note = &note{"Nothing in progress", "No issue is in progress in this workspace.", ui.IconActivity, ""}
		return t
	}
	for _, is := range capRows(xs, p.limit) {
		t.rows = append(t.rows, p.issueRow(is, kit.Sp(kit.AgoShort(is.UpdatedAt.Time, p.now), "")))
	}
	return t
}

// inboxLimit is how many inbox rows Home shows at most: the top five, unread first.
const inboxLimit = 5

func (p *page) inboxTile() tile {
	t := tile{title: "Inbox", icon: ui.IconInbox}
	items, st := p.c.Store.Inbox()
	switch {
	case st.Err != nil && needpat.Is(st.Err):
		t.meta = []ui.Span{kit.Muted("personal token needed")}
		t.note = &note{"Your inbox needs your personal token", "This pane is signed in as an agent; the Inbox view shows how to add a mul_ token.", ui.IconLock, ui.ToneWarning}
		return t
	case !st.Loaded && st.Err != nil:
		t.note = failed("the inbox", st.Err)
		return t
	case !st.Loaded:
		t.body = kit.Loading("inbox")
		return t
	}
	rows := unreadFirst(inbox.Rows(items, inbox.Filters{}, p.now, ""))
	if n, ust := p.c.Store.InboxUnread(); ust.Loaded {
		t.meta = []ui.Span{kit.Mono(fmt.Sprint(n)), kit.Muted(" unread")}
	}
	t.total = len(rows)
	if len(rows) == 0 {
		t.note = &note{"Inbox zero", "Nothing new for you.", ui.IconCheck, ui.ToneSuccess}
		return t
	}
	names := inboxNames{p.q}
	for _, r := range capRows(rows, min(p.limit, inboxLimit)) {
		it := r.Item
		var lead []tern.Element
		if r.Unread() {
			lead = append(lead, el.Span{Common: ui.Common{Key: "dot", Title: "Unread"}, Class: "mc-unread"})
		}
		who := "Multica"
		if it.ActorType != nil && it.ActorID != nil && *it.ActorType != "system" {
			if n := p.q.ActorName(*it.ActorType, *it.ActorID); n != "" {
				who = n
			}
			lead = append(lead, kit.Avatar(who, *it.ActorType, ui.SizeSM))
		} else {
			lead = append(lead, ui.Icon{Common: ui.Common{Key: "sys", Title: who}, Name: ui.IconBell})
		}
		style := ""
		if r.Unread() {
			style = "strong"
		}
		label := []ui.Span{kit.Sp(it.Title, style), kit.Muted("  " + inbox.DetailLabel(&it, names))}
		if len(r.Group) > 1 {
			label = append(label, kit.Muted(fmt.Sprintf("  +%d", len(r.Group)-1)))
		}
		x := row{key: it.ID, lead: lead, label: label, value: []ui.Span{kit.Sp(kit.AgoShort(it.CreatedAt.Time, p.now), "")}, tip: inbox.TypeLabel(it.Type) + " · " + who}
		if it.IssueIdentifier != nil {
			x.issue, x.open = *it.IssueIdentifier, *it.IssueIdentifier
		} else if id := it.Issue(); id != "" {
			x.open = id
			if is := p.byID[id]; is != nil {
				x.issue, x.open = is.Identifier, is.Identifier
			}
		}
		t.rows = append(t.rows, x)
	}
	return t
}

// inboxNames resolves the actor and status names the inbox's detail labels mention.
type inboxNames struct{ q *query.Context }

func (n inboxNames) Actor(typ, id string) string { return n.q.ActorName(typ, id) }
func (n inboxNames) Status(key string) string    { return n.q.StatusName(key) }

func (p *page) chatTile() tile {
	t := tile{title: "Chat", icon: ui.IconMessage}
	ss, st := p.c.Store.ChatSessions()
	switch {
	case st.Err != nil && needpat.Is(st.Err):
		t.meta = []ui.Span{kit.Muted("personal token needed")}
		t.note = &note{"Chat needs your personal token", "Chats belong to a person; the Chat view shows how to add a mul_ token.", ui.IconLock, ui.ToneWarning}
		return t
	case !st.Loaded && st.Err != nil:
		t.note = failed("chats", st.Err)
		return t
	case !st.Loaded:
		t.body = kit.Loading("chats")
		return t
	}
	unread, active := chatUnread(ss)
	t.meta = []ui.Span{kit.Mono(fmt.Sprint(len(unread))), kit.Muted(fmt.Sprintf(" unread of %d", active))}
	t.total = len(unread)
	if len(unread) == 0 {
		text := "No chat yet: start one with your agent in the Chat view."
		if active > 0 {
			text = "Every reply is read."
		}
		t.note = &note{"No unread replies", text, ui.IconMessage, ""}
		return t
	}
	for _, s := range capRows(unread, p.limit) {
		agent := p.q.ActorName(domain.ActorAgent, s.AgentID)
		lead := []tern.Element{el.Span{Common: ui.Common{Key: "dot", Title: "Unread reply"}, Class: "mc-unread"}, kit.Avatar(agent, kit.KindAgent, ui.SizeSM)}
		label := []ui.Span{kit.Sp(s.Title, "strong")}
		if s.LastMessage != nil && s.LastMessage.Content != "" {
			label = append(label, kit.Muted("  "+kit.Trunc(window.Summary(s.LastMessage.Content, 160), 160)))
		}
		value := []ui.Span{kit.Sp(kit.AgoShort(chatActivity(&s), p.now), "")}
		if s.UnreadCount > 1 {
			value = append([]ui.Span{kit.Sp(fmt.Sprintf("%d new  ", s.UnreadCount), "accent")}, value...)
		}
		t.rows = append(t.rows, row{key: s.ID, lead: lead, label: label, value: value, tip: agent}) // the Chat view opens on its own list
	}
	return t
}

// runningTile is the agent work in flight, read-only (no run management): rows open the issue in the
// Agents view.
func (p *page) runningTile() tile {
	t := tile{title: "Agent work", icon: ui.IconCpu}
	ts, st := p.c.Store.TaskSnapshot()
	switch {
	case !st.Loaded && st.Err != nil:
		t.note = failed("agent work", st.Err)
		return t
	case !st.Loaded:
		t.body = kit.Loading("agent work")
		return t
	}
	xs := liveTasks(ts)
	running := 0
	for _, x := range xs {
		if x.Status == "running" {
			running++
		}
	}
	t.meta = []ui.Span{kit.Mono(fmt.Sprint(running)), kit.Muted(" running")}
	if q := len(xs) - running; q > 0 {
		t.meta = append(t.meta, kit.Muted(fmt.Sprintf(" · %d waiting", q)))
	}
	t.total = len(xs)
	if len(xs) == 0 {
		t.note = &note{"No agent is working", "Runs show here while an agent works on an issue (read-only).", ui.IconCpu, ""}
		return t
	}
	agents := map[string]bool{}
	for _, x := range xs {
		agents[x.AgentID] = true
	}
	one := len(agents) == 1 // one agent (a common setup): name it once in the head, not on every row
	if one {
		if name := p.q.ActorName(domain.ActorAgent, xs[0].AgentID); name != "" {
			t.meta = append([]ui.Span{kit.Sp(name, "strong"), kit.Muted(" · ")}, t.meta...)
		}
	}
	for _, x := range capRows(xs, p.limit) {
		took := kit.Span(p.now.Sub(taskStart(&x)))
		value := []ui.Span{kit.Sp(took, "")}
		if x.Status != "running" { // the live dot / halo already says running
			value = []ui.Span{kit.Sp(kit.Humanize(x.Status)+" ", "pending"), kit.Sp(took, "")}
		}
		if is := p.byID[x.IssueID]; is != nil {
			r := p.issueRow(is, value...)
			r.key, r.running = x.ID, x.Status == "running"
			r.tip = kit.Humanize(x.Status) + " for " + took
			t.rows = append(t.rows, r)
			continue
		}
		name := p.q.ActorName(domain.ActorAgent, x.AgentID)
		lead := []tern.Element{kit.AvatarOf(kit.Actor{Name: name, Kind: kit.KindAgent, Presence: ui.ToneSuccess}, ui.SizeSM)}
		ident, what := x.IssueIdentifier, x.IssueTitle
		switch {
		case x.ChatSessionID != "":
			what = "Chat reply"
		case x.AutopilotID != "":
			what = "Autopilot run"
		case what == "":
			what = kit.Humanize(x.Kind)
		}
		label := []ui.Span{}
		if ident != "" {
			label = append(label, kit.Muted(ident+"  "))
		}
		label = append(label, kit.Sp(what, ""))
		if !one && name != "" {
			label = append(label, kit.Muted("  "+name))
		}
		t.rows = append(t.rows, row{key: x.ID, issue: ident, open: ident, lead: lead, label: label, value: value, tip: name})
	}
	return t
}

func (p *page) autopilotsTile() tile {
	t := tile{title: "Autopilots", icon: ui.IconRepeat}
	aps, st := p.c.Store.Autopilots()
	switch {
	case !st.Loaded && st.Err != nil:
		t.note = failed("autopilots", st.Err)
		return t
	case !st.Loaded:
		t.body = kit.Loading("autopilots")
		return t
	}
	xs := autopilotOrder(aps)
	_, active := nextRuns(aps)
	t.meta = []ui.Span{kit.Mono(fmt.Sprint(active)), kit.Muted(" active")}
	t.total = len(xs)
	if len(xs) == 0 {
		t.note = &note{"No autopilot", "Autopilots you create in Multica show here with their next run.", ui.IconRepeat, ""}
		return t
	}
	for _, a := range capRows(xs, p.limit) {
		style := ""
		if a.Status != "active" {
			style = "muted"
		}
		dot, last := ui.ToneMuted, "never ran"
		if a.LastRunStatus != nil && *a.LastRunStatus != "" {
			last = "last run " + strings.ToLower(kit.Humanize(*a.LastRunStatus))
			switch *a.LastRunStatus {
			case "failed", "error":
				dot = ui.ToneError
			case "completed", "succeeded", "success":
				dot = ui.ToneSuccess
			case "running", "pending", "queued":
				dot = ui.ToneAccent
			}
		}
		if a.Status != "active" {
			dot = ui.ToneMuted
		}
		lead := []tern.Element{el.Span{Common: ui.Common{Key: "dot", Tone: dot, Title: last}, Class: "mc-home-dot"}}
		label := []ui.Span{kit.Sp(a.Title, style)}
		var value []ui.Span
		switch {
		case a.Status != "active":
			value = []ui.Span{kit.Sp(kit.Humanize(a.Status), "")}
		case !a.NextRunAt.IsZero():
			value = []ui.Span{kit.Sp("in "+nextIn(a.NextRunAt.Time, p.now), "")}
		case len(a.TriggerKinds) > 0:
			value = []ui.Span{kit.Sp("on "+strings.Join(a.TriggerKinds, ", "), "")}
		default:
			value = []ui.Span{kit.Sp("manual", "")}
		}
		t.rows = append(t.rows, row{key: a.ID, lead: lead, label: label, value: value, tip: a.Title + " · " + last}) // the Autopilots view opens on its list
	}
	return t
}

// nextIn is the time until a scheduled run; "due" once it has passed (the server has not fired it yet).
func nextIn(at, now time.Time) string {
	if !at.After(now) {
		return "due"
	}
	return kit.Span(at.Sub(now))
}

func (p *page) projectsTile() tile {
	t := tile{title: "Projects", icon: ui.IconFolder}
	ps, st := p.c.Store.AllProjects()
	switch {
	case !st.Loaded && st.Err != nil:
		t.note = failed("projects", st.Err)
		return t
	case !st.Loaded:
		t.body = kit.Loading("projects")
		return t
	}
	xs := activeProjects(ps)
	t.meta = []ui.Span{kit.Mono(fmt.Sprint(len(xs))), kit.Muted(" active")}
	t.total = len(xs)
	if len(xs) == 0 {
		t.note = &note{"No active project", "Projects you start in Multica show here.", ui.IconFolder, ""}
		return t
	}
	for _, pr := range capRows(xs, p.limit) {
		var value []ui.Span
		x := row{key: pr.ID, open: pr.ID, lead: []tern.Element{ui.Icon{Common: ui.Common{Key: "ic"}, Name: ui.IconFolder}}}
		if pr.IssueCount > 0 {
			pct := pr.DoneCount * 100 / pr.IssueCount
			value = []ui.Span{kit.Sp(fmt.Sprintf("%d/%d", pr.DoneCount, pr.IssueCount), ""), kit.Sp(fmt.Sprintf("  %d%%", pct), "strong")}
			x.bar = strconv.Itoa(pct / 10 * 10)
			x.tip = fmt.Sprintf("%d of %d issues done", pr.DoneCount, pr.IssueCount)
		} else {
			value = []ui.Span{kit.Sp("no issues", "")}
		}
		x.label = []ui.Span{kit.Sp(pr.Title, "")}
		if pr.Status != "" && p.sz.Density != app.Compact {
			x.label = append(x.label, kit.Muted("  "+strings.ToLower(kit.Humanize(pr.Status))))
		}
		x.value = value
		t.rows = append(t.rows, x) // the Projects view opens its detail
	}
	return t
}

// recentTile is the workspace's latest changes; no "+N more" (the Issues view has them all).
func (p *page) recentTile() tile {
	t := tile{title: "Recently updated", icon: ui.IconClock}
	if p.issuesPending(&t, "issues") {
		return t
	}
	xs := recent(p.all)
	day := 0
	for _, is := range xs {
		if p.now.Sub(is.UpdatedAt.Time) < 24*time.Hour {
			day++
		}
	}
	t.meta = []ui.Span{kit.Mono(fmt.Sprint(day)), kit.Muted(" today")}
	if len(xs) == 0 {
		t.note = &note{"No issues yet", "Create one in the Issues view.", ui.IconList, ""}
		return t
	}
	for _, is := range capRows(xs, p.limit) {
		t.rows = append(t.rows, p.issueRow(is, kit.Sp(kit.AgoShort(is.UpdatedAt.Time, p.now), "")))
	}
	return t
}
