package list

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"github.com/theblazehen/tern-multica/internal/api"
	"github.com/theblazehen/tern-multica/internal/app"
	"github.com/theblazehen/tern-multica/internal/domain"
	"github.com/theblazehen/tern-multica/internal/store"
	"github.com/theblazehen/tern-multica/internal/store/query"
)

// pageSize is the web's table page (H/issue_table_query.go caps limit at 100).
const pageSize = 100

// liveSource pages the list from the server as the web UI does (POST /api/issues/table/groups +
// /rows with cursors, 100 rows per page). It is used in live mode; fixture mode computes the same
// spec locally with store.List so in-memory edits regroup instantly.
type liveSource struct {
	mu      sync.Mutex
	gen     int
	key     string // fingerprint of the result below
	busyKey string
	groups  []grp
	cursors map[string]*string // per group key ("" = flat list)
	flat    bool               // grouping the server cannot do: rows fetched flat, grouped locally
	flatAll []*domain.Issue
	flatTot int
	err     error
	at      time.Time
	more    map[string]bool // groups with a page in flight
	watch   sync.Once       // the store-change watcher (started on the first read)
}

// watchIssues refetches (coalesced) when the store says issues changed: an issue created, deleted or
// edited elsewhere (realtime or a poll) or by us, so rows and counts do not wait for the 30 s refresh.
func (s *liveSource) watchIssues(c *app.Ctx) {
	changes := c.Store.Subscribe()
	for ch := range changes {
		if ch.Kind != api.KindIssue {
			continue
		}
		for settle := time.After(300 * time.Millisecond); ; { // a burst of events is one refetch
			select {
			case <-changes:
				continue
			case <-settle:
			}
			break
		}
		s.refresh()
		c.Redraw()
	}
}

func specKey(spec store.ListSpec, gen int) string {
	b, _ := json.Marshal(spec)
	return fmt.Sprintf("%d|%s", gen, b)
}

// refresh drops the result (refetch on next read).
func (s *liveSource) refresh() {
	s.mu.Lock()
	s.gen++
	s.mu.Unlock()
}

// get returns the current result for spec, starting a fetch when the spec changed or the result
// is older than 30 s (the stale result shows meanwhile). loading is true while nothing for this
// spec has arrived yet.
func (s *liveSource) get(c *app.Ctx, spec store.ListSpec) (groups []grp, loading bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := specKey(spec, s.gen)
	s.watch.Do(func() { go s.watchIssues(c) })
	fresh := s.key == key && time.Since(s.at) < 30*time.Second
	if !fresh && s.busyKey != key {
		s.busyKey = key
		go s.fetch(c, spec, key)
	}
	return s.groups, s.key != key, s.err
}

// compile mirrors store.ComputeList's normalisation (manual order only under status grouping).
func compile(c *app.Ctx, spec store.ListSpec) (domain.TableQuery, domain.TableGroupSpec, *query.Context) {
	qc := c.Store.QueryContext()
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
	return query.Compile(spec.Query, d, spec.Scope, spec.Search, qc), query.GroupSpec(grouping), qc
}

func (s *liveSource) fetch(c *app.Ctx, spec store.ListSpec, key string) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	tq, gs, qc := compile(c, spec)
	cl := c.Store.Client()
	var groups []grp
	cursors := map[string]*string{}
	flat := false
	var flatAll []*domain.Issue
	flatTot := 0
	rows := func(gkey string, grpSpec domain.TableGroupSpec) (domain.TableRowsResponse, error) {
		req := domain.TableRowsRequest{Query: tq, Group: grpSpec, Page: domain.TablePage{Limit: pageSize}}
		if gkey != "" {
			req.GroupKey = &gkey
		}
		return cl.TableRows(ctx, req)
	}
	err := func() error {
		type gk struct {
			key, title string
			value      domain.TableGroupValue
			count      int
		}
		var keys []gk
		switch gs.Kind {
		case query.GroupPriority, query.GroupLabel, query.GroupNone:
			r, err := rows("", domain.TableGroupSpec{Kind: "none"})
			if err != nil {
				return err
			}
			for i := range r.Rows {
				flatAll = append(flatAll, &r.Rows[i].Issue)
			}
			flat, flatTot, cursors[""] = true, r.Total, r.NextCursor
			groups = regroup(flatAll, flatTot, gs, qc)
			return nil
		case query.GroupStatus:
			// Row pages carry no group total: status counts come from the status facet, as on the
			// web (use-issue-status-branches.ts), other groupings from /groups.
			f, err := cl.TableFacets(ctx, domain.TableFacetsRequest{Query: tq, Facets: []domain.TableFacetSpec{{Kind: "status"}}})
			if err != nil {
				return err
			}
			counts := map[string]int{}
			for _, fc := range f.Facets {
				for _, x := range fc.Values {
					counts[x.Key] = x.Count
				}
			}
			for _, st := range query.VisibleStatuses(&tq.Filters, spec.Hidden, qc) {
				keys = append(keys, gk{key: "status:" + st, title: qc.StatusName(st), value: domain.TableGroupValue{Kind: "status", Status: st}, count: counts[st]})
			}
		default:
			g, err := cl.TableGroups(ctx, domain.TableGroupsRequest{Query: tq, Group: gs, Page: domain.TablePage{Limit: pageSize}})
			if err != nil {
				return err
			}
			for _, x := range g.Groups {
				keys = append(keys, gk{key: x.Key, title: groupTitle(x.Value, qc), value: x.Value, count: x.Count})
			}
		}
		for _, k := range keys {
			r, err := rows(k.key, gs)
			if err != nil {
				return err
			}
			g := grp{Key: k.key, Title: k.title, Value: k.value, Total: max(k.count, len(r.Rows))}
			if r.NextCursor != nil && g.Total <= len(r.Rows) {
				g.Total = len(r.Rows) + 1 // more exists; the exact count is unknown
			}
			for i := range r.Rows {
				g.Issues = append(g.Issues, &r.Rows[i].Issue)
			}
			cursors[k.key] = r.NextCursor
			groups = append(groups, g)
		}
		return nil
	}()
	s.mu.Lock()
	if s.busyKey == key {
		s.busyKey, s.key, s.at, s.err = "", key, time.Now(), err
		if err == nil {
			s.groups, s.cursors, s.flat, s.flatAll, s.flatTot, s.more = groups, cursors, flat, flatAll, flatTot, map[string]bool{}
		}
	}
	s.mu.Unlock()
	c.Redraw()
}

// regroup buckets flat server rows locally (priority/label grouping, which the server lacks); the
// last group carries the unloaded remainder so its "more" row pages the flat list.
func regroup(all []*domain.Issue, total int, gs domain.TableGroupSpec, qc *query.Context) []grp {
	var out []grp
	for _, g := range query.GroupIssues(all, gs, nil, qc) {
		out = append(out, grp{Key: g.Key, Title: g.Title, Value: g.Value, Issues: g.Issues, Total: len(g.Issues)})
	}
	if len(out) > 0 && total > len(all) {
		out[len(out)-1].Total += total - len(all)
	}
	return out
}

// loadMore fetches the next page of one group (or of the flat list).
func (s *liveSource) loadMore(c *app.Ctx, spec store.ListSpec, gkey string) {
	s.mu.Lock()
	key := specKey(spec, s.gen)
	ck := gkey
	if s.flat {
		ck = ""
	}
	cur := s.cursors[ck]
	if s.key != key || cur == nil || s.more[ck] {
		s.mu.Unlock()
		return
	}
	s.more[ck] = true
	s.mu.Unlock()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		tq, gs, qc := compile(c, spec)
		req := domain.TableRowsRequest{Query: tq, Group: gs, Page: domain.TablePage{Limit: pageSize, Cursor: cur}}
		if ck != "" {
			req.GroupKey = &ck
		} else {
			req.Group = domain.TableGroupSpec{Kind: "none"}
		}
		r, err := c.Store.Client().TableRows(ctx, req)
		s.mu.Lock()
		defer func() { s.mu.Unlock(); c.Redraw() }()
		delete(s.more, ck)
		if s.key != key {
			return
		}
		if err != nil {
			s.err = err
			return
		}
		s.cursors[ck] = r.NextCursor
		if s.flat {
			for i := range r.Rows {
				s.flatAll = append(s.flatAll, &r.Rows[i].Issue)
			}
			s.groups = regroup(s.flatAll, s.flatTot, gs, qc)
			return
		}
		for gi := range s.groups {
			if s.groups[gi].Key == ck {
				for i := range r.Rows {
					s.groups[gi].Issues = append(s.groups[gi].Issues, &r.Rows[i].Issue)
				}
			}
		}
	}()
}

func groupTitle(v domain.TableGroupValue, qc *query.Context) string {
	switch v.Kind {
	case "status":
		return qc.StatusName(v.Status)
	case "assignee":
		if v.Actor == nil {
			return "No assignee"
		}
		if n := qc.ActorName(v.Actor.Type, v.Actor.ID); n != "" {
			return n
		}
		return v.Actor.ID
	case "project":
		if v.ProjectID == nil {
			return "No project"
		}
		if p := qc.Projects[*v.ProjectID]; p != nil {
			return p.Title
		}
		return *v.ProjectID
	case "parent":
		if v.Parent != nil {
			return v.Parent.Identifier + " " + v.Parent.Title
		}
		return "No parent"
	case "property":
		switch v.ValueState {
		case "unset":
			return "No value"
		case "unavailable":
			return "Unavailable"
		}
		var raw any
		_ = json.Unmarshal(v.Value, &raw)
		if def := qc.Properties[v.PropertyID]; def != nil {
			for _, o := range def.Config.Options {
				if o.ID == raw {
					return o.Name
				}
			}
		}
		return fmt.Sprint(raw)
	}
	return v.ValueState
}

// localGroups computes the list with the store's engine and applies per-group paging.
func localGroups(c *app.Ctx, spec store.ListSpec, limits map[string]int) ([]grp, store.State) {
	res, st := c.Store.List(spec)
	out := make([]grp, 0, len(res.Groups))
	for _, g := range res.Groups {
		lim := limits[g.Key]
		if lim <= 0 {
			lim = pageSize
		}
		issues := g.Issues
		if len(issues) > lim {
			issues = issues[:lim]
		}
		out = append(out, grp{Key: g.Key, Title: g.Title, Value: g.Value, Issues: issues, Total: len(g.Issues)})
	}
	return out, st
}
