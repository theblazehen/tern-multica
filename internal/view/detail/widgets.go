package detail

// Modal widgets the panel stacks in its overlay: a chooser (kit.Pick), a choice dialog (confirms such as
// run-confirm and handoff), a one-line prompt with validation, and a multi-line text editor.

import (
	"strconv"
	"strings"
	"sync"
	"unicode/utf16"

	"github.com/stencil-hq/tern-sdk/go/tern"
	"github.com/stencil-hq/tern-sdk/go/tern/ui"

	"github.com/theblazehen/tern-multica/internal/app"
	"github.com/theblazehen/tern-multica/internal/domain"
	"github.com/theblazehen/tern-multica/internal/kit"
)

// modal is one layer of the panel's overlay stack. key reports whether the modal is finished (popped).
type modal interface {
	key(c *app.Ctx, k tern.Key) (done bool)
	overlay(c *app.Ctx, sz app.Size) tern.Element
	hints() []app.Hint
}

// stack holds the open modals; the top one gets keys and is rendered. Background goroutines may push
// (e.g. a confirm after a handoff check), so it locks.
type stack struct {
	mu sync.Mutex
	m  []modal
}

func (s *stack) push(m modal) { s.mu.Lock(); s.m = append(s.m, m); s.mu.Unlock() }

// top is the open modal on top; modals that finished on their own (a create form closed after an async
// create) are dropped first, so they neither swallow the next key nor leave their legend behind.
func (s *stack) top() modal {
	s.mu.Lock()
	defer s.mu.Unlock()
	for len(s.m) > 0 {
		m := s.m[len(s.m)-1]
		if f, ok := m.(interface{ finished() bool }); !ok || !f.finished() {
			return m
		}
		s.m = s.m[:len(s.m)-1]
	}
	return nil
}
func (s *stack) remove(m modal) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := len(s.m) - 1; i >= 0; i-- {
		if s.m[i] == m {
			s.m = append(s.m[:i], s.m[i+1:]...)
			return
		}
	}
}
func (s *stack) clear() { s.mu.Lock(); s.m = nil; s.mu.Unlock() }

// feed routes a key to the top modal and pops it when done (callbacks may have pushed a successor).
func (s *stack) feed(c *app.Ctx, k tern.Key) bool {
	m := s.top()
	if m == nil {
		return false
	}
	if m.key(c, k) {
		s.remove(m)
	}
	c.Redraw()
	return true
}

type pickModal struct {
	p      *kit.Pick
	choose func(ids []string)
	// refresh runs after every key (e.g. to offer "Create label <query>"); it may edit p.Items.
	refresh func(p *kit.Pick)
	// enter, when set, sees enter first with the highlighted item and reports whether it handled it.
	enter func(it kit.PickItem) bool
	st    *stack
}

// newPick wraps a chooser; a single-choice chooser opens with its cursor on the current value.
func newPick(st *stack, p *kit.Pick, choose func(ids []string)) *pickModal {
	if !p.Multi {
		for i, it := range p.Items {
			if p.Current[it.ID] {
				p.Cursor = i
				break
			}
		}
	}
	return &pickModal{p: p, choose: choose, st: st}
}

func (m *pickModal) current() (kit.PickItem, bool) {
	vis := m.p.Visible()
	if len(vis) == 0 {
		return kit.PickItem{}, false
	}
	return vis[kit.Move(m.p.Cursor, len(vis), 0)], true
}

func (m *pickModal) key(c *app.Ctx, k tern.Key) bool {
	if k.Name == "enter" && m.enter != nil {
		if it, ok := m.current(); ok && m.enter(it) {
			m.p.Close()
			return true
		}
	}
	switch m.p.Key(k) {
	case kit.PickChosen:
		m.choose(m.p.Chosen())
		return true
	case kit.PickCancelled:
		return true
	}
	if m.refresh != nil {
		m.refresh(m.p)
	}
	return false
}

func (m *pickModal) overlay(c *app.Ctx, sz app.Size) tern.Element {
	el := m.p.Overlay()
	pk, ok := el.(ui.Picker)
	if !ok {
		return el
	}
	pk.OnSelect = func(ev *tern.Select) { // pointer: a single click moves the cursor (double-click picks)
		id := kit.ItemKey(ev.ID, ev.Item)
		for i, it := range m.p.Visible() {
			if it.ID == id {
				m.p.Cursor = i
			}
		}
		c.Redraw()
	}
	pk.OnActivate = func(ev *tern.Activate) { // pointer: pick (single) or toggle (multi)
		if !m.p.Open() { // already picked: a double click activates twice, and must not pick (and confirm) twice
			return
		}
		id := kit.ItemKey(ev.ID, ev.Item)
		if m.p.Multi {
			if m.p.Current[id] {
				delete(m.p.Current, id)
			} else {
				m.p.Current[id] = true
			}
		} else {
			if m.enter != nil {
				for _, it := range m.p.Items {
					if it.ID == id && m.enter(it) {
						m.p.Close()
						m.st.remove(m)
						c.Redraw()
						return
					}
				}
			}
			m.p.Current = map[string]bool{id: true}
			m.p.Close()
			m.st.remove(m)
			m.choose([]string{id})
		}
		c.Redraw()
	}
	if sz.Density == app.Compact {
		pk.Size = ui.SizeFull
	}
	decoratePick(&pk, m.p.Noun)
	return pk
}

// decoratePick gives a chooser the web's row leads: status and priority glyphs (the theme draws the dots of
// kit.RolePickStatus / kit.RolePickPriority as the glyphs), avatars for people (agents a bot), folders for
// projects.
func decoratePick(pk *ui.Picker, noun string) {
	switch noun {
	case "status":
		pk.Role = kit.RolePickStatus
	case "priority":
		pk.Role = kit.RolePickPriority
	default:
		pk.Role = "mc.pick." + noun
	}
	for i := range pk.Items {
		it := &pk.Items[i]
		switch noun {
		case "assignee", "person":
			typ, _, ok := strings.Cut(it.ID, ":")
			if !ok {
				it.Icon = "user"
				continue
			}
			it.Dot = ""
			face := &ui.Face{Text: kit.Initials(it.Label.String())}
			if typ == domain.ActorAgent {
				face.Icon = "sparkle"
			}
			if typ == domain.ActorSquad {
				face.Variant = ui.AvatarSquare
			}
			it.Mark = face
		case "project":
			if it.ID == "none" || it.ID == "" {
				it.Icon = "minus"
			} else {
				it.Icon = "folder"
			}
			it.Dot = ""
		}
	}
}

func (m *pickModal) hints() []app.Hint {
	h := []app.Hint{{Keys: "type", What: "filter"}, {Keys: "↑↓", What: "move"}}
	if m.p.Multi {
		h = append(h, app.Hint{Keys: "space", What: "toggle"}, app.Hint{Keys: "enter", What: "apply"})
	} else {
		h = append(h, app.Hint{Keys: "enter", What: "pick"})
	}
	return append(h, app.Hint{Keys: "esc", What: "cancel"})
}

// ---- choice: a small dialog with a few options (confirms) ----

type option struct {
	ID, Label, Detail string
	Tone              ui.Tone
}

type choiceModal struct {
	title, text string
	tone        ui.Tone
	opts        []option
	cur         int
	choose      func(id string)
	st          *stack
	done        bool // chosen by the pointer: later activations (a double click's second) are ignored
}

func newChoice(st *stack, title, text string, tone ui.Tone, opts []option, choose func(id string)) *choiceModal {
	return &choiceModal{title: title, text: text, tone: tone, opts: opts, choose: choose, st: st}
}

func (m *choiceModal) key(c *app.Ctx, k tern.Key) bool {
	switch {
	case k.Name == "escape" || k.Name == "q":
		return true
	case k.Name == "down" || k.Name == "j" || k.Name == "tab":
		m.cur = kit.Move(m.cur, len(m.opts), 1)
	case k.Name == "up" || k.Name == "k":
		m.cur = kit.Move(m.cur, len(m.opts), -1)
	case k.Name == "enter" || k.Name == "space":
		m.choose(m.opts[m.cur].ID)
		return true
	case len(k.Name) == 1 && k.Name >= "1" && k.Name <= "9":
		n, _ := strconv.Atoi(k.Name)
		if n <= len(m.opts) {
			m.choose(m.opts[n-1].ID)
			return true
		}
	}
	return false
}

func (m *choiceModal) overlay(c *app.Ctx, sz app.Size) tern.Element {
	items := make([]tern.Element, len(m.opts))
	for i, o := range m.opts {
		label := []ui.Span{kit.Sp(strconv.Itoa(i+1)+"  ", "key"), kit.Sp(o.Label, kit.ToneStyle(o.Tone))}
		it := ui.Item{Common: ui.Common{Key: o.ID}, Label: ui.Spans(label...), Detail: ui.T(o.Detail)}
		if i == m.cur {
			it.Mark = kit.MarkSel // Tern draws no list highlight without pointer focus
		}
		items[i] = it
	}
	list := ui.List{CommonWithoutMax: ui.CommonWithoutMax{Key: "opts",
		OnActivate: func(ev *tern.Activate) {
			key := kit.ItemKey(ev.ID, ev.Item)
			for _, o := range m.opts {
				if o.ID == key && !m.done {
					m.done = true
					m.st.remove(m)
					m.choose(o.ID)
					c.Redraw()
					return
				}
			}
		}}, Selected: m.opts[m.cur].ID, Children: items}
	body := []tern.Element{}
	if m.text != "" {
		body = append(body, ui.Text{Common: ui.Common{Key: "text"}, Text: m.text, Wrap: ui.WrapWord})
	}
	body = append(body, list)
	size := ui.SizeSM
	if sz.Density == app.Compact {
		size = ui.SizeFull
	}
	return ui.Overlay{Common: ui.Common{Key: "choice", Tone: m.tone}, Modal: true, Anchor: ui.AnchorCenter, Size: size,
		Head: ui.T(m.title), Children: body}
}

func (m *choiceModal) hints() []app.Hint {
	return []app.Hint{{Keys: "j/k", What: "move"}, {Keys: "enter", What: "choose"}, {Keys: "1-9", What: "pick"}, {Keys: "esc", What: "cancel"}}
}

// ---- prompt: one line (or a few lines with multi) of typed input with validation ----

type promptModal struct {
	title, help string
	line        *kit.Line
	err         string
	submit      func(text string) error
	// selected: the prefilled value is selected, as a web input's on open: the first typed text
	// replaces it, any other key (arrows, home/end, backspace, ctrl+u, ...) drops the selection first.
	selected bool
}

func newPrompt(title, help, initial string, multi bool, submit func(string) error) *promptModal {
	return &promptModal{title: title, help: help, line: kit.NewLine(initial, multi), submit: submit, selected: initial != ""}
}

// typesText reports whether k inserts text (what replaces a selection).
func typesText(k tern.Key) bool {
	switch k.Name {
	case "paste":
		return true
	case "space":
		return !k.Ctrl && !k.Meta && !k.Alt
	case "enter", "tab", "escape", "backspace", "delete":
		return false
	}
	return k.Text != "" && !k.Ctrl && !k.Meta && !k.Alt
}

func (m *promptModal) key(c *app.Ctx, k tern.Key) bool {
	if m.selected {
		m.selected = false
		if typesText(k) {
			m.line.Clear()
		}
	}
	switch m.line.Key(k) {
	case kit.Cancelled:
		return true
	case kit.Submitted:
		if err := m.submit(m.line.String()); err != nil {
			m.err = err.Error()
			return false
		}
		return true
	case kit.Edited:
		m.err = ""
	}
	return false
}

func (m *promptModal) overlay(c *app.Ctx, sz app.Size) tern.Element {
	field := m.line.Node("field", m.help)
	if m.selected { // draw the whole value selected (anchor at 0, caret at the end)
		zero := 0
		switch f := field.(type) {
		case ui.Input:
			f.Anchor = &zero
			field = f
		case ui.Editor:
			f.Anchor = &zero
			field = f
		}
	}
	body := []tern.Element{field}
	switch {
	case m.err != "":
		body = append(body, ui.Text{Common: ui.Common{Key: "err", Tone: ui.ToneError}, Spans: []ui.Span{kit.Sp(m.err, "error")}, Wrap: ui.WrapWord})
	case m.selected:
		body = append(body, ui.Text{Common: ui.Common{Key: "help"}, Spans: []ui.Span{kit.Muted("Typing replaces the value; ← → edit it. " + m.help)}, Wrap: ui.WrapWord})
	case m.help != "":
		body = append(body, ui.Text{Common: ui.Common{Key: "help"}, Spans: []ui.Span{kit.Muted(m.help)}, Wrap: ui.WrapWord})
	}
	size := ui.SizeSM
	if sz.Density == app.Compact {
		size = ui.SizeFull
	}
	return ui.Overlay{Common: ui.Common{Key: "prompt"}, Modal: true, Anchor: ui.AnchorCenter, Size: size, Head: ui.T(m.title), Children: body}
}

func (m *promptModal) hints() []app.Hint {
	h := []app.Hint{{Keys: "enter", What: "save"}}
	if m.line.Multi {
		h = append(h, app.Hint{Keys: "shift+enter", What: "new line"})
	}
	return append(h, app.Hint{Keys: "esc", What: "cancel"})
}

// ---- text editor: multi-line, enter = newline, ctrl+s saves ----

type textModal struct {
	title, note string
	line        *kit.Line
	orig        string
	armed       bool // esc pressed once on a dirty buffer
	save        func(text string)
	extra       []app.Hint
	onKey       func(k tern.Key) bool // optional extra keys (e.g. ctrl+o $EDITOR)
}

func newText(title, note, initial string, save func(string)) *textModal {
	return &textModal{title: title, note: note, line: kit.NewLine(initial, true), orig: initial, save: save}
}

func (m *textModal) key(c *app.Ctx, k tern.Key) bool {
	switch {
	case (k.Ctrl && k.Name == "s") || (k.Ctrl && k.Name == "enter") || (k.Meta && k.Name == "s"):
		m.save(m.line.String())
		return true
	case k.Name == "escape":
		if m.line.String() != m.orig && !m.armed {
			m.armed = true
			return false
		}
		return true
	case m.onKey != nil && m.onKey(k):
		return false
	case k.Name == "enter" && !k.Ctrl:
		k.Shift = true // newline; ctrl+s saves
	}
	m.armed = false
	m.line.Key(k)
	return false
}

func (m *textModal) overlay(c *app.Ctx, sz app.Size) tern.Element {
	cur := len(utf16.Encode(m.line.Text[:m.line.Cur]))
	lines := sz.Rows - 12
	if lines < 8 {
		lines = 8
	}
	ed := ui.Editor{Common: ui.Common{Key: "text"}, Field: ui.Field{Text: m.line.String(), Cursor: &cur, Lang: "markdown",
		Placeholder: ui.T("Write in markdown…")}, MaxLines: lines}
	body := []tern.Element{}
	if m.note != "" {
		body = append(body, ui.Text{Common: ui.Common{Key: "note", Tone: ui.ToneWarning}, Spans: []ui.Span{kit.Sp(m.note, "warning")}, Wrap: ui.WrapWord})
	}
	body = append(body, ed)
	if m.armed {
		body = append(body, ui.Text{Common: ui.Common{Key: "armed"}, Spans: []ui.Span{kit.Sp("Unsaved changes: esc again discards, ctrl+s saves.", "warning")}})
	}
	n := len(strings.Split(m.line.String(), "\n"))
	meta := strconv.Itoa(n) + " lines"
	if n == 1 {
		meta = "1 line"
	}
	return ui.Overlay{Common: ui.Common{Key: "editor"}, Modal: true, Anchor: ui.AnchorCenter, Size: ui.SizeLG,
		Head: ui.T(m.title), Meta: ui.T(meta), Children: body}
}

func (m *textModal) hints() []app.Hint {
	h := []app.Hint{{Keys: "ctrl+s", What: "save"}, {Keys: "enter", What: "new line"}}
	h = append(h, m.extra...)
	return append(h, app.Hint{Keys: "esc", What: "cancel"})
}
