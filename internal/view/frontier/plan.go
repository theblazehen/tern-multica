// Package frontier is the readiness map: which planned issues can start right now, what they unblock,
// and the longest chain of open work (the critical path), drawn from the shared store with the
// IssuePanel and Tern's kinds.
package frontier

import (
	"slices"
	"strings"

	"github.com/theblazehen/tern-multica/internal/domain"
	"github.com/theblazehen/tern-multica/internal/store/query"
)

// Readiness is what an issue in the plan is waiting for.
type Readiness int

const (
	Ready     Readiness = iota // unblocked, not started, not running: the frontier
	Running                    // in a started status, or an agent run is active on it
	Human                      // in review or blocked: waiting on a person
	Waiting                    // open blockers
	Done                       // done category
	Cancelled                  // closed category
)

// Label is the readiness as a word.
func (r Readiness) Label() string {
	return [...]string{"Ready", "Running", "Needs you", "Waiting", "Done", "Cancelled"}[r]
}

// Settled reports done or cancelled.
func (r Readiness) Settled() bool { return r == Done || r == Cancelled }

// Plan is the readiness model of one scope (a project, or every project).
type Plan struct {
	q       *query.Context
	ByID    map[string]*domain.Issue
	Scope   []*domain.Issue
	Epics   []*domain.Issue // scope issues with sub-issues
	Planned []*domain.Issue // sub-issues and either end of a blocked_by edge (epics excluded)
	Nodes   []*domain.Issue // Planned minus settled work that explains nobody's readiness (unless ShowSettled)
	// Critical is the longest chain of open work, first step first (nil when no chain has 2+ steps).
	Critical []*domain.Issue
	// Recurring are loose todo issues labelled "Recurring" (cron-woken jobs): counted, never listed.
	Recurring []*domain.Issue

	children   map[string][]*domain.Issue
	blockers   map[string][]*domain.Issue
	dependents map[string][]*domain.Issue
	depth      map[string]int
	chain      map[string]int
	crit       map[string]bool
	ready      []*domain.Issue
}

// NewPlan derives the plan for project (""= all projects) from every cached issue. q supplies status
// categories and the live run set; showSettled keeps settled planned issues in Nodes.
func NewPlan(all []domain.Issue, project string, q *query.Context, showSettled bool) *Plan {
	p := &Plan{q: q, ByID: make(map[string]*domain.Issue, len(all)), children: map[string][]*domain.Issue{},
		blockers: map[string][]*domain.Issue{}, dependents: map[string][]*domain.Issue{},
		depth: map[string]int{}, chain: map[string]int{}, crit: map[string]bool{}}
	for i := range all {
		is := &all[i]
		p.ByID[is.ID] = is
	}
	for i := range all {
		is := &all[i]
		if par := is.Parent(); par != "" && p.ByID[par] != nil {
			p.children[par] = append(p.children[par], is)
		}
		if project == "" || is.Project() == project {
			p.Scope = append(p.Scope, is)
		}
	}
	inScope := map[string]bool{}
	for _, is := range p.Scope {
		inScope[is.ID] = true
	}
	for _, is := range p.Scope {
		for _, b := range is.BlockedBy {
			bi := p.ByID[b.ID]
			if bi == nil || bi.ID == is.ID {
				continue
			}
			p.blockers[is.ID] = append(p.blockers[is.ID], bi)
			p.dependents[bi.ID] = append(p.dependents[bi.ID], is)
		}
	}
	epic := map[string]bool{}
	for _, is := range p.Scope {
		if len(p.children[is.ID]) > 0 {
			p.Epics = append(p.Epics, is)
			epic[is.ID] = true
		}
	}
	seen := map[string]bool{}
	add := func(is *domain.Issue) {
		if !seen[is.ID] && !epic[is.ID] {
			seen[is.ID] = true
			p.Planned = append(p.Planned, is)
		}
	}
	for _, is := range p.Scope {
		if is.Parent() != "" || len(p.blockers[is.ID]) > 0 || len(p.dependents[is.ID]) > 0 {
			add(is)
		}
	}
	for _, is := range slices.Clone(p.Planned) { // a blocker outside the scope still shapes readiness
		for _, b := range p.blockers[is.ID] {
			if !inScope[b.ID] {
				add(b)
			}
		}
	}
	for _, is := range p.Planned {
		if showSettled || !p.Readiness(is).Settled() || slices.ContainsFunc(p.dependents[is.ID], func(d *domain.Issue) bool { return !p.Readiness(d).Settled() }) {
			p.Nodes = append(p.Nodes, is)
		}
	}
	p.Critical = p.criticalPath()
	for _, c := range p.Critical {
		p.crit[c.ID] = true
	}
	p.ready = p.readyList(epic)
	return p
}

// category is the stored 4-value category (unstarted|started|done|closed).
func (p *Plan) category(is *domain.Issue) string {
	if p.q != nil {
		if c := p.q.Category(is); c != "" {
			return c
		}
	}
	switch is.Category() {
	case domain.CategoryDone:
		return "done"
	case domain.CategoryCancelled:
		return "closed"
	case domain.CategoryInProgress, domain.CategoryInReview, domain.CategoryBlocked:
		return "started"
	}
	return "unstarted"
}

func (p *Plan) settled(is *domain.Issue) bool {
	c := p.category(is)
	return c == "done" || c == "closed"
}

// Readiness of one issue.
func (p *Plan) Readiness(is *domain.Issue) Readiness {
	switch p.category(is) {
	case "done":
		return Done
	case "closed":
		return Cancelled
	}
	switch is.Category() {
	case domain.CategoryInReview, domain.CategoryBlocked:
		return Human
	}
	if p.category(is) == "started" || (p.q != nil && p.q.Active[is.ID]) {
		return Running
	}
	if len(p.OpenBlockers(is)) > 0 {
		return Waiting
	}
	return Ready
}

// Children are an issue's sub-issues (any scope).
func (p *Plan) Children(is *domain.Issue) []*domain.Issue { return p.children[is.ID] }

// OpenBlockers are the blockers that are not settled.
func (p *Plan) OpenBlockers(is *domain.Issue) []*domain.Issue {
	var out []*domain.Issue
	for _, b := range p.blockers[is.ID] {
		if !p.settled(b) {
			out = append(out, b)
		}
	}
	return out
}

// CancelledBlockers are prerequisites that were cancelled (plan rot: the dependent is unblocked on paper).
func (p *Plan) CancelledBlockers(is *domain.Issue) []*domain.Issue {
	var out []*domain.Issue
	for _, b := range p.blockers[is.ID] {
		if p.category(b) == "closed" {
			out = append(out, b)
		}
	}
	return out
}

// OpenDependents are the open issues directly waiting on is.
func (p *Plan) OpenDependents(is *domain.Issue) []*domain.Issue {
	var out []*domain.Issue
	for _, d := range p.dependents[is.ID] {
		if !p.settled(d) {
			out = append(out, d)
		}
	}
	return out
}

// Depth is the longest blocker chain below is (0 = no blockers). Cycles count as depth 0 at the repeat.
func (p *Plan) Depth(is *domain.Issue) int { return p.depthOf(is, map[string]bool{}) }

func (p *Plan) depthOf(is *domain.Issue, seen map[string]bool) int {
	if d, ok := p.depth[is.ID]; ok {
		return d
	}
	if seen[is.ID] {
		return 0
	}
	seen[is.ID] = true
	d := 0
	for _, b := range p.blockers[is.ID] {
		d = max(d, 1+p.depthOf(b, seen))
	}
	delete(seen, is.ID)
	p.depth[is.ID] = d
	return d
}

// Chain is the number of open steps from the frontier up to and including is (0 when settled).
func (p *Plan) Chain(is *domain.Issue) int { return p.chainOf(is, map[string]bool{}) }

func (p *Plan) chainOf(is *domain.Issue, seen map[string]bool) int {
	if p.settled(is) || seen[is.ID] {
		return 0
	}
	if c, ok := p.chain[is.ID]; ok {
		return c
	}
	seen[is.ID] = true
	c := 1
	for _, b := range p.OpenBlockers(is) {
		c = max(c, 1+p.chainOf(b, seen))
	}
	delete(seen, is.ID)
	p.chain[is.ID] = c
	return c
}

// Unblocks are the open issues that transitively wait on is.
func (p *Plan) Unblocks(is *domain.Issue) []*domain.Issue {
	var out []*domain.Issue
	seen := map[string]bool{is.ID: true}
	stack := slices.Clone(p.dependents[is.ID])
	for len(stack) > 0 {
		d := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if seen[d.ID] || p.settled(d) {
			continue
		}
		seen[d.ID] = true
		out = append(out, d)
		stack = append(stack, p.dependents[d.ID]...)
	}
	slices.SortFunc(out, func(a, b *domain.Issue) int { return a.Number - b.Number })
	return out
}

// IsCritical reports whether is lies on the critical path.
func (p *Plan) IsCritical(is *domain.Issue) bool { return p.crit[is.ID] }

// criticalPath ends at the open issue with the longest chain (ties: a leaf that unblocks nothing, then
// the lowest number) and walks down the longest open blocker each step (ties prefer a ready blocker).
func (p *Plan) criticalPath() []*domain.Issue {
	var end *domain.Issue
	better := func(a, b *domain.Issue) bool { // a beats b as the path's end
		ca, cb := p.Chain(a), p.Chain(b)
		if ca != cb {
			return ca > cb
		}
		la, lb := len(p.Unblocks(a)) == 0, len(p.Unblocks(b)) == 0
		if la != lb {
			return la
		}
		return a.Number < b.Number
	}
	for _, is := range p.Planned {
		if p.settled(is) {
			continue
		}
		if end == nil || better(is, end) {
			end = is
		}
	}
	if end == nil || p.Chain(end) < 2 {
		return nil
	}
	path := []*domain.Issue{end}
	onPath := map[string]bool{end.ID: true}
	for {
		var next *domain.Issue
		for _, b := range p.OpenBlockers(path[len(path)-1]) {
			if onPath[b.ID] {
				continue
			}
			if next == nil || p.Chain(b) > p.Chain(next) || (p.Chain(b) == p.Chain(next) && p.Readiness(b) == Ready && p.Readiness(next) != Ready) {
				next = b
			}
		}
		if next == nil {
			break
		}
		onPath[next.ID] = true
		path = append(path, next)
	}
	slices.Reverse(path)
	return path
}

// Frontier is the planned issues that are ready.
func (p *Plan) Frontier() []*domain.Issue {
	var out []*domain.Issue
	for _, is := range p.Planned {
		if p.Readiness(is) == Ready {
			out = append(out, is)
		}
	}
	return out
}

// Column is one dependency depth of the map.
type Column struct {
	Depth  int
	Issues []*domain.Issue
}

// Columns groups Nodes by depth; within a column: readiness (ready first), critical first, most
// unblocking first, then title.
func (p *Plan) Columns() []Column {
	by := map[int][]*domain.Issue{}
	for _, is := range p.Nodes {
		d := p.Depth(is)
		by[d] = append(by[d], is)
	}
	var out []Column
	for d, xs := range by {
		slices.SortStableFunc(xs, func(a, b *domain.Issue) int {
			if ra, rb := p.Readiness(a), p.Readiness(b); ra != rb {
				return int(ra) - int(rb)
			}
			if ca, cb := p.crit[a.ID], p.crit[b.ID]; ca != cb {
				if ca {
					return -1
				}
				return 1
			}
			if ua, ub := len(p.Unblocks(a)), len(p.Unblocks(b)); ua != ub {
				return ub - ua
			}
			return strings.Compare(a.Title, b.Title)
		})
		out = append(out, Column{Depth: d, Issues: xs})
	}
	slices.SortFunc(out, func(a, b Column) int { return a.Depth - b.Depth })
	return out
}

// ReadyNow is the frontier plus loose todo work in scope (no edges, no parent, not running), critical
// first, then most unblocking, todo before backlog, priority, oldest activity first. Recurring jobs
// are left out (see Recurring).
func (p *Plan) ReadyNow() []*domain.Issue { return p.ready }

func (p *Plan) readyList(epic map[string]bool) []*domain.Issue {
	planned := map[string]bool{}
	for _, is := range p.Planned {
		planned[is.ID] = true
	}
	xs := p.Frontier()
	for _, is := range p.Scope {
		if planned[is.ID] || epic[is.ID] || is.Category() != domain.CategoryTodo || p.Readiness(is) != Ready {
			continue
		}
		if recurring(is) {
			p.Recurring = append(p.Recurring, is)
			continue
		}
		xs = append(xs, is)
	}
	slices.SortStableFunc(xs, func(a, b *domain.Issue) int {
		if ca, cb := p.crit[a.ID], p.crit[b.ID]; ca != cb {
			if ca {
				return -1
			}
			return 1
		}
		if ua, ub := len(p.Unblocks(a)), len(p.Unblocks(b)); ua != ub {
			return ub - ua
		}
		if ta, tb := a.Category() == domain.CategoryTodo, b.Category() == domain.CategoryTodo; ta != tb {
			if ta {
				return -1
			}
			return 1
		}
		if pa, pb := a.Priority.Rank(), b.Priority.Rank(); pa != pb {
			return pa - pb
		}
		return a.LastActivityAt.Compare(b.LastActivityAt.Time)
	})
	return xs
}

func recurring(is *domain.Issue) bool {
	if is.Labels == nil {
		return false
	}
	for _, l := range *is.Labels {
		if strings.EqualFold(l.Name, "recurring") {
			return true
		}
	}
	return false
}

// EpicParts counts an epic's children by readiness.
func (p *Plan) EpicParts(e *domain.Issue) map[Readiness]int {
	out := map[Readiness]int{}
	for _, c := range p.children[e.ID] {
		out[p.Readiness(c)]++
	}
	return out
}

// FirstReadyChild is the first ready sub-issue of an epic by number, or nil.
func (p *Plan) FirstReadyChild(e *domain.Issue) *domain.Issue {
	var best *domain.Issue
	for _, c := range p.children[e.ID] {
		if p.Readiness(c) == Ready && (best == nil || c.Number < best.Number) {
			best = c
		}
	}
	return best
}

// ScopeScore ranks projects for the scope picker: 3 per blocked_by edge, 1 per sub-issue.
func ScopeScore(all []domain.Issue) map[string]int {
	out := map[string]int{}
	for i := range all {
		is := &all[i]
		if is.Project() == "" {
			continue
		}
		out[is.Project()] += 3*len(is.BlockedBy) + btoi(is.Parent() != "")
	}
	return out
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

// StartStatus is the status "start" moves an issue to: the first started step of the workflow that
// covers the issue's project (else the default workflow), else the first started status in the catalog,
// else in_progress.
func StartStatus(is *domain.Issue, workflows []domain.Workflow, q *query.Context) string {
	started := func(key string) bool {
		if q == nil {
			return key == "in_progress"
		}
		return q.Category(&domain.Issue{Status: key}) == "started"
	}
	var wf *domain.Workflow
	for i := range workflows {
		w := &workflows[i]
		if is.Project() != "" && slices.Contains(w.ProjectIDs, is.Project()) {
			wf = w
			break
		}
		if w.IsDefault && wf == nil {
			wf = w
		}
	}
	if wf != nil {
		for _, s := range wf.Steps {
			if started(s.StatusKey) {
				return s.StatusKey
			}
		}
	}
	if q != nil {
		for _, k := range q.StatusOrder() {
			if started(k) {
				return k
			}
		}
	}
	return "in_progress"
}

// DoneStatus is the first done-category status (workflow, then catalog), else "done".
func DoneStatus(is *domain.Issue, workflows []domain.Workflow, q *query.Context) string {
	if q == nil {
		return "done"
	}
	isDone := func(key string) bool { return q.Category(&domain.Issue{Status: key}) == "done" }
	for i := range workflows {
		w := &workflows[i]
		if (is.Project() != "" && slices.Contains(w.ProjectIDs, is.Project())) || w.IsDefault {
			for _, s := range w.Steps {
				if isDone(s.StatusKey) {
					return s.StatusKey
				}
			}
		}
	}
	for _, k := range q.StatusOrder() {
		if isDone(k) {
			return k
		}
	}
	return "done"
}

// StartRuns reports whether moving is to a started status would make the server enqueue an agent run
// (server/internal/service/issue_trigger.go WillEnqueueRun: agent/squad assignee, leaving the fixed
// backlog key, no open blockers).
func StartRuns(is *domain.Issue, p *Plan) bool {
	typ, _ := is.Assignee()
	if typ != domain.ActorAgent && typ != domain.ActorSquad {
		return false
	}
	if is.Status != "backlog" {
		return false
	}
	return p == nil || len(p.OpenBlockers(is)) == 0
}
