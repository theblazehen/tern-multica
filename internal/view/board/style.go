package board

import "github.com/theblazehen/tern-multica/internal/app"

func init() { app.RegisterStyle("50-board", boardCSS) }

// boardCSS is the board's own sheet over the theme's trays and cards (internal/theme kit.css §board):
// the card's inner anatomy (board-card.tsx), column heads (board-column.tsx), the column rail, the
// Compact column switcher, swimlane headers (swimlane-view.tsx), the move ghost and the sub-issue ring.
// Colors are the theme's --mc-* tokens, so light and dark follow.
const boardCSS = `
.sf-col[data-role^='mc.column'] { gap: 8px; }
.sf-row[data-role='mc.board.head'] { min-height: 26px; padding: 0 0 0 4px; gap: 6px; }
.sf-row[data-role='mc.board.head'] > .sf-text[data-role='mc.caption'] { font-variant-numeric: tabular-nums; }
.sf-row[data-role='mc.board.head'] .sf-btn { color: var(--mc-muted); }
.sf-row[data-role='mc.board.head'] > .sf-icon, .sf-row[data-role^='mc.board.'] > .sf-icon { flex: none; width: 14px; height: 14px; color: var(--mc-muted); }
.sf-row[data-role^='mc.board.'] > .sf-icon .ico { width: 14px; height: 14px; }

/* cards: id line, 2-line medium title, chips, footer (board-card.tsx:211-357) */
.sf-card[data-role='mc.card'] > .sf-card-body { padding: 10px 10px 10px 10px; gap: 4px; }
.sf-card[data-role='mc.card'] { cursor: grab; }
.sf-card[data-role='mc.card'][data-mark='peek'] { box-shadow: 0 0 0 2px rgb(from var(--mc-brand) r g b / 50%), var(--mc-shadow); }
.sf-card[data-role='mc.card'][data-mark='drop'] { opacity: 0.45; box-shadow: inset 0 0 0 1px var(--mc-line); }
.sf-row[data-role='mc.card.top'] { min-height: 18px; gap: 6px; }
.sf-row[data-role='mc.card.top'] > .sf-text[data-role='mc.caption'] { white-space: nowrap; }
.sf-text[data-role='mc.card.title'] { font: 500 13.5px/18px var(--sans); color: var(--mc-fg); letter-spacing: -0.003em; }
.sf-text[data-role='mc.card.desc'] { font: 400 12px/16px var(--sans); color: var(--mc-muted); }
.sf-row[data-role='mc.card.chips'] { gap: 5px; margin-top: 2px; }
.sf-row[data-role='mc.card.foot'] { min-height: 20px; gap: 8px; margin-top: 4px; }
.sf-text[data-role='mc.card.who'] { font: 400 12px/16px var(--sans); color: var(--mc-fg); }
.sf-text[data-role='mc.card.age'] { font: 400 11px/15px var(--sans); color: var(--mc-faint); font-variant-numeric: tabular-nums; }
.sf-row[data-role='mc.card.run'] { flex: none; gap: 4px; padding: 0 6px; height: 18px; border-radius: 999px; font: 500 11px/18px var(--sans); color: var(--mc-brand); background: rgb(from var(--mc-brand) r g b / 10%); font-variant-numeric: tabular-nums; }
.sf-row[data-role='mc.card.run'] .sf-spinner { color: var(--mc-brand); }
.sf-text[data-role='mc.card.run.queued'] { flex: none; padding: 0 6px; border-radius: 999px; font: 500 11px/18px var(--sans); color: var(--mc-muted); background: rgb(from var(--mc-mutedbg) r g b / 80%); }
.sf-row[data-role='mc.card.blocked'] { flex: none; gap: 3px; font: 500 12px/16px var(--sans); color: var(--mc-danger); }
.sf-row[data-role='mc.card.blocked'] > .sf-icon, .sf-row[data-role='mc.card.blocked'] > .sf-icon .ico { width: 13px; height: 13px; color: var(--mc-danger); }

/* pull-request chips tinted by state */
.mc-chip[data-pr] .sf-icon { color: var(--mc-brand); }
.mc-chip[data-pr='merged'] .sf-icon { color: var(--mc-success); }
.mc-chip[data-pr='closed'] .sf-icon, .mc-chip[data-pr='draft'] .sf-icon { color: var(--mc-faint); }
.mc-chip[data-pr='failing'] .sf-icon { color: var(--mc-danger); }

/* sub-issue progress ring (ProgressRing, 14 px): quarters on a muted ring, a green check disc at 100% */
.pb-ring { --c: var(--mc-success); display: inline-block; flex: none; box-sizing: border-box; width: 13px; height: 13px; border: 1.5px solid rgb(from var(--mc-muted) r g b / 45%); border-radius: 50%; padding: 1.5px; background-clip: content-box; }
.pb-ring[data-q='1'] { background: linear-gradient(var(--c), var(--c)) 100% 0 / 50% 50% no-repeat; background-clip: content-box; }
.pb-ring[data-q='2'] { background: linear-gradient(90deg, transparent 50%, var(--c) 50%); background-clip: content-box; }
.pb-ring[data-q='3'] { background: linear-gradient(90deg, transparent 50%, var(--c) 50%), linear-gradient(180deg, transparent 50%, var(--c) 50%); background-clip: content-box; }
.pb-ring[data-q='4'] { padding: 0; border-color: var(--c); background: var(--c); }
.pb-ring[data-q='4']::after { content: '✓'; display: block; color: #fff; font: 700 8px/10px var(--sans); text-align: center; }
.pb-dot { display: inline-block; flex: none; width: 10px; height: 10px; border-radius: 50%; background: rgb(from var(--mc-muted) r g b / 35%); }

/* "↑ 4 more", empty cells */
.sf-text[data-role='mc.board.more'] { padding: 2px 0; text-align: center; font: 500 12px/16px var(--sans); color: var(--mc-muted); border-radius: 6px; cursor: pointer; }
.sf-text[data-role='mc.board.more']:hover { color: var(--mc-fg); background: var(--mc-hover); }
.sf-text[data-role='mc.board.empty'] { padding: 20px 0; text-align: center; font: 400 12px/16px var(--sans); color: var(--mc-faint); }

/* the column rail: off-screen and collapsed columns as chips */
.sf-col[data-role='mc.board.rail'] { gap: 4px; padding-top: 2px; }
.sf-col[data-role='mc.board.rail'] > .sf-text[data-role='mc.micro'] { padding: 8px 4px 2px; color: var(--mc-faint); }
.sf-row[data-role='mc.board.chip'], .sf-row[data-role='mc.board.fold'] { min-height: 32px; padding: 0 8px 0 9px; gap: 7px; border-radius: 10px; background: rgb(from var(--mc-mutedbg) r g b / 45%); cursor: pointer; transition: background-color 150ms ease; }
.sf-row[data-role='mc.board.fold'] { background: transparent; box-shadow: inset 0 0 0 1px var(--mc-line); }
.sf-row[data-role='mc.board.fold'] > .sf-text[data-role='mc.group.name'] { color: var(--mc-muted); font-weight: 500; }
.sf-row[data-role='mc.board.chip']:hover, .sf-row[data-role='mc.board.fold']:hover { background: var(--mc-hover); }
.sf-row[data-role^='mc.board.'][data-mark='target'] { background: rgb(from var(--mc-brand) r g b / 8%); box-shadow: inset 0 0 0 1.5px rgb(from var(--mc-brand) r g b / 70%); }

/* Compact: the column switcher (pills; the shown column filled) */
.sf-row[data-role='mc.board.switch'] { gap: 4px; row-gap: 4px; padding-bottom: 2px; }
.sf-row[data-role='mc.board.tab'], .sf-row[data-role='mc.board.tab.fold'] { min-height: 26px; padding: 0 9px 0 7px; gap: 5px; border-radius: 999px; font: 500 12.5px/16px var(--sans); color: var(--mc-muted); cursor: pointer; transition: background-color 150ms ease; }
.sf-row[data-role='mc.board.tab']:hover, .sf-row[data-role='mc.board.tab.fold']:hover { background: var(--mc-hover); }
.sf-row[data-role='mc.board.tab'][data-mark='sel'] { color: var(--mc-fg); background: var(--mc-sel); }
.sf-row[data-role='mc.board.tab.fold'] { box-shadow: inset 0 0 0 1px var(--mc-line); opacity: 0.8; }
.sf-row[data-role^='mc.board.tab'] > .sf-text[data-role='mc.caption'] { font-size: 11.5px; }

/* swimlane header (swimlane-view.tsx:1718-1762) */
.sf-row[data-role='mc.board.lane'] { min-height: 30px; padding: 0 6px; gap: 8px; border-radius: 6px; cursor: pointer; transition: background-color 150ms ease; }
.sf-row[data-role='mc.board.lane']:hover { background: rgb(from var(--mc-mutedbg) r g b / 70%); }
.sf-row[data-role='mc.board.lane'][data-mark='sel'] { background: var(--mc-sel); }
.sf-row[data-role='mc.board.lane'] > .sf-icon:first-child, .sf-row[data-role='mc.board.lane'] > .sf-icon:first-child .ico { width: 12px; height: 12px; color: var(--mc-muted); }
.sf-text[data-role='mc.board.lane.t'] { font: 600 13.5px/18px var(--sans); color: var(--mc-fg); }

/* move mode: the drop slot */
.sf-col[data-role='mc.board.ghost'] { padding: 10px; border-radius: var(--mc-radius); border: 1.5px dashed rgb(from var(--mc-brand) r g b / 70%); background: rgb(from var(--mc-brand) r g b / 6%); }

@media (prefers-reduced-motion: reduce) {
  .sf-row[data-role^='mc.board.'] { transition: none; }
}
`
