package kit

import (
	"math"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/stencil-hq/tern-sdk/go/tern"
	"github.com/stencil-hq/tern-sdk/go/tern/el"
	"github.com/stencil-hq/tern-sdk/go/tern/ui"

	"github.com/theblazehen/tern-multica/internal/domain"
	"github.com/theblazehen/tern-multica/internal/store/query"
)

// The web app's visual vocabulary (docs/styling.md), drawn by the theme sheets in internal/theme. Every
// helper here is a pure function of its arguments; the CSS hooks are the classes and data-* attributes
// named in each doc comment, so views never hard-code colors.

// Role names the theme styles (data-role). The selected state is always Mark "sel" (MarkSel).
const (
	RolePage         = "mc.page"          // ui.Col painted with the page canvas (lists, board, chat)
	RoleShell        = "mc.shell"         // ui.Col painted with the app-shell gray (frame around page cards)
	RolePanel        = "mc.panel"         // ui.Col page card: surface, hairline, radius 12 (the web's white card)
	RoleHead         = "mc.head"          // Head: the page header row
	RoleRow          = "mc.row"           // IssueLine: one composite list row (hover, Mark sel/cursor)
	RoleRow2         = "mc.row2"          // IssueLine TwoLine: the stacked master row (~52 px)
	RolePickStatus   = "mc.pick.status"   // Pick.Role: status picker, dots drawn as status glyphs (StatusDot tones)
	RolePickPriority = "mc.pick.priority" // Pick.Role: priority picker, dots drawn as priority bars (PriorityDot tones)
	RoleGroup        = "mc.group"         // GroupHead: the muted 36 px group bar
	RoleIssues       = "mc.issues"        // ui.Table of issues, web list look: no header, 32 px rows, glyph dots
	RoleIssuesHead   = "mc.issues.cols"   // the same table with its column header kept (collection grids)
	RoleColumn       = "mc.column"        // board column tray; ColumnRole adds the category
	RoleCard         = "mc.card"          // board card (ui.Card)
	RoleNav          = "mc.nav"           // panel navigation (ui.List of folders / ui.Nav)
	RoleChips        = "mc.chips"         // filter-chip bar (ui.Row of ui.Badge)
	RoleSection      = "mc.section"       // Section: a detail block with a title row
	RoleProp         = "mc.prop"          // PropertyRow: label column + value
	RoleComment      = "mc.comment"       // ui.Card comment card (radius 12, avatar head)
	RoleComposer     = "mc.composer"      // ui.Col framing a comment editor
	RoleLegend       = "mc.legend"        // Legend: the quiet key legend
	RoleToast        = "mc.toast"         // Toasts
	RoleKbd          = "mc.kbd"           // Kbd

	// Type roles for ui.Text (the web ladder, scaled to Tern's 13 px base).
	RoleDisplay = "mc.display" // 22/28 semibold: issue title in detail
	RoleTitle   = "mc.title"   // 18/26 semibold: page titles
	RoleHeading = "mc.heading" // 15/22 semibold: section titles ("Activity", "Properties")
	RoleBody    = "mc.body"    // 14/20: reading text
	RoleLabel   = "mc.label"   // 12/17 muted: property labels
	RoleCaption = "mc.caption" // 12/16 muted: ids, meta
	RoleMicro   = "mc.micro"   // 11/15 muted: chip text, timestamps
)

// MarkSel is the Mark of a selected row or card (neutral surface-selected fill, no accent bar).
const MarkSel ui.Mark = "sel"

// MarkCursor is the Mark of the keyboard cursor when it differs from the selection (1 px ring).
const MarkCursor ui.Mark = "cursor"

// ColumnRole is the board column role for a status category ("mc.column.in_progress"); tint adds the
// web docs' status-tinted tray ("mc.column.tint.in_progress").
func ColumnRole(cat domain.StatusCategory, tint bool) string {
	if tint {
		return RoleColumn + ".tint." + string(cat)
	}
	return RoleColumn + "." + string(cat)
}

// ---- status -----------------------------------------------------------------------------------------

// StatusDot is the table/picker dot tone for a category, one tone per category so the theme can draw the
// web's status glyph on Tern's .sf-tbl-dot / .pk-dot: muted=backlog, neutral=todo, warning=in_progress,
// success=in_review, info=done, error=blocked, user=cancelled (accent is reserved for a live agent run).
func StatusDot(cat domain.StatusCategory) ui.Tone {
	switch cat {
	case domain.CategoryBacklog:
		return ui.ToneMuted
	case domain.CategoryTodo:
		return ui.ToneNeutral
	case domain.CategoryInProgress:
		return ui.ToneWarning
	case domain.CategoryInReview:
		return ui.ToneSuccess
	case domain.CategoryDone:
		return ui.ToneInfo
	case domain.CategoryBlocked:
		return ui.ToneError
	case domain.CategoryCancelled:
		return ui.ToneUser
	}
	return ui.ToneMuted
}

// statusKey is the data-s value of a category (unknown categories draw as todo).
func statusKey(cat domain.StatusCategory) string {
	switch cat {
	case domain.CategoryBacklog, domain.CategoryTodo, domain.CategoryInProgress, domain.CategoryInReview,
		domain.CategoryDone, domain.CategoryBlocked, domain.CategoryCancelled:
		return string(cat)
	}
	return string(domain.CategoryTodo)
}

// iconPx is the pixel size of a glyph for a ui.Size: XS 12, SM (default) 14, MD 16, LG 20.
func iconPx(s ui.Size) string {
	switch s {
	case ui.SizeXS:
		return "12"
	case ui.SizeMD:
		return "16"
	case ui.SizeLG:
		return "20"
	}
	return "14"
}

// StatusIcon is the web's status glyph for a category (status-icon.tsx): dotted ring backlog, ring todo,
// half pie in_progress (yellow), 3/4 pie in_review (green), blue disc + check done, red slashed ring
// blocked, ring + × cancelled. Drawn by CSS: span.mc-st[data-s][data-z].
func StatusIcon(cat domain.StatusCategory, size ui.Size) tern.Element {
	return el.Span{Class: "mc-st", Attrs: map[string]any{"data-s": statusKey(cat), "data-z": iconPx(size)}}
}

// IssueStatusIcon is StatusIcon for an issue: its status name as the tooltip and a brand halo while an
// agent run is live.
func IssueStatusIcon(q *query.Context, is *domain.Issue, size ui.Size, running bool) tern.Element {
	attrs := map[string]any{"data-s": statusKey(is.Category()), "data-z": iconPx(size)}
	if running {
		attrs["data-run"] = "1"
	}
	return el.Span{Common: ui.Common{Title: StatusName(q, is)}, Class: "mc-st", Attrs: attrs}
}

// ---- priority ---------------------------------------------------------------------------------------

// PriorityIcon is the web's priority glyph (priority-icon.tsx): urgent a red rounded square with "!",
// high/medium/low three rising bars with 3/2/1 filled in orange/yellow/blue, none a muted dash. Drawn by
// CSS: span.mc-pr[data-p][data-z].
func PriorityIcon(p domain.Priority, size ui.Size) tern.Element {
	return el.Span{Common: ui.Common{Title: PriorityName(p)}, Class: "mc-pr", Attrs: map[string]any{"data-p": priorityKey(p), "data-z": iconPx(size)}}
}

// PriorityDot is the table dot tone that the theme draws as the priority glyph in the first column of an
// mc.issues table: error=urgent, user=high, warning=medium, info=low, muted=none.
func PriorityDot(p domain.Priority) ui.Tone {
	switch p {
	case domain.PriorityUrgent:
		return ui.ToneError
	case domain.PriorityHigh:
		return ui.ToneUser
	case domain.PriorityMedium:
		return ui.ToneWarning
	case domain.PriorityLow:
		return ui.ToneInfo
	}
	return ui.ToneMuted
}

func priorityKey(p domain.Priority) string {
	switch p {
	case domain.PriorityUrgent, domain.PriorityHigh, domain.PriorityMedium, domain.PriorityLow:
		return string(p)
	}
	return string(domain.PriorityNone)
}

// PriorityName is the web's label for a priority ("No priority" for none).
func PriorityName(p domain.Priority) string {
	switch p {
	case domain.PriorityUrgent:
		return "Urgent"
	case domain.PriorityHigh:
		return "High"
	case domain.PriorityMedium:
		return "Medium"
	case domain.PriorityLow:
		return "Low"
	}
	return "No priority"
}

// ---- labels (core/appearance/palette.ts) -----------------------------------------------------------

// PaletteSlots are the web's label color slots, in picker order.
var PaletteSlots = []string{"gray", "red", "orange", "yellow", "green", "teal", "blue", "indigo", "purple", "pink"}

// PalettePresets are the slot colors (PALETTE_PRESETS).
var PalettePresets = map[string]string{
	"gray": "#6b7280", "red": "#ef4444", "orange": "#f97316", "yellow": "#eab308", "green": "#22c55e",
	"teal": "#14b8a6", "blue": "#3b82f6", "indigo": "#6366f1", "purple": "#a855f7", "pink": "#ec4899",
}

func parseHex(hex string) (uint32, bool) {
	h := strings.TrimPrefix(strings.TrimSpace(hex), "#")
	if len(h) != 6 {
		return 0, false
	}
	n, err := strconv.ParseUint(h, 16, 32)
	return uint32(n), err == nil
}

func hexToOklab(hex string) ([3]float64, bool) {
	n, ok := parseHex(hex)
	if !ok {
		return [3]float64{}, false
	}
	lin := func(c float64) float64 {
		if c <= 0.04045 {
			return c / 12.92
		}
		return math.Pow((c+0.055)/1.055, 2.4)
	}
	r, g, b := lin(float64(n>>16&255)/255), lin(float64(n>>8&255)/255), lin(float64(n&255)/255)
	l := math.Cbrt(0.4122214708*r + 0.5363325363*g + 0.0514459929*b)
	m := math.Cbrt(0.2119034982*r + 0.6806995451*g + 0.1073969566*b)
	s := math.Cbrt(0.0883024619*r + 0.2817188376*g + 0.6299787005*b)
	return [3]float64{
		0.2104542553*l + 0.793617785*m - 0.0040720468*s,
		1.9779984951*l - 2.428592205*m + 0.4505937099*s,
		0.0259040371*l + 0.7827717662*m - 0.808675766*s,
	}, true
}

// PaletteSlot is the slot a #rrggbb color belongs to (paletteSlot): OKLab chroma under 0.04 is gray,
// anything else the slot of nearest hue. Not a hex: "gray".
func PaletteSlot(hex string) string {
	lab, ok := hexToOklab(hex)
	if !ok || math.Hypot(lab[1], lab[2]) < 0.04 {
		return "gray"
	}
	hue := math.Atan2(lab[2], lab[1])
	best, nearest := math.Inf(1), "gray"
	for _, slot := range PaletteSlots[1:] {
		p, _ := hexToOklab(PalettePresets[slot])
		turn := math.Abs(hue - math.Atan2(p[2], p[1]))
		if d := math.Min(turn, 2*math.Pi-turn); d < best {
			best, nearest = d, slot
		}
	}
	return nearest
}

// LabelTextColor is the text color that reads on a label of this color (labelTextColor): #111827 above a
// BT.601 luminance of 0.55, else #f9fafb; anything not a hex gets the dark one.
func LabelTextColor(hex string) string {
	n, ok := parseHex(hex)
	if !ok {
		return "#111827"
	}
	lum := (0.299*float64(n>>16&255) + 0.587*float64(n>>8&255) + 0.114*float64(n&255)) / 255
	if lum > 0.55 {
		return "#111827"
	}
	return "#f9fafb"
}

// LabelChip is the web's label pill: filled with the label's palette slot color, its text dark or light
// by the contrast rule on that slot color (the chip shows the slot, so the text follows the slot).
// span.mc-lbl[data-c=slot][data-ink=dark|light].
func LabelChip(name, hex string) tern.Element {
	slot := PaletteSlot(hex)
	ink := "light"
	if LabelTextColor(PalettePresets[slot]) == "#111827" {
		ink = "dark"
	}
	return el.Span{Common: ui.Common{Title: name}, Class: "mc-lbl", Attrs: map[string]any{"data-c": slot, "data-ink": ink}, Text: name}
}

// LabelChips is up to max label chips (max <= 0: all) plus a "+N" meta chip for the rest.
func LabelChips(labels []domain.Label, max int) []tern.Element {
	out := make([]tern.Element, 0, len(labels))
	for i, l := range labels {
		if max > 0 && i == max {
			out = append(out, Chip("+"+strconv.Itoa(len(labels)-max), ""))
			break
		}
		out = append(out, LabelChip(l.Name, l.Color))
	}
	return out
}

// ---- chips, badges, keys ----------------------------------------------------------------------------

// Chip is the web's meta chip (project, custom status, PR): rounded-full, muted fill, micro muted text,
// an optional 12 px icon first. span.mc-chip.
func Chip(text string, icon ui.IconName) tern.Element {
	sp := el.Span{Common: ui.Common{Title: text}, Class: "mc-chip", Text: text}
	if icon != "" {
		sp.Text = ""
		sp.Children = []tern.Element{ui.Icon{Name: icon}, el.Span{Class: "mc-chip-t", Text: text}}
	}
	return sp
}

// ProjectChip is the folder chip of a project ("📁 Website relaunch" in the web list).
func ProjectChip(title string) tern.Element { return Chip(title, ui.IconName("folder")) }

// Badge is a web badge: a pill in a semantic tone (ui.Badge restyled by the theme: neutral is the muted
// secondary badge, accent the near-black primary, the others tinted).
func Badge(key, text string, tone ui.Tone) tern.Element {
	return ui.Badge{Common: ui.Common{Key: key, Tone: tone}, Text: text}
}

// Count is the web's brand count bubble (unread counts on the rail and in nav). Hidden at zero.
func Count(n int) tern.Element {
	if n <= 0 {
		return nil
	}
	s := strconv.Itoa(n)
	if n > 99 {
		s = "99+"
	}
	return el.Span{Class: "mc-count", Text: s}
}

// Kbd is a quiet keycap group (micro text, hairline ring): "⇧", "K".
func Kbd(keys ...string) tern.Element {
	return ui.Kbd{Common: ui.Common{Role: RoleKbd}, Keys: keys}
}

// ---- avatars ----------------------------------------------------------------------------------------

// Actor kinds for Avatar (domain.Actor* values).
const (
	KindMember = domain.ActorMember
	KindAgent  = domain.ActorAgent
	KindSquad  = domain.ActorSquad
)

// Actor is one avatar: a display name, its kind (member, agent, squad) and an optional presence dot
// (agents: success online/working, warning busy; "" none).
type Actor struct {
	Name     string
	Kind     string
	Presence ui.Tone
}

// Initials are the web's avatar initials (getActorInitials, core/workspace/hooks.ts:130-138): the first
// character of each space-separated word, uppercased, at most two ("Atlas" -> "A", "Maya Chen" ->
// "MC"); "?" when the name is empty.
func Initials(name string) string {
	var b strings.Builder
	n := 0
	for _, w := range strings.Fields(name) {
		r, _ := utf8.DecodeRuneInString(w)
		b.WriteString(strings.ToUpper(string(r)))
		if n++; n == 2 {
			break
		}
	}
	if n == 0 {
		return "?"
	}
	return b.String()
}

// avatarPx is the avatar diameter for a ui.Size: XS 16, SM (default) 20, MD 24, LG 32.
func avatarPx(s ui.Size) string {
	switch s {
	case ui.SizeXS:
		return "16"
	case ui.SizeMD:
		return "24"
	case ui.SizeLG:
		return "32"
	}
	return "20"
}

// Avatar is the web's actor avatar (actor-avatar.tsx): a circle with muted fill and medium initials for
// members; agents get the bot glyph instead of initials; squads a rounded square. Every avatar is
// neutral (the web has no per-user colors). span.mc-av[data-k][data-z].
func Avatar(name, kind string, size ui.Size) tern.Element {
	return AvatarOf(Actor{Name: name, Kind: kind}, size)
}

// AvatarOf is Avatar with a presence dot.
func AvatarOf(a Actor, size ui.Size) tern.Element {
	kind := a.Kind
	if kind != KindAgent && kind != KindSquad {
		kind = KindMember
	}
	attrs := map[string]any{"data-k": kind, "data-z": avatarPx(size)}
	if a.Presence != "" {
		attrs["data-p"] = string(a.Presence)
	}
	text := Initials(a.Name)
	if kind == KindAgent {
		text = ""
	}
	return el.Span{Common: ui.Common{Title: a.Name}, Class: "mc-av", Attrs: attrs, Text: text}
}

// ActorAvatar resolves an actor (type, id) through the query context; nil when unassigned.
func ActorAvatar(q *query.Context, typ, id string, size ui.Size) tern.Element {
	if typ == "" {
		return nil
	}
	return Avatar(q.ActorName(typ, id), typ, size)
}

// Avatars is an overlapping stack (front first), at most max (<= 0: all) then a "+N" bubble.
func Avatars(actors []Actor, size ui.Size, max int) tern.Element {
	kids := make([]tern.Element, 0, len(actors))
	for i, a := range actors {
		if max > 0 && i == max {
			kids = append(kids, el.Span{Class: "mc-av", Attrs: map[string]any{"data-k": "more", "data-z": avatarPx(size)}, Text: "+" + strconv.Itoa(len(actors)-max)})
			break
		}
		kids = append(kids, AvatarOf(a, size))
	}
	return el.Span{Class: "mc-avs", Children: kids}
}
