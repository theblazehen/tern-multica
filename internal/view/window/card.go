package window

// The pinned ticket as one web-style card (status glyph, identifier, title, time in status, progress,
// blockers, checklist, latest comment, latest run read-only), drawn full size by the view and condensed
// by Summary for the shells' always-visible dock.

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/stencil-hq/tern-sdk/go/tern"
	"github.com/stencil-hq/tern-sdk/go/tern/el"
	"github.com/stencil-hq/tern-sdk/go/tern/ui"

	"github.com/theblazehen/tern-multica/internal/app"
	"github.com/theblazehen/tern-multica/internal/domain"
	"github.com/theblazehen/tern-multica/internal/kit"
)

func init() { app.RegisterStyle("50-window", windowCSS) }

// windowCSS styles the card (roles mc.win.*) in the theme's tokens: the web's surface card (radius 12,
// hairline, soft shadow), hairlines between its blocks, quiet captions.
const windowCSS = `
.sf-col[data-role='mc.win.card'] { padding: 14px 16px; border-radius: 12px; background: var(--mc-surface); box-shadow: inset 0 0 0 1px var(--mc-line), var(--mc-shadow); }
.sf-col[data-role='mc.win.card'][data-mark='dock'] { padding: 10px 12px; }
.sf-col[data-role='mc.win.block'] { padding-top: 10px; box-shadow: inset 0 1px 0 var(--mc-line-soft); }
.sf-text[data-role='mc.win.blockhead'] { font: 600 11.5px/16px var(--sans); color: var(--mc-muted); letter-spacing: 0.01em; }
.sf-text[data-role='mc.win.ident'] { font: 500 12.5px/16px var(--sans); color: var(--mc-fg); font-variant-numeric: tabular-nums; }
.sf-text[data-role='mc.win.age'] { font-size: 12.5px; line-height: 18px; color: var(--mc-muted); }
.sf-text[data-role='mc.win.age'] .sf-t-strong { font-weight: 600; font-variant-numeric: tabular-nums; }
.sf-text[data-role='mc.win.gist'] { font-size: 13.5px; line-height: 21px; color: var(--mc-fg2); }
.sf-text[data-role='mc.win.body'] { font-size: 13px; line-height: 20px; color: var(--mc-fg2); }
.sf-row[data-role='mc.win.line'] { min-height: 24px; }
.sf-row[data-role='mc.win.line'] > .sf-text[data-role='mc.caption'] { flex: none; }
.sf-row[data-role='mc.win.facts'] { row-gap: 6px; }
.sf-row[data-role='mc.win.strip'] { min-height: 28px; }
.sf-icon[data-role='mc.win.pin'], .sf-icon[data-role='mc.win.pin'] .ico { width: 14px; height: 14px; color: var(--mc-faint); }
.sf-text[data-role='mc.win.unpinned'] { font: 600 12.5px/18px var(--sans); color: var(--mc-fg); }
`

// blockText is a block heading inside the card (small, muted, semibold).
func blockText(key, text string) tern.Element {
	return ui.Text{Common: ui.Common{Key: key, Role: "mc.win.blockhead"}, Text: text, Lines: 1}
}

func caption(key, text string) tern.Element {
	return ui.Text{Common: ui.Common{Key: key, Role: kit.RoleCaption}, Text: text, Lines: 1}
}

// ago is "8d ago" / "just now".
func ago(t, now time.Time) string {
	s := kit.Ago(t, now)
	if s == "just now" || s == "—" {
		return s
	}
	return s + " ago"
}

// ticket is the pinned ticket's card. dock condenses it for Summary: title on one line, one line each
// for the latest comment and run, no gist, checklist or sub-issue list.
func (g *glance) ticket(sz app.Size, dock bool) tern.Element {
	now := g.c.Store.Now()
	is := g.is
	compact := dock || sz.Density == app.Compact

	// identity line: status glyph, identifier, live marker; the assignee at the end
	top := []tern.Element{kit.IssueStatusIcon(g.q, is, ui.SizeMD, g.running),
		ui.Text{Common: ui.Common{Key: "id", Role: "mc.win.ident"}, Text: is.Identifier, Lines: 1}}
	if g.running {
		top = append(top, el.Span{Common: ui.Common{Key: "live", Title: "An agent is working on it"}, Class: "mc-live"}, caption("working", "Working"))
	}
	who := []tern.Element{}
	if typ, id := is.Assignee(); typ != "" {
		name := g.q.ActorName(typ, id)
		who = append(who, kit.Avatar(name, typ, ui.SizeSM), caption("who", name))
	} else {
		who = append(who, caption("who", "Unassigned"))
	}
	top = append(top, ui.Row{Common: ui.Common{Key: "end", Grow: 1}, Gap: ui.GapXS, Align: ui.AlignCenter, Justify: ui.JustifyEnd, Children: who})
	kids := []tern.Element{ui.Row{Common: ui.Common{Key: "top"}, Gap: ui.GapSM, Align: ui.AlignCenter, Children: top}}

	title := ui.Text{Common: ui.Common{Key: "title", Role: kit.RoleTitle, Title: is.Title}, Text: is.Title, Lines: 2, Truncate: ui.TruncateEnd}
	if dock {
		title.Role, title.Lines = kit.RoleHeading, 1
	}
	kids = append(kids, title, g.facts(now))
	if !compact {
		if s := Summary(g.is.Desc(), 320); s != "" {
			kids = append(kids, ui.Text{Common: ui.Common{Key: "gist", Role: "mc.win.gist"}, Text: s, Lines: 3})
		}
	}
	if len(g.check) > 0 && !dock {
		d, n := Progress(g.check)
		kids = append(kids, g.block("check", fmt.Sprintf("Checklist · %d of %d", d, n), g.checklist(compact)...))
	}
	if len(g.blockers) > 0 && !dock {
		var rows []tern.Element
		for _, b := range g.blockers {
			cat := (&domain.Issue{Status: b.Status}).Category()
			rows = append(rows, ui.Row{Common: ui.Common{Key: b.ID, Role: "mc.win.line", Title: b.Identifier + " " + b.Title}, Gap: ui.GapSM, Align: ui.AlignCenter, Children: []tern.Element{
				kit.StatusIcon(cat, ui.SizeXS), caption("id", b.Identifier), grow("t", b.Title), caption("st", g.q.StatusName(b.Status))}})
		}
		kids = append(kids, g.block("blk", "Blocked by", rows...))
	}
	if d, n := ChildProgress(g.kids, g.q); n > 0 && !dock {
		open := make([]*domain.Issue, 0, n)
		for i := range g.kids {
			if c := g.q.Category(&g.kids[i]); c != "done" && c != "closed" {
				open = append(open, &g.kids[i])
			}
		}
		byWork(open)
		var rows []tern.Element
		limit := 4
		if compact {
			limit = 3
		}
		for _, k := range open[:min(len(open), limit)] {
			rows = append(rows, kit.IssueLine(g.q, k, now, kit.LineOpts{Variant: kit.VariantCompact, ShowStatus: true, Running: g.q.Running[k.ID],
				OnClick: func(*tern.Action) { g.c.Navigate("", k.Identifier) }}))
		}
		if len(open) > limit {
			rows = append(rows, caption("more", fmt.Sprintf("+%d more open", len(open)-limit)))
		}
		kids = append(kids, g.block("kids", fmt.Sprintf("Sub-issues · %d of %d done", d, n), rows...))
	}
	if len(g.comments) > 0 {
		cm := g.comments[0]
		name := g.q.ActorName(cm.AuthorType, cm.AuthorID)
		if name == "" {
			name = kit.Humanize(cm.AuthorType)
		}
		lines := 3
		if dock {
			lines = 1
		}
		body := ui.Col{Common: ui.Common{Key: "c", Grow: 1, Basis: ui.BasisFrac(0)}, Gap: ui.GapNone, Children: []tern.Element{
			ui.Text{Common: ui.Common{Key: "by"}, Spans: []ui.Span{kit.Sp(name, "strong"), kit.Muted("  " + ago(cm.CreatedAt.Time, now))}, Lines: 1},
			ui.Text{Common: ui.Common{Key: "body", Role: "mc.win.body", Title: Summary(cm.Content, 600)}, Text: Summary(cm.Content, 400), Lines: lines},
		}}
		kids = append(kids, g.block("cmt", "Latest comment", ui.Row{Common: ui.Common{Key: "row"}, Gap: ui.GapSM, Align: ui.AlignStart, Children: []tern.Element{
			kit.Avatar(name, cm.AuthorType, ui.SizeMD), body}}))
	}
	if len(g.prs) > 0 && !dock {
		var rows []tern.Element
		for _, pr := range g.prs[:min(len(g.prs), 3)] {
			rows = append(rows, prLine(pr))
		}
		kids = append(kids, g.block("prs", "Pull requests", rows...))
	}
	if g.run != nil {
		kids = append(kids, g.block("run", "Latest run · read-only", g.runLine(now, dock)))
	}
	if len(kids) == 3 && !dock {
		kids = append(kids, caption("quiet", "No description, checklist, blockers, sub-issues, comments, PRs or runs yet."))
	}
	card := ui.Col{Common: ui.Common{Key: "nowcard", Role: "mc.win.card"}, Gap: ui.GapSM, Children: kids}
	if dock {
		card.Mark = "dock"
	}
	return card
}

// block is one hairline-separated part of the card with a small heading.
func (g *glance) block(key, head string, body ...tern.Element) tern.Element {
	return ui.Col{Common: ui.Common{Key: key, Role: "mc.win.block"}, Gap: ui.GapXS, Children: append([]tern.Element{blockText("h", head)}, body...)}
}

// facts is the line under the title: time in status, sub-issue progress, checklist, blockers, the
// first PR and the due date.
func (g *glance) facts(now time.Time) tern.Element {
	cat := g.is.Category()
	age := ui.Text{Common: ui.Common{Key: "age", Role: "mc.win.age", Title: g.ageTitle()},
		Spans: []ui.Span{kit.Sp(kit.StatusName(g.q, g.is), kit.ToneStyle(kit.StatusTone(cat))), kit.Muted(" for "), kit.Sp(g.ageText(), "strong")}, Lines: 1}
	out := []tern.Element{age}
	if d, n := ChildProgress(g.kids, g.q); n > 0 {
		out = append(out, ui.Row{Common: ui.Common{Key: "kids", Title: "Sub-issues done"}, Gap: ui.GapXS, Align: ui.AlignCenter, Children: []tern.Element{kit.ProgressChip(d, n)}})
	}
	if d, n := Progress(g.check); n > 0 {
		out = append(out, kit.Chip(fmt.Sprintf("%d/%d checked", d, n), "list-checks"))
	}
	if len(g.blockers) > 0 {
		out = append(out, kit.Badge("blk", "Blocked by "+blockerIdents(g.blockers), ui.ToneError))
	} else {
		out = append(out, caption("noblk", "No blockers"))
	}
	if len(g.prs) > 0 {
		pr := g.prs[0]
		out = append(out, kit.Chip(fmt.Sprintf("#%d %s", pr.Number, pr.State), "pull"))
	}
	if !g.is.DueDate.IsZero() {
		out = append(out, kit.DueText(g.is.DueDate.Time, now))
	}
	return ui.Row{Common: ui.Common{Key: "facts", Role: "mc.win.facts"}, Gap: ui.GapMD, Align: ui.AlignCenter, Wrap: true, Children: out}
}

// ageTitle explains the time in status (exact from the timeline, or approximate from updated_at).
func (g *glance) ageTitle() string {
	if !g.age.Exact {
		return "Approximate: the last update (the timeline has no status change into this status)"
	}
	s := "Since " + g.age.Since.Local().Format("Mon Jan 2 15:04")
	if g.age.From != "" {
		s += ", from " + g.q.StatusName(g.age.From)
	}
	return s
}

// checklist shows up to 6 items around the first open one, with the web's status glyphs (done = blue
// check, the next one = in progress, the rest = an empty ring).
func (g *glance) checklist(compact bool) []tern.Element {
	first := slices.IndexFunc(g.check, func(it ChecklistItem) bool { return !it.Done })
	lo := 0
	if first > 1 {
		lo = first - 1
	}
	n := 6
	if compact {
		n = 4
	}
	hi := min(lo+n, len(g.check))
	var rows []tern.Element
	for i := lo; i < hi; i++ {
		it := g.check[i]
		cat := domain.CategoryTodo
		switch {
		case it.Done:
			cat = domain.CategoryDone
		case i == first:
			cat = domain.CategoryInProgress
		}
		t := grow("t", it.Text)
		if i == first {
			t = ui.Text{Common: ui.Common{Key: "t", Grow: 1, Basis: ui.BasisFrac(0), Title: it.Text}, Spans: []ui.Span{kit.Sp(it.Text, "strong")}, Lines: 1, Truncate: ui.TruncateEnd}
		}
		rows = append(rows, ui.Row{Common: ui.Common{Key: fmt.Sprint(i), Role: "mc.win.line"}, Gap: ui.GapSM, Align: ui.AlignCenter, Children: []tern.Element{kit.StatusIcon(cat, ui.SizeXS), t}})
	}
	if hidden := len(g.check) - (hi - lo); hidden > 0 {
		rows = append(rows, caption("more", fmt.Sprintf("%d more items", hidden)))
	}
	return rows
}

// grow is a row's main text: takes the room left, one line, cut at the end.
func grow(key, text string) tern.Element {
	return ui.Text{Common: ui.Common{Key: key, Grow: 1, Basis: ui.BasisFrac(0), Title: text}, Text: text, Lines: 1, Truncate: ui.TruncateEnd}
}

func prLine(pr domain.PullRequest) tern.Element {
	tone := ui.ToneAccent
	icon := ui.IconName("pull")
	switch pr.State {
	case "merged":
		tone, icon = ui.ToneSuccess, "merge"
	case "closed":
		tone = ui.ToneMuted
	}
	kids := []tern.Element{ui.Icon{Common: ui.Common{Key: "i", Tone: tone}, Name: icon}, caption("n", fmt.Sprintf("%s#%d", pr.RepoName, pr.Number)), grow("t", pr.Title)}
	if pr.ChecksConclusion != nil {
		ct := map[string]ui.Tone{"passed": ui.ToneSuccess, "failed": ui.ToneError, "pending": ui.TonePending}[*pr.ChecksConclusion]
		kids = append(kids, kit.Badge("ck", "checks "+*pr.ChecksConclusion, ct))
	}
	kids = append(kids, kit.Badge("st", pr.State, tone))
	return ui.Row{Common: ui.Common{Key: pr.ID, Role: "mc.win.line", Href: pr.HTMLURL, Title: pr.HTMLURL}, Gap: ui.GapSM, Align: ui.AlignCenter, Children: kids}
}

// runLine is the latest run, read-only: agent, status glyph, what it was asked, when, and the failure
// reason if any.
func (g *glance) runLine(now time.Time, dock bool) tern.Element {
	r := g.run
	who := g.q.ActorName(domain.ActorAgent, r.AgentID)
	if who == "" {
		who = "agent"
	}
	when := r.CompletedAt.Time
	verb := "finished"
	switch {
	case r.Active() && !r.StartedAt.IsZero():
		when, verb = r.StartedAt.Time, "started"
	case r.Active():
		when, verb = r.CreatedAt.Time, "queued"
	case when.IsZero():
		when, verb = r.CreatedAt.Time, "created"
	}
	tone := map[string]string{domain.TaskRunning: "accent", domain.TaskQueued: "pending", domain.TaskDispatched: "pending",
		domain.TaskCompleted: "success", domain.TaskFailed: "error", domain.TaskCancelled: "muted"}[r.Status]
	spans := []ui.Span{kit.Sp(who, "strong"), kit.Muted("  "), kit.Sp(kit.Humanize(r.Status), tone), kit.Muted(" · " + verb + " " + ago(when, now))}
	reason := r.FailureReason
	if reason == "" && r.Error != nil {
		reason = *r.Error
	}
	if reason != "" {
		spans = append(spans, kit.Muted(" · "), kit.Sp(kit.Trunc(reason, 80), "error"))
	}
	line := ui.Text{Common: ui.Common{Key: "t", Grow: 1, Basis: ui.BasisFrac(0)}, Spans: spans, Wrap: ui.WrapWord}
	if dock {
		line.Lines, line.Truncate = 1, ui.TruncateEnd
	}
	kids := []tern.Element{kit.AvatarOf(kit.Actor{Name: who, Kind: domain.ActorAgent, Presence: runPresence(r.Status)}, ui.SizeSM), line}
	if r.TriggerSummary != nil && strings.TrimSpace(*r.TriggerSummary) != "" && !dock {
		return ui.Col{Common: ui.Common{Key: r.ID}, Gap: ui.GapXS, Children: []tern.Element{
			ui.Row{Common: ui.Common{Key: "l"}, Gap: ui.GapSM, Align: ui.AlignCenter, Children: kids},
			ui.Text{Common: ui.Common{Key: "why", Role: kit.RoleCaption}, Text: strings.Join(strings.Fields(Summary(*r.TriggerSummary, 200)), " "), Lines: 2},
		}}
	}
	return ui.Row{Common: ui.Common{Key: r.ID}, Gap: ui.GapSM, Align: ui.AlignCenter, Children: kids}
}

// runPresence is the agent avatar's dot for a run status (live runs green, queued amber).
func runPresence(status string) ui.Tone {
	switch status {
	case domain.TaskRunning, domain.TaskDispatched:
		return ui.ToneSuccess
	case domain.TaskQueued, domain.TaskDeferred, domain.TaskWaitingLocal:
		return ui.ToneWarning
	}
	return ""
}
