// Package search is the global search overlay: "/" opens a modal sheet that searches issues and projects
// on the server (GET /api/issues/search and /api/projects/search, 300 ms debounce, like the web's
// use-server-search.ts), with an identifier fast path ("NW-42", "42") and an include-closed toggle.
// It is not a command palette and registers no view: views and shells embed an *Overlay and route keys
// to it while it is open.
//
//	o := search.New()
//	Key:      if o.Key(c, k) { return true }        // "/" opens; while open it takes every key
//	Capture:  o.Capturing()
//	Overlay:  if o.Capturing() { return o.Overlay(c, sz) }
//	Hints:    if o.Capturing() { return o.Hints(c) }
//
// Enter (or a click) opens the hit: an issue via c.Navigate(o.IssueView, identifier), a project via
// c.Navigate(o.ProjectView, project id). Result() reports the last hit for embedders that route themselves.
package search

import (
	"context"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/stencil-hq/tern-sdk/go/tern"
	"github.com/stencil-hq/tern-sdk/go/tern/ui"

	"github.com/theblazehen/tern-multica/internal/app"
	"github.com/theblazehen/tern-multica/internal/domain"
	"github.com/theblazehen/tern-multica/internal/kit"
)

// Debounce is the pause after the last keystroke before the server is asked.
const Debounce = 300 * time.Millisecond

// Hit is one result.
type Hit struct {
	Kind  string // "issue" or "project"
	ID    string // issue uuid or project id
	Ident string // issue identifier (NW-42); "" for projects
	Title string
}

// Overlay is the search sheet's state. The zero value is not usable; call New.
type Overlay struct {
	// IssueView is the view an issue hit opens in (default "list").
	IssueView string
	// ProjectView is the view a project hit opens in (default "projects"; the project id is passed as the
	// issue argument of c.Navigate, which that view's Open interprets).
	ProjectView string
	// Search and SearchProjects are the server calls; New wires them to the store. Tests replace them.
	Search         func(c *app.Ctx, ctx context.Context, q string, includeClosed bool) ([]domain.SearchResult, error)
	SearchProjects func(c *app.Ctx, ctx context.Context, q string, includeClosed bool) ([]domain.Project, error)

	mu            sync.Mutex
	open          bool
	q             kit.Line
	includeClosed bool
	cursor        int
	gen           int
	timer         *time.Timer
	loading       bool
	err           error
	issues        []domain.SearchResult
	projects      []domain.Project
	result        *Hit
}

// New returns a closed overlay wired to the store's search calls.
func New() *Overlay {
	return &Overlay{
		IssueView: "list", ProjectView: "projects", includeClosed: true,
		Search: func(c *app.Ctx, ctx context.Context, q string, closed bool) ([]domain.SearchResult, error) {
			return c.Store.Search(ctx, q, closed)
		},
		SearchProjects: func(c *app.Ctx, ctx context.Context, q string, closed bool) ([]domain.Project, error) {
			return c.Store.SearchProjects(ctx, q, 10, closed)
		},
	}
}

// Open shows the sheet with an empty query.
func (o *Overlay) Open(c *app.Ctx) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.open, o.cursor, o.err, o.loading = true, 0, nil, false
	o.issues, o.projects = nil, nil
	o.q.Clear()
	o.gen++
}

// Close hides the sheet.
func (o *Overlay) Close() {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.closeLocked()
}

func (o *Overlay) closeLocked() {
	o.open = false
	o.gen++
	if o.timer != nil {
		o.timer.Stop()
	}
}

// Capturing reports whether the sheet is open (and so owns every key).
func (o *Overlay) Capturing() bool {
	if o == nil {
		return false
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.open
}

// Result returns the last opened hit and clears it.
func (o *Overlay) Result() (Hit, bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.result == nil {
		return Hit{}, false
	}
	h := *o.result
	o.result = nil
	return h, true
}

// Key handles a key. Closed, it only takes "/" (opening the sheet); open, it takes every key.
func (o *Overlay) Key(c *app.Ctx, k tern.Key) bool {
	o.mu.Lock()
	if !o.open {
		o.mu.Unlock()
		if k.Name == "/" && !k.Ctrl && !k.Alt && !k.Meta {
			o.Open(c)
			return true
		}
		return false
	}
	defer o.mu.Unlock()
	hits := o.hitsLocked(c)
	switch {
	case k.Name == "escape":
		o.closeLocked()
	case k.Name == "down" || (k.Ctrl && k.Name == "n"):
		o.cursor = kit.Move(o.cursor, len(hits), 1)
	case k.Name == "up" || (k.Ctrl && k.Name == "p"):
		o.cursor = kit.Move(o.cursor, len(hits), -1)
	case k.Name == "tab":
		o.includeClosed = !o.includeClosed
		o.queryLocked(c)
	case k.Name == "enter":
		if len(hits) > 0 {
			o.chooseLocked(c, hits[kit.Move(o.cursor, len(hits), 0)])
		}
	default:
		if o.q.Key(k) == kit.Edited {
			o.cursor = 0
			o.queryLocked(c)
		}
	}
	return true
}

// Hints is the legend while open.
func (o *Overlay) Hints(*app.Ctx) []app.Hint {
	o.mu.Lock()
	defer o.mu.Unlock()
	closed := "include closed"
	if o.includeClosed {
		closed = "hide closed"
	}
	return []app.Hint{{Keys: "type", What: "search"}, {Keys: "↑↓", What: "move"}, {Keys: "enter", What: "open"}, {Keys: "tab", What: closed}, {Keys: "esc", What: "close"}}
}

func (o *Overlay) chooseLocked(c *app.Ctx, h Hit) {
	o.result = &h
	o.closeLocked()
	if h.Kind == "project" {
		c.Navigate(o.ProjectView, h.ID)
		return
	}
	ident := h.Ident
	if ident == "" {
		ident = h.ID
	}
	c.Navigate(o.IssueView, ident)
}

// queryLocked restarts the debounce for the current query.
func (o *Overlay) queryLocked(c *app.Ctx) {
	if o.timer != nil {
		o.timer.Stop()
	}
	o.gen++
	gen := o.gen
	q := strings.TrimSpace(o.q.String())
	closed := o.includeClosed
	if q == "" {
		o.issues, o.projects, o.err, o.loading = nil, nil, nil, false
		return
	}
	o.loading = true
	o.timer = time.AfterFunc(Debounce, func() { o.run(c, gen, q, closed) })
}

func (o *Overlay) run(c *app.Ctx, gen int, q string, closed bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	var (
		wg       sync.WaitGroup
		issues   []domain.SearchResult
		projects []domain.Project
		ierr     error
	)
	wg.Add(2)
	go func() { defer wg.Done(); issues, ierr = o.Search(c, ctx, q, closed) }()
	go func() { defer wg.Done(); projects, _ = o.SearchProjects(c, ctx, q, closed) }() // projects are secondary
	wg.Wait()
	o.mu.Lock()
	if o.gen == gen {
		o.issues, o.projects, o.err, o.loading = issues, projects, ierr, false
	}
	o.mu.Unlock()
	c.Redraw()
}

var identRe = regexp.MustCompile(`^(?i)([a-z][a-z0-9]*)-(\d+)$`)

// Identifier is the fast path: "NW-42" (prefix must match the workspace's) or a bare "42" become an
// identifier, like use-resolve-issue-identifier.ts.
func Identifier(q, prefix string) (string, bool) {
	q = strings.TrimSpace(q)
	if prefix == "" {
		return "", false
	}
	if n, err := strconv.Atoi(q); err == nil && n > 0 {
		return strings.ToUpper(prefix) + "-" + strconv.Itoa(n), true
	}
	if m := identRe.FindStringSubmatch(q); m != nil && strings.EqualFold(m[1], prefix) {
		n, _ := strconv.Atoi(m[2])
		return strings.ToUpper(prefix) + "-" + strconv.Itoa(n), true
	}
	return "", false
}

// unresolved is the fast-path title while the identifier's issue is still loading.
const unresolved = "Open issue (loading…)"

// fastHit resolves the identifier fast path from the cached issue set, else asks the store for that
// issue (GET /api/issues/NW-42 loads in the background and the store notifies).
func (o *Overlay) fastHit(c *app.Ctx) (Hit, bool) {
	ws, _ := c.Store.Workspace()
	ident, ok := Identifier(o.q.String(), ws.IssuePrefix)
	if !ok {
		return Hit{}, false
	}
	is, st := c.Store.Issue(ident)
	if is.Identifier == "" {
		if st.Err != nil {
			return Hit{}, false
		}
		return Hit{Kind: "issue", Ident: ident, Title: unresolved}, true
	}
	return Hit{Kind: "issue", ID: is.ID, Ident: is.Identifier, Title: is.Title}, true
}

// hitsLocked is the shown order: the identifier hit, issues (server rank), projects.
func (o *Overlay) hitsLocked(c *app.Ctx) []Hit {
	var out []Hit
	fast, hasFast := o.fastHit(c)
	if hasFast {
		out = append(out, fast)
	}
	for _, r := range o.issues {
		if hasFast && r.Identifier == fast.Ident {
			continue
		}
		out = append(out, Hit{Kind: "issue", ID: r.ID, Ident: r.Identifier, Title: r.Title})
	}
	for _, p := range o.projects {
		out = append(out, Hit{Kind: "project", ID: p.ID, Title: p.Title})
	}
	return out
}

// Overlay renders the sheet (nil while closed).
func (o *Overlay) Overlay(c *app.Ctx, sz app.Size) tern.Element {
	o.mu.Lock()
	defer o.mu.Unlock()
	if !o.open {
		return nil
	}
	q := c.Store.QueryContext()
	hits := o.hitsLocked(c)
	byIssue := map[string]*domain.SearchResult{}
	for i := range o.issues {
		byIssue[o.issues[i].ID] = &o.issues[i]
	}
	items := make([]ui.PickerItem, 0, len(hits))
	var order []ui.OrderEntry
	group := ""
	count := func(kind string) *int {
		n := 0
		for _, h := range hits {
			if h.Kind == kind {
				n++
			}
		}
		return &n
	}
	for _, h := range hits {
		id := h.Kind + ":" + h.ID + ":" + h.Ident
		if h.Kind != group {
			group = h.Kind
			label := map[string]string{"issue": "Issues", "project": "Projects"}[h.Kind]
			order = append(order, ui.OrderEntry{Group: h.Kind, Label: ui.T(label), Count: count(h.Kind)})
		}
		order = append(order, ui.OrderEntry{ID: id})
		it := ui.PickerItem{ID: id, Label: ui.T(h.Title), Title: h.Title}
		if h.Kind == "project" {
			it.Icon = ui.IconFolder
			it.Detail = ui.Spans(kit.Muted("Project"))
		} else {
			it.Label = ui.Spans(kit.Muted(h.Ident+"  "), kit.Sp(h.Title, ""))
			var detail []ui.Span
			if r := byIssue[h.ID]; r != nil {
				it.Dot = kit.StatusDot(r.Category())
				detail = append(detail, kit.Muted(kit.StatusName(q, &r.Issue)))
				if snip := snippet(r); snip != "" {
					detail = append(detail, kit.Muted(" · "+kit.Trunc(snip, 80)))
				}
			} else if is, _ := c.Store.Issue(h.Ident); is.Identifier != "" {
				it.Dot = kit.StatusDot(is.Category())
				detail = append(detail, kit.Muted(kit.StatusName(q, &is)))
			}
			it.Detail = ui.Spans(detail...)
		}
		items = append(items, it)
	}
	sel := ""
	if len(hits) > 0 {
		sel = order[orderIndex(order, kit.Move(o.cursor, len(hits), 0))].ID
	}
	query := o.q.String()
	cur := len([]rune(query))
	state := ui.StateReady
	if o.loading && len(hits) == 0 {
		state = ui.StateLoading
	}
	empty := "Type a title, words from a description or comment, or an identifier like NW-42."
	if strings.TrimSpace(query) != "" && !o.loading {
		empty = "Nothing matches “" + strings.TrimSpace(query) + "”."
		if !o.includeClosed {
			empty += " Tab includes closed issues."
		}
	}
	pk := ui.Picker{
		PickerCommon: ui.PickerCommon{Key: "search", Role: "mc.search",
			OnSelect: func(ev *tern.Select) {
				o.mu.Lock()
				for i, h := range o.hitsLocked(c) {
					if h.Kind+":"+h.ID+":"+h.Ident == ev.Item {
						o.cursor = i
					}
				}
				o.mu.Unlock()
				c.Redraw()
			},
			OnActivate: func(ev *tern.Activate) {
				o.mu.Lock()
				for _, h := range o.hitsLocked(c) {
					if h.Kind+":"+h.ID+":"+h.Ident == ev.Item {
						o.chooseLocked(c, h)
						break
					}
				}
				o.mu.Unlock()
				c.Redraw()
			},
			OnAction: map[string]func(*tern.Action){
				"close": func(*tern.Action) { o.Close(); c.Redraw() },
				"clear": func(*tern.Action) { o.mu.Lock(); o.q.Clear(); o.queryLocked(c); o.mu.Unlock(); c.Redraw() },
				"open": func(*tern.Action) {
					o.mu.Lock()
					if hs := o.hitsLocked(c); len(hs) > 0 {
						o.chooseLocked(c, hs[kit.Move(o.cursor, len(hs), 0)])
					}
					o.mu.Unlock()
					c.Redraw()
				},
				"strip": func(*tern.Action) {
					o.mu.Lock()
					o.includeClosed = !o.includeClosed
					o.queryLocked(c)
					o.mu.Unlock()
					c.Redraw()
				},
			}},
		Size:        ui.SizeMD,
		Icon:        ui.IconSearch,
		Query:       &query,
		Cursor:      &cur,
		Placeholder: "Search issues and projects, or type NW-123…",
		Noun:        "results",
		State:       state,
		Items:       items,
		Order:       order,
		Selected:    sel,
		Empty:       ui.T(empty),
		Strip:       &ui.Strip{Items: []ui.StripChip{{ID: "closed", Label: ui.T("Include closed"), On: o.includeClosed}}},
		// the web dialog's footer hints (navigate / open / close); Tern folds picker keycaps, so the
		// keys are part of the labels
		Actions: []ui.PickerAction{{ID: "move", Label: "↑↓  Navigate", Disabled: true},
			{ID: "close", Label: "esc  Close", End: true}, {ID: "open", Label: "↵  Open", Primary: true, End: true, Disabled: len(hits) == 0}},
	}
	if o.err != nil {
		pk.State, pk.Message = ui.StateError, ui.T("Search failed: "+o.err.Error())
	}
	return pk
}

// orderIndex maps the n-th hit to its index in order (group headers interleave).
func orderIndex(order []ui.OrderEntry, n int) int {
	seen := -1
	for i, e := range order {
		if e.Group == "" {
			seen++
			if seen == n {
				return i
			}
		}
	}
	return 0
}

func snippet(r *domain.SearchResult) string {
	for _, p := range []*string{r.MatchedCommentSnippet, r.MatchedDescriptionSnippet, r.MatchedSnippet} {
		if p != nil && *p != "" && r.MatchSource != "title" {
			return strings.Join(strings.Fields(*p), " ")
		}
	}
	return ""
}
