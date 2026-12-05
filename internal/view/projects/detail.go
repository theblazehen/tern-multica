package projects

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
	"github.com/theblazehen/tern-multica/internal/store/query"
)

var tabLabel = map[string]string{tabOverview: "Overview", tabIssues: "Issues", tabActivity: "Activity"}

func (v *View) ensurePanel() app.IssuePanel {
	if v.panel == nil && app.NewIssuePanel != nil {
		v.panel = app.NewIssuePanel()
	}
	return v.panel
}

// projectIssues are the project's issues in board order (status rank), then most recently updated.
func projectIssues(all []domain.Issue, id string, q *query.Context) []*domain.Issue {
	var out []*domain.Issue
	for i := range all {
		if all[i].Project() == id {
			out = append(out, &all[i])
		}
	}
	slices.SortStableFunc(out, func(a, b *domain.Issue) int {
		if ra, rb := q.StatusRank(a.Status), q.StatusRank(b.Status); ra != rb {
			return ra - rb
		}
		return b.UpdatedAt.Compare(a.UpdatedAt.Time)
	})
	return out
}

// visibleIssues are the issues outside folded status groups: what j/k walks and the selection may hold.
func visibleIssues(issues []*domain.Issue, folded map[string]bool) []*domain.Issue {
	if len(folded) == 0 {
		return issues
	}
	out := make([]*domain.Issue, 0, len(issues))
	for _, is := range issues {
		if !folded[is.Status] {
			out = append(out, is)
		}
	}
	return out
}

// sideWidth is the detail's properties column (web 320) beside the main column; 0 at Compact, where the
// page is one column.
func sideWidth(d app.Density) float64 {
	switch d {
	case app.Wide:
		return sideW
	case app.Normal:
		return 34
	}
	return 0
}

func (v *View) renderDetail(c *app.Ctx, sz app.Size, p *domain.Project) []tern.Element {
	q := c.Store.QueryContext()
	wide := sz.Density == app.Wide

	if v.panelOpen && v.panel != nil && !wide { // drill-in: an issue of the project replaces the tab
		id := v.panel.Ident()
		return []tern.Element{
			v.crumb(c, p, func(*tern.Action) { v.panelOpen = false; c.Redraw() }, id),
			v.panel.Render(c, sz),
		}
	}

	all, ist := c.Store.Issues()
	issues := projectIssues(all, p.ID, q)
	items := make([]ui.Tab, len(tabs))
	for i, t := range tabs {
		label := []ui.Span{kit.Sp(tabLabel[t], "")}
		if t == tabIssues && ist.Loaded {
			label = append(label, kit.Muted(fmt.Sprintf(" %d", len(issues))))
		}
		items[i] = ui.Tab{ID: t, Label: ui.Spans(label...)}
	}
	tabNode := ui.Tabs{Common: ui.Common{Key: "tabs", OnSelect: func(ev *tern.Select) { v.tab = ev.Item; v.panelOpen = false; c.Redraw() }}, Items: items, Active: v.tab, Variant: ui.TabsSegmented}

	head := v.crumb(c, p, nil, "")
	out := []tern.Element{head}
	if sz.Density == app.Compact {
		out = append(out, tabNode)
	} else {
		out[0] = ui.Row{Common: ui.Common{Key: "phead", Role: kit.RoleHead}, Justify: ui.JustifyBetween, Align: ui.AlignCenter, Gap: ui.GapMD, Children: []tern.Element{head, tabNode}}
	}
	if v.tab != tabIssues {
		out = append(out, v.titleBlock(p, sz))
	}
	if Archived(p) {
		out = append(out, ui.Empty{CommonWithoutTitle: ui.CommonWithoutTitle{Key: "archived", Tone: ui.ToneWarning}, Variant: ui.EmptyInline, Frame: true, Icon: new(ui.IconName("folder-minus")),
			Title: ui.T("Archived " + kit.Ago(p.ArchivedAt.Time, c.Store.Now()) + " ago"), Text: ui.T("Read-only until restored. ⇧A restores it.")})
	}
	switch v.tab {
	case tabIssues:
		switch {
		case !ist.Loaded && ist.Err != nil:
			out = append(out, kit.Failed("issues", ist.Err))
		case !ist.Loaded:
			out = append(out, kit.Loading("issues"))
		default:
			out = append(out, v.issuesTab(c, q, p, issues, sz)...)
		}
	case tabActivity:
		out = append(out, v.activityTab(c, q, p, sz))
	default:
		out = append(out, v.overviewTab(c, q, p, sz)...)
	}
	return out
}

// crumb is the breadcrumb "Projects › 🧺 Title [› NW-12]": "Projects" goes back to the list; with an issue
// open (ident), the title goes back to the project.
func (v *View) crumb(c *app.Ctx, p *domain.Project, toProject func(*tern.Action), ident string) tern.Element {
	sep := func(key string) tern.Element {
		return ui.Text{Common: ui.Common{Key: key}, Spans: []ui.Span{kit.Sp("›", "dim")}, Lines: 1}
	}
	kids := []tern.Element{
		ui.Button{Common: ui.Common{Key: "back", Title: "Back to projects (esc)", OnClick: func(*tern.Action) { v.detail, v.panelOpen = "", false; c.Redraw() }}, Text: "Projects", Variant: ui.ButtonQuiet, Size: ui.SizeSM},
		sep("s1"),
		projectGlyph(p, false),
	}
	title := ui.Text{Common: ui.Common{Key: "t", Role: roleName, Title: p.Title}, Text: p.Title, Lines: 1, Truncate: ui.TruncateEnd}
	if toProject != nil {
		kids = append(kids, ui.Button{Common: ui.Common{Key: "proj", Title: "Back to the project (esc)", OnClick: toProject}, Text: kit.Trunc(p.Title, 32), Variant: ui.ButtonQuiet, Size: ui.SizeSM})
	} else {
		kids = append(kids, title)
	}
	if ident != "" {
		kids = append(kids, sep("s2"), ui.Text{Common: ui.Common{Key: "id", Role: kit.RoleCaption}, Text: ident, Lines: 1})
	}
	return ui.Row{Common: ui.Common{Key: "crumb", Role: roleCrumb, Grow: 1, Basis: ui.BasisFrac(0)}, Align: ui.AlignCenter, Children: kids}
}

// titleBlock is the web's project title: the 40 px icon tile, the title (title type, display at Wide) and
// the status chip, with the Archived chip when archived.
func (v *View) titleBlock(p *domain.Project, sz app.Size) tern.Element {
	role := kit.RoleTitle
	if sz.Density == app.Wide {
		role = kit.RoleDisplay
	}
	chips := []tern.Element{statusChip(p.Status)}
	if p.Priority != "" && p.Priority != domain.PriorityNone {
		chips = append(chips, el.Span{Common: ui.Common{Title: "Priority: " + kit.PriorityName(p.Priority)}, Class: "mc-chip", Children: []tern.Element{
			kit.PriorityIcon(p.Priority, ui.SizeXS), el.Span{Class: "mc-chip-t", Text: kit.PriorityName(p.Priority)}}})
	}
	if Archived(p) {
		chips = append(chips, kit.Chip("Archived", "folder-minus"))
	}
	return ui.Row{Common: ui.Common{Key: "ptitle", Role: roleTitle}, Align: ui.AlignCenter, Children: []tern.Element{
		projectGlyph(p, true),
		ui.Col{Common: ui.Common{Key: "tt", Grow: 1, Basis: ui.BasisFrac(0)}, Gap: ui.GapXS, Children: []tern.Element{
			ui.Text{Common: ui.Common{Key: "t", Role: role}, Text: p.Title, Wrap: ui.WrapWord},
			ui.Row{Common: ui.Common{Key: "chips"}, Gap: ui.GapSM, Align: ui.AlignCenter, Wrap: true, Children: chips},
		}},
	}}
}

// ---- overview ----

func (v *View) overviewTab(c *app.Ctx, q *query.Context, p *domain.Project, sz app.Size) []tern.Element {
	d, dst := c.Store.ProjectProgress(p.ID)
	pr := Progress(p)
	if dst.Loaded {
		pr = d.Progress
	}
	fcValue, fcSub := "—", "not enough history"
	if d.Forecast != nil {
		if fc, err := domain.ParseTime(d.Forecast.CompletionDate); err == nil && !fc.IsZero() {
			fcValue = fc.Format("Jan 2")
			fcSub = fmt.Sprintf("%.1f issues/week", d.Forecast.WeeklyVelocity)
		}
	} else if !dst.Loaded {
		fcSub = "loading…"
	}
	pctTone := ui.Tone("")
	if pr.Scope > 0 && pr.Completed == pr.Scope {
		pctTone = ui.ToneInfo
	}
	pctValue := "—"
	if pr.Scope > 0 {
		pctValue = fmt.Sprintf("%d%%", percent(pr))
	}
	stats := ui.Stats{Common: ui.Common{Key: "stats"}, Items: []ui.Stat{
		{Label: ui.T("Progress"), Value: ui.T(pctValue), Sub: ui.T(fmt.Sprintf("%d of %d done", pr.Completed, pr.Scope)), Tone: pctTone},
		{Label: ui.T("Started"), Value: ui.T(fmt.Sprint(pr.Started)), Sub: ui.T("in flight")},
		{Label: ui.T("Unstarted"), Value: ui.T(fmt.Sprint(pr.Unstarted)), Sub: ui.T(fmt.Sprintf("%d cancelled", pr.Cancelled))},
		{Label: ui.T("Forecast"), Value: ui.T(fcValue), Sub: ui.T(fcSub)},
	}}
	main := []tern.Element{stats}
	if dst.Err != nil && !dst.Loaded {
		main = append(main, kit.Failed("progress", dst.Err))
	}
	note := ForecastNote(d, p.DueDate)
	if len(d.History) >= 2 {
		kids := []tern.Element{progressChart(d)}
		if note != "" {
			kids = append(kids, ui.Row{Common: ui.Common{Key: "fc", Role: roleNote}, Children: []tern.Element{
				ui.Text{Common: ui.Common{Key: "t", Role: kit.RoleCaption}, Text: note, Wrap: ui.WrapWord}}})
		}
		main = append(main, kit.Section("trend", "Progress", fmt.Sprintf("scope and completed, %d samples", len(d.History)), nil, kids...))
	} else if note != "" {
		main = append(main, ui.Text{Common: ui.Common{Key: "fc", Role: kit.RoleCaption}, Text: note, Wrap: ui.WrapWord})
	}
	var desc tern.Element
	if text := strings.TrimSpace(deref(p.Description)); text != "" {
		desc = kit.Section("desc", "Description", "", nil, ui.Md{Common: ui.Common{Key: "md", Role: roleMd, Max: &ui.Bounds{W: ui.Ch(96)}}, Text: text})
	} else {
		desc = kit.Section("desc", "Description", "", nil, ui.Text{Common: ui.Common{Key: "none"}, Spans: []ui.Span{kit.Muted("No description.")}})
	}
	props := kit.Section("props", "Properties", "", nil, v.propRows(c, q, p, true)...)
	var by tern.Element
	if len(d.ByAssignee) > 0 {
		by = kit.Section("byas", "By assignee", "", nil, ui.Col{Common: ui.Common{Key: "rows", Max: &ui.Bounds{W: ui.Ch(72)}}, Gap: ui.GapNone, Children: byAssignee(q, d)})
	}
	members, resources := v.members(c, p), v.resources(c, p)

	if sz.Density == app.Compact {
		out := append(main, props, desc)
		if by != nil {
			out = append(out, by)
		}
		return append(out, members, resources)
	}
	main = append(main, desc)
	if by != nil {
		main = append(main, by)
	}
	main = append(main, resources)
	w := &ui.Bounds{W: ui.Ch(sideWidth(sz.Density))}
	return []tern.Element{ui.Row{Common: ui.Common{Key: "ov"}, Gap: ui.GapLG, Align: ui.AlignStart, Children: []tern.Element{
		ui.Col{Common: ui.Common{Key: "main", Grow: 1, Basis: ui.BasisFrac(0)}, Gap: ui.GapLG, Children: main},
		ui.Col{Common: ui.Common{Key: "side", Role: roleSide, Min: w, Max: w}, Gap: ui.GapLG, Children: []tern.Element{props, members}},
	}}}
}

// progressChart is scope vs completed over the sampled history (the web draws the same two lines plus a
// dashed forecast segment; Tern charts have no dashed segment, so the forecast reads as the caption under it).
func progressChart(d domain.ProjectProgressDetail) tern.Element {
	scope := make([]ui.Point, len(d.History))
	done := make([]ui.Point, len(d.History))
	labels := make([]string, len(d.History))
	for i, h := range d.History {
		scope[i] = ui.Point{Value: float64(h.Scope)}
		done[i] = ui.Point{Value: float64(h.Completed)}
		if t, err := domain.ParseTime(h.Date); err == nil {
			labels[i] = t.Format("Jan 2")
		}
	}
	return ui.Chart{Common: ui.Common{Key: "chart"}, Kind: ui.ChartLine, Size: ui.SizeSM, Labels: labels,
		Lines: []ui.ChartSeries{{Label: "Scope", Token: "muted", Values: scope}, {Label: "Completed", Token: "info", Values: done}}, Unit: "issues"}
}

// byAssignee is one row per assignee: avatar, name, progress bar, done/scope.
func byAssignee(q *query.Context, d domain.ProjectProgressDetail) []tern.Element {
	rows := make([]tern.Element, 0, len(d.ByAssignee))
	for i, a := range d.ByAssignee {
		who := []tern.Element{kit.Avatar("?", kit.KindMember, ui.SizeSM)}
		name := "Unassigned"
		if a.AssigneeType != nil && a.AssigneeID != nil {
			name = orDash(q.ActorName(*a.AssigneeType, *a.AssigneeID))
			who = []tern.Element{kit.ActorAvatar(q, *a.AssigneeType, *a.AssigneeID, ui.SizeSM)}
		}
		pr := domain.ProjectProgress{Scope: a.Scope, Completed: a.Completed, Started: a.Started}
		rows = append(rows, ui.Row{Common: ui.Common{Key: fmt.Sprint(i), Role: roleAct}, Align: ui.AlignCenter, Children: append(who,
			ui.Text{Common: ui.Common{Key: "n", Grow: 1, Basis: ui.BasisFrac(0)}, Text: name, Lines: 1, Truncate: ui.TruncateEnd},
			progressBar(pr, ""),
			ui.Text{Common: ui.Common{Key: "pct", Role: kit.RoleCaption, Min: &ui.Bounds{W: ui.Ch(9)}, Title: progressTitle(pr)}, Text: doneText(pr) + " done", Lines: 1},
		)})
	}
	return rows
}

func (v *View) members(c *app.Ctx, p *domain.Project) tern.Element {
	ms, st := c.Store.ProjectMembers(p.ID)
	var body []tern.Element
	meta := ""
	switch {
	case !st.Loaded && st.Err != nil:
		body = []tern.Element{ui.Text{Common: ui.Common{Key: "err"}, Spans: []ui.Span{kit.Sp(st.Err.Error(), "error")}, Wrap: ui.WrapWord}}
	case !st.Loaded:
		body = []tern.Element{kit.Loading("members")}
	case len(ms) == 0:
		body = []tern.Element{ui.Text{Common: ui.Common{Key: "none"}, Spans: []ui.Span{kit.Muted("Workspace-visible: every member sees it.")}, Wrap: ui.WrapWord}}
	default:
		meta = fmt.Sprint(len(ms))
		for _, m := range ms {
			body = append(body, kit.PropertyRow(m.UserID, kit.Humanize(m.WorkspaceRole), nil, kit.Avatar(m.Name, kit.KindMember, ui.SizeSM), kit.ValueText("n", m.Name, false)))
		}
	}
	return kit.Section("members", "Members", meta, nil, body...)
}

func (v *View) resources(c *app.Ctx, p *domain.Project) tern.Element {
	rs, st := c.Store.ProjectResources(p.ID)
	var body []tern.Element
	meta := "read-only"
	switch {
	case !st.Loaded && st.Err != nil:
		body = []tern.Element{ui.Text{Common: ui.Common{Key: "err"}, Spans: []ui.Span{kit.Sp(st.Err.Error(), "error")}, Wrap: ui.WrapWord}}
	case !st.Loaded:
		body = []tern.Element{kit.Loading("resources")}
	case len(rs) == 0:
		body = []tern.Element{ui.Text{Common: ui.Common{Key: "none"}, Spans: []ui.Span{kit.Muted("No repositories or directories linked.")}}}
	default:
		meta = fmt.Sprintf("%d · read-only", len(rs))
		for i := range rs {
			text, href := ResourceText(&rs[i])
			icon := ui.IconName("folder")
			if rs[i].ResourceType == "github_repo" {
				icon = "branch"
			}
			body = append(body, ui.Row{Common: ui.Common{Key: rs[i].ID, Role: roleAct, Href: href}, Align: ui.AlignCenter, Children: []tern.Element{
				ui.Icon{Common: ui.Common{Key: "i"}, Name: icon},
				ui.Text{Common: ui.Common{Key: "t", Grow: 1, Basis: ui.BasisFrac(0), Title: text}, Spans: []ui.Span{kit.Sp(text, "path")}, Lines: 1, Truncate: ui.TruncateEnd},
			}})
		}
	}
	return kit.Section("resources", "Resources", meta, nil, body...)
}

// ---- issues ----

// issueAt is the Issues tab's selection: the cursor's issue while it is listed, else the first.
func issueAt(issues []*domain.Issue, cur string) *domain.Issue {
	if i := slices.IndexFunc(issues, func(is *domain.Issue) bool { return is.Identifier == cur }); i >= 0 {
		return issues[i]
	}
	if len(issues) > 0 {
		return issues[0]
	}
	return nil
}

// Selected is the issue in the panel while keys go to it, else the Issues tab's cursor; "" off that tab.
func (v *View) Selected(c *app.Ctx) string {
	if v.detail == "" || v.tab != tabIssues {
		return ""
	}
	if v.panelOpen && v.panel != nil && v.panel.Ident() != "" {
		return v.panel.Ident()
	}
	all, st := c.Store.Issues()
	if !st.Loaded {
		return ""
	}
	if is := issueAt(visibleIssues(projectIssues(all, v.detail, c.Store.QueryContext()), v.folded), v.issueCur); is != nil {
		return is.Identifier
	}
	return ""
}

// issueEntry is one line of the Issues tab: a status group head or an issue under it.
type issueEntry struct {
	status string // the group's status key
	issue  *domain.Issue
	count  int // group heads: issues in the group
}

// issueEntries groups status-ordered issues under one head per status; folded groups keep only their head.
func issueEntries(issues []*domain.Issue, folded map[string]bool) []issueEntry {
	var out []issueEntry
	head := -1
	for _, is := range issues {
		if head < 0 || out[head].status != is.Status {
			out = append(out, issueEntry{status: is.Status})
			head = len(out) - 1
		}
		out[head].count++
		if !folded[is.Status] {
			out = append(out, issueEntry{status: is.Status, issue: is})
		}
	}
	return out
}

func (v *View) issuesTab(c *app.Ctx, q *query.Context, p *domain.Project, issues []*domain.Issue, sz app.Size) []tern.Element {
	now := c.Store.Now()
	vis := visibleIssues(issues, v.folded)
	sel := issueAt(vis, v.issueCur)
	if sel != nil {
		v.issueCur = sel.Identifier
	}
	pid := p.ID
	note := ui.Row{Common: ui.Common{Key: "note"}, Justify: ui.JustifyBetween, Align: ui.AlignCenter, Gap: ui.GapSM, Children: []tern.Element{
		ui.Text{Common: ui.Common{Key: "t", Role: kit.RoleCaption}, Text: fmt.Sprintf("%d issue%s · by status, newest first", len(issues), plural(len(issues))), Lines: 1},
		ui.Button{Common: ui.Common{Key: "inlist", Title: "Open in the Issues list (⇧O)", OnClick: func(*tern.Action) { c.Navigate("list", "project:"+pid) }}, Text: "Open in List", Icon: "list", Size: ui.SizeSM, Variant: ui.ButtonQuiet},
	}}
	if len(issues) == 0 {
		return []tern.Element{note, ui.Empty{CommonWithoutTitle: ui.CommonWithoutTitle{Key: "noissues"}, Variant: ui.EmptyCenter, Icon: new(ui.IconName("list")),
			Title: ui.T("No issues in this project"), Text: ui.T("Issues joined to the project show here, grouped by status.")}}
	}
	sidePanel := sz.Density == app.Wide && sel != nil && v.ensurePanel() != nil
	variant := kit.VariantFor(sz)
	if sidePanel {
		variant = kit.VariantMaster
	}
	entries := issueEntries(issues, v.folded)
	cur := 0
	for i, e := range entries {
		if e.issue != nil && sel != nil && e.issue.ID == sel.ID {
			cur = i
			break
		}
	}
	chrome := 18 // the shell, the breadcrumb + tabs row, the note line, the legend (Compact: tabs on their own line)
	if sz.Density == app.Compact {
		chrome = 22
	}
	lo, hi := kit.Page(cur, len(entries), rowBudget(sz.Rows-chrome, 8))
	rows := make([]tern.Element, 0, hi-lo+1)
	for _, e := range entries[lo:hi] {
		if e.issue == nil {
			status := e.status
			cat := (&domain.Issue{Status: status}).Category()
			if i := slices.IndexFunc(issues, func(is *domain.Issue) bool { return is.Status == status }); i >= 0 {
				cat = issues[i].Category()
			}
			rows = append(rows, ui.Col{Common: ui.Common{Key: "g:" + status}, Children: []tern.Element{
				kit.GroupHead("h", cat, q.StatusName(status), e.count, v.folded[status], func(*tern.Action) { v.toggleFold(status); c.Redraw() })}})
			continue
		}
		ident := e.issue.Identifier
		rows = append(rows, kit.IssueLine(q, e.issue, now, kit.LineOpts{Variant: variant, NoProject: true, Running: q.Running[e.issue.ID], Selected: sel != nil && e.issue.ID == sel.ID,
			OnClick: func(*tern.Action) {
				if v.issueCur == ident {
					v.openIssue(c, ident)
				} else {
					v.issueCur = ident
				}
				c.Redraw()
			}}))
	}
	if lo > 0 || hi < len(entries) {
		rows = append(rows, ui.Row{Common: ui.Common{Key: "win"}, Justify: ui.JustifyEnd, Children: []tern.Element{
			ui.Text{Common: ui.Common{Key: "t", Role: kit.RoleCaption}, Text: fmt.Sprintf("%d–%d of %d lines · j/k scrolls", lo+1, hi, len(entries)), Lines: 1}}})
	}
	list := ui.Col{Common: ui.Common{Key: "issues"}, Gap: ui.GapNone, Children: rows}
	if sidePanel {
		if v.panel.Ident() != sel.Identifier {
			v.panel.Open(c, sel.Identifier)
		}
		return []tern.Element{note, ui.Row{Common: ui.Common{Key: "md"}, Gap: ui.GapLG, Align: ui.AlignStart, Children: []tern.Element{
			ui.Col{Common: ui.Common{Key: "list", Grow: 1, Basis: ui.BasisFrac(0)}, Children: []tern.Element{list}},
			ui.Col{Common: ui.Common{Key: "detail", Grow: 1, Basis: ui.BasisFrac(0), Min: &ui.Bounds{W: ui.Ch(56)}}, Children: []tern.Element{v.panel.Render(c, sz)}},
		}}}
	}
	return []tern.Element{note, list}
}

// toggleFold folds or unfolds a status group of the Issues tab.
func (v *View) toggleFold(status string) {
	if v.folded == nil {
		v.folded = map[string]bool{}
	}
	if v.folded[status] {
		delete(v.folded, status)
	} else {
		v.folded[status] = true
	}
}

func (v *View) openIssue(c *app.Ctx, ident string) {
	v.issueCur = ident
	if p := v.ensurePanel(); p != nil {
		if p.Ident() != ident {
			p.Open(c, ident)
		}
		v.panelOpen = true
	}
}

// ---- activity ----

func (v *View) activityTab(c *app.Ctx, q *query.Context, p *domain.Project, sz app.Size) tern.Element {
	a, st := c.Store.ProjectActivity(p.ID)
	switch {
	case !st.Loaded && st.Err != nil:
		return kit.Failed("activity", st.Err)
	case !st.Loaded:
		return kit.Loading("activity")
	case len(a.Entries) == 0:
		return ui.Empty{CommonWithoutTitle: ui.CommonWithoutTitle{Key: "noact"}, Variant: ui.EmptyCenter, Icon: new(ui.IconName("history")),
			Title: ui.T("No activity yet"), Text: ui.T("Issue changes in this project show here.")}
	}
	now := c.Store.Now()
	compact := sz.Density == app.Compact
	var kids []tern.Element
	day := ""
	for i := range a.Entries {
		e := &a.Entries[i]
		if d := dayLabel(e.CreatedAt.Time, now); d != day {
			day = d
			kids = append(kids, ui.Row{Common: ui.Common{Key: "d" + e.CreatedAt.Local().Format("20060102"), Role: roleDay}, Children: []tern.Element{
				ui.Text{Common: ui.Common{Key: "t"}, Text: d, Lines: 1}}})
		}
		kids = append(kids, v.activityRow(c, q, e, now, compact))
	}
	if a.NextCursor != nil {
		kids = append(kids, ui.Text{Common: ui.Common{Key: "more", Role: kit.RoleCaption}, Text: "Older activity: open the project in the web app.", Lines: 1})
	}
	chrome := 24 // the shell, the breadcrumb + tabs row, the title block, the legend (Compact: tabs on their own line)
	if compact {
		chrome = 28
	}
	return ui.Scroll{Common: ui.Common{Key: "act", Max: &ui.Bounds{W: ui.Ch(128), H: ui.Lines(float64(max(sz.Rows-chrome, 12)))}}, Gap: ui.GapNone, Children: kids}
}

// activityRow is one entry: the actor's avatar, "who did what", the issue (status glyph, id, title) and the
// age; a click opens the issue in the Issues tab. Compact stacks the issue under the sentence.
func (v *View) activityRow(c *app.Ctx, q *query.Context, e *domain.ProjectActivityEntry, now time.Time, compact bool) tern.Element {
	who := q.ActorName(e.ActorType, e.ActorID)
	if who == "" {
		who = kit.Humanize(e.ActorType)
	}
	cat := (&domain.Issue{Status: e.IssueStatus}).Category()
	ident := e.IssueIdentifier
	open := func(*tern.Action) { v.tab = tabIssues; v.openIssue(c, ident); c.Redraw() }
	avatar := kit.Avatar(who, e.ActorType, ui.SizeSM)
	what := ui.Text{Common: ui.Common{Key: "w"}, Spans: []ui.Span{kit.Sp(who, "strong"), kit.Muted(" " + ActivityText(e, q.StatusName))}, Lines: 1, Truncate: ui.TruncateEnd}
	age := ui.Text{Common: ui.Common{Key: "age", Role: kit.RoleCaption, Title: e.CreatedAt.Local().Format("Mon Jan 2 2006, 15:04")}, Text: agoShort(e.CreatedAt.Time, now), Lines: 1}
	glyph := ui.Row{Common: ui.Common{Key: "st", Title: q.StatusName(e.IssueStatus)}, Children: []tern.Element{kit.StatusIcon(cat, ui.SizeXS)}}
	id := ui.Text{Common: ui.Common{Key: "id", Role: kit.RoleCaption}, Text: e.IssueIdentifier, Lines: 1}
	title := ui.Text{Common: ui.Common{Key: "t", Grow: 1, Basis: ui.BasisFrac(0), Title: e.IssueTitle}, Text: e.IssueTitle, Lines: 1, Truncate: ui.TruncateEnd}
	if compact {
		what.Grow, what.Basis = 1, ui.BasisFrac(0)
		return ui.Col{Common: ui.Common{Key: e.ID, Role: roleAct2, OnClick: open}, Gap: ui.GapNone, Children: []tern.Element{
			ui.Row{Common: ui.Common{Key: "a"}, Gap: ui.GapSM, Align: ui.AlignCenter, Children: []tern.Element{avatar, what, age}},
			ui.Row{Common: ui.Common{Key: "b", Role: roleAct2 + ".issue"}, Gap: ui.GapSM, Align: ui.AlignCenter, Children: []tern.Element{glyph, id, title}},
		}}
	}
	what.Max = &ui.Bounds{W: ui.Ch(44)}
	return ui.Row{Common: ui.Common{Key: e.ID, Role: roleAct, OnClick: open}, Align: ui.AlignCenter, Children: []tern.Element{avatar, what, glyph, id, title, age}}
}

// dayLabel names an activity day the way the web groups them: Today, Yesterday, then "Mon, Dec 1" (with the
// year when it is not this year).
func dayLabel(t, now time.Time) string {
	t, now = t.Local(), now.Local()
	y1, m1, d1 := t.Date()
	y2, m2, d2 := now.Date()
	days := int(time.Date(y2, m2, d2, 0, 0, 0, 0, time.UTC).Sub(time.Date(y1, m1, d1, 0, 0, 0, 0, time.UTC)).Hours() / 24)
	switch {
	case days == 0:
		return "Today"
	case days == 1:
		return "Yesterday"
	case y1 == y2:
		return t.Format("Mon, Jan 2")
	}
	return t.Format("Mon, Jan 2 2006")
}

// ---- keys ----

func (v *View) keyDetail(c *app.Ctx, k tern.Key) bool {
	p := v.project(c, v.detail)
	if p == nil {
		v.detail = ""
		return false
	}
	if v.panelOpen && v.panel != nil {
		if !v.panel.Capturing() && k.Name == "escape" {
			v.panelOpen = false
			return true
		}
		if v.panel.Key(c, k) || v.panel.Capturing() {
			return true
		}
	}
	ti := slices.Index(tabs, v.tab)
	switch {
	case k.Name == "escape" || k.Name == "backspace":
		v.detail = ""
	case k.Name == "right" || (k.Name == "l" && !k.Shift):
		v.tab, v.panelOpen = tabs[(ti+1)%len(tabs)], false
	case k.Name == "left" || (k.Name == "h" && !k.Shift):
		v.tab, v.panelOpen = tabs[(ti+len(tabs)-1)%len(tabs)], false
	case k.Name == "s" && !k.Shift:
		v.openEdit(c, p, "status")
	case k.Name == "p" && !k.Shift:
		v.openEdit(c, p, "priority")
	case k.Name == "l" && k.Shift:
		v.openEdit(c, p, "lead")
	case k.Name == "r" && !k.Shift:
		v.startLine("rename", p.ID, p.Title)
	case k.Name == "a" && k.Shift:
		v.askArchive(p)
	case v.tab == tabIssues && (k.Name == "j" || k.Name == "down" || k.Name == "k" || k.Name == "up"):
		all, _ := c.Store.Issues()
		xs := visibleIssues(projectIssues(all, p.ID, c.Store.QueryContext()), v.folded)
		i := slices.IndexFunc(xs, func(is *domain.Issue) bool { return is.Identifier == v.issueCur })
		d := 1
		if k.Name == "k" || k.Name == "up" {
			d = -1
		}
		if len(xs) > 0 {
			v.issueCur = xs[kit.Move(max(i, 0), len(xs), d)].Identifier
		}
	case v.tab == tabIssues && k.Name == "enter" && v.issueCur != "":
		v.openIssue(c, v.issueCur)
	case k.Name == "o" && k.Shift: // "open in list" (L is the lead picker)
		c.Navigate("list", "project:"+p.ID)
	default:
		return false
	}
	return true
}

func (v *View) detailHints(c *app.Ctx) []app.Hint {
	if v.panelOpen && v.panel != nil {
		h := v.panel.Hints(c)
		if !v.panel.Capturing() {
			h = append(h, app.Hint{Keys: "esc", What: "back to project"})
		}
		return h
	}
	h := []app.Hint{{Keys: "esc", What: "projects"}, {Keys: "←→", What: "tabs"}}
	if v.tab == tabIssues {
		h = append(h, app.Hint{Keys: "j/k", What: "move"}, app.Hint{Keys: "enter", What: "open issue"}, app.Hint{Keys: "⇧O", What: "open in List"})
	}
	return append(h, app.Hint{Keys: "s", What: "status"}, app.Hint{Keys: "p", What: "priority"}, app.Hint{Keys: "⇧L", What: "lead"},
		app.Hint{Keys: "r", What: "rename"}, app.Hint{Keys: "⇧A", What: "archive/restore"})
}
