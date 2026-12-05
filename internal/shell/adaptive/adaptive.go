// Package adaptive is the default shell: one app whose layout follows the pane's width. A ~430 px column
// beside the agent (Compact, <70 cols) is laid out like the web app on a phone: a header with the menu
// chip, the view's title and the pinned ticket as a pill, a segmented view switcher, a one-line legend.
// A medium window (~865 px) or a strip under the agent (Normal, 70-129 cols) gets the web's pill nav with
// icons and a pinned bar for the ticket; a laptop screen, a monitor or a window of its own (Wide, 130+
// cols) gets the mail shell's three panes. --mode forces one (compact, companion, management). Each mode
// keeps its own focus state and all share the run's views, so resizing the pane keeps the view, its
// selection and the pin where they were. Home leads navigation in every mode; the pinned ticket is
// always on screen.
package adaptive

import (
	"github.com/stencil-hq/tern-sdk/go/tern"

	"github.com/theblazehen/tern-multica/internal/app"
	"github.com/theblazehen/tern-multica/internal/shell/chrome"
	"github.com/theblazehen/tern-multica/internal/shell/mail"
)

func init() {
	app.RegisterShell("adaptive", func() app.Shell { return New() })
	app.RegisterStyle("50-shell-adaptive", stylesheet)
}

// stylesheet draws the companion chrome from the theme's tokens: the compact header (title in the web's
// title-sm, the ticket pill as a hairline chip), the segmented switcher, the nav pills, the pinned bar
// (the web's filter-bar well: muted fill, radius 8) and the menu sheet's marks.
const stylesheet = `
.sf-row[data-role='adaptive.head'] { min-height: 34px; }
.sf-text[data-role='adaptive.title'] { font: 600 15px/22px var(--sans); letter-spacing: -0.01em; }
.sf-row[data-role='adaptive.pill'] { height: 26px; padding: 0 9px 0 7px; border-radius: 13px; font-size: 12px; font-variant-numeric: tabular-nums;
  background: var(--mc-surface); box-shadow: inset 0 0 0 1px var(--mc-line), var(--mc-shadow); transition: background-color 150ms ease; }
.sf-row[data-role='adaptive.pill']:hover { background: var(--mc-hover); }
.sf-row[data-role='adaptive.pill'][data-mark='sel'] { background: var(--mc-sel); box-shadow: inset 0 0 0 1px var(--mc-line); }
.sf-row[data-role='adaptive.pill'][data-mark='cursor'] { box-shadow: inset 0 0 0 1px var(--mc-ring), 0 0 0 2px rgb(from var(--mc-ring) r g b / 25%); }
.sf-row[data-role='adaptive.switch'] { padding-bottom: 2px; }
.sf-nav[data-role='adaptive.nav'] > .sf-nav-bar { background: transparent; box-shadow: none; }
.sf-row[data-role='adaptive.navrow'] { min-height: 34px; }
.sf-row[data-role='adaptive.pinbar'] { min-height: 32px; padding: 0 10px; border-radius: 8px; background: rgb(from var(--mc-mutedbg) r g b / 55%); transition: background-color 150ms ease; }
.sf-row[data-role='adaptive.pinbar'].sf-act:hover { background: var(--mc-hover); }
.sf-row[data-role='adaptive.pinbar'][data-mark='sel'] { background: var(--mc-sel); }
.sf-row[data-role='adaptive.pinbar'][data-mark='cursor'] { box-shadow: inset 0 0 0 1px var(--mc-ring); }
.sf-row[data-role='adaptive.pinbar'] .sf-icon[data-role='adaptive.pinbar.icon'] { color: var(--mc-faint); }
.sf-list[data-role='adaptive.menu'] .sf.sf-item[data-mark='sel'] { background-color: var(--mc-sel); color: var(--mc-fg); }
.sf-list[data-role='adaptive.menu'] .sf.sf-item[data-mark='cursor'] { box-shadow: inset 0 0 0 1px var(--mc-ring); }
.sf-text[data-role='adaptive.keys'] { font-size: 11.5px; }
`

// Mode is the layout the shell renders.
type Mode int

const (
	ModeCompact Mode = iota // focus-style, a column beside the agent
	ModeNormal              // tabs + ticket strip, the companion window
	ModeWide                // the three-pane management layout (mail)
)

func (m Mode) String() string { return [...]string{"compact", "companion", "management"}[m] }

// ModeFor picks the mode for a pane of cols cells; forced ("compact", "companion", "management") wins,
// "auto" or "" follow the width at the app's density breakpoints.
func ModeFor(cols int, forced string) Mode {
	switch forced {
	case "compact":
		return ModeCompact
	case "companion", "normal":
		return ModeNormal
	case "management", "wide", "mail":
		return ModeWide
	}
	switch app.DensityFor(cols) {
	case app.Compact:
		return ModeCompact
	case app.Normal:
		return ModeNormal
	}
	return ModeWide
}

// renderer is one mode's layout; it gets the same calls as a shell.
type renderer interface {
	Render(c *app.Ctx, r *app.Registry, sz app.Size) tern.View
	Key(c *app.Ctx, r *app.Registry, k tern.Key) bool
}

type shell struct {
	modes  [3]renderer
	last   Mode // the mode drawn last: keys go to it
	booted bool
}

// New returns an adaptive shell. The companion modes share one Search / New issue state, so a sheet
// open in one survives a resize into the other.
func New() app.Shell {
	q := &chrome.Quick{}
	return &shell{modes: [3]renderer{&compact{quick: q}, &normal{quick: q}, mail.NewEmbedded()}, last: ModeNormal}
}

func (*shell) Name() string { return "adaptive" }

// Render implements app.Shell: boot once (This window when pinned, else Home), then draw the mode the
// width (or --mode) asks for.
func (s *shell) Render(c *app.Ctx, r *app.Registry, sz app.Size) tern.View {
	if !s.booted {
		s.booted = true
		mail.Boot(c, r)
	}
	s.last = ModeFor(sz.Cols, c.Opts.Mode)
	return s.modes[s.last].Render(c, r, sz)
}

// Key implements app.Shell: the mode on screen handles it.
func (s *shell) Key(c *app.Ctx, r *app.Registry, k tern.Key) bool {
	return s.modes[s.last].Key(c, r, k)
}
