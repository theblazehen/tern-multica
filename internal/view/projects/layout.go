package projects

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/stencil-hq/tern-sdk/go/tern"
	"github.com/stencil-hq/tern-sdk/go/tern/el"
	"github.com/stencil-hq/tern-sdk/go/tern/ui"

	"github.com/theblazehen/tern-multica/internal/app"
	"github.com/theblazehen/tern-multica/internal/domain"
)

// The projects list is the web's collection grid (projects-page.tsx:602-760 on collection-list.tsx): a
// caption-muted header and 32 px composite rows (kit.RoleRow) of fixed-width cells, so every row lines up
// with the header without a stock table (whose rows Tern pins at 24 px). Which cells a row carries depends on
// the room it has: tiers by density, then the lowest-priority cells drop while the title would get squeezed.

// Column ids.
const (
	colStatus   = "status"
	colPriority = "priority"
	colProgress = "progress"
	colLead     = "lead"
	colStart    = "start"
	colDue      = "due"
	colActivity = "activity"
	colIssues   = "issues"
	colArchived = "archived"
)

// column is one fixed-width cell of a list row (the title cell grows and is not a column).
type column struct {
	ID   string
	Head string
	W    float64 // width in character cells (ui.Ch: Tern bounds take cells, lines or fractions, not px)
	End  bool    // right-aligned (numbers, times)
	Sort string  // sort field a click on the head applies ("" = not sortable)
	Keep int     // drop order: the lowest goes first when the row is short of room
}

// tier is how much a row shows: the web row trimmed to the room it has.
type tier int

const (
	tierCompact tier = iota // ~430 px beside the agent: glyph, title, progress, lead avatar
	tierNormal              // ~865 px: + status, priority glyph, due, last activity
	tierWide                // a monitor: + priority label, lead name, start, done/scope, issue count
)

// Geometry in character cells (Size.Cols units; a cell is 7-8 px).
const (
	rowPad   = 3    // mc.row padding, 12 px each side
	cellGap  = 1.5  // the 12 px gap between cells (list sheet)
	glyphW   = 2    // the project glyph before the title
	titleMin = 24   // the title never gets less than this before a column drops
	sideW    = 40.0 // the selected project's properties column beside the list (web panel 320 px)
	pagePad  = 2    // slack for the page's own padding and the scrollbar
)

// tierFor picks the row tier for a list width in cells: the density's tier, down a step when the list is
// too narrow for it (a Wide pane with the side panel, a Normal strip).
func tierFor(d app.Density, width float64) tier {
	switch {
	case d == app.Compact || width < 70:
		return tierCompact
	case d == app.Wide && width >= 125:
		return tierWide
	}
	return tierNormal
}

// listColumns are the row's cells for a tier and list width (cells), in display order. The archived scope
// adds when each project was archived. Columns drop lowest Keep first until the title keeps titleMin.
func listColumns(t tier, width float64, archived bool) []column {
	var cols []column
	switch t {
	case tierCompact:
		cols = []column{
			{ID: colProgress, Head: "Progress", W: 9.5, Sort: "progress", Keep: 9},
			{ID: colLead, Head: "", W: 2.5, Keep: 6},
		}
	case tierNormal:
		cols = []column{
			{ID: colStatus, Head: "Status", W: 13, Sort: "status", Keep: 8},
			{ID: colPriority, Head: "Priority", W: 7, Sort: "priority", Keep: 5},
			{ID: colProgress, Head: "Progress", W: 12, Sort: "progress", Keep: 9},
			{ID: colLead, Head: "Lead", W: 4.5, Keep: 6},
			{ID: colDue, Head: "Due", W: 7, Sort: "due_date", Keep: 4},
			{ID: colActivity, Head: "Activity", W: 8, End: true, Sort: "last_activity", Keep: 3},
		}
	default:
		cols = []column{
			{ID: colStatus, Head: "Status", W: 14, Sort: "status", Keep: 8},
			{ID: colPriority, Head: "Priority", W: 13, Sort: "priority", Keep: 5},
			{ID: colProgress, Head: "Progress", W: 18, Sort: "progress", Keep: 9},
			{ID: colLead, Head: "Lead", W: 17, Keep: 6},
			{ID: colStart, Head: "Start", W: 8, Sort: "start_date", Keep: 2},
			{ID: colDue, Head: "Due", W: 8, Sort: "due_date", Keep: 4},
			{ID: colActivity, Head: "Last activity", W: 11, End: true, Sort: "last_activity", Keep: 3},
			{ID: colIssues, Head: "Issues", W: 6, End: true, Keep: 1},
		}
	}
	if archived {
		cols = append(cols, column{ID: colArchived, Head: "Archived", W: 8, End: true, Keep: 7})
	}
	room := width - rowPad - glyphW - cellGap - titleMin
	for len(cols) > 1 && colsW(cols) > room {
		drop := 0
		for i, c := range cols {
			if c.Keep < cols[drop].Keep {
				drop = i
			}
		}
		cols = append(cols[:drop:drop], cols[drop+1:]...)
	}
	return cols
}

// colsW is the width the columns take with their gaps, in cells.
func colsW(cols []column) float64 {
	n := 0.0
	for _, c := range cols {
		n += c.W + cellGap
	}
	return n
}

// listWidth is the list's width in cells for a pane size; side subtracts the properties column.
func listWidth(sz app.Size, side bool) float64 {
	w := float64(sz.Cols) - pagePad
	if side {
		w -= sideW + 2
	}
	return max(w, 24)
}

// sideBeside reports whether the selected project's panel sits beside the list (Wide with room) rather than
// under it (Normal) or nowhere (Compact: enter drills in).
func sideBeside(sz app.Size) bool {
	return sz.Density == app.Wide && sz.Cols >= 120
}

// rowBudget is how many 32 px rows fit in lines of the pane (Tern lines are ~17 px), at least min.
func rowBudget(lines, minRows int) int {
	return max(lines/2, minRows)
}

// pctText is the list's progress figure: "42%", or "—" when the project has no issues (the web's empty
// value: there is nothing to measure).
func pctText(pr domain.ProjectProgress) string {
	if pr.Scope <= 0 {
		return "—"
	}
	return fmt.Sprintf("%d%%", percent(pr))
}

// percent is the progress percent: the server's when it sent scope, else completed/scope, within 0-100.
func percent(pr domain.ProjectProgress) int {
	if pr.Scope <= 0 {
		return 0
	}
	p := pr.Percent
	if p == 0 && pr.Completed > 0 {
		p = pr.Completed * 100 / pr.Scope
	}
	return min(max(p, 0), 100)
}

// doneText is "done/scope" ("" without scope).
func doneText(pr domain.ProjectProgress) string {
	if pr.Scope <= 0 {
		return ""
	}
	return fmt.Sprintf("%d/%d", pr.Completed, pr.Scope)
}

// barStep quantizes a percent to the mini bar's 5% steps: anything started shows at least one step and
// anything unfinished stops a step short of full, so 1% and 99% never read as 0% and 100%.
func barStep(pct int) int {
	switch {
	case pct <= 0:
		return 0
	case pct >= 100:
		return 100
	}
	s := (pct + 2) / 5 * 5
	return min(max(s, 5), 95)
}

// progressBar is the mini bar (span.pj-bar[data-v][data-z]): an info-blue fill on a muted track. size "s"
// is the compact 28 px bar, "" 44 px, "l" the side panel's full-width bar.
func progressBar(pr domain.ProjectProgress, size string) tern.Element {
	attrs := map[string]any{"data-v": barStep(percent(pr))}
	if size != "" {
		attrs["data-z"] = size
	}
	if pr.Scope > 0 && pr.Completed >= pr.Scope {
		attrs["data-done"] = true
	}
	return el.Span{Common: ui.Common{Title: progressTitle(pr)}, Class: "pj-bar", Attrs: attrs}
}

// progressTitle is the bar's tooltip: "42% · 5 of 12 done, 3 started".
func progressTitle(pr domain.ProjectProgress) string {
	if pr.Scope <= 0 {
		return "No issues yet"
	}
	s := fmt.Sprintf("%d%% · %d of %d done", percent(pr), pr.Completed, pr.Scope)
	if pr.Started > 0 {
		s += fmt.Sprintf(", %d started", pr.Started)
	}
	return s
}

// statusChip is the project status as the web's badge, quieted: a 6 px dot in the status hue (in progress
// yellow, completed blue, cancelled red, planned a hollow ring, paused muted) and the label on a soft fill
// (span.pj-st[data-s]).
func statusChip(s string) tern.Element {
	return el.Span{Common: ui.Common{Title: "Status: " + StatusLabel(s)}, Class: "pj-st", Attrs: map[string]any{"data-s": s}, Text: StatusLabel(s)}
}

// projectGlyph is the project's icon: its emoji when it has one (the web's ProjectIcon), else a folder.
// tile draws the detail page's 40 px rounded tile.
func projectGlyph(p *domain.Project, tile bool) tern.Element {
	class := "pj-ico"
	if tile {
		class = "pj-tile"
	}
	if icon := strings.TrimSpace(deref(p.Icon)); icon != "" && utf8.RuneCountInString(icon) <= 4 {
		return el.Span{Class: class, Text: icon}
	}
	return el.Span{Class: class, Children: []tern.Element{ui.Icon{Name: "folder"}}}
}

// statusTone is a project status's tone in the web's hues (PROJECT_STATUS_CONFIG): pickers and badges.
func statusTone(s string) ui.Tone {
	switch s {
	case domain.ProjectInProgress:
		return ui.ToneWarning
	case domain.ProjectCompleted:
		return ui.ToneInfo
	case domain.ProjectCancelled:
		return ui.ToneError
	}
	return ui.ToneMuted
}

// Roles of this package's nodes (styled by sheet below).
const (
	roleList   = "mc.pj.list"   // ui.Col of header + rows
	roleCols   = "mc.pj.cols"   // the header row
	roleHC     = "mc.pj.hc"     // one header cell
	roleCell   = "mc.pj.cell"   // one fixed-width row cell
	roleName   = "mc.pj.name"   // the title text (medium weight)
	roleSide   = "mc.pj.side"   // the properties column beside the list (Wide)
	roleCard   = "mc.pj.card"   // the selected project's card under the list (Normal)
	roleMd     = "mc.pj.md"     // description markdown, web prose
	roleAct    = "mc.pj.act"    // one activity row
	roleAct2   = "mc.pj.act2"   // one two-line activity entry (Compact)
	roleDay    = "mc.pj.day"    // an activity day heading
	roleNote   = "mc.pj.note"   // the forecast caption under the chart
	roleSearch = "mc.pj.search" // the head's search field box
	roleCrumb  = "mc.pj.crumb"  // the detail breadcrumb segment
	roleTitle  = "mc.pj.title"  // the detail title block
)

func init() { app.RegisterStyle("50-projects", sheet()) }

// sheet is the view's stylesheet: tokens only (var(--mc-*) from internal/theme), so light and dark follow.
func sheet() string {
	var b strings.Builder
	b.WriteString(sheetCSS)
	for v := 5; v <= 100; v += 5 {
		fmt.Fprintf(&b, ".pj-bar[data-v='%d'] { --v: %d%%; }\n", v, v)
	}
	return b.String()
}

const sheetCSS = `
.sf-col[data-role='mc.pj.list'] .sf-row[data-role='mc.row'] { gap: 12px; }
.sf-row[data-role='mc.pj.cols'] { gap: 12px; min-height: 30px; padding: 0 12px; box-shadow: inset 0 -1px 0 var(--mc-line-soft); margin-bottom: 2px; }
.sf-row[data-role='mc.pj.cols'] .sf-text { font-size: 12px; line-height: 16px; color: var(--mc-muted); white-space: nowrap; }
.sf-row[data-role='mc.pj.hc'] { min-height: 22px; border-radius: 4px; }
.sf-row[data-role='mc.pj.hc'].sf-act:hover .sf-text { color: var(--mc-fg); }
.sf-row[data-role='mc.pj.hc'][data-mark='on'] .sf-text { color: var(--mc-fg); }
.sf-row[data-role='mc.pj.cell'] { flex: none; min-width: 0; overflow: hidden; gap: 6px; }
.sf-row[data-role='mc.pj.cell'] > .sf-text { white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.pj-void { display: inline-block; flex: none; width: 1px; height: 1px; }
.sf-text[data-role='mc.pj.name'] { font-weight: 500; }

.pj-ico { display: inline-flex; flex: none; align-items: center; justify-content: center; width: 16px; height: 16px; font-size: 13px; line-height: 16px; }
.pj-ico .sf-icon, .pj-ico .sf-icon .ico { width: 15px; height: 15px; color: var(--mc-muted); }
.pj-tile { display: inline-flex; flex: none; align-items: center; justify-content: center; width: 40px; height: 40px; border-radius: 10px; font-size: 22px; line-height: 40px; background: rgb(from var(--mc-mutedbg) r g b / 55%); box-shadow: inset 0 0 0 1px var(--mc-line); }
.pj-tile .sf-icon, .pj-tile .sf-icon .ico { width: 20px; height: 20px; color: var(--mc-muted); }

.pj-st { display: inline-flex; flex: none; align-items: center; gap: 6px; height: 20px; padding: 0 8px 0 7px; border-radius: 6px; font: 500 11.5px/20px var(--sans); white-space: nowrap; color: var(--mc-fg2); background: var(--mc-mutedbg); --c: var(--mc-muted); }
.pj-st::before { content: ''; flex: none; width: 6px; height: 6px; box-sizing: border-box; border-radius: 50%; background: var(--c); }
.pj-st[data-s='in_progress'] { --c: var(--mc-warning); background: rgb(from var(--mc-warning) r g b / 13%); }
.pj-st[data-s='completed'] { --c: var(--mc-info); background: rgb(from var(--mc-info) r g b / 11%); }
.pj-st[data-s='cancelled'] { --c: var(--mc-danger); color: var(--mc-muted); }
.pj-st[data-s='planned']::before { background: transparent; border: 1.5px solid var(--mc-muted); }
.pj-st[data-s='paused'] { color: var(--mc-muted); }
.pj-st[data-plain] { height: auto; padding: 0; gap: 8px; font: 400 13px/18px var(--sans); color: var(--mc-fg); background: transparent; }

.pj-bar { display: inline-block; flex: none; width: 44px; height: 4px; border-radius: 2px; --v: 0%; --f: var(--mc-info);
  background: linear-gradient(var(--f), var(--f)) 0 0 / var(--v) 100% no-repeat, rgb(from var(--mc-muted) r g b / 22%); }
.pj-bar[data-z='s'] { width: 28px; }
.pj-bar[data-z='l'] { flex: 1 1 auto; width: auto; min-width: 60px; height: 6px; border-radius: 3px; }

.sf-col[data-role='mc.pj.side'] { padding: 2px 0 0 16px; box-shadow: inset 1px 0 0 var(--mc-line); }
.sf-col[data-role='mc.pj.card'] { padding: 14px 16px; border-radius: 12px; background: var(--mc-surface); box-shadow: inset 0 0 0 1px var(--mc-line), var(--mc-shadow); }

.sf-md[data-role='mc.pj.md'] .md { font-size: 14px; line-height: 22px; color: var(--mc-fg); }
.sf-md[data-role='mc.pj.md'] .md table { max-width: 100%; font-size: 13px; line-height: 19px; }
.sf-md[data-role='mc.pj.md'] .md td, .sf-md[data-role='mc.pj.md'] .md th { overflow-wrap: anywhere; }
.sf-md[data-role='mc.pj.md'] .md td code { white-space: normal; overflow-wrap: anywhere; }
.sf-md[data-role='mc.pj.md'] .md pre { max-width: 100%; overflow-x: auto; }

.sf-row[data-role='mc.pj.act'] { min-height: 32px; padding: 0 10px; gap: 8px; border-radius: 6px; transition: background-color 150ms ease; }
.sf-row[data-role='mc.pj.act'].sf-act:hover { background: var(--mc-hover); }
.sf-col[data-role='mc.pj.act2'] { padding: 6px 10px; gap: 2px; border-radius: 6px; transition: background-color 150ms ease; }
.sf-col[data-role='mc.pj.act2'].sf-act:hover { background: var(--mc-hover); }
.sf-row[data-role='mc.pj.act2.issue'] { padding-left: 28px; min-height: 20px; }
.sf-row[data-role='mc.pj.day'] { min-height: 36px; padding: 0 10px 4px; align-items: flex-end; }
.sf-row[data-role='mc.pj.day'] .sf-text { font: 600 12px/16px var(--sans); color: var(--mc-muted); }

.sf-row[data-role='mc.pj.crumb'] { min-height: 32px; gap: 6px; }
.sf-row[data-role='mc.pj.title'] { gap: 12px; padding: 6px 0 2px; }
.sf-row[data-role='mc.pj.note'] { padding-top: 6px; }
.sf-row[data-role='mc.pj.search'] > * { flex: 1 1 auto; min-width: 0; }

@media (prefers-reduced-motion: reduce) { .sf-row[data-role='mc.pj.act'], .sf-col[data-role='mc.pj.act2'] { transition: none; } }
`
