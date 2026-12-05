// Package query is the pure filter/sort/group engine. It evaluates the web UI's TableQuery
// (domain.TableQuery: the spec the web posts to /api/issues/table/*) over issues in memory, with
// the server's semantics (server/internal/handler/issue_table_*.go, mirrored client-side in
// packages/views/issues/utils/filter.ts and sort.ts). The store uses it for fixture/offline data
// and the fixture replay serves /api/issues/table/* with it. No I/O, no UI imports.
package query

import (
	"slices"
	"strings"
	"time"

	"github.com/theblazehen/tern-multica/internal/domain"
)

// Context is the workspace knowledge the predicates need beyond the issue row.
type Context struct {
	Me  string    // viewer user id (relations, my scope)
	Now time.Time // viewer's local now; Today() derives from it

	Statuses   []domain.IssueStatus // catalog (order + category); archived included
	Projects   map[string]*domain.Project
	Labels     map[string]*domain.Label
	Properties map[string]*domain.PropertyDef
	Agents     map[string]*domain.Agent
	Squads     map[string]*domain.Squad
	Members    map[string]*domain.Member // keyed by user id

	// Run state: issues with a running task (agent running filter / working_only), issues with
	// any active task (queued/dispatched/running/waiting: the complement is "idle"), and the
	// agents running on each issue (working_agents facet).
	Running     map[string]bool
	Active      map[string]bool
	RunningBy   map[string][]string
	Unread      map[string]bool
	Subscribed  map[string]bool
	statusIndex map[string]int
	statusCat   map[string]string
}

// Today is the viewer's local date (YYYY-MM-DD).
func (c *Context) Today() string {
	if c.Now.IsZero() {
		return time.Now().Format("2006-01-02")
	}
	return c.Now.Format("2006-01-02")
}

// Built-in statuses in board order and their stored categories (config/status.ts).
var builtinStatuses = []string{"backlog", "todo", "in_progress", "in_review", "blocked", "done", "cancelled"}

var builtinCategory = map[string]string{
	"backlog": "unstarted", "todo": "unstarted",
	"in_progress": "started", "in_review": "started", "blocked": "started",
	"done": "done", "cancelled": "closed",
}

var categoryRank = map[string]int{"unstarted": 0, "started": 1, "done": 2, "closed": 3}

// normalizeCategory maps legacy aliases and 7-value wire categories onto the stored 4 values.
func normalizeCategory(c string) string {
	switch c {
	case "completed":
		return "done"
	case "canceled", "cancelled":
		return "closed"
	}
	if v, ok := builtinCategory[c]; ok {
		return v
	}
	return c
}

func builtinRank(key string) int {
	for i, k := range builtinStatuses {
		if k == key {
			return i
		}
	}
	return len(builtinStatuses)
}

// StatusOrder returns the catalog's status keys in board order: category rank
// (unstarted<started<done<closed), then position, system before custom, built-in order, key.
// Without a catalog the built-in order is used.
func (c *Context) StatusOrder() []string {
	c.index()
	if len(c.Statuses) == 0 {
		return append([]string(nil), builtinStatuses...)
	}
	keys := make([]string, 0, len(c.Statuses))
	for _, s := range c.Statuses {
		keys = append(keys, s.Key)
	}
	return keys
}

func (c *Context) index() {
	if c.statusIndex != nil {
		return
	}
	c.statusIndex, c.statusCat = map[string]int{}, map[string]string{}
	sorted := append([]domain.IssueStatus(nil), c.Statuses...)
	less := func(a, b domain.IssueStatus) bool {
		ca, cb := categoryRank[normalizeCategory(a.Category)], categoryRank[normalizeCategory(b.Category)]
		if ca != cb {
			return ca < cb
		}
		if a.Position != b.Position {
			return a.Position < b.Position
		}
		if a.IsSystem != b.IsSystem {
			return a.IsSystem
		}
		if ra, rb := builtinRank(a.Key), builtinRank(b.Key); ra != rb {
			return ra < rb
		}
		return a.Key < b.Key
	}
	slices.SortStableFunc(sorted, func(a, b domain.IssueStatus) int {
		switch {
		case less(a, b):
			return -1
		case less(b, a):
			return 1
		}
		return 0
	})
	c.Statuses = sorted
	for i, s := range sorted {
		c.statusIndex[s.Key] = i
		c.statusCat[s.Key] = normalizeCategory(s.Category)
	}
}

// StatusRank is the board position of a status key (unknown keys sort last).
func (c *Context) StatusRank(key string) int {
	c.index()
	if len(c.Statuses) == 0 {
		return builtinRank(key)
	}
	if i, ok := c.statusIndex[key]; ok {
		return i
	}
	return 100000
}

// Category returns the stored category (unstarted|started|done|closed) of an issue: the catalog
// entry, else the issue's status_category, else the built-in map; "" when unknown.
func (c *Context) Category(is *domain.Issue) string {
	c.index()
	if cat, ok := c.statusCat[is.Status]; ok {
		return cat
	}
	if is.StatusCategory != "" {
		return normalizeCategory(string(is.StatusCategory))
	}
	return builtinCategory[is.Status]
}

// StatusName is the display name: catalog name, built-in label, key.
func (c *Context) StatusName(key string) string {
	for _, s := range c.Statuses {
		if s.Key == key && s.Name != "" {
			return s.Name
		}
	}
	switch key {
	case "backlog":
		return "Backlog"
	case "todo":
		return "Todo"
	case "in_progress":
		return "In Progress"
	case "in_review":
		return "In Review"
	case "blocked":
		return "Blocked"
	case "done":
		return "Done"
	case "cancelled":
		return "Cancelled"
	}
	return key
}

// ActorName resolves a display name for member (user id)/agent/squad.
func (c *Context) ActorName(typ, id string) string {
	switch typ {
	case domain.ActorMember:
		if m := c.Members[id]; m != nil {
			return m.Name
		}
	case domain.ActorAgent:
		if a := c.Agents[id]; a != nil {
			return a.Name
		}
	case domain.ActorSquad:
		if s := c.Squads[id]; s != nil {
			return s.Name
		}
	}
	return ""
}

// ownsAgent reports whether the viewer owns agent id.
func (c *Context) ownsAgent(id string) bool {
	a := c.Agents[id]
	return a != nil && a.OwnerID != nil && c.Me != "" && *a.OwnerID == c.Me
}

// involved: assignee is an agent the viewer owns or a squad led by such an agent.
func (c *Context) involved(is *domain.Issue) bool {
	typ, id := is.Assignee()
	switch typ {
	case domain.ActorAgent:
		return c.ownsAgent(id)
	case domain.ActorSquad:
		if s := c.Squads[id]; s != nil {
			return c.ownsAgent(s.LeaderID)
		}
	}
	return false
}

func lower(s string) string { return strings.ToLower(s) }

// Catalog is the raw workspace data a Context is built from.
type Catalog struct {
	Me         string
	Now        time.Time
	Statuses   []domain.IssueStatus
	Projects   []domain.Project
	Labels     []domain.Label
	Properties []domain.PropertyDef
	Agents     []domain.Agent
	Squads     []domain.Squad
	Members    []domain.Member
	Tasks      []domain.Task // active tasks (agent-task-snapshot); finished ones are ignored
	Unread     []string
	Subscribed []string
}

// NewContext indexes a catalog.
func NewContext(cat Catalog) *Context {
	c := &Context{Me: cat.Me, Now: cat.Now, Statuses: append([]domain.IssueStatus(nil), cat.Statuses...),
		Projects: map[string]*domain.Project{}, Labels: map[string]*domain.Label{}, Properties: map[string]*domain.PropertyDef{},
		Agents: map[string]*domain.Agent{}, Squads: map[string]*domain.Squad{}, Members: map[string]*domain.Member{},
		Unread: map[string]bool{}, Subscribed: map[string]bool{}}
	for i := range cat.Projects {
		c.Projects[cat.Projects[i].ID] = &cat.Projects[i]
	}
	for i := range cat.Labels {
		c.Labels[cat.Labels[i].ID] = &cat.Labels[i]
	}
	for i := range cat.Properties {
		c.Properties[cat.Properties[i].ID] = &cat.Properties[i]
	}
	for i := range cat.Agents {
		c.Agents[cat.Agents[i].ID] = &cat.Agents[i]
	}
	for i := range cat.Squads {
		c.Squads[cat.Squads[i].ID] = &cat.Squads[i]
	}
	for i := range cat.Members {
		c.Members[cat.Members[i].UserID] = &cat.Members[i]
	}
	for _, id := range cat.Unread {
		c.Unread[id] = true
	}
	for _, id := range cat.Subscribed {
		c.Subscribed[id] = true
	}
	c.SetTasks(cat.Tasks)
	return c
}

// SetTasks derives Running/Active/RunningBy from task rows.
func (c *Context) SetTasks(tasks []domain.Task) {
	c.Running, c.Active, c.RunningBy = map[string]bool{}, map[string]bool{}, map[string][]string{}
	for i := range tasks {
		t := &tasks[i]
		if t.IssueID == "" || !t.Active() {
			continue
		}
		c.Active[t.IssueID] = true
		if t.Status == domain.TaskRunning {
			c.Running[t.IssueID] = true
			if !slices.Contains(c.RunningBy[t.IssueID], t.AgentID) {
				c.RunningBy[t.IssueID] = append(c.RunningBy[t.IssueID], t.AgentID)
			}
		}
	}
}
