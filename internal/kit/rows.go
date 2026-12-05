package kit

import (
	"strconv"
	"time"

	"github.com/stencil-hq/tern-sdk/go/tern"
	"github.com/stencil-hq/tern-sdk/go/tern/el"
	"github.com/stencil-hq/tern-sdk/go/tern/ui"

	"github.com/theblazehen/tern-multica/internal/app"
	"github.com/theblazehen/tern-multica/internal/domain"
	"github.com/theblazehen/tern-multica/internal/store/query"
)

// Variant is how much an issue row shows: the web list row trimmed to the room it has.
type Variant int

const (
	// VariantNormal (companion, ~865 px): priority, id, title, labels (2), project, due, avatar.
	VariantNormal Variant = iota
	// VariantCompact (~430 px column): priority, id, title, avatar.
	VariantCompact
	// VariantMaster (the mail layout's middle list beside a reading pane): priority, id, title, due, avatar.
	VariantMaster
	// VariantWide (a whole monitor): everything, labels up to 3.
	VariantWide
)

// VariantFor picks the row variant for the room a shell gave a view.
func VariantFor(sz app.Size) Variant {
	switch {
	case sz.Master:
		return VariantMaster
	case sz.Density == app.Compact:
		return VariantCompact
	case sz.Density == app.Wide:
		return VariantWide
	}
	return VariantNormal
}

// LineOpts tune IssueLine.
type LineOpts struct {
	Variant Variant
	// Running marks a live agent run (brand halo on the status glyph, "working" dot before the title).
	Running bool
	// Selected draws the row selected (Mark sel); Cursor the 1 px keyboard ring (Mark cursor). Both may
	// be set (Mark "sel cursor").
	Selected, Cursor bool
	// ShowStatus leads with the status glyph: set it when no group header names the status.
	ShowStatus bool
	// Pickable puts a checkbox in the priority slot (list-row.tsx:125-150): hidden until the row is
	// hovered (the priority icon hides then), always shown and checked while Picked; a picked row is
	// drawn selected. OnPick gets the checkbox's change event.
	Pickable, Picked bool
	OnPick           func(*tern.Change)
	// Extra is drawn right after the title, before the labels (progress, PR, pin chips).
	Extra []tern.Element
	// End is drawn after the due date and before the assignee avatar (a time-in-status or age caption,
	// a status word); in TwoLine rows it ends line 2. nil draws nothing.
	End []tern.Element
	// NoProject omits the project chip: the context already names the project.
	NoProject bool
	// TwoLine (VariantMaster only) stacks the row for a narrow middle pane: title … avatar on line 1;
	// priority, id, [status], project, one label, due date on line 2 (about 52 px, role mc.row2).
	TwoLine bool
	// Key defaults to the identifier.
	Key        string
	OnClick    func(*tern.Action)
	OnDblClick func(*tern.Action)
}

// rowMark is the Mark for a row's selection state.
func rowMark(selected, cursor bool) ui.Mark {
	switch {
	case selected && cursor:
		return MarkSel + " " + MarkCursor
	case selected:
		return MarkSel
	case cursor:
		return MarkCursor
	}
	return ""
}

// prioritySlot is the 16 px slot leading a row: the priority icon (nothing for none) and, when pickable,
// the checkbox drawn over it (span.mc-slot[data-picked]).
func prioritySlot(p domain.Priority, o LineOpts) tern.Element {
	kids := []tern.Element{PriorityIcon(p, ui.SizeSM)}
	attrs := map[string]any{}
	if o.Pickable {
		kids = append(kids, Checkbox("pick", o.Picked, o.OnPick))
		attrs["data-pickable"] = "1"
		if o.Picked {
			attrs["data-picked"] = "1"
		}
	}
	return el.Span{Common: ui.Common{Key: "slot"}, Class: "mc-slot", Attrs: attrs, Children: kids}
}

// Checkbox is the web's small checkbox (14 px, radius 4, primary fill when checked) as an el control;
// onChange (may be nil) gets its change event. span.mc-cbx[checked].
func Checkbox(key string, checked bool, onChange func(*tern.Change)) tern.Element {
	return el.Input{Common: ui.Common{Key: key, OnChange: onChange, Aria: "Select"}, Class: "mc-cbx", Type: el.Checkbox, Checked: checked}
}

// rowProject is the project as the web list shows it in a row: muted caption text after a 12 px folder
// icon, at most 140 px (list-row.tsx:222-226), no pill.
func rowProject(title string) tern.Element {
	return el.Span{Common: ui.Common{Key: "proj", Title: title}, Class: "mc-proj", Children: []tern.Element{ui.Icon{Name: ui.IconFolder}, el.Span{Class: "mc-proj-t", Text: title}}}
}

// IssueLine is the web's issue list row (list-row.tsx) as a composite ui.Row role mc.row: the priority
// slot (icon, or checkbox when pickable), [status glyph], id (caption, muted), the title with Extra and
// label chips right after it, then the project (muted text), due date and the assignee avatar (nothing
// when unassigned). No dividers; hover and selection fill the row. TwoLine: see LineOpts.
func IssueLine(q *query.Context, is *domain.Issue, now time.Time, o LineOpts) tern.Element {
	key := o.Key
	if key == "" {
		key = is.Identifier
	}
	if o.TwoLine && o.Variant == VariantMaster {
		return issueLine2(q, is, now, o, key)
	}
	kids := []tern.Element{prioritySlot(is.Priority, o)}
	if o.ShowStatus {
		kids = append(kids, IssueStatusIcon(q, is, ui.SizeSM, o.Running))
	}
	kids = append(kids, ui.Text{Common: ui.Common{Key: "id", Role: RoleCaption, Min: &ui.Bounds{W: ui.Ch(7)}}, Text: is.Identifier, Lines: 1})
	if o.Running && !o.ShowStatus {
		kids = append(kids, el.Span{Common: ui.Common{Key: "live", Title: "An agent is working on it"}, Class: "mc-live"})
	}
	title := []tern.Element{ui.Text{Common: ui.Common{Key: "title", Title: is.Title}, Text: is.Title, Lines: 1, Truncate: ui.TruncateEnd}}
	title = append(title, o.Extra...)
	if maxLabels := map[Variant]int{VariantNormal: 2, VariantWide: 3}[o.Variant]; maxLabels > 0 {
		title = append(title, LabelChips(IssueLabels(is), maxLabels)...)
	}
	kids = append(kids, ui.Row{Common: ui.Common{Key: "main", Role: "mc.row.main", Grow: 1, Basis: ui.BasisFrac(0)}, Gap: ui.GapSM, Align: ui.AlignCenter, Children: title})
	if (o.Variant == VariantNormal || o.Variant == VariantWide) && !o.NoProject {
		if p := q.Projects[is.Project()]; p != nil {
			kids = append(kids, rowProject(p.Title))
		}
	}
	if !is.DueDate.IsZero() && o.Variant != VariantCompact {
		kids = append(kids, DueText(is.DueDate.Time, now))
	}
	kids = append(kids, o.End...)
	if typ, id := is.Assignee(); typ != "" {
		kids = append(kids, Avatar(q.ActorName(typ, id), typ, ui.SizeSM))
	}
	return ui.Row{Common: ui.Common{Key: key, Role: RoleRow, Mark: rowMark(o.Selected || o.Picked, o.Cursor), OnClick: o.OnClick, OnDblClick: o.OnDblClick},
		Gap: ui.GapSM, Align: ui.AlignCenter, Children: kids}
}

// issueLine2 is the two-line master row (role mc.row2).
func issueLine2(q *query.Context, is *domain.Issue, now time.Time, o LineOpts, key string) tern.Element {
	top := []tern.Element{ui.Text{Common: ui.Common{Key: "title", Grow: 1, Basis: ui.BasisFrac(0), Title: is.Title}, Text: is.Title, Lines: 1, Truncate: ui.TruncateEnd}}
	top = append(top, o.Extra...)
	if typ, id := is.Assignee(); typ != "" {
		top = append(top, Avatar(q.ActorName(typ, id), typ, ui.SizeSM))
	}
	sub := []tern.Element{prioritySlot(is.Priority, o), ui.Text{Common: ui.Common{Key: "id", Role: RoleCaption}, Text: is.Identifier, Lines: 1}}
	if o.ShowStatus {
		sub = append(sub, IssueStatusIcon(q, is, ui.SizeXS, o.Running))
	} else if o.Running {
		sub = append(sub, el.Span{Common: ui.Common{Key: "live", Title: "An agent is working on it"}, Class: "mc-live"})
	}
	if p := q.Projects[is.Project()]; p != nil && !o.NoProject {
		sub = append(sub, rowProject(p.Title))
	}
	sub = append(sub, LabelChips(IssueLabels(is), 1)...)
	sub = append(sub, ui.Row{Common: ui.Common{Key: "sp", Grow: 1}})
	if !is.DueDate.IsZero() {
		sub = append(sub, DueText(is.DueDate.Time, now))
	}
	sub = append(sub, o.End...)
	return ui.Col{Common: ui.Common{Key: key, Role: RoleRow2, Mark: rowMark(o.Selected || o.Picked, o.Cursor), OnClick: o.OnClick, OnDblClick: o.OnDblClick},
		Gap: ui.GapNone, Children: []tern.Element{
			ui.Row{Common: ui.Common{Key: "l1"}, Gap: ui.GapSM, Align: ui.AlignCenter, Children: top},
			ui.Row{Common: ui.Common{Key: "l2"}, Gap: ui.GapSM, Align: ui.AlignCenter, Children: sub},
		}}
}

// ProgressChip is the web's child-progress pill (list-row.tsx:166, progress-ring.tsx): a muted pill with
// a 14 px ring (the arc in quarters, primary; blue when complete) and "done/total" in micro tabular.
// span.mc-prog > span.mc-ring[data-q=0..4][data-done].
func ProgressChip(done, total int) tern.Element {
	ring := map[string]any{"data-q": strconv.Itoa(progressQuarters(done, total))}
	if total > 0 && done >= total {
		ring["data-done"] = "1"
	}
	label := strconv.Itoa(done) + "/" + strconv.Itoa(total)
	return el.Span{Common: ui.Common{Key: "progress", Title: label + " sub-issues done"}, Class: "mc-prog", Children: []tern.Element{
		el.Span{Class: "mc-ring", Attrs: ring}, el.Span{Class: "mc-prog-t", Text: label}}}
}

// progressQuarters is done/total rounded to quarters (0..4), never 0 once something is done and never 4
// before everything is.
func progressQuarters(done, total int) int {
	if total <= 0 || done <= 0 {
		return 0
	}
	if done >= total {
		return 4
	}
	q := (done*4 + total/2) / total
	return min(max(q, 1), 3)
}

// IssueLabels are the labels attached to an issue (none when the endpoint did not include them).
func IssueLabels(is *domain.Issue) []domain.Label {
	if is.Labels == nil {
		return nil
	}
	return *is.Labels
}

// DueText is a due date in caption style: "Dec 8" (year when not this year), red when overdue.
func DueText(due, now time.Time) tern.Element {
	f := "Jan 2"
	if due.Year() != now.Year() {
		f = "Jan 2 2006"
	}
	style := "muted"
	if due.Before(now.Truncate(24 * time.Hour)) {
		style = "error"
	}
	return ui.Text{Common: ui.Common{Key: "due", Role: RoleCaption, Title: "Due " + due.Format("Mon 2006-01-02")}, Spans: []ui.Span{Sp(due.Format(f), style)}, Lines: 1}
}

// GroupOpts tune GroupHeadWith.
type GroupOpts struct {
	// Icon replaces the status glyph (assignee avatar, project, priority groups); NoIcon drops it.
	Icon   tern.Element
	NoIcon bool
	// Cursor draws the keyboard ring (Mark cursor).
	Cursor bool
	// Pickable leads with a checkbox (shown on hover, always while Picked); OnPick gets its change.
	Pickable, Picked bool
	OnPick           func(*tern.Change)
	// OnAdd adds the "+" at the end, shown while the bar is hovered.
	OnAdd func(*tern.Action)
}

// GroupHead is the web's list group header (list-view.tsx:607): a muted rounded bar with a chevron, the
// status glyph, the name (semibold caption) and the count (muted). onClick may be nil.
func GroupHead(key string, cat domain.StatusCategory, name string, count int, collapsed bool, onClick func(*tern.Action)) tern.Element {
	return GroupHeadWith(key, cat, name, count, collapsed, onClick, GroupOpts{})
}

// GroupHeadWith is GroupHead with the web's extras: [checkbox], chevron, icon, name, count, hover "+".
func GroupHeadWith(key string, cat domain.StatusCategory, name string, count int, collapsed bool, onClick func(*tern.Action), o GroupOpts) tern.Element {
	chev := ui.IconChev
	if collapsed {
		chev = ui.IconChevR
	}
	var kids []tern.Element
	if o.Pickable {
		attrs := map[string]any{"data-pickable": "1"}
		if o.Picked {
			attrs["data-picked"] = "1"
		}
		kids = append(kids, el.Span{Common: ui.Common{Key: "slot"}, Class: "mc-slot mc-slot-group", Attrs: attrs, Children: []tern.Element{Checkbox("pick", o.Picked, o.OnPick)}})
	}
	kids = append(kids, ui.Icon{Common: ui.Common{Key: "chev"}, Name: chev})
	switch {
	case o.Icon != nil:
		kids = append(kids, o.Icon)
	case !o.NoIcon:
		kids = append(kids, StatusIcon(cat, ui.SizeXS))
	}
	kids = append(kids,
		ui.Text{Common: ui.Common{Key: "name", Role: "mc.group.name"}, Text: name, Lines: 1},
		ui.Text{Common: ui.Common{Key: "n", Role: RoleCaption}, Text: strconv.Itoa(count)})
	if o.OnAdd != nil {
		kids = append(kids, ui.Row{Common: ui.Common{Key: "sp", Grow: 1}},
			ui.Button{Common: ui.Common{Key: "add", Role: "mc.group.add", Title: "New issue in " + name, OnClick: o.OnAdd}, Icon: ui.IconPlus, Variant: ui.ButtonQuiet, Size: ui.SizeSM})
	}
	return ui.Row{Common: ui.Common{Key: key, Role: RoleGroup, Mark: rowMark(false, o.Cursor), OnClick: onClick}, Gap: ui.GapSM, Align: ui.AlignCenter, Children: kids}
}

// Section is a detail block the web way: a title row (heading, muted meta, controls on the right) over
// its body, with no fold chevron and no guide line; body rows stack with no gap (rows carry their own
// height). Use ui.Section where folding is wanted (the theme restyles it to match).
func Section(key, title, meta string, end []tern.Element, children ...tern.Element) tern.Element {
	head := []tern.Element{ui.Text{Common: ui.Common{Key: "t", Role: RoleHeading}, Spans: []ui.Span{Sp(title, "")}, Lines: 1}}
	if meta != "" {
		head = append(head, ui.Text{Common: ui.Common{Key: "m", Role: RoleCaption}, Text: meta, Lines: 1})
	}
	head = append(head, ui.Row{Common: ui.Common{Key: "end", Grow: 1}, Gap: ui.GapXS, Align: ui.AlignCenter, Justify: ui.JustifyEnd, Children: end})
	kids := append([]tern.Element{ui.Row{Common: ui.Common{Key: "head", Role: RoleSection + ".head"}, Gap: ui.GapSM, Align: ui.AlignCenter, Children: head}}, children...)
	return ui.Col{Common: ui.Common{Key: key, Role: RoleSection}, Gap: ui.GapNone, Children: kids}
}

// PropertyRow is the web's property row (prop-row.tsx): a muted label column (44% up to 128 px) and the
// value left-aligned beside it (icons, chips, avatars, text). onClick may be nil (then no hover).
func PropertyRow(key, label string, onClick func(*tern.Action), value ...tern.Element) tern.Element {
	return ui.Row{Common: ui.Common{Key: key, Role: RoleProp, OnClick: onClick}, Gap: ui.GapSM, Align: ui.AlignCenter, Children: []tern.Element{
		ui.Text{Common: ui.Common{Key: "k", Role: RoleLabel}, Text: label, Lines: 1},
		ui.Row{Common: ui.Common{Key: "v", Grow: 1, Basis: ui.BasisFrac(0)}, Gap: ui.GapSM, Align: ui.AlignCenter, Wrap: true, Children: value},
	}}
}

// ValueText is a property value in body text (muted when it is the empty "None"/"—" kind).
func ValueText(key, text string, muted bool) tern.Element {
	style := ""
	if muted {
		style = "muted"
	}
	return ui.Text{Common: ui.Common{Key: key}, Spans: []ui.Span{Sp(text, style)}, Lines: 1, Truncate: ui.TruncateEnd}
}
