package filter

import (
	"fmt"
	"strings"

	"github.com/stencil-hq/tern-sdk/go/tern"
	"github.com/stencil-hq/tern-sdk/go/tern/ui"

	"github.com/theblazehen/tern-multica/internal/app"
	"github.com/theblazehen/tern-multica/internal/domain"
	"github.com/theblazehen/tern-multica/internal/kit"
)

// The web's filter chip bar (filter-chips-bar.tsx:719-838): a muted rounded strip under the header
// with one raised chip per active dimension ([icon] Label [is not] [value glyphs] Value ×) and, at
// its end, Clear and the caller's extra buttons (Save view).

func init() { app.RegisterStyle("50-filter", chipsCSS) }

const chipsCSS = `
.sf-row[data-role='mc.chips'] { margin: 0; padding: 5px 6px; gap: 6px; border-radius: 8px; background: rgb(from var(--mc-mutedbg) r g b / 55%); }
.sf-row[data-role='mc.fchip'] { flex: none; max-width: 300px; min-height: 24px; height: 24px; padding: 0 3px 0 8px; gap: 6px; border-radius: 6px;
  background: var(--mc-surface); box-shadow: 0 0 0 1px var(--mc-line-soft), 0 1px 2px rgb(0 0 0 / 5%); transition: background-color 150ms ease; }
.sf-row[data-role='mc.fchip']:hover { background: var(--mc-hover); }
.sf-row[data-role='mc.fchip'] > .sf-icon { flex: none; width: 13px; height: 13px; color: var(--mc-muted); }
.sf-row[data-role='mc.fchip'] > .sf-icon .ico { width: 13px; height: 13px; }
.sf-text[data-role='mc.fchip.k'], .sf-text[data-role='mc.fchip.op'] { flex: none; font: 400 12px/16px var(--sans); color: var(--mc-muted); white-space: nowrap; }
.sf-text[data-role='mc.fchip.v'] { min-width: 0; font: 500 12px/16px var(--sans); color: var(--mc-fg); white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.sf-row[data-role='mc.fchip'] > .sf-button { flex: none; width: 18px; height: 18px; min-height: 18px; padding: 0; border-radius: 4px; color: var(--mc-muted); }
.sf-row[data-role='mc.fchip'] > .sf-button .ico { width: 12px; height: 12px; }
.sf-row[data-role='mc.chips'] > .sf-button { height: 24px; min-height: 24px; padding: 0 8px; font-size: 12px; }
.sf-col[data-role='mc.chips.gap'] { flex: 1 1 0; min-width: 8px; }
`

// dimIcon is a dimension's chip icon (the web uses lucide glyphs of the same meaning).
func dimIcon(dim string) ui.IconName {
	switch dim {
	case domain.DimStatus:
		return "list-checks"
	case domain.DimPriority:
		return "chart"
	case domain.DimAssignee, domain.DimCreator:
		return "user"
	case domain.DimRelation:
		return "users"
	case domain.DimProject, domain.DimProjectStatus:
		return "folder"
	case domain.DimLabel:
		return "tag"
	case domain.DimDueDate, DimDate:
		return "clock"
	case DimAgent:
		return "sparkle"
	case DimUnread:
		return "inbox"
	}
	return "hash"
}

// valueGlyphs are the leading glyphs of a chip's value (status and priority icons, at most three).
func valueGlyphs(dim string, vals []string, cat Catalog) []tern.Element {
	var out []tern.Element
	for i, v := range vals {
		if i == 3 {
			break
		}
		switch dim {
		case domain.DimStatus:
			out = append(out, kit.StatusIcon(StatusCategoryOf(cat.Q, v), ui.SizeXS))
		case domain.DimPriority:
			out = append(out, kit.PriorityIcon(domain.Priority(v), ui.SizeXS))
		}
	}
	return out
}

// ChipBarOpts tune ChipBar.
type ChipBarOpts struct {
	// OnOpen opens the filter panel on a dimension (a click on a chip); nil: chips are not clickable.
	OnOpen func(dim string)
	// OnChange runs after a chip's × or Clear edited the model (embedders reset paging there).
	OnChange func()
	// Lead are chips drawn before the filter chips (a project scope, for example); they count as
	// active, so the bar shows even without filters.
	Lead []tern.Element
	// End are buttons after Clear (Save view).
	End []tern.Element
	// NoClear hides the Clear button.
	NoClear bool
}

// Chip is one bar chip: [icon] label [is not] [glyphs] value [×]. onRemove nil: no ×.
func Chip(key string, icon ui.IconName, label string, negated bool, glyphs []tern.Element, value string, onOpen, onRemove func(*tern.Action)) tern.Element {
	kids := []tern.Element{ui.Icon{Common: ui.Common{Key: "i"}, Name: icon}}
	if label != "" {
		kids = append(kids, ui.Text{Common: ui.Common{Key: "k", Role: "mc.fchip.k"}, Text: label, Lines: 1})
	}
	if negated {
		kids = append(kids, ui.Text{Common: ui.Common{Key: "op", Role: "mc.fchip.op"}, Text: "is not", Lines: 1})
	}
	kids = append(kids, glyphs...)
	kids = append(kids, ui.Text{Common: ui.Common{Key: "v", Role: "mc.fchip.v", Title: value}, Text: value, Lines: 1, Truncate: ui.TruncateEnd})
	if onRemove != nil {
		kids = append(kids, ui.Button{Common: ui.Common{Key: "x", Title: "Remove " + strings.ToLower(label) + " filter", OnClick: onRemove}, Icon: "x", Variant: ui.ButtonQuiet, Size: ui.SizeXS})
	}
	return ui.Row{Common: ui.Common{Key: key, Role: "mc.fchip", OnClick: onOpen, Title: strings.TrimSpace(label + " " + map[bool]string{true: "is not", false: "is"}[negated] + " " + value)},
		Gap: ui.GapSM, Align: ui.AlignCenter, Children: kids}
}

// ChipBar is the active-filter bar, or nil when nothing is active and there are no Lead chips.
func ChipBar(c *app.Ctx, m *Model, o ChipBarOpts) tern.Element {
	cat := CatalogFrom(c.Store)
	dims := m.ActiveDims(Dims(cat.Props, false))
	adv := m.Query.AdvancedFilter != nil && len(m.Query.AdvancedFilter.Children) > 0
	if len(dims) == 0 && !adv && len(o.Lead) == 0 {
		return nil
	}
	changed := func() {
		if o.OnChange != nil {
			o.OnChange()
		}
		c.Redraw()
	}
	chips := append([]tern.Element{}, o.Lead...)
	for _, d := range dims {
		vals := m.Values(d.ID)
		names := make([]string, 0, len(vals))
		for _, v := range vals {
			names = append(names, ValueLabel(d.ID, v, cat))
		}
		value := strings.Join(names, ", ")
		if len(names) > 2 {
			value = fmt.Sprintf("%s, %s +%d", names[0], names[1], len(names)-2)
		}
		label := d.Label
		if d.Single {
			label = ""
		}
		var open func(*tern.Action)
		if o.OnOpen != nil {
			id := d.ID
			open = func(*tern.Action) { o.OnOpen(id); c.Redraw() }
		}
		id := d.ID
		remove := func(*tern.Action) {
			m.Set(id, nil)
			m.SetNegated(id, false)
			changed()
		}
		chips = append(chips, Chip("f:"+d.ID, dimIcon(d.ID), label, m.Negated(d.ID), valueGlyphs(d.ID, vals, cat), value, open, remove))
	}
	if adv {
		var open func(*tern.Action)
		if o.OnOpen != nil {
			open = func(*tern.Action) { o.OnOpen(""); c.Redraw() }
		}
		n := CountConditions(*m.Query.AdvancedFilter)
		chips = append(chips, Chip("f:adv", "funnel", "Advanced", false, nil, fmt.Sprintf("%d condition%s, match %s", n, map[bool]string{true: "", false: "s"}[n == 1], orAll(m.Query.AdvancedFilter.Match)),
			open, func(*tern.Action) { m.Query.AdvancedFilter = nil; changed() }))
	}
	chips = append(chips, ui.Col{Common: ui.Common{Key: "gap", Role: "mc.chips.gap", Grow: 1}})
	if (len(dims) > 0 || adv) && !o.NoClear {
		chips = append(chips, ui.Button{Common: ui.Common{Key: "clear", Title: "Clear every filter", OnClick: func(*tern.Action) { m.Clear(); changed() }},
			Text: "Clear", Variant: ui.ButtonQuiet, Size: ui.SizeSM, Keys: []string{"⇧F"}})
	}
	chips = append(chips, o.End...)
	return ui.Row{Common: ui.Common{Key: "filters", Role: kit.RoleChips}, Gap: ui.GapSM, Wrap: true, Align: ui.AlignCenter, Children: chips}
}
