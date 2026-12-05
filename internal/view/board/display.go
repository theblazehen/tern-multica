package board

import (
	"slices"
	"strings"

	"github.com/stencil-hq/tern-sdk/go/tern"

	"github.com/theblazehen/tern-multica/internal/app"
	"github.com/theblazehen/tern-multica/internal/domain"
	"github.com/theblazehen/tern-multica/internal/kit"
)

// Sort fields the board offers (view-store.ts SortField); "position" is the web's "Manual".
var sortFields = []struct{ Key, Label string }{
	{"position", "Manual"}, {"updated_at", "Updated"}, {"created_at", "Created"}, {"priority", "Priority"},
	{"start_date", "Start date"}, {"due_date", "Due date"}, {"title", "Title"}, {"status", "Status"},
}

func (v *View) groupLabel(c *app.Ctx) string {
	if id, ok := strings.CutPrefix(v.grouping, "property:"); ok {
		if p := c.Store.QueryContext().Properties[id]; p != nil {
			return p.Name
		}
		return "property"
	}
	return kit.Humanize(v.grouping)
}

func (v *View) sortLabel() string {
	if v.sortBy == "position" {
		return "manual order"
	}
	for _, f := range sortFields {
		if f.Key == v.sortBy {
			arrow := " ↑"
			if v.sortDir == "desc" {
				arrow = " ↓"
			}
			return f.Label + arrow
		}
	}
	return v.sortBy
}

func onOff(b bool, on, off string) string {
	if b {
		return on
	}
	return off
}

// openDisplay is the board's Display menu: grouping, ordering, sub-issues, swimlanes, card properties and
// hidden columns (the web's display popover). Toggles apply and reopen the menu at the same row.
func (v *View) openDisplay(c *app.Ctx) {
	v.openDisplayAt(c, 0)
}

func (v *View) openDisplayAt(c *app.Ctx, cursor int) {
	items := []kit.PickItem{
		{ID: "group", Label: "Group by", Detail: v.groupLabel(c)},
		{ID: "sort", Label: "Order by", Detail: v.sortLabel()},
		{ID: "sub", Label: "Show sub-issues", Detail: onOff(v.showSub, "on", "off")},
		{ID: "swim", Label: "Swimlanes", Detail: swimLabel(v.swim)},
		{ID: "tint", Label: "Column color", Detail: onOff(v.tint, "status tint", "neutral")},
	}
	for _, p := range cardProps {
		items = append(items, kit.PickItem{ID: "card:" + p.Key, Label: "Card: " + p.Label, Detail: onOff(v.props[p.Key], "shown", "hidden")})
	}
	props, _ := c.Store.Properties()
	for _, p := range props {
		if p.Archived {
			continue
		}
		items = append(items, kit.PickItem{ID: "cprop:" + p.ID, Label: "Card: " + p.Name, Detail: onOff(slices.Contains(v.propIDs, p.ID), "shown", "hidden")})
	}
	if v.grouping == "status" {
		q := c.Store.QueryContext()
		for _, k := range q.StatusOrder() {
			hidden := slices.Contains(v.hidden, k)
			items = append(items, kit.PickItem{ID: "col:" + k, Label: "Column: " + q.StatusName(k), Detail: onOff(hidden, "collapsed", "shown"),
				Tone: colTone(Column{Status: k, Cat: q.Category(&domain.Issue{Status: k})})})
		}
	}
	v.pick = kit.OpenPick("Display", "option", items, false)
	v.pick.Cursor = cursor
	v.pickK = "display"
}

func (v *View) pickKey(c *app.Ctx, k tern.Key) {
	if v.pick.Key(k) != kit.PickChosen {
		return
	}
	ch := v.pick.Chosen()
	if len(ch) == 0 {
		return
	}
	id, cursor := ch[0], v.pick.Cursor
	switch v.pickK {
	case "group":
		v.grouping = id
		if v.grouping != "status" && v.sortBy == "position" {
			v.sortBy, v.sortDir = "updated_at", "desc" // manual order exists only for status columns
		}
		v.colOff, v.cur = 0, Cursor{}
		v.openDisplayAt(c, 0)
		return
	case "sort":
		f, dir, _ := strings.Cut(id, ":")
		v.sortBy, v.sortDir = f, dir
		v.openDisplayAt(c, 1)
		return
	}
	switch {
	case id == "group":
		items := []kit.PickItem{{ID: "status", Label: "Status"}, {ID: "assignee", Label: "Assignee"}, {ID: "project", Label: "Project"}}
		props, _ := c.Store.Properties()
		for _, p := range props {
			if !p.Archived && (p.Type == domain.PropSelect || p.Type == domain.PropCheckbox) {
				items = append(items, kit.PickItem{ID: "property:" + p.ID, Label: p.Name, Detail: "property"})
			}
		}
		v.pick = kit.OpenPick("Group by", "grouping", items, false, v.grouping)
		v.pickK = "group"
	case id == "sort":
		var items []kit.PickItem
		for _, f := range sortFields {
			if f.Key == "position" {
				if v.grouping == "status" {
					items = append(items, kit.PickItem{ID: "position:asc", Label: "Manual", Detail: "drag order; enables reordering"})
				}
				continue
			}
			items = append(items, kit.PickItem{ID: f.Key + ":desc", Label: f.Label + " ↓"}, kit.PickItem{ID: f.Key + ":asc", Label: f.Label + " ↑"})
		}
		v.pick = kit.OpenPick("Order by", "order", items, false, v.sortBy+":"+v.sortDir)
		v.pickK = "sort"
	case id == "sub":
		v.showSub = !v.showSub
		v.openDisplayAt(c, cursor)
	case id == "swim":
		v.swim = nextSwim(v.swim)
		v.openDisplayAt(c, cursor)
	case id == "tint":
		v.tint = !v.tint
		v.openDisplayAt(c, cursor)
	case strings.HasPrefix(id, "card:"):
		key := strings.TrimPrefix(id, "card:")
		v.props[key] = !v.props[key]
		v.openDisplayAt(c, cursor)
	case strings.HasPrefix(id, "cprop:"):
		pid := strings.TrimPrefix(id, "cprop:")
		if i := slices.Index(v.propIDs, pid); i >= 0 {
			v.propIDs = slices.Delete(v.propIDs, i, i+1)
		} else {
			v.propIDs = append(v.propIDs, pid)
		}
		v.openDisplayAt(c, cursor)
	case strings.HasPrefix(id, "col:"):
		v.toggleHidden(strings.TrimPrefix(id, "col:"))
		v.openDisplayAt(c, cursor)
	}
}
