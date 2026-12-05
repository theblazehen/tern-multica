package kit

import (
	"strings"
	"unicode"

	"github.com/stencil-hq/tern-sdk/go/tern"
	"github.com/stencil-hq/tern-sdk/go/tern/ui"
)

// PickItem is one choice in a Pick.
type PickItem struct {
	ID     string
	Label  string
	Detail string
	Tone   ui.Tone // status dot, "" for none
}

// Pick is a modal chooser (status, assignee, project, labels, …): a searchable list over a fixed set of
// items. It is not a command palette: views open it for one specific edit and it closes itself.
// Typing filters; up/down (or ctrl-n/p) move; enter picks (space toggles in Multi mode); escape cancels.
type Pick struct {
	Title string
	Noun  string
	Items []PickItem
	// Multi allows several picks (space toggles, enter confirms); Current pre-marks ids.
	Multi   bool
	Current map[string]bool
	// Role is the picker's data-role: RolePickStatus / RolePickPriority draw the items' dots as the web's
	// status / priority glyphs (pass StatusDot / PriorityDot tones then); "" keeps plain colored dots.
	Role string

	Query  Line
	Cursor int
	open   bool
}

// OpenPick starts a chooser. current marks ids already selected (shown as checked in Multi mode).
func OpenPick(title, noun string, items []PickItem, multi bool, current ...string) *Pick {
	p := &Pick{Title: title, Noun: noun, Items: items, Multi: multi, Current: map[string]bool{}, open: true}
	for _, id := range current {
		p.Current[id] = true
	}
	return p
}

// Open reports whether the chooser is showing.
func (p *Pick) Open() bool { return p != nil && p.open }

// Close hides it.
func (p *Pick) Close() { p.open = false }

// Visible is the items matching the query, best matches first (subsequence match, prefix and word-start
// hits rank higher).
func (p *Pick) Visible() []PickItem {
	q := strings.ToLower(strings.TrimSpace(p.Query.String()))
	if q == "" {
		return p.Items
	}
	type scored struct {
		it PickItem
		sc int
	}
	var hits []scored
	for _, it := range p.Items {
		if sc, ok := fuzzy(q, strings.ToLower(it.Label+" "+it.Detail+" "+it.ID)); ok {
			hits = append(hits, scored{it, sc})
		}
	}
	for i := 1; i < len(hits); i++ { // stable insertion sort by score
		for j := i; j > 0 && hits[j].sc < hits[j-1].sc; j-- {
			hits[j], hits[j-1] = hits[j-1], hits[j]
		}
	}
	out := make([]PickItem, len(hits))
	for i, h := range hits {
		out[i] = h.it
	}
	return out
}

// fuzzy reports whether q is a subsequence of s; lower scores are better.
func fuzzy(q, s string) (int, bool) {
	if i := strings.Index(s, q); i >= 0 {
		return i, true // contiguous match beats subsequence
	}
	qi, score, last := 0, 100, -1
	qr := []rune(q)
	for i, r := range []rune(s) {
		if qi < len(qr) && unicode.ToLower(r) == qr[qi] {
			if last >= 0 {
				score += i - last - 1
			}
			last = i
			qi++
		}
	}
	return score, qi == len(qr)
}

// PickEvent is what a key did to the chooser.
type PickEvent int

const (
	PickNone      PickEvent = iota // still open
	PickChosen                     // single pick made, or Multi confirmed: read Chosen
	PickCancelled                  // closed without a choice
)

// Key feeds a key. On PickChosen, Chosen() is the pick (one id; or in Multi mode the marked ids).
func (p *Pick) Key(k tern.Key) PickEvent {
	vis := p.Visible()
	switch {
	case k.Name == "escape":
		p.open = false
		return PickCancelled
	case k.Name == "down" || (k.Ctrl && k.Name == "n"):
		p.Cursor = Move(p.Cursor, len(vis), 1)
		return PickNone
	case k.Name == "up" || (k.Ctrl && k.Name == "p"):
		p.Cursor = Move(p.Cursor, len(vis), -1)
		return PickNone
	case k.Name == "enter":
		if p.Multi {
			p.open = false
			return PickChosen
		}
		if len(vis) == 0 {
			return PickNone
		}
		p.Current = map[string]bool{vis[Move(p.Cursor, len(vis), 0)].ID: true}
		p.open = false
		return PickChosen
	case p.Multi && k.Name == "space" && len(vis) > 0:
		id := vis[Move(p.Cursor, len(vis), 0)].ID
		if p.Current[id] {
			delete(p.Current, id)
		} else {
			p.Current[id] = true
		}
		return PickNone
	}
	if p.Query.Key(k) == Edited {
		p.Cursor = 0
	}
	return PickNone
}

// Chosen returns the marked ids in item order.
func (p *Pick) Chosen() []string {
	var out []string
	for _, it := range p.Items {
		if p.Current[it.ID] {
			out = append(out, it.ID)
		}
	}
	return out
}

// Overlay renders the chooser as Tern's picker sheet for the surface's layer region.
func (p *Pick) Overlay() tern.Element {
	if !p.Open() {
		return nil
	}
	vis := p.Visible()
	items := make([]ui.PickerItem, len(vis))
	for i, it := range vis {
		items[i] = ui.PickerItem{ID: it.ID, Label: ui.T(it.Label), Detail: ui.T(it.Detail), Dot: it.Tone}
	}
	q := p.Query.String()
	cur := p.Query.cursor16()
	sel := ""
	if len(vis) > 0 {
		sel = vis[Move(p.Cursor, len(vis), 0)].ID
	}
	var current []string
	for id := range p.Current {
		current = append(current, id)
	}
	total := len(p.Items)
	return ui.Picker{
		PickerCommon: ui.PickerCommon{Key: "pick", Role: p.Role},
		Size:         ui.SizeMD,
		Title:        ui.T(p.Title),
		Noun:         p.Noun,
		Query:        &q,
		Cursor:       &cur,
		Placeholder:  "Type to filter",
		Items:        items,
		Selected:     sel,
		Current:      current,
		Total:        &total,
		Empty:        ui.T("Nothing matches."),
	}
}
