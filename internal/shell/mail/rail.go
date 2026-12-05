package mail

import (
	"fmt"
	"strings"

	"github.com/stencil-hq/tern-sdk/go/tern"
	"github.com/stencil-hq/tern-sdk/go/tern/ui"

	"github.com/theblazehen/tern-multica/internal/app"
	"github.com/theblazehen/tern-multica/internal/kit"
	"github.com/theblazehen/tern-multica/internal/shell/chrome"
)

// stylesheet draws the folder rail like the web sidebar (panel-nav.tsx:229-385): it sits on the gray
// frame, section labels in caption medium muted, 30 px rows with a 16 px muted icon, hover a faint fill,
// the active folder the sidebar-accent pill with foreground text (no accent bar), counts faint. The
// pinned ticket is a two-line item like the web's pinned rows. With the keys in the rail, the active
// folder also wears a 1 px ring.
const stylesheet = `
.sf-col[data-role^='mail.rail'] { --rail-hover: rgb(from var(--mc-fg) r g b / 4.5%); --rail-sel: light-dark(#e7e7ea, #232327); }
[data-role='mail.whead'] { min-height: 34px; padding: 0 0 0 6px; }
.sf-text[data-role='mail.wname'] { font: 600 14px/20px var(--sans); letter-spacing: -0.006em; }
[data-role='mail.acts'] { padding: 2px 0 4px; }
.sf-text[data-role='mail.section'] { font: 500 12px/16px var(--sans); color: var(--mc-muted); padding: 12px 10px 3px; }
.sf-text[data-role='mail.section.tight'] { font: 500 12px/16px var(--sans); color: var(--mc-muted); padding: 5px 10px 0; }
.sf-list[data-role='mail.folders.tight'] .sf.sf-item { min-height: 26px; height: 26px; padding-top: 0; padding-bottom: 0; }
.sf-col[data-role='mail.card.tight'] { padding: 4px 10px 5px; border-radius: 8px; transition: background-color 150ms ease; }
.sf-col[data-role='mail.card.tight']:hover { background: var(--rail-hover); }
.sf-col[data-role='mail.card.tight'][data-mark='sel'] { background: var(--rail-sel); }
.sf-col[data-role^='mail.rail'] .sf-list .sf.sf-item { color: var(--mc-fg2); }
.sf-col[data-role^='mail.rail'] .sf-list .sf.sf-item:hover { background-color: var(--rail-hover); }
.sf-col[data-role^='mail.rail'] .sf-list .sf.sf-item[data-mark='sel'] { background-color: var(--rail-sel); color: var(--mc-fg); }
.sf-col[data-role^='mail.rail'] .sf-list .sf.sf-item[data-mark='sel'] .sf-item-ic { color: var(--mc-fg); }
.sf-col[data-role='mail.rail.on'] .sf-list .sf.sf-item[data-mark='sel'] { box-shadow: inset 0 0 0 1px var(--mc-ring); }
.sf-col[data-role='mail.card'] { padding: 6px 10px 7px; border-radius: 8px; transition: background-color 150ms ease; }
.sf-col[data-role='mail.card']:hover { background: var(--rail-hover); }
.sf-col[data-role='mail.card'][data-mark='sel'] { background: var(--rail-sel); }
.sf-text[data-role='mail.card.title'] { font-weight: 500; color: var(--mc-fg); }
.sf-text[data-role='mail.card.meta'] { padding-left: 22px; font-size: 12px; line-height: 16px; color: var(--mc-muted); font-variant-numeric: tabular-nums; }
.sf-col[data-role='mail.card.icons'] { align-items: center; padding: 6px 0; border-radius: 8px; }
.sf-col[data-role='mail.card.icons']:hover { background: var(--rail-hover); }
.sf-col[data-role='mail.card.icons'][data-mark='sel'] { background: var(--rail-sel); }
.sf-text[data-role='mail.card.ident'] { font-size: 10.5px; line-height: 14px; color: var(--mc-muted); }
[data-role='mail.foot'] { min-height: 30px; padding: 2px 4px 0 8px; border-top: 1px solid var(--mc-line-soft); }
.sf-row[data-role='mail.crumb'] { color: var(--mc-muted); max-width: 40%; }
.sf-row[data-role='mail.crumb'].sf-act:hover { color: var(--mc-fg); }
.sf-row[data-role='mail.crumb'] .sf-icon { color: var(--mc-faint); }
.sf-text[data-role='mail.crumb.sep'] { color: var(--mc-faint); padding: 0 2px; }
`

// rail is the folder pane: workspace head with the fold toggle, Search and New issue, this window's pinned
// ticket, the grouped folders (they scroll), and the data source at the foot. dens compresses it for a
// short pane; folded > 0 draws the "Saved views ›" row under Views (the saved views it folds or unfolds).
func (s *Shell) rail(c *app.Ctx, r *app.Registry, g geo, fs []folder, active string, p chrome.Pin, cardOn, ld bool, dens railDensity, folded int) tern.Element {
	m := g.Rail
	icons := m == railIcons
	tight := dens != railRoomy
	toggle := ui.Button{Common: ui.Common{Key: "fold", Title: "Fold the folders to icons (ctrl+b)", Aria: "Fold the folders",
		OnClick: func(*tern.Action) { s.fold = s.fold.toggle(s.cols); c.Redraw() }}, Icon: "sidebar", Variant: ui.ButtonQuiet, Size: ui.SizeSM}
	if icons {
		toggle.Title, toggle.Aria = "Unfold the folders (ctrl+b)", "Unfold the folders"
	}
	focusRail := func(*tern.Action) { s.focus = paneFolders; c.Redraw() }

	var top []tern.Element
	if icons {
		top = append(top, ui.Col{Common: ui.Common{Key: "whead", Role: "mail.whead"}, Align: ui.AlignCenter, Children: []tern.Element{toggle}})
		top = append(top, ui.Col{Common: ui.Common{Key: "acts", Role: "mail.acts"}, Align: ui.AlignCenter, Gap: ui.GapXS, Children: s.quick.Buttons(c, false)})
	} else {
		name := "Workspace"
		if ws, st := c.Store.Workspace(); st.Loaded && ws.Name != "" {
			name = ws.Name
		}
		top = append(top, ui.Row{Common: ui.Common{Key: "whead", Role: "mail.whead"}, Gap: ui.GapSM, Align: ui.AlignCenter, Children: []tern.Element{
			ui.Avatar{Common: ui.Common{Key: "av"}, Variant: ui.AvatarSquare, Text: kit.Initials(name), Size: ui.SizeSM},
			ui.Text{Common: ui.Common{Key: "t", Role: "mail.wname", Grow: 1, Basis: ui.BasisFrac(0), OnClick: focusRail, Title: name + ": folders (tab moves the keys here)"},
				Spans: []ui.Span{kit.Sp(name, "")}, Lines: 1, Truncate: ui.TruncateEnd},
			toggle}})
		top = append(top, ui.Row{Common: ui.Common{Key: "acts", Role: "mail.acts"}, Gap: ui.GapXS, Align: ui.AlignCenter, Children: s.quick.Buttons(c, m == railFull)})
	}

	var kids []tern.Element
	if !icons {
		kids = append(kids, section("tw", "This window", tight))
	}
	kids = append(kids, ticketCard(c, p, m, tight, cardOn, func() { s.cardClick(c, r, ld) }))

	digits := map[string]string{}
	for i, f := range topLevel(fs) {
		digits[f.ID] = digitFor(i)
	}
	var order []string
	byGroup := map[string][]folder{}
	for _, f := range fs {
		if _, ok := byGroup[f.Group]; !ok {
			order = append(order, f.Group)
		}
		byGroup[f.Group] = append(byGroup[f.Group], f)
	}
	for gi, gname := range order {
		gk := fmt.Sprintf("g%d", gi)
		items := make([]tern.Element, 0, len(byGroup[gname]))
		for _, f := range byGroup[gname] {
			if f.Sub && icons {
				continue
			}
			items = append(items, s.item(c, r, f, m, f.ID == active, digits[f.ID]))
			if f.ID == "views" && folded > 0 && !icons {
				items = append(items, s.foldRow(c, folded))
			}
		}
		if len(items) == 0 {
			continue
		}
		switch {
		case icons:
			kids = append(kids, ui.Rule{Common: ui.Common{Key: gk + "r"}})
		case gname != "":
			kids = append(kids, section(gk+"h", gname, tight))
		default:
			kids = append(kids, ui.Spacer{Common: ui.Common{Key: gk + "s"}})
		}
		role := "mail.folders"
		if tight {
			role += ".tight"
		}
		kids = append(kids, ui.List{CommonWithoutMax: ui.CommonWithoutMax{Key: gk, Role: role}, Children: items})
	}

	foot := []tern.Element{chrome.Source(c, m != railFull)}
	if icons {
		foot = []tern.Element{chrome.SourceMini(c)}
	}
	if c.Opts.Debug && !icons { // the measured geometry in place of the source (the rail is too narrow for both)
		foot = []tern.Element{ui.Text{Common: ui.Common{Key: "dbg"}, Spans: []ui.Span{kit.Muted(fmt.Sprintf("%dc %dr %.0fpx %v %d", s.cols, s.rows, s.pxh, m, g.RailCells))}, Lines: 1}}
	}
	var footRow tern.Element = ui.Row{Common: ui.Common{Key: "foot", Role: "mail.foot"}, Gap: ui.GapSM, Align: ui.AlignCenter, Children: foot}
	if icons {
		footRow = ui.Col{Common: ui.Common{Key: "foot", Role: "mail.foot"}, Align: ui.AlignCenter, Children: foot}
	}

	role := "mail.rail"
	if s.focus == paneFolders {
		role = "mail.rail.on"
	}
	w := ui.Ch(float64(g.RailCells))
	col := append(top,
		ui.Scroll{Common: ui.Common{Key: "nav", Grow: 1, Basis: ui.BasisFrac(0), Min: &ui.Bounds{H: ui.Lines(0)}},
			Children: []tern.Element{ui.Col{Common: ui.Common{Key: "in", Shrink: new(0.0)}, Gap: ui.GapXS, Children: kids}}},
		footRow)
	return ui.Col{Common: ui.Common{Key: "rail", Role: role, Shrink: new(0.0), Min: &ui.Bounds{W: w, H: ui.Lines(0)}, Max: &ui.Bounds{W: w}},
		Gap: ui.GapXS, Children: col}
}

func section(key, label string, tight bool) tern.Element {
	role := "mail.section"
	if tight {
		role += ".tight"
	}
	return ui.Text{Common: ui.Common{Key: key, Role: role}, Spans: []ui.Span{kit.Sp(label, "")}, Lines: 1, Truncate: ui.TruncateEnd}
}

// foldRow is the short pane's stand-in for the saved views under Views: "Saved views" with their count
// and a chevron; a click unfolds or folds them (the Views directory lists them all either way).
func (s *Shell) foldRow(c *app.Ctx, n int) tern.Element {
	chev, tip := "›", fmt.Sprintf("%d saved views: show them here (all are in Views)", n)
	if s.savedOpen {
		chev, tip = "⌄", "Fold the saved views (all are in Views)"
	}
	return ui.Item{Common: ui.Common{Key: "f-saved-fold", Role: "mail.folder.savedfold", Title: tip,
		OnClick: func(*tern.Action) { s.savedOpen = !s.savedOpen; c.Redraw() }},
		Label: ui.Spans(kit.Sp("\u2003Saved views", "")), Value: ui.Spans(kit.Sp(fmt.Sprintf("%d %s", n, chev), ""))}
}

// item is one folder: icon, label, count (faint; unread counts in brand), jump keycap while the rail has
// the keys (full rail).
func (s *Shell) item(c *app.Ctx, r *app.Registry, f folder, m railMode, on bool, digit string) tern.Element {
	badge := ""
	if v, ok := r.Get(f.View); ok && !f.Sub && f.View == f.ID {
		badge = v.Badge(c)
	}
	tip := f.Label
	if digit != "" {
		tip += " (" + digit + " with the folders focused)"
	}
	it := ui.Item{Common: ui.Common{Key: "f-" + f.ID, Role: "mail.folder." + f.ID, Title: tip,
		OnClick: func(*tern.Action) { s.open(c, r, f); s.focus = paneMiddle; c.Redraw() }},
		Icon: ui.IconName(f.Icon)}
	if on {
		it.Mark = kit.MarkSel
	}
	if f.Sub { // a saved view under Views: indented, no icon (the web's "All views" sub-rows)
		it.Icon = ""
		it.Label = ui.Spans(kit.Sp("\u2003"+f.Label, ""))
	} else if m != railIcons {
		it.Label = ui.Spans(kit.Sp(f.Label, ""))
	}
	if m == railFull && digit != "" && s.focus == paneFolders {
		it.Hint = []string{digit}
	}
	switch {
	case m == railIcons && badgeStyle(f.ID) != "accent": // folded: only news (unread counts)
		badge = ""
	case m != railFull:
		badge = compactBadge(badge)
	}
	if badge != "" {
		it.Value = ui.Spans(kit.Sp(badge, badgeStyle(f.ID)))
	}
	return it
}

// ticketCard is this window's pinned ticket at the top of the folders, drawn like the web sidebar's
// pinned rows: the status glyph and the title, then the identifier, status and time in status (with the
// agent at work). A click shows it in the reading pane (or opens This window when the middle view has no
// reading pane); it wears the selected fill while it is on show.
func ticketCard(c *app.Ctx, p chrome.Pin, m railMode, tight, on bool, open func()) tern.Element {
	if m == railIcons {
		return iconCard(c, p, on, open)
	}
	text := func(key, role string, lines int, spans ...ui.Span) ui.Text {
		return ui.Text{Common: ui.Common{Key: key, Role: role, Grow: 1, Basis: ui.BasisFrac(0)}, Spans: spans, Lines: lines, Truncate: ui.TruncateEnd}
	}
	lead := func(kids ...tern.Element) tern.Element {
		return ui.Row{Common: ui.Common{Key: "l1"}, Gap: ui.GapSM, Align: ui.AlignStart, Children: append([]tern.Element{p.Glyph(c, ui.SizeSM)}, kids...)}
	}
	var kids []tern.Element
	tip := "This window"
	switch {
	case !p.Pinned:
		kids = []tern.Element{lead(text("t", "mail.card.title", 1, kit.Muted("Nothing pinned"))),
			text("m", "mail.card.meta", 2, kit.Sp("Open This window to pin a ticket", ""))}
		tip += ": nothing pinned (click to open This window)"
	case p.Err != nil:
		kids = []tern.Element{lead(text("t", "mail.card.title", 1, kit.Sp(p.Ident, ""))),
			text("m", "mail.card.meta", 2, kit.Sp("Couldn’t load: "+kit.Explain(p.Err).Title, "error"))}
	case !p.Ready():
		kids = []tern.Element{lead(text("t", "mail.card.title", 1, kit.Sp(p.Ident, ""))), text("m", "mail.card.meta", 1, kit.Sp("Loading…", ""))}
	default:
		lines := 2
		if m == railSlim || tight {
			lines = 1
		}
		// The agent dot leads the meta line: the line truncates at its end in a narrow rail.
		var meta []ui.Span
		if p.Running {
			meta = append(meta, kit.Sp("● ", "accent"))
		}
		meta = append(meta, kit.Sp(p.Ident+" · "+p.Status+" · "+p.Since, ""))
		tt := text("t", "mail.card.title", lines, kit.Sp(p.Title, ""))
		tt.Wrap = ui.WrapWord
		kids = []tern.Element{lead(tt), text("m", "mail.card.meta", 1, meta...)}
		tip += ": " + p.Ident + " " + p.Title + " · " + p.SinceTip
		if p.Running {
			tip += " · an agent is working on it"
		}
	}
	common := ui.Common{Key: "card", Role: "mail.card", Title: tip, OnClick: func(*tern.Action) { open() }}
	if tight {
		common.Role = "mail.card.tight"
	}
	if on {
		common.Mark = kit.MarkSel
	}
	return ui.Col{Common: common, Gap: ui.GapXS, Children: kids}
}

// iconCard is the folded rail's ticket: the status glyph over the identifier.
func iconCard(c *app.Ctx, p chrome.Pin, on bool, open func()) tern.Element {
	tip := "This window: nothing pinned"
	ident := "none"
	switch {
	case p.Ready():
		tip = "This window: " + p.Ident + " · " + p.Status + " for " + p.Since + " · " + p.Title
		ident = p.Ident
	case p.Pinned:
		tip, ident = "This window: "+p.Ident, p.Ident
	}
	common := ui.Common{Key: "card", Role: "mail.card.icons", Title: tip, OnClick: func(*tern.Action) { open() }}
	if on {
		common.Mark = kit.MarkSel
	}
	return ui.Col{Common: common, Gap: ui.GapXS, Children: []tern.Element{
		p.Glyph(c, ui.SizeMD),
		ui.Text{Common: ui.Common{Key: "id", Role: "mail.card.ident"}, Spans: []ui.Span{kit.Sp(ident, "")}, Lines: 1},
	}}
}

// badgeStyle: unread counts (inbox, chat) are news, so brand; other counts are faint.
func badgeStyle(id string) string {
	if id == "inbox" || id == "chat" {
		return "accent"
	}
	return ""
}

// compactBadge shortens a badge to what a slim rail has room for: a number, else a dot.
func compactBadge(b string) string {
	if b == "" {
		return ""
	}
	f := strings.Fields(b)[0]
	if len(f) <= 3 && strings.Trim(f, "0123456789") == "" {
		return f
	}
	return "•"
}
