package store

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/theblazehen/tern-multica/internal/api"
	"github.com/theblazehen/tern-multica/internal/domain"
	"github.com/theblazehen/tern-multica/internal/store/query"
)

// issueSet is the whole workspace's issue list, kept fresh by events or polling. Lists are
// computed from it locally, so optimistic edits regroup instantly.
type issueSet struct {
	byID    map[string]*domain.Issue
	byIdent map[string]string // identifier (NW-12) → id
	order   []string
	snap    []domain.Issue   // cached all(), shared read-only with callers; nil after a change
	kids    map[string][]int // parent id → indexes into snap (built on demand with it)
	ver     uint64           // unique per content change (setVers), part of the List memo key
	loaded  bool
	loading bool
	err     error
	at      time.Time
	gen     int
	fails   int       // consecutive failed loads
	retryAt time.Time // wall clock: no reload before this after a failure (backoff)
}

func (is *issueSet) init() { is.byID, is.byIdent = map[string]*domain.Issue{}, map[string]string{} }

func (is *issueSet) put(v domain.Issue) {
	if old, ok := is.byID[v.ID]; ok {
		if v.Labels == nil { // broadcast/update payloads omit labels: keep ours
			v.Labels = old.Labels
		}
		if old.Identifier != v.Identifier {
			delete(is.byIdent, old.Identifier)
		}
	} else {
		is.order = append(is.order, v.ID)
	}
	if v.Identifier != "" {
		is.byIdent[v.Identifier] = v.ID
	}
	cp := v
	is.byID[v.ID] = &cp
	is.snap, is.ver = nil, setVers.Add(1)
}

func (is *issueSet) remove(id string) {
	if old := is.byID[id]; old != nil {
		delete(is.byIdent, old.Identifier)
	}
	delete(is.byID, id)
	is.order = slices.DeleteFunc(is.order, func(x string) bool { return x == id })
	is.snap, is.ver = nil, setVers.Add(1)
}

// all returns the issues in insertion order. The slice is cached until the next put/remove and
// shared by every caller (a 5k-issue copy per render was the dominant cost), so it is read-only.
func (is *issueSet) all() []domain.Issue {
	if is.snap != nil {
		return is.snap
	}
	out := make([]domain.Issue, 0, len(is.order))
	for _, id := range is.order {
		if v := is.byID[id]; v != nil {
			out = append(out, *v)
		}
	}
	is.snap, is.kids = out, nil
	return out
}

// children returns parent's sub-issues from the snapshot, via a parent index built once per
// snapshot (the detail pane asked on every render, a full scan of the workspace each time).
func (is *issueSet) children(parent string) []domain.Issue {
	all := is.all()
	if is.kids == nil {
		is.kids = map[string][]int{}
		for i := range all {
			if p := all[i].Parent(); p != "" {
				is.kids[p] = append(is.kids[p], i)
			}
		}
	}
	var out []domain.Issue
	for _, i := range is.kids[parent] {
		out = append(out, all[i])
	}
	return out
}

// Issues returns every issue in the workspace (loads all pages on first use). The slice is a
// shared snapshot: callers must not modify it or its elements.
func (s *Store) Issues() ([]domain.Issue, State) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.issues.loaded && !s.issues.loading && !time.Now().Before(s.issues.retryAt) {
		s.loadIssuesLocked()
	}
	return s.issues.all(), State{Loaded: s.issues.loaded, Loading: s.issues.loading, Err: s.issues.err, UpdatedAt: s.issues.at}
}

func (s *Store) loadIssuesLocked() {
	s.issues.loading = true
	gen := s.issues.gen
	go func() {
		all, err := s.c.ListAllIssues(s.ctx, api.ListIssuesParams{}, nil)
		s.mu.Lock()
		s.issues.loading = false
		if err != nil {
			changed := s.issues.err == nil || s.issues.err.Error() != err.Error()
			s.issues.err = err
			if errors.Is(err, context.Canceled) {
				s.mu.Unlock()
				return
			}
			// Back off (see retryDelay): notifying on every failure made each render reload at once,
			// a request storm (thousands per second against a 401/5xx server).
			s.issues.fails++
			d := retryDelay(s.issues.fails, err)
			s.issues.retryAt = time.Now().Add(d)
			time.AfterFunc(d, func() {
				if s.ctx.Err() == nil {
					s.notify(Change{Kind: api.KindIssue})
				}
			})
			s.mu.Unlock()
			if changed {
				s.notify(Change{Kind: api.KindIssue})
			}
			return
		} else {
			fresh := issueSet{}
			fresh.init()
			for _, v := range all {
				fresh.put(v)
			}
			if s.issues.gen != gen { // optimistic writes landed meanwhile: keep them on top
				for id, v := range s.issues.byID {
					if _, ok := fresh.byID[id]; ok && v.Revision >= fresh.byID[id].Revision {
						fresh.byID[id] = v
					}
				}
			}
			fresh.loaded, fresh.at, fresh.gen = true, s.now(), s.issues.gen
			s.issues = fresh
		}
		s.mu.Unlock()
		s.notify(Change{Kind: api.KindIssue})
	}()
}

// refreshIssues reloads the whole set (full) or merges the most recently updated page.
func (s *Store) refreshIssues(full bool) {
	s.mu.Lock()
	if !s.issues.loaded || s.issues.loading {
		s.mu.Unlock()
		return
	}
	if full {
		s.loadIssuesLocked()
		s.mu.Unlock()
		return
	}
	n := len(s.issues.order)
	s.mu.Unlock()
	page, err := s.c.ListIssues(s.ctx, api.ListIssuesParams{Sort: "updated_at", Direction: "desc", Limit: api.MaxIssuePage})
	if err != nil {
		return
	}
	if page.Total != n {
		s.refreshIssues(true)
		return
	}
	var changed []string
	s.mu.Lock()
	for _, v := range page.Issues {
		old := s.issues.byID[v.ID]
		if old == nil || old.Revision != v.Revision || !old.UpdatedAt.Equal(v.UpdatedAt.Time) {
			s.issues.put(v)
			changed = append(changed, v.ID)
		}
	}
	s.mu.Unlock()
	if len(changed) > 0 {
		s.notify(Change{Kind: api.KindIssue, IDs: changed})
		for _, id := range changed {
			s.Invalidate(api.KindIssue, id)
		}
	}
}

// putIssue stores an issue (event, mutation result) in the set and the detail entry.
func (s *Store) putIssue(v domain.Issue) {
	s.mu.Lock()
	s.issues.put(v)
	s.issues.gen++
	if e := s.entries["issue:"+v.ID]; e != nil && e.loaded {
		cur, _ := e.val.(domain.Issue)
		if v.Labels == nil {
			v.Labels = cur.Labels
		}
		if v.Blocking == nil {
			v.Blocking = cur.Blocking
		}
		if v.Reactions == nil {
			v.Reactions = cur.Reactions
		}
		if v.Attachments == nil {
			v.Attachments = cur.Attachments
		}
		e.val, e.fp = v, fingerprint(v)
		e.gen++
	}
	s.mu.Unlock()
	s.notify(Change{Kind: api.KindIssue, IDs: []string{v.ID}})
}

func (s *Store) removeIssue(id string) {
	s.mu.Lock()
	s.issues.remove(id)
	s.issues.gen++
	delete(s.entries, "issue:"+id)
	s.mu.Unlock()
	s.notify(Change{Kind: api.KindIssue, IDs: []string{id}})
}

// cachedIssue returns the freshest local copy (detail entry, else set).
func (s *Store) cachedIssue(id string) (domain.Issue, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if e := s.entries["issue:"+id]; e != nil && e.loaded {
		if v, ok := e.val.(domain.Issue); ok {
			return v, true
		}
	}
	if v := s.issues.byID[id]; v != nil {
		return *v, true
	}
	if v := s.issues.byID[s.issues.byIdent[id]]; v != nil {
		return *v, true
	}
	return domain.Issue{}, false
}

// Issue returns the detail (GET /api/issues/{id}: blocking, reactions, attachments), falling
// back to the list copy while the detail loads. id may be a UUID or an identifier (NW-12).
func (s *Store) Issue(id string) (domain.Issue, State) {
	if c, ok := s.cachedIssue(id); ok && c.ID != id {
		id = c.ID // identifiers resolve to the UUID so mutations and events hit the same entry
	}
	v, st := get(s, "issue:"+id, api.KindIssue, id, func(ctx context.Context) (domain.Issue, error) { return s.c.GetIssue(ctx, id) })
	if !st.Loaded {
		if c, ok := s.cachedIssue(id); ok {
			return c, st
		}
	}
	return v, st
}

// QueryContext builds the engine context from the cached catalogs (loading them if needed).
func (s *Store) QueryContext() *query.Context {
	me, _ := s.Me()
	statuses, _ := s.Statuses()
	projects, _ := s.Projects()
	labels, _ := s.Labels()
	props, _ := s.Properties()
	agents, _ := s.Agents()
	squads, _ := s.Squads()
	members, _ := s.Members()
	tasks, _ := s.TaskSnapshot()
	unread, _ := s.UnreadIssueIDs()
	subscribed, _ := s.SubscribedIssueIDs()
	return query.NewContext(query.Catalog{Me: me.ID, Now: s.now(), Statuses: statuses, Projects: projects, Labels: labels,
		Properties: props, Agents: agents, Squads: squads, Members: members, Tasks: tasks, Unread: unread, Subscribed: subscribed})
}

// ListSpec is what a list/board/gantt view asks for.
type ListSpec struct {
	Query   domain.ViewQuery   // filters (saved-view query shape)
	Display domain.ViewDisplay // grouping/sort/sub-issues (defaults applied)
	Scope   domain.TableScope  // {Kind:"workspace"} by default; "my" (Relation) for My issues; "project"
	Search  string
	// Grouping overrides Display.Grouping (board/list: status|assignee|project|property:<id>;
	// companion extras: priority|label|parent|none).
	Grouping string
	// Hidden statuses for status grouping (nil = web default ["cancelled"]; empty = none hidden).
	Hidden []string
}

// ListResult is the computed list.
type ListResult struct {
	Query  domain.TableQuery // the compiled spec (what the web would POST to /api/issues/table/*)
	Groups []query.Group
	Total  int // distinct issues shown across Groups (hidden status columns excluded)
}

// setVers numbers issue-set changes across sets (a reload builds a new set with put).
var setVers atomic.Uint64

// listInputs are the catalog entries the query context is built from.
var listInputs = []string{"me", "statuses", "projects", "labels", "properties", "agents", "squads", "members", "tasksnap", "unread", "subscribed"}

// listSig identifies List's inputs: the issue set version and the catalogs' fingerprints.
func (s *Store) listSig() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	b := strconv.AppendUint(make([]byte, 0, 24+len(listInputs)*33), s.issues.ver, 10)
	for _, k := range listInputs {
		if e := s.entries[k]; e != nil && e.loaded {
			b = append(b, 1)
			b = append(b, e.fp[:]...)
		} else {
			b = append(b, 0)
		}
	}
	return string(b)
}

// List filters, sorts and groups the cached issues with the web UI's semantics. Results are
// memoized until an input changes (issues, catalogs, day): renders without a relevant change
// (cursor keys, detail panes loading) reuse them, read-only.
func (s *Store) List(spec ListSpec) (ListResult, State) {
	sig := s.listSig()
	issues, st := s.Issues()
	c := s.QueryContext()
	raw, err := json.Marshal(spec)
	if err != nil {
		return ComputeList(issues, spec, c), st
	}
	key := sig + c.Today() + string(raw)
	s.listMu.Lock()
	r, ok := s.listMemo[key]
	s.listMu.Unlock()
	if ok {
		return r, st
	}
	res := ComputeList(issues, spec, c)
	if s.listSig() != sig { // an input changed while we read: do not file a mixed result
		return res, st
	}
	s.listMu.Lock()
	if s.listMemo == nil || len(s.listMemo) >= 32 {
		s.listMemo = map[string]ListResult{}
	}
	s.listMemo[key] = res
	s.listMu.Unlock()
	return res, st
}

// ComputeList is List over explicit data (pure; used by tests and by List).
func ComputeList(issues []domain.Issue, spec ListSpec, c *query.Context) ListResult {
	if spec.Scope.Kind == "" {
		spec.Scope.Kind = "workspace"
	}
	d := spec.Display.WithDefaults()
	grouping := spec.Grouping
	if grouping == "" {
		grouping = d.Grouping
	}
	if grouping != "status" && d.SortBy == "position" {
		d.SortBy, d.SortDirection = "updated_at", "desc"
	}
	tq := query.Compile(spec.Query, d, spec.Scope, spec.Search, c)
	members := query.Filter(issues, &tq, c)
	query.Sort(members, tq.Sort, c)
	gs := query.GroupSpec(grouping)
	var cols []string
	if gs.Kind == query.GroupStatus {
		hidden := spec.Hidden
		if hidden == nil {
			hidden = []string{"cancelled"}
		}
		cols = query.VisibleStatuses(&tq.Filters, hidden, c)
	}
	groups := query.GroupIssues(members, gs, cols, c)
	total := 0
	if gs.Kind == query.GroupLabel { // the only grouping that shows an issue in several groups
		seen := map[string]bool{}
		for _, g := range groups {
			for _, is := range g.Issues {
				seen[is.ID] = true
			}
		}
		total = len(seen)
	} else {
		for _, g := range groups {
			total += len(g.Issues)
		}
	}
	return ListResult{Query: tq, Groups: groups, Total: total}
}

// ListServer evaluates the spec on the server (POST /api/issues/table/groups + rows), as the web
// UI does, for workspaces too large to cache whole. Blocking; pageSize per group (≤100).
func (s *Store) ListServer(ctx context.Context, spec ListSpec, pageSize int) (ListResult, error) {
	c := s.QueryContext()
	if spec.Scope.Kind == "" {
		spec.Scope.Kind = "workspace"
	}
	d := spec.Display.WithDefaults()
	grouping := spec.Grouping
	if grouping == "" {
		grouping = d.Grouping
	}
	tq := query.Compile(spec.Query, d, spec.Scope, spec.Search, c)
	gs := query.GroupSpec(grouping)
	if pageSize <= 0 || pageSize > 100 {
		pageSize = 50
	}
	res := ListResult{Query: tq}
	type gk struct {
		key   string
		title string
		value domain.TableGroupValue
		count int
	}
	var keys []gk
	switch gs.Kind {
	case query.GroupNone:
		keys = []gk{{key: "", title: "All issues", value: domain.TableGroupValue{Kind: "none"}}}
	case query.GroupStatus:
		hidden := spec.Hidden
		if hidden == nil {
			hidden = []string{"cancelled"}
		}
		// Status columns are fixed by the catalog; their counts come from the status facet, as on
		// the web (rows only carry a total for the ungrouped root).
		f, err := s.c.TableFacets(ctx, domain.TableFacetsRequest{Query: tq, Facets: []domain.TableFacetSpec{{Kind: "status"}}})
		if err != nil {
			return res, err
		}
		counts := map[string]int{}
		if len(f.Facets) > 0 {
			for _, v := range f.Facets[0].Values {
				counts[v.Key] = v.Count
			}
		}
		for _, st := range query.VisibleStatuses(&tq.Filters, hidden, c) {
			keys = append(keys, gk{key: "status:" + st, title: c.StatusName(st), value: domain.TableGroupValue{Kind: "status", Status: st}, count: counts[st]})
		}
	default:
		g, err := s.c.TableGroups(ctx, domain.TableGroupsRequest{Query: tq, Group: gs, Page: domain.TablePage{Limit: 100}})
		if err != nil {
			return res, err
		}
		for _, x := range g.Groups {
			keys = append(keys, gk{key: x.Key, title: groupTitle(x.Value, c), value: x.Value, count: x.Count})
		}
	}
	for _, k := range keys {
		req := domain.TableRowsRequest{Query: tq, Group: gs, Page: domain.TablePage{Limit: pageSize}}
		if k.key != "" {
			req.GroupKey = new(k.key)
		} else {
			req.Group = domain.TableGroupSpec{Kind: "none"}
		}
		rows, err := s.c.TableRows(ctx, req)
		if err != nil {
			return res, err
		}
		grp := query.Group{Key: k.key, Title: k.title, Value: k.value, Count: k.count}
		for i := range rows.Rows {
			grp.Issues = append(grp.Issues, &rows.Rows[i].Issue)
		}
		if k.key == "" {
			grp.Count = rows.Total // ungrouped root: the only rows response with a total
		}
		res.Total += grp.Count
		res.Groups = append(res.Groups, grp)
	}
	return res, nil
}

func groupTitle(v domain.TableGroupValue, c *query.Context) string {
	switch v.Kind {
	case "status":
		return c.StatusName(v.Status)
	case "assignee":
		if v.Actor == nil {
			return "No assignee"
		}
		if n := c.ActorName(v.Actor.Type, v.Actor.ID); n != "" {
			return n
		}
		return v.Actor.ID
	case "project":
		if v.ProjectID == nil {
			return "No project"
		}
		if p := c.Projects[*v.ProjectID]; p != nil {
			return p.Title
		}
		return *v.ProjectID
	case "parent":
		if v.Parent != nil {
			return v.Parent.Identifier + " " + v.Parent.Title
		}
		return "No parent"
	}
	return v.ValueState
}
