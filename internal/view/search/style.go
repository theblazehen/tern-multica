package search

import "github.com/theblazehen/tern-multica/internal/app"

// The search dialog's sheet: the web's command dialog (search-command): result rows lead with the
// status glyph (Tern's picker dot, toned by kit.StatusDot, drawn as the web's status icon), the
// identifier muted, then the title; the footer bar carries quiet key hints.
func init() { app.RegisterStyle("50-search", css) }

const css = `
.sf-picker[data-role='mc.search'] .pk-dot { --c: var(--mc-muted); box-sizing: border-box; width: 14px; height: 14px; border: 1.5px solid var(--c); border-radius: 50%; background: transparent; box-shadow: none; }
.sf-picker[data-role='mc.search'] .pk-dot[data-tone='muted'] { border-style: dotted; }
.sf-picker[data-role='mc.search'] .pk-dot[data-tone='warning'] { --c: var(--mc-warning); padding: 2px; background: linear-gradient(90deg, transparent 50%, var(--c) 50%); background-clip: content-box; }
.sf-picker[data-role='mc.search'] .pk-dot[data-tone='success'] { --c: var(--mc-success); padding: 2px; background: linear-gradient(90deg, transparent 50%, var(--c) 50%), linear-gradient(180deg, transparent 50%, var(--c) 50%); background-clip: content-box; }
.sf-picker[data-role='mc.search'] .pk-dot[data-tone='info'] { --c: var(--mc-info); background: var(--c); }
.sf-picker[data-role='mc.search'] .pk-dot[data-tone='info']::after { content: '✓'; display: block; color: #fff; font: 700 9px/11px var(--sans); text-align: center; }
.sf-picker[data-role='mc.search'] .pk-dot[data-tone='error'] { --c: var(--mc-danger); background: linear-gradient(135deg, transparent 42%, var(--c) 42% 58%, transparent 58%); }
.sf-picker[data-role='mc.search'] .pk-dot[data-tone='user']::after { content: '×'; display: block; color: var(--c); font: 700 11px/10px var(--sans); text-align: center; }
.sf-picker[data-role='mc.search'] .pk-row:not(.grp) { min-height: 36px; }
.sf-picker[data-role='mc.search'] .pk-row.grp { font: 500 12px/16px var(--sans); color: var(--mc-muted); }
.sf-picker[data-role='mc.search'] .pk-detail { color: var(--mc-muted); }
.sf-picker[data-role='mc.search'] .pk-search .q { font-family: var(--sans); font-size: 15px; }
.sf-picker[data-role='mc.search'] .pk-btn { font-size: 12px; color: var(--mc-muted); }
.sf-picker[data-role='mc.search'] .pk-btn.off { opacity: 1; }
.sf-picker[data-role='mc.search'] .pk-btn.primary { color: var(--mc-on-primary); background: var(--mc-primary); box-shadow: none; }
`
