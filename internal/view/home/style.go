package home

import "github.com/theblazehen/tern-multica/internal/app"

func init() { app.RegisterStyle("50-home", homeCSS) }

// Roles (data-role) of Home besides the per-tile ones (home.tile.<id>, home.open.<id>, home.row.<id>,
// home.more.<id>, home.stat.<key>), which the tests and shot scripts address.
const (
	roleTileTitle = "mc.home.title" // a tile's title in its head
	roleGo        = "mc.home.go"    // the head's "View ›" affordance
	roleTileBody  = "mc.home.body"  // a tile's free body (the pinned ticket's summary, loading)
	roleNote      = "mc.home.note"  // a tile's designed empty / error state
	roleStatLabel = "mc.home.stat.label"
	roleStatNum   = "mc.home.stat.num"
)

// homeCSS draws Home as a dashboard of the web's cards: radius-12 surface cards with a hairline and the
// soft shadow; a head row that opens the tile's view (hover fills it and lights the "View ›" chevron);
// the focused tile ringed; the pinned ticket's tile lifted with a faint brand wash; number tiles in the
// stats strip; designed empty states with the icon in a soft circle.
const homeCSS = `
.sf-col[data-role^='home.tile.'] { padding: 4px 6px 8px; border-radius: 12px; background: var(--mc-surface); box-shadow: inset 0 0 0 1px var(--mc-line), var(--mc-shadow); transition: box-shadow 150ms ease; min-width: 0; }
.sf-col[data-role^='home.tile.'][data-mark='sel'] { box-shadow: inset 0 0 0 1px var(--mc-ring), 0 0 0 3px rgb(from var(--mc-ring) r g b / 16%), var(--mc-shadow); }
.sf-col[data-role='home.tile.window'] { padding: 6px 8px 10px; background: linear-gradient(180deg, rgb(from var(--mc-brand) r g b / 5%), transparent 70%), var(--mc-surface); }
.sf-col[data-role='home.tile.window'] > .sf-row[data-role='home.open.window'] > .sf-icon { color: var(--mc-brand); }

.sf-row[data-role^='home.open.'] { min-height: 36px; padding: 0 8px; gap: 8px; margin-bottom: 2px; border-radius: 8px; transition: background-color 150ms ease; }
.sf-row[data-role^='home.open.']:hover { background: var(--mc-hover); }
.sf-row[data-role^='home.open.'] > .sf-icon { flex: none; width: 15px; height: 15px; color: var(--mc-muted); }
.sf-row[data-role^='home.open.'] > .sf-icon .ico { width: 15px; height: 15px; }
.sf-text[data-role='mc.home.title'] { flex: none; font: 600 13.5px/20px var(--sans); color: var(--mc-fg); letter-spacing: -0.005em; }
.sf-text[data-role='mc.home.go'] { flex: none; font: 500 12px/16px var(--sans); color: var(--mc-faint); transition: color 150ms ease; }
.sf-row[data-role^='home.open.'] > .sf-icon[data-role='mc.home.go'] { width: 13px; height: 13px; color: var(--mc-faint); margin-left: -4px; }
.sf-row[data-role^='home.open.'] > .sf-icon[data-role='mc.home.go'] .ico { width: 13px; height: 13px; }
.sf-row[data-role^='home.open.']:hover > [data-role='mc.home.go'] { color: var(--mc-fg); }

.sf-col[data-role^='home.row.'] { min-width: 0; }
.sf-col[data-role^='home.row.'] > .sf-row[data-role='mc.row'] { padding: 0 8px; }
.sf-col[data-role^='home.row.'] .sf-row[data-role='mc.row'] > .sf-icon { flex: none; width: 14px; height: 14px; color: var(--mc-muted); }
.sf-col[data-role^='home.row.'] .sf-row[data-role='mc.row'] > .sf-icon .ico { width: 14px; height: 14px; }
.sf-text[data-role^='home.more.'] { padding: 6px 8px 0; font: 500 12px/16px var(--sans); color: var(--mc-muted); }
.sf-text[data-role^='home.more.']:hover { color: var(--mc-fg); }
.sf-text[data-role='home.window.line'] { padding: 2px 8px 0; }
.sf-col[data-role='mc.home.body'] { padding: 2px 8px 0; }

.mc-unread { display: inline-block; flex: none; width: 6px; height: 6px; border-radius: 50%; background: var(--mc-brand); }
/* the window view's ticket card is the tile's content here: no second frame inside the tile */
.sf-col[data-role='mc.home.body'] > .sf-col[data-role='mc.win.card'] { padding: 0; border-radius: 0; background: transparent; box-shadow: none; }
.mc-home-dot { display: inline-block; flex: none; width: 8px; height: 8px; margin: 0 3px; border-radius: 50%; background: var(--tc, var(--mc-faint)); }
.mc-home-dot[data-tone='muted'] { background: var(--mc-faint); opacity: 0.55; }
.mc-home-bar { --p: 0%; display: inline-block; flex: none; width: 44px; height: 4px; border-radius: 2px; background: linear-gradient(90deg, var(--mc-info) var(--p), var(--mc-mutedbg) var(--p)); }
.mc-home-bar[data-p='10'] { --p: 10%; } .mc-home-bar[data-p='20'] { --p: 20%; } .mc-home-bar[data-p='30'] { --p: 30%; }
.mc-home-bar[data-p='40'] { --p: 40%; } .mc-home-bar[data-p='50'] { --p: 50%; } .mc-home-bar[data-p='60'] { --p: 60%; }
.mc-home-bar[data-p='70'] { --p: 70%; } .mc-home-bar[data-p='80'] { --p: 80%; } .mc-home-bar[data-p='90'] { --p: 90%; }
.mc-home-bar[data-p='100'] { --p: 100%; background: var(--mc-success); }

.sf-row[data-role='mc.home.note'] { padding: 8px 8px 4px; gap: 10px; }
.mc-home-ic { display: inline-flex; flex: none; align-items: center; justify-content: center; width: 28px; height: 28px; border-radius: 50%; color: var(--tc, var(--mc-muted)); background: var(--mc-mutedbg); }
.mc-home-ic[data-tone] { background: rgb(from var(--tc) r g b / 12%); }
.mc-home-ic .sf-icon, .mc-home-ic .sf-icon .ico { width: 14px; height: 14px; }

.sf-col[data-role^='home.stat.'] { min-width: 0; padding: 10px 14px 10px; gap: 2px; border-radius: 12px; background: var(--mc-surface); box-shadow: inset 0 0 0 1px var(--mc-line), var(--mc-shadow); transition: background-color 150ms ease; }
.sf-col[data-role^='home.stat.']:hover { background: var(--mc-hover); }
.sf-text[data-role='mc.home.stat.label'] { font: 500 12px/16px var(--sans); color: var(--mc-muted); }
.sf-text[data-role='mc.home.stat.num'] { font: 600 24px/32px var(--sans); color: var(--mc-fg); letter-spacing: -0.02em; font-variant-numeric: tabular-nums; }
.sf-text[data-role='mc.home.stat.num'][data-tone] { color: var(--tc); }
@media (prefers-reduced-motion: reduce) { .sf-col[data-role^='home.'], .sf-row[data-role^='home.'], .sf-text[data-role='mc.home.go'] { transition: none; } }
`
