// Package chat is the Chat view (id "chat"): the viewer's conversations with agents. A session list
// (pinned first, then by last message; archived apart), a thread that renders each turn's task timeline
// as a trace, failure bubbles, no-reply notices and wakeup dividers, and a composer with the agent and
// project pickers, @mentions and /skill links. A new chat is created on its first send. While a turn is
// in flight the composer steers or queues as the server allows (can_supplement / supports_queue); it
// never stops or cancels a run. Live updates come from the store's realtime events; without them the
// view polls the pending task, messages and transcript every 1.5 s while a turn runs. Chat is a
// person's data: an agent task token gets 403 and the view says so (needpat).
package chat

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf16"

	"github.com/stencil-hq/tern-sdk/go/tern"
	"github.com/stencil-hq/tern-sdk/go/tern/el"
	"github.com/stencil-hq/tern-sdk/go/tern/ui"

	"github.com/theblazehen/tern-multica/internal/api"
	"github.com/theblazehen/tern-multica/internal/app"
	"github.com/theblazehen/tern-multica/internal/domain"
	"github.com/theblazehen/tern-multica/internal/kit"
	"github.com/theblazehen/tern-multica/internal/view/needpat"
)

func init() { app.RegisterView("chat", func() app.View { return New() }) }

// View is the chat page.
type View struct {
	mu sync.Mutex

	sel          string // selected session id; "" = a new chat not yet created
	selIdx       int
	thread       bool // compact/normal: drilled into the thread
	composing    bool // the composer owns the keyboard
	showArchived bool
	wide         bool // last render was side by side (enter writes instead of drilling in)

	input        *kit.Line
	draftAgent   string  // agent of the new chat
	draftProject *string // project of the new chat
	sending      bool

	pick    *kit.Pick
	pickFor string // agent | project | mention | skill
	rename  *kit.Line
	confirm *confirm

	openTraces map[string]bool // trace keys the reader unfolded
	openLines  map[string]bool // trace line keys unfolded
	readMarked map[string]bool
	unfold     bool // o: every settled trace open
	skills     map[string][]skill

	pollOnce   sync.Once
	lastRender time.Time
}

type confirm struct {
	head, text, verb string
	run              func()
}

type skill struct {
	ID, Name, Description string
}

// New builds the view.
func New() *View {
	return &View{input: kit.NewLine("", true), openTraces: map[string]bool{}, openLines: map[string]bool{},
		readMarked: map[string]bool{}, skills: map[string][]skill{}}
}

// ID implements app.View.
func (*View) ID() string { return "chat" }

// Title implements app.View.
func (*View) Title() string { return "Chat" }

// Badge counts sessions with unread replies.
func (*View) Badge(c *app.Ctx) string {
	l, st := c.Store.ChatSessions()
	if st.Err != nil {
		return ""
	}
	n := 0
	for _, s := range l {
		if s.HasUnread && s.Status != "archived" {
			n++
		}
	}
	if n == 0 {
		return ""
	}
	return fmt.Sprint(n)
}

// Capturing implements app.View.
func (v *View) Capturing() bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.composing || v.pick.Open() || v.rename != nil || v.confirm != nil
}

// Open has nothing to show for an issue: chats are not issues.
func (*View) Open(*app.Ctx, string) bool { return false }

// Selected implements app.Selector: a chat session has no issue under the cursor.
func (*View) Selected(*app.Ctx) string { return "" }

// ---- data ----

func (v *View) sessions(c *app.Ctx) (active, archived []domain.ChatSession) {
	l, _ := c.Store.ChatSessions()
	return orderSessions(l)
}

// listed is the session list in display order (archived appended when shown).
func (v *View) listed(c *app.Ctx) []domain.ChatSession {
	a, ar := v.sessions(c)
	if v.showArchived {
		return append(a, ar...)
	}
	return a
}

func (v *View) session(c *app.Ctx, id string) (domain.ChatSession, bool) {
	l, _ := c.Store.ChatSessions()
	for _, s := range l {
		if s.ID == id {
			return s, true
		}
	}
	return domain.ChatSession{}, false
}

// resolve keeps the selection valid: the remembered session, else the one now at its index, else a new
// chat. Called with the lock held.
func (v *View) resolve(c *app.Ctx) {
	if v.sel == "" && !v.sending && v.draftAgent != "" {
		return // composing a new chat
	}
	l := v.listed(c)
	if i := slices.IndexFunc(l, func(s domain.ChatSession) bool { return s.ID == v.sel }); i >= 0 {
		v.selIdx = i
		return
	}
	if v.sending {
		return // the new session is on its way into the list
	}
	if _, ok := v.session(c, v.sel); ok && v.sel != "" {
		return // archived and hidden: keep it
	}
	if len(l) > 0 {
		v.sel = l[min(v.selIdx, len(l)-1)].ID
		return
	}
	v.sel = ""
}

func (v *View) agentName(c *app.Ctx, id string) string {
	if n := c.Store.QueryContext().ActorName(domain.ActorAgent, id); n != "" {
		return n
	}
	return "Agent"
}

func (v *View) me(c *app.Ctx) string {
	u, _ := c.Store.Me()
	return u.ID
}

// currentAgent is the agent the composer talks to.
func (v *View) currentAgent(c *app.Ctx) string {
	if s, ok := v.session(c, v.sel); ok && v.sel != "" {
		return s.AgentID
	}
	if v.draftAgent != "" {
		return v.draftAgent
	}
	agents, _ := c.Store.Agents()
	mine, others := agentChoices(agents, v.me(c))
	if len(mine) > 0 {
		return mine[0].ID
	}
	if len(others) > 0 {
		return others[0].ID
	}
	return ""
}

func (v *View) currentProject(c *app.Ctx) *string {
	if s, ok := v.session(c, v.sel); ok && v.sel != "" {
		return s.ProjectID
	}
	return v.draftProject
}

func (v *View) pending(c *app.Ctx) domain.PendingChatTask {
	if v.sel == "" {
		return domain.PendingChatTask{SupportsQueue: true}
	}
	p, _ := c.Store.PendingChatTask(v.sel)
	return p
}

// ---- polling (no realtime: refresh the turn in flight every 1.5 s) ----

func (v *View) startPoll(c *app.Ctx) {
	v.pollOnce.Do(func() {
		go func() {
			t := time.NewTicker(1500 * time.Millisecond)
			defer t.Stop()
			for range t.C {
				v.mu.Lock()
				sid, active := v.sel, time.Since(v.lastRender) < 10*time.Second
				v.mu.Unlock()
				if !active || sid == "" {
					continue
				}
				p, st := c.Store.PendingChatTask(sid)
				if !st.Loaded || !inFlight(p) {
					continue
				}
				mode, _ := c.Store.Realtime()
				if mode != "realtime" {
					c.Store.Invalidate(api.KindChat, sid)
					c.Store.Invalidate(api.KindTask, p.TaskID)
				}
				c.Redraw() // the elapsed timer and the status words
			}
		}()
	})
}

// ---- render ----

// Render implements app.View.
func (v *View) Render(c *app.Ctx, sz app.Size) []tern.Element {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.lastRender = time.Now()
	v.wide = sz.Density == app.Wide
	v.startPoll(c)

	all, st := c.Store.ChatSessions()
	if needpat.Is(st.Err) {
		v.composing, v.thread = false, false
		return []tern.Element{kit.Head("Chat", ""), needpat.Card(c, "chat", "a person’s conversations with agents", st.Err)}
	}
	v.resolve(c)
	unread := 0
	for _, s := range all {
		if s.HasUnread && s.Status != "archived" {
			unread++
		}
	}
	meta := fmt.Sprintf("%d chats", len(all))
	if unread > 0 {
		meta += fmt.Sprintf(" · %d unread", unread)
	}
	newBtn := ui.Button{Common: ui.Common{Key: "new", OnClick: func(*tern.Action) {
		v.mu.Lock()
		v.openAgentPick(c)
		v.mu.Unlock()
		c.Redraw()
	}}, Icon: ui.IconPlus, Text: "New chat", Keys: []string{"n"}, Variant: ui.ButtonDefault, Size: ui.SizeSM}
	head := kit.Head("Chat", meta, newBtn)

	if !st.Loaded {
		if st.Err != nil {
			return []tern.Element{head, kit.Failed("chats", st.Err)}
		}
		return []tern.Element{head, kit.Loading("chats")}
	}
	if sz.Density == app.Wide {
		// The web's chat page: the session list in a fixed column (its 300 px panel), the thread beside it.
		listW := min(52, max(38, sz.Cols/4))
		left := ui.Col{Common: ui.Common{Key: "list", Role: roleList, Min: &ui.Bounds{W: ui.Ch(float64(listW))}, Max: &ui.Bounds{W: ui.Ch(float64(listW))}}, Children: []tern.Element{v.list(c, sz)}}
		tw := sz.Cols - listW - 4
		right := ui.Col{Common: ui.Common{Key: "thread", Grow: 1, Basis: ui.BasisFrac(0)}, Gap: ui.GapMD,
			Children: v.threadPane(c, app.Size{Cols: tw, Rows: sz.Rows, Density: app.DensityFor(tw)})}
		v.markRead(c)
		return []tern.Element{head, ui.Row{Common: ui.Common{Key: "md"}, Align: ui.AlignStretch, Gap: ui.GapLG, Children: []tern.Element{left, right}}}
	}
	if v.thread || v.composing {
		v.markRead(c)
		return append([]tern.Element{head}, v.threadPane(c, sz)...)
	}
	return []tern.Element{head, v.list(c, sz)}
}

// markRead clears a shown session's unread state once (POST /read), as opening it does on the web.
func (v *View) markRead(c *app.Ctx) {
	s, ok := v.session(c, v.sel)
	if !ok || !s.HasUnread {
		delete(v.readMarked, v.sel)
		return
	}
	if v.readMarked[s.ID] {
		return
	}
	v.readMarked[s.ID] = true
	id := s.ID
	go func() {
		if err := c.Store.Client().MarkChatRead(context.Background(), id); err != nil {
			c.Errorf("Couldn't mark the chat read: %v", err)
			return
		}
		c.Store.Invalidate(api.KindChat, "")
	}()
}

func (v *View) list(c *app.Ctx, sz app.Size) tern.Element {
	l := v.listed(c)
	_, archived := v.sessions(c)
	if len(l) == 0 && len(archived) == 0 {
		return ui.Col{Common: ui.Common{Key: "empty"}, Children: []tern.Element{
			kit.Empty("Chat with your agents", "Ask for a summary, plan your day, or hand off a quick task. Press N to start a chat."),
		}}
	}
	now := c.Store.Now()
	size := max(6, (sz.Rows-10)/3)
	cur := max(0, slices.IndexFunc(l, func(s domain.ChatSession) bool { return s.ID == v.sel }))
	lo, hi := kit.Page(cur, len(l), size)
	var kids []tern.Element
	if len(l) == 0 {
		kids = append(kids, ui.Text{Common: ui.Common{Key: "none", Role: roleCaption}, Text: "No active chats.", Lines: 1})
	}
	for _, s := range l[lo:hi] {
		kids = append(kids, v.sessionRow(c, s, now))
	}
	if lo > 0 || hi < len(l) {
		kids = append(kids, ui.Text{Common: ui.Common{Key: "page", Role: roleCaption}, Text: fmt.Sprintf("%d–%d of %d chats", lo+1, hi, len(l)), Lines: 1})
	}
	if len(archived) > 0 {
		label := fmt.Sprintf("Show %d archived", len(archived))
		if v.showArchived {
			label = "Hide archived"
		}
		kids = append(kids, ui.Button{Common: ui.Common{Key: "arch", OnClick: func(*tern.Action) {
			v.mu.Lock()
			v.showArchived = !v.showArchived
			v.mu.Unlock()
			c.Redraw()
		}}, Icon: ui.IconBox, Text: label, Keys: []string{"v"}, Variant: ui.ButtonQuiet, Size: ui.SizeSM})
	}
	return ui.Col{Common: ui.Common{Key: "sessions-col"}, Gap: ui.GapNone, Children: kids}
}

// sessionRow is one chat in the list (chat-session-list): the agent's avatar; the title (bold while it has
// an unread reply, a brand dot before it), a pin, the time of the last message; the agent and a preview of
// the last message. A click selects it, a double click opens the thread.
func (v *View) sessionRow(c *app.Ctx, s domain.ChatSession, now time.Time) tern.Element {
	title := s.Title
	if title == "" {
		title = "New chat"
	}
	agent := v.agentName(c, s.AgentID)
	var l1 []tern.Element
	if s.HasUnread {
		l1 = append(l1, el.Span{Common: ui.Common{Key: "dot", Title: "Unread reply"}, Class: "mc-unread"})
	}
	role := roleRowTitle
	if s.HasUnread {
		role = roleRowUnread
	}
	l1 = append(l1, ui.Text{Common: ui.Common{Key: "t", Role: role, Grow: 1, Basis: ui.BasisFrac(0), Title: title}, Text: title, Lines: 1, Wrap: ui.WrapNone, Truncate: ui.TruncateEnd})
	if s.Pinned {
		l1 = append(l1, ui.Icon{Common: ui.Common{Key: "pin", Title: "Pinned"}, Name: ui.IconPin})
	}
	l1 = append(l1, ui.Text{Common: ui.Common{Key: "age", Role: roleCaption}, Text: kit.AgoShort(lastAt(&s), now), Lines: 1})
	preview := ""
	if lm := s.LastMessage; lm != nil {
		switch {
		case lm.FailureReason != nil:
			preview = "Failed: " + failureReason(*lm.FailureReason)
		case lm.MessageKind == "no_response":
			preview = "No text reply"
		default:
			preview = plainLine(lm.Content)
		}
		if lm.Role == "user" {
			preview = "You: " + preview
		}
	}
	l2 := []ui.Span{kit.Sp(agent, "")}
	if preview != "" {
		l2 = append(l2, kit.Sp("  ·  "+preview, ""))
	}
	if s.Status == "archived" {
		l2 = append(l2, kit.Sp("  ·  archived", "warning"))
	}
	id := s.ID
	cm := ui.Common{Key: "s-" + id, Role: roleRow, Title: preview,
		OnClick: func(*tern.Action) {
			v.mu.Lock()
			v.choose(c, id)
			v.mu.Unlock()
			c.Redraw()
		},
		OnDblClick: func(*tern.Action) {
			v.mu.Lock()
			v.choose(c, id)
			v.thread, v.composing = true, true
			v.mu.Unlock()
			c.Redraw()
		}}
	if id == v.sel {
		cm.Mark = kit.MarkSel
	}
	return ui.Row{Common: cm, Align: ui.AlignCenter, Children: []tern.Element{
		kit.Avatar(agent, kit.KindAgent, ui.SizeLG),
		ui.Col{Common: ui.Common{Key: "b", Grow: 1, Basis: ui.BasisFrac(0)}, Gap: ui.GapNone, Children: []tern.Element{
			ui.Row{Common: ui.Common{Key: "l1"}, Align: ui.AlignCenter, Children: l1},
			ui.Text{Common: ui.Common{Key: "l2", Role: roleCaption}, Spans: l2, Lines: 1, Wrap: ui.WrapNone, Truncate: ui.TruncateEnd},
		}},
	}}
}

func (v *View) choose(c *app.Ctx, id string) {
	if id == v.sel {
		return
	}
	v.sel, v.draftAgent, v.draftProject = id, "", nil
	if i := slices.IndexFunc(v.listed(c), func(s domain.ChatSession) bool { return s.ID == id }); i >= 0 {
		v.selIdx = i
	}
}

func (v *View) move(c *app.Ctx, delta int) {
	l := v.listed(c)
	if len(l) == 0 {
		return
	}
	i := slices.IndexFunc(l, func(s domain.ChatSession) bool { return s.ID == v.sel })
	if i < 0 {
		i = min(v.selIdx, len(l)-1)
		delta = 0
	}
	v.choose(c, l[kit.Move(i, len(l), delta)].ID)
}

// threadPane is the conversation header, the messages, the queue, the run hint and the composer.
func (v *View) threadPane(c *app.Ctx, sz app.Size) []tern.Element {
	agentID := v.currentAgent(c)
	agent := v.agentName(c, agentID)
	s, have := v.session(c, v.sel)
	title := "New chat"
	if have && s.Title != "" {
		title = s.Title
	}
	meta := []ui.Span{kit.Sp(agent, "")}
	if p := v.currentProject(c); p != nil && *p != "" {
		if pr := c.Store.QueryContext().Projects[*p]; pr != nil {
			meta = append(meta, kit.Sp("  ·  "+pr.Title, ""))
		}
	}
	if have && s.Pinned {
		meta = append(meta, kit.Sp("  ·  pinned", ""))
	}
	if have && s.Status == "archived" {
		meta = append(meta, kit.Sp("  ·  archived", "warning"))
	}
	var hd []tern.Element
	if !v.wide {
		hd = append(hd, ui.Button{Common: ui.Common{Key: "back", Title: "Back to the chats (esc)", Aria: "Back to the chats", OnClick: func(*tern.Action) {
			v.mu.Lock()
			v.thread, v.composing = false, false
			v.mu.Unlock()
			c.Redraw()
		}}, Icon: ui.IconBack, Keys: []string{"esc"}, Variant: ui.ButtonQuiet, Size: ui.SizeSM})
	}
	hd = append(hd,
		kit.Avatar(agent, kit.KindAgent, ui.SizeMD),
		ui.Text{Common: ui.Common{Key: "t", Role: kit.RoleHeading, Title: title}, Text: title, Lines: 1, Wrap: ui.WrapNone, Truncate: ui.TruncateEnd},
		ui.Text{Common: ui.Common{Key: "m", Role: kit.RoleCaption, Grow: 1, Basis: ui.BasisFrac(0)}, Spans: meta, Lines: 1, Wrap: ui.WrapNone, Truncate: ui.TruncateEnd})
	out := []tern.Element{ui.Row{Common: ui.Common{Key: "thead", Role: roleThreadHd}, Align: ui.AlignCenter, Children: hd}}

	var body []tern.Element
	pending := v.pending(c)
	if !have {
		body = append(body, ui.Col{Common: ui.Common{Key: "new", Role: roleNew}, Children: []tern.Element{
			kit.Avatar(agent, kit.KindAgent, ui.SizeLG),
			ui.Text{Common: ui.Common{Key: "t", Role: kit.RoleTitle}, Text: "Chat with " + agent, Lines: 1},
			ui.Text{Common: ui.Common{Key: "d", Role: kit.RoleCaption}, Wrap: ui.WrapWord, Text: "Ask for a summary, plan your day, or hand off a quick task. The chat is created when you send the first message."},
		}})
	} else {
		msgs, mst := c.Store.ChatMessages(s.ID)
		switch {
		case !mst.Loaded && mst.Err != nil:
			body = append(body, kit.Failed("messages", mst.Err))
		case !mst.Loaded:
			body = append(body, kit.Loading("messages"))
		default:
			body = append(body, v.messages(c, s, msgs, pending, agent)...)
		}
	}
	// A fixed-height reading column so the composer stays at the bottom of the pane, like the web's docked
	// composer (Size.Rows is an estimate in text lines; the shell, head and composer take about 22, less
	// in a wide pane, where the shell has no tab strip). The floor stays small so a ~500 px strip under the
	// agent still shows the whole composer (its chips and send button) instead of pushing it off the pane.
	rows := float64(max(5, sz.Rows-22))
	if v.wide {
		// a line here is a little taller than a pane row, which adds up on a monitor (86 rows at 2560x1440
		// pushed the composer's chips off the pane): scale, then take the fixed head/composer share
		rows = max(5, 0.9*float64(sz.Rows)-13)
	}
	out = append(out, ui.Scroll{Common: ui.Common{Key: "msgs", Min: &ui.Bounds{H: ui.Lines(rows)}, Max: &ui.Bounds{H: ui.Lines(rows)}}, Stick: ui.StickEnd, Gap: ui.GapNone, Children: body})
	if q := pending.QueuedTasks; len(q) > 0 {
		var qs []tern.Element
		for i, t := range q {
			qs = append(qs, ui.Text{Common: ui.Common{Key: fmt.Sprintf("q%d", i)}, Truncate: ui.TruncateEnd,
				Spans: []ui.Span{kit.Muted("Queued  "), kit.Sp(kit.Trunc(displayText(t.Content), 200), "")}})
		}
		head := "1 queued message"
		if len(q) > 1 {
			head = fmt.Sprintf("%d queued messages", len(q))
		}
		out = append(out, ui.Section{Common: ui.Common{Key: "queue"}, Head: ui.T(head), Children: qs})
	}
	out = append(out, v.composer(c, s, have, pending, agent)...)
	return out
}

func (v *View) messages(c *app.Ctx, s domain.ChatSession, msgs []domain.ChatMessage, pending domain.PendingChatTask, agent string) []tern.Element {
	const window = 40
	var out []tern.Element
	if len(msgs) > window {
		out = append(out, ui.Text{Common: ui.Common{Key: "older"}, Spans: []ui.Span{kit.Muted(fmt.Sprintf("%d earlier messages", len(msgs)-window))}})
		msgs = msgs[len(msgs)-window:]
	}
	if len(msgs) == 0 && !inFlight(pending) {
		return append(out, kit.Empty("Chat with "+agent, "No messages yet."))
	}
	replied := map[string]bool{}
	lastAssistant := -1
	for i, m := range msgs {
		if m.Role == "assistant" && m.TaskID != nil {
			replied[*m.TaskID] = true
		}
		if m.Role == "assistant" {
			lastAssistant = i
		}
	}
	for i, m := range msgs {
		out = append(out, v.message(c, m, agent, i == lastAssistant && !inFlight(pending)))
	}
	if inFlight(pending) && !replied[pending.TaskID] {
		out = append(out, v.liveTurn(c, pending, agent))
	}
	return out
}

func clock(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Local().Format("15:04")
}

func (v *View) message(c *app.Ctx, m domain.ChatMessage, agent string, last bool) tern.Element {
	key := "m-" + m.ID
	if m.MessageKind == "wakeup" {
		label := "Wakeup"
		if strings.TrimSpace(m.Content) != "" {
			label = "Wakeup · " + kit.Trunc(displayText(m.Content), 80)
		}
		return ui.Rule{Common: ui.Common{Key: key}, Variant: ui.RuleNote, Icon: ui.IconClock, Label: ui.T(label), Time: clock(m.CreatedAt.Time)}
	}
	if m.Role == "user" {
		status := ""
		if strings.HasPrefix(m.ID, "pending:") {
			status = "Sending…"
		}
		return ui.Message{CommonWithoutActions: ui.CommonWithoutActions{Key: key, Role: roleMsg}, Side: ui.MessageEnd, Author: "You", Time: clock(m.CreatedAt.Time),
			Status: status, Pending: status != "", Children: []tern.Element{ui.Md{Text: displayText(m.Content)}}}
	}
	taskID := ""
	if m.TaskID != nil {
		taskID = *m.TaskID
	}
	var steps []step
	if taskID != "" {
		tm, _ := c.Store.TaskMessages(taskID)
		steps, _ = buildSteps(tm, false)
	}
	// The web's footer: "Replied in 23s · 13:07".
	foot := clock(m.CreatedAt.Time)
	if m.ElapsedMS != nil && *m.ElapsedMS > 0 {
		foot = "Replied in " + kit.Span(time.Duration(*m.ElapsedMS)*time.Millisecond) + " · " + foot
	}
	var kids []tern.Element
	if m.FailureReason != nil {
		fk := []tern.Element{ui.Text{Wrap: ui.WrapWord, Text: failureReason(*m.FailureReason)}}
		if strings.TrimSpace(m.Content) != "" {
			fk = append(fk, ui.Text{Common: ui.Common{Key: "raw"}, Wrap: ui.WrapWord, Spans: []ui.Span{kit.Mono(kit.Trunc(m.Content, 400))}})
		}
		if len(steps) > 0 {
			fk = append(fk, v.trace(taskID, steps, false, 0))
		}
		card := ui.Card{Common: ui.Common{Key: "fail", Tone: ui.ToneError}, Icon: ui.IconXCircle, Head: ui.T(agent + " couldn't finish"),
			Meta: ui.T(*m.FailureReason), Children: fk}
		return ui.Message{CommonWithoutActions: ui.CommonWithoutActions{Key: key, Role: roleMsg}, Author: agent, Avatar: kit.Avatar(agent, kit.KindAgent, ui.SizeSM),
			Status: foot, Children: []tern.Element{card}}
	}
	if len(steps) > 0 {
		kids = append(kids, v.trace(taskID, steps, false, 0))
	}
	if m.MessageKind == "no_response" {
		kids = append(kids, ui.Text{Common: ui.Common{Key: "nr"}, Spans: []ui.Span{kit.Muted("The agent finished this turn without a text reply.")}})
	} else if strings.TrimSpace(m.Content) != "" {
		kids = append(kids, ui.Md{Common: ui.Common{Key: "md"}, Text: displayText(m.Content)})
	}
	if last && len(m.QuickActions) > 0 {
		var bs []tern.Element
		for i, qa := range m.QuickActions {
			prompt := qa.Prompt
			variant := ui.ButtonQuiet
			if qa.Primary {
				variant = ui.ButtonDefault
			}
			bs = append(bs, ui.Button{Common: ui.Common{Key: fmt.Sprintf("qa%d", i), Title: prompt, OnClick: func(*tern.Action) {
				v.mu.Lock()
				v.input.Set(prompt)
				v.composing = true
				v.mu.Unlock()
				c.Redraw()
			}}, Text: qa.Label, Variant: variant, Size: ui.SizeSM})
		}
		kids = append(kids, ui.Row{Common: ui.Common{Key: "qas"}, Gap: ui.GapXS, Wrap: true, Children: bs})
	}
	msg := ui.Message{CommonWithoutActions: ui.CommonWithoutActions{Key: key, Role: roleMsg}, Author: agent, Avatar: kit.Avatar(agent, kit.KindAgent, ui.SizeSM),
		Status: foot, Actions: []ui.IconAction{{Act: "copy", Title: "Copy reply"}}, Children: kids}
	if last {
		msg.Reveal = ui.RevealAlways
	}
	return msg
}

// liveTurn is the reply being written: the transcript so far as a running trace, the text streaming in,
// what the agent is doing and for how long.
func (v *View) liveTurn(c *app.Ctx, p domain.PendingChatTask, agent string) tern.Element {
	tm, _ := c.Store.TaskMessages(p.TaskID)
	steps, answer := buildSteps(tm, p.Status == domain.TaskRunning)
	for i := range steps { // only the newest open tool call is still running
		if steps[i].Status == ui.Running && i != len(steps)-1 {
			steps[i].Status = ui.Done
		}
	}
	age := float64(c.Store.Now().Sub(p.CreatedAt.Time).Milliseconds())
	if p.CreatedAt.IsZero() || age < 0 {
		age = 0
	}
	words := activity(steps, p.Status)
	if p.Status == domain.TaskWaitingLocal && p.WaitReason != "" {
		words = "Waiting for " + p.WaitReason
	}
	var kids []tern.Element
	if len(steps) > 0 {
		kids = append(kids, v.trace(p.TaskID, steps, true, age))
	}
	if strings.TrimSpace(answer) != "" {
		kids = append(kids, ui.Md{Common: ui.Common{Key: "stream"}, Text: displayText(answer), Stream: true})
	}
	kids = append(kids, ui.Row{Common: ui.Common{Key: "pill"}, Gap: ui.GapSM, Align: ui.AlignCenter, Children: []tern.Element{
		ui.Spinner{Common: ui.Common{Key: "spin", Tone: ui.ToneAccent}, Label: ui.T(words)},
		ui.Elapsed{Common: ui.Common{Key: "el"}, Age: age},
	}})
	return ui.Message{CommonWithoutActions: ui.CommonWithoutActions{Key: "live-" + p.TaskID, Role: roleMsg}, Author: agent, Avatar: kit.Avatar(agent, kit.KindAgent, ui.SizeSM), Children: kids}
}

// trace renders steps: a running rail while live, a one-line summary that unfolds once settled.
func (v *View) trace(taskID string, steps []step, live bool, age float64) tern.Element {
	key := "tr-" + taskID
	lines := make([]ui.TraceLine, 0, len(steps))
	var content []tern.Element
	for _, s := range steps {
		ln := ui.TraceLine{ID: s.ID, Status: s.Status, Open: v.openLines[key+"/"+s.ID]}
		switch s.Kind {
		case "thinking":
			ln.Icon, ln.Title, ln.Detail = ui.IconBrain, ui.T("Thinking"), ui.T(s.Detail)
		case "tool":
			ln.Icon, ln.Title, ln.Target = toolIcon(s.Tool), ui.T(s.Tool), ui.T(s.Target)
			if s.Detail != "" {
				ln.Detail = ui.T(s.Detail)
			}
		case "result":
			ln.Icon, ln.Title, ln.Detail = ui.IconCornerDownRight, ui.T("Result"), ui.T(s.Detail)
		case "text":
			ln.Icon, ln.Title, ln.Detail = ui.IconMessage, ui.T("Note"), ui.T(s.Detail)
		case "error":
			ln.Icon, ln.Title, ln.Detail = ui.IconXCircle, ui.T("Error"), ui.T(s.Detail)
		}
		lines = append(lines, ln)
		if ln.Open && s.Full != "" {
			content = append(content, ui.Code{Common: ui.Common{Key: s.ID}, Text: kit.Trunc(s.Full, 4000)})
		}
	}
	tools := 0
	for _, s := range steps {
		if s.Kind == "tool" {
			tools++
		}
	}
	summary := "Worked"
	switch {
	case tools == 1:
		summary = "Worked · 1 tool call"
	case tools > 1:
		summary = fmt.Sprintf("Worked · %d tool calls", tools)
	}
	tr := ui.Trace{CommonWithoutTitle: ui.CommonWithoutTitle{Key: key}, Lines: lines, Children: content, Title: ui.T("Working"), Summary: ui.T(summary)}
	for _, s := range steps {
		if s.Status == ui.Errored {
			tr.Status = ui.Errored
		}
	}
	if live {
		tr.Variant, tr.Status, tr.Age = ui.TraceRail, ui.Running, new(age)
		tr.Open = new(true)
	} else {
		tr.Variant = ui.TraceSummary
		if tr.Status == "" {
			tr.Status = ui.Done
		}
		tr.Open = new(v.unfold || v.openTraces[key])
	}
	tr.OnToggle = func(e *tern.Toggle) {
		v.mu.Lock()
		if e.Item == "" {
			v.openTraces[key] = e.Open
		} else {
			v.openLines[key+"/"+e.Item] = e.Open
		}
		v.mu.Unlock()
	}
	return tr
}

func toolIcon(tool string) ui.IconName {
	t := strings.ToLower(tool)
	switch {
	case strings.Contains(t, "bash") || strings.Contains(t, "shell") || strings.Contains(t, "exec"):
		return ui.IconTerminal
	case strings.Contains(t, "read") || strings.Contains(t, "view"):
		return ui.IconDoc
	case strings.Contains(t, "edit") || strings.Contains(t, "write") || strings.Contains(t, "patch"):
		return ui.IconPen
	case strings.Contains(t, "grep") || strings.Contains(t, "glob") || strings.Contains(t, "search") || strings.Contains(t, "find"):
		return ui.IconSearch
	case strings.Contains(t, "web") || strings.Contains(t, "fetch"):
		return ui.IconGlobe
	}
	return ui.IconWrench
}

// composer is the run hint, then the web's composer card: the editor, and a bar of the agent and project
// chips (each opens its picker), the turn in flight, and the round send button.
func (v *View) composer(c *app.Ctx, s domain.ChatSession, have bool, p domain.PendingChatTask, agent string) []tern.Element {
	var out []tern.Element
	text := v.input.String()
	mode := sendMode(p, text)
	archived := have && s.Status == "archived"
	hint := func(spans ...ui.Span) tern.Element {
		return ui.Text{Common: ui.Common{Key: "hint", Role: roleHint}, Wrap: ui.WrapWord, Spans: spans}
	}
	switch {
	case archived:
	case mode == ModeSteer && !v.input.Empty():
		out = append(out, hint(kit.Sp("Add to current run", "accent"), kit.Sp(" · "+agent+" reads it after the current step and keeps working on the original task.", "")))
	case mode == ModeQueue && !v.input.Empty():
		out = append(out, hint(kit.Sp("Start after this run", "strong"), kit.Sp(" · doesn't interrupt the current run; it's handled in a new run afterwards.", "")))
	case mode == ModeBlocked:
		out = append(out, hint(kit.Sp("Wait for the reply: this server cannot queue a message during a run.", "")))
	}
	placeholder := "Message " + agent + "…"
	if v.composing {
		placeholder = "Message " + agent + "…   @ mention · / skill · shift+enter new line"
	}
	if archived {
		placeholder = "This chat is archived"
	}
	cur := len(utf16.Encode(v.input.Text[:v.input.Cur]))
	ed := ui.Editor{Common: ui.Common{Key: "composer", OnSend: func(e *tern.Send) {
		v.mu.Lock()
		v.input.Set(e.Text)
		v.send(c)
		v.mu.Unlock()
		c.Redraw()
	}, OnFocus: func(*tern.Focus) {
		v.mu.Lock()
		v.composing = !archived
		v.mu.Unlock()
		c.Redraw()
	}}, Field: ui.Field{Text: text, Placeholder: ui.T(placeholder), Sendable: !archived && mode != ModeBlocked, Readonly: archived}, MaxLines: 8}
	if v.composing {
		ed.Field.Cursor = &cur
	}

	proj := "No project"
	if pid := v.currentProject(c); pid != nil && *pid != "" {
		if pr := c.Store.QueryContext().Projects[*pid]; pr != nil {
			proj = pr.Title
		}
	}
	chip := func(key, label string, icon ui.IconName, keys, tip string, fn func()) tern.Element {
		return ui.Button{Common: ui.Common{Key: key, Role: roleChip, Title: tip, OnClick: func(*tern.Action) {
			v.mu.Lock()
			fn()
			v.mu.Unlock()
			c.Redraw()
		}}, Text: label, Icon: icon, Keys: []string{keys}, Variant: ui.ButtonQuiet, Size: ui.SizeSM}
	}
	bar := []tern.Element{
		chip("agent", agent, ui.IconUser, "ctrl+a", "Talk to another agent (ctrl+a)", func() { v.openAgentPick(c) }),
		chip("project", proj, ui.IconFolder, "ctrl+p", "The project this chat works in (ctrl+p)", func() { v.openProjectPick(c) }),
	}
	if inFlight(p) {
		age := float64(c.Store.Now().Sub(p.CreatedAt.Time).Milliseconds())
		bar = append(bar, ui.Row{Common: ui.Common{Key: "busy", Title: agent + " is replying"}, Gap: ui.GapXS, Align: ui.AlignCenter, Children: []tern.Element{
			ui.Spinner{Common: ui.Common{Key: "bs", Tone: ui.ToneAccent}}, ui.Elapsed{Common: ui.Common{Key: "be"}, Age: max(age, 0)}}})
	}
	sendFn := func(*tern.Action) {
		v.mu.Lock()
		v.send(c)
		v.mu.Unlock()
		c.Redraw()
	}
	send := ui.Button{Common: ui.Common{Key: "send", Role: roleSend, Title: "Send (enter)", Aria: "Send", OnClick: sendFn}, Icon: ui.IconArrowUp, Variant: ui.ButtonPrimary, Size: ui.SizeSM, Busy: v.sending}
	if mode == ModeSteer || mode == ModeQueue {
		// A run is in flight: the button says what sending does now.
		label := map[string]string{ModeSteer: "Add to run", ModeQueue: "Queue"}[mode]
		send = ui.Button{Common: ui.Common{Key: "send", Title: label + " (enter)", OnClick: sendFn}, Text: label, Icon: ui.IconArrowUp, Keys: []string{"enter"}, Variant: ui.ButtonPrimary, Size: ui.SizeSM, Busy: v.sending}
	}
	if v.input.Empty() || archived || mode == ModeBlocked {
		send.Disabled = ui.Off
	}
	out = append(out, ui.Col{Common: ui.Common{Key: "composer-card", Role: roleComposer}, Gap: ui.GapNone, Children: []tern.Element{
		ed,
		ui.Row{Common: ui.Common{Key: "bar"}, Gap: ui.GapSM, Align: ui.AlignCenter, Children: []tern.Element{
			ui.Row{Common: ui.Common{Key: "chips", Grow: 1, Basis: ui.BasisFrac(0)}, Gap: ui.GapXS, Wrap: true, Align: ui.AlignCenter, Children: bar}, send}},
	}})
	return out
}

// ---- actions ----

// send posts the draft: creates the session first for a new chat, steers or queues per the pending
// task. Called with the lock held; the network work runs in a goroutine.
func (v *View) send(c *app.Ctx) {
	text := strings.TrimSpace(v.input.String())
	if text == "" || v.sending {
		return
	}
	s, have := v.session(c, v.sel)
	if have && s.Status == "archived" {
		c.Toast("This chat is archived", "warning")
		return
	}
	p := v.pending(c)
	mode := sendMode(p, text)
	if mode == ModeBlocked {
		c.Toast("Wait for the current reply", "warning")
		return
	}
	agentID := v.currentAgent(c)
	if !have && agentID == "" {
		c.Toast("No agent to chat with", "warning")
		return
	}
	project := v.currentProject(c)
	sid := v.sel
	if !have {
		sid = ""
	}
	v.input.Clear()
	v.sending = true
	go func() {
		ctx := context.Background()
		fail := func(err error) {
			v.mu.Lock()
			v.sending = false
			if v.input.Empty() {
				v.input.Set(text)
			}
			v.mu.Unlock()
			c.Errorf("Couldn't send: %v", err)
		}
		if sid == "" {
			// Untitled on purpose: the server derives the title from the first message.
			ses, err := c.Store.Client().CreateChatSession(ctx, agentID, "", project)
			if err != nil {
				fail(err)
				return
			}
			sid = ses.ID
			v.mu.Lock()
			v.sel, v.draftAgent, v.draftProject = sid, "", nil
			v.mu.Unlock()
			c.Store.Invalidate(api.KindChat, "")
		}
		res, err := c.Store.SendChat(ctx, sid, text, mode == ModeSteer)
		if err != nil {
			fail(err)
			return
		}
		v.mu.Lock()
		v.sending = false
		v.mu.Unlock()
		switch {
		case res.Steered:
			c.Toast("Added to the current run", "success")
		case res.Queued:
			c.Toast("Queued: starts after this run", "")
		}
		c.Store.Invalidate(api.KindChat, sid)
		c.Redraw()
	}()
}

func (v *View) openAgentPick(c *app.Ctx) {
	agents, _ := c.Store.Agents()
	mine, others := agentChoices(agents, v.me(c))
	var items []kit.PickItem
	for _, a := range mine {
		items = append(items, kit.PickItem{ID: a.ID, Label: a.Name, Detail: "My agents", Tone: ui.ToneAccent})
	}
	q := c.Store.QueryContext()
	for _, a := range others {
		det := "Others"
		if a.OwnerID != nil {
			if n := q.ActorName(domain.ActorMember, *a.OwnerID); n != "" {
				det = "Others · " + n
			}
		}
		items = append(items, kit.PickItem{ID: a.ID, Label: a.Name, Detail: det})
	}
	v.pick, v.pickFor = kit.OpenPick("New chat with…", "agent", items, false, v.currentAgent(c)), "agent"
}

func (v *View) openProjectPick(c *app.Ctx) {
	ps, _ := c.Store.Projects()
	items := []kit.PickItem{{ID: "", Label: "No project", Detail: "general chat"}}
	for _, p := range ps {
		items = append(items, kit.PickItem{ID: p.ID, Label: p.Title})
	}
	cur := ""
	if p := v.currentProject(c); p != nil {
		cur = *p
	}
	v.pick, v.pickFor = kit.OpenPick("Project context", "project", items, false, cur), "project"
}

func (v *View) openMention(c *app.Ctx) {
	q := c.Store.QueryContext()
	var items []kit.PickItem
	for _, m := range q.Members {
		items = append(items, kit.PickItem{ID: "member/" + m.UserID, Label: m.Name, Detail: "member"})
	}
	for _, a := range q.Agents {
		if a.ArchivedAt.IsZero() {
			items = append(items, kit.PickItem{ID: "agent/" + a.ID, Label: a.Name, Detail: "agent"})
		}
	}
	slices.SortFunc(items, func(a, b kit.PickItem) int {
		return strings.Compare(strings.ToLower(a.Label), strings.ToLower(b.Label))
	})
	v.pick, v.pickFor = kit.OpenPick("Mention", "person or agent", items, false), "mention"
}

// openSkill lists the current agent's skills (GET /api/agents/{id}/skills), fetched once per agent.
func (v *View) openSkill(c *app.Ctx) {
	agentID := v.currentAgent(c)
	if agentID == "" {
		return
	}
	if _, ok := v.skills[agentID]; !ok {
		go func() {
			var resp []struct {
				ID          string `json:"id"`
				Name        string `json:"name"`
				Description string `json:"description"`
			}
			err := c.Store.Client().Do(context.Background(), "GET", "/api/agents/"+agentID+"/skills", nil, nil, &resp)
			v.mu.Lock()
			l := []skill{}
			for _, s := range resp {
				l = append(l, skill{s.ID, s.Name, s.Description})
			}
			v.skills[agentID] = l
			if v.pickFor == "skill" && v.pick.Open() {
				v.fillSkills(agentID)
			}
			v.mu.Unlock()
			if err != nil {
				c.Errorf("Couldn't load skills: %v", err)
			}
			c.Redraw()
		}()
	}
	v.pick, v.pickFor = kit.OpenPick("Skill", "skill", nil, false), "skill"
	v.fillSkills(agentID)
}

func (v *View) fillSkills(agentID string) {
	var items []kit.PickItem
	for _, s := range v.skills[agentID] {
		items = append(items, kit.PickItem{ID: s.ID + "\x00" + s.Name, Label: "/" + s.Name, Detail: kit.Trunc(s.Description, 60)})
	}
	v.pick.Items = items
}

func (v *View) picked(c *app.Ctx, id string) {
	switch v.pickFor {
	case "agent":
		// Switching agent starts a fresh chat with it, as the web's agent dropdown does.
		v.sel, v.draftAgent, v.draftProject = "", id, nil
		v.thread, v.composing = true, true
	case "project":
		var pid *string
		if id != "" {
			pid = &id
		}
		if s, ok := v.session(c, v.sel); ok && v.sel != "" {
			sid := s.ID
			go func() {
				arg := api.Clear[string]()
				if pid != nil {
					arg = api.Set(*pid)
				}
				if _, err := c.Store.Client().UpdateChatSession(context.Background(), sid, nil, arg); err != nil {
					c.Errorf("Couldn't set the project: %v", err)
					return
				}
				c.Store.Invalidate(api.KindChat, "")
				c.Toast("Project context updated", "success")
			}()
			return
		}
		v.draftProject = pid
	case "mention":
		typ, uid, _ := strings.Cut(id, "/")
		label := c.Store.QueryContext().ActorName(typ, uid)
		v.replaceTrigger('@', mentionLink(label, typ, uid)+" ")
	case "skill":
		sid, name, _ := strings.Cut(id, "\x00")
		v.replaceTrigger('/', skillLink(name, sid)+" ")
	}
}

// replaceTrigger swaps the @ or / just typed before the caret for the link.
func (v *View) replaceTrigger(trigger rune, link string) {
	t := v.input.Text
	cur := v.input.Cur
	if cur > 0 && t[cur-1] == trigger {
		v.input.Text = append(append(append([]rune{}, t[:cur-1]...), []rune(link)...), t[cur:]...)
		v.input.Cur = cur - 1 + len([]rune(link))
		return
	}
	v.input.Text = append(append(append([]rune{}, t[:cur]...), []rune(link)...), t[cur:]...)
	v.input.Cur = cur + len([]rune(link))
}

func (v *View) togglePin(c *app.Ctx) {
	s, ok := v.session(c, v.sel)
	if !ok {
		return
	}
	go func() {
		if err := c.Store.Client().SetChatPinned(context.Background(), s.ID, !s.Pinned); err != nil {
			c.Errorf("Couldn't pin: %v", err)
			return
		}
		c.Store.Invalidate(api.KindChat, "")
	}()
}

func (v *View) toggleArchive(c *app.Ctx) {
	s, ok := v.session(c, v.sel)
	if !ok {
		return
	}
	archive := s.Status != "archived"
	go func() {
		if err := c.Store.Client().SetChatArchived(context.Background(), s.ID, archive); err != nil {
			c.Errorf("Couldn't update the chat: %v", err)
			return
		}
		c.Store.Invalidate(api.KindChat, "")
		if archive {
			c.Toast("Chat archived · v shows archived", "success")
		} else {
			c.Toast("Chat restored", "success")
		}
	}()
}

func (v *View) askDelete(c *app.Ctx) {
	s, ok := v.session(c, v.sel)
	if !ok {
		return
	}
	if s.Status != "archived" {
		c.Toast("Archive the chat first (x); only archived chats can be deleted", "warning")
		return
	}
	title := s.Title
	if title == "" {
		title = "this chat"
	}
	v.confirm = &confirm{head: "Delete chat", verb: "Delete", text: "This permanently deletes “" + title + "” and its messages.", run: func() {
		id := s.ID
		go func() {
			if err := c.Store.DeleteChat(context.Background(), id); err != nil {
				c.Errorf("Couldn't delete: %v", err)
				return
			}
			c.Toast("Chat deleted", "success")
		}()
	}}
}

// ---- overlay, hints, keys ----

// Overlay implements app.View.
func (v *View) Overlay(c *app.Ctx, sz app.Size) tern.Element {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.pick.Open() {
		if v.pickFor == "skill" && len(v.pick.Items) == 0 {
			if _, loaded := v.skills[v.currentAgent(c)]; !loaded {
				p := v.pick.Overlay().(ui.Picker)
				p.Empty = ui.T("Loading skills…")
				return p
			}
			p := v.pick.Overlay().(ui.Picker)
			p.Empty = ui.T("This agent has no skills.")
			return p
		}
		return v.pick.Overlay()
	}
	if v.rename != nil {
		cur := len(utf16.Encode(v.rename.Text[:v.rename.Cur]))
		click := func(save bool) func(*tern.Action) {
			return func(*tern.Action) {
				v.mu.Lock()
				if v.rename != nil && save {
					v.saveRename(c)
				}
				v.rename = nil
				v.mu.Unlock()
				c.Redraw()
			}
		}
		return ui.Overlay{Common: ui.Common{Key: "rename"}, Modal: true, Size: ui.SizeSM, Head: ui.T("Rename chat"),
			Children: []tern.Element{ui.Input{Common: ui.Common{Key: "title", Role: "mc.chat.rename"}, Field: ui.Field{Text: v.rename.String(), Cursor: &cur, Placeholder: ui.T("Chat title")}}},
			Foot: ui.Row{Gap: ui.GapSM, Justify: ui.JustifyEnd, Children: []tern.Element{
				ui.Button{Common: ui.Common{Key: "no", OnClick: click(false)}, Text: "Cancel", Keys: []string{"esc"}, Variant: ui.ButtonQuiet},
				ui.Button{Common: ui.Common{Key: "yes", OnClick: click(true)}, Text: "Save", Keys: []string{"enter"}, Variant: ui.ButtonPrimary},
			}}}
	}
	if v.confirm != nil {
		cf := v.confirm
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
				ui.Button{Common: ui.Common{Key: "yes", OnClick: click(true)}, Text: cf.verb, Keys: []string{"enter"}, Variant: ui.ButtonDanger},
			}}}
	}
	return nil
}

// saveRename closes the rename dialog and renames the selected chat (an empty title keeps the old one).
// Called with the lock held.
func (v *View) saveRename(c *app.Ctx) {
	title := strings.TrimSpace(v.rename.String())
	sid := v.sel
	v.rename = nil
	if title != "" {
		go func() {
			if err := c.Store.RenameChat(context.Background(), sid, title); err != nil {
				c.Errorf("Couldn't rename: %v", err)
			}
		}()
	}
}

func hints(kv ...string) []app.Hint {
	out := make([]app.Hint, 0, len(kv)/2)
	for i := 0; i+1 < len(kv); i += 2 {
		out = append(out, app.Hint{Keys: kv[i], What: kv[i+1]})
	}
	return out
}

// Hints implements app.View.
func (v *View) Hints(c *app.Ctx) []app.Hint {
	v.mu.Lock()
	defer v.mu.Unlock()
	switch {
	case v.pick.Open():
		return hints("↑↓", "move", "enter", "choose", "esc", "cancel")
	case v.rename != nil:
		return hints("enter", "save", "esc", "cancel")
	case v.confirm != nil:
		return hints("enter", v.confirm.verb, "esc", "cancel")
	case v.composing:
		mode := sendMode(v.pending(c), v.input.String())
		verb := map[string]string{ModeSend: "send", ModeSteer: "add to run", ModeQueue: "queue", ModeBlocked: "wait"}[mode]
		return hints("enter", verb, "shift+enter", "new line", "@", "mention", "/", "skill", "ctrl+a", "agent", "ctrl+p", "project", "esc", "done")
	}
	if _, st := c.Store.ChatSessions(); needpat.Is(st.Err) {
		return nil
	}
	h := hints("j/k", "chats")
	write := "i"
	switch {
	case v.wide: // the thread is already beside the list: enter writes, and esc has nothing to go back to
		write = "enter/i"
	case v.thread:
		h = hints("esc", "chats")
	default:
		h = append(h, hints("enter", "open")...)
	}
	s, ok := v.session(c, v.sel)
	archived := ok && s.Status == "archived"
	h = append(h, hints(write, "write", "n", "new chat", "r", "rename", "shift+p", "project", "p", "pin", "x", map[bool]string{true: "restore", false: "archive"}[archived])...)
	if archived {
		h = append(h, hints("shift+d", "delete")...)
	}
	return append(h, hints("o", "steps", "v", "archived")...)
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
			if len(ids) == 1 {
				v.picked(c, ids[0])
			}
		case kit.PickCancelled:
			v.pick = nil
		}
		return true
	}
	if v.rename != nil {
		switch v.rename.Key(k) {
		case kit.Submitted:
			v.saveRename(c)
		case kit.Cancelled:
			v.rename = nil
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
	if _, st := c.Store.ChatSessions(); needpat.Is(st.Err) {
		return false
	}
	if v.composing {
		switch {
		case k.Ctrl && k.Name == "a":
			v.openAgentPick(c)
			return true
		case k.Ctrl && k.Name == "p":
			v.openProjectPick(c)
			return true
		}
		switch v.input.Key(k) {
		case kit.Submitted:
			v.send(c)
		case kit.Cancelled:
			v.composing = false
		case kit.Edited:
			t, cur := v.input.Text, v.input.Cur
			if cur > 0 && (k.Text == "@" || k.Text == "/") {
				atWordStart := cur == 1 || t[cur-2] == ' ' || t[cur-2] == '\n'
				switch {
				case k.Text == "@" && atWordStart:
					v.openMention(c)
				case k.Text == "/" && atWordStart:
					v.openSkill(c)
				}
			}
		}
		return true
	}
	switch {
	case k.Name == "j" || k.Name == "down":
		v.move(c, 1)
	case k.Name == "k" || k.Name == "up":
		v.move(c, -1)
	case k.Name == "enter" || k.Name == "l" || k.Name == "right":
		if v.thread || v.sel == "" || v.wide {
			v.composing = true
		}
		v.thread = true
	case k.Name == "escape" || k.Name == "h" || k.Name == "left":
		if !v.thread {
			return false
		}
		v.thread = false
	case k.Name == "i" || k.Name == "c":
		v.thread, v.composing = true, true
	case k.Name == "n" || (k.Ctrl && k.Name == "a"):
		v.openAgentPick(c)
	case k.Name == "p" && k.Shift, k.Ctrl && k.Name == "p":
		v.openProjectPick(c)
	case k.Name == "p":
		v.togglePin(c)
	case k.Name == "r":
		if s, ok := v.session(c, v.sel); ok {
			v.rename = kit.NewLine(s.Title, false)
		}
	case k.Name == "x":
		v.toggleArchive(c)
	case k.Name == "d" && k.Shift:
		v.askDelete(c)
	case k.Name == "o":
		v.unfold = !v.unfold
		clear(v.openTraces)
	case k.Name == "v":
		v.showArchived = !v.showArchived
	default:
		return false
	}
	return true
}
