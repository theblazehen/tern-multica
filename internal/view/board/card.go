package board

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/stencil-hq/tern-sdk/go/tern"
	"github.com/stencil-hq/tern-sdk/go/tern/el"
	"github.com/stencil-hq/tern-sdk/go/tern/ui"

	"github.com/theblazehen/tern-multica/internal/app"
	"github.com/theblazehen/tern-multica/internal/domain"
	"github.com/theblazehen/tern-multica/internal/kit"
)

// Card roles (styled by boardCSS, style.go).
const (
	roleCardTitle = "mc.card.title" // 2-line medium title
	roleCardDesc  = "mc.card.desc"  // 1-line description preview
	roleCardTop   = "mc.card.top"   // priority, id, marks | agent activity
	roleCardChips = "mc.card.chips" // custom status, project, labels, PRs, properties
	roleCardFoot  = "mc.card.foot"  // assignee | dates, progress, age
	roleCardWho   = "mc.card.who"   // assignee name
	roleCardRun   = "mc.card.run"   // the live-run indicator
	roleCardAge   = "mc.card.age"   // time in column
)

// card is one issue card in the web's anatomy (board-card.tsx): priority + id + blocked/duplicate marks
// with the agent activity on the right; the title on up to two lines; a chip row (custom status,
// project, labels, PRs, custom properties); then the assignee on the left and start/due dates, sub-issue
// progress and the time in this column on the right.
func (v *View) card(c *app.Ctx, r *rctx, is *domain.Issue, at Cursor, sel bool, cat string) tern.Element {
	moving := v.mv != nil && v.mv.id == is.ID
	_, running := r.running[is.ID]
	kids := []tern.Element{v.cardTop(r, is, running)}
	kids = append(kids, ui.Text{Common: ui.Common{Key: "title", Role: roleCardTitle, Title: is.Title}, Text: is.Title, Lines: 2, Truncate: ui.TruncateEnd})
	if v.props["description"] {
		if d := strings.Join(strings.Fields(is.Desc()), " "); d != "" {
			kids = append(kids, ui.Text{Common: ui.Common{Key: "desc", Role: roleCardDesc}, Text: kit.Trunc(d, 240), Lines: 1, Truncate: ui.TruncateEnd})
		}
	}
	if chips := v.cardChips(r, is); len(chips) > 0 {
		kids = append(kids, ui.Row{Common: ui.Common{Key: "chips", Role: roleCardChips}, Gap: ui.GapXS, Align: ui.AlignCenter, Wrap: true, Children: chips})
	}
	kids = append(kids, v.cardFoot(c, r, is, cat, running))

	common := ui.Common{Key: is.Identifier, Role: kit.RoleCard, MotionKey: is.ID, Drop: "drop",
		OnClick:    func(*tern.Action) { v.setCursor(at); c.Redraw() },
		OnDblClick: func(*tern.Action) { v.setCursor(at); v.openPeek(c, is); c.Redraw() },
		OnAction: map[string]func(*tern.Action){"drop": func(a *tern.Action) {
			slot := at.Row
			if s, _ := a.Value.(string); s == "after" {
				slot++
			}
			v.pointerDrop(c, a.Item, at.Lane, at.Col, slot)
			c.Redraw()
		}},
	}
	switch {
	case moving:
		common.Mark = ui.MarkDrop
	case v.peek && v.selID == is.ID:
		common.Mark = markPeek
	case sel:
		common.Mark = kit.MarkSel
	}
	return ui.Card{Common: common, Children: kids}
}

// markPeek is the card open in the peek drawer (the web's brand ring).
const markPeek ui.Mark = "peek"

// cardTop is line 1: [status glyph when the columns are not statuses] priority, id, blocked and duplicate
// marks; the agent's activity at the end.
func (v *View) cardTop(r *rctx, is *domain.Issue, running bool) tern.Element {
	var kids []tern.Element
	if v.grouping != "status" {
		kids = append(kids, kit.IssueStatusIcon(r.q, is, ui.SizeSM, running))
	}
	if v.props["priority"] {
		kids = append(kids, kit.PriorityIcon(is.Priority, ui.SizeSM))
	}
	kids = append(kids, ui.Text{Common: ui.Common{Key: "id", Role: kit.RoleCaption}, Text: is.Identifier, Lines: 1})
	if n := openBlockers(is); n > 0 {
		var names []string
		for _, b := range is.BlockedBy {
			if !b.Closed {
				names = append(names, b.Identifier+" "+b.Title)
			}
		}
		kids = append(kids, ui.Row{Common: ui.Common{Key: "blk", Role: "mc.card.blocked", Title: "Blocked by " + strings.Join(names, ", ")}, Gap: ui.GapXS, Align: ui.AlignCenter, Children: []tern.Element{
			ui.Icon{Common: ui.Common{Key: "i"}, Name: "slash-circle"},
			ui.Text{Common: ui.Common{Key: "n"}, Text: strconv.Itoa(n)},
		}})
	}
	if is.DuplicateOf != nil {
		kids = append(kids, el.Span{Common: ui.Common{Key: "dup", Title: "Duplicate of " + is.DuplicateOf.Identifier + " " + is.DuplicateOf.Title}, Class: "mc-chip", Text: "Dup of " + is.DuplicateOf.Identifier})
	}
	kids = append(kids, ui.Row{Common: ui.Common{Key: "sp", Grow: 1}})
	if t, ok := r.running[is.ID]; ok {
		agent := r.q.ActorName(domain.ActorAgent, t.AgentID)
		if t.Status == domain.TaskRunning && !t.StartedAt.IsZero() {
			kids = append(kids, ui.Row{Common: ui.Common{Key: "run", Role: roleCardRun, Title: agent + " is working on it"}, Gap: ui.GapXS, Align: ui.AlignCenter, Children: []tern.Element{
				ui.Spinner{Common: ui.Common{Key: "sp", Tone: ui.ToneAccent}, Style: ui.SpinnerOrbit},
				ui.Elapsed{Common: ui.Common{Key: "el"}, Age: float64(r.now.Sub(t.StartedAt.Time).Milliseconds())},
			}})
		} else {
			kids = append(kids, ui.Text{Common: ui.Common{Key: "run", Role: roleCardRun + ".queued", Title: agent}, Text: kit.Humanize(t.Status), Lines: 1})
		}
	}
	return ui.Row{Common: ui.Common{Key: "top", Role: roleCardTop}, Gap: ui.GapXS, Align: ui.AlignCenter, Children: kids}
}

func openBlockers(is *domain.Issue) int {
	n := 0
	for _, b := range is.BlockedBy {
		if !b.Closed {
			n++
		}
	}
	return n
}

// cardChips is the chip row: a custom status (the column names a built-in one), the project (not in a
// project lane), labels (2 + "+N"), pull requests (2 + "+N") and the custom properties shown.
func (v *View) cardChips(r *rctx, is *domain.Issue) []tern.Element {
	var out []tern.Element
	if v.grouping == "status" && !builtin(is.Status) {
		out = append(out, kit.Chip(r.q.StatusName(is.Status), ""))
	}
	if v.props["project"] && v.swim != SwimProject {
		if p := r.q.Projects[is.Project()]; p != nil && !(v.grouping == "project") {
			out = append(out, kit.ProjectChip(p.Title))
		}
	}
	if v.props["labels"] {
		out = append(out, kit.LabelChips(kit.IssueLabels(is), 2)...)
	}
	if v.props["pullRequests"] {
		prs := r.prs[is.ID]
		for i, p := range prs {
			if i == 2 {
				out = append(out, kit.Chip(fmt.Sprintf("+%d", len(prs)-2), ""))
				break
			}
			out = append(out, prChip(p))
		}
	}
	for _, pid := range v.propIDs {
		if def := r.q.Properties[pid]; def != nil {
			if raw, ok := is.Properties[pid]; ok {
				out = append(out, kit.Chip(def.Name+": "+propText(def, raw), ""))
			}
		}
	}
	return out
}

// prChip is a pull-request chip: the PR glyph tinted by its state (open brand, merged green, closed
// muted, failing checks red) and "#123".
func prChip(p domain.PullRequest) tern.Element {
	state := prState(p)
	return el.Span{Common: ui.Common{Key: "pr" + strconv.Itoa(p.Number), Title: fmt.Sprintf("%s/%s#%d %s (%s)", p.RepoOwner, p.RepoName, p.Number, p.Title, state)},
		Class: "mc-chip", Attrs: map[string]any{"data-pr": state},
		Children: []tern.Element{ui.Icon{Name: "pull"}, el.Span{Class: "mc-chip-t", Text: "#" + strconv.Itoa(p.Number)}}}
}

// prState is the chip state of a pull request.
func prState(p domain.PullRequest) string {
	switch {
	case !p.MergedAt.IsZero() || p.State == "merged":
		return "merged"
	case p.State == "closed":
		return "closed"
	case p.ChecksConclusion != nil && *p.ChecksConclusion == "failed":
		return "failing"
	case p.State == "draft":
		return "draft"
	}
	return "open"
}

// cardFoot is the meta row: assignee avatar + name; start, due, sub-issue progress and the age.
func (v *View) cardFoot(c *app.Ctx, r *rctx, is *domain.Issue, cat string, running bool) tern.Element {
	var kids []tern.Element
	if typ, id := is.Assignee(); typ != "" && v.props["assignee"] && v.grouping != "assignee" && v.swim != SwimAssignee {
		name := r.q.ActorName(typ, id)
		a := kit.Actor{Name: name, Kind: typ}
		if running {
			a.Presence = ui.ToneSuccess
		}
		kids = append(kids, ui.Row{Common: ui.Common{Key: "who", Grow: 1, Basis: ui.BasisFrac(0)}, Gap: ui.GapXS, Align: ui.AlignCenter, Children: []tern.Element{
			kit.AvatarOf(a, ui.SizeSM),
			ui.Text{Common: ui.Common{Key: "n", Role: roleCardWho}, Text: name, Lines: 1, Truncate: ui.TruncateEnd},
		}})
	} else {
		kids = append(kids, ui.Row{Common: ui.Common{Key: "who", Grow: 1}})
	}
	if v.props["startDate"] && !is.StartDate.IsZero() {
		kids = append(kids, ui.Text{Common: ui.Common{Key: "start", Role: kit.RoleCaption, Title: "Starts " + is.StartDate.Format("Mon 2006-01-02")}, Text: "▷ " + is.StartDate.Format("Jan 2"), Lines: 1})
	}
	if v.props["dueDate"] && !is.DueDate.IsZero() {
		kids = append(kids, kit.DueText(is.DueDate.Time, r.now))
	}
	if p, ok := r.progress[is.ID]; ok && v.props["childProgress"] && p.Total > 0 {
		kids = append(kids, ui.Row{Common: ui.Common{Key: "kids", Title: fmt.Sprintf("%d of %d sub-issues done", p.Done, p.Total)}, Gap: ui.GapXS, Align: ui.AlignCenter, Children: []tern.Element{
			progressRing(p.Done, p.Total),
			ui.Text{Common: ui.Common{Key: "n", Role: kit.RoleMicro}, Text: fmt.Sprintf("%d/%d", p.Done, p.Total), Lines: 1},
		}})
	}
	since, exact := v.age(c, is, cat)
	d := r.now.Sub(since)
	age := kit.Span(d)
	if !exact {
		age = "~" + age
	}
	style := "muted"
	if t := AgeTone(cat, d); t != ui.ToneMuted {
		style = kit.ToneStyle(t)
	}
	kids = append(kids, ui.Text{Common: ui.Common{Key: "age", Role: roleCardAge, Title: ageTitle(exact)}, Spans: []ui.Span{kit.Sp(age, style)}, Lines: 1})
	return ui.Row{Common: ui.Common{Key: "foot", Role: roleCardFoot}, Gap: ui.GapSM, Align: ui.AlignCenter, Children: kids}
}

// progressRing is the web's sub-issue ProgressRing as a CSS glyph: a ring filled by quarters, a green
// disc with a check when every child is done.
func progressRing(done, total int) tern.Element {
	return el.Span{Class: "pb-ring", Attrs: map[string]any{"data-q": ringQuarter(done, total)}}
}

// ringQuarter quantizes progress to the glyph: "0".."3" quarters filled (rounded down, at least one once
// anything is done), "4" complete.
func ringQuarter(done, total int) string {
	switch {
	case total <= 0 || done <= 0:
		return "0"
	case done >= total:
		return "4"
	}
	return strconv.Itoa(max(1, min(3, done*4/total)))
}

func ageTitle(exact bool) string {
	if exact {
		return "Time in this column (from the issue timeline)"
	}
	return "~ since the last activity: the timeline does not show when it entered this column"
}
