package filter

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/stencil-hq/tern-sdk/go/tern"
	"github.com/stencil-hq/tern-sdk/go/tern/ui"

	"github.com/theblazehen/tern-multica/internal/app"
	"github.com/theblazehen/tern-multica/internal/kit"
	"github.com/theblazehen/tern-multica/internal/store"
)

// Panel is the filter sheet: dimensions with their current values, then one dimension's values
// with checkboxes, is / is-not and facet counts, a date-range prompt, and the advanced tree editor.
// While open it captures the keyboard (embedders return Capturing() from their view).
type Panel struct {
	// HideRelation drops the relationship dimension (My issues fixes it by scope).
	HideRelation bool
	// OnChange runs after every edit of the model (embedders reset paging/cursor there).
	OnChange func()

	open    bool
	m       *Model
	base    store.ListSpec
	mode    int
	dimCur  int
	valCur  int
	dim     Dim
	filter  kit.Line
	rng     kit.Line
	rngFld  string
	rngErr  string
	counter Counter
	adv     advEditor
}

const (
	modeDims = iota
	modeValues
	modeRange
	modeAdvanced
)

// Open shows the panel over m. base is the list spec without the model (scope kind, display,
// search): facet counts apply the rest of the query to it.
func (p *Panel) Open(c *app.Ctx, m *Model, base store.ListSpec) { p.OpenAt(c, m, base, "") }

// OpenAt opens the panel directly on one dimension's values ("" for the dimension list).
func (p *Panel) OpenAt(c *app.Ctx, m *Model, base store.ListSpec, dim string) {
	p.open, p.m, p.base, p.mode = true, m, base, modeDims
	p.filter.Clear()
	if dim != "" {
		for i, d := range p.dims(c) {
			if d.ID == dim {
				p.dimCur = i
				p.enterDim(d)
			}
		}
	}
	c.Redraw()
}

// IsOpen reports whether the panel shows.
func (p *Panel) IsOpen() bool { return p != nil && p.open }

// Capturing is true while the panel is open.
func (p *Panel) Capturing() bool { return p.IsOpen() }

// Close hides the panel.
func (p *Panel) Close() { p.open = false }

// Refresh drops cached counts (after a mutation).
func (p *Panel) Refresh() { p.counter.Reset() }

func (p *Panel) dims(c *app.Ctx) []Dim {
	props, _ := c.Store.Properties()
	return Dims(props, p.HideRelation)
}

func (p *Panel) changed(c *app.Ctx) {
	if p.OnChange != nil {
		p.OnChange()
	}
	c.Redraw()
}

func (p *Panel) enterDim(d Dim) {
	p.dim, p.mode, p.valCur = d, modeValues, 0
	p.filter.Clear()
}

// visibleChoices are the dimension's values matching the typed filter, plus range prompts for dates.
func (p *Panel) visibleChoices(cat Catalog) []Value {
	all := Choices(p.dim.ID, cat)
	// selected values that are no longer offered (stale ids, custom ranges) stay visible to uncheck
	for _, v := range p.m.Values(p.dim.ID) {
		if !slices.ContainsFunc(all, func(x Value) bool { return x.ID == v }) {
			all = append(all, Value{ID: v, Label: ValueLabel(p.dim.ID, v, cat)})
		}
	}
	if p.dim.ID == DimDate {
		all = append(all, Value{ID: "range:created_at", Label: "Created between…"}, Value{ID: "range:updated_at", Label: "Updated between…"})
	}
	q := strings.TrimSpace(p.filter.String())
	if q == "" {
		return all
	}
	var out []Value
	for _, v := range all {
		if lowerContains(v.Label+" "+v.Detail, q) {
			out = append(out, v)
		}
	}
	return out
}

// Hints is the key legend for the panel's state.
func (p *Panel) Hints(c *app.Ctx) []app.Hint {
	switch p.mode {
	case modeValues:
		h := []app.Hint{{Keys: "↑↓", What: "move"}, {Keys: "space", What: "toggle"}}
		if p.dim.Negatable {
			h = append(h, app.Hint{Keys: "tab", What: "is / is not"})
		}
		return append(h, app.Hint{Keys: "type", What: "find"}, app.Hint{Keys: "ctrl-x", What: "clear"}, app.Hint{Keys: "esc", What: "back"})
	case modeRange:
		return []app.Hint{{Keys: "enter", What: "apply"}, {Keys: "esc", What: "back"}}
	case modeAdvanced:
		return p.adv.hints()
	}
	return []app.Hint{{Keys: "j/k", What: "move"}, {Keys: "enter", What: "values"}, {Keys: "!", What: "is / is not"},
		{Keys: "x", What: "clear"}, {Keys: "X", What: "clear all"}, {Keys: "a", What: "advanced"}, {Keys: "esc", What: "done"}}
}

// Key handles a key while open; it always reports true (the panel is modal).
func (p *Panel) Key(c *app.Ctx, k tern.Key) bool {
	if !p.open {
		return false
	}
	defer c.Redraw()
	switch p.mode {
	case modeValues:
		p.keyValues(c, k)
	case modeRange:
		p.keyRange(c, k)
	case modeAdvanced:
		if !p.adv.key(c, p, k) {
			p.mode = modeDims
		}
	default:
		p.keyDims(c, k)
	}
	return true
}

func (p *Panel) keyDims(c *app.Ctx, k tern.Key) {
	dims := p.dims(c)
	switch {
	case k.Name == "escape" || k.Name == "q" || k.Name == "f":
		p.open = false
	case k.Name == "j" || k.Name == "down" || (k.Ctrl && k.Name == "n"):
		p.dimCur = kit.Move(p.dimCur, len(dims), 1)
	case k.Name == "k" || k.Name == "up" || (k.Ctrl && k.Name == "p"):
		p.dimCur = kit.Move(p.dimCur, len(dims), -1)
	case k.Name == "g" && !k.Shift:
		p.dimCur = 0
	case k.Name == "g" && k.Shift:
		p.dimCur = len(dims) - 1
	case k.Name == "enter" || k.Name == "l" || k.Name == "right" || k.Name == "space":
		if len(dims) > 0 {
			p.enterDim(dims[kit.Move(p.dimCur, len(dims), 0)])
		}
	case k.Text == "!" || k.Name == "tab":
		if len(dims) > 0 {
			d := dims[kit.Move(p.dimCur, len(dims), 0)]
			if d.Negatable && len(p.m.Values(d.ID)) > 0 {
				p.m.SetNegated(d.ID, !p.m.Negated(d.ID))
				p.changed(c)
			}
		}
	case k.Name == "x" && k.Shift:
		p.m.Clear()
		p.changed(c)
	case k.Name == "x" || k.Name == "delete" || k.Name == "backspace":
		if len(dims) > 0 {
			p.m.Set(dims[kit.Move(p.dimCur, len(dims), 0)].ID, nil)
			p.changed(c)
		}
	case k.Name == "a":
		p.adv.start(p.m)
		p.mode = modeAdvanced
	}
}

func (p *Panel) keyValues(c *app.Ctx, k tern.Key) {
	cat := CatalogFrom(c.Store)
	vis := p.visibleChoices(cat)
	switch {
	case k.Name == "escape":
		p.mode = modeDims
		return
	case k.Name == "backspace" && p.filter.Empty():
		p.mode = modeDims
		return
	case k.Name == "down" || (k.Ctrl && k.Name == "n"):
		p.valCur = kit.Move(p.valCur, len(vis), 1)
		return
	case k.Name == "up" || (k.Ctrl && k.Name == "p"):
		p.valCur = kit.Move(p.valCur, len(vis), -1)
		return
	case k.Name == "tab":
		if p.dim.Negatable && len(p.m.Values(p.dim.ID)) > 0 {
			p.m.SetNegated(p.dim.ID, !p.m.Negated(p.dim.ID))
			p.changed(c)
		}
		return
	case k.Ctrl && k.Name == "x":
		p.m.Set(p.dim.ID, nil)
		p.changed(c)
		return
	case k.Name == "space" || k.Name == "enter":
		if len(vis) == 0 {
			return
		}
		p.toggleValue(c, vis[kit.Move(p.valCur, len(vis), 0)].ID)
		return
	}
	if p.filter.Key(k) == kit.Edited {
		p.valCur = 0
	}
}

func (p *Panel) toggleValue(c *app.Ctx, id string) {
	if fld, ok := strings.CutPrefix(id, "range:"); ok {
		p.rngFld, p.rngErr, p.mode = fld, "", modeRange
		p.rng.Set("")
		if d := p.m.Query.DateFilter; d != nil && d.Field == fld && d.Preset == "" {
			p.rng.Set(d.From + ".." + d.To)
		}
		return
	}
	p.m.Toggle(p.dim, id)
	p.changed(c)
}

var dateRange = regexp.MustCompile(`^\s*(\d{4}-\d{2}-\d{2})\s*(?:\.\.|–|-|to)\s*(\d{4}-\d{2}-\d{2})\s*$`)

// ParseRange parses "YYYY-MM-DD..YYYY-MM-DD" (a single date means that day); from must not be after to.
func ParseRange(s string) (from, to string, err error) {
	s = strings.TrimSpace(s)
	if m := dateRange.FindStringSubmatch(s); m != nil {
		from, to = m[1], m[2]
	} else if regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`).MatchString(s) {
		from, to = s, s
	} else {
		return "", "", fmt.Errorf("use YYYY-MM-DD..YYYY-MM-DD")
	}
	for _, d := range []string{from, to} {
		y, _ := strconv.Atoi(d[:4])
		mo, _ := strconv.Atoi(d[5:7])
		da, _ := strconv.Atoi(d[8:])
		if y < 1970 || mo < 1 || mo > 12 || da < 1 || da > 31 {
			return "", "", fmt.Errorf("%s is not a date", d)
		}
	}
	if from > to {
		return "", "", fmt.Errorf("the range starts after it ends")
	}
	return from, to, nil
}

func (p *Panel) keyRange(c *app.Ctx, k tern.Key) {
	switch p.rng.Key(k) {
	case kit.Cancelled:
		p.mode = modeValues
	case kit.Submitted:
		from, to, err := ParseRange(p.rng.String())
		if err != nil {
			p.rngErr = err.Error()
			return
		}
		p.m.Set(DimDate, []string{p.rngFld + ":" + from + ".." + to})
		p.changed(c)
		p.mode = modeValues
	case kit.Edited:
		p.rngErr = ""
	}
}

// Overlay renders the sheet for the layer region (nil when closed).
func (p *Panel) Overlay(c *app.Ctx, sz app.Size) tern.Element {
	if !p.open {
		return nil
	}
	if p.mode == modeAdvanced && p.adv.pick.Open() {
		return p.adv.pick.Overlay()
	}
	cat := CatalogFrom(c.Store)
	var head, meta string
	var body []tern.Element
	switch p.mode {
	case modeValues, modeRange:
		head = p.dim.Label
		body = p.valuesBody(c, cat)
		if n := len(p.m.Values(p.dim.ID)); n > 0 {
			meta = fmt.Sprintf("%d selected", n)
		}
	case modeAdvanced:
		head = "Advanced filter"
		body = p.adv.body(c, cat, sz)
		meta = fmt.Sprintf("%d / %d conditions", CountConditions(p.adv.root), maxConditions)
	default:
		head = "Filters"
		body = p.dimsBody(c, cat)
		if n := p.m.Active(); n > 0 {
			meta = fmt.Sprintf("%d active", n)
		}
	}
	if err := p.counter.Err(); err != nil {
		body = append(body, ui.Text{Common: ui.Common{Key: "ferr"}, Spans: []ui.Span{kit.Sp("Counts unavailable: "+err.Error(), "warning")}})
	}
	body = append(body, kit.Legend(p.Hints(c)))
	o := ui.Overlay{Common: ui.Common{Key: "filter-panel"}, Side: ui.SideRight, Modal: true, Head: ui.T(head), Icon: "funnel",
		Meta: ui.Spans(kit.Muted(meta)), Children: body}
	switch sz.Density {
	case app.Compact:
		o.Side, o.SizeFrac = ui.SideBottom, 0.9
	case app.Normal:
		o.SizeFrac = 0.62
	default:
		o.SizeFrac = 0.4
	}
	return o
}

func (p *Panel) dimsBody(c *app.Ctx, cat Catalog) []tern.Element {
	dims := p.dims(c)
	cur := kit.Move(p.dimCur, len(dims), 0)
	rows := make([]ui.TableRow, 0, len(dims))
	for _, d := range dims {
		vals := p.m.Values(d.ID)
		names := make([]string, 0, len(vals))
		for _, v := range vals {
			names = append(names, ValueLabel(d.ID, v, cat))
		}
		op := ""
		if len(vals) > 0 && !d.Single {
			op = "is"
			if p.m.Negated(d.ID) {
				op = "is not"
			}
		}
		val := kit.Muted("any")
		if len(names) > 0 {
			val = kit.Sp(kit.Trunc(strings.Join(names, ", "), 40), "accent")
		}
		rows = append(rows, ui.TableRow{ID: d.ID, Cells: map[string]ui.Cell{
			"dim": ui.T(d.Label),
			"op":  ui.TextCell{Text: ui.Spans(kit.Muted(op))},
			"val": ui.TextCell{Text: ui.Spans(val)},
		}})
	}
	sel := ""
	if len(dims) > 0 {
		sel = dims[cur].ID
	}
	tbl := ui.Table{
		Common: ui.Common{Key: "dims",
			OnSelect: func(e *tern.Select) {
				for i, d := range dims {
					if d.ID == e.Item {
						p.dimCur = i
					}
				}
				c.Redraw()
			},
			OnActivate: func(e *tern.Activate) {
				for i, d := range dims {
					if d.ID == e.Item {
						p.dimCur = i
						p.enterDim(d)
					}
				}
				c.Redraw()
			}},
		Cols:       []ui.Column{{ID: "dim", Head: ui.T("Dimension"), Priority: 9}, {ID: "op", Head: ui.T(""), Priority: 5}, {ID: "val", Head: ui.T("Values"), Grow: 1, Priority: 8}},
		Rows:       rows,
		Selectable: true,
		Selected:   sel,
	}
	out := []tern.Element{tbl}
	if a := p.m.Query.AdvancedFilter; a != nil && len(a.Children) > 0 {
		out = append(out, ui.Text{Common: ui.Common{Key: "advsum"}, Spans: []ui.Span{kit.Muted("Advanced: "), kit.Sp(fmt.Sprintf("%d conditions, match %s", CountConditions(*a), a.Match), "accent")}})
	}
	return out
}

func (p *Panel) valuesBody(c *app.Ctx, cat Catalog) []tern.Element {
	var out []tern.Element
	if p.dim.Negatable {
		active := "is"
		if p.m.Negated(p.dim.ID) {
			active = "not"
		}
		out = append(out, ui.Tabs{Common: ui.Common{Key: "neg", OnSelect: func(e *tern.Select) {
			if len(p.m.Values(p.dim.ID)) > 0 {
				p.m.SetNegated(p.dim.ID, e.Item == "not")
				p.changed(c)
			}
		}}, Variant: ui.TabsSegmented, Active: active, Items: []ui.Tab{{ID: "is", Label: ui.T("is")}, {ID: "not", Label: ui.T("is not")}}})
	}
	if p.mode == modeRange {
		label := "Created between"
		if p.rngFld == "updated_at" {
			label = "Updated between"
		}
		out = append(out, ui.Text{Common: ui.Common{Key: "rl"}, Spans: []ui.Span{kit.Muted(label + " (local days, inclusive)")}},
			p.rng.Node("range", "2026-11-01..2026-11-30"))
		if p.rngErr != "" {
			out = append(out, ui.Text{Common: ui.Common{Key: "re"}, Spans: []ui.Span{kit.Sp(p.rngErr, "error")}})
		}
		return out
	}
	out = append(out, p.filter.Node("find", "Type to find a value"))
	vis := p.visibleChoices(cat)
	counts := p.counter.Counts(c, p.base, *p.m, p.dim.ID, cat)
	rows := make([]ui.TableRow, 0, len(vis))
	for _, v := range vis {
		mark := kit.Muted("☐")
		if p.m.Has(p.dim.ID, v.ID) {
			mark = kit.Sp("☑", "accent")
		}
		label := []ui.Span{mark, kit.Sp("  ", "")}
		if v.Tone != "" {
			label = append(label, kit.Sp("● ", kit.ToneStyle(v.Tone)))
		}
		label = append(label, kit.Sp(v.Label, ""))
		if v.Detail != "" {
			label = append(label, kit.Muted("  "+v.Detail))
		}
		cnt := ""
		if n, ok := counts[v.ID]; ok {
			cnt = strconv.Itoa(n)
		} else if counts != nil && !strings.HasPrefix(v.ID, "range:") {
			cnt = "0"
		}
		rows = append(rows, ui.TableRow{ID: v.ID, Cells: map[string]ui.Cell{
			"label": ui.TextCell{Text: ui.Spans(label...)},
			"n":     ui.T(cnt),
		}})
	}
	sel := ""
	if len(vis) > 0 {
		sel = vis[kit.Move(p.valCur, len(vis), 0)].ID
	}
	lo, hi := kit.Page(kit.Move(p.valCur, len(vis), 0), len(rows), 24)
	out = append(out, ui.Table{
		Common: ui.Common{Key: "vals",
			OnSelect: func(e *tern.Select) {
				for i, v := range vis {
					if v.ID == e.Item {
						p.valCur = i
					}
				}
				c.Redraw()
			},
			OnActivate: func(e *tern.Activate) { p.toggleValue(c, e.Item); c.Redraw() }},
		Cols: []ui.Column{{ID: "label", Head: ui.T("Value"), Grow: 1, Priority: 9},
			{ID: "n", Head: ui.T("Issues"), Align: ui.AlignEnd, Mono: true, Priority: 7}},
		Rows:       rows[lo:hi],
		Selectable: true,
		Selected:   sel,
		Empty:      ui.T("Nothing matches."),
	})
	if hi-lo < len(rows) {
		out = append(out, ui.Text{Common: ui.Common{Key: "more"}, Spans: []ui.Span{kit.Muted(fmt.Sprintf("%d–%d of %d", lo+1, hi, len(rows)))}})
	}
	return out
}
