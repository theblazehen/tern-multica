package detail

// Activity: the timeline (activities coalesced as the web does, comment threads by parent_id), comment
// actions (reply, resolve/reopen, edit/delete own) and the composer with @mentions and trigger-preview
// chips. The composer never steers a running agent: it sends no steer_task_ids.

import (
	"context"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf16"

	"github.com/stencil-hq/tern-sdk/go/tern"
	"github.com/stencil-hq/tern-sdk/go/tern/ui"

	"github.com/theblazehen/tern-multica/internal/app"
	"github.com/theblazehen/tern-multica/internal/domain"
	"github.com/theblazehen/tern-multica/internal/kit"
)

// renderActivity is the web's Activity block: the latest timeline rows (activities as quiet lines with a
// small avatar, comments as cards holding their thread) in a scroll that sticks to the end, so the newest
// sit right above the composer; the head carries Subscribe and the subscribers' avatars.
func (p *Panel) renderActivity(c *app.Ctx, v view, sz app.Size) ([]tern.Element, []item, string, []tern.Element) {
	end := p.activityEnd(c, v)
	tl, tst := c.Store.Timeline(v.is.ID)
	cs, cst := c.Store.Comments(v.is.ID)
	comments, stored := cs, cs
	if !cst.Loaded {
		comments, stored = commentsFromTimeline(tl), nil
	}
	if !tst.Loaded && !cst.Loaded {
		if tst.Err != nil {
			return []tern.Element{failed("activity", tst.Err)}, nil, "", end
		}
		return []tern.Element{kit.Loading("activity")}, nil, "", end
	}
	rows := p.tl.build(tl, stored, comments)
	canEdit := p.editor(c, v)
	var items []item
	sel := ""
	if p.focus == secActivity && p.active {
		sel = p.curID(secActivity)
	}
	if p.selNewAfter >= 0 && cst.Loaded && len(cs) > p.selNewAfter {
		sel, p.selNewAfter = "c:"+slices.MaxFunc(cs, cmpComment).ID, -1
		p.focus = secActivity
	}
	nComments := 0
	for _, r := range rows {
		if r.Thread != nil {
			nComments += 1 + len(r.Thread.Replies)
		}
	}
	// like the web's "N activities" fold: the latest rows stay in view above the composer; the toggle sits
	// above the scroll so it stays reachable while the scroll sticks to the end
	var fold tern.Element
	if hidden := len(rows) - tlRecent; hidden > 0 {
		label, chev := "Show "+plural(hidden, "earlier entry", "earlier entries"), ui.IconChevR
		if p.allTL {
			label, chev = "Show only the latest "+strconv.Itoa(tlRecent), ui.IconChev
		} else {
			rows = rows[hidden:]
		}
		items = append(items, item{id: "earlier", act: func(*app.Ctx) { p.allTL = !p.allTL }})
		fr := ui.Row{Common: ui.Common{Key: "earlier", Role: "mc.dt.fold", OnClick: func(*tern.Action) { p.allTL = !p.allTL; c.Redraw() }},
			Gap: ui.GapXS, Align: ui.AlignCenter, Children: []tern.Element{ui.Icon{Common: ui.Common{Key: "i"}, Name: chev}, caption("t", label)}}
		if sel == "earlier" {
			fr.Mark = kit.MarkCursor
		}
		fold = fr
	}
	var els []tern.Element
	for _, r := range rows {
		if r.Activity != nil {
			els = append(els, p.activityLine(v, r))
			continue
		}
		th := r.Thread
		folded := th.Root.Resolved() && !p.open[th.Root.ID]
		block := []tern.Element{p.commentEl(c, v, th, th.Root, sel, canEdit, false)}
		items = append(items, item{id: "c:" + th.Root.ID, act: p.commentAct(th.Root)})
		if folded {
			if n := len(th.Replies); n > 0 {
				block = append(block, ui.Row{Common: ui.Common{Key: "fold", Role: "mc.dt.fold", Title: "Expand the resolved thread (enter)",
					OnClick: func(*tern.Action) { p.open[th.Root.ID] = true; c.Redraw() }}, Gap: ui.GapXS, Align: ui.AlignCenter,
					Children: []tern.Element{ui.Icon{Common: ui.Common{Key: "i"}, Name: ui.IconChevR}, caption("t", plural(n, "reply", "replies")+" in this resolved thread")}})
			}
		} else {
			for _, rep := range th.Replies {
				block = append(block, p.commentEl(c, v, th, rep, sel, canEdit, true))
				items = append(items, item{id: "c:" + rep.ID, act: p.commentAct(rep)})
			}
		}
		els = append(els, ui.Col{Common: ui.Common{Key: "t-" + th.Root.ID, Role: "mc.dt.thread", Shrink: noShrink()}, Gap: ui.GapNone, Children: block})
	}
	if len(els) == 0 {
		els = append(els, quiet("none", "No activity yet. Comments and changes show up here."))
	}
	// bounded so the newest rows (the scroll sticks to the end) sit in view above the composer
	lines := sz.Rows * 45 / 100
	if lines < 12 {
		lines = 12
	}
	items = append(items, item{id: "compose", act: func(c *app.Ctx) { p.openComposer(c, "", "") }})
	out := []tern.Element{ui.Scroll{Common: ui.Common{Key: "timeline", Role: "mc.dt.timeline", Max: &ui.Bounds{H: ui.Lines(float64(lines))}}, Stick: ui.StickEnd, Gap: ui.GapSM, Children: els}}
	if fold != nil {
		out = append([]tern.Element{fold}, out...)
	}
	count := ""
	if nComments > 0 {
		count = plural(nComments, "comment", "comments")
	}
	for i, it := range items { // keep the cursor on the selected entry as rows shift
		if it.id == sel {
			p.cur[secActivity] = i
		}
	}
	return out, items, count, end
}

// activityEnd is the Activity head's end: Subscribe/Unsubscribe and the subscribers' avatars.
func (p *Panel) activityEnd(c *app.Ctx, v view) []tern.Element {
	subs, _, ok := p.subscribers(c, v)
	if !ok {
		return nil
	}
	mine := p.subscribed(c, v, subs)
	verb := "Subscribe"
	if mine {
		verb = "Unsubscribe"
	}
	actors := make([]kit.Actor, 0, len(subs))
	for _, s := range subs {
		name := v.q.ActorName(s.UserType, s.UserID)
		if name == "" {
			name = kit.Humanize(s.UserType)
		}
		actors = append(actors, kit.Actor{Name: name, Kind: s.UserType})
	}
	out := []tern.Element{ui.Button{Common: ui.Common{Key: "sub", Title: verb + " to notifications about " + v.is.Identifier,
		OnClick: func(*tern.Action) { p.setSubscribed(c, v, !mine); c.Redraw() }}, Text: verb, Variant: ui.ButtonQuiet, Size: ui.SizeSM}}
	if len(actors) > 0 {
		out = append(out, kit.Avatars(actors, ui.SizeSM, 4))
	}
	return out
}

// tlRecent is how many timeline rows show before "Show N earlier".
const tlRecent = 8

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return strconv.Itoa(n) + " " + many
}

func (p *Panel) actorName(v view, typ, id, fallback string) string {
	if n := v.q.ActorName(typ, id); n != "" {
		return n
	}
	if fallback != "" {
		return fallback
	}
	if typ == domain.ActorSystem || typ == "" {
		return "Multica"
	}
	return typ + " " + shortID(id)
}

// activityLine is one timeline activity the web's quiet way: a 16 px avatar, the actor, what happened in
// muted text and when.
func (p *Panel) activityLine(v view, r tlRow) tern.Element {
	e := r.Activity
	name := p.actorName(v, e.ActorType, e.ActorID, e.ActorName)
	sp := []ui.Span{kit.Sp(name, "strong"), kit.Muted(" " + activityText(v.q, e, r.Count))}
	if r.Count > 1 && deref(e.Action) != "task_completed" && deref(e.Action) != "task_failed" {
		sp = append(sp, kit.Muted(" ×"+strconv.Itoa(r.Count)))
	}
	sp = append(sp, kit.Sp(" · "+ago(e.CreatedAt.Time, v.now), "dim"))
	var lead tern.Element
	if e.ActorType == domain.ActorSystem || e.ActorType == "" {
		lead = ui.Icon{Common: ui.Common{Key: "av", Role: "mc.dt.evicon"}, Name: "activity"}
	} else {
		lead = kit.Avatar(name, e.ActorType, ui.SizeXS)
	}
	return ui.Row{Common: ui.Common{Key: "a-" + e.ID, Role: "mc.dt.event", Shrink: noShrink(), Title: e.CreatedAt.Format("2006-01-02 15:04")}, Gap: ui.GapSM, Align: ui.AlignStart, Children: []tern.Element{
		lead, ui.Text{Common: ui.Common{Key: "t", Role: "mc.dt.evtext", Grow: 1, Basis: ui.BasisFrac(0)}, Spans: sp, Wrap: ui.WrapWord}}}
}

// editor reports whether the viewer may edit/delete others' comments (workspace owner/admin).
func (p *Panel) editor(c *app.Ctx, v view) bool {
	members, _ := c.Store.Members()
	for _, m := range members {
		if m.UserID == v.me.ID {
			return m.Role == "owner" || m.Role == "admin"
		}
	}
	return false
}

// own reports whether a comment may be edited/deleted by the viewer (K/permissions/rules.ts: the member
// author, or an admin).
func own(v view, cm domain.Comment, admin bool) bool {
	return admin || (cm.AuthorType == domain.ActorMember && cm.AuthorID == v.me.ID)
}

// commentEl is one comment of a thread card (comment-card.tsx): a 24 px avatar, the author, when, then
// the markdown body indented under the name, attachments and reactions; reply/resolve/edit/delete as
// quiet icon buttons that show on hover and on the selected comment.
func (p *Panel) commentEl(c *app.Ctx, v view, th *thread, cm domain.Comment, sel string, admin, reply bool) tern.Element {
	author := p.actorName(v, cm.AuthorType, cm.AuthorID, "")
	when := ago(cm.CreatedAt.Time, v.now)
	if !cm.UpdatedAt.IsZero() && cm.UpdatedAt.Sub(cm.CreatedAt.Time) > time.Minute {
		when += " · edited"
	}
	head := []tern.Element{kit.Avatar(author, cm.AuthorType, ui.SizeMD),
		ui.Text{Common: ui.Common{Key: "who", Role: "mc.dt.author"}, Text: author, Lines: 1},
		ui.Text{Common: ui.Common{Key: "when", Role: kit.RoleCaption, Title: cm.CreatedAt.Format("2006-01-02 15:04")}, Text: when, Lines: 1}}
	if !reply && cm.Resolved() {
		head = append(head, kit.Badge("resolved", "Resolved", ui.ToneSuccess))
	}
	if cm.Type == "progress_update" {
		head = append(head, kit.Badge("kind", "Progress update", ui.ToneInfo))
	}
	btn := func(key string, icon ui.IconName, title string, do func()) tern.Element {
		return ui.Button{Common: ui.Common{Key: key, Title: title, OnClick: func(*tern.Action) { do(); c.Redraw() }}, Icon: icon, Variant: ui.ButtonQuiet, Size: ui.SizeSM}
	}
	acts := []tern.Element{btn("reply", "corner-down-right", "Reply in thread (r)", func() { p.openComposer(c, th.Root.ID, "") })}
	if !reply {
		if th.Root.Resolved() {
			acts = append(acts, btn("resolve", "undo", "Reopen thread (x)", func() { p.resolveThread(c, v, th.Root, false) }))
		} else {
			acts = append(acts, btn("resolve", "check", "Resolve thread (x)", func() { p.resolveThread(c, v, th.Root, true) }))
		}
	}
	if own(v, cm, admin) && cm.DeletedAt.IsZero() {
		acts = append(acts, btn("edit", "pen", "Edit comment", func() { p.editComment(c, v, cm) }),
			btn("delete", "trash", "Delete comment", func() { p.deleteComment(c, v, cm) }))
	}
	head = append(head, ui.Row{Common: ui.Common{Key: "acts", Role: "mc.dt.acts", Grow: 1}, Gap: ui.GapNone, Align: ui.AlignCenter, Justify: ui.JustifyEnd, Children: acts})
	var body []tern.Element
	if !cm.DeletedAt.IsZero() {
		body = append(body, quiet("del", "This comment was deleted."))
	} else {
		body = append(body, ui.Md{Common: ui.Common{Key: "md", Role: "mc.dt.prose"}, Text: webMarkdown(cm.Content)})
		for _, a := range cm.Attachments {
			body = append(body, ui.Attachment{CommonWithoutActions: ui.CommonWithoutActions{Key: "att-" + a.ID, Href: a.DownloadURL},
				Name: a.Filename, Mime: a.ContentType, Size: &a.SizeBytes, Variant: ui.AttachmentChip})
		}
		if rs := commentReactions(cm.Reactions, v.me.ID); len(rs) > 0 {
			body = append(body, ui.Row{Common: ui.Common{Key: "react"}, Gap: ui.GapXS, Wrap: true, Children: reactionChips("r", rs)})
		}
	}
	id := "c:" + cm.ID
	col := ui.Col{Common: ui.Common{Key: "c-" + cm.ID, Role: "mc.dt.cmt", OnClick: func(*tern.Action) { p.pick(secActivity, id); c.Redraw() }}, Gap: ui.GapXS, Children: []tern.Element{
		ui.Row{Common: ui.Common{Key: "h", Role: "mc.dt.chead"}, Gap: ui.GapSM, Align: ui.AlignCenter, Children: head},
		ui.Col{Common: ui.Common{Key: "b", Role: "mc.dt.cbody"}, Gap: ui.GapSM, Children: body},
	}}
	if sel == id {
		col.Mark = kit.MarkSel
	}
	return col
}

// pick selects an item with the pointer without running its action.
func (p *Panel) pick(sec, id string) {
	for i, it := range p.items[sec] {
		if it.id == id {
			p.focus, p.cur[sec] = sec, i
			return
		}
	}
}

// commentAct is enter on a comment: its action menu.
func (p *Panel) commentAct(cm domain.Comment) func(*app.Ctx) {
	return func(c *app.Ctx) {
		v, ok := p.load(c)
		if !ok {
			return
		}
		th := p.threadOf(c, v, cm.ID)
		if th == nil {
			return
		}
		if th.Root.Resolved() && !p.open[th.Root.ID] && cm.ID == th.Root.ID && len(th.Replies) > 0 {
			p.open[th.Root.ID] = true
			return
		}
		opts := []option{{ID: "reply", Label: "Reply in thread"}}
		if th.Root.Resolved() {
			opts = append(opts, option{ID: "resolve", Label: "Reopen thread"})
		} else {
			opts = append(opts, option{ID: "resolve", Label: "Resolve thread", Tone: ui.ToneSuccess})
		}
		if own(v, cm, p.editor(c, v)) && cm.DeletedAt.IsZero() {
			opts = append(opts, option{ID: "edit", Label: "Edit comment"}, option{ID: "delete", Label: "Delete comment", Tone: ui.ToneError})
		}
		if th.Root.Resolved() && p.open[th.Root.ID] {
			opts = append(opts, option{ID: "fold", Label: "Fold resolved thread"})
		}
		opts = append(opts, option{ID: "cancel", Label: "Cancel"})
		p.st.push(newChoice(&p.st, author(p, v, cm), kit.Trunc(plainText(cm.Content), 140), "", opts, func(id string) {
			switch id {
			case "reply":
				p.openComposer(c, th.Root.ID, "")
			case "resolve":
				p.resolveThread(c, v, th.Root, !th.Root.Resolved())
			case "edit":
				p.editComment(c, v, cm)
			case "delete":
				p.deleteComment(c, v, cm)
			case "fold":
				p.open[th.Root.ID] = false
			}
		}))
	}
}

func author(p *Panel, v view, cm domain.Comment) string {
	return p.actorName(v, cm.AuthorType, cm.AuthorID, "") + " · " + kit.Ago(cm.CreatedAt.Time, v.now)
}

func (p *Panel) commentsOf(c *app.Ctx, v view) []domain.Comment {
	cs, st := c.Store.Comments(v.is.ID)
	if st.Loaded {
		return cs
	}
	tl, _ := c.Store.Timeline(v.is.ID)
	return commentsFromTimeline(tl)
}

func (p *Panel) threadOf(c *app.Ctx, v view, commentID string) *thread {
	for _, th := range buildThreads(p.commentsOf(c, v)) {
		if th.Root.ID == commentID {
			return &th
		}
		for _, r := range th.Replies {
			if r.ID == commentID {
				return &th
			}
		}
	}
	return nil
}

// selectedThread is the thread of the selected comment when the activity section is focused.
func (p *Panel) selectedThread(c *app.Ctx) *thread {
	if p.focus != secActivity {
		return nil
	}
	id, ok := strings.CutPrefix(p.curID(secActivity), "c:")
	if !ok {
		return nil
	}
	v, ok := p.load(c)
	if !ok {
		return nil
	}
	return p.threadOf(c, v, id)
}

func (p *Panel) resolveThread(c *app.Ctx, v view, root domain.Comment, resolve bool) {
	msg := "Thread reopened"
	if resolve {
		msg = "Thread resolved"
	}
	p.mutate(c, "Resolve", msg, func(ctx context.Context) error { return c.Store.ResolveComment(ctx, v.is.ID, root.ID, resolve) })
}

func (p *Panel) editComment(c *app.Ctx, v view, cm domain.Comment) {
	p.openComposer(c, deref(cm.ParentID), cm.ID)
	if p.comp != nil {
		p.comp.line.Set(cm.Content)
	}
}

func (p *Panel) deleteComment(c *app.Ctx, v view, cm domain.Comment) {
	p.st.push(newChoice(&p.st, "Delete comment?", kit.Trunc(plainText(cm.Content), 140)+"\n\nA comment with replies stays as a tombstone.", ui.ToneError,
		[]option{{ID: "delete", Label: "Delete", Tone: ui.ToneError}, {ID: "cancel", Label: "Cancel"}},
		func(id string) {
			if id == "delete" {
				p.mutate(c, "Delete comment", "Comment deleted", func(ctx context.Context) error { return c.Store.DeleteComment(ctx, v.is.ID, cm.ID) })
			}
		}))
}

// ---- composer ----

// composer is the comment field: enter sends, shift+enter adds a line, '@' opens the mention list.
type composer struct {
	issueID, ident string
	parent         string // thread root when replying
	editID         string // comment being edited
	line           *kit.Line
	cands          []kit.PickItem
	mcur           int
	mStart         int // index of the '@' of the active mention, -1 none
	mDismissed     int // '@' index the user dismissed with esc

	mu         sync.Mutex // guards the preview fields (written by the debounced fetch)
	gen        int        // edit generation for the debounced trigger preview
	preview    *domain.CommentTriggerPreview
	previewErr error
}

// drafts keeps unsent composer text per issue+thread for the run (esc keeps it, a failed send restores it).
var (
	draftsMu sync.Mutex
	drafts   = map[string]string{}
)

func setDraft(key, text string) {
	draftsMu.Lock()
	defer draftsMu.Unlock()
	if text == "" {
		delete(drafts, key)
	} else {
		drafts[key] = text
	}
}

func draft(key string) string { draftsMu.Lock(); defer draftsMu.Unlock(); return drafts[key] }

func (p *Panel) openComposer(c *app.Ctx, parent, editID string) {
	v, ok := p.load(c)
	if !ok {
		return
	}
	cm := &composer{issueID: v.is.ID, ident: v.is.Identifier, parent: parent, editID: editID, mStart: -1, mDismissed: -1}
	cm.line = kit.NewLine(draft(v.is.ID+"/"+parent), true)
	cm.cands = mentionItems(c)
	p.comp = cm
	p.setFocus(secActivity)
	if editID == "" {
		cm.schedulePreview(c)
	}
}

func mentionItems(c *app.Ctx) []kit.PickItem {
	return append([]kit.PickItem(nil), AssigneeItems(c)[1:]...)
}

func (cm *composer) mentionVisible() []kit.PickItem {
	if cm.mStart < 0 {
		return nil
	}
	return mentionMatches(cm.cands, string(cm.line.Text[cm.mStart+1:cm.line.Cur]), 6)
}

// mentionMatches are the candidates whose name contains q (case-insensitive), earliest match first, at
// most max. Only the name counts, as in the web's mention list: a fuzzy match over the detail and the id
// (a uuid) would offer people whose names share nothing with what was typed.
func mentionMatches(cands []kit.PickItem, q string, max int) []kit.PickItem {
	q = strings.ToLower(q)
	type hit struct {
		it kit.PickItem
		at int
	}
	var hits []hit
	for _, it := range cands {
		if at := strings.Index(strings.ToLower(it.Label), q); at >= 0 {
			hits = append(hits, hit{it, at})
		}
	}
	slices.SortStableFunc(hits, func(a, b hit) int { return a.at - b.at })
	out := make([]kit.PickItem, 0, min(len(hits), max))
	for _, h := range hits[:min(len(hits), max)] {
		out = append(out, h.it)
	}
	return out
}

func (cm *composer) syncMention() {
	start, _, ok := mentionQuery(cm.line.Text, cm.line.Cur)
	switch {
	case !ok:
		cm.mStart = -1
	case start == cm.mDismissed:
		cm.mStart = -1
	default:
		if start != cm.mStart {
			cm.mcur = 0
		}
		cm.mStart = start
	}
}

func (cm *composer) key(c *app.Ctx, p *Panel, k tern.Key) {
	if vis := cm.mentionVisible(); cm.mStart >= 0 {
		switch {
		case k.Name == "down" || (k.Ctrl && k.Name == "n"):
			cm.mcur = kit.Move(cm.mcur, len(vis), 1)
			return
		case k.Name == "up" || (k.Ctrl && k.Name == "p"):
			cm.mcur = kit.Move(cm.mcur, len(vis), -1)
			return
		case (k.Name == "enter" && !k.Shift && !k.Alt) || k.Name == "tab":
			if len(vis) > 0 {
				cm.pickMention(vis[kit.Move(cm.mcur, len(vis), 0)])
				cm.schedulePreview(c)
				return
			}
		case k.Name == "escape":
			cm.mDismissed, cm.mStart = cm.mStart, -1
			return
		}
	}
	switch cm.line.Key(k) {
	case kit.Cancelled:
		if cm.editID == "" {
			setDraft(cm.issueID+"/"+cm.parent, cm.line.String())
		}
		p.comp = nil
	case kit.Submitted:
		cm.send(c, p)
	case kit.Edited:
		cm.syncMention()
		if cm.editID == "" {
			cm.schedulePreview(c)
		}
	}
}

func (cm *composer) pickMention(it kit.PickItem) {
	typ, id, _ := strings.Cut(it.ID, ":")
	text, cur := insertMention(cm.line.Text, cm.mStart, cm.line.Cur, mentionLink(it.Label, typ, id))
	cm.line.Text, cm.line.Cur = text, cur
	cm.mStart = -1
}

// schedulePreview asks the server which agents the comment would trigger, 400 ms after the last edit.
func (cm *composer) schedulePreview(c *app.Ctx) {
	cm.mu.Lock()
	cm.gen++
	gen := cm.gen
	cm.mu.Unlock()
	content, parent := cm.line.String(), cm.parent
	current := func() bool { cm.mu.Lock(); defer cm.mu.Unlock(); return gen == cm.gen }
	go func() {
		time.Sleep(400 * time.Millisecond)
		if !current() {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		pv, err := c.Store.Client().CommentTriggerPreview(ctx, cm.issueID, content, parent)
		cm.mu.Lock()
		if gen == cm.gen {
			cm.preview, cm.previewErr = &pv, err
		}
		cm.mu.Unlock()
		c.Redraw()
	}()
}

// send posts (or saves) the comment. A new comment that may start an agent run asks first: the server
// preview names who it triggers; when the preview is unknown, an agent assignee or an agent mention is
// enough to ask.
func (cm *composer) send(c *app.Ctx, p *Panel) {
	text := strings.TrimSpace(cm.line.String())
	if text == "" {
		return
	}
	if cm.editID == "" {
		v, _ := p.load(c)
		assignee, _ := v.is.Assignee()
		cm.mu.Lock()
		pv, perr := cm.preview, cm.previewErr
		cm.mu.Unlock()
		if ask, who := commentMayTrigger(text, pv, perr, assignee); ask {
			what := "This comment may start an agent run (the trigger preview is not available)."
			label := "Send and let it start"
			if who != "" {
				what = who + " will start working when this comment is posted."
				label = "Send · " + who + " starts"
			}
			p.st.push(newChoice(&p.st, "Start an agent run?", what+"\n\nStart the comment with /note to post it without triggering anyone.", ui.ToneWarning,
				[]option{{ID: "send", Label: label}, {ID: "back", Label: "Keep editing"}},
				func(id string) {
					if id == "send" {
						cm.post(c, p, text)
					}
				}))
			return
		}
	}
	cm.post(c, p, text)
}

func (cm *composer) post(c *app.Ctx, p *Panel, text string) {
	issueID, parent, editID := cm.issueID, cm.parent, cm.editID
	p.comp = nil
	if editID != "" { // an edit never touches the thread's unsent draft
		p.mutate(c, "Edit comment", "Comment updated", func(ctx context.Context) error { return c.Store.UpdateComment(ctx, issueID, editID, text) })
		return
	}
	setDraft(issueID+"/"+parent, "")
	// select the new comment once it lands (the store appends it to the comments list optimistically)
	cs, _ := c.Store.Comments(issueID)
	p.selNewAfter = len(cs)
	p.mutate(c, "Comment", "", func(ctx context.Context) error {
		_, err := c.Store.AddComment(ctx, issueID, text, parent)
		if err != nil {
			setDraft(issueID+"/"+parent, text) // keep the text for a retry
		}
		return err
	})
}

// commentMayTrigger decides whether posting text needs the run confirm, and names who starts: /note never
// triggers; a loaded preview decides; without one, an agent/squad assignee or mention may trigger.
func commentMayTrigger(text string, pv *domain.CommentTriggerPreview, perr error, assigneeType string) (bool, string) {
	if strings.HasPrefix(strings.TrimSpace(text), "/note") {
		return false, ""
	}
	if pv != nil && perr == nil {
		names := make([]string, len(pv.Agents))
		for i, a := range pv.Agents {
			names[i] = a.Name
		}
		return len(names) > 0, strings.Join(names, ", ")
	}
	if assigneeType == domain.ActorAgent || assigneeType == domain.ActorSquad ||
		strings.Contains(text, "(mention://agent/") || strings.Contains(text, "(mention://squad/") {
		return true, ""
	}
	return false, ""
}

// sendButton is the composer's round send button (muted and disabled while there is nothing to send).
func (p *Panel) sendButton(c *app.Ctx, enabled bool) tern.Element {
	b := ui.Button{Common: ui.Common{Key: "send", Role: "mc.dt.send", Title: "Send (enter)", OnClick: func(*tern.Action) {
		if p.comp != nil {
			p.comp.send(c, p)
		}
		c.Redraw()
	}}, Icon: "arrow-up", Variant: ui.ButtonPrimary, Size: ui.SizeSM}
	if !enabled {
		b.Variant, b.Disabled = ui.ButtonDefault, ui.Because("Write something first")
	}
	return b
}

// composerBox is the web's comment box under Activity: a "Leave a comment…" frame with a muted round
// send button (click or c opens the composer). While the composer is open it is docked at the bottom of
// the pane (composerDock) and this frame says so.
func (p *Panel) composerBox(c *app.Ctx, v view, sz app.Size) tern.Element {
	if cm := p.comp; cm != nil && cm.issueID == v.is.ID {
		draft := strings.TrimSpace(cm.line.String())
		text := "Writing in the box at the bottom…"
		if draft != "" {
			text = kit.Trunc(plainText(draft), 160)
		}
		return ui.Col{Common: ui.Common{Key: "composer", Role: kit.RoleComposer, Mark: "focus"}, Gap: ui.GapXS, Children: []tern.Element{
			ui.Text{Common: ui.Common{Key: "ph", Role: "mc.dt.placeholder"}, Text: text, Lines: 2},
			ui.Row{Common: ui.Common{Key: "bar", Role: "mc.dt.cbar"}, Gap: ui.GapSM, Align: ui.AlignCenter, Justify: ui.JustifyEnd, Children: []tern.Element{
				caption("keys", "esc closes and keeps the draft"), p.sendButton(c, draft != "")}},
		}}
	}
	box := ui.Col{Common: ui.Common{Key: "composer", Role: kit.RoleComposer, Title: "Comment (c)",
		OnClick: func(*tern.Action) { p.openComposer(c, "", ""); c.Redraw() }}, Gap: ui.GapXS, Children: []tern.Element{
		ui.Text{Common: ui.Common{Key: "ph", Role: "mc.dt.placeholder"}, Text: "Leave a comment…", Lines: 1},
		ui.Row{Common: ui.Common{Key: "bar", Role: "mc.dt.cbar"}, Gap: ui.GapSM, Align: ui.AlignCenter, Justify: ui.JustifyEnd, Children: []tern.Element{
			caption("keys", "c to write · @ mentions"), p.sendButton(c, false)}},
	}}
	if p.isCur(secActivity, "compose") {
		box.Mark = kit.MarkCursor
	}
	return box
}

// composerDock is the open composer, docked at the bottom of the pane like the web's sticky comment box:
// the editor with the @mention list, the trigger preview and the toolbar.
func (p *Panel) composerDock(c *app.Ctx, sz app.Size) tern.Element {
	cm := p.comp
	v, ok := p.load(c)
	if !ok {
		return nil
	}
	head := ""
	switch {
	case cm.editID != "":
		head = "Editing your comment"
	case cm.parent != "":
		head = "Replying in thread"
		if th := p.threadOf(c, v, cm.parent); th != nil {
			head = "Replying to " + p.actorName(v, th.Root.AuthorType, th.Root.AuthorID, "")
		}
	}
	var body []tern.Element
	if head != "" {
		body = append(body, ui.Row{Common: ui.Common{Key: "ctx"}, Gap: ui.GapXS, Align: ui.AlignCenter, Children: []tern.Element{
			ui.Icon{Common: ui.Common{Key: "i", Role: "mc.dt.addicon"}, Name: "corner-down-right"}, caption("t", head)}})
	}
	if vis := cm.mentionVisible(); cm.mStart >= 0 {
		var rows []tern.Element
		sel := ""
		for i, it := range vis {
			row := ui.Item{Common: ui.Common{Key: it.ID}, Label: ui.T("@" + it.Label), Detail: ui.T(it.Detail)}
			if i == kit.Move(cm.mcur, len(vis), 0) {
				sel, row.Mark = it.ID, kit.MarkSel
			}
			rows = append(rows, row)
		}
		if len(rows) == 0 {
			rows = append(rows, ui.Item{Common: ui.Common{Key: "none"}, Label: ui.Spans(kit.Muted("No one matches"))})
		}
		body = append(body, ui.List{CommonWithoutMax: ui.CommonWithoutMax{Key: "mentions", Role: "mc.dt.mentions",
			OnSelect: func(ev *tern.Select) { // a click highlights a row: enter/tab must insert that one
				key := kit.ItemKey(ev.ID, ev.Item)
				for i, it := range vis {
					if it.ID == key {
						cm.mcur = i
					}
				}
				c.Redraw()
			},
			OnActivate: func(ev *tern.Activate) {
				key := kit.ItemKey(ev.ID, ev.Item)
				for _, it := range vis {
					if it.ID == key {
						cm.pickMention(it)
						cm.schedulePreview(c)
					}
				}
				c.Redraw()
			}}, Selected: sel, Children: rows})
	}
	text := cm.line.String()
	cur := len(utf16.Encode(cm.line.Text[:cm.line.Cur]))
	body = append(body, ui.Editor{Common: ui.Common{Key: "field"}, MaxLines: 10, Field: ui.Field{Text: text, Cursor: &cur,
		Decor: mentionDecor(text), Placeholder: ui.T("Leave a comment… (@ to mention, /note to post without triggering)")}})
	bar := []tern.Element{}
	if chips := cm.chips(); chips != nil {
		bar = append(bar, chips)
	}
	bar = append(bar, ui.Row{Common: ui.Common{Key: "end", Grow: 1}, Gap: ui.GapSM, Align: ui.AlignCenter, Justify: ui.JustifyEnd, Children: []tern.Element{
		caption("keys", "enter send · shift+enter new line · esc close"), p.sendButton(c, !cm.line.Empty())}})
	body = append(body, ui.Row{Common: ui.Common{Key: "bar", Role: "mc.dt.cbar"}, Gap: ui.GapSM, Align: ui.AlignCenter, Wrap: true, Children: bar})
	return ui.Overlay{Common: ui.Common{Key: "composer", Role: "mc.dt.dock"}, Side: ui.SideBottom, Variant: ui.OverlayInset,
		Children: []tern.Element{ui.Col{Common: ui.Common{Key: "box", Role: kit.RoleComposer, Mark: "focus"}, Gap: ui.GapSM, Children: body}}}
}

var mentionRe = regexp.MustCompile(`\[@[^\]]*\]\(mention://[^)]*\)`)

// mentionDecor styles each mention link in the field (offsets in UTF-16 units, as Tern's field uses).
func mentionDecor(text string) []ui.Decor {
	var out []ui.Decor
	for _, m := range mentionRe.FindAllStringIndex(text, -1) {
		from := len(utf16.Encode([]rune(text[:m[0]])))
		to := from + len(utf16.Encode([]rune(text[m[0]:m[1]])))
		out = append(out, ui.Decor{From: from, To: to, S: "accent"})
	}
	return out
}

// chips shows who the comment will trigger (server preview); never a steer.
func (cm *composer) chips() tern.Element {
	if cm.editID != "" {
		return nil
	}
	if strings.HasPrefix(strings.TrimSpace(cm.line.String()), "/note") {
		return ui.Text{Common: ui.Common{Key: "chips"}, Spans: []ui.Span{kit.Muted("/note: no agent will be triggered")}}
	}
	cm.mu.Lock()
	pv, perr := cm.preview, cm.previewErr
	cm.mu.Unlock()
	if perr != nil {
		return ui.Text{Common: ui.Common{Key: "chips"}, Spans: []ui.Span{kit.Muted("Trigger preview unavailable: " + errText(perr))}}
	}
	if pv == nil {
		return nil
	}
	if len(pv.Agents) == 0 {
		return ui.Text{Common: ui.Common{Key: "chips"}, Spans: []ui.Span{kit.Muted("No agent will be triggered")}}
	}
	els := []tern.Element{ui.Text{Common: ui.Common{Key: "lead"}, Spans: []ui.Span{kit.Muted("Will trigger")}}}
	for _, a := range pv.Agents {
		why := strings.ReplaceAll(a.Reason, "_", " ")
		if why == "" {
			why = strings.ReplaceAll(a.Source, "_", " ")
		}
		els = append(els, ui.Badge{Common: ui.Common{Key: "ag-" + a.ID, Tone: ui.ToneAccent, Title: why}, Text: a.Name})
	}
	return ui.Row{Common: ui.Common{Key: "chips"}, Gap: ui.GapSM, Align: ui.AlignCenter, Wrap: true, Children: els}
}

func (cm *composer) hints() []app.Hint {
	if cm.mStart >= 0 {
		return []app.Hint{{Keys: "↑↓", What: "person"}, {Keys: "enter/tab", What: "mention"}, {Keys: "esc", What: "dismiss"}}
	}
	return []app.Hint{{Keys: "enter", What: "send"}, {Keys: "shift+enter", What: "new line"}, {Keys: "@", What: "mention"}, {Keys: "esc", What: "close (keeps draft)"}}
}
