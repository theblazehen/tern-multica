package autopilots

import (
	"fmt"
	"strings"
	"unicode"

	"github.com/stencil-hq/tern-sdk/go/tern"
	"github.com/stencil-hq/tern-sdk/go/tern/ui"

	"github.com/theblazehen/tern-multica/internal/app"
	"github.com/theblazehen/tern-multica/internal/domain"
	"github.com/theblazehen/tern-multica/internal/kit"
)

func (v *view) Key(c *app.Ctx, k tern.Key) bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	switch {
	case v.srch.Capturing():
		return v.srch.Key(c, k)
	case v.sheet != nil:
		return v.sheetKey(c, k)
	case v.conf != nil:
		return v.confirmKey(c, k)
	case v.fm != nil:
		switch v.fm.Key(k) {
		case formSubmit:
			v.fmSubmit(c)
		case formCancel:
			v.closeForm()
		}
		return true
	case v.pick.Open():
		switch v.pick.Key(k) {
		case kit.PickChosen:
			do, ids := v.pickDo, v.pick.Chosen()
			v.pick, v.pickDo = nil, nil
			if do != nil {
				do(c, ids)
			}
		case kit.PickCancelled:
			v.pick, v.pickDo = nil, nil
		}
		return true
	}
	if v.focus == onIssue && v.panel != nil {
		if v.panel.Capturing() || v.panel.Key(c, k) {
			return true
		}
		if k.Name == "escape" || k.Name == "h" || k.Name == "left" || k.Name == "backspace" {
			v.focus = onDetail
			return true
		}
		return false
	}

	all, st := c.Store.Autopilots()
	list := visible(all, v.scope, v.filt, v.by, v.desc)
	a := v.selected(c, list)
	name := keyName(k)

	// Keys that work on the list and the detail alike.
	switch name {
	case "/":
		v.srch.Open(c)
		return true
	case "n":
		v.openCreate(c)
		return true
	case "s":
		v.scope = scopes[(indexOf(scopes, v.scope)+1)%len(scopes)]
		return true
	case "f":
		v.openFilterDims(c, all)
		return true
	case "F":
		v.filt = filters{}
		return true
	case "o":
		v.openSort()
		return true
	}
	if !st.Loaded || a == nil {
		return false
	}
	switch name {
	case "e":
		v.toggleEnabled(c, a)
		return true
	case "r":
		v.askRun(c, a)
		return true
	case "E":
		v.openEdit(c, a)
		return true
	case "x":
		v.askDelete(c, a)
		return true
	case "t":
		v.openAddTrigger(c, a)
		return true
	}

	if v.focus == onList {
		switch name {
		case "j", "down":
			v.sel = list[kit.Move(idx(list, v.sel), len(list), 1)].ID
		case "k", "up":
			v.sel = list[kit.Move(idx(list, v.sel), len(list), -1)].ID
		case "g", "home":
			v.sel = list[0].ID
		case "G", "end":
			v.sel = list[len(list)-1].ID
		case "enter", "l", "right":
			v.focus, v.row = onDetail, ""
			if rows := v.detailRows(c, a.ID); len(rows) > 0 {
				v.row = rows[0]
			}
		default:
			return false
		}
		return true
	}

	// Detail focus.
	rows := v.detailRows(c, a.ID)
	cur := indexOf(rows, v.row)
	switch name {
	case "j", "down":
		if len(rows) > 0 {
			v.row = rows[kit.Move(max(cur, 0), len(rows), map[bool]int{true: 0, false: 1}[cur < 0])]
		}
	case "k", "up":
		if len(rows) > 0 {
			v.row = rows[kit.Move(max(cur, 0), len(rows), -1)]
		}
	case "g", "home":
		if len(rows) > 0 {
			v.row = rows[0]
		}
	case "G", "end":
		if len(rows) > 0 {
			v.row = rows[len(rows)-1]
		}
	case "escape", "h", "left", "backspace":
		v.focus = onList
	case "enter", "l", "right":
		v.activateRow(c, a.ID)
	case "d":
		if t := v.trigger(c, a.ID, strings.TrimPrefix(v.row, "t:")); t != nil && strings.HasPrefix(v.row, "t:") {
			v.askDeleteTrigger(c, a, t)
		}
	case "v":
		if strings.HasPrefix(v.row, "t:") {
			id := strings.TrimPrefix(v.row, "t:")
			v.reveal[id] = !v.reveal[id]
		}
	case "y":
		if t := v.trigger(c, a.ID, strings.TrimPrefix(v.row, "t:")); t != nil && t.Kind == "webhook" {
			v.sheet = &sheet{title: "Webhook URL", note: "Click Copy to put the URL on the clipboard. Anyone with it can start a run.", url: webhookURL(c, t)}
		}
	case "R":
		if t := v.trigger(c, a.ID, strings.TrimPrefix(v.row, "t:")); t != nil && t.Kind == "webhook" {
			v.askRotate(c, a, t)
		}
	default:
		return false
	}
	return true
}

// keyName is the key as typed for single printable characters ("G" for shift+g, "/" for slash), else
// its name ("enter", "down").
func keyName(k tern.Key) string {
	if r := []rune(k.Text); len(r) == 1 && !k.Ctrl && !k.Alt && !k.Meta && unicode.IsPrint(r[0]) && !unicode.IsSpace(r[0]) {
		return k.Text
	}
	return k.Name
}

func indexOf[T comparable](xs []T, x T) int {
	for i, y := range xs {
		if y == x {
			return i
		}
	}
	return -1
}

// activateRow is enter on the detail cursor: edit a trigger, open a run's issue, fold the skipped group.
func (v *view) activateRow(c *app.Ctx, apID string) {
	switch {
	case v.row == "skipped":
		v.skippedOpen = !v.skippedOpen
	case strings.HasPrefix(v.row, "t:"):
		v.editTrigger(c, apID, strings.TrimPrefix(v.row, "t:"))
	case strings.HasPrefix(v.row, "r:"):
		if ident := v.runIssue(c, apID); ident != "" && !v.openIssue(c, ident) {
			c.Navigate("list", ident)
		}
	}
}

func (v *view) Hints(c *app.Ctx) []app.Hint {
	v.mu.Lock()
	defer v.mu.Unlock()
	switch {
	case v.srch.Capturing():
		return v.srch.Hints(c)
	case v.sheet != nil:
		return []app.Hint{{Keys: "esc", What: "close"}}
	case v.conf != nil:
		return []app.Hint{{Keys: "enter", What: v.conf.ok}, {Keys: "esc", What: "cancel"}}
	case v.fm != nil:
		if v.fm.pick.Open() {
			return []app.Hint{{Keys: "↑↓", What: "choose"}, {Keys: "enter", What: "pick"}, {Keys: "esc", What: "back"}}
		}
		h := []app.Hint{{Keys: "tab", What: "next field"}, {Keys: "ctrl+s", What: v.fm.submit}, {Keys: "esc", What: "cancel"}}
		if f := v.fm.focused(); f != nil {
			switch f.kind {
			case fChoice:
				h = append([]app.Hint{{Keys: "enter", What: "choose"}}, h...)
			case fMulti:
				h = append([]app.Hint{{Keys: "shift+enter", What: "newline"}}, h...)
			}
		}
		return h
	case v.pick.Open():
		h := []app.Hint{{Keys: "↑↓", What: "move"}, {Keys: "enter", What: "pick"}, {Keys: "esc", What: "cancel"}}
		if v.pick.Multi {
			h = append([]app.Hint{{Keys: "space", What: "toggle"}}, h...)
		}
		return h
	case v.focus == onIssue && v.panel != nil:
		return append(v.panel.Hints(c), app.Hint{Keys: "esc", What: "back to autopilot"})
	case v.focus == onDetail:
		h := []app.Hint{{Keys: "j/k", What: "move"}}
		switch {
		case strings.HasPrefix(v.row, "t:"):
			h = append(h, app.Hint{Keys: "enter", What: "edit trigger"}, app.Hint{Keys: "d", What: "delete trigger"})
			if a := v.selectedLocked(c); a != nil {
				if t := v.trigger(c, a.ID, strings.TrimPrefix(v.row, "t:")); t != nil && t.Kind == "webhook" {
					h = append(h, app.Hint{Keys: "v", What: map[bool]string{true: "hide URL", false: "show URL"}[v.reveal[t.ID]]}, app.Hint{Keys: "y", What: "copy URL"}, app.Hint{Keys: "⇧R", What: "rotate"})
				}
			}
		case v.row == "skipped":
			h = append(h, app.Hint{Keys: "enter", What: "fold"})
		case strings.HasPrefix(v.row, "r:"):
			h = append(h, app.Hint{Keys: "enter", What: "open issue"})
		}
		return append(h, app.Hint{Keys: "r", What: "run now"}, app.Hint{Keys: "e", What: "pause/activate"}, app.Hint{Keys: "t", What: "add trigger"},
			app.Hint{Keys: "⇧E", What: "edit"}, app.Hint{Keys: "x", What: "delete"}, app.Hint{Keys: "esc", What: "back"})
	}
	return []app.Hint{{Keys: "j/k", What: "move"}, {Keys: "enter", What: "open"}, {Keys: "r", What: "run now"}, {Keys: "e", What: "pause/activate"},
		{Keys: "n", What: "new"}, {Keys: "s", What: "scope"}, {Keys: "f", What: "filter"}, {Keys: "o", What: "sort"}, {Keys: "/", What: "search"}}
}

func (v *view) selectedLocked(c *app.Ctx) *domain.Autopilot {
	all, _ := c.Store.Autopilots()
	return v.selected(c, visible(all, v.scope, v.filt, v.by, v.desc))
}

func (v *view) Overlay(c *app.Ctx, sz app.Size) tern.Element {
	v.mu.Lock()
	defer v.mu.Unlock()
	switch {
	case v.srch.Capturing():
		return v.srch.Overlay(c, sz)
	case v.sheet != nil:
		return v.sheetOverlay(c)
	case v.conf != nil:
		return v.confirmOverlay(c)
	case v.fm != nil:
		return v.fm.Overlay(sz.Rows, sz.Density == app.Compact, func() {
			v.mu.Lock()
			if v.fm != nil && v.fmSubmit != nil {
				v.fmSubmit(c)
			}
			v.mu.Unlock()
			c.Redraw()
		}, func() {
			v.mu.Lock()
			v.closeForm()
			v.mu.Unlock()
			c.Redraw()
		})
	case v.pick.Open():
		p := v.pick
		redraw := func() { c.Redraw() }
		if p.Multi {
			el := p.Overlay()
			if pk, ok := el.(ui.Picker); ok {
				pk.OnActivate = func(ev *tern.Activate) {
					v.mu.Lock()
					if p.Current[ev.Item] {
						delete(p.Current, ev.Item)
					} else {
						p.Current[ev.Item] = true
					}
					v.mu.Unlock()
					redraw()
				}
				pk.OnAction = map[string]func(*tern.Action){"close": func(*tern.Action) {
					// the backdrop applies the toggles, like enter does
					v.mu.Lock()
					do, ids := v.pickDo, p.Chosen()
					v.pick, v.pickDo = nil, nil
					if do != nil {
						do(c, ids)
					}
					v.mu.Unlock()
					redraw()
				}}
				return pk
			}
			return el
		}
		return pickOverlay(p, redraw, func(id string) {
			v.mu.Lock()
			do := v.pickDo
			v.pick, v.pickDo = nil, nil
			if do != nil {
				do(c, []string{id})
			}
			v.mu.Unlock()
		})
	case v.focus == onIssue && v.panel != nil:
		return v.panel.Overlay(c, sz)
	}
	return nil
}

// ---- list pickers: filters and sort ----

func (v *view) openFilterDims(c *app.Ctx, all []domain.Autopilot) {
	items := make([]kit.PickItem, len(dims))
	for i, d := range dims {
		detail := "any"
		if n := len(v.filt[d]); n > 0 {
			detail = fmt.Sprintf("%d selected", n)
		}
		items[i] = kit.PickItem{ID: d, Label: kit.Humanize(d), Detail: detail}
	}
	v.openPick(kit.OpenPick("Filter autopilots", "filters", items, false), func(c *app.Ctx, ids []string) {
		if len(ids) == 1 {
			v.openFilterValues(c, all, ids[0])
		}
	})
}

// openFilterValues offers the values present in the current scope, like the web's filter menu.
func (v *view) openFilterValues(c *app.Ctx, all []domain.Autopilot, dim string) {
	q := c.Store.QueryContext()
	seen := map[string]bool{}
	var items []kit.PickItem
	add := func(id, label string) {
		if id == "" || seen[id] {
			return
		}
		seen[id] = true
		items = append(items, kit.PickItem{ID: id, Label: label})
	}
	for i := range all {
		a := &all[i]
		if !inScope(a, v.scope) {
			continue
		}
		switch dim {
		case dimAssignee:
			add(actorKey(a.AssigneeType, a.AssigneeID), q.ActorName(a.AssigneeType, a.AssigneeID))
		case dimCreator:
			add(actorKey(a.CreatedByType, a.CreatedByID), q.ActorName(a.CreatedByType, a.CreatedByID))
		case dimMode:
			add(a.ExecutionMode, modeLabel(a.ExecutionMode))
		case dimTrigger:
			for _, k := range a.TriggerKinds {
				add(k, kindLabel(k))
			}
		}
	}
	var cur []string
	for id := range v.filt[dim] {
		cur = append(cur, id)
	}
	v.openPick(kit.OpenPick("Filter by "+strings.ToLower(kit.Humanize(dim)), "values", items, true, cur...), func(_ *app.Ctx, ids []string) {
		v.filt.set(dim, ids)
	})
}

func (v *view) openSort() {
	items := make([]kit.PickItem, len(sortFields))
	for i, s := range sortFields {
		d := map[bool]string{true: "newest first", false: "oldest first"}[s.defaultDesc()]
		if s == sortName {
			d = "A–Z"
		}
		if s == v.by {
			d = "current · pick again to reverse"
		}
		items[i] = kit.PickItem{ID: string(s), Label: s.label(), Detail: d}
	}
	v.openPick(kit.OpenPick("Sort autopilots", "fields", items, false, string(v.by)), func(_ *app.Ctx, ids []string) {
		if len(ids) != 1 {
			return
		}
		s := sortField(ids[0])
		if s == v.by {
			v.desc = !v.desc
		} else {
			v.by, v.desc = s, s.defaultDesc()
		}
	})
}

func (v *view) openPick(p *kit.Pick, do func(c *app.Ctx, ids []string)) {
	v.pick, v.pickDo = p, do
}
