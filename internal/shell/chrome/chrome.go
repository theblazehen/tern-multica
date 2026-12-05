// Package chrome is what the shells share to look like the Multica web app around the views: the app
// frame (the web's gray shell with a white page card), the page header every view's first kit.Head
// becomes, the quiet key-legend footer, the data-source line, the folder/nav icons and the global
// Search / New issue actions. Shells compose these; the theme (internal/theme) supplies the tokens.
package chrome

import (
	"strings"

	"github.com/stencil-hq/tern-sdk/go/tern"
	"github.com/stencil-hq/tern-sdk/go/tern/ui"

	"github.com/theblazehen/tern-multica/internal/app"
	"github.com/theblazehen/tern-multica/internal/kit"
)

func init() { app.RegisterStyle("50-shell-chrome", stylesheet) }

// Roles the stylesheet draws (data-role).
const (
	RoleFrame  = "shell.frame"   // ui.Split filling the main region: the web's gray app shell
	RolePanes  = "shell.panes"   // ui.Split inside a page card: no frame of its own, hairline handles
	RoleBody   = "shell.body"    // ui.Split that scrolls a view under the companion chrome: the page card
	RoleView   = "shell.view"    // the col around a view's nodes: its first kit.Head becomes the page header
	RolePane   = "shell.pane"    // a pane that can hold the keyboard
	RolePaneOn = "shell.pane.on" // the pane that holds it (a brand underline under its page header)
	RoleFoot   = "shell.foot"    // the key legend footer
	RoleSource = "shell.source"  // the data-source line
)

// stylesheet draws the frame, page card, page header and footer from the theme's --mc-* tokens.
// The page header: a view's first kit.Head spans its pane (negative margins cancel the split pane's
// 12 px side and 10 px top padding), 44 px tall with a hairline under it, like the web's 48 px header;
// it sticks to the top while the pane scrolls. Only inside split panes, whose padding is known.
const stylesheet = `
.sf-split[data-role='shell.frame'] > .sf-split-box { background: var(--mc-shell); border: 0; outline: 0; box-shadow: none; border-radius: 12px; }
.sf-split[data-role='shell.frame'] > .sf-split-box > .sf-split-pane > .sf-split-body { padding: 6px; }
.sf-split[data-role='shell.panes'] > .sf-split-box { background: transparent; border: 0; outline: 0; box-shadow: none; }
.sf-split[data-role='shell.panes'] > .sf-split-box > .sf-split-handle { background: var(--mc-line-soft); }
.sf-split[data-role='shell.body'] > .sf-split-box { background: var(--mc-surface); border: 0; outline: 0; border-radius: 12px; box-shadow: inset 0 0 0 1px var(--mc-line), var(--mc-shadow); }
.sf-split[data-role='shell.body'], .sf-split[data-role='shell.panes'] { isolation: isolate; }
/* Inside the page card the panes split fills the card exactly (its H fraction resolves against content
   there), and nothing in the frame may push the legend out (a clipped col would fade its last lines). */
.sf-col[data-role='mc.panel'] > .sf-split[data-role='shell.panes'] { flex-grow: 1 !important; flex-shrink: 1 !important; flex-basis: 0 !important; height: auto !important; min-height: 0 !important; }
.sf-row[data-role='shell.frame.cols'], .sf-col[data-role='mc.panel'] { min-height: 0 !important; }
.sf-col[data-role='shell.frame.col'] { -webkit-mask-image: none !important; mask-image: none !important; }

.sf-split-body > .sf-col[data-role='shell.view'] > .sf-row[data-role='mc.head'],
.sf-split-body > .sf-col[data-role^='shell.pane'] > .sf-col[data-role='shell.view'] > .sf-row[data-role='mc.head'] {
  position: sticky; top: -10px;
  min-height: 44px; margin: -10px -12px 0; padding: 0 12px;
  background: var(--mc-surface); border-bottom: 1px solid var(--mc-line-soft);
}
.sf-col[data-role='shell.pane.on'] > .sf-col[data-role='shell.view'] > .sf-row[data-role='mc.head'] {
  box-shadow: inset 0 -2px 0 rgb(from var(--mc-brand) r g b / 70%);
}

.sf-row[data-role='shell.foot'] { min-height: 26px; padding: 0 6px; }
.sf-row[data-role='shell.foot'] .sf-text[data-role='mc.legend'] { font-size: 11.5px; }
.sf-text[data-role='shell.where'] { font: 500 11.5px/16px var(--sans); color: var(--mc-fg); }
.sf-row[data-role='shell.source'] { gap: 6px; }
.sf-text[data-role='shell.source.mode'] { font-size: 11.5px; color: var(--mc-muted); }
`

// ViewCol wraps a view's nodes in their own keyed col (so their keys never collide with the shell's);
// the role turns its first kit.Head into the page header.
func ViewCol(c *app.Ctx, v app.View, sz app.Size) tern.Element {
	if v == nil {
		return ui.Col{Common: ui.Common{Key: "view-none", Role: RoleView}, Children: []tern.Element{
			kit.Empty("No view", "Nothing is registered to show here.")}}
	}
	return ui.Col{Common: ui.Common{Key: "view-" + v.ID(), Role: RoleView}, Gap: ui.GapMD, Children: v.Render(c, sz)}
}

// Footer is the quiet key legend bar: where the keys go (a short name, "" for none), the hints on at most
// lines lines, then end (data source, a "more keys" toggle).
func Footer(where string, h []app.Hint, lines int, end ...tern.Element) tern.Element {
	lg, _ := kit.Legend(h).(ui.Text)
	lg.Lines, lg.Truncate = lines, ui.TruncateEnd
	lg.Grow, lg.Basis = 1, ui.BasisFrac(0)
	kids := make([]tern.Element, 0, 2+len(end))
	if where != "" {
		kids = append(kids, ui.Text{Common: ui.Common{Key: "where", Role: "shell.where", Basis: ui.BasisContent,
			Title: "Where your keys go"}, Spans: []ui.Span{kit.Sp(where, "")}, Lines: 1})
	}
	kids = append(kids, lg)
	if len(end) > 0 {
		kids = append(kids, ui.Row{Common: ui.Common{Key: "end", Basis: ui.BasisContent}, Gap: ui.GapSM, Align: ui.AlignCenter, Children: end})
	}
	return ui.Row{Common: ui.Common{Key: "foot", Role: RoleFoot}, Gap: ui.GapMD, Align: ui.AlignCenter, Children: kids}
}

// ModeTone gives the freshness mode its meaning: live and connected is good news, reconnecting needs
// attention, polling and fixture replay are quiet facts.
func ModeTone(mode string) ui.Tone {
	switch {
	case mode == "realtime":
		return ui.ToneSuccess
	case strings.HasPrefix(mode, "realtime"):
		return ui.ToneWarning
	}
	return ui.ToneMuted
}

// ModeText is the freshness mode in a word or two: "Live", "Reconnecting", "Polling", "Fixture".
func ModeText(mode string) string {
	switch {
	case mode == "":
		return "Connecting"
	case mode == "realtime":
		return "Live"
	case strings.HasPrefix(mode, "realtime"):
		return "Reconnecting"
	}
	return kit.Humanize(mode)
}

// Source is the data-source line: a Demo badge when the fixture is authored demo data, then the
// freshness mode as a toned dot and a word (the realtime note as its tooltip). short drops the word.
func Source(c *app.Ctx, short bool) tern.Element {
	var kids []tern.Element
	if m, ok := c.Store.Fixture(); ok && m.Synthetic {
		text := "Demo data"
		if short {
			text = "Demo"
		}
		kids = append(kids, ui.Badge{Common: ui.Common{Key: "syn", Tone: ui.ToneWarning, Title: m.Banner}, Text: text})
	}
	mode, note := c.Store.Realtime()
	if _, ok := c.Store.Fixture(); ok && note == "" {
		note = "Recorded API responses, replayed"
	}
	spans := []ui.Span{kit.Sp("●", kit.ToneStyle(ModeTone(mode)))}
	if !short {
		spans = append(spans, kit.Sp(" "+ModeText(mode), ""))
	}
	kids = append(kids, ui.Text{Common: ui.Common{Key: "mode", Role: "shell.source.mode", Title: ModeText(mode) + ": " + note},
		Spans: spans, Lines: 1})
	return ui.Row{Common: ui.Common{Key: "source", Role: RoleSource, Basis: ui.BasisContent}, Align: ui.AlignCenter, Children: kids}
}

// SourceMini is the data source for a folded rail: a warning mark for a demo fixture and the mode's
// toned dot, the words in tooltips.
func SourceMini(c *app.Ctx) tern.Element {
	var kids []tern.Element
	if m, ok := c.Store.Fixture(); ok && m.Synthetic {
		kids = append(kids, ui.Icon{Common: ui.Common{Key: "syn", Tone: ui.ToneWarning, Title: m.Banner}, Name: "warn"})
	}
	mode, note := c.Store.Realtime()
	kids = append(kids, ui.Text{Common: ui.Common{Key: "mode", Role: "shell.source.mode", Title: ModeText(mode) + ": " + note},
		Spans: []ui.Span{kit.Sp("●", kit.ToneStyle(ModeTone(mode)))}, Lines: 1})
	return ui.Col{Common: ui.Common{Key: "source", Role: RoleSource}, Align: ui.AlignCenter, Children: kids}
}

// Icons are the web sidebar's icons for each view, in Tern's icon set.
var icons = map[string]ui.IconName{
	"home":       "home",
	"window":     "pin",
	"list":       "list",
	"mine":       "user",
	"board":      "kanban",
	"gantt":      "align-left",
	"frontier":   "compass",
	"projects":   "folder",
	"views":      "funnel",
	"pins":       "pin",
	"inbox":      "inbox",
	"chat":       "message",
	"autopilots": "bolt",
	"agents":     "cpu",
}

// Icon is a view's navigation icon ("box" for a view this list does not know).
func Icon(id string) ui.IconName {
	if s, ok := icons[id]; ok {
		return s
	}
	return "box"
}

// HomeID is the start page.
const HomeID = "home"

// HomeTrail remembers a hop from Home (a tile, a key, a click) to another view, so esc goes back to Home
// from there when the view has no use for esc: the start page's round trip. Moving on to a third view
// forgets it. Track is called once per frame with the active view.
type HomeTrail struct{ last, to string }

// Track records the active view of this frame.
func (h *HomeTrail) Track(active string) {
	switch {
	case active == HomeID:
		h.to = ""
	case h.last == HomeID:
		h.to = active
	case active != h.to:
		h.to = ""
	}
	h.last = active
}

// Back reports whether esc on the active view returns to Home.
func (h *HomeTrail) Back(active string) bool { return h.to != "" && h.to == active }

// BackHint is the legend entry for Back.
var BackHint = app.Hint{Keys: "esc", What: "back to Home"}

// WithBack adds BackHint to a legend when esc returns to Home and the view's own legend does not use esc.
func WithBack(h []app.Hint, back bool) []app.Hint {
	if !back {
		return h
	}
	for _, x := range h {
		if x.Keys == "esc" {
			return h
		}
	}
	return append(h, BackHint)
}
