package inbox

import (
	"fmt"
	"time"

	"github.com/stencil-hq/tern-sdk/go/tern"
	"github.com/stencil-hq/tern-sdk/go/tern/el"
	"github.com/stencil-hq/tern-sdk/go/tern/ui"

	"github.com/theblazehen/tern-multica/internal/app"
	"github.com/theblazehen/tern-multica/internal/domain"
	"github.com/theblazehen/tern-multica/internal/kit"
)

// The message list (both layouts). Rows are the web's inbox-list-item (inbox-list-item.tsx:137-236): the
// actor's 32 px avatar; line 1 the brand unread dot and the issue title (medium while unread, muted once
// read); line 2 the identifier and what happened (caption), then the issue's status glyph and the age.
// In the mail layout (Size.Master) a shell with its own reading pane shows the selected issue, so the
// inbox is only this list, a ~45-60 column middle pane like an old mail client's, with a compact toolbar
// for the selected row's actions.

func init() {
	app.RegisterStyle("50-inbox", inboxCSS)
}

// Roles of the list (data-role); the selected row carries kit.MarkSel.
const (
	rowRole       = "mc.inbox.row"
	roleTitle     = "mc.inbox.title"      // line 1, unread: body, medium
	roleTitleRead = "mc.inbox.title.read" // line 1, read: body, muted
	roleDetail    = "mc.inbox.detail"     // line 2: caption, muted
	roleNote      = "mc.inbox.note"       // the selected issue's notifications over the reading pane
	roleNoteLine  = "mc.inbox.note.line"
)

// inboxCSS: rows like the web's (rounded, px 8 py 9, gap 10; hover accent/50, selected accent), the
// unread dot, the hover-revealed archive button and the notification card over the issue.
const inboxCSS = `
.sf-row[data-role='mc.inbox.row'] { padding: 8px 8px; gap: 10px; border-radius: 6px; transition: background-color 150ms ease; }
.sf-row[data-role='mc.inbox.row']:hover { background: rgb(from var(--mc-hover) r g b / 70%); }
.sf-row[data-role='mc.inbox.row'][data-mark='sel'] { background: var(--mc-sel); }
.sf-row[data-role='mc.inbox.row'] > .sf-col { gap: 2px; min-width: 0; }
.sf-row[data-role='mc.inbox.row'] .sf-row { gap: 6px; min-width: 0; }
.sf-text[data-role='mc.inbox.title'] { font: 500 13.5px/19px var(--sans); color: var(--mc-fg); }
.sf-text[data-role='mc.inbox.title.read'] { font: 400 13.5px/19px var(--sans); color: var(--mc-muted); }
.sf-text[data-role='mc.inbox.detail'] { font: 400 12px/16px var(--sans); color: var(--mc-muted); font-variant-numeric: tabular-nums; }
.mc-unread { display: inline-block; flex: none; width: 6px; height: 6px; border-radius: 50%; background: var(--mc-brand); }
.mc-av[data-k='system'] .sf-icon, .mc-av[data-k='snoozed'] .sf-icon { width: 15px; height: 15px; color: var(--mc-muted); }
.mc-av[data-k='system'] .sf-icon .ico, .mc-av[data-k='snoozed'] .sf-icon .ico { width: 15px; height: 15px; }
.sf-row[data-role='mc.inbox.row'] .sf.sf-button[data-role='mc.inbox.hover'] { opacity: 0; transition: opacity 100ms ease; }
.sf-row[data-role='mc.inbox.row']:hover .sf.sf-button[data-role='mc.inbox.hover'] { opacity: 1; }
.sf-col[data-role='mc.inbox.note'] { padding: 10px 12px; gap: 4px; border-radius: 12px; background: var(--mc-surface); box-shadow: inset 0 0 0 1px var(--mc-line), var(--mc-shadow); }
.sf-row[data-role='mc.inbox.note.line'] { min-height: 26px; gap: 8px; }
.sf-row[data-role='mc.inbox.note.acts'] { padding-top: 6px; gap: 6px; }
.sf-text[data-role='mc.inbox.page'] { padding: 6px 8px 0; font-size: 12px; color: var(--mc-faint); }
@media (prefers-reduced-motion: reduce) { .sf-row[data-role='mc.inbox.row'] { transition: none; } }
.sf-col[data-role='mc.inbox.list'] { padding-right: 14px; box-shadow: inset -1px 0 0 var(--mc-line); }
`

// readDelay is how long the cursor rests on a row in the mail layout before skimming with j/k marks it read
// (the web marks a row read when it opens; a mail client waits so rows passed over stay unread).
var readDelay = 700 * time.Millisecond

// Layout implements app.Paned: a multi-pane shell shows the selected issue beside the list.
func (*View) Layout() app.PaneLayout { return app.PaneListDetail }

// skimDelay is the read delay of a cursor move: none in the standalone page, readDelay in the mail layout.
func (v *View) skimDelay() time.Duration {
	if v.master {
		return readDelay
	}
	return 0
}

// cancelRead drops a pending delayed mark-read.
func (v *View) cancelRead() {
	if v.readTimer != nil {
		v.readTimer.Stop()
		v.readTimer = nil
	}
}

// renderMaster is the message list alone; the shell renders the selected issue (Selected).
func (v *View) renderMaster(c *app.Ctx, sz app.Size) []tern.Element {
	out := []tern.Element{v.head(c), v.tabsNode(c)}
	if v.tab != TabSnoozed {
		out = append(out, v.filterStrip(c))
	}
	if tb := v.toolbar(c, sz); tb != nil {
		out = append(out, tb)
	}
	return append(out, v.listRows(c, sz, masterSize(sz)))
}

// masterSize is how many two-line rows the mail layout's list shows before paging (a row is about 3.8
// Size.Rows units; the head, tabs, filters and toolbar take about twelve).
func masterSize(sz app.Size) int { return max(4, int(float64(sz.Rows-12)/3.8)) }

// pageSize is how many rows the standalone page lists: a short list over the issue at Normal (the issue
// is the point), the whole column at Compact (the issue opens on enter) and beside the issue at Wide.
func pageSize(sz app.Size) int {
	if sz.Density == app.Normal {
		return max(4, min(8, sz.Rows/10))
	}
	return max(4, int(float64(sz.Rows-14)/3.8))
}

// toolbar is the selected row's actions as one compact well: the first labelled, the rest icon + keycap
// (labelled too when the pane is wide enough), each named in its tooltip. Nil without a selection.
func (v *View) toolbar(c *app.Ctx, sz app.Size) tern.Element {
	type tool struct {
		key  string
		keys []string
		icon ui.IconName
		text string
		run  func(*app.Ctx)
	}
	snooze := func(c *app.Ctx) { v.openSnooze(c) }
	var tools []tool
	switch v.tab {
	case TabSnoozed:
		if _, ok := v.selectedSnoozed(c); !ok {
			return nil
		}
		tools = []tool{{"u", []string{"u"}, ui.IconInbox, "Bring back", v.unsnooze}, {"h", []string{"h"}, ui.IconClock, "Change time", snooze}}
	case TabArchived:
		if _, ok := v.selectedRow(c); !ok {
			return nil
		}
		tools = []tool{{"e", []string{"e"}, ui.IconInbox, "Move to Inbox", v.archive}, {"d", []string{"d"}, ui.IconTrash, "Delete", v.askDelete}}
	default:
		r, ok := v.selectedRow(c)
		if !ok {
			return nil
		}
		read, readIcon := "Mark unread", ui.IconBell
		if r.Unread() {
			read, readIcon = "Mark read", ui.IconCheck
		}
		tools = []tool{{"e", []string{"e"}, ui.IconBox, "Archive", v.archive}, {"h", []string{"h"}, ui.IconClock, "Snooze", snooze},
			{"u", []string{"u"}, readIcon, read, v.toggleRead}}
		if r.Item.Issue() != "" {
			tools = append(tools, tool{"E", []string{"shift", "e"}, ui.IconSlashCircle, "Unsubscribe & archive", v.unsubscribeArchive})
		}
		tools = append(tools, tool{"d", []string{"d"}, ui.IconTrash, "Delete", v.askDelete})
	}
	if v.undo != nil {
		tools = append(tools, tool{"z", []string{"z"}, ui.IconUndo, "Undo " + v.undo.label, func(c *app.Ctx) { v.doUndo(c) }})
	}
	wide := sz.Cols >= 80
	var bs []tern.Element
	for i, t := range tools {
		run := t.run
		text := ""
		if i == 0 || wide {
			text = t.text
		}
		bs = append(bs, ui.Button{Common: ui.Common{Key: "t-" + t.key, Title: t.text, Aria: t.text, OnClick: func(*tern.Action) {
			v.mu.Lock()
			run(c)
			v.mu.Unlock()
			c.Redraw()
		}}, Text: text, Icon: t.icon, Keys: t.keys})
	}
	return ui.Buttons{Common: ui.Common{Key: "toolbar"}, Variant: ui.ButtonsToolbar, Size: ui.SizeSM, Label: "Actions", Children: bs}
}

// listState is the list's loading/error placeholder; ok=false when the tab's data is there.
func (v *View) listState(c *app.Ctx) (tern.Element, bool) {
	st := v.state(c)
	if st.Loaded {
		return nil, false
	}
	what := map[string]string{TabInbox: "your inbox", TabSnoozed: "snoozed issues", TabArchived: "archived notifications"}[v.tab]
	if st.Err != nil {
		return kit.Failed(what, st.Err), true
	}
	return kit.Loading(what), true
}

// emptyRows is the designed empty state of the inbox and archived tabs.
func (v *View) emptyRows() tern.Element {
	switch {
	case v.filters.Active() > 0:
		return kit.Empty("All caught up for this filter", "No notifications match your filters. Press F to change them.")
	case v.tab == TabArchived:
		return kit.Empty("No archived notifications", "Archive a notification with E and it waits here.")
	}
	return kit.Empty("Inbox cleared", "Nothing needs you right now. Mentions, assignments, reviews and agent runs land here.")
}

// listRows is the two-line message list of the current tab, at most size rows around the cursor.
func (v *View) listRows(c *app.Ctx, sz app.Size, size int) tern.Element {
	if el, ok := v.listState(c); ok {
		return el
	}
	now := c.Store.Now()
	var kids []tern.Element
	var lo, hi, total int
	noun := "issues"
	if v.tab == TabSnoozed {
		l := v.snoozed(c)
		if len(l) == 0 {
			return kit.Empty("Nothing snoozed", "Snooze an issue from your inbox with H and it waits here until it's time to come back.")
		}
		keys := make([]string, len(l))
		for i, s := range l {
			keys[i] = s.IssueID
		}
		cur := v.cursor(keys)
		total, noun = len(l), "snoozed"
		lo, hi = kit.Page(cur, len(l), size)
		for _, s := range l[lo:hi] {
			kids = append(kids, v.snoozedRow(c, s, now, s.IssueID == keys[cur]))
		}
	} else {
		rows := v.rows(c)
		if len(rows) == 0 {
			return v.emptyRows()
		}
		keys := make([]string, len(rows))
		for i, r := range rows {
			keys[i] = r.Key()
		}
		cur := v.cursor(keys)
		total = len(rows)
		lo, hi = kit.Page(cur, len(rows), size)
		n := names{c.Store.QueryContext()}
		menu := []string{"archive", "snooze", "read", "unsubscribe", "delete"}
		if v.tab == TabArchived {
			menu = []string{"unarchive", "delete"}
		}
		for _, r := range rows[lo:hi] {
			kids = append(kids, v.mailRow(c, r, n, now, r.Key() == keys[cur], menu))
		}
	}
	if lo > 0 || hi < total {
		kids = append(kids, ui.Text{Common: ui.Common{Key: "page", Role: "mc.inbox.page"}, Text: fmt.Sprintf("%d–%d of %d %s", lo+1, hi, total, noun), Lines: 1})
	}
	if v.tab == TabArchived {
		if page, _ := c.Store.InboxArchived(); page.HasMore {
			kids = append(kids, ui.Text{Common: ui.Common{Key: "more", Role: "mc.inbox.page"}, Text: "Showing the newest 50 archived notifications.", Lines: 1})
		}
	}
	return ui.Col{Common: ui.Common{Key: "mrows"}, Gap: ui.GapNone, Children: kids}
}

// rowEvents wires a message-list row: a click opens it (marks it read at once, like the web), a double
// click too (the shell may move focus to its reading pane; the standalone page drills in at Compact),
// right-click offers the row's actions.
func (v *View) rowEvents(c *app.Ctx, key string, sel bool, menu []string, tip string) ui.Common {
	do := func(fn func()) {
		v.mu.Lock()
		fn()
		v.mu.Unlock()
		c.Redraw()
	}
	open := func(*tern.Action) { do(func() { v.choose(c, key, true) }) }
	drill := func(*tern.Action) {
		do(func() {
			v.choose(c, key, true)
			if !v.master {
				v.detail = true
			}
		})
	}
	acts := map[string]func(*tern.Action){}
	for _, m := range menu {
		acts[m] = func(*tern.Action) {
			do(func() {
				v.choose(c, key, false)
				v.rowAction(c, m)
			})
		}
	}
	cm := ui.Common{Key: "r-" + key, Role: rowRole, Title: tip, OnClick: open, OnDblClick: drill, OnMenu: acts}
	if sel {
		cm.Mark = kit.MarkSel
	}
	return cm
}

// rowAction runs a row menu action on the selected row.
func (v *View) rowAction(c *app.Ctx, m string) {
	switch m {
	case "archive", "unarchive":
		v.archive(c)
	case "snooze":
		v.openSnooze(c)
	case "read":
		v.toggleRead(c)
	case "unsubscribe":
		v.unsubscribeArchive(c)
	case "delete":
		v.askDelete(c)
	case "unsnooze":
		v.unsnooze(c)
	}
}

// actor resolves a notification's actor: its name and kind ("system" for Multica's own notifications).
func actor(n names, it *domain.InboxItem) (name, kind string) {
	typ, id := deref(it.ActorType), deref(it.ActorID)
	if typ == "" || typ == "system" || id == "" {
		return "Multica", "system"
	}
	name = n.Actor(typ, id)
	if name == "" {
		name = kit.Humanize(typ)
	}
	return name, typ
}

// face is an actor's avatar: kit.Avatar for people, agents and squads; a bell in the same circle for
// Multica's system notifications.
func face(name, kind string, size ui.Size) tern.Element {
	if kind == "system" {
		return iconFace("system", name, ui.IconBell, size)
	}
	return kit.Avatar(name, kind, size)
}

// iconFace is an avatar circle holding an icon (system notifications, snoozed issues).
func iconFace(kind, title string, icon ui.IconName, size ui.Size) tern.Element {
	z := map[ui.Size]string{ui.SizeXS: "16", ui.SizeMD: "24", ui.SizeLG: "32"}[size]
	if z == "" {
		z = "20"
	}
	return el.Span{Common: ui.Common{Key: "who", Title: title}, Class: "mc-av", Attrs: map[string]any{"data-k": kind, "data-z": z},
		Children: []tern.Element{ui.Icon{Name: icon}}}
}

// statusGlyph is the issue's status glyph from the notification's status key (the built-in keys are the
// categories; a custom key draws as todo), its name as the tooltip.
func statusGlyph(n names, key string) tern.Element {
	if key == "" {
		return nil
	}
	return el.Span{Common: ui.Common{Key: "st", Title: n.Status(key)}, Class: "mc-st", Attrs: map[string]any{"data-s": statusKey(key), "data-z": "14"}}
}

// statusKey is the data-s value of a status key for the theme's glyph.
func statusKey(key string) string {
	switch domain.StatusCategory(key) {
	case domain.CategoryBacklog, domain.CategoryTodo, domain.CategoryInProgress, domain.CategoryInReview,
		domain.CategoryDone, domain.CategoryBlocked, domain.CategoryCancelled:
		return key
	}
	return string(domain.CategoryTodo)
}

// detailStyle is the span style of a kind's sentence on line 2: failures and warnings keep their tone (they
// need you), everything else stays caption-muted like the web.
func detailStyle(typ string) string {
	switch TypeTone(typ) {
	case ui.ToneError:
		return "error"
	case ui.ToneWarning:
		return "warning"
	}
	return ""
}

// twoLines lays out a row: the avatar, then line 1 (title, its end elements) and line 2 (detail, its end
// elements), then any extra block.
func twoLines(cm ui.Common, avatar tern.Element, first []tern.Element, second []ui.Span, secondEnd []tern.Element, extra ...tern.Element) tern.Element {
	l2 := []tern.Element{ui.Text{Common: ui.Common{Key: "d", Role: roleDetail, Grow: 1, Basis: ui.BasisFrac(0)}, Spans: second, Lines: 1, Wrap: ui.WrapNone, Truncate: ui.TruncateEnd}}
	l2 = append(l2, secondEnd...)
	body := []tern.Element{
		ui.Row{Common: ui.Common{Key: "l1"}, Align: ui.AlignCenter, Children: first},
		ui.Row{Common: ui.Common{Key: "l2"}, Align: ui.AlignCenter, Children: l2},
	}
	body = append(body, extra...)
	return ui.Row{Common: cm, Align: ui.AlignCenter, Children: []tern.Element{
		avatar,
		ui.Col{Common: ui.Common{Key: "b", Grow: 1, Basis: ui.BasisFrac(0)}, Gap: ui.GapNone, Children: body},
	}}
}

// title is line 1's title text.
func title(text string, unread bool) tern.Element {
	role := roleTitleRead
	if unread {
		role = roleTitle
	}
	return ui.Text{Common: ui.Common{Key: "t", Role: role, Grow: 1, Basis: ui.BasisFrac(0), Title: text}, Text: text, Lines: 1, Wrap: ui.WrapNone, Truncate: ui.TruncateEnd}
}

// caption is a short caption text (ages, counts).
func caption(key, text string) tern.Element {
	return ui.Text{Common: ui.Common{Key: key, Role: roleDetail}, Text: text, Lines: 1, Wrap: ui.WrapNone}
}

// mailRow is one issue of the inbox or archived tab: the actor's avatar; the unread dot and the title,
// medium while unread; the identifier and what happened, +N for the rest of the group; the issue's status
// glyph and the age. Hovering reveals the archive button (the web's row action).
func (v *View) mailRow(c *app.Ctx, r Row, n names, now time.Time, sel bool, menu []string) tern.Element {
	it := r.Item
	who, kind := actor(n, &it)
	unread := r.Unread()
	var first []tern.Element
	if unread {
		first = append(first, el.Span{Common: ui.Common{Key: "dot", Title: "Unread"}, Class: "mc-unread"})
	}
	first = append(first, title(it.Title, unread))
	if len(menu) > 0 && menu[0] == "archive" {
		first = append(first, ui.Button{Common: ui.Common{Key: "x", Role: "mc.inbox.hover", Title: "Archive (E)", Aria: "Archive", OnClick: func(*tern.Action) {
			v.mu.Lock()
			v.choose(c, r.Key(), false)
			v.archive(c)
			v.mu.Unlock()
			c.Redraw()
		}}, Icon: ui.IconBox, Variant: ui.ButtonQuiet, Size: ui.SizeXS})
	}
	var second []ui.Span
	if ident := deref(it.IssueIdentifier); ident != "" {
		second = append(second, kit.Sp(ident+" · ", ""))
	}
	second = append(second, kit.Sp(DetailLabel(&it, n), detailStyle(it.Type)))
	if len(r.Group) > 1 {
		second = append(second, kit.Sp(fmt.Sprintf("  +%d", len(r.Group)-1), ""))
	}
	var end []tern.Element
	if st := statusGlyph(n, deref(it.IssueStatus)); st != nil {
		end = append(end, st)
	}
	end = append(end, caption("age", kit.AgoShort(rowTime(&it, now), now)))
	var extra []tern.Element
	if sel && v.master && it.Issue() == "" && it.Body != nil && *it.Body != "" {
		// No issue for the reading pane to show: the notification's own text opens under its row.
		extra = append(extra, ui.Text{Common: ui.Common{Key: "body"}, Wrap: ui.WrapWord, Lines: 4, Truncate: ui.TruncateEnd, Text: *it.Body})
	}
	tip := TypeLabel(it.Type) + " · " + who
	av := face(who, kind, ui.SizeLG)
	return twoLines(v.rowEvents(c, r.Key(), sel, menu, tip), av, first, second, end, extra...)
}

// snoozedRow is one snoozed issue: a clock face; its title; the identifier and the updates received while
// snoozed; its status glyph and when it comes back.
func (v *View) snoozedRow(c *app.Ctx, s domain.SnoozedItem, now time.Time, sel bool) tern.Element {
	n := names{c.Store.QueryContext()}
	back := "Back " + backAt(s.SnoozedUntil.Time, now)
	first := []tern.Element{title(deref(s.IssueTitle), false)}
	var second []ui.Span
	if ident := deref(s.IssueIdentifier); ident != "" {
		second = append(second, kit.Sp(ident+" · ", ""))
	}
	switch {
	case s.Updates == 1:
		second = append(second, kit.Sp("1 update while snoozed", "accent"))
	case s.Updates > 1:
		second = append(second, kit.Sp(fmt.Sprintf("%d updates while snoozed", s.Updates), "accent"))
	default:
		second = append(second, kit.Sp("No updates", ""))
	}
	var end []tern.Element
	if st := statusGlyph(n, deref(s.IssueStatus)); st != nil {
		end = append(end, st)
	}
	end = append(end, caption("back", backIn(s.SnoozedUntil.Time, now)))
	return twoLines(v.rowEvents(c, s.IssueID, sel, []string{"unsnooze", "snooze"}, back), iconFace("snoozed", back, ui.IconClock, ui.SizeLG), first, second, end)
}

// backIn is the short "back in" caption of a snoozed row: "in 2h", "Thu", "Dec 9".
func backIn(t, now time.Time) string {
	switch {
	case t.IsZero():
		return "—"
	case !t.After(now):
		return "now"
	case t.Sub(now) < 24*time.Hour:
		return kit.AgoShort(t, now)
	case t.Sub(now) < 6*24*time.Hour:
		return t.Local().Format("Mon")
	}
	return t.Local().Format("Jan 2")
}
