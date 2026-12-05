package filter

import (
	"context"
	"encoding/json"
	"strings"
	"sync"

	"github.com/theblazehen/tern-multica/internal/app"
	"github.com/theblazehen/tern-multica/internal/domain"
	"github.com/theblazehen/tern-multica/internal/store"
	"github.com/theblazehen/tern-multica/internal/store/query"
)

// Facet counts answer "how many issues would match if this value were the dimension's only one":
// the dimension's own filter is excluded and the rest of the query applies (disjunctive facets, as
// POST /api/issues/table/facets computes them).

// serverFacetKind maps a dimension onto a /table/facets kind; false when the server has none for it.
func serverFacetKind(dim string) (domain.TableFacetSpec, bool) {
	switch dim {
	case domain.DimStatus, domain.DimPriority, domain.DimAssignee, domain.DimCreator, domain.DimProject, domain.DimLabel:
		return domain.TableFacetSpec{Kind: dim}, true
	}
	if pid, ok := propID(dim); ok {
		return domain.TableFacetSpec{Kind: "property", PropertyID: pid}, true
	}
	return domain.TableFacetSpec{}, false
}

// LocalCounts counts every choice of dim over issues with the engine: for each value, the model
// with that dimension set to exactly [value] (not negated).
func LocalCounts(issues []domain.Issue, spec store.ListSpec, m Model, dim string, choices []Value, qc *query.Context) map[string]int {
	out := make(map[string]int, len(choices))
	for _, v := range choices {
		mm := Model{Query: cloneQuery(m.Query), Scope: m.Scope}
		mm.Set(dim, []string{v.ID})
		mm.SetNegated(dim, false)
		s := spec
		mm.Apply(&s)
		tq := query.Compile(s.Query, s.Display, s.Scope, s.Search, qc)
		n := 0
		for i := range issues {
			if query.Match(&issues[i], &tq, qc) {
				n++
			}
		}
		out[v.ID] = n
	}
	return out
}

// cloneQuery deep-copies the slices and maps Set edits so a scratch model never aliases m.
func cloneQuery(q domain.ViewQuery) domain.ViewQuery {
	b, _ := json.Marshal(q)
	var out domain.ViewQuery
	_ = json.Unmarshal(b, &out)
	return out
}

// normalizeFacetKey maps the server's "__none__" onto the filter's "none" for assignee/project.
func normalizeFacetKey(dim, key string) string {
	if key == domain.NoPropertyValue && (dim == domain.DimAssignee || dim == domain.DimProject) {
		return domain.FilterNone
	}
	return key
}

// Counter caches facet counts per query fingerprint and data version. In live mode the server
// facets come from one POST /api/issues/table/facets in the background; other dimensions (and
// fixture mode) count locally over the cached workspace issues with the same engine the fixture
// replay serves /table/facets with.
type Counter struct {
	mu      sync.Mutex
	gen     int
	key     string
	counts  map[string]map[string]int
	server  map[string]map[string]int
	srvKey  string
	srvBusy string
	srvErr  error
}

// Reset forgets every count (call after a mutation: counts refresh on the next read).
func (k *Counter) Reset() {
	k.mu.Lock()
	k.gen++
	k.key, k.srvKey = "", ""
	k.mu.Unlock()
}

// Counts returns the counts for dim, or nil while they are not known yet.
func (k *Counter) Counts(c *app.Ctx, spec store.ListSpec, m Model, dim string, cat Catalog) map[string]int {
	s := spec
	m.Apply(&s)
	issues, st := c.Store.Issues()
	fp, _ := json.Marshal(struct {
		S store.ListSpec
		M string
		V int64
		G int
	}{s, m.Scope, st.UpdatedAt.UnixNano(), k.gen})
	key := string(fp)
	k.mu.Lock()
	if k.key != key {
		k.key, k.counts = key, map[string]map[string]int{}
	}
	if got, ok := k.counts[dim]; ok {
		k.mu.Unlock()
		return got
	}
	k.mu.Unlock()

	if _, ok := serverFacetKind(dim); ok && isLive(c) {
		return k.serverCounts(c, s, dim, cat, key)
	}
	if !st.Loaded {
		return nil
	}
	got := LocalCounts(issues, spec, m, dim, Choices(dim, cat), cat.Q)
	k.mu.Lock()
	if k.key == key {
		k.counts[dim] = got
	}
	k.mu.Unlock()
	return got
}

func isLive(c *app.Ctx) bool {
	_, fixture := c.Store.Fixture()
	return !fixture
}

// serverCounts fetches every server-backed facet in one request for the fingerprint key.
func (k *Counter) serverCounts(c *app.Ctx, spec store.ListSpec, dim string, cat Catalog, key string) map[string]int {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.srvKey == key {
		return k.server[dim]
	}
	if k.srvBusy == key {
		return nil
	}
	k.srvBusy = key
	var facets []domain.TableFacetSpec
	var dims []string
	for _, d := range Dims(cat.Props, false) {
		if f, ok := serverFacetKind(d.ID); ok {
			facets = append(facets, f)
			dims = append(dims, d.ID)
		}
	}
	tq := query.Compile(spec.Query, spec.Display, spec.Scope, spec.Search, cat.Q)
	go func() {
		resp, err := c.Store.Client().TableFacets(context.Background(), domain.TableFacetsRequest{Query: tq, Facets: facets})
		got := map[string]map[string]int{}
		if err == nil {
			for _, f := range resp.Facets {
				d := f.Kind
				if f.Kind == "property" {
					d = DimProperty + ":" + f.PropertyID
				}
				m := map[string]int{}
				for _, v := range f.Values {
					m[normalizeFacetKey(d, v.Key)] += v.Count
				}
				got[d] = m
			}
			for _, d := range dims { // a facet without buckets still means "known: all zero"
				if got[d] == nil {
					got[d] = map[string]int{}
				}
			}
		}
		k.mu.Lock()
		if k.srvBusy == key {
			k.srvBusy, k.srvKey, k.server, k.srvErr = "", key, got, err
		}
		k.mu.Unlock()
		c.Redraw()
	}()
	return nil
}

// Err is the last server facet error (counts then show blank).
func (k *Counter) Err() error {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.srvErr
}

// CountConditions counts the condition leaves of an advanced tree.
func CountConditions(n domain.AdvancedNode) int {
	if isCondition(n) {
		return 1
	}
	total := 0
	for _, ch := range n.Children {
		total += CountConditions(ch)
	}
	return total
}

func isCondition(n domain.AdvancedNode) bool {
	return n.Type == "condition" || (n.Type != "group" && n.Field != "")
}

// lowerContains is a case-insensitive substring test for the value filter.
func lowerContains(s, sub string) bool {
	return strings.Contains(strings.ToLower(s), strings.ToLower(sub))
}
