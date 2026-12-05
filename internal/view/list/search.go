package list

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/stencil-hq/tern-sdk/go/tern"
	"github.com/stencil-hq/tern-sdk/go/tern/ui"

	"github.com/theblazehen/tern-multica/internal/app"
	"github.com/theblazehen/tern-multica/internal/domain"
	"github.com/theblazehen/tern-multica/internal/kit"
)

// searchDebounce is the web's server-search debounce (V/search/use-server-search.ts).
const searchDebounce = 300 * time.Millisecond

// search is the `/` mode: GET /api/issues/search with a 300 ms debounce and an include-closed
// toggle; results replace the list until escape.
type search struct {
	active        bool
	typing        bool // the field has the keys (else j/k move through results)
	line          kit.Line
	includeClosed bool
	cur           int

	mu      sync.Mutex
	seq     int
	timer   *time.Timer
	results []domain.SearchResult
	forQ    string
	busy    bool
	err     error
}

func (s *search) open() {
	s.active, s.typing = true, true
	s.cur = 0
}

func (s *search) close() {
	s.mu.Lock()
	if s.timer != nil {
		s.timer.Stop()
	}
	s.seq++
	s.results, s.forQ, s.err, s.busy = nil, "", nil, false
	s.mu.Unlock()
	s.active, s.typing = false, false
	s.line.Clear()
}

// schedule (re)starts the debounce for the current text.
func (s *search) schedule(c *app.Ctx) {
	q := strings.TrimSpace(s.line.String())
	closed := s.includeClosed
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.timer != nil {
		s.timer.Stop()
	}
	s.seq++
	seq := s.seq
	if q == "" {
		s.results, s.forQ, s.err, s.busy = nil, "", nil, false
		return
	}
	s.busy = true
	s.timer = time.AfterFunc(searchDebounce, func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		res, err := c.Store.Search(ctx, q, closed)
		s.mu.Lock()
		if seq == s.seq {
			s.results, s.forQ, s.err, s.busy = res, q, err, false
		}
		s.mu.Unlock()
		c.Redraw()
	})
}

func (s *search) snapshot() ([]domain.SearchResult, string, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.results, s.forQ, s.busy, s.err
}

func (s *search) hints() []app.Hint {
	if s.typing {
		return []app.Hint{{Keys: "type", What: "search"}, {Keys: "↑↓", What: "move"}, {Keys: "enter", What: "open"},
			{Keys: "tab", What: "include closed"}, {Keys: "esc", What: "close"}}
	}
	return []app.Hint{{Keys: "j/k", What: "move"}, {Keys: "enter", What: "open"}, {Keys: "/", What: "edit"}, {Keys: "esc", What: "close"}}
}

// key handles a key in search mode; open is called with the chosen issue identifier.
func (s *search) key(c *app.Ctx, k tern.Key, open func(ident string)) {
	res, _, _, _ := s.snapshot()
	switch {
	case k.Name == "escape":
		if s.typing && len(res) > 0 {
			s.typing = false
			return
		}
		s.close()
		return
	case k.Name == "down" || (k.Ctrl && k.Name == "n") || (!s.typing && k.Name == "j"):
		s.cur = kit.Move(s.cur, len(res), 1)
		return
	case k.Name == "up" || (k.Ctrl && k.Name == "p") || (!s.typing && k.Name == "k"):
		s.cur = kit.Move(s.cur, len(res), -1)
		return
	case k.Name == "tab":
		s.includeClosed = !s.includeClosed
		s.schedule(c)
		return
	case k.Name == "enter":
		if len(res) > 0 {
			open(res[kit.Move(s.cur, len(res), 0)].Identifier)
		}
		return
	case !s.typing && k.Name == "/":
		s.typing = true
		return
	}
	if !s.typing {
		return
	}
	if s.line.Key(k) == kit.Edited {
		s.cur = 0
		s.schedule(c)
	}
}

func snippet(r domain.SearchResult) string {
	for _, p := range []*string{r.MatchedSnippet, r.MatchedDescriptionSnippet, r.MatchedCommentSnippet} {
		if p != nil && *p != "" {
			return strings.Join(strings.Fields(*p), " ")
		}
	}
	return ""
}

// render draws the search field (with Include closed) and the results as web list rows: status
// glyph, priority, id, title, the matched snippet after it, project, avatar.
func (s *search) render(c *app.Ctx, sz app.Size, rowsMax int, open func(ident string)) []tern.Element {
	res, forQ, busy, err := s.snapshot()
	qc := c.Store.QueryContext()
	closedBtn := ui.Button{Common: ui.Common{Key: "closed", Title: "Include done and cancelled issues (tab)", OnClick: func(*tern.Action) {
		s.includeClosed = !s.includeClosed
		s.schedule(c)
		c.Redraw()
	}}, Text: "Include closed", On: s.includeClosed, Size: ui.SizeSM, Variant: ui.ButtonQuiet, Keys: []string{"tab"}}
	if sz.Density == app.Compact {
		closedBtn.Text, closedBtn.Icon = "", "eye"
	}
	field := s.line.Node("search", "Search issues by title, description or comments")
	out := []tern.Element{ui.Row{Common: ui.Common{Key: "sbar", Role: "list.search"}, Gap: ui.GapSM, Align: ui.AlignCenter,
		Children: []tern.Element{ui.Icon{Common: ui.Common{Key: "i"}, Name: "search"}, ui.Col{Common: ui.Common{Key: "sf", Grow: 1}, Children: []tern.Element{field}}, closedBtn}}}
	switch {
	case strings.TrimSpace(s.line.String()) == "":
		out = append(out, kit.Empty("Search the workspace", "Type to search titles, descriptions and comments on the server."))
		return out
	case err != nil:
		out = append(out, kit.Failed("search results", err))
		return out
	case busy && forQ == "":
		out = append(out, kit.Loading("results"))
		return out
	case len(res) == 0:
		out = append(out, kit.Empty("No matches", "Nothing matches “"+forQ+"”. Try fewer words or include closed issues."))
		return out
	}
	cur := kit.Move(s.cur, len(res), 0)
	lo, hi := kit.Page(cur, len(res), rowsMax)
	variant := kit.VariantFor(sz)
	now := c.Store.Now()
	rows := make([]tern.Element, 0, hi-lo)
	for i := lo; i < hi; i++ {
		r := &res[i]
		idx, ident := i, r.Identifier
		var extra []tern.Element
		if sn := snippet(*r); sn != "" && variant != kit.VariantCompact && variant != kit.VariantMaster {
			extra = append(extra, ui.Text{Common: ui.Common{Key: "snip", Role: kit.RoleCaption, Grow: 1, Basis: ui.BasisFrac(0), Title: sn}, Text: sn, Lines: 1, Truncate: ui.TruncateEnd})
		}
		rows = append(rows, kit.IssueLine(qc, &r.Issue, now, kit.LineOpts{Variant: variant, TwoLine: narrowMaster(sz), Key: "r:" + r.ID,
			Running: qc.Running[r.ID], Selected: i == cur, Cursor: i == cur, ShowStatus: true, Extra: extra,
			OnClick:    func(*tern.Action) { s.cur, s.typing = idx, false; c.Redraw() },
			OnDblClick: func(*tern.Action) { s.cur = idx; open(ident); c.Redraw() },
		}))
	}
	more := ""
	if busy {
		more = " · searching…"
	}
	out = append(out, ui.Col{Common: ui.Common{Key: "results", Role: "list.lines"}, Gap: ui.GapNone, Children: rows},
		ui.Text{Common: ui.Common{Key: "scount", Role: "list.foot"}, Text: plural(len(res), "result") + " from the server search" + more, Lines: 1})
	return out
}
