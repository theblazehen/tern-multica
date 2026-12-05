package filter

import (
	"fmt"
	"slices"
	"strings"

	"github.com/stencil-hq/tern-sdk/go/tern"
	"github.com/stencil-hq/tern-sdk/go/tern/ui"

	"github.com/theblazehen/tern-multica/internal/app"
	"github.com/theblazehen/tern-multica/internal/domain"
	"github.com/theblazehen/tern-multica/internal/kit"
)

// The advanced filter is the web UI's tree (K/issues/stores/filter-tree.ts): a root group
// {match all|any} whose children are conditions {field, negated, values} or groups of conditions
// (one level of nesting), at most 50 conditions. It ANDs with the simple filters.

const maxConditions = 50

// advFields are the condition fields in the web's order (properties appended at runtime).
var advFields = []struct{ ID, Label string }{
	{domain.DimStatus, "Status"}, {domain.DimPriority, "Priority"}, {domain.DimAssignee, "Assignee"},
	{domain.DimCreator, "Creator"}, {domain.DimProject, "Project"}, {domain.DimProjectStatus, "Project status"},
	{domain.DimLabel, "Label"}, {domain.DimRelation, "Relationship"}, {domain.DimDueDate, "Due date"},
}

// advRow is one rendered line of the tree; path addresses the node (nil = root).
type advRow struct {
	path  []int
	depth int
	node  domain.AdvancedNode
}

// flattenTree lists the tree depth-first: the root, its children, grandchildren under groups.
func flattenTree(root domain.AdvancedNode) []advRow {
	out := []advRow{{path: nil, depth: 0, node: root}}
	for i, ch := range root.Children {
		out = append(out, advRow{path: []int{i}, depth: 1, node: ch})
		if !isCondition(ch) {
			for j, g := range ch.Children {
				out = append(out, advRow{path: []int{i, j}, depth: 2, node: g})
			}
		}
	}
	return out
}

// nodeAt returns a pointer into root for path.
func nodeAt(root *domain.AdvancedNode, path []int) *domain.AdvancedNode {
	n := root
	for _, i := range path {
		if i < 0 || i >= len(n.Children) {
			return nil
		}
		n = &n.Children[i]
	}
	return n
}

// removeAt deletes the node at path (path non-empty); emptied sub-groups are dropped too.
func removeAt(root *domain.AdvancedNode, path []int) {
	parent := nodeAt(root, path[:len(path)-1])
	if parent == nil {
		return
	}
	i := path[len(path)-1]
	parent.Children = slices.Delete(slices.Clone(parent.Children), i, i+1)
	if len(path) == 2 && len(parent.Children) == 0 {
		removeAt(root, path[:1])
	}
}

type advEditor struct {
	root    domain.AdvancedNode
	cur     int
	pick    *kit.Pick
	picking string // "field" | "values"
	group   []int  // where a new condition goes (nil = root)
	field   string // the field being added
	editing []int  // condition whose values are being edited (nil when adding)
	seq     int
	err     string
}

func (a *advEditor) start(m *Model) {
	a.root = domain.AdvancedNode{Type: "group", Match: "all"}
	if m.Query.AdvancedFilter != nil {
		a.root = cloneNode(*m.Query.AdvancedFilter)
		if a.root.Match == "" {
			a.root.Match = "all"
		}
	}
	a.cur, a.pick, a.err = 0, nil, ""
}

func cloneNode(n domain.AdvancedNode) domain.AdvancedNode {
	n.Children = slices.Clone(n.Children)
	for i := range n.Children {
		n.Children[i] = cloneNode(n.Children[i])
	}
	n.Values = slices.Clone(n.Values)
	return n
}

func (a *advEditor) nextID() string { a.seq++; return fmt.Sprintf("tm%d", a.seq) }

// commit writes the tree into the model (nil when it has no condition).
func (a *advEditor) commit(c *app.Ctx, p *Panel) {
	if CountConditions(a.root) == 0 {
		p.m.Query.AdvancedFilter = nil
	} else {
		n := cloneNode(a.root)
		p.m.Query.AdvancedFilter = &n
	}
	p.changed(c)
}

func (a *advEditor) hints() []app.Hint {
	if a.pick.Open() {
		if a.picking == "values" {
			return []app.Hint{{Keys: "space", What: "toggle"}, {Keys: "enter", What: "done"}, {Keys: "esc", What: "cancel"}}
		}
		return []app.Hint{{Keys: "enter", What: "pick"}, {Keys: "esc", What: "cancel"}}
	}
	return []app.Hint{{Keys: "j/k", What: "move"}, {Keys: "c", What: "condition"}, {Keys: "g", What: "group"},
		{Keys: "m", What: "all/any"}, {Keys: "n", What: "not"}, {Keys: "enter", What: "values"}, {Keys: "d", What: "duplicate"},
		{Keys: "x", What: "delete"}, {Keys: "s", What: "back to simple"}, {Keys: "esc", What: "done"}}
}

func fieldLabel(field string, cat Catalog) string {
	for _, f := range advFields {
		if f.ID == field {
			return f.Label
		}
	}
	if pid, ok := propID(field); ok {
		if def := cat.Q.Properties[pid]; def != nil {
			return def.Name
		}
	}
	return field
}

func (a *advEditor) fieldItems(cat Catalog) []kit.PickItem {
	var items []kit.PickItem
	for _, f := range advFields {
		items = append(items, kit.PickItem{ID: f.ID, Label: f.Label})
	}
	for _, p := range cat.Props {
		if !p.Archived {
			items = append(items, kit.PickItem{ID: DimProperty + ":" + p.ID, Label: p.Name, Detail: "property"})
		}
	}
	return items
}

func valueItems(field string, cat Catalog) []kit.PickItem {
	var items []kit.PickItem
	for _, v := range Choices(field, cat) {
		items = append(items, kit.PickItem{ID: v.ID, Label: v.Label, Detail: v.Detail, Tone: v.Tone})
	}
	return items
}

// key handles a key; false means "leave the editor" (back to the dimension list).
func (a *advEditor) key(c *app.Ctx, p *Panel, k tern.Key) bool {
	cat := CatalogFrom(c.Store)
	if a.pick.Open() {
		switch a.pick.Key(k) {
		case kit.PickChosen:
			a.picked(c, p, cat)
		case kit.PickCancelled:
			a.pick = nil
			if a.editing == nil && a.group != nil { // an empty new group stays out of the tree
				if g := nodeAt(&a.root, a.group); g != nil && len(g.Children) == 0 {
					removeAt(&a.root, a.group)
				}
			}
		}
		return true
	}
	rows := flattenTree(a.root)
	a.cur = kit.Move(a.cur, len(rows), 0)
	row := rows[a.cur]
	a.err = ""
	switch {
	case k.Name == "escape" || k.Name == "q":
		return false
	case k.Name == "j" || k.Name == "down":
		a.cur = kit.Move(a.cur, len(rows), 1)
	case k.Name == "k" || k.Name == "up":
		a.cur = kit.Move(a.cur, len(rows), -1)
	case k.Name == "c":
		if CountConditions(a.root) >= maxConditions {
			a.err = fmt.Sprintf("At most %d conditions.", maxConditions)
			return true
		}
		a.group = nil
		switch {
		case row.depth == 1 && !isCondition(row.node):
			a.group = row.path
		case row.depth == 2:
			a.group = row.path[:1]
		}
		a.editing, a.picking = nil, "field"
		a.pick = kit.OpenPick("Add condition", "field", a.fieldItems(cat), false)
	case k.Name == "g":
		if CountConditions(a.root) >= maxConditions {
			a.err = fmt.Sprintf("At most %d conditions.", maxConditions)
			return true
		}
		a.root.Children = append(a.root.Children, domain.AdvancedNode{Type: "group", ID: a.nextID(), Match: "all"})
		a.group = []int{len(a.root.Children) - 1}
		a.editing, a.picking = nil, "field"
		a.pick = kit.OpenPick("First condition of the group", "field", a.fieldItems(cat), false)
	case k.Name == "m" || (k.Name == "space" && !isCondition(row.node)):
		if n := nodeAt(&a.root, row.path); n != nil && !isCondition(*n) {
			n.Match = map[string]string{"all": "any", "any": "all"}[orAll(n.Match)]
			a.commit(c, p)
		}
	case k.Name == "n":
		if n := nodeAt(&a.root, row.path); n != nil && isCondition(*n) {
			n.Negated = !n.Negated
			a.commit(c, p)
		}
	case (k.Name == "enter" || k.Name == "e") && isCondition(row.node):
		a.editing, a.picking = slices.Clone(row.path), "values"
		cur := make([]string, 0, len(row.node.Values))
		for _, v := range row.node.Values {
			cur = append(cur, v.Eq)
		}
		a.pick = kit.OpenPick(fieldLabel(row.node.Field, cat), "value", valueItems(row.node.Field, cat), true, cur...)
	case k.Name == "d" && row.path != nil:
		n := cloneNode(row.node)
		if CountConditions(a.root)+CountConditions(n) > maxConditions {
			a.err = fmt.Sprintf("At most %d conditions.", maxConditions)
			return true
		}
		n.ID = a.nextID()
		parent := nodeAt(&a.root, row.path[:len(row.path)-1])
		i := row.path[len(row.path)-1]
		parent.Children = slices.Insert(slices.Clone(parent.Children), i+1, n)
		a.commit(c, p)
	case k.Name == "x" || k.Name == "delete":
		if row.path == nil {
			a.root.Children = nil
		} else {
			removeAt(&a.root, row.path)
		}
		a.commit(c, p)
	case k.Name == "s":
		a.root = domain.AdvancedNode{Type: "group", Match: "all"}
		a.commit(c, p)
		return false
	}
	return true
}

func orAll(m string) string {
	if m == "any" {
		return "any"
	}
	return "all"
}

func (a *advEditor) picked(c *app.Ctx, p *Panel, cat Catalog) {
	chosen := a.pick.Chosen()
	a.pick = nil
	switch a.picking {
	case "field":
		if len(chosen) == 0 {
			return
		}
		a.field, a.picking = chosen[0], "values"
		a.pick = kit.OpenPick(fieldLabel(a.field, cat), "value", valueItems(a.field, cat), true)
	case "values":
		vals := make([]domain.PropertyFilterValue, 0, len(chosen))
		for _, v := range chosen {
			vals = append(vals, domain.PropertyFilterValue{Eq: v})
		}
		if a.editing != nil {
			if n := nodeAt(&a.root, a.editing); n != nil {
				if len(vals) == 0 {
					removeAt(&a.root, a.editing)
				} else {
					n.Values = vals
				}
			}
			a.commit(c, p)
			return
		}
		if len(vals) == 0 {
			// an empty new group stays out of the tree
			if a.group != nil {
				if g := nodeAt(&a.root, a.group); g != nil && len(g.Children) == 0 {
					removeAt(&a.root, a.group)
				}
			}
			return
		}
		cond := domain.AdvancedNode{Type: "condition", ID: a.nextID(), Field: a.field, Values: vals}
		target := nodeAt(&a.root, a.group)
		if target == nil {
			target = &a.root
		}
		target.Children = append(target.Children, cond)
		a.cur = len(flattenTree(a.root)) - 1
		a.commit(c, p)
	}
}

func (a *advEditor) body(c *app.Ctx, cat Catalog, sz app.Size) []tern.Element {
	rows := flattenTree(a.root)
	cur := kit.Move(a.cur, len(rows), 0)
	trs := make([]ui.TableRow, 0, len(rows))
	for i, r := range rows {
		indent := strings.Repeat("    ", r.depth)
		var text []ui.Span
		var op, vals ui.Span
		if isCondition(r.node) {
			names := make([]string, 0, len(r.node.Values))
			for _, v := range r.node.Values {
				names = append(names, ValueLabel(r.node.Field, v.Eq, cat))
			}
			text = []ui.Span{kit.Muted(indent), kit.Sp(fieldLabel(r.node.Field, cat), "")}
			op = kit.Muted("is any of")
			if r.node.Negated {
				op = kit.Sp("is none of", "warning")
			}
			vals = kit.Sp(kit.Trunc(strings.Join(names, ", "), 48), "accent")
		} else {
			label := "Match"
			if r.path == nil {
				label = "Where"
			}
			text = []ui.Span{kit.Muted(indent), kit.Sp(label, "strong")}
			op = kit.Sp(orAll(r.node.Match), "accent")
			vals = kit.Muted("of the following")
			if len(r.node.Children) == 0 {
				vals = kit.Muted("no conditions yet: press c")
			}
		}
		trs = append(trs, ui.TableRow{ID: fmt.Sprintf("r%d", i), Cells: map[string]ui.Cell{
			"node": ui.TextCell{Text: ui.Spans(text...)},
			"op":   ui.TextCell{Text: ui.Spans(op)},
			"vals": ui.TextCell{Text: ui.Spans(vals)},
		}})
	}
	out := []tern.Element{ui.Table{
		Common: ui.Common{Key: "adv", OnSelect: func(e *tern.Select) {
			var i int
			if _, err := fmt.Sscanf(e.Item, "r%d", &i); err == nil {
				a.cur = i
			}
			c.Redraw()
		}},
		Cols:       []ui.Column{{ID: "node", Head: ui.T("Field"), Priority: 9}, {ID: "op", Head: ui.T(""), Priority: 8}, {ID: "vals", Head: ui.T("Values"), Grow: 1, Priority: 7}},
		Rows:       trs,
		Selectable: true,
		Selected:   fmt.Sprintf("r%d", cur),
	}}
	if a.err != "" {
		out = append(out, ui.Text{Common: ui.Common{Key: "aerr"}, Spans: []ui.Span{kit.Sp(a.err, "warning")}})
	}
	out = append(out, ui.Text{Common: ui.Common{Key: "anote"}, Spans: []ui.Span{kit.Muted("Applies together with the simple filters (AND). One level of groups; at most 50 conditions.")}})
	return out
}
