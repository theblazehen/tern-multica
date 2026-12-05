package autopilots

import (
	"fmt"
	"strings"

	"github.com/stencil-hq/tern-sdk/go/tern"
	"github.com/stencil-hq/tern-sdk/go/tern/ui"

	"github.com/theblazehen/tern-multica/internal/kit"
)

// A small keyboard-first form for the create/edit sheets: text fields are kit.Lines, choice fields open a
// kit.Pick. tab/shift-tab (or up/down) move, enter advances (opens the chooser on a choice), ctrl+s
// submits from anywhere, escape cancels. Clicking a field focuses it; the foot buttons submit/cancel.

type fieldKind int

const (
	fText fieldKind = iota
	fMulti
	fChoice
)

type field struct {
	id, label, hint, placeholder string
	kind                         fieldKind
	required                     bool
	line                         *kit.Line
	// choice fields
	value   string
	choices func() []kit.PickItem
	// hidden reports the field is not relevant in the current state (skipped by focus and render).
	hidden func() bool
	// below renders extra content under the field (cron preview).
	below func() tern.Element
	err   string
	// section is a caption drawn above the field when set (the dialog's "TRIGGER", "SCHEDULE" groups).
	section string
}

func (f *field) visible() bool { return f.hidden == nil || !f.hidden() }

// display is the shown text of a choice field.
func (f *field) display() string {
	if f.choices == nil {
		return f.value
	}
	for _, it := range f.choices() {
		if it.ID == f.value {
			return it.Label
		}
	}
	return f.value
}

type formEvent int

const (
	formNone formEvent = iota
	formSubmit
	formCancel
)

type form struct {
	title, meta string
	submit      string // primary button label
	note        string // the footer's left note ("Once saved, runs automatically until paused.")
	fields      []*field
	cur         int
	pick        *kit.Pick
	busy        bool
	err         string
	// onChange runs after a field's value changes (debounced previews).
	onChange func(f *field)
	// redraw asks for a render after pointer events (the loop only renders after keys).
	redraw func()
}

func (fm *form) redrawNow() {
	if fm.redraw != nil {
		fm.redraw()
	}
}

func newForm(title, submit string, fields ...*field) *form {
	for _, f := range fields {
		if f.kind != fChoice && f.line == nil {
			f.line = kit.NewLine("", f.kind == fMulti)
		}
	}
	return &form{title: title, submit: submit, fields: fields}
}

func textField(id, label, placeholder, value string, required bool) *field {
	return &field{id: id, label: label, placeholder: placeholder, kind: fText, required: required, line: kit.NewLine(value, false)}
}

func multiField(id, label, placeholder, value string, required bool) *field {
	return &field{id: id, label: label, placeholder: placeholder, kind: fMulti, required: required, line: kit.NewLine(value, true)}
}

func choiceField(id, label, value string, choices func() []kit.PickItem) *field {
	return &field{id: id, label: label, kind: fChoice, value: value, choices: choices}
}

func (fm *form) get(id string) *field {
	for _, f := range fm.fields {
		if f.id == id {
			return f
		}
	}
	return nil
}

func (fm *form) focused() *field {
	if fm.cur < 0 || fm.cur >= len(fm.fields) {
		return nil
	}
	return fm.fields[fm.cur]
}

// step moves focus to the next/previous visible field, staying put at the ends.
func (fm *form) step(delta int) {
	for i := fm.cur + delta; i >= 0 && i < len(fm.fields); i += delta {
		if fm.fields[i].visible() {
			fm.cur = i
			return
		}
	}
}

func (fm *form) lastVisible() bool {
	for i := fm.cur + 1; i < len(fm.fields); i++ {
		if fm.fields[i].visible() {
			return false
		}
	}
	return true
}

func (fm *form) openPick(f *field) {
	if f.choices == nil {
		return
	}
	fm.pick = kit.OpenPick(f.label, f.label, f.choices(), false, f.value)
}

func (fm *form) changed(f *field) {
	f.err = ""
	fm.err = ""
	if fm.onChange != nil {
		fm.onChange(f)
	}
}

// Key feeds a key; it reports what the caller should do.
func (fm *form) Key(k tern.Key) formEvent {
	if fm.busy {
		return formNone
	}
	if fm.pick.Open() {
		switch fm.pick.Key(k) {
		case kit.PickChosen:
			if f := fm.focused(); f != nil {
				if ch := fm.pick.Chosen(); len(ch) > 0 {
					f.value = ch[0]
					fm.changed(f)
				}
				fm.step(1)
			}
		case kit.PickCancelled:
		}
		return formNone
	}
	f := fm.focused()
	switch {
	case k.Name == "escape":
		return formCancel
	case k.Ctrl && k.Name == "s":
		return formSubmit
	case k.Name == "tab" && !k.Shift, k.Ctrl && k.Name == "n":
		fm.step(1)
		return formNone
	case k.Name == "tab" && k.Shift, k.Ctrl && k.Name == "p":
		fm.step(-1)
		return formNone
	}
	if f == nil {
		return formNone
	}
	if f.kind == fChoice {
		switch k.Name {
		case "enter", "space":
			fm.openPick(f)
		case "down", "j":
			fm.step(1)
		case "up", "k":
			fm.step(-1)
		}
		return formNone
	}
	switch f.line.Key(k) {
	case kit.Edited:
		fm.changed(f)
	case kit.Submitted:
		if fm.lastVisible() {
			return formSubmit
		}
		fm.step(1)
	case kit.Ignored:
		switch k.Name {
		case "down":
			fm.step(1)
		case "up":
			fm.step(-1)
		}
	}
	return formNone
}

// Capturing is always true while the form is open: it owns every key.

// fieldLines estimates a field's height in text lines (label above the control, then the hint, the
// section caption before it and the preview under it).
func fieldLines(f *field) int {
	n := 3
	if f.kind == fMulti {
		n = 2 + min(6, max(1, strings.Count(f.line.String(), "\n")+1))
	}
	if f.hint != "" || f.err != "" {
		n++
	}
	if f.section != "" {
		n += 2
	}
	if f.below != nil {
		n += 4
	}
	return n
}

// window picks the visible fields to draw so the focused one is on screen within budget lines (TSP
// gives no scroll-into-view): it starts at the first field and slides down only when needed.
func (fm *form) window(budget int) (lo, hi int) {
	vis := []int{}
	for i, f := range fm.fields {
		if f.visible() {
			vis = append(vis, i)
		}
	}
	if len(vis) == 0 {
		return 0, 0
	}
	cur := max(indexOf(vis, fm.cur), 0)
	lo = 0
	used := 0
	for i := 0; i <= cur; i++ {
		used += fieldLines(fm.fields[vis[i]])
	}
	for used > budget && lo < cur {
		used -= fieldLines(fm.fields[vis[lo]])
		lo++
	}
	hi = cur + 1
	for hi < len(vis) && used+fieldLines(fm.fields[vis[hi]]) <= budget {
		used += fieldLines(fm.fields[vis[hi]])
		hi++
	}
	return vis[lo], vis[hi-1] + 1
}

// Overlay renders the sheet within rows text lines; narrow (Compact) moves the footer note into the
// body so the buttons keep their room. onSubmit/onCancel serve the pointer.
func (fm *form) Overlay(rows int, narrow bool, onSubmit, onCancel func()) tern.Element {
	if fm.pick.Open() {
		return pickOverlay(fm.pick, fm.redrawNow, func(id string) {
			if f := fm.focused(); f != nil {
				f.value = id
				fm.changed(f)
			}
			fm.pick.Close()
		})
	}
	lo, hi := fm.window(max(12, rows-12))
	var body []tern.Element
	more := func(key string, n int, dir string) {
		if n > 0 {
			body = append(body, ui.Text{Common: ui.Common{Key: key, Role: kit.RoleCaption}, Text: fmt.Sprintf("%s %d more field(s) · tab moves", dir, n)})
		}
	}
	above, below := 0, 0
	for i, f := range fm.fields {
		if !f.visible() {
			continue
		}
		if i < lo {
			above++
			continue
		}
		if i >= hi {
			below++
			continue
		}
		if len(body) == 0 {
			more("above", above, "↑")
		}
		if f.section != "" {
			body = append(body, ui.Text{Common: ui.Common{Key: "s-" + f.id, Role: "ap.form.sec"}, Text: f.section, Lines: 1})
		}
		body = append(body, fm.fieldNode(i, f))
		if f.below != nil {
			if el := f.below(); el != nil {
				body = append(body, el)
			}
		}
	}
	more("below", below, "↓")
	if fm.err != "" {
		body = append(body, ui.Text{Common: ui.Common{Key: "formerr", Role: "ap.err"}, Text: fm.err})
	}
	note := []tern.Element{}
	switch {
	case fm.note != "" && narrow:
		body = append(body, ui.Row{Common: ui.Common{Key: "note"}, Gap: ui.GapSM, Align: ui.AlignCenter, Children: []tern.Element{
			icon(ui.IconName("bolt"), "ap.ico.warn"), ui.Text{Common: ui.Common{Key: "t", Role: "ap.form.note"}, Text: fm.note}}})
		note = append(note, ui.Row{Common: ui.Common{Key: "sp", Grow: 1}})
	case fm.note != "":
		note = append(note, icon(ui.IconName("bolt"), "ap.ico.warn"), ui.Text{Common: ui.Common{Key: "note", Role: "ap.form.note", Grow: 1, Basis: ui.BasisFrac(0)}, Text: fm.note, Lines: 1, Truncate: ui.TruncateEnd})
	default:
		note = append(note, ui.Row{Common: ui.Common{Key: "sp", Grow: 1}})
	}
	foot := ui.Row{Common: ui.Common{Key: "foot", Role: "ap.form.foot"}, Gap: ui.GapSM, Align: ui.AlignCenter, Children: append(note,
		ui.Button{Common: ui.Common{Key: "cancel", OnClick: func(*tern.Action) { onCancel() }}, Text: "Cancel", Keys: []string{"esc"}},
		ui.Button{Common: ui.Common{Key: "submit", OnClick: func(*tern.Action) { onSubmit() }}, Text: fm.submit, Keys: []string{"ctrl", "s"}, Variant: ui.ButtonPrimary, Busy: fm.busy},
	)}
	return ui.Overlay{
		Common:   ui.Common{Key: "form", Role: "ap.form"},
		Modal:    true,
		Size:     ui.SizeLG,
		Head:     ui.T(fm.title),
		Meta:     ui.T(fm.meta),
		Foot:     foot,
		Children: []tern.Element{ui.Col{Common: ui.Common{Key: "body", Role: "ap.form.body"}, Gap: ui.GapMD, Children: body}},
	}
}

// fieldNode is one field, label above the control (autopilot-dialog.tsx): every control has the same
// hairline field look; choice fields read like a select (value + chevron); the focused field carries the
// role the sheet draws its focus ring from.
func (fm *form) fieldNode(i int, f *field) tern.Element {
	focusMe := func() {
		fm.cur = i
		if f.kind == fChoice {
			fm.openPick(f)
		}
		fm.redrawNow()
	}
	var control tern.Element
	focused := i == fm.cur
	switch {
	case f.kind == fChoice:
		control = ui.Input{Common: ui.Common{Key: "c", OnClick: func(*tern.Action) { focusMe() },
			OnAction: map[string]func(*tern.Action){"pick": func(*tern.Action) { focusMe() }}}, Field: ui.Field{
			Text: f.display(), Readonly: true, Placeholder: ui.T("Choose…"), Variant: ui.InputField,
			Buttons: []ui.FieldButton{{Act: "pick", Icon: ui.IconChev, Title: "Choose (enter)"}},
		}}
	case focused:
		switch n := f.line.Node("c", f.placeholder).(type) {
		case ui.Input:
			n.Variant = ui.InputField
			control = n
		case ui.Editor:
			n.Variant = ui.InputField
			control = n
		default:
			control = n
		}
	case f.kind == fMulti:
		control = ui.Editor{Common: ui.Common{Key: "c", OnClick: func(*tern.Action) { focusMe() }}, Field: ui.Field{Text: f.line.String(), Placeholder: ui.T(f.placeholder), Variant: ui.InputField}, MaxLines: 6}
	default:
		control = ui.Input{Common: ui.Common{Key: "c", OnClick: func(*tern.Action) { focusMe() }}, Field: ui.Field{Text: f.line.String(), Placeholder: ui.T(f.placeholder), Variant: ui.InputField}}
	}
	role := "ap.field"
	if focused {
		role = "ap.field.on"
	}
	ff := ui.FormField{Common: ui.Common{Key: "f-" + f.id, Role: role, OnClick: func(*tern.Action) { focusMe() }}, Label: ui.T(f.label), Required: f.required,
		Variant: ui.FieldStacked, Children: []tern.Element{control}}
	if f.hint != "" {
		ff.Hint = ui.T(f.hint)
	}
	if f.err != "" {
		ff.Error = ui.Says(ui.T(f.err))
	}
	return ff
}

// pickOverlay renders a kit.Pick and wires pointer selection (kit's own overlay leaves pointer events to
// the caller).
func pickOverlay(p *kit.Pick, redraw func(), chosen func(id string)) tern.Element {
	el := p.Overlay()
	pk, ok := el.(ui.Picker)
	if !ok {
		return el
	}
	pk.OnActivate = func(ev *tern.Activate) { chosen(ev.Item); redraw() }
	pk.OnSelect = func(ev *tern.Select) {
		for i, it := range p.Visible() {
			if it.ID == ev.Item {
				p.Cursor = i
			}
		}
		redraw()
	}
	pk.OnAction = map[string]func(*tern.Action){"close": func(*tern.Action) { p.Close(); redraw() }}
	return pk
}
