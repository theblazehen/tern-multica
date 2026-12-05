package frontier

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/stencil-hq/tern-sdk/go/tern"
	"github.com/stencil-hq/tern-sdk/go/tern/el"
	"github.com/stencil-hq/tern-sdk/go/tern/ui"

	"github.com/theblazehen/tern-multica/internal/api"
	"github.com/theblazehen/tern-multica/internal/app"
	"github.com/theblazehen/tern-multica/internal/domain"
	"github.com/theblazehen/tern-multica/internal/kit"
	"github.com/theblazehen/tern-multica/internal/store/query"
)

func init() { app.RegisterView("frontier", func() app.View { return New() }) }

// Sub-views.
const (
	subMap   = "map"
	subEpics = "epics"
	subReady = "ready"
)

var subs = []string{subMap, subEpics, subReady}

var subLabel = map[string]string{subMap: "Map", subEpics: "Epics", subReady: "Ready now"}

const allScope = "*all*"

type confirmAct int

const (
	actStart confirmAct = iota
	actDone
)

type confirm struct {
	act    confirmAct
	ident  string
	status string // target status key
	runs   bool   // the server would enqueue an agent run
}

// View is the frontier view.
type View struct {
	sub         string
	scope       string // project id, allScope, or "" = not chosen yet (best-scored project)
	showSettled bool
	sel         map[string]string // sub -> selected identifier
	confirm     *confirm
	pick        *kit.Pick
	panel       app.IssuePanel
	panelOpen   bool // keys go to the panel (Normal/Compact: it replaces the map)
}

// New returns a frontier view on the map of the best-planned project.
func New() *View { return &View{sub: subMap, sel: map[string]string{}} }

func (*View) ID() string    { return "frontier" }
func (*View) Title() string { return "Frontier" }

// Badge is the number of planned issues startable now in the current scope.
func (v *View) Badge(c *app.Ctx) string {
	p, ok := v.plan(c)
	if !ok {
		return ""
	}
	if n := len(p.Frontier()); n > 0 {
		return fmt.Sprint(n)
	}
	return ""
}

func (v *View) Capturing() bool {
	return v.pick.Open() || v.confirm != nil || (v.panelOpen && v.panel != nil && v.panel.Capturing())
}

// Selected is the issue open in the panel while keys go to it, else the card under the cursor.
func (v *View) Selected(c *app.Ctx) string {
	if v.panelOpen && v.panel != nil && v.panel.Ident() != "" {
		return v.panel.Ident()
	}
	p, ok := v.plan(c)
	if !ok {
		return ""
	}
	if is := v.selected(p); is != nil {
		return is.Identifier
	}
	return ""
}

// Open selects ident on the map (switching scope to its project) and opens it in the panel.
func (v *View) Open(c *app.Ctx, ident string) bool {
	is, _ := c.Store.Issue(ident)
	if is.ID == "" {
		return false
	}
	if is.Project() != "" {
		v.scope = is.Project()
	}
	v.sel[v.sub] = is.Identifier
	v.openPanel(c, is.Identifier)
	return true
}

func (v *View) ensurePanel() app.IssuePanel {
	if v.panel == nil && app.NewIssuePanel != nil {
		v.panel = app.NewIssuePanel()
	}
	return v.panel
}

func (v *View) openPanel(c *app.Ctx, ident string) {
	if p := v.ensurePanel(); p != nil {
		if p.Ident() != ident {
			p.Open(c, ident)
		}
		v.panelOpen = true
	}
}

// ---- data ----

func (v *View) scopeID(all []domain.Issue) string {
	if v.scope == "" {
		v.scope = bestScope(all)
	}
	if v.scope == allScope {
		return ""
	}
	return v.scope
}

// bestScope is the project with the most plan (edges, sub-issues), else all.
func bestScope(all []domain.Issue) string {
	best, score := allScope, 0
	for id, s := range ScopeScore(all) {
		if s > score || (s == score && id < best && best != allScope) {
			best, score = id, s
		}
	}
	return best
}

func (v *View) plan(c *app.Ctx) (*Plan, bool) {
	all, st := c.Store.Issues()
	if !st.Loaded {
		return nil, false
	}
	return NewPlan(all, v.scopeID(all), c.Store.QueryContext(), v.showSettled), true
}

func (v *View) order(p *Plan) []*domain.Issue {
	switch v.sub {
	case subEpics:
		return epicOrder(p)
	case subReady:
		return p.ReadyNow()
	}
	var out []*domain.Issue
	for _, col := range p.Columns() {
		out = append(out, col.Issues...)
	}
	return out
}

func epicOrder(p *Plan) []*domain.Issue {
	es := slices.Clone(p.Epics)
	slices.SortStableFunc(es, func(a, b *domain.Issue) int {
		sa, sb := allSettled(p, a), allSettled(p, b)
		if sa != sb {
			if sa {
				return 1
			}
			return -1
		}
		return strings.Compare(epicTitle(a), epicTitle(b))
	})
	return es
}

func allSettled(p *Plan, e *domain.Issue) bool {
	for _, c := range p.Children(e) {
		if !p.Readiness(c).Settled() {
			return false
		}
	}
	return true
}

func epicTitle(e *domain.Issue) string { return strings.Replace(e.Title, "[Epic] ", "", 1) }

// selected returns the selection of the current sub-view, defaulting (map) to the first ready step of
// the critical path, else the first ready card, else the first card. An implicit pick sticks.
func (v *View) selected(p *Plan) *domain.Issue {
	xs := v.order(p)
	if len(xs) == 0 {
		return nil
	}
	for _, is := range xs {
		if is.Identifier == v.sel[v.sub] {
			return is
		}
	}
	pick := xs[0]
	if v.sub == subMap {
		if i := slices.IndexFunc(p.Critical, func(is *domain.Issue) bool { return p.Readiness(is) == Ready }); i >= 0 {
			pick = p.Critical[i]
		} else if i := slices.IndexFunc(xs, func(is *domain.Issue) bool { return p.Readiness(is) == Ready }); i >= 0 {
			pick = xs[i]
		}
	}
	v.sel[v.sub] = pick.Identifier
	return pick
}

// ---- render ----

func readyTone(r Readiness) ui.Tone {
	return [...]ui.Tone{ui.ToneInfo, ui.ToneAccent, ui.ToneWarning, ui.TonePending, ui.ToneSuccess, ui.ToneMuted}[r]
}

func readyIcon(r Readiness) ui.IconName {
	return [...]ui.IconName{"play", "activity", "user", "clock", "check", "slash-circle"}[r]
}

// nb keeps an identifier on one line when an edge list wraps.
func nb(ident string) string { return strings.ReplaceAll(ident, "-", "\u2011") }

func (v *View) Render(c *app.Ctx, sz app.Size) []tern.Element {
	all, st := c.Store.Issues()
	switch {
	case !st.Loaded && st.Err != nil:
		return []tern.Element{kit.Failed("issues", st.Err)}
	case !st.Loaded:
		return []tern.Element{kit.Loading("the plan")}
	}
	q := c.Store.QueryContext()
	p := NewPlan(all, v.scopeID(all), q, v.showSettled)
	sel := v.selected(p)
	wide := sz.Density == app.Wide

	if v.panelOpen && v.panel != nil && !wide { // drill-in: the issue replaces the map
		return []tern.Element{
			ui.Row{Common: ui.Common{Key: "back"}, Gap: ui.GapSM, Align: ui.AlignCenter, Children: []tern.Element{
				ui.Button{Common: ui.Common{Key: "backbtn", OnClick: func(*tern.Action) { v.panelOpen = false; c.Redraw() }}, Text: "Frontier", Icon: "back", Keys: []string{"esc"}, Variant: ui.ButtonQuiet, Size: ui.SizeSM},
				ui.Text{Spans: []ui.Span{kit.Muted(v.scopeName(c, q) + " · " + subLabel[v.sub])}},
			}},
			v.panel.Render(c, sz),
		}
	}

	out := []tern.Element{v.toolbar(c, q, p, sz), v.stats(p, sz), v.criticalLine(c, p, sz)}
	var body tern.Element
	switch v.sub {
	case subEpics:
		body = v.epicsView(c, p, sel, sz)
	case subReady:
		body = v.readyView(c, q, p, sel, sz)
	default:
		body = v.mapView(c, p, sel, sz)
	}
	if wide && sel != nil && v.ensurePanel() != nil {
		target := sel.Identifier
		if v.panel.Ident() != target {
			v.panel.Open(c, target)
		}
		// The panel draws at the side column's width (grow 0.8 of 2.2, 56-84 cells), not the view's: given
		// the Wide view size it lays out two columns and the title wraps a word per line.
		psz := sz
		psz.Cols = min(max(sz.Cols*8/22, 56), 84)
		psz.Density = app.DensityFor(psz.Cols)
		side := ui.Col{Common: ui.Common{Key: "detail", Min: &ui.Bounds{W: ui.Ch(56)}, Max: &ui.Bounds{W: ui.Ch(84)}, Grow: 0.8, Basis: ui.BasisFrac(0)}, Gap: ui.GapSM,
			Children: []tern.Element{v.panel.Render(c, psz)}}
		body = ui.Row{Common: ui.Common{Key: "md"}, Gap: ui.GapLG, Align: ui.AlignStart, Children: []tern.Element{
			ui.Col{Common: ui.Common{Key: "master", Grow: 1.4, Basis: ui.BasisFrac(0)}, Gap: ui.GapSM, Children: []tern.Element{body}},
			side,
		}}
	}
	return append(out, body)
}

func (v *View) scopeName(c *app.Ctx, q *query.Context) string {
	if v.scope == allScope || v.scope == "" {
		return "All projects"
	}
	if pr := q.Projects[v.scope]; pr != nil {
		return pr.Title
	}
	return "Project"
}

// toolbar is the page head: scope and counts, the Scope and Settled switches, and the sub-view tabs.
func (v *View) toolbar(c *app.Ctx, q *query.Context, p *Plan, sz app.Size) tern.Element {
	counts := map[string]int{subMap: len(p.Nodes), subEpics: len(p.Epics), subReady: len(p.ReadyNow())}
	items := make([]ui.Tab, len(subs))
	for i, s := range subs {
		items[i] = ui.Tab{ID: s, Label: ui.Spans(kit.Sp(subLabel[s]+" ", ""), kit.Muted(fmt.Sprint(counts[s])))}
	}
	tabs := ui.Tabs{Common: ui.Common{Key: "sub", OnSelect: func(ev *tern.Select) { v.show(ev.Item); c.Redraw() }}, Items: items, Active: v.sub, Variant: ui.TabsSegmented}
	compact := sz.Density == app.Compact
	meta := fmt.Sprintf("%s · %d planned", v.scopeName(c, q), len(p.Planned))
	if !compact {
		meta += fmt.Sprintf(" · %d epics", len(p.Epics))
	}
	scope := ui.Button{Common: ui.Common{Key: "scope", Title: "Pick the project (p)", OnClick: func(*tern.Action) { v.openScope(c); c.Redraw() }},
		Text: "Scope", Icon: "folder", Keys: []string{"p"}, Variant: ui.ButtonQuiet, Size: ui.SizeSM}
	settled := ui.Button{Common: ui.Common{Key: "settled", Title: "Show settled work (⇧S)", OnClick: func(*tern.Action) { v.showSettled = !v.showSettled; c.Redraw() }},
		Text: "Settled", Icon: "check", On: v.showSettled, Variant: ui.ButtonQuiet, Size: ui.SizeSM}
	if compact {
		scope.Keys, settled.Keys = nil, nil
		return ui.Col{Common: ui.Common{Key: "toolbar"}, Gap: ui.GapSM, Children: []tern.Element{
			kit.Head("Frontier", meta, scope, settled),
			ui.Row{Common: ui.Common{Key: "tabs"}, Justify: ui.JustifyEnd, Children: []tern.Element{tabs}},
		}}
	}
	return kit.Head("Frontier", meta, scope, settled, tabs)
}

func (v *View) stats(p *Plan, sz app.Size) tern.Element {
	n := map[Readiness]int{}
	for _, is := range p.Planned {
		n[p.Readiness(is)]++
	}
	total := max(len(p.Planned), 1)
	tone := func(k Readiness) ui.Tone {
		if n[k] == 0 {
			return ""
		}
		return readyTone(k)
	}
	readyNow := len(p.ReadyNow())
	sub := fmt.Sprintf("%d in the plan · %d loose todo", n[Ready], readyNow-n[Ready])
	if sz.Density == app.Compact {
		sub = fmt.Sprintf("%d plan · %d loose", n[Ready], readyNow-n[Ready])
	}
	rt := ui.Tone("")
	if readyNow > 0 {
		rt = ui.ToneInfo
	}
	return ui.Stats{Common: ui.Common{Key: "stats"}, Items: []ui.Stat{
		{Label: ui.T("Ready now"), Value: ui.T(fmt.Sprint(readyNow)), Sub: ui.T(sub), Tone: rt},
		{Label: ui.T("Running"), Value: ui.T(fmt.Sprint(n[Running])), Sub: ui.T("started or agent on it"), Tone: tone(Running)},
		{Label: ui.T("Waiting"), Value: ui.T(fmt.Sprint(n[Waiting])), Sub: ui.T("on open blockers"), Tone: tone(Waiting)},
		{Label: ui.T("Needs you"), Value: ui.T(fmt.Sprint(n[Human])), Sub: ui.T(fmt.Sprintf("%d%% settled", 100*(n[Done]+n[Cancelled])/total)), Tone: tone(Human)},
	}}
}

// criticalLine is the longest chain of open work as linked steps: glyph, id and (room permitting) title,
// joined by arrows; a click selects the step on the map.
func (v *View) criticalLine(c *app.Ctx, p *Plan, sz app.Size) tern.Element {
	kids := []tern.Element{ui.Text{Common: ui.Common{Key: "l", Role: kit.RoleCaption}, Text: "Critical path", Lines: 1}}
	if len(p.Critical) == 0 {
		kids = append(kids, ui.Text{Common: ui.Common{Key: "none", Role: kit.RoleCaption}, Spans: []ui.Span{kit.Sp("no chain of open work longer than one step", "dim")}, Lines: 1})
		return ui.Row{Common: ui.Common{Key: "crit", Role: roleCrit}, Gap: ui.GapSM, Align: ui.AlignCenter, Children: kids}
	}
	titles := 0
	switch sz.Density {
	case app.Normal:
		titles = 22
	case app.Wide:
		titles = 44
	}
	for i, is := range p.Critical {
		if i > 0 {
			kids = append(kids, ui.Text{Common: ui.Common{Key: fmt.Sprintf("a%d", i), Role: roleArrow}, Text: "→", Lines: 1})
		}
		step := []tern.Element{kit.IssueStatusIcon(p.q, is, ui.SizeXS, p.Readiness(is) == Running),
			ui.Text{Common: ui.Common{Key: "id", Role: kit.RoleCaption}, Text: is.Identifier, Lines: 1}}
		if titles > 0 {
			step = append(step, ui.Text{Common: ui.Common{Key: "t"}, Text: kit.Trunc(is.Title, titles), Lines: 1})
		}
		ident := is.Identifier
		kids = append(kids, ui.Row{Common: ui.Common{Key: "s" + ident, Role: roleStep, Title: is.Identifier + " " + is.Title + " · " + p.Readiness(is).Label(),
			OnClick: func(*tern.Action) { v.show(subMap); v.sel[subMap] = ident; c.Redraw() }}, Gap: ui.GapXS, Align: ui.AlignCenter, Children: step})
	}
	kids = append(kids, ui.Text{Common: ui.Common{Key: "n", Role: kit.RoleCaption}, Text: fmt.Sprintf("%d open steps", len(p.Critical)), Lines: 1})
	return ui.Row{Common: ui.Common{Key: "crit", Role: roleCrit}, Gap: ui.GapSM, Align: ui.AlignCenter, Wrap: true, Children: kids}
}

// ---- map ----

// card is one planned issue as a board card (web anatomy): status and priority glyphs, id, the Critical
// and readiness badges; the title; the dependency edges; the epic chip and, while it runs, the assignee.
func (v *View) card(c *app.Ctx, p *Plan, is *domain.Issue, selected, compact bool) tern.Element {
	r := p.Readiness(is)
	q := c.Store.QueryContext()
	top := []tern.Element{kit.IssueStatusIcon(q, is, ui.SizeSM, r == Running), kit.PriorityIcon(is.Priority, ui.SizeSM),
		ui.Text{Common: ui.Common{Key: "id", Role: kit.RoleCaption}, Text: is.Identifier, Lines: 1},
		ui.Row{Common: ui.Common{Key: "sp", Grow: 1}}}
	if p.IsCritical(is) && !r.Settled() {
		top = append(top, kit.Badge("crit", "Critical", ui.ToneWarning))
	}
	top = append(top, kit.Badge("st", r.Label(), readyTone(r)))
	kids := []tern.Element{
		// Wrap: in a narrow map column (laptop screen) "Critical" + "Waiting" would push the id out and clip.
		ui.Row{Common: ui.Common{Key: "top", Role: roleCardTop}, Gap: ui.GapXS, Align: ui.AlignCenter, Wrap: true, Children: top},
		ui.Text{Common: ui.Common{Key: "t", Role: roleCardTitle, Title: is.Title}, Text: is.Title, Lines: 2, Truncate: ui.TruncateEnd},
	}
	var edge []ui.Span
	sep := func() {
		if len(edge) > 0 {
			edge = append(edge, kit.Muted("   "))
		}
	}
	if ob := p.OpenBlockers(is); len(ob) > 0 {
		edge = append(edge, kit.Muted("after "))
		for i, b := range ob {
			if i > 0 {
				edge = append(edge, kit.Muted(", "))
			}
			edge = append(edge, kit.Sp(nb(b.Identifier), kit.ToneStyle(readyTone(p.Readiness(b)))))
		}
	}
	if cb := p.CancelledBlockers(is); len(cb) > 0 && r != Done {
		sep()
		ids := make([]string, len(cb))
		for i, b := range cb {
			ids[i] = nb(b.Identifier)
		}
		edge = append(edge, kit.Sp("prereq "+strings.Join(ids, ", ")+" cancelled", "warning"))
	}
	if r == Done && len(p.OpenBlockers(is)) > 0 {
		sep()
		edge = append(edge, kit.Sp("done before its blockers", "warning"))
	}
	if ub := p.OpenDependents(is); len(ub) > 0 {
		sep()
		edge = append(edge, kit.Muted("unblocks "))
		for i, d := range ub {
			if i > 0 {
				edge = append(edge, kit.Muted(", "))
			}
			edge = append(edge, kit.Sp(nb(d.Identifier), ""))
		}
	}
	if len(edge) > 0 {
		kids = append(kids, ui.Text{Common: ui.Common{Key: "edges", Role: roleEdges}, Spans: edge, Wrap: ui.WrapWord})
	}
	var foot []tern.Element
	if par := p.ByID[is.Parent()]; par != nil {
		n := 34
		if compact {
			n = 24
		}
		foot = append(foot, kit.Chip(kit.Trunc(epicTitle(par), n), "tree"))
	}
	if r == Running {
		if typ, id := is.Assignee(); typ != "" {
			name := q.ActorName(typ, id)
			foot = append(foot, ui.Row{Common: ui.Common{Key: "sp", Grow: 1}}, kit.AvatarOf(kit.Actor{Name: name, Kind: typ, Presence: ui.ToneSuccess}, ui.SizeSM),
				ui.Text{Common: ui.Common{Key: "who", Role: kit.RoleCaption}, Text: name, Lines: 1})
		}
	}
	if len(foot) > 0 {
		kids = append(kids, ui.Row{Common: ui.Common{Key: "foot"}, Gap: ui.GapXS, Align: ui.AlignCenter, Children: foot})
	}
	ident := is.Identifier
	mark := ui.Mark("")
	if selected {
		mark = kit.MarkSel
	}
	return ui.Card{
		Common: ui.Common{Key: ident, Role: kit.RoleCard, Mark: mark,
			OnClick:    func(*tern.Action) { v.sel[v.sub] = ident; c.Redraw() },
			OnDblClick: func(*tern.Action) { v.sel[v.sub] = ident; v.openPanel(c, ident); c.Redraw() }},
		Children: kids,
	}
}

// bodyLines bounds a scrolling body: the sans lines of the pane (~0.9 of its pty rows) minus what the
// shell, the head, the stats and the critical path take (they wrap onto more lines in a Compact column).
func (v *View) bodyLines(sz app.Size, reserve int) ui.Extent {
	if sz.Density == app.Compact {
		reserve += 10
	}
	return ui.Lines(float64(max(sz.Rows*9/10-reserve, 14)))
}

func (v *View) mapView(c *app.Ctx, p *Plan, sel *domain.Issue, sz app.Size) tern.Element {
	cols := p.Columns()
	if len(cols) == 0 {
		return ui.Empty{CommonWithoutTitle: ui.CommonWithoutTitle{Key: "map"}, Variant: ui.EmptyCenter, Icon: new(ui.IconName("diagram")),
			Title: ui.T("No plan in this scope"), Text: ui.T("No sub-issues and no blocked_by edges here. p picks another project.")}
	}
	sid := ""
	if sel != nil {
		sid = sel.Identifier
	}
	// head is a depth column's header: "Depth 1", what it means, the count and how many are ready.
	head := func(col Column) tern.Element {
		ready := 0
		for _, is := range col.Issues {
			if p.Readiness(is) == Ready {
				ready++
			}
		}
		what := "no blockers"
		if col.Depth > 0 {
			what = fmt.Sprintf("%d step%s deep", col.Depth, plural(col.Depth))
		}
		kids := []tern.Element{
			ui.Text{Common: ui.Common{Key: "n", Role: "mc.group.name"}, Text: fmt.Sprintf("Depth %d", col.Depth), Lines: 1},
			ui.Text{Common: ui.Common{Key: "c", Role: kit.RoleCaption}, Text: strconv.Itoa(len(col.Issues)), Lines: 1},
			ui.Text{Common: ui.Common{Key: "w", Role: kit.RoleCaption, Grow: 1, Basis: ui.BasisFrac(0)}, Text: what, Lines: 1, Truncate: ui.TruncateEnd},
		}
		if ready > 0 {
			kids = append(kids, ui.Text{Common: ui.Common{Key: "r", Role: roleReadyCount}, Text: fmt.Sprintf("%d ready", ready), Lines: 1})
		}
		return ui.Row{Common: ui.Common{Key: fmt.Sprintf("h%d", col.Depth), Role: roleDepthHead}, Gap: ui.GapSM, Align: ui.AlignCenter, Children: kids}
	}
	lines := v.bodyLines(sz, 22)
	columnar := sz.Density != app.Compact && len(cols) > 1 && !(sz.Density == app.Normal && len(cols) > 4)
	if !columnar {
		var kids []tern.Element
		for _, col := range cols {
			kids = append(kids, head(col))
			for _, is := range col.Issues {
				kids = append(kids, v.card(c, p, is, is.Identifier == sid, true))
			}
		}
		return ui.Scroll{Common: ui.Common{Key: "map", Max: &ui.Bounds{H: lines}}, Gap: ui.GapSM, Children: kids}
	}
	var colNodes []tern.Element
	for _, col := range cols {
		var cards []tern.Element
		for _, is := range col.Issues {
			cards = append(cards, v.card(c, p, is, is.Identifier == sid, sz.Density != app.Wide))
		}
		colNodes = append(colNodes, ui.Col{Common: ui.Common{Key: fmt.Sprintf("d%d", col.Depth), Role: kit.RoleColumn, Grow: 1, Basis: ui.BasisFrac(0), Max: &ui.Bounds{W: ui.Ch(64)}}, Gap: ui.GapSM,
			Children: []tern.Element{head(col), ui.Scroll{Common: ui.Common{Key: "s", Max: &ui.Bounds{H: lines}}, Gap: ui.GapSM, Children: cards}}})
	}
	return ui.Row{Common: ui.Common{Key: "map"}, Gap: ui.GapMD, Align: ui.AlignStart, Children: colNodes}
}

// ---- epics ----

// epicsView lists the epics as web rows (glyph, id, title, progress bar, settled, ready and waiting
// counts) with the selected epic's tree under them.
func (v *View) epicsView(c *app.Ctx, p *Plan, sel *domain.Issue, sz app.Size) tern.Element {
	es := epicOrder(p)
	if len(es) == 0 {
		return ui.Empty{CommonWithoutTitle: ui.CommonWithoutTitle{Key: "epics"}, Variant: ui.EmptyCenter, Icon: new(ui.IconName("tree")),
			Title: ui.T("No epics here"), Text: ui.T("No issue in this scope has sub-issues. p picks another project.")}
	}
	sid := ""
	if sel != nil {
		sid = sel.Identifier
	}
	compact := sz.Density == app.Compact
	rows := make([]tern.Element, 0, len(es))
	for _, e := range es {
		parts := p.EpicParts(e)
		n := 0
		for _, k := range parts {
			n += k
		}
		f := func(r Readiness) float64 { return float64(parts[r]) / float64(max(n, 1)) }
		ident := e.Identifier
		kids := []tern.Element{
			kit.StatusIcon(e.Category(), ui.SizeSM),
			ui.Text{Common: ui.Common{Key: "id", Role: kit.RoleCaption, Min: &ui.Bounds{W: ui.Ch(7)}}, Text: e.Identifier, Lines: 1},
			ui.Text{Common: ui.Common{Key: "t", Grow: 1, Basis: ui.BasisFrac(0), Title: e.Title}, Text: epicTitle(e), Lines: 1, Truncate: ui.TruncateEnd},
		}
		if !compact {
			kids = append(kids, ui.Meter{Common: ui.Common{Key: "m", Min: &ui.Bounds{W: ui.Ch(14)}, Max: &ui.Bounds{W: ui.Ch(14)},
				Title: fmt.Sprintf("%d done · %d running · %d ready · %d waiting", parts[Done], parts[Running], parts[Ready], parts[Waiting])},
				Parts: []ui.Part{{Value: f(Done), Token: "success", Label: "done"}, {Value: f(Cancelled), Token: "muted", Label: "cancelled"}, {Value: f(Running), Token: "accent", Label: "running"}}})
		}
		// fixed slots keep the bars and counts aligned down the list
		slot := func(n float64) *ui.Bounds { return &ui.Bounds{W: ui.Ch(n)} }
		kids = append(kids, ui.Text{Common: ui.Common{Key: "s", Role: kit.RoleCaption, Min: slot(5), Max: slot(5), Title: "settled"}, Text: fmt.Sprintf("%d/%d", parts[Done]+parts[Cancelled], n), Lines: 1})
		ready := ""
		if parts[Ready] > 0 {
			ready = fmt.Sprintf("%d ready", parts[Ready])
		}
		kids = append(kids, ui.Text{Common: ui.Common{Key: "r", Role: roleReadyCount, Min: slot(8), Max: slot(8)}, Text: ready, Lines: 1})
		if !compact {
			var wait []ui.Span
			if parts[Waiting] > 0 {
				wait = []ui.Span{kit.Sp(fmt.Sprintf("%d waiting", parts[Waiting]), "pending")}
			}
			kids = append(kids, ui.Text{Common: ui.Common{Key: "w", Role: kit.RoleCaption, Min: slot(10), Max: slot(10)}, Spans: wait, Lines: 1})
		}
		mark := ui.Mark("")
		if ident == sid {
			mark = kit.MarkSel
		}
		rows = append(rows, ui.Row{Common: ui.Common{Key: ident, Role: kit.RoleRow, Mark: mark,
			OnClick:    func(*tern.Action) { v.sel[subEpics] = ident; c.Redraw() },
			OnDblClick: func(*tern.Action) { v.sel[subEpics] = ident; v.openPanel(c, ident); c.Redraw() }}, Gap: ui.GapSM, Align: ui.AlignCenter, Children: kids})
	}
	var card tern.Element
	if sel != nil {
		card = v.epicCard(c, p, sel)
	}
	h := max(sz.Rows/3, 10)
	if sz.Density == app.Wide || card == nil {
		h = max(sz.Rows/2-8, 10)
	}
	kids := []tern.Element{ui.Scroll{Common: ui.Common{Key: "ts", Max: &ui.Bounds{H: ui.Lines(float64(h))}}, Children: rows}}
	if card != nil {
		kids = append(kids, card)
	}
	return ui.Col{Common: ui.Common{Key: "view"}, Gap: ui.GapMD, Children: kids}
}

func (v *View) epicCard(c *app.Ctx, p *Plan, e *domain.Issue) tern.Element {
	parts := p.EpicParts(e)
	n := 0
	for _, k := range parts {
		n += k
	}
	settled := parts[Done] + parts[Cancelled]
	var node func(is *domain.Issue, depth int) ui.TreeNode
	node = func(is *domain.Issue, depth int) ui.TreeNode {
		r := p.Readiness(is)
		spans := []ui.Span{kit.Sp(is.Identifier+"  ", "muted"), kit.Sp(kit.Trunc(is.Title, 44), ""), kit.Sp("  "+r.Label(), kit.ToneStyle(readyTone(r)))}
		if ob := p.OpenBlockers(is); len(ob) > 0 {
			ids := make([]string, len(ob))
			for i, b := range ob {
				ids[i] = b.Identifier
			}
			spans = append(spans, kit.Sp(" on "+strings.Join(ids, ", "), "pending"))
		}
		t := ui.TreeNode{ID: is.ID, Label: ui.Spans(spans...), Icon: readyIcon(r)}
		if depth < 4 {
			for _, ch := range sortedChildren(p, is) {
				t.Children = append(t.Children, node(ch, depth+1))
			}
			t.Open = len(t.Children) > 0
		}
		return t
	}
	var nodes []ui.TreeNode
	for _, ch := range sortedChildren(p, e) {
		nodes = append(nodes, node(ch, 1))
	}
	frac := 0.0
	if n > 0 {
		frac = float64(settled) / float64(n)
	}
	var end tern.Element
	if start := p.FirstReadyChild(e); start != nil {
		ident := start.Identifier
		end = ui.Button{Common: ui.Common{Key: "go", OnClick: func(*tern.Action) { v.askStart(c, p, ident); c.Redraw() }}, Text: "Start " + ident, Variant: ui.ButtonPrimary, Size: ui.SizeSM, Keys: []string{"s"}}
	}
	return ui.Card{Common: ui.Common{Key: "card", Role: roleFacts}, Head: ui.Spans(kit.Sp(epicTitle(e), "")), Meta: ui.T(e.Identifier), End: end, Icon: "tree",
		Children: []tern.Element{
			ui.Meter{Common: ui.Common{Key: "m"}, Value: &frac, Label: ui.T(fmt.Sprintf("%d of %d settled", settled, n))},
			ui.Tree{Common: ui.Common{Key: "tree"}, Nodes: nodes},
		}}
}

func sortedChildren(p *Plan, is *domain.Issue) []*domain.Issue {
	xs := slices.Clone(p.Children(is))
	slices.SortFunc(xs, func(a, b *domain.Issue) int { return strings.Compare(a.Title, b.Title) })
	return xs
}

// ---- ready now ----

// readyView lists what can start now as web rows: glyphs, id, title, the Critical mark, what it unblocks,
// the assignee and how long it has been idle; the selection's facts under it at Normal.
func (v *View) readyView(c *app.Ctx, q *query.Context, p *Plan, sel *domain.Issue, sz app.Size) tern.Element {
	xs := p.ReadyNow()
	now := c.Store.Now()
	compact := sz.Density == app.Compact
	sid := ""
	if sel != nil {
		sid = sel.Identifier
	}
	rows := make([]tern.Element, 0, len(xs))
	for _, is := range xs {
		kids := []tern.Element{kit.PriorityIcon(is.Priority, ui.SizeSM), kit.IssueStatusIcon(q, is, ui.SizeSM, false),
			ui.Text{Common: ui.Common{Key: "id", Role: kit.RoleCaption, Min: &ui.Bounds{W: ui.Ch(7)}}, Text: is.Identifier, Lines: 1},
			ui.Text{Common: ui.Common{Key: "t", Grow: 1, Basis: ui.BasisFrac(0), Title: is.Title}, Text: is.Title, Lines: 1, Truncate: ui.TruncateEnd}}
		if p.IsCritical(is) {
			kids = append(kids, kit.Badge("crit", "Critical", ui.ToneWarning))
		}
		if ub := p.Unblocks(is); len(ub) > 0 && !compact {
			kids = append(kids, el.Span{Common: ui.Common{Key: "unb", Title: "Unblocks " + idents(ub)}, Class: "mc-chip", Text: fmt.Sprintf("unblocks %d", len(ub))})
		}
		if !compact {
			if typ, id := is.Assignee(); typ != "" {
				kids = append(kids, kit.Avatar(q.ActorName(typ, id), typ, ui.SizeSM))
			}
		}
		kids = append(kids, ui.Text{Common: ui.Common{Key: "age", Role: kit.RoleCaption, Min: &ui.Bounds{W: ui.Ch(6)}, Title: "idle since the last activity"}, Text: kit.Ago(is.LastActivityAt.Time, now), Lines: 1})
		ident := is.Identifier
		mark := ui.Mark("")
		if ident == sid {
			mark = kit.MarkSel
		}
		rows = append(rows, ui.Row{Common: ui.Common{Key: ident, Role: kit.RoleRow, Mark: mark,
			OnClick:    func(*tern.Action) { v.sel[subReady] = ident; c.Redraw() },
			OnDblClick: func(*tern.Action) { v.sel[subReady] = ident; v.openPanel(c, ident); c.Redraw() }}, Gap: ui.GapSM, Align: ui.AlignCenter, Children: kids})
	}
	if len(rows) == 0 {
		rows = append(rows, kit.Empty("Nothing is startable", "Everything open is running, waiting or with you."))
	}
	note := "Unblocked and not started: the critical path first, then what unblocks the most."
	if compact {
		note = "Startable now, critical first."
	}
	if len(p.Recurring) > 0 {
		note += fmt.Sprintf(" %d recurring jobs hidden.", len(p.Recurring))
	}
	h := v.bodyLines(sz, 26)
	if sel != nil && sz.Density == app.Normal {
		h = ui.Lines(float64(max(sz.Rows/2-10, 12)))
	}
	kids := []tern.Element{ui.Text{Common: ui.Common{Key: "note", Role: kit.RoleCaption}, Text: note},
		ui.Scroll{Common: ui.Common{Key: "rs", Max: &ui.Bounds{H: h}}, Children: rows}}
	if sel != nil && sz.Density == app.Normal { // a medium window: the selection's facts under the list
		kids = append(kids, v.factsCard(c, q, p, sel))
	}
	return ui.Col{Common: ui.Common{Key: "view"}, Gap: ui.GapSM, Children: kids}
}

// factsCard is the selection's readiness facts as property rows, with the one primary action (Start)
// when it is ready.
func (v *View) factsCard(c *app.Ctx, q *query.Context, p *Plan, is *domain.Issue) tern.Element {
	r := p.Readiness(is)
	rows := []tern.Element{kit.PropertyRow("ready", "Readiness", nil, kit.Badge("b", r.Label(), readyTone(r)))}
	if ob := p.OpenBlockers(is); len(ob) > 0 {
		rows = append(rows, kit.PropertyRow("after", "After", nil, kit.ValueText("v", idents(ob), false)))
	}
	rows = append(rows, kit.PropertyRow("status", "Status", nil, kit.IssueStatusIcon(q, is, ui.SizeSM, r == Running), kit.ValueText("v", kit.StatusName(q, is), false)))
	if typ, id := is.Assignee(); typ != "" {
		name := q.ActorName(typ, id)
		rows = append(rows, kit.PropertyRow("who", "Assignee", nil, kit.Avatar(name, typ, ui.SizeSM), kit.ValueText("v", name, false)))
	} else {
		rows = append(rows, kit.PropertyRow("who", "Assignee", nil, kit.ValueText("v", "Unassigned", true)))
	}
	if par := p.ByID[is.Parent()]; par != nil {
		rows = append(rows, kit.PropertyRow("epic", "Epic", nil, kit.Chip(epicTitle(par), "tree")))
	}
	if ub := p.Unblocks(is); len(ub) > 0 {
		rows = append(rows, kit.PropertyRow("unb", "Unblocks", nil, kit.ValueText("v", idents(ub), false)))
	} else {
		rows = append(rows, kit.PropertyRow("unb", "Unblocks", nil, kit.ValueText("v", "Nothing", true)))
	}
	rows = append(rows, kit.PropertyRow("idle", "Idle", nil, kit.ValueText("v", kit.Ago(is.LastActivityAt.Time, c.Store.Now()), false)))
	var end tern.Element
	if r == Ready {
		ident := is.Identifier
		end = ui.Button{Common: ui.Common{Key: "go", OnClick: func(*tern.Action) { v.askStart(c, p, ident); c.Redraw() }}, Text: "Start", Variant: ui.ButtonPrimary, Size: ui.SizeSM, Keys: []string{"s"}}
	}
	return ui.Card{Common: ui.Common{Key: "card", Role: roleFacts}, Head: ui.Spans(kit.Sp(kit.Trunc(is.Title, 64), "")), Meta: ui.T(is.Identifier), End: end,
		Children: []tern.Element{ui.Col{Common: ui.Common{Key: "props"}, Children: rows}}}
}

func idents(xs []*domain.Issue) string {
	out := make([]string, len(xs))
	for i, is := range xs {
		out[i] = is.Identifier
	}
	return strings.Join(out, ", ")
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

// ---- overlay: confirm and scope picker ----

func (v *View) Overlay(c *app.Ctx, sz app.Size) tern.Element {
	if v.pick.Open() {
		return v.pick.Overlay()
	}
	if v.confirm != nil {
		return v.confirmSheet(c)
	}
	if v.panelOpen && v.panel != nil {
		return v.panel.Overlay(c, sz)
	}
	return nil
}

func (v *View) confirmSheet(c *app.Ctx) tern.Element {
	cf := v.confirm
	is, _ := c.Store.Issue(cf.ident)
	q := c.Store.QueryContext()
	var head, meta string
	buttons := []tern.Element{ui.Button{Common: ui.Common{Key: "cancel", OnClick: func(*tern.Action) { v.confirm = nil; c.Redraw() }}, Text: "Cancel", Keys: []string{"esc"}, Variant: ui.ButtonQuiet}}
	switch cf.act {
	case actStart:
		head = fmt.Sprintf("Start %s: %s → %s?", cf.ident, kit.StatusName(q, &is), q.StatusName(cf.status))
		who := kit.AssigneeName(q, &is)
		switch {
		case cf.runs:
			meta = who + " is an agent and this leaves backlog: the server will start an agent run."
			buttons = append(buttons,
				ui.Button{Common: ui.Common{Key: "norun", OnClick: func(*tern.Action) { v.apply(c, false) }}, Text: "Start, don't run", Keys: []string{"n"}},
				ui.Button{Common: ui.Common{Key: "ok", OnClick: func(*tern.Action) { v.apply(c, true) }}, Text: "Start and run agent", Keys: []string{"enter"}, Variant: ui.ButtonPrimary})
		default:
			typ, _ := is.Assignee()
			switch typ {
			case "":
				meta = "Unassigned: only the status changes, no agent runs."
			case domain.ActorAgent, domain.ActorSquad:
				meta = who + " already left backlog, so no new run is queued by this change."
			default:
				meta = who + " is a person: only the status changes."
			}
			buttons = append(buttons, ui.Button{Common: ui.Common{Key: "ok", OnClick: func(*tern.Action) { v.apply(c, true) }}, Text: "Start", Keys: []string{"enter"}, Variant: ui.ButtonPrimary})
		}
	case actDone:
		head = fmt.Sprintf("Mark %s %s?", cf.ident, q.StatusName(cf.status))
		meta = "Nothing waits on it."
		if all, st := c.Store.Issues(); st.Loaded {
			p := NewPlan(all, v.scopeID(all), q, v.showSettled)
			if pi := p.ByID[is.ID]; pi != nil {
				if ds := p.OpenDependents(pi); len(ds) > 0 {
					meta = "Frees " + idents(ds) + "."
				}
			}
		}
		buttons = append(buttons, ui.Button{Common: ui.Common{Key: "ok", OnClick: func(*tern.Action) { v.apply(c, true) }}, Text: "Mark done", Keys: []string{"enter"}, Variant: ui.ButtonPrimary})
	}
	return ui.Overlay{Common: ui.Common{Key: "confirm", Tone: ui.ToneAccent}, Anchor: ui.AnchorBottom, Modal: true, Size: ui.SizeMD,
		Head: ui.T(head), Icon: "play",
		Children: []tern.Element{ui.Text{Common: ui.Common{Key: "m"}, Spans: []ui.Span{kit.Muted(meta)}, Wrap: ui.WrapWord}},
		Foot:     ui.Row{Common: ui.Common{Key: "foot"}, Gap: ui.GapSM, Justify: ui.JustifyEnd, Children: buttons}}
}

// apply runs the confirmed status change off the input goroutine. run=false sends suppress_run.
func (v *View) apply(c *app.Ctx, run bool) {
	cf := v.confirm
	v.confirm = nil
	if cf == nil {
		return
	}
	is, _ := c.Store.Issue(cf.ident)
	id := is.ID
	if id == "" {
		id = cf.ident
	}
	status := cf.status
	q := c.Store.QueryContext()
	label := q.StatusName(status)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		_, err := c.Store.UpdateIssue(ctx, id, api.IssueUpdate{Status: &status, SuppressRun: !run})
		if err != nil {
			c.Errorf("%s → %s failed: %v", cf.ident, label, err)
			return
		}
		msg := fmt.Sprintf("%s → %s", cf.ident, label)
		if cf.runs && !run {
			msg += " (no run)"
		}
		c.Toast(msg, "success")
	}()
	c.Redraw()
}

func (v *View) askStart(c *app.Ctx, p *Plan, ident string) {
	is := v.find(p, ident)
	if is == nil {
		return
	}
	if r := p.Readiness(is); r != Ready {
		why := ""
		if r == Waiting {
			why = " on " + idents(p.OpenBlockers(is))
		}
		c.Toast(fmt.Sprintf("%s is %s%s: not startable", ident, strings.ToLower(r.Label()), why), "warning")
		return
	}
	wfs, _ := c.Store.Workflows()
	v.confirm = &confirm{act: actStart, ident: ident, status: StartStatus(is, wfs, c.Store.QueryContext()), runs: StartRuns(is, p)}
}

func (v *View) askDone(c *app.Ctx, p *Plan, ident string) {
	is := v.find(p, ident)
	if is == nil || p.Readiness(is).Settled() {
		return
	}
	wfs, _ := c.Store.Workflows()
	v.confirm = &confirm{act: actDone, ident: ident, status: DoneStatus(is, wfs, c.Store.QueryContext())}
}

func (v *View) find(p *Plan, ident string) *domain.Issue {
	for _, is := range p.ByID {
		if is.Identifier == ident {
			return is
		}
	}
	return nil
}

func (v *View) openScope(c *app.Ctx) {
	all, _ := c.Store.Issues()
	q := c.Store.QueryContext()
	score := ScopeScore(all)
	var ids []string
	for id, s := range score {
		if s > 0 {
			ids = append(ids, id)
		}
	}
	slices.SortFunc(ids, func(a, b string) int {
		if score[a] != score[b] {
			return score[b] - score[a]
		}
		return strings.Compare(a, b)
	})
	items := make([]kit.PickItem, 0, len(ids)+1)
	for _, id := range ids {
		name := id
		if pr := q.Projects[id]; pr != nil {
			name = pr.Title
		}
		items = append(items, kit.PickItem{ID: id, Label: name, Detail: fmt.Sprintf("plan score %d", score[id])})
	}
	items = append(items, kit.PickItem{ID: allScope, Label: "All projects", Detail: "every issue in the workspace"})
	v.pick = kit.OpenPick("Frontier scope", "project", items, false, v.scope)
}

// ---- keys ----

func (v *View) show(sub string) {
	if slices.Contains(subs, sub) {
		v.sub = sub
	}
}

func (v *View) Key(c *app.Ctx, k tern.Key) bool {
	if v.pick.Open() {
		if v.pick.Key(k) == kit.PickChosen {
			if ch := v.pick.Chosen(); len(ch) == 1 {
				v.scope = ch[0]
				v.sel = map[string]string{}
			}
		}
		return true
	}
	if v.confirm != nil {
		switch {
		case k.Name == "escape":
			v.confirm = nil
		case k.Name == "enter":
			v.apply(c, true)
		case k.Name == "n" && v.confirm.runs:
			v.apply(c, false)
		}
		return true
	}
	if v.panelOpen && v.panel != nil {
		if !v.panel.Capturing() && k.Name == "escape" {
			v.panelOpen = false
			return true
		}
		if v.panel.Key(c, k) {
			return true
		}
		if v.panel.Capturing() {
			return true
		}
	}
	p, ok := v.plan(c)
	if !ok {
		return false
	}
	sel := v.selected(p)
	switch {
	case k.Name == "down" || k.Name == "j":
		v.move(p, 0, 1, c)
	case k.Name == "up" || k.Name == "k":
		v.move(p, 0, -1, c)
	case k.Name == "right" || k.Name == "l":
		v.move(p, 1, 0, c)
	case k.Name == "left" || k.Name == "h":
		v.move(p, -1, 0, c)
	case k.Name == "g" && !k.Shift:
		if xs := v.order(p); len(xs) > 0 {
			v.sel[v.sub] = xs[0].Identifier
		}
	case k.Name == "g" && k.Shift:
		if xs := v.order(p); len(xs) > 0 {
			v.sel[v.sub] = xs[len(xs)-1].Identifier
		}
	case k.Name == "m":
		v.show(subMap)
	case k.Name == "e":
		v.show(subEpics)
	case k.Name == "r":
		v.show(subReady)
	case k.Name == "v":
		v.show(subs[(slices.Index(subs, v.sub)+1)%len(subs)])
	case k.Name == "enter" && sel != nil:
		v.openPanel(c, sel.Identifier)
	case k.Name == "s" && k.Shift:
		v.showSettled = !v.showSettled
	case k.Name == "s" && sel != nil:
		if v.sub == subEpics {
			if start := p.FirstReadyChild(sel); start != nil {
				v.askStart(c, p, start.Identifier)
			} else {
				c.Toast("Nothing in "+sel.Identifier+" is ready to start", "warning")
			}
		} else {
			v.askStart(c, p, sel.Identifier)
		}
	case k.Name == "d" && sel != nil && v.sub != subEpics:
		v.askDone(c, p, sel.Identifier)
	case k.Name == "p":
		v.openScope(c)
	case k.Name == "c" && len(p.Critical) > 0:
		v.show(subMap)
		v.sel[subMap] = p.Critical[0].Identifier
	default:
		return false
	}
	return true
}

// move steps the selection: in the columnar map left/right cross depth columns; everything else is a
// flat list.
func (v *View) move(p *Plan, dx, dy int, c *app.Ctx) {
	sel := v.selected(p)
	if v.sub != subMap || dx == 0 {
		xs := v.order(p)
		if len(xs) == 0 {
			return
		}
		i := slices.IndexFunc(xs, func(is *domain.Issue) bool { return sel != nil && is.ID == sel.ID })
		v.sel[v.sub] = xs[kit.Move(max(i, 0), len(xs), dy+dx)].Identifier
		return
	}
	cols := p.Columns()
	ci, ri := 0, 0
	for i, col := range cols {
		for j, is := range col.Issues {
			if sel != nil && is.ID == sel.ID {
				ci, ri = i, j
			}
		}
	}
	cj := kit.Move(ci, len(cols), dx)
	v.sel[subMap] = cols[cj].Issues[min(ri, len(cols[cj].Issues)-1)].Identifier
}

func (v *View) Hints(c *app.Ctx) []app.Hint {
	switch {
	case v.pick.Open():
		return []app.Hint{{Keys: "type", What: "filter"}, {Keys: "↑↓", What: "move"}, {Keys: "enter", What: "pick"}, {Keys: "esc", What: "cancel"}}
	case v.confirm != nil:
		h := []app.Hint{{Keys: "enter", What: "confirm"}}
		if v.confirm.runs {
			h = append(h, app.Hint{Keys: "n", What: "start without run"})
		}
		return append(h, app.Hint{Keys: "esc", What: "cancel"})
	case v.panelOpen && v.panel != nil:
		h := v.panel.Hints(c)
		if !v.panel.Capturing() {
			h = append(h, app.Hint{Keys: "esc", What: "back to frontier"})
		}
		return h
	}
	h := []app.Hint{{Keys: "↑↓←→", What: "move"}, {Keys: "enter", What: "open"}, {Keys: "s", What: "start"}, {Keys: "d", What: "done"},
		{Keys: "m/e/r", What: "map/epics/ready"}, {Keys: "p", What: "scope"}, {Keys: "⇧S", What: "settled"}, {Keys: "c", What: "critical"}}
	return h
}
