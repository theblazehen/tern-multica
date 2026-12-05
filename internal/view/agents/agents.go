// Package agents is the read-only Agents view: agents with the web's derived presence,
// owner, access, runtime, model, last active and 30-day runs; squads with leader, members and handoff
// mode; runtimes with their health. Context only: there is no management here. An agent's current work
// opens in the shared IssuePanel. Rendering (the web's collection grids and object pages) is in
// render.go, its stylesheet in agents.css.
package agents

import (
	_ "embed"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/stencil-hq/tern-sdk/go/tern"

	"github.com/theblazehen/tern-multica/internal/app"
	"github.com/theblazehen/tern-multica/internal/domain"
	"github.com/theblazehen/tern-multica/internal/kit"
	"github.com/theblazehen/tern-multica/internal/store/query"
	"github.com/theblazehen/tern-multica/internal/view/search"
)

//go:embed agents.css
var css string

func init() {
	app.RegisterView("agents", func() app.View { return newView() })
	app.RegisterStyle("50-agents", css)
}

var tabs = []string{"agents", "squads", "runtimes"}

type view struct {
	mu     sync.Mutex
	tab    string
	sel    map[string]string // tab → selected row id
	detail bool              // focus on the detail (compact drill-in, task cursor)
	task   string            // selected work item (issue id) in the agent detail
	panel  app.IssuePanel
	issue  bool // the panel is showing
	srch   *search.Overlay
	// gridSize is how many grid rows the last render had room for (set at the top of Render).
	gridSize int
	// selName is the selected agent's or squad's name for the breadcrumb (set while rendering).
	selName string
}

func newView() *view {
	return &view{tab: "agents", sel: map[string]string{}, srch: search.New()}
}

func (*view) ID() string    { return "agents" }
func (*view) Title() string { return "Agents" }

func (v *view) Badge(c *app.Ctx) string {
	snap, st := c.Store.TaskSnapshot()
	if !st.Loaded {
		return ""
	}
	n := 0
	for i := range snap {
		if snap[i].Status == "running" {
			n++
		}
	}
	if n == 0 {
		return ""
	}
	return fmt.Sprintf("%d running", n)
}

func (v *view) Capturing() bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.srch.Capturing() || (v.issue && v.panel != nil && v.panel.Capturing())
}

func (v *view) Open(c *app.Ctx, ident string) bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.openIssue(c, ident)
}

func (v *view) openIssue(c *app.Ctx, ident string) bool {
	if ident == "" || app.NewIssuePanel == nil {
		return false
	}
	if v.panel == nil {
		v.panel = app.NewIssuePanel()
	}
	v.panel.Open(c, ident)
	v.issue = true
	return true
}

// ---- rows ----

type agentRow struct {
	a        *domain.Agent
	rt       *domain.Runtime
	p        presence
	tasks    []domain.Task
	runs     int
	lastDays int // -1: no activity in 30 days
}

func agentRows(c *app.Ctx, now time.Time) ([]agentRow, error, bool) {
	agents, st := c.Store.Agents()
	if !st.Loaded {
		return nil, st.Err, false
	}
	runtimes, _ := c.Store.Runtimes()
	snap, _ := c.Store.TaskSnapshot()
	counts, _ := c.Store.AgentRunCounts()
	activity, _ := c.Store.AgentActivity()
	rts := map[string]*domain.Runtime{}
	for i := range runtimes {
		rts[runtimes[i].ID] = &runtimes[i]
	}
	byAgent := map[string][]domain.Task{}
	for _, t := range snap {
		byAgent[t.AgentID] = append(byAgent[t.AgentID], t)
	}
	runs := map[string]int{}
	for _, r := range counts {
		runs[r.AgentID] = r.RunCount
	}
	var out []agentRow
	for i := range agents {
		a := &agents[i]
		if !a.ArchivedAt.IsZero() {
			continue
		}
		rt := rts[a.RuntimeID]
		out = append(out, agentRow{a: a, rt: rt, p: derivePresence(a, rt, byAgent[a.ID], now), tasks: byAgent[a.ID],
			runs: runs[a.ID], lastDays: lastActiveDays(activity, a.ID, now)})
	}
	sortAgents(out)
	return out, nil, true
}

// sortAgents is the web's default sort (last active, most recent first; never-active last; runs, then
// name break ties).
func sortAgents(rows []agentRow) {
	slices.SortStableFunc(rows, func(x, y agentRow) int {
		dx, dy := x.lastDays, y.lastDays
		if dx < 0 {
			dx = 1 << 30
		}
		if dy < 0 {
			dy = 1 << 30
		}
		if dx != dy {
			return dx - dy
		}
		if x.runs != y.runs {
			return y.runs - x.runs
		}
		return strings.Compare(strings.ToLower(x.a.Name), strings.ToLower(y.a.Name))
	})
}

// orderTasks splits an agent's snapshot tasks the way the detail page lists them: "Now" (active tasks:
// running, queued, dispatched, waiting) and "Recent work" (the rest), each newest first. The detail's
// keyboard cursor walks them in this order.
func orderTasks(tasks []domain.Task) (active, recent []domain.Task) {
	sorted := slices.Clone(tasks)
	slices.SortStableFunc(sorted, func(x, y domain.Task) int { return y.CreatedAt.Compare(x.CreatedAt.Time) })
	for _, t := range sorted {
		if t.Active() {
			active = append(active, t)
		} else {
			recent = append(recent, t)
		}
	}
	return active, recent
}

func lastActiveText(d int) string {
	switch {
	case d < 0:
		return "No activity (30d)"
	case d == 0:
		return "Today"
	case d == 1:
		return "1 day ago"
	}
	return fmt.Sprintf("%d days ago", d)
}

func runtimeLabel(rt *domain.Runtime) string {
	if rt == nil {
		return "—"
	}
	return rt.DisplayName()
}

func ownerName(q *query.Context, id *string) string {
	if id == nil || *id == "" {
		return "—"
	}
	if m := q.Members[*id]; m != nil {
		return m.Name
	}
	return (*id)[:min(8, len(*id))]
}

func (v *view) pickSel(ids []string) string {
	cur := v.sel[v.tab]
	if slices.Contains(ids, cur) {
		return cur
	}
	if len(ids) > 0 {
		return ids[0]
	}
	return ""
}

func (v *view) openTask(c *app.Ctx) {
	issueID, _, _ := strings.Cut(v.task, "|")
	if issueID == "" {
		return
	}
	ident := issueRef(c, "", issueID)
	if !v.openIssue(c, ident) {
		c.Navigate("list", ident)
	}
}

// issueRef is a task's issue identifier: the task's own, else the cached issue's, else the uuid (which
// the panel and the server also accept); "" without an issue.
func issueRef(c *app.Ctx, ident, issueID string) string {
	if ident != "" || issueID == "" {
		return ident
	}
	if is, _ := c.Store.Issue(issueID); is.Identifier != "" {
		return is.Identifier
	}
	return issueID
}

// currentWork is the task an agent is working on: its newest running task, else its newest other active
// (queued, dispatched, waiting) one. Tasks without an issue (chat sessions) never count.
func currentWork(tasks []domain.Task) (domain.Task, bool) {
	var best domain.Task
	found, running := false, false
	for i := range tasks {
		t := &tasks[i]
		if t.IssueID == "" || !t.Active() {
			continue
		}
		r := t.Status == domain.TaskRunning
		if !found || (r && !running) || (r == running && t.CreatedAt.After(best.CreatedAt.Time)) {
			best, found, running = *t, true, r
		}
	}
	return best, found
}

// Selected implements app.Selector: the issue open in the panel while it shows, else the work row under
// the detail cursor, else the selected agent's current work; "" on the squads and runtimes tabs.
func (v *view) Selected(c *app.Ctx) string {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.issue && v.panel != nil && v.panel.Ident() != "" {
		return v.panel.Ident()
	}
	if v.tab != "agents" {
		return ""
	}
	if v.detail && slices.Contains(v.taskIDs(c), v.task) {
		issueID, _, _ := strings.Cut(v.task, "|")
		return issueRef(c, "", issueID)
	}
	rows, _, _ := agentRows(c, c.Store.Now())
	ids := make([]string, len(rows))
	for i, r := range rows {
		ids[i] = r.a.ID
	}
	sel := v.pickSel(ids)
	for _, r := range rows {
		if r.a.ID == sel {
			if t, ok := currentWork(r.tasks); ok {
				return issueRef(c, t.IssueIdentifier, t.IssueID)
			}
		}
	}
	return ""
}

func orDash(s string) string {
	if strings.TrimSpace(s) == "" {
		return "—"
	}
	return s
}

func when(t domain.Time, now time.Time) string {
	if t.IsZero() {
		return "—"
	}
	if t.Before(now) {
		if now.Sub(t.Time) < time.Minute {
			return "just now"
		}
		return kit.Ago(t.Time, now) + " ago"
	}
	return t.Local().Format("Mon 15:04")
}

// ---- keys ----

func (v *view) Key(c *app.Ctx, k tern.Key) bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.srch.Capturing() {
		return v.srch.Key(c, k)
	}
	if v.issue && v.panel != nil {
		if v.panel.Capturing() || v.panel.Key(c, k) {
			return true
		}
		if k.Name == "escape" || k.Name == "h" || k.Name == "left" || k.Name == "backspace" {
			v.issue = false
			return true
		}
		return false
	}
	name := keyName(k)
	switch name {
	case "/":
		v.srch.Open(c)
		return true
	case "a", "s", "r":
		v.tab = map[string]string{"a": "agents", "s": "squads", "r": "runtimes"}[name]
		v.detail = false
		return true
	}
	ids := v.ids(c)
	if v.detail && v.tab == "agents" {
		tasks := v.taskIDs(c)
		switch name {
		case "j", "down":
			if len(tasks) > 0 {
				v.task = tasks[kit.Move(indexOf(tasks, v.task), len(tasks), 1)]
			}
		case "k", "up":
			if len(tasks) > 0 {
				v.task = tasks[kit.Move(max(indexOf(tasks, v.task), 0), len(tasks), -1)]
			}
		case "enter", "l", "right":
			v.openTask(c)
		case "escape", "h", "left", "backspace":
			v.detail, v.task = false, ""
		default:
			return false
		}
		return true
	}
	if len(ids) == 0 {
		return false
	}
	cur := max(indexOf(ids, v.sel[v.tab]), 0)
	switch name {
	case "j", "down":
		v.sel[v.tab] = ids[kit.Move(cur, len(ids), 1)]
	case "k", "up":
		v.sel[v.tab] = ids[kit.Move(cur, len(ids), -1)]
	case "g", "home":
		v.sel[v.tab] = ids[0]
	case "G", "end":
		v.sel[v.tab] = ids[len(ids)-1]
	case "enter", "l", "right":
		if v.tab == "runtimes" {
			return false
		}
		v.detail = true
		if v.tab == "agents" {
			if ts := v.taskIDs(c); indexOf(ts, v.task) < 0 {
				v.task = ""
				if len(ts) > 0 {
					v.task = ts[0]
				}
			}
		}
	case "escape", "h", "left", "backspace":
		if !v.detail {
			return false
		}
		v.detail = false
	default:
		return false
	}
	return true
}

// keyName is the key as typed for single printable characters ("G" for shift+g), else its name.
func keyName(k tern.Key) string {
	if r := []rune(k.Text); len(r) == 1 && !k.Ctrl && !k.Alt && !k.Meta && unicode.IsPrint(r[0]) && !unicode.IsSpace(r[0]) {
		return k.Text
	}
	return k.Name
}

func indexOf(xs []string, x string) int {
	for i, y := range xs {
		if y == x {
			return i
		}
	}
	return -1
}

func (v *view) ids(c *app.Ctx) []string {
	var ids []string
	switch v.tab {
	case "squads":
		ss, _ := c.Store.Squads()
		for _, s := range ss {
			if s.ArchivedAt.IsZero() {
				ids = append(ids, s.ID)
			}
		}
	case "runtimes":
		rs, _ := c.Store.Runtimes()
		for _, r := range rs {
			ids = append(ids, r.ID)
		}
	default:
		rows, _, _ := agentRows(c, c.Store.Now())
		for _, r := range rows {
			ids = append(ids, r.a.ID)
		}
	}
	return ids
}

// taskIDs are the selected agent's work rows in display order (Now, then Recent work).
func (v *view) taskIDs(c *app.Ctx) []string {
	rows, _, _ := agentRows(c, c.Store.Now())
	sel := v.sel["agents"]
	if sel == "" && len(rows) > 0 {
		sel = rows[0].a.ID // implicit selection: the first row until the user moves
	}
	for _, r := range rows {
		if r.a.ID != sel {
			continue
		}
		active, recent := orderTasks(r.tasks)
		out := make([]string, 0, len(r.tasks))
		for _, t := range append(active, recent...) {
			out = append(out, t.IssueID+"|"+t.ID)
		}
		return out
	}
	return nil
}

func (v *view) Hints(c *app.Ctx) []app.Hint {
	v.mu.Lock()
	defer v.mu.Unlock()
	switch {
	case v.srch.Capturing():
		return v.srch.Hints(c)
	case v.issue && v.panel != nil:
		return append(v.panel.Hints(c), app.Hint{Keys: "esc", What: "back to agents"})
	case v.detail && v.tab == "agents":
		return []app.Hint{{Keys: "j/k", What: "move"}, {Keys: "enter", What: "open issue"}, {Keys: "esc", What: "back"}}
	case v.detail:
		return []app.Hint{{Keys: "esc", What: "back"}}
	}
	h := []app.Hint{{Keys: "j/k", What: "move"}}
	if v.tab != "runtimes" {
		h = append(h, app.Hint{Keys: "enter", What: "details"})
	}
	return append(h, app.Hint{Keys: "a/s/r", What: "agents/squads/runtimes"}, app.Hint{Keys: "/", What: "search"})
}

func (v *view) Overlay(c *app.Ctx, sz app.Size) tern.Element {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.srch.Capturing() {
		return v.srch.Overlay(c, sz)
	}
	if v.issue && v.panel != nil {
		return v.panel.Overlay(c, sz)
	}
	return nil
}
