package frontier

import "github.com/theblazehen/tern-multica/internal/app"

func init() { app.RegisterStyle("50-frontier", frontierCSS) }

// Frontier roles (styled by frontierCSS); cards, rows, trays and group bars use the kit's roles.
const (
	roleCardTop    = "mc.fr.top"   // a card's glyph/id/badges line
	roleCardTitle  = "mc.fr.title" // a card's 2-line title
	roleEdges      = "mc.fr.edges" // after / unblocks / prereq line
	roleCrit       = "mc.fr.crit"  // the critical path strip
	roleStep       = "mc.fr.step"  // one critical-path step
	roleArrow      = "mc.fr.arrow" // → between steps
	roleDepthHead  = "mc.fr.depth" // a depth column's head
	roleReadyCount = "mc.fr.ready" // "3 ready" in brand
	roleFacts      = "mc.fr.facts" // the facts / epic card under a list
)

// frontierCSS styles the frontier's own pieces in the theme's --mc-* tokens (card anatomy as the board's).
const frontierCSS = `
.sf-row[data-role='mc.fr.top'] { min-height: 20px; gap: 6px; }
.sf-row[data-role='mc.fr.top'] > .sf-text[data-role='mc.caption'] { white-space: nowrap; }
.sf-text[data-role='mc.fr.title'] { font: 500 13.5px/18px var(--sans); color: var(--mc-fg); }
.sf-text[data-role='mc.fr.edges'] { font: 400 12px/17px var(--sans); color: var(--mc-muted); }
.sf-row[data-role='mc.fr.crit'] { min-height: 32px; padding: 4px 10px; gap: 6px; row-gap: 4px; border-radius: var(--mc-radius); background: rgb(from var(--mc-mutedbg) r g b / 50%); }
.sf-row[data-role='mc.fr.step'] { height: 24px; padding: 0 8px 0 6px; gap: 5px; border-radius: 6px; font: 500 12.5px/16px var(--sans); color: var(--mc-fg); background: var(--mc-surface); box-shadow: 0 0 0 1px var(--mc-line); cursor: pointer; }
.sf-row[data-role='mc.fr.step']:hover { background: var(--mc-hover); }
.sf-text[data-role='mc.fr.arrow'] { color: var(--mc-faint); font: 400 12px/16px var(--sans); }
.sf-row[data-role='mc.fr.depth'] { min-height: 26px; padding: 0 4px; gap: 6px; }
.sf-text[data-role='mc.fr.ready'] { font: 500 12px/16px var(--sans); color: var(--mc-brand); white-space: nowrap; }
.sf-col[data-role='mc.column'] > .sf-scroll { margin: 0 -2px; padding: 0 2px; }
.sf-card[data-role='mc.fr.facts'] > .sf-card-head { font-weight: 600; }
`
