// Package kit holds the small shared UI vocabulary every view and shell uses, so the app looks like one
// product and like the Multica web app: tones, time formatting, the page head and key legend, the web's
// status/priority glyphs, label chips, avatars, issue rows and detail sections (web.go, rows.go). The
// stylesheets that draw them live in internal/theme, which kit installs by importing it.
package kit

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/stencil-hq/tern-sdk/go/tern"
	"github.com/stencil-hq/tern-sdk/go/tern/ui"

	"github.com/theblazehen/tern-multica/internal/app"
	"github.com/theblazehen/tern-multica/internal/domain"
	"github.com/theblazehen/tern-multica/internal/store/query"
	_ "github.com/theblazehen/tern-multica/internal/theme" // the global web-look stylesheets (app.RegisterStyle in its init)
)

// StatusTone maps a status category onto a Tern tone for text and badges, in the web's status colors
// (theme-variables.css:67-73): in progress warning (yellow), in review success (green), done info
// (blue), blocked error (red); backlog, todo and cancelled muted. For glyph dots use StatusDot.
func StatusTone(cat domain.StatusCategory) ui.Tone {
	switch cat {
	case domain.CategoryInProgress:
		return ui.ToneWarning
	case domain.CategoryInReview:
		return ui.ToneSuccess
	case domain.CategoryBlocked:
		return ui.ToneError
	case domain.CategoryDone:
		return ui.ToneInfo
	default: // backlog, todo, cancelled, unknown
		return ui.ToneMuted
	}
}

// PriorityMark is the text glyph and tone of a priority for places that can only hold spans; the web
// colors are kept (urgent red, high and medium yellow, low blue, none muted). Prefer PriorityIcon, which
// draws the web's bars.
func PriorityMark(p domain.Priority) (string, ui.Tone) {
	switch p {
	case domain.PriorityUrgent:
		return "▲▲", ui.ToneError
	case domain.PriorityHigh:
		return "▲", ui.ToneWarning
	case domain.PriorityMedium:
		return "■", ui.ToneWarning
	case domain.PriorityLow:
		return "▽", ui.ToneInfo
	default:
		return "·", ui.ToneMuted
	}
}

// Sp builds a span with style tokens.
func Sp(text, style string) ui.Span { return ui.Span{T: text, S: style} }

// Muted is a muted span.
func Muted(text string) ui.Span { return Sp(text, "muted") }

// Mono is a mono span (ids, paths, numbers).
func Mono(text string) ui.Span { return Sp(text, "mono") }

// Rich joins spans into ui text.
func Rich(spans ...ui.Span) ui.Rich { return ui.Spans(spans...) }

// ToneStyle converts a tone to the span token of the same meaning.
func ToneStyle(t ui.Tone) string {
	switch t {
	case ui.ToneAccent, ui.ToneInfo, ui.ToneSuccess, ui.ToneWarning, ui.ToneError, ui.TonePending, ui.ToneMuted:
		return string(t)
	}
	return ""
}

// StatusSpan is a status name colored by its category.
func StatusSpan(q *query.Context, is *domain.Issue) ui.Span {
	return Sp(StatusName(q, is), ToneStyle(StatusTone(is.Category())))
}

// StatusName is the display name of an issue's status (catalog name, else a humanised key).
func StatusName(q *query.Context, is *domain.Issue) string {
	if is.StatusName != "" {
		return is.StatusName
	}
	if q != nil {
		return q.StatusName(is.Status)
	}
	return Humanize(is.Status)
}

// Humanize turns in_progress into "In progress".
func Humanize(key string) string {
	if key == "" {
		return ""
	}
	s := strings.ReplaceAll(key, "_", " ")
	r, n := utf8.DecodeRuneInString(s)
	return strings.ToUpper(string(r)) + s[n:]
}

// Trunc cuts s to n runes with an ellipsis.
func Trunc(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) <= n || n < 2 {
		return s
	}
	r := []rune(s)
	return string(r[:n-1]) + "…"
}

// Ago is a compact relative time: "just now", "12m", "3h", "6d", "5w", "4mo".
func Ago(t time.Time, now time.Time) string {
	if t.IsZero() {
		return "—"
	}
	d := now.Sub(t)
	switch {
	case d < 0:
		d = -d
		return "in " + Span(d)
	case d < time.Minute:
		return "now"
	}
	return Span(d)
}

// AgoShort is Ago cut to its leading unit, like the web's row times: "1h 04m" -> "1h", "6d 23h" -> "6d",
// "in 2h 05m" -> "in 2h"; "now" and "—" unchanged.
func AgoShort(t, now time.Time) string {
	f := strings.Fields(Ago(t, now))
	switch {
	case len(f) == 0:
		return ""
	case len(f) > 1 && f[0] == "in":
		return "in " + f[1]
	}
	return f[0]
}

// Span formats a duration compactly: 45s, 12m, 3h 05m, 6d 4h, 5w, 4mo.
func Span(d time.Duration) string {
	s := int(d.Seconds())
	switch {
	case s < 60:
		return fmt.Sprintf("%ds", s)
	case s < 3600:
		return fmt.Sprintf("%dm", s/60)
	case s < 86400:
		h, m := s/3600, s%3600/60
		if m == 0 {
			return fmt.Sprintf("%dh", h)
		}
		return fmt.Sprintf("%dh %02dm", h, m)
	case s < 14*86400:
		d, h := s/86400, s%86400/3600
		if h == 0 {
			return fmt.Sprintf("%dd", d)
		}
		return fmt.Sprintf("%dd %dh", d, h)
	case s < 90*86400:
		return fmt.Sprintf("%dw", s/(7*86400))
	default:
		return fmt.Sprintf("%dmo", s/(30*86400))
	}
}

// Head is the page head row (the web's 48 px page header, role mc.head): the title plus muted meta on the
// left, controls on the right.
func Head(title, meta string, end ...tern.Element) tern.Element {
	spans := []ui.Span{Sp(title, "")}
	if meta != "" {
		spans = append(spans, Muted("   "+meta))
	}
	return ui.Row{
		Common:   ui.Common{Key: "head", Role: RoleHead},
		Justify:  ui.JustifyBetween,
		Align:    ui.AlignCenter,
		Children: []tern.Element{ui.Text{Common: ui.Common{Key: "t", Role: RoleHead + ".title"}, Spans: spans, Lines: 1, Truncate: ui.TruncateEnd}, ui.Row{Common: ui.Common{Key: "end"}, Gap: ui.GapXS, Align: ui.AlignCenter, Children: end}},
	}
}

// Legend renders key hints as `key` spans + muted words, in the quiet legend style (role mc.legend: small
// keys with a faint ring). It always returns a ui.Text (shells set Lines on it).
func Legend(h []app.Hint) tern.Element {
	spans := make([]ui.Span, 0, len(h)*2)
	for n, x := range h {
		sep := "   "
		if n == len(h)-1 {
			sep = ""
		}
		spans = append(spans, Sp(x.Keys, "key"), Muted(" "+x.What+sep))
	}
	return ui.Text{Common: ui.Common{Key: "legend", Role: RoleLegend}, Spans: spans}
}

// Toasts renders the live toasts for the layer region.
func Toasts(c *app.Ctx) []tern.Element {
	var out []tern.Element
	for n, t := range c.Toasts() {
		tone := ui.ToneInfo // Tern draws a toast as error, info or accent, else success: neutral and
		switch t.Tone {     // warning notices must not wear the success check
		case "success":
			tone = ui.ToneSuccess
		case "error":
			tone = ui.ToneError
		}
		out = append(out, ui.Toast{Common: ui.Common{Key: fmt.Sprintf("toast%d", n), Role: RoleToast, Tone: tone}, Text: t.Text})
	}
	return out
}

// Loading is the skeleton-ish placeholder for a view whose data is on its way.
func Loading(what string) tern.Element {
	return ui.Row{Common: ui.Common{Key: "loading"}, Gap: ui.GapSM, Align: ui.AlignCenter,
		Children: []tern.Element{ui.Spinner{}, ui.Text{Spans: []ui.Span{Muted("Loading " + what + "…")}}}}
}

// Failed is the error card for a view whose data failed to load; err may be nil. It says what went wrong
// in words and how to fix it (see Explain); the raw error stays in the small print for bug reports.
func Failed(what string, err error) tern.Element {
	p := Explain(err)
	head := p.Title
	if p.Kind == ProblemOther {
		head = "Couldn’t load " + what
	}
	kids := []tern.Element{ui.Text{Common: ui.Common{Key: "fix"}, Wrap: ui.WrapWord, Text: p.Fix}}
	if err != nil && p.Kind != ProblemOther {
		kids = append(kids, ui.Text{Common: ui.Common{Key: "raw", Role: RoleCaption}, Wrap: ui.WrapWord, Text: err.Error()})
	}
	return ui.Card{Common: ui.Common{Key: "error", Tone: ui.ToneError}, Head: ui.T(head), Children: kids}
}

// Empty is the designed empty state: what is missing and why.
func Empty(title, text string) tern.Element {
	return ui.Empty{Variant: ui.EmptyCenter, Title: ui.T(title), Text: ui.T(text)}
}

// IssueCols returns the issue table columns for a density (see IssueColumns).
func IssueCols(d app.Density) []ui.Column {
	v := VariantNormal
	switch d {
	case app.Compact:
		v = VariantCompact
	case app.Wide:
		v = VariantWide
	}
	return IssueColumns(v, false)
}

// IssueColumns are the web list's columns for an issue table (ui.Table role RoleIssues): priority glyph,
// id, title led by the status glyph, [status name when no group header carries it], labels, project,
// due date and the assignee avatar last. Lower priority hides first when narrow. The theme draws the
// first column's dot as the priority bars, title dots as status glyphs and the last column's badge as
// an avatar, so keep that order.
func IssueColumns(v Variant, grouped bool) []ui.Column {
	prio := ui.Column{ID: "prio", Priority: 6}
	id := ui.Column{ID: "id", Head: ui.T("ID"), Priority: 8}
	title := ui.Column{ID: "title", Head: ui.T("Title"), Grow: 1, Priority: 9}
	who := ui.Column{ID: "who", Align: ui.AlignEnd, Priority: 5}
	due := ui.Column{ID: "due", Head: ui.T("Due"), Align: ui.AlignEnd, Priority: 4}
	switch v {
	case VariantCompact:
		return []ui.Column{prio, id, title, who}
	case VariantMaster:
		return []ui.Column{prio, id, title, due, who}
	}
	cols := []ui.Column{prio, id, title}
	if !grouped {
		cols = append(cols, ui.Column{ID: "status", Head: ui.T("Status"), Priority: 7})
	}
	return append(cols, ui.Column{ID: "labels", Head: ui.T("Labels"), Priority: 2},
		ui.Column{ID: "project", Head: ui.T("Project"), Priority: 3}, due, who)
}

// labelTone approximates a label's palette slot with a tone, for table cells (which cannot hold chips).
func labelTone(hex string) ui.Tone {
	switch PaletteSlot(hex) {
	case "red", "pink":
		return ui.ToneError
	case "orange":
		return ui.ToneUser
	case "yellow":
		return ui.ToneWarning
	case "green", "teal":
		return ui.ToneSuccess
	case "blue":
		return ui.ToneInfo
	case "indigo", "purple":
		return ui.TonePending
	}
	return ui.ToneNeutral
}

// IssueRow builds one table row with a cell for every IssueColumns id (plus "age", updated). running
// marks a live agent run (the title's dot becomes the brand "working" glyph).
func IssueRow(q *query.Context, is *domain.Issue, now time.Time, running bool) ui.TableRow {
	dot := StatusDot(is.Category())
	if running {
		dot = ui.ToneAccent
	}
	proj := ""
	if p := q.Projects[is.Project()]; p != nil {
		proj = p.Title
	}
	cells := map[string]ui.Cell{
		"prio":   ui.TextCell{Text: ui.T(""), Dot: PriorityDot(is.Priority), Title: PriorityName(is.Priority)},
		"id":     ui.TextCell{Text: ui.Spans(Muted(is.Identifier))},
		"title":  ui.TextCell{Text: ui.T(is.Title), Dot: dot, Title: StatusName(q, is)},
		"status": ui.TextCell{Text: ui.Spans(Muted(StatusName(q, is)))},
		"age":    ui.TextCell{Text: ui.Spans(Muted(Ago(is.UpdatedAt.Time, now)))},
		"who":    ui.TextCell{Text: ui.T("")},
		"due":    ui.TextCell{Text: ui.T("")},
		"labels": ui.TextCell{Text: ui.T("")},
	}
	if proj != "" {
		cells["project"] = ui.TextCell{Text: ui.Spans(Muted(proj)), Icon: ui.IconFolder, Title: proj}
	} else {
		cells["project"] = ui.TextCell{Text: ui.T("")}
	}
	if typ, id := is.Assignee(); typ != "" {
		name := q.ActorName(typ, id)
		cells["who"] = ui.BadgeCell{Text: Initials(name), Title: name}
	}
	if !is.DueDate.IsZero() {
		cells["due"] = ui.TextCell{Text: ui.Spans(Muted(is.DueDate.Format("Jan 2")))}
	}
	if ls := IssueLabels(is); len(ls) > 0 {
		cells["labels"] = ui.BadgeCell{Text: ls[0].Name, Tone: labelTone(ls[0].Color), Title: labelNames(ls)}
	}
	return ui.TableRow{ID: is.Identifier, Cells: cells}
}

func labelNames(ls []domain.Label) string {
	names := make([]string, len(ls))
	for i, l := range ls {
		names[i] = l.Name
	}
	return strings.Join(names, ", ")
}

// AssigneeName is the assignee's display name or "unassigned".
func AssigneeName(q *query.Context, is *domain.Issue) string {
	typ, id := is.Assignee()
	if typ == "" {
		return "unassigned"
	}
	return q.ActorName(typ, id)
}

// Move returns the new cursor index after moving by delta within n items.
func Move(idx, n, delta int) int {
	if n == 0 {
		return 0
	}
	idx += delta
	if idx < 0 {
		return 0
	}
	if idx >= n {
		return n - 1
	}
	return idx
}

// Page returns the visible window [lo,hi) of n items around cursor for a list that shows at most size rows.
func Page(cursor, n, size int) (lo, hi int) {
	if size <= 0 || n <= size {
		return 0, n
	}
	lo = cursor - size/2
	if lo < 0 {
		lo = 0
	}
	hi = lo + size
	if hi > n {
		hi = n
		lo = hi - size
	}
	return lo, hi
}

// ItemKey returns the key a list/table item was given from a select/activate event: Tern reports
// Item as "<listNodeID>.<key>", so strip the list's id prefix (keys may themselves contain dots, so this
// is a prefix trim, not a last-segment split). It is a no-op when Item carries no such prefix.
func ItemKey(listID, item string) string { return strings.TrimPrefix(item, listID+".") }
